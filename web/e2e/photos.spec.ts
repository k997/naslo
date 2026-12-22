/*
 * Photos App e2e (naslo-6xx.5.1.1) — GATED, honestly.
 *
 * Gate history (why this gate exists at all): when the spec was written
 * /api/photos was not yet mounted anywhere runnable — internal/api/
 * photos.go was committed but its 装配交接 note pinned the wiring to the
 * Immich-adapter ticket. That is no longer the case:
 *
 *   - production assembly: cmd/nasd/wiring.go openRoutes mounts
 *     /api/photos (+ /api/photos/) wrapped in api.CSRFMiddleware, behind
 *     mountPhotosAssembly (cmd/nasd/photos_wiring.go closes the Immich
 *     PhotosBackend there);
 *   - e2e harness: cmd/nasd-e2e/photos.go mounts the same route family
 *     behind NASLO_E2E_PHOTOS=1 with a CANNED PhotosBackend (naslo-imqf).
 *
 * The gate below therefore no longer encodes "the route does not exist";
 * it is a RUNTIME probe of the instance under test (an assembly started
 * without the photos face — e.g. the harness without NASLO_E2E_PHOTOS=1 —
 * still answers the namespace 404 fallback). The skip reason on each
 * test says the probe observed no mount on THIS instance, never that the
 * codebase lacks one.
 *
 * Discriminator history: originally the unmounted /api/photos fell
 * through to the SPA catch-all (text/html 200), so the gate probed the
 * CONTENT TYPE. naslo-bq0m (internal/assembly/mux.go 命名空间兜底) made
 * unmounted /api/* namespaces answer a TYPED 404 JSON envelope instead
 * ("naslo: no route is mounted under this prefix") — honest absence, but
 * it made a bare content-type probe read the fallback as "mounted" (the
 * 4-failure regression this file's gate fix addresses; the media leg's
 * gate got the same treatment inside naslo-bq0m itself). The gate now
 * discriminates by STATUS like media.spec.ts: the mounted face answers
 * 200 JSON buckets (with the storageState session); the unmounted
 * fallback answers 404. Tests self-skip until the mount exists; the skip
 * reason is this documented gate, not a silent pass.
 *
 * Component-level behavior is pinned in vitest (photosApp.test.ts,
 * uploadQueue.test.ts, assetViewer.test.ts, timelineGrid.test.ts,
 * views.test.ts, api/photos.test.ts) against the Go wire contract; this
 * spec adds the browser-leg acceptance on top of it.
 */
import { expect, request as playwrightRequest, test, type APIRequestContext, type Page } from "@playwright/test";
import {
  TIMELINE_HEADER_ROW_PX,
  TIMELINE_ROW_GAP_PX,
  TIMELINE_ROW_PAD_PX,
  TIMELINE_ROW_VPAD_PX,
} from "../src/apps/photosApp/timelineGrid.ts";
import { desktopInstance } from "./instances.ts";

/** Square timeline cell in px (MUST match PHOTOS_CELL_PX in
 * photosApp.ts — not imported: photosApp.ts drags the CSS chain into
 * the playwright transpiler; timelineGrid.ts is CSS-free). */
const PHOTOS_CELL_PX = 160;

/** naslo-fg66 探活失败分型:ECONNREFUSED = 实例不在(desktopInstance.addr
 * 无监听——webServer/global-setup 层失败,必须红,不得滑进下方 gate skip:
 * skip 的语义是「挂载不在」这条文档化 gate,fail-open 禁令);实例在而
 * 命名空间 404 = 挂载不在,才归 gate skip 管辖。playwright 对 API 请求的
 * 连接失败只经 error message 暴露 Node errno 文本(`apiRequestContext.get:
 * connect ECONNREFUSED <addr>`),没有结构化 code 字段——分型只认这个稳定
 * errno 串,其余连接失败(ECONNRESET/超时/证书等)不猜,原样上抛。 */
function isConnectRefused(e: unknown): boolean {
  return e instanceof Error && e.message.includes("connect ECONNREFUSED");
}

/** The gate probe: while unmounted the namespace fallback (naslo-bq0m)
 * answers a typed 404 JSON envelope; the mounted Photos face answers 200
 * JSON (timeline buckets for the storageState session). Status-first
 * discrimination — a bare content-type probe would read the fallback's
 * JSON as "mounted" (the regression this gate fixes). */
