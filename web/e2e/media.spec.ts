/*
 * Media App e2e (naslo-6xx.6.2) — playback + browse legs against the REAL
 * backend chain (cmd/nasd-e2e + real jellyfin 12.1.0 container).
 *
 * GATE (honest, photos.spec.ts pattern): /api/media answers 404 while the
 * media mode is off (harness env NASLO_E2E_MEDIA=1 opts in). Run with:
 *
 *   NASLO_E2E_MEDIA=1 npx playwright test e2e/media.spec.ts
 *
 * COOKIE MODES (naslo-6xx.6.2 finding → naslo-im5 ruling, landed): the
 * session cookie used to be issued with Path=/api/v1, so the browser
 * never sent it to /api/media (pinned verbatim by this suite's first
 * run: jar cookies present, /api/media/home → 401 UNAUTHORIZED, same
 * value via curl -H Cookie → 200). The naslo-im5 ruling moved both
 * issuance points (auth.go login + setup.go bootstrap) to Path=/api —
 * the browser now carries the session to every product plane natively,
 * and the probe below answers 200 → the suite runs NATIVE with zero
 * edits. The BRIDGED mode is kept as a documented fallback (explicit
 * Cookie header carrying the real token + CSRF secret — the only
 * synthetic part is path scoping): it activates automatically if a
 * deployment ever regresses the cookie path, and annotations record
 * which mode ran.
 *
 * Wire contract: web/src/api/media.ts field-for-field pin + the phase-2
 * additions in internal/api/media.go (playlists/collections write routes,
 * streams projection on item detail, download egress). This spec is the
 * wire consumer for phase 2 — the frontend client (web/src) is read-only
 * for this ticket.
 *
 * naslo-o72y 取证复现(机制 H1,装置默认关):首轮冷跑曾 1/3 在本用例的
 * 初次播放 readiness 断言失败——video 挂载 src=""、mediaTraffic:[]、
 * duration NaN(Expected >300 Received NaN)。当时只监听了 prepare 的
 * response/requestfailed,没有观察 request；无终态不证明请求未上 wire。
 * 16 轮自然复现失败后,改用 harness 端受控注入钉机制:上游 PlaybackInfo
 * 单请求延迟 ≥10s(NASLO_E2E_MEDIA_UPSTREAM_DELAY_MS,cmd/nasd-e2e/media.go),
 * 复刻「prepare 已发出但仍 pending,超过旧 10s 观察窗」。逐字复现指令:
 *
 *   NASLO_E2E_MEDIA=1 NASLO_E2E_MEDIA_UPSTREAM_DELAY_MS=12000 \
 *     npx playwright test e2e/media.spec.ts --grep "resumes after closing" --project desktop-chromium
 *
 * 不设该变量 = 零行为差(注入点读 0 直接短路)。该用例现在在有限总预算
 * 内观察 prepare request、200 response、媒体 metadata 与实际播放状态。
 */
import { expect, request as playwrightRequest, test, type APIRequestContext, type Request } from "@playwright/test";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "../src/api/client.ts";
import { desktopInstance } from "./instances.ts";

const MEDIA = "/api/media";
// Jellyfin PlaybackInfo uses the production 60s upstream request budget; keep
// 10s of bounded margin for the browser response and metadata transition.
const MEDIA_PLAYBACK_READY_TIMEOUT_MS = 70_000;
// Jellyfin 12.1.0's real vertical fixture is 8 minutes: shorter assets are
// treated as too short for resume (MinResumeDurationSeconds defaults to 300).
// The 2-minute seek is 25% of Feature and clears the observed 5% threshold.
const RESUME_TARGET_SECONDS = 120;
const TICKS_PER_SECOND = 10_000_000;

/** naslo-fg66 探活失败分型(photos.spec.ts 同款):ECONNREFUSED = 实例不在
 * (desktopInstance.addr 无监听——webServer/global-setup 层失败,必须红,
 * 不得滑进 gate skip:skip 的语义是「挂载不在」这条文档化 gate,fail-open
 * 禁令);实例在而 404 = 挂载不在,归下方既有 gate 分支管辖。playwright
 * 对 API 请求的连接失败只经 error message 暴露 Node errno 文本
 * (`apiRequestContext.get: connect ECONNREFUSED <addr>`),没有结构化 code
 * 字段——分型只认这个稳定 errno 串,其余连接失败(ECONNRESET/超时/证书等)
 * 不猜,原样上抛。 */
function isConnectRefused(e: unknown): boolean {
  return e instanceof Error && e.message.includes("connect ECONNREFUSED");
}