async function photosMounted(req: APIRequestContext): Promise<boolean> {
  const res = await req.get("/api/photos/timeline/buckets");
  const ct = res.headers()["content-type"] ?? "";
  return res.ok() && ct.includes("application/json");
}

test.describe("Photos App (gated on the /api/photos mount)", () => {
  // 定位约定(本仓 e2e 既有惯例,files-acceptance 全同款):App 内部
  // testid 一律 id 无关前缀定位。Photos 从不是 w1——fresh login 默认
  // 落一个 Dashboard 窗口(qna/07 §A1,desktop.ts auto-open),Photos
  // 的 winId 随打开序漂移,硬编码 -w1 是 gated 时代从未真跑过的隐患。
  let mounted = false;

  test.beforeAll(async () => {
    // 地址/会话事实取自 instances.ts(naslo-fg66):原硬编码
    // 127.0.0.1:7431 与 .e2e-data/state.json 绕过 NASLO_E2E_DESKTOP_ADDR/
    // _DATA 覆写——覆写运行时探活打在无监听的默认端口上(ECONNREFUSED
    // 0ms 红),7431 被他树占用时更会拿别树 harness 探活,instances.ts
    // 文件头要 kill 的跨树 reuseExistingServer 污染因此复活。
    const ctx = await playwrightRequest.newContext({
      baseURL: `https://${desktopInstance.addr}`,
      ignoreHTTPSErrors: true,
      storageState: `${desktopInstance.data}/state.json`,
    });
    try {
      mounted = await photosMounted(ctx);
    } catch (e) {
      if (isConnectRefused(e)) {
        throw new Error(
          `photos gate: 实例不在 — connect ECONNREFUSED at https://${desktopInstance.addr} ` +
            "(desktopInstance.addr; webServer/global-setup failure, not a /api/photos mount question)",
        );
      }
      throw e;
    } finally {
      await ctx.dispose();
    }
  });

  test("timeline renders buckets and opens the asset viewer", async ({ page }) => {
    test.skip(!mounted, "GATE: the runtime probe saw no /api/photos face on this instance (namespace 404) — the route family IS mounted in the production assembly (cmd/nasd/wiring.go openRoutes, CSRFMiddleware-wrapped) and in the harness behind NASLO_E2E_PHOTOS=1 (cmd/nasd-e2e/photos.go); a skip here means the instance under test was started without the photos face. See the suite-level gate comment.");
    await openPhotos(page);
    const firstCell = page.locator('[data-testid^="photos-cell-"]').first();
    await expect(firstCell).toBeVisible();
    // 资产加载完成的单元格才携带点击处理器(renderCell 在桶资产未落地
    // 时渲染无 img 无 handler 的占位按钮):先等 img 到位再点——等的是
    // 产品事实(首桶资产加载完成),不是竞态掩护。
    await expect(firstCell.locator("img")).toBeVisible();
    await firstCell.click();
    await expect(page.locator('[data-testid^="photos-viewer-"]').first()).toBeVisible();
    await page.locator('[data-testid^="photos-viewer-close-"]').first().click();
    await expect(page.locator('[data-testid^="photos-viewer-"]').first()).toBeHidden();
  });

  test("upload interruption is never faked; the queue shows the honest stop and retry completes", async ({ page }) => {
    test.skip(!mounted, "GATE: the runtime probe saw no /api/photos face on this instance — see the suite-level gate comment.");
    await openPhotos(page);

    // Deterministic gate: hold the asset upload POST until we unroute
    // (the check POST — /uploads/check — is a different path and passes).
    await page.route("**/api/photos/uploads*", async () => {
      await new Promise<void>(() => {}); // hang until unroute
    });

    await page.setInputFiles('[data-testid^="photos-upload-input-"]', {
      name: "beach.jpg",
      mimeType: "image/jpeg",
      buffer: Buffer.from("not really a jpeg, but the wire face does not parse bytes"),
    });
    await expect(page.locator('[data-testid^="photos-upload-state-"]').first()).toHaveText(/Uploading/i);

    // Stop mid-flight: honest "Stopped", never "Completed".
    await page.locator('[data-testid^="photos-upload-stop-"]').first().click();
    await expect(page.locator('[data-testid^="photos-upload-state-"]').first()).toHaveText(/Stopped/i);

    // Release the wire; retry re-enters at checking (the asset is the
    // atomic retry unit) and completes against the REAL backend.
    await page.unroute("**/api/photos/uploads*");
    await page.locator('[data-testid^="photos-upload-retry-"]').first().click();
    await expect(page.locator('[data-testid^="photos-upload-state-"]').first()).toHaveText(/Completed/i);
  });

  test("favorites lists the server's favorite=true search", async ({ page }) => {
    test.skip(!mounted, "GATE: the runtime probe saw no /api/photos face on this instance — see the suite-level gate comment.");
    await openPhotos(page);
    await page.locator('[data-testid^="photos-tab-favorites-"]').first().click();
    await expect(page.locator('[data-testid^="photos-grid-favorites-"]').first()).toBeVisible();
  });

  test("trash states its honest scope and refuses unconfirmed empty", async ({ page }) => {
    test.skip(!mounted, "GATE: the runtime probe saw no /api/photos face on this instance — see the suite-level gate comment.");
    await openPhotos(page);
    await page.locator('[data-testid^="photos-tab-trash-"]').first().click();
    await expect(page.locator('[data-testid^="photos-scope-trash-"]').first()).toBeVisible();
    await page.locator('[data-testid^="photos-trash-empty-"]').first().click();
    // Strong tier: the typed-name gate stands between the click and the
    // wire; dismissing leaves the trash untouched.
    await expect(page.getByTestId("confirm-dialog")).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(page.getByTestId("confirm-dialog")).toBeHidden();
  });

  /* ------------------------------------------------------------------- */
  /* naslo-imqf ①:解除 gated skip 后的两条真浏览器腿。                    */
  /*                                                                      */
  /* 共同的罐头世界事实(cmd/nasd-e2e/photos.go):6 个月度桶               */
  /* ("2026-01".."2026-06")× 每桶 120 资产——全量 720 单元格,真实窗口      */
  /* 恒只渲染其中一小片,虚拟化的「懒加载+窗口有界」因此可断言。          */
  /* ------------------------------------------------------------------- */

  test("scrolling the timeline lazy-loads only the buckets that enter the window", async ({ page }) => {
    test.skip(!mounted, "GATE: the runtime probe saw no /api/photos face on this instance — see the suite-level gate comment.");
    const requested = watchBucketRequests(page);
    // naslo-n4tn:缩略网络响应到达集,首访腿的确定性锚(回程缓存复用
    // 不产生网络事件,回程腿不锚这里——见 expectCellImageDecoded)。
    const thumbnailsArrived = watchThumbnailResponses(page);

    await openPhotos(page);
    const scroller = page.locator('[data-testid^="photos-timeline-"]').first();
    await expect(scroller).toBeVisible();

    // 首窗口:只首桶(±缓冲)进入渲染窗口——懒加载的 wire 证据是「没有
    // 把 6 个桶一次拉全」。首格断言走确定性三段(naslo-n4tn):桶资产
    // 落地重绘 → 该格缩略网络响应到达 → img 解码完成且可见;裸
    // toBeVisible 只查非空 bounding box,等的是「img 进 DOM」,对「桶
    // 往返 + 重绘 + 缩略加载」管线是墙钟竞速(全量并行下 5s 实测超时)。
    await expectCellThumbnailDelivered(page, "photos-cell-2026-01-0", thumbnailsArrived);
    const early = [...new Set(requested)];
    expect(early.length, `initial window must not fetch all buckets (got ${early.join(",")})`).toBeLessThanOrEqual(2);
    expect(early.length).toBeGreaterThanOrEqual(1);

    // 逐步扫过全列(零步进跳越):懒加载契约是「窗口进入才拉取」——
    // 大步跳越按设计会跳过中间桶(实测 2026-02 在跳滚下正确地未被拉取),
    // 全覆盖断言必须让每个桶的窗口都被进入。每步后渲染行数有界(窗口
    // ±缓冲,远小于全量 6 桶 × ceil(120/cols) 行)。
    for (let i = 0; i < 40; i++) {
      const atEnd = await scroller.evaluate((el) => {
        if (el.scrollTop >= el.scrollHeight - el.clientHeight - 4) return true;
        el.scrollTop += 700;
        return false;
      });
      if (atEnd) break;
      await page.waitForTimeout(120);
      const rendered = await page.locator(".photos-timeline-row").count();
      expect(rendered, "virtualized window stays bounded while traversing").toBeLessThan(40);
    }
    await expect
      .poll(() => [...new Set(requested)].sort().join(","), { timeout: 15_000 })
      .toBe("2026-01,2026-02,2026-03,2026-04,2026-05,2026-06");
    // naslo-n4tn:尾桶断言钉到具体单元格 2026-06-119(原 `.first()` 只钉
    // 「窗口里任一 2026-06 格」),等待条件同上——缩略网络响应到达 +
    // 解码完成 + 可见,而非首格裸可见竞速。
    await expectCellThumbnailDelivered(page, "photos-cell-2026-06-119", thumbnailsArrived);
    await assertPartition(page);

    // naslo-efpt: return trips must reconstruct both ends from the bucket
    // cache without duplicate bucket reads or retaining the whole DOM.
    // 回程腿的确定性条件(naslo-n4tn):桶数据在内存缓存、缩略字节在
    // 浏览器 HTTP 缓存(罐头逐字回放上游 max-age=86400 硬缓存词形)——
    // 实测缓存复用不产生任何网络事件,waitForResponse 永不到达;唯一
    // 要等的是「窗口重绘把 img 重新挂上并完成解码」,即元素加载态。
    const loadedRequests = requested.length;
    for (let round = 0; round < 3; round++) {
      await scroller.evaluate((el) => { el.scrollTop = 0; });
      await expectCellImageDecoded(page, "photos-cell-2026-01-0");
      expect(await page.locator(".photos-timeline-row").count()).toBeLessThan(40);
      await assertPartition(page);
      await scroller.evaluate((el) => { el.scrollTop = el.scrollHeight; });
      await expectCellImageDecoded(page, "photos-cell-2026-06-119");
      expect(await page.locator(".photos-timeline-row").count()).toBeLessThan(40);
      await assertPartition(page);
    }
    expect(requested).toHaveLength(loadedRequests);
  });

  test("adjacent cell rows keep the vertical gap equal to the horizontal gap (naslo-09in)", async ({ page }) => {
    test.skip(!mounted, "GATE: the runtime probe saw no /api/photos face on this instance — see the suite-level gate comment.");
    // 修前推算:.photos-timeline-row 160px border-box − 4px 顶 pad = 156
    // 可用,160 单元格溢出 4px;下一行 cell 顶 = 本行 cell 底 → 纵向
    // 间距 0,横向 gap 4px——网格视觉不对称,且溢出压入后续 header 行
    // 顶部。修后行高 164(布局数学吸收垂直项):相邻两行 cell 的
    // boundingBox 纵向间距 == 横向间距(== TIMELINE_ROW_VPAD_PX,即 CSS
    // --naslo-space-1)。首桶 120 资产 ≥ 2×cols,前两行必满行。
    await openPhotos(page);
    await expect(page.locator('[data-testid="photos-cell-2026-01-0"] img')).toBeVisible();
    const gaps = await page.evaluate(() => {
      const scroller = document.querySelector<HTMLElement>('[data-testid^="photos-timeline-"]');
      if (scroller === null) throw new Error("timeline scroller not found");
      const firstRow = scroller.querySelector<HTMLElement>(".photos-timeline-row");
      if (firstRow === null) throw new Error("no cell row rendered");
      const cols = firstRow.querySelectorAll(".photos-cell").length;
      const box = (flatIndex: number): DOMRect => {
        const tb = "2026-01";
        const el = scroller.querySelector<HTMLElement>(`[data-testid="photos-cell-${tb}-${String(flatIndex)}"]`);
        if (el === null) throw new Error(`cell ${tb}-${String(flatIndex)} not rendered`);
        return el.getBoundingClientRect();
      };
      const a = box(0);
      const right = box(1);
      const below = box(cols);
      return {
        cols,
        horizontal: right.left - (a.left + a.width),
        vertical: below.top - (a.top + a.height),
      };
    });
    // 满行才有横向间距可言(首桶 120 资产,容器宽度下 cols ≥ 2)。
    expect(gaps.cols).toBeGreaterThanOrEqual(2);
    // 纵向间距 == 横向间距(亚像素容差 0.5px;两者都应为 4px)。
    expect(Math.abs(gaps.vertical - gaps.horizontal)).toBeLessThan(0.5);
    expect(gaps.vertical).toBeGreaterThan(0);
  });

  test("resizing the window re-partitions the grid and repaints stay bounded (naslo-zto9 real-browser leg)", async ({ page }) => {
    test.skip(!mounted, "GATE: the runtime probe saw no /api/photos face on this instance — see the suite-level gate comment.");

    // 画笔计数:包装 Element.prototype.replaceChildren,只统计时间线
    // sizer 上的调用(唯一 paint 出口,timelineGrid.ts paint())。泄漏的
    // 僵尸虚拟izer(naslo-zto9)各自持有 scroll 监听与 ResizeObserver——
    // 一次宽度变化/跨行滚动触发 1+K 次 paint;存活单实例恒恰好 1 次。
    await page.addInitScript(() => {
      const orig = Element.prototype.replaceChildren;
      const w = window as typeof window & { __sizerPaints?: number };
      w.__sizerPaints = 0;
      Element.prototype.replaceChildren = function (...args: Parameters<typeof orig>) {
        if ((this as HTMLElement).classList?.contains("photos-timeline-sizer")) {
          w.__sizerPaints = (w.__sizerPaints ?? 0) + 1;
        }
        return orig.apply(this, args);
      };
    });

    // 慢桶响应:bucket 加载完成触发的 refresh() 落进「宽度已变、RO 回调
    // 未送达」窗口的机会被放大——zto9 重入窗口的构造条件(确定性重进该
    // 窗口属 FakeRO 单测的管辖;真浏览器腿钉的是结果不变量)。
    await page.route("**/api/photos/timeline/bucket*", async (route) => {
      await page.waitForTimeout(120);
      await route.continue();
    });

    // 最大化 Photos 窗口(desktop-shell 同款操纵):时间线容器的宽度
    // 随视口走——浮动窗口的几何不随视口变,空改视口不构成容器 resize。
    await openPhotos(page);
    const photosWindow = page.locator(".window", {
      has: page.locator('[data-testid^="app-photos-"]'),
    });
    await photosWindow.locator('[data-testid^="window-maximize-"]').click();
    await expect(photosWindow).toHaveAttribute("data-status", "maximized");

    const scroller = page.locator('[data-testid^="photos-timeline-"]').first();
    await expect(scroller).toBeVisible();
    await page.setViewportSize({ width: 1100, height: 720 });
    await expect(page.locator('[data-testid="photos-cell-2026-01-0"] img')).toBeVisible();
    await assertPartition(page);

    const paints = (): Promise<number> =>
      page.evaluate(() => (window as typeof window & { __sizerPaints?: number }).__sizerPaints ?? 0);

    // 重入窗口 ×3:桶响应还在路上时改宽度;每次 paint 落地后(naslo-rfdr:
    // expect.poll 取代固定 sleep——慢 CI 上 RO 回调晚到不再假红)分区不变量
    // 仍成立(行单元格数 == 现列数、sizer == 布局数学)。修复后被顶替实例
    // 自拆,这些窗口无害;泄漏实现逐次留下僵尸监听者。这里不钉精确计数:
    // 重入窗口内桶响应触发的 refresh() 是合法的额外 paint,「每次宽度变化
    // 恰好 1 次」的僵尸不变量由下方静置态两腿精确钉住。
    for (const width of [880, 1320, 980]) {
      const beforeWidth = await paints();
      await page.setViewportSize({ width, height: 720 });
      await expect
        .poll(() => paints(), { message: `the ${width}px resize's paint landed (RO callback observed, not a fixed sleep)` })
        .toBeGreaterThanOrEqual(beforeWidth + 1);
      await assertPartition(page);
    }

    // 跨行滚动一次 → 存活单实例恰好 1 次 paint(静置态:无新桶加载,
    // 无 refresh 叠加;僵尸实例会在同一次滚动上各画各的)。
    const beforeScroll = await paints();
    await scroller.evaluate((el) => {
      el.scrollTop += 480;
    });
    await expect
      .poll(() => paints(), { message: "one range-crossing scroll paints exactly once (a leaked zombie would add its own paint)" })
      .toBe(beforeScroll + 1);

    // 宽度微调(RO 的宽度专属显式重报路径)→ 同样恰好 1 次 paint。
    const beforeResize = await paints();
    await page.setViewportSize({ width: 1180, height: 720 });
    await expect
      .poll(() => paints(), { message: "one width resize repaints exactly once" })
      .toBe(beforeResize + 1);

    // 终态分区不变量(列数漂移后的行分区与 sizer 同一数学)。
    await assertPartition(page);
  });
});

/** goto 根页,带瞬态重试(naslo-j95q,files-acceptance gotoRoot 同形):
 * 同机集成测试滚动建删容器的 netlink 风暴触发 Chromium socket pool
 * flush,goto 报 ERR_NETWORK_CHANGED / 次生导航竞态——仅对这两类各按
 * 递进退避重试并大声留痕;断言失败绝不重试。 */
const GOTO_TRANSIENT = ["ERR_NETWORK_CHANGED", "interrupted by another navigation"];

/** Opens the Photos app through the launcher (desktop e2e convention). */
async function openPhotos(page: Page): Promise<void> {
  for (let attempt = 1; ; attempt++) {
    try {
      await page.goto("/");
      break;
    } catch (e) {
      const msg = String(e);
      if (attempt >= 3 || !GOTO_TRANSIENT.some((t) => msg.includes(t))) throw e;
      console.warn(`photos: goto attempt ${attempt} hit transient (${msg.split("\n")[0]?.slice(0, 100)}); retrying`);
      await page.waitForTimeout(250 * attempt);
    }
  }
  await expect(page.getByTestId("desktop")).toBeVisible();
  await page.getByTestId("launcher-button").click();
  await page.getByTestId("launcher-app-photos").click();
  await expect(page.locator('[data-testid^="app-photos-"]').first()).toBeVisible();
}