/** CSRF double-submit echo (client.ts buildRequest shape; the direct
 * APIRequestContext carries the cookie jar but never echoes by itself). */
async function csrfEcho(req: APIRequestContext): Promise<Record<string, string>> {
  const state = await req.storageState();
  const csrf = state.cookies.find((c) => c.name === CSRF_COOKIE_NAME)?.value;
  if (csrf === undefined) {
    throw new Error(`media.spec: no ${CSRF_COOKIE_NAME} cookie in storageState`);
  }
  return { [CSRF_HEADER_NAME]: csrf };
}

/** The server's typed error envelope, verbatim. */
async function bodyOf(res: Awaited<ReturnType<APIRequestContext["get"]>>): Promise<string> {
  return await res.text();
}

interface MediaItem {
  id: string;
  name: string;
  type: string;
  mediaType?: string;
  isFolder: boolean;
  container?: string;
  playbackPositionTicks?: number;
  streams?: Array<{
    index: number;
    type: string;
    codec: string;
    language?: string;
    displayTitle?: string;
    isDefault?: boolean;
    isExternal?: boolean;
    channels?: number;
  }>;
}

test.describe("Media playback + browse (gated on the /api/media media-mode mount)", () => {
  let api: APIRequestContext;
  let gate: "absent" | "degraded" | "bridged" | "ready" = "absent";
  let gateReason = "";

  test.beforeAll(async () => {
    // 地址/会话事实取自 instances.ts(naslo-fg66):原硬编码
    // 127.0.0.1:7431 与 .e2e-data/state.json 绕过 NASLO_E2E_DESKTOP_ADDR/
    // _DATA 覆写(证据与后果见 photos.spec.ts 同款注释)。
    api = await playwrightRequest.newContext({
      baseURL: `https://${desktopInstance.addr}`,
      ignoreHTTPSErrors: true,
      storageState: `${desktopInstance.data}/state.json`,
    });
    let res: Awaited<ReturnType<APIRequestContext["get"]>>;
    try {
      res = await api.get(`${MEDIA}/home`);
    } catch (e) {
      if (isConnectRefused(e)) {
        throw new Error(
          `media gate: 实例不在 — connect ECONNREFUSED at https://${desktopInstance.addr} ` +
            "(desktopInstance.addr; webServer/global-setup failure, not the /api/media mount gate)",
        );
      }
      throw e;
    }
    if (res.status() === 404) {
      gateReason =
        "GATE: /api/media is not mounted — start the harness with NASLO_E2E_MEDIA=1 " +
        "(real jellyfin container provisioning, cmd/nasd-e2e/media.go).";
      return;
    }
    if (res.status() === 401) {
      // Cookie-path bridge (see the file header): re-enter the same context
      // facts with an explicit Cookie header carrying the REAL session token
      // and CSRF secret from storageState.
      const state = await api.storageState();
      const pair = (name: string): string => {
        const c = state.cookies.find((k) => k.name === name)?.value;
        if (c === undefined) throw new Error(`media.spec: storageState lacks ${name}`);
        return `${name}=${c}`;
      };
      api = await playwrightRequest.newContext({
        baseURL: `https://${desktopInstance.addr}`,
        ignoreHTTPSErrors: true,
        storageState: `${desktopInstance.data}/state.json`,
        extraHTTPHeaders: {
          Cookie: `${pair("naslo_session")}; ${pair("naslo_csrf")}`,
        },
      });
      res = await api.get(`${MEDIA}/home`);
      if (res.ok()) {
        gate = "bridged";
      } else {
        gateReason = `GATE: bridged media probe still refuses — ${res.status()} ${await bodyOf(res)}`;
        gate = "degraded";
        return;
      }
    } else if (!res.ok()) {
      gateReason = `GATE: media assembly degraded — ${res.status()} ${await bodyOf(res)}`;
      gate = "degraded";
      return;
    } else {
      gate = "ready";
    }
    const home = (await res.json()) as { libraries: MediaItem[] };
    if (home.libraries.length === 0) {
      gateReason = "GATE: media assembly has no provisioned library (provisioning produced an empty view)";
      gate = "degraded";
    }
  });

  test.afterAll(async () => {
    await api.dispose();
  });

  test("browse chain: home library → items → item detail carries the stream selector vocabulary", async () => {
    test.skip(gate !== "ready" && gate !== "bridged", gateReason);
    test.info().annotations.push({ type: "cookieMode", description: gate });
    const home = (await (await api.get(`${MEDIA}/home`)).json()) as { libraries: MediaItem[] };
    const library = home.libraries.find((l) => l.isFolder);
    expect(library, "home must carry the provisioned library").toBeTruthy();

    const page = (await (
      await api.get(`${MEDIA}/items?parentId=${encodeURIComponent(library!.id)}&recursive=true&types=Movie`)
    ).json()) as { items: MediaItem[]; total: number };
    expect(page.total).toBeGreaterThanOrEqual(2);
    // List faces must NOT carry streams (payload discipline; streams are a
    // detail-face increment — media.go MediaItemView doc).
    for (const item of page.items) {
      expect(item.streams, `list item ${item.id} must not carry streams`).toBeUndefined();
    }

    const feature = page.items.find((i) => i.name === "Feature");
    expect(feature, "sample Feature.mp4 must be indexed").toBeTruthy();
    const detail = (await (
      await api.get(`${MEDIA}/items/${encodeURIComponent(feature!.id)}`)
    ).json()) as MediaItem;
    // Streams projection (pinned upstream shape): video + 2 audio + subtitles,
    // each with the selector vocabulary (index/type/codec/language/displayTitle).
    const streams = detail.streams ?? [];
    const types = streams.map((s) => s.type);
    expect(types).toContain("Video");
    expect(types.filter((t) => t === "Audio").length).toBeGreaterThanOrEqual(2);
    expect(types).toContain("Subtitle");
    for (const s of streams) {
      expect(Number.isInteger(s.index)).toBe(true);
      expect(s.codec).toBeTruthy();
      if (s.type === "Audio") {
        expect(s.channels ?? 0).toBeGreaterThan(0);
      }
    }
    const audioEng = streams.find((s) => s.type === "Audio" && s.language === "eng");
    expect(audioEng, "eng audio track must be selectable by language").toBeTruthy();

    const search = (await (await api.get(`${MEDIA}/search?q=Feature`)).json()) as { items: MediaItem[] };
    expect(search.items.some((i) => i.id === feature!.id)).toBe(true);
  });

  test("playback chain: prepare yields a ticket route, the stream plays bytes, Range answers 206", async () => {
    test.skip(gate !== "ready" && gate !== "bridged", gateReason);
    test.info().annotations.push({ type: "cookieMode", description: gate });
    const page = (await (
      await api.get(`${MEDIA}/items?recursive=true&types=Movie`)
    ).json()) as { items: MediaItem[] };
    const feature = page.items.find((i) => i.name === "Feature");
    expect(feature).toBeTruthy();

    // Player capability report (§5.7): the client reports what the browser
    // can do; the server builds the DeviceProfile.
    const prepare = await api.post(`${MEDIA}/playback/${encodeURIComponent(feature!.id)}/prepare`, {
      data: {
        containers: ["mp4", "ts"],
        videoCodecs: ["h264"],
        audioCodecs: ["aac"],
        hls: true,
        subtitleFormats: ["vtt"],
        maxWidth: 1920,
        maxHeight: 1080,
        maxBitrate: 120000000,
        maxAudioChannels: 2,
        startTimeTicks: 0,
      },
      headers: await csrfEcho(api),
    });
    expect(prepare.status()).toBe(200);
    const plan = (await prepare.json()) as {
      playSessionId: string;
      method: string;
      resourceUrl: string;
    };
    expect(plan.playSessionId).toBeTruthy();
    // §5.8: the resourceUrl is a Naslo TICKET route — never an upstream URL.
    expect(plan.resourceUrl.startsWith("/api/media/resources/")).toBe(true);
    expect(plan.resourceUrl).not.toContain("ApiKey");
    expect(plan.resourceUrl).not.toContain("http");

    const stream = await api.get(plan.resourceUrl);
    expect(stream.status()).toBe(200);
    expect((await stream.body()).subarray(4, 8).toString("latin1")).toBe("ftyp");
    expect(stream.headers()["content-type"]).toContain("video/");

    // Range passthrough (§5.8; the native player's probe pattern).
    const ranged = await api.get(plan.resourceUrl, { headers: { Range: "bytes=0-99" } });
    expect(ranged.status()).toBe(206);
    expect(ranged.headers()["content-range"]).toContain("bytes 0-99/");
    expect((await ranged.body()).length).toBe(100);

    // Playback state events (§5.9) answer 204 with the session id required.
    for (const event of ["start", "progress", "stop"]) {
      const res = await api.post(
        `${MEDIA}/playback/${encodeURIComponent(feature!.id)}/${event}`,
        {
          data:
            event === "progress"
              ? { playSessionId: plan.playSessionId, positionTicks: 10000000, isPaused: false }
              : { playSessionId: plan.playSessionId, playMethod: plan.method },
          headers: await csrfEcho(api),
        },
      );
      expect(res.status(), `${event} must answer 204`).toBe(204);
    }
    // Missing playSessionId = typed 422 (strict wire, media.go).
    const bad = await api.post(`${MEDIA}/playback/${encodeURIComponent(feature!.id)}/stop`, {
      data: {},
      headers: await csrfEcho(api),
    });
    expect(bad.status()).toBe(422);
  });

  test("browser playback resumes after closing and reopening the page", async ({ page, context }) => {
    test.skip(gate !== "ready" && gate !== "bridged", gateReason);
    test.info().annotations.push({ type: "cookieMode", description: gate });

    // The normal harness issues /api-scoped cookies. If the gate had to
    // bridge an older /api/v1 cookie, mirror the same real session/CSRF
    // values to the browser root so the actual UI can call /api/media.
    if (gate === "bridged") {
      const cookies = (await api.storageState()).cookies.filter(
        (cookie) => cookie.name === "naslo_session" || cookie.name === "naslo_csrf",
      );
      expect(cookies.map((cookie) => cookie.name).sort()).toEqual(["naslo_csrf", "naslo_session"]);
      // cookie url 随 instances.ts 取宿主(naslo-fg66 同类扫尾):带端口的
      // URL 可被正确解析(domain=hostname,端口剥离,playwright 1.63 实测),
      // 不再钉死 127.0.0.1——宿主形状覆写时镜像才能落到与会话相同的宿主。
      await context.addCookies(
        cookies.map(({ name, value }) => ({ name, value, url: `https://${desktopInstance.addr}` })),
      );
    }

    const movies = (await (
      await api.get(`${MEDIA}/items?recursive=true&types=Movie`)
    ).json()) as { items: MediaItem[] };
    const resumeItem = movies.items.find((item) => item.name.startsWith("Resume"));
    expect(resumeItem, `the real Jellyfin library must index the resume fixture; found ${movies.items.map((item) => item.name).join(", ")}`)
      .toBeTruthy();

    // Open the product through its real desktop launcher and browse UI.
    await page.goto("/");
    await page.getByTestId("launcher-button").click();
    await page.getByTestId("launcher-app-media").click();
    const browseResponse = page.waitForResponse((response) => {
      const url = new URL(response.url());
      return url.pathname === `${MEDIA}/items` && url.searchParams.has("parentId");
    }, { timeout: 15_000 });
    await page.locator('[data-testid^="media-library-card-"]').filter({ hasText: "Movies" }).click();
    await expect(page.locator('[data-testid^="media-browse-title-"]')).toHaveText("Movies");
    const browse = await browseResponse;
    const browseBody = await browse.text();
    expect(browse.status(), browseBody).toBe(200);
    const browserItems = JSON.parse(browseBody) as { items: MediaItem[] };
    expect(browserItems.items.some((item) => item.id === resumeItem!.id), browseBody).toBe(true);
    await page.locator('button[data-testid^="media-card-"]').filter({ hasText: resumeItem!.name }).click();
    await expect(page.locator('[data-testid^="media-detail-name-"]')).toHaveText(resumeItem!.name);

    // A reused harness may already have a resume position; always begin this
    // leg from zero so the test's own seek is the state under observation.
    const playerTraffic: string[] = [];
    page.on("request", (request) => {
      const url = new URL(request.url());
      if (url.pathname.startsWith(`${MEDIA}/playback/`) || url.pathname.startsWith(`${MEDIA}/items/`)) {
        playerTraffic.push(`${request.method()} ${url.pathname.split("/").slice(-1)[0]} requested`);
      }
    });
    page.on("response", (response) => {
      const url = new URL(response.url());
      if (url.pathname.startsWith(`${MEDIA}/playback/`) || url.pathname.startsWith(`${MEDIA}/items/`)) {
        playerTraffic.push(`${response.request().method()} ${url.pathname.split("/").slice(-1)[0]} ${String(response.status())}`);
      }
    });
    page.on("requestfailed", (request) => {
      const url = new URL(request.url());
      if (url.pathname.startsWith(`${MEDIA}/playback/`) || url.pathname.startsWith(`${MEDIA}/items/`)) {
        playerTraffic.push(`${request.method()} ${url.pathname.split("/").slice(-1)[0]} failed ${request.failure()?.errorText ?? "unknown"}`);
      }
    });
    const mediaTraffic: string[] = [];
    page.on("response", (response) => {
      if (new URL(response.url()).pathname.startsWith(`${MEDIA}/resources/`)) {
        mediaTraffic.push(`response ${String(response.status())} ${response.headers()["content-type"] ?? ""}`);
      }
    });
    page.on("requestfailed", (request) => {
      if (new URL(request.url()).pathname.startsWith(`${MEDIA}/resources/`)) {
        mediaTraffic.push(`request failed ${request.failure()?.errorText ?? "unknown"}`);
      }
    });
    const video = page.locator('video[data-testid^="media-player-video-"]');
    const preparePath = `/playback/${encodeURIComponent(resumeItem!.id)}/prepare`;
    const initialReadyDeadline = Date.now() + MEDIA_PLAYBACK_READY_TIMEOUT_MS;
    const initialReadyTimeout = () => Math.max(1, initialReadyDeadline - Date.now());
    const prepareRequestPromise = page.waitForRequest(
      (request) => request.method() === "POST" && new URL(request.url()).pathname.endsWith(preparePath),
      { timeout: initialReadyTimeout() },
    );
    const prepareResponsePromise = page.waitForResponse(
      (response) => response.request().method() === "POST" && new URL(response.url()).pathname.endsWith(preparePath),
      { timeout: initialReadyTimeout() },
    );
    const startResponsePromise = page.waitForResponse(
      (response) => response.request().method() === "POST" &&
        new URL(response.url()).pathname.endsWith(`/playback/${encodeURIComponent(resumeItem!.id)}/start`),
      { timeout: initialReadyTimeout() },
    );
    const startOver = page.locator('[data-testid^="media-detail-startover-"]');
    if (await startOver.count()) {
      await startOver.click();
    } else {
      await page.locator('[data-testid^="media-detail-play-"]').click();
    }
    const [prepareRequest, prepareResponse, startResponse] = await Promise.all([
      prepareRequestPromise,
      prepareResponsePromise,
      startResponsePromise,
    ]);
    expect(prepareRequest.url()).toContain(preparePath);
    expect(prepareResponse.status()).toBe(200);
    expect(startResponse.status()).toBe(204);
    await expect(video).toBeVisible({ timeout: initialReadyTimeout() });
    await page.waitForFunction(
      () => {
        const element = document.querySelector<HTMLVideoElement>('video[data-testid^="media-player-video-"]');
        return element !== null && (element.readyState >= 1 || element.error !== null);
      },
      null,
      { timeout: initialReadyTimeout() },
    ).catch(() => undefined);
    const initialMediaState = await video.evaluate((element) => ({
      duration: element.duration,
      currentSrc: element.currentSrc === "" ? "" : new URL(element.currentSrc).pathname,
      networkState: element.networkState,
      readyState: element.readyState,
      errorCode: element.error?.code ?? null,
      errorMessage: element.error?.message ?? null,
      srcAttribute: element.getAttribute("src"),
    }));
    const playerErrors = await page.locator('[data-testid^="media-player-error-"]').allTextContents();
    expect(initialMediaState.duration, JSON.stringify({ state: initialMediaState, playerErrors, playerTraffic, mediaTraffic }))
      .toBeGreaterThan(300);
    // The click must start real browser playback before we move the playhead.
    await expect.poll(
      () => video.evaluate((element) => !element.paused && element.currentTime > 0),
      { timeout: 20_000 },
    ).toBe(true);

    const targetTicks = RESUME_TARGET_SECONDS * TICKS_PER_SECOND;
    const progressRequest = page.waitForRequest((request) => {
      if (request.method() !== "POST" || !request.url().endsWith(`/playback/${resumeItem!.id}/progress`)) return false;
      const body = request.postDataJSON() as { positionTicks?: number };
      return (body.positionTicks ?? 0) >= targetTicks - TICKS_PER_SECOND;
    }, { timeout: 20_000 });
    await video.evaluate((element, target) => {
      const videoElement = element as HTMLVideoElement;
      videoElement.currentTime = target;
    }, RESUME_TARGET_SECONDS);
    const progress = await progressRequest;
    const progressBody = progress.postDataJSON() as { positionTicks?: number; playSessionId?: string };
    expect(progressBody.playSessionId).toBeTruthy();
    expect(progressBody.positionTicks ?? 0).toBeGreaterThanOrEqual(targetTicks - TICKS_PER_SECOND);
    expect(await progress.response()?.then((response) => response.status())).toBe(204);

    // Quality changes are a fresh upstream session each time. Pin both UI
    // changes to the ordered stop → prepare → start wire sequence and wait
    // until the new source is playing before changing quality again.
    const playbackActions: string[] = [];
    const stopReports: Request[] = [];
    context.on("request", (request) => {
      if (request.method() === "POST" && request.url().endsWith(`/playback/${resumeItem!.id}/stop`)) {
        stopReports.push(request);
      }
    });
    page.on("request", (request) => {
      if (!request.url().includes(`/playback/${resumeItem!.id}/`)) return;
      const segments = new URL(request.url()).pathname.split("/");
      const action = segments[segments.length - 1];
      if (action === "prepare" || action === "start" || action === "stop") playbackActions.push(action);
    });
    await page.locator('[data-testid^="media-player-settings-"]').click();
    const quality = page.locator('[data-testid^="media-player-quality-"]');
    await expect(quality).toBeVisible();
    const changeQuality = async (bitrate: string): Promise<void> => {
      const startIndex = playbackActions.length;
      const matches = (action: string) => (request: Request): boolean =>
        request.method() === "POST" &&
        request.url().endsWith(`/playback/${resumeItem!.id}/${action}`);
      const stopRequest = page.waitForRequest(matches("stop"), { timeout: 20_000 });
      const prepareRequest = page.waitForRequest(matches("prepare"), { timeout: 20_000 });
      const startRequest = page.waitForRequest(matches("start"), { timeout: 20_000 });

      await quality.selectOption(bitrate);
      const [stopped, prepared, started] = await Promise.all([stopRequest, prepareRequest, startRequest]);
      expect(playbackActions.slice(startIndex)).toEqual(["stop", "prepare", "start"]);
      expect((await stopped.response())?.status()).toBe(204);
      expect((await prepared.response())?.status()).toBe(200);
      expect((await started.response())?.status()).toBe(204);
      const prepareBody = prepared.postDataJSON() as { startTimeTicks?: number };
      expect(prepareBody.startTimeTicks ?? 0).toBeGreaterThanOrEqual(targetTicks - 2 * TICKS_PER_SECOND);
      await expect.poll(
        () => video.evaluate(
          (element, target) => !element.paused && element.currentTime >= target - 1,
          RESUME_TARGET_SECONDS,
        ),
        { timeout: 20_000 },
      ).toBe(true);
    };
    await changeQuality("10000000");
    await changeQuality("4000000");

    // pagehide is the lifecycle edge under test. Close the browser page and
    // read back UserData from /api/media before creating the next page.
    const stopCountBeforePagehide = stopReports.length;
    await page.close();
    let savedTicks = 0;
    await expect.poll(async () => {
      const response = await api.get(`${MEDIA}/items/${encodeURIComponent(resumeItem!.id)}`);
      expect(response.status(), await bodyOf(response)).toBe(200);
      const detail = (await response.json()) as MediaItem;
      savedTicks = detail.playbackPositionTicks ?? 0;
      return savedTicks;
    }, { timeout: 20_000, intervals: [250, 500, 1_000] }).toBeGreaterThanOrEqual(targetTicks - TICKS_PER_SECOND);

    // Chromium closes the page before surfacing all keepalive requests to
    // Playwright; when the context does expose the stop request, pin its
    // payload too. The service read-back above is the authoritative close
    // outcome used by the next page.
    const stopped = stopReports.slice(stopCountBeforePagehide).find((request) => {
      const body = request.postDataJSON() as { positionTicks?: number };
      return (body.positionTicks ?? 0) >= targetTicks - TICKS_PER_SECOND;
    });
    if (stopped !== undefined) {
      expect((stopped.postDataJSON() as { positionTicks?: number }).positionTicks ?? 0)
        .toBeGreaterThanOrEqual(targetTicks - TICKS_PER_SECOND);
    }

    // A fresh browser page reopens the item detail. Its Resume action and
    // the subsequent prepare request must both use the server's read-back
    // position; then loaded metadata must seek the actual <video> element.
    const reopened = await context.newPage();
    await reopened.goto("/");
    await reopened.getByTestId("launcher-button").click();
    await reopened.getByTestId("launcher-app-media").click();
    const reopenedBrowseResponse = reopened.waitForResponse((response) => {
      const url = new URL(response.url());
      return url.pathname === `${MEDIA}/items` && url.searchParams.has("parentId");
    }, { timeout: 15_000 });
    await reopened.locator('[data-testid^="media-library-card-"]').filter({ hasText: "Movies" }).click();
    await expect(reopened.locator('[data-testid^="media-browse-title-"]')).toHaveText("Movies");
    const reopenedBrowse = await reopenedBrowseResponse;
    const reopenedBrowseBody = await reopenedBrowse.text();
    expect(reopenedBrowse.status(), reopenedBrowseBody).toBe(200);
    const reopenedItems = JSON.parse(reopenedBrowseBody) as { items: MediaItem[] };
    expect(reopenedItems.items.some((item) => item.id === resumeItem!.id), reopenedBrowseBody).toBe(true);
    await reopened.locator('button[data-testid^="media-card-"]').filter({ hasText: resumeItem!.name }).click();
    const resumeButton = reopened.locator('[data-testid^="media-detail-resume-"]');
    await expect(resumeButton).toBeVisible();

    const resumedPreparePath = `/playback/${encodeURIComponent(resumeItem!.id)}/prepare`;
    const resumedReadyDeadline = Date.now() + MEDIA_PLAYBACK_READY_TIMEOUT_MS;
    const resumedReadyTimeout = () => Math.max(1, resumedReadyDeadline - Date.now());
    const resumedPrepareRequestPromise = reopened.waitForRequest((request) =>
      request.method() === "POST" && new URL(request.url()).pathname.endsWith(resumedPreparePath),
    { timeout: resumedReadyTimeout() });
    const resumedPrepareResponsePromise = reopened.waitForResponse((response) =>
      response.request().method() === "POST" && new URL(response.url()).pathname.endsWith(resumedPreparePath),
    { timeout: resumedReadyTimeout() });
    const resumedStartResponsePromise = reopened.waitForResponse((response) =>
      response.request().method() === "POST" &&
        new URL(response.url()).pathname.endsWith(`/playback/${encodeURIComponent(resumeItem!.id)}/start`),
    { timeout: resumedReadyTimeout() });
    await resumeButton.click();
    const [preparedRequest, prepared, resumedStart] = await Promise.all([
      resumedPrepareRequestPromise,
      resumedPrepareResponsePromise,
      resumedStartResponsePromise,
    ]);
    const prepareBody = preparedRequest.postDataJSON() as { startTimeTicks?: number };
    expect(prepared.status()).toBe(200);
    expect(resumedStart.status()).toBe(204);
    expect(prepareBody.startTimeTicks ?? 0).toBeGreaterThanOrEqual(savedTicks - TICKS_PER_SECOND);
    expect(prepareBody.startTimeTicks ?? 0).toBeLessThanOrEqual(savedTicks + TICKS_PER_SECOND);

    const resumedVideo = reopened.locator('video[data-testid^="media-player-video-"]');
    await expect(resumedVideo).toBeVisible({ timeout: resumedReadyTimeout() });
    await reopened.waitForFunction(
      () => {
        const element = document.querySelector<HTMLVideoElement>('video[data-testid^="media-player-video-"]');
        return element !== null && (element.readyState >= 1 || element.error !== null);
      },
      null,
      { timeout: resumedReadyTimeout() },
    ).catch(() => undefined);
    const resumedMediaState = await resumedVideo.evaluate((element) => ({
      duration: element.duration,
      currentSrc: element.currentSrc === "" ? "" : new URL(element.currentSrc).pathname,
      readyState: element.readyState,
      errorCode: element.error?.code ?? null,
      errorMessage: element.error?.message ?? null,
    }));
    expect(resumedMediaState.duration, JSON.stringify({ state: resumedMediaState, savedTicks })).toBeGreaterThan(300);
    const savedSeconds = savedTicks / TICKS_PER_SECOND;
    await expect.poll(
      () => resumedVideo.evaluate((element, target) => !element.paused && element.currentTime >= target - 1, savedSeconds),
      { timeout: resumedReadyTimeout() },
    ).toBe(true);
    await expect.poll(
      () => resumedVideo.evaluate((element, target) => Math.abs(element.currentTime - target), savedSeconds),
      { timeout: resumedReadyTimeout() },
    ).toBeLessThan(10);
    await reopened.close();
  });

  test("download egress: ticket route streams the original bytes with the pinned headers", async () => {
    test.skip(gate !== "ready" && gate !== "bridged", gateReason);
    test.info().annotations.push({ type: "cookieMode", description: gate });
    const page = (await (
      await api.get(`${MEDIA}/items?recursive=true&types=Movie`)
    ).json()) as { items: MediaItem[] };
    const feature = page.items.find((i) => i.name === "Feature");
    expect(feature).toBeTruthy();

    const prepare = await api.post(`${MEDIA}/items/${encodeURIComponent(feature!.id)}/download`, {
      data: {},
      headers: await csrfEcho(api),
    });
    expect(prepare.status()).toBe(200);
    const plan = (await prepare.json()) as { id: string; resourceUrl: string };
    expect(plan.id).toBe(feature!.id);
    expect(plan.resourceUrl.startsWith("/api/media/resources/")).toBe(true);
    expect(plan.resourceUrl).not.toContain("http");

    const dl = await api.get(plan.resourceUrl);
    expect(dl.status()).toBe(200);
    const bytes = await dl.body();
    expect(bytes.subarray(4, 8).toString("latin1")).toBe("ftyp");
    // Pinned upstream headers survive the gateway (12.1.0 verbatim).
    expect(dl.headers()["content-type"]).toContain("video/mp4");
    expect(dl.headers()["content-disposition"]).toContain("attachment");
    expect(dl.headers()["content-disposition"]).toContain("Feature.mp4");

    // A foreign ticket is refused, never proxied (§5.8; session-bound).
    const forged = await api.get(`${MEDIA}/resources/AAAA`);
    expect(forged.status()).toBe(404);
  });

  test("playlist write chain: create → items → rename survives items → delete; collections create/delete", async () => {
    test.skip(gate !== "ready" && gate !== "bridged", gateReason);
    test.info().annotations.push({ type: "cookieMode", description: gate });
    const page = (await (
      await api.get(`${MEDIA}/items?recursive=true&types=Movie`)
    ).json()) as { items: MediaItem[] };
    const ids = page.items.slice(0, 2).map((i) => i.id);
    expect(ids.length).toBe(2);

    const created = await api.post(`${MEDIA}/playlists`, {
      data: { name: "E2E Playlist", itemIds: ids },
      headers: await csrfEcho(api),
    });
    expect(created.status()).toBe(201);
    const playlist = (await created.json()) as MediaItem;
    expect(playlist.type).toBe("Playlist");

    // Blank name = typed 422 (schema gate).
    const bad = await api.post(`${MEDIA}/playlists`, {
      data: { name: "  ", itemIds: ids },
      headers: await csrfEcho(api),
    });
    expect(bad.status()).toBe(422);

    let items = (await (
      await api.get(`${MEDIA}/playlists/${encodeURIComponent(playlist.id)}/items`)
    ).json()) as { items: MediaItem[]; total: number };
    expect(items.total).toBe(2);

    const removed = await api.delete(`${MEDIA}/playlists/${encodeURIComponent(playlist.id)}/items`, {
      data: { itemIds: [ids[1]] },
      headers: await csrfEcho(api),
    });
    expect(removed.status()).toBe(204);
    items = (await (
      await api.get(`${MEDIA}/playlists/${encodeURIComponent(playlist.id)}/items`)
    ).json()) as { items: MediaItem[]; total: number };
    expect(items.total).toBe(1);

    const renamed = await api.patch(`${MEDIA}/playlists/${encodeURIComponent(playlist.id)}`, {
      data: { name: "E2E Playlist Renamed" },
      headers: await csrfEcho(api),
    });
    expect(renamed.status()).toBe(200);
    expect(((await renamed.json()) as MediaItem).name).toBe("E2E Playlist Renamed");
    // Rename must not wipe entries (pinned upstream behavior, pinned here).
    items = (await (
      await api.get(`${MEDIA}/playlists/${encodeURIComponent(playlist.id)}/items`)
    ).json()) as { items: MediaItem[]; total: number };
    expect(items.total).toBe(1);

    const gone = await api.delete(`${MEDIA}/playlists/${encodeURIComponent(playlist.id)}`, {
      headers: await csrfEcho(api),
    });
    expect(gone.status()).toBe(204);
    const after = await api.get(`${MEDIA}/playlists/${encodeURIComponent(playlist.id)}/items`);
    expect(after.status()).toBe(404);

    // Collections (management verb behind the product route).
    const coll = await api.post(`${MEDIA}/collections`, {
      data: { name: "E2E Collection", itemIds: [ids[0]] },
      headers: await csrfEcho(api),
    });
    expect(coll.status()).toBe(201);
    const collection = (await coll.json()) as MediaItem;
    expect(collection.type).toBe("BoxSet");
    const collItems = (await (
      await api.get(`${MEDIA}/items?parentId=${encodeURIComponent(collection.id)}`)
    ).json()) as { total: number };
    expect(collItems.total).toBe(1);
    const collGone = await api.delete(`${MEDIA}/collections/${encodeURIComponent(collection.id)}`, {
      headers: await csrfEcho(api),
    });
    expect(collGone.status()).toBe(204);
  });
});