/* --------------------------------------------------------------------- */
/* naslo-imqf ① 两条腿的共享取证 helper(测试在 describe 内;helper 不     */
/* 触碰 gated 词,留在模块层)。                                          */
/* --------------------------------------------------------------------- */

/** 收集 timeline/bucket 请求的 timeBucket 参数(懒加载 wire 证据)。 */
function watchBucketRequests(page: Page): string[] {
  const requested: string[] = [];
  page.on("request", (r) => {
    const u = new URL(r.url());
    if (u.pathname === "/api/photos/timeline/bucket") {
      requested.push(u.searchParams.get("timeBucket") ?? "");
    }
  });
  return requested;
}

/** 收集 timeline 缩略应答的资产 id(naslo-n4tn):「缩略网络响应到达」的
 * wire 证据,资产 id 从 URL 段取(uuid 词形,无需解码)。词形边界:罐头
 * 缩略应答带上游硬缓存词形(Cache-Control max-age=86400,cmd/nasd-e2e/
 * photos.go ServePhotosThumbnail 逐字回放),回程重挂的 img 从浏览器缓存
 * 复用——实测缓存复用不产生任何网络事件,本收集器只钉「首次拉取」的
 * 到达;回程腿的确定性条件在元素加载态(expectCellImageDecoded)。 */
function watchThumbnailResponses(page: Page): Set<string> {
  const arrived = new Set<string>();
  page.on("response", (r) => {
    const m = r.url().match(/\/api\/photos\/assets\/([^/?#]+)\/thumbnail/);
    if (m !== null && m[1] !== undefined) arrived.add(m[1]);
  });
  return arrived;
}

/** naslo-n4tn 首访腿的确定性三段等待:① 单元格的 data-asset-id(占位格
 * 无此属性——renderCell 只在桶资产落地后与 img 同帧写入,photosApp.ts);
 * ② 该资产的缩略网络响应到达(见 watchThumbnailResponses);③ img 解码
 * 完成且可见。每段都是确定性条件,替代裸 toBeVisible 对「桶网络往返 +
 * 重绘 + 缩略加载」管线的墙钟竞速;15s 预算沿用本测试既有负载词表
 * (naslo-j95q 纪律:挂起类给负载预算,断言语义不放宽、retries=0 不变)。 */
async function expectCellThumbnailDelivered(page: Page, cellTestId: string, arrived: Set<string>): Promise<void> {
  await expect
    .poll(async () => {
      const assetId = await page.locator(`[data-testid="${cellTestId}"]`).getAttribute("data-asset-id");
      if (assetId === null) return `pending: ${cellTestId} has no data-asset-id (bucket assets not landed)`;
      return arrived.has(assetId) ? "ok" : `pending: thumbnail response of ${assetId} not arrived`;
    }, {
      message: `${cellTestId} 缩略网络响应到达(桶资产落地重绘 + 该资产缩略 GET 应答)`,
      timeout: 15_000,
    })
    .toBe("ok");
  await expectCellImageDecoded(page, cellTestId);
}

/** naslo-n4tn 的「完成渲染」段(首访腿与回程腿共用):img.complete &&
 * naturalWidth>0 是缩略字节已到该元素并解码完成的元素内事实,比
 * toBeVisible(只查非空 bounding box;实测 CSS width/height:100% 下未
 * 加载也有盒)严格更强。回程腿只需此段:桶数据在内存缓存、缩略字节在
 * HTTP 缓存,实测缓存复用不产生网络事件,唯一要等的就是重绘重挂 + 解码。
 * 15s 预算同上,语义不放宽。 */
async function expectCellImageDecoded(page: Page, cellTestId: string): Promise<void> {
  const img = page.locator(`[data-testid="${cellTestId}"] img`);
  await expect
    .poll(async () => {
      if ((await img.count()) === 0) return false;
      return await img.evaluate((el) => {
        const im = el as HTMLImageElement;
        return im.complete && im.naturalWidth > 0;
      });
    }, {
      message: `${cellTestId} img 解码完成(complete && naturalWidth>0)`,
      timeout: 15_000,
    })
    .toBe(true);
  await expect(img).toBeVisible();
}

/** 时间线布局读数(一帧快照)。 */
interface PartitionRead {
  width: number;
  cols: number[];
  sizerHeight: string;
}

function readPartition(page: Page): Promise<PartitionRead> {
  return page.evaluate(() => {
    const scroller = document.querySelector<HTMLElement>('[data-testid^="photos-timeline-"]');
    if (scroller === null) throw new Error("timeline scroller not found");
    const rows = [...scroller.querySelectorAll<HTMLElement>(".photos-timeline-row")];
    const sizer = scroller.querySelector<HTMLElement>(".photos-timeline-sizer");
    return {
      width: scroller.clientWidth,
      cols: [...new Set(rows.map((r) => r.children.length))].sort((a, b) => a - b),
      sizerHeight: sizer?.style.height ?? "",
    };
  });
}

/** 时间线布局的纯断言(settle 版):每行单元格数 == 现列数(漂移即红),
 * sizer 总高 == 确定性布局数学(表头 32px + ceil(count/cols) 行 ×
 * (cellPx + TIMELINE_ROW_VPAD_PX)——行高吸收 CSS 4px 顶 padding,
 * naslo-09in)。几何变化后的重画经 ResizeObserver 在下一渲染帧送达——
 * 裸读会与它竞速(实测红:clientWidth 已新、行分区仍旧),所以不变量在
 * 有界窗口内轮询到成立为止;超时红带现场诊断。 */
async function assertPartition(page: Page): Promise<void> {
  await expect
    .poll(async () => {
      const got = await readPartition(page);
      const cols = Math.max(1, Math.floor((got.width - TIMELINE_ROW_PAD_PX + TIMELINE_ROW_GAP_PX) / (PHOTOS_CELL_PX + TIMELINE_ROW_GAP_PX)));
      const wantSizer = `${String(6 * (TIMELINE_HEADER_ROW_PX + Math.ceil(120 / cols) * (PHOTOS_CELL_PX + TIMELINE_ROW_VPAD_PX)))}px`;
      const ok = got.cols.length === 1 && got.cols[0] === cols && got.sizerHeight === wantSizer;
      return ok ? "ok" : `rows=${got.cols.join("/")} want=${cols} width=${got.width} sizer=${got.sizerHeight} want=${wantSizer}`;
    }, { timeout: 5_000 })
    .toBe("ok");
}
