/*
 * Player chain tests (naslo-6xx.6.1, §5.7–§5.9). The wire pins live in
 * api/media.test.ts; these pin the PLAYER's behavior on that contract:
 *
 *   - prepare reports the browser capability profile (containers/codecs/
 *     hls=false/maxBitrate=0) and the requested resume startTimeTicks;
 *   - the plan's resourceUrl (a Naslo ticket route) rides VERBATIM into
 *     <video src> — Range/206 is the element's native behavior against
 *     the gateway;
 *   - loadedmetadata seeks the element to the resume target and reports
 *     start with the plan's playSessionId + playMethod;
 *   - pause/play/volumechange and the 10s cadence report progress with
 *     the element's live position;
 *   - teardown reports stop with the final position and stops reporting;
 *   - a prepare refusal renders the server's answer verbatim; a media
 *     element error renders the player error copy with the browser's
 *     MediaError code verbatim.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderPlayerView, PROGRESS_INTERVAL_MS, playerCapabilities } from "./playerView.ts";
import { ticksToSeconds } from "./format.ts";
import { t } from "../../i18n.ts";
import { formatRefusal } from "../../ui/refusal.ts";

const fetchMock = vi.fn<(input: unknown, init?: RequestInit) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

type FetchCall = { url: string; init: RequestInit };
function calls(): FetchCall[] {
  return fetchMock.mock.calls.map((c) => ({ url: String(c[0]), init: (c[1] ?? {}) as RequestInit }));
}
function bodies(url: string): Array<Record<string, unknown>> {
  return calls()
    .filter((c) => c.url === url)
    .map((c) => JSON.parse(String(c.init.body)) as Record<string, unknown>);
}

/** First reported body for `url`, failing loudly when absent (never an
 * undefined-index silent assertion). */
function firstBody(url: string): Record<string, unknown> {
  const b = bodies(url)[0];
  if (b === undefined) throw new Error(`no request body recorded for ${url}`);
  return b;
}

function byTestId(id: string): HTMLElement {
  const node = document.querySelector(`[data-testid="${id}"]`);
  if (node === null) throw new Error(`no [data-testid="${id}"]`);
  return node as HTMLElement;
}

async function until(cond: () => boolean, what: string): Promise<void> {
  const deadline = Date.now() + 5000;
  for (;;) {
    let ok = false;
    try {
      ok = cond();
    } catch {
      ok = false;
    }
    if (ok) return;
    if (Date.now() > deadline) throw new Error(`timeout waiting for ${what}`);
    await new Promise((r) => setTimeout(r, 5));
  }
}

const PLAN = { playSessionId: "ps-42", method: "DirectPlay", resourceUrl: "/api/media/resources/tkt-9" };
const ITEM = {
  id: "p1", name: "Feature", type: "Movie", mediaType: "Video", isFolder: false,
  played: false, isFavorite: false,
};
/** The phase-2 streams projection (media.go MediaItemView, detail face):
 * video + two audio + one subtitle, with the selector vocabulary. */
const STREAMED_ITEM = {
  ...ITEM,
  streams: [
    { index: 0, type: "Video", codec: "h264", isDefault: true, isExternal: false },
    { index: 1, type: "Audio", codec: "aac", language: "eng", displayTitle: "English - AAC - 2ch", isDefault: true, isExternal: false, channels: 2 },
    { index: 2, type: "Audio", codec: "ac3", language: "ger", displayTitle: "Deutsch - AC3 - 6ch", isDefault: false, isExternal: false, channels: 6 },
    { index: 3, type: "Subtitle", codec: "subrip", language: "ger", title: "German", isDefault: false, isExternal: true },
  ],
};

let content: HTMLElement;
let teardown: (() => void) | null = null;

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.body.innerHTML = '<div id="app"></div>';
  const app = document.getElementById("app");
  if (app === null) throw new Error("no #app");
  content = document.createElement("div");
  app.append(content);
  teardown = null;
});

afterEach(() => {
  teardown?.();
  teardown = null;
  vi.unstubAllGlobals();
});

function mountPlayer(startTicks: number): HTMLVideoElement {
  const handle = renderPlayerView(
    { winId: "w1", content, navigate: () => {}, back: () => {}, adminVisible: true },
    "p1",
    startTicks,
  );
  teardown = handle.teardown;
  return byTestId("media-player-video-w1") as HTMLVideoElement;
}

describe("prepare → stream", () => {
  it("prepares with the browser capability profile and points the video at the ticket route", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/media/items/p1") return jsonResponse(200, ITEM);
      if (url === "/api/media/playback/p1/prepare") return jsonResponse(200, PLAN);
      throw new Error(`unexpected fetch ${url}`);
    });
    const video = mountPlayer(0);
    await until(() => video.getAttribute("src") !== null, "video src");
    expect(video.getAttribute("src")).toBe("/api/media/resources/tkt-9"); // §5.8: verbatim ticket route
    const prepareBody = firstBody("/api/media/playback/p1/prepare");
    expect(prepareBody).toEqual({
      containers: ["mp4", "webm"],
      videoCodecs: ["h264", "vp9", "av01"],
      audioCodecs: ["aac", "opus", "mp3", "flac"],
      hls: false,
      subtitleFormats: [],
      // The live viewport is reported (jsdom's 1024x768), never a guess.
      maxWidth: window.innerWidth,
      maxHeight: window.innerHeight,
      maxBitrate: 0,
      maxAudioChannels: 2,
      startTimeTicks: 0,
    });
  });

  it("seeks to the resume target on loadedmetadata and reports start with the plan session", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/media/items/p1") return jsonResponse(200, ITEM);
      if (url === "/api/media/playback/p1/prepare") return jsonResponse(200, PLAN);
      throw new Error(`unexpected fetch ${url}`);
    });
    const video = mountPlayer(600_000_000); // 60s resume target
    await until(() => video.getAttribute("src") !== null, "video src");
    video.dispatchEvent(new Event("loadedmetadata"));
    await until(() => bodies("/api/media/playback/p1/start").length > 0, "start report");
    expect(video.currentTime).toBe(ticksToSeconds(600_000_000));
    const startBody = firstBody("/api/media/playback/p1/start");
    expect(startBody["playSessionId"]).toBe("ps-42");
    expect(startBody["playMethod"]).toBe("DirectPlay");
    expect(startBody["positionTicks"]).toBe(600_000_000);
    // isPaused mirrors the element's ACTUAL state (jsdom never autoplays):
    // the report never claims playback the element is not in.
    expect(startBody["isPaused"]).toBe(video.paused);
  });

  it("reports progress on pause/play/volumechange from the element's live position", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/media/items/p1") return jsonResponse(200, ITEM);
      if (url === "/api/media/playback/p1/prepare") return jsonResponse(200, PLAN);
      if (url.startsWith("/api/media/playback/p1/")) return new Response(null, { status: 204 });
      throw new Error(`unexpected fetch ${url}`);
    });
    const video = mountPlayer(0);
    await until(() => video.getAttribute("src") !== null, "video src");
    video.dispatchEvent(new Event("loadedmetadata"));
    await until(() => bodies("/api/media/playback/p1/start").length > 0, "start report");

    video.dispatchEvent(new Event("pause"));
    await until(() => bodies("/api/media/playback/p1/progress").length > 0, "progress report");
    const progress = firstBody("/api/media/playback/p1/progress");
    expect(progress["playSessionId"]).toBe("ps-42");
    expect(progress["isPaused"]).toBe(true); // jsdom default paused state
    expect(typeof progress["positionTicks"]).toBe("number");
  });

  it("reports the live seek position immediately on seeked", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/media/items/p1") return jsonResponse(200, ITEM);
      if (url === "/api/media/playback/p1/prepare") return jsonResponse(200, PLAN);
      if (url.startsWith("/api/media/playback/p1/")) return new Response(null, { status: 204 });
      throw new Error(`unexpected fetch ${url}`);
    });
    const video = mountPlayer(0);
    await until(() => video.getAttribute("src") !== null, "video src");
    video.dispatchEvent(new Event("loadedmetadata"));
    await until(() => bodies("/api/media/playback/p1/start").length > 0, "start report");

    Object.defineProperty(video, "currentTime", { configurable: true, value: 42.75 });
    video.dispatchEvent(new Event("seeked"));
    await until(() => bodies("/api/media/playback/p1/progress").length > 0, "seek progress report");
    expect(firstBody("/api/media/playback/p1/progress")).toMatchObject({
      playSessionId: "ps-42",
      positionTicks: 427_500_000,
    });
  });

  it("sends one keepalive stop on pagehide even when teardown follows", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/media/items/p1") return jsonResponse(200, ITEM);
      if (url === "/api/media/playback/p1/prepare") return jsonResponse(200, PLAN);
      if (url.startsWith("/api/media/playback/p1/")) return new Response(null, { status: 204 });
      throw new Error(`unexpected fetch ${url}`);
    });
    const video = mountPlayer(0);
    await until(() => video.getAttribute("src") !== null, "video src");
    video.dispatchEvent(new Event("loadedmetadata"));
    await until(() => bodies("/api/media/playback/p1/start").length > 0, "start report");

    window.dispatchEvent(new Event("pagehide"));
    teardown?.();
    await until(() => bodies("/api/media/playback/p1/stop").length > 0, "pagehide stop");
    expect(bodies("/api/media/playback/p1/stop")).toHaveLength(1);
    const stopCall = calls().find((call) => call.url === "/api/media/playback/p1/stop");
    expect(stopCall?.init.keepalive).toBe(true);
    expect(firstBody("/api/media/playback/p1/stop")["playSessionId"]).toBe("ps-42");
  });

  it("stops a prepared session when teardown precedes loadedmetadata", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/media/items/p1") return jsonResponse(200, ITEM);
      if (url === "/api/media/playback/p1/prepare") return jsonResponse(200, PLAN);
      if (url.startsWith("/api/media/playback/p1/")) return new Response(null, { status: 204 });
      throw new Error(`unexpected fetch ${url}`);
    });
    const video = mountPlayer(0);
    await until(() => video.getAttribute("src") !== null, "prepared video src");

    teardown?.();
    await until(() => bodies("/api/media/playback/p1/stop").length > 0, "prepared session stop");
    expect(bodies("/api/media/playback/p1/start")).toEqual([]);
    expect(firstBody("/api/media/playback/p1/stop")["playSessionId"]).toBe("ps-42");
  });

  it("captures the playback position before teardown clears the source", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/media/items/p1") return jsonResponse(200, ITEM);
      if (url === "/api/media/playback/p1/prepare") return jsonResponse(200, PLAN);
      if (url.startsWith("/api/media/playback/p1/")) return new Response(null, { status: 204 });
      throw new Error(`unexpected fetch ${url}`);
    });
    const video = mountPlayer(0);
    await until(() => video.getAttribute("src") !== null, "video src");
    video.dispatchEvent(new Event("loadedmetadata"));
    await until(() => bodies("/api/media/playback/p1/start").length > 0, "start report");

    Object.defineProperty(video, "currentTime", { configurable: true, value: 42.75 });
    const removeAttribute = video.removeAttribute.bind(video);
    vi.spyOn(video, "removeAttribute").mockImplementation((name) => {
      if (name === "src") Object.defineProperty(video, "currentTime", { configurable: true, value: 0 });
      removeAttribute(name);
    });

    teardown?.();
    await until(() => bodies("/api/media/playback/p1/stop").length > 0, "teardown stop");
    expect(firstBody("/api/media/playback/p1/stop")).toMatchObject({
      playSessionId: "ps-42",
      positionTicks: 427_500_000,
    });
  });

  it("reports progress on the 10s cadence and stop on teardown, then goes silent", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/media/items/p1") return jsonResponse(200, ITEM);
      if (url === "/api/media/playback/p1/prepare") return jsonResponse(200, PLAN);
      if (url.startsWith("/api/media/playback/p1/")) return new Response(null, { status: 204 });
      throw new Error(`unexpected fetch ${url}`);
    });
    expect(PROGRESS_INTERVAL_MS).toBe(10_000);
    // Fake ONLY intervals (the initial load awaits use real setTimeout).
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    const video = mountPlayer(0);
    await until(() => video.getAttribute("src") !== null, "video src");
    video.dispatchEvent(new Event("loadedmetadata"));
    await until(() => bodies("/api/media/playback/p1/start").length > 0, "start report");

    try {
      await vi.advanceTimersByTimeAsync(PROGRESS_INTERVAL_MS);
      expect(bodies("/api/media/playback/p1/progress").length).toBeGreaterThanOrEqual(1);

      teardown?.();
      const stopCount = () => bodies("/api/media/playback/p1/stop").length;
      // The stop report is fired (best-effort) at teardown.
      await vi.advanceTimersByTimeAsync(0);
      expect(stopCount()).toBe(1);
      const stopBody = firstBody("/api/media/playback/p1/stop");
      expect(stopBody["playSessionId"]).toBe("ps-42");

      // Silent afterwards: the cadence died with the teardown.
      const progressCount = bodies("/api/media/playback/p1/progress").length;
      await vi.advanceTimersByTimeAsync(PROGRESS_INTERVAL_MS * 3);
      expect(bodies("/api/media/playback/p1/progress").length).toBe(progressCount);
      expect(stopCount()).toBe(1);
    } finally {
      vi.useRealTimers();
      // afterEach also tears down; make it a no-op for this test.
      teardown = null;
    }
  });
});

describe("prepare abort pins (naslo-6xx.28)", () => {
  /** A prepare route that never answers on its own; records every
   * request's AbortSignal and hands back the resolver for call N. */
  function hangingPrepareWire(): {
    signals: Array<AbortSignal | null | undefined>;
    resolvers: Array<(response: Response) => void>;
  } {
    const signals: Array<AbortSignal | null | undefined> = [];
    const resolvers: Array<(response: Response) => void> = [];
    fetchMock.mockImplementation(async (input, init) => {
      const url = String(input);
      if (url === "/api/media/items/p1") return jsonResponse(200, ITEM);
      if (url === "/api/media/playback/p1/prepare") {
        const signal = (init as RequestInit | undefined)?.signal;
        signals.push(signal);
        return new Promise<Response>((resolve, reject) => {
          resolvers.push(resolve);
          signal?.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")));
        });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    return { signals, resolvers };
  }

  it("aborts an in-flight prepare on teardown; no refusal is rendered for it", async () => {
    const { signals } = hangingPrepareWire();
    mountPlayer(0);
    await until(() => signals.length >= 1, "prepare in flight");
    teardown?.();
    teardown = null; // afterEach's teardown would be a guarded no-op anyway
    // The abandoned prepare is aborted at the transport, not merely
    // discarded by seq — and its rejection renders nothing: the slot's
    // verbatim alert line (media-player-error testid) never comes into
    // being (naslo-0wfp: the slot itself carries no testid).
    expect(signals[0]?.aborted).toBe(true);
    expect(document.querySelector('[data-testid="media-player-error-w1"]')).toBeNull();
  });

  it("a quality switch aborts the superseded in-flight prepare; the late old plan never takes over", async () => {
    const { signals, resolvers } = hangingPrepareWire();
    const video = mountPlayer(0);
    await until(() => signals.length >= 1, "first prepare in flight");
    // Quality switch while the first prepare is still on the wire.
    const quality = byTestId("media-player-quality-w1") as HTMLSelectElement;
    quality.value = "4000000";
    quality.dispatchEvent(new Event("change"));
    resolvers[1]?.(jsonResponse(200, { playSessionId: "ps-new", method: "DirectPlay", resourceUrl: "/api/media/resources/tkt-new" }));
    await until(() => video.getAttribute("src") === "/api/media/resources/tkt-new", "new session src");
    // The superseded request is aborted at the transport…
    expect(signals[0]?.aborted).toBe(true);
    // …so the OLD plan arriving late cannot take the element over.
    resolvers[0]?.(jsonResponse(200, { playSessionId: "ps-old", method: "Transcode", resourceUrl: "/api/media/resources/tkt-old" }));
    await new Promise((r) => setTimeout(r, 20));
    expect(video.getAttribute("src")).toBe("/api/media/resources/tkt-new");
  });
});

describe("error handling", () => {
  it("renders a prepare refusal verbatim in place", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/media/items/p1") return jsonResponse(200, ITEM);
      return jsonResponse(403, { error: { code: "PERMISSION_DENIED", message: "jellyfin denied the request" } });
    });
    mountPlayer(0);
    const expected = formatRefusal("PERMISSION_DENIED", "jellyfin denied the request");
    await until(() => byTestId("media-player-error-w1").textContent === expected, "verbatim refusal");
    // The wordless refusal leg rides the layered face (naslo-0wfp): the
    // mapped human message + suggested action lead, the verbatim alert
    // line keeps its original testid and bytes, the technical record
    // folds away by default (ui/refusal errorBox).
    expect(byTestId("media-player-error-w1-message").textContent).toBe(t("errmap.PERMISSION_DENIED.message"));
    expect(byTestId("media-player-error-w1-action").textContent).toBe(t("errmap.PERMISSION_DENIED.action"));
    expect((byTestId("media-player-error-w1-details") as HTMLDetailsElement).open).toBe(false);
  });

  it("renders a media element error with the browser's code verbatim", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/media/items/p1") return jsonResponse(200, ITEM);
      if (url === "/api/media/playback/p1/prepare") return jsonResponse(200, PLAN);
      throw new Error(`unexpected fetch ${url}`);
    });
    const video = mountPlayer(0);
    await until(() => video.getAttribute("src") !== null, "video src");
    // A gateway refusal AFTER the stream started surfaces through the
    // element's error path (the response is already committed).
    Object.defineProperty(video, "error", { configurable: true, value: { code: 4 } });
    video.dispatchEvent(new Event("error"));
    expect(byTestId("media-player-error-w1").textContent).toBe(`${t("media.player.error")} (code 4)`);
  });
});

describe("quality switch (mid-play re-prepare)", () => {
  it("stops the old session, re-prepares with the new maxBitrate at the live position, starts the new session", async () => {
    let prepareCount = 0;
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/media/items/p1") return jsonResponse(200, ITEM);
      if (url === "/api/media/playback/p1/prepare") {
        prepareCount += 1;
        // The second prepare (quality switch) answers with a NEW session.
        return jsonResponse(200, prepareCount === 1
          ? PLAN
          : { playSessionId: "ps-77", method: "Transcode", resourceUrl: "/api/media/resources/tkt-77" });
      }
      if (url.startsWith("/api/media/playback/p1/")) return new Response(null, { status: 204 });
      throw new Error(`unexpected fetch ${url}`);
    });
    const video = mountPlayer(0);
    await until(() => video.getAttribute("src") === PLAN.resourceUrl, "first src");
    video.dispatchEvent(new Event("loadedmetadata"));
    await until(() => bodies("/api/media/playback/p1/start").length > 0, "first start");

    // The element holds a live position; the switch resumes from it.
    Object.defineProperty(video, "currentTime", { configurable: true, value: 33 });
    video.setAttribute("data-x", "1"); // settle marker
    const quality = byTestId("media-player-quality-w1") as HTMLSelectElement;
    quality.value = "4000000";
    quality.dispatchEvent(new Event("change"));

    await until(() => video.getAttribute("src") === "/api/media/resources/tkt-77", "second src");
    // One stop for the OLD session, then the re-prepare carries the new
    // maxBitrate and the live position as startTimeTicks.
    const stopBody = firstBody("/api/media/playback/p1/stop");
    expect(stopBody["playSessionId"]).toBe("ps-42");
    await until(() => bodies("/api/media/playback/p1/prepare").length >= 2, "second prepare");
    const secondPrepare = bodies("/api/media/playback/p1/prepare")[1];
    if (secondPrepare === undefined) throw new Error("no second prepare recorded");
    expect(secondPrepare["maxBitrate"]).toBe(4_000_000);
    expect(secondPrepare["startTimeTicks"]).toBe(330_000_000);
    // The NEW session reports start with the NEW playSessionId.
    video.dispatchEvent(new Event("loadedmetadata"));
    await until(() => bodies("/api/media/playback/p1/start").length >= 2, "second start");
    const starts = bodies("/api/media/playback/p1/start");
    expect(starts[1]?.["playSessionId"]).toBe("ps-77");
    expect(starts[1]?.["playMethod"]).toBe("Transcode");
  });

  it("stops a prepared session on quality change before metadata", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/media/items/p1") return jsonResponse(200, ITEM);
      if (url === "/api/media/playback/p1/prepare") return jsonResponse(200, PLAN);
      if (url.startsWith("/api/media/playback/p1/")) return new Response(null, { status: 204 });
      throw new Error(`unexpected fetch ${url}`);
    });
    const video = mountPlayer(0);
    await until(() => video.getAttribute("src") !== null, "video src");
    const quality = byTestId("media-player-quality-w1") as HTMLSelectElement;
    quality.value = "10000000";
    quality.dispatchEvent(new Event("change"));
    await until(() => bodies("/api/media/playback/p1/stop").length > 0, "prepared quality stop");
    expect(firstBody("/api/media/playback/p1/stop")["playSessionId"]).toBe("ps-42");
  });

  it("stops superseded prepares and repeated quality sessions once each", async () => {
    let prepareCount = 0;
    const secondPrepareResolver: { resolve?: (response: Response) => void } = {};
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/media/items/p1") return jsonResponse(200, ITEM);
      if (url === "/api/media/playback/p1/prepare") {
        prepareCount += 1;
        if (prepareCount === 2) {
          return new Promise<Response>((resolve) => { secondPrepareResolver.resolve = resolve; });
        }
        const session = prepareCount === 1 ? "ps-1" : `ps-${String(prepareCount)}`;
        return jsonResponse(200, {
          playSessionId: session,
          method: "DirectPlay",
          resourceUrl: `/api/media/resources/${session}`,
        });
      }
      if (url.startsWith("/api/media/playback/p1/")) return new Response(null, { status: 204 });
      throw new Error(`unexpected fetch ${url}`);
    });

    const video = mountPlayer(0);
    await until(() => video.getAttribute("src") === "/api/media/resources/ps-1", "first plan");
    video.dispatchEvent(new Event("loadedmetadata"));
    await until(() => bodies("/api/media/playback/p1/start").length > 0, "first start");

    const quality = byTestId("media-player-quality-w1") as HTMLSelectElement;
    quality.value = "10000000";
    quality.dispatchEvent(new Event("change"));
    await until(() => bodies("/api/media/playback/p1/prepare").length >= 2, "second prepare request");

    // Supersede the pending prepare before it returns. It has no known plan
    // yet, while this third quality choice creates the next visible plan.
    quality.value = "4000000";
    quality.dispatchEvent(new Event("change"));
    await until(() => video.getAttribute("src") === "/api/media/resources/ps-3", "third plan");
    const resolveSecondPrepare = secondPrepareResolver.resolve;
    if (resolveSecondPrepare === undefined) throw new Error("second prepare was not held");
    resolveSecondPrepare(jsonResponse(200, {
      playSessionId: "ps-2",
      method: "Transcode",
      resourceUrl: "/api/media/resources/ps-2",
    }));
    await until(() => bodies("/api/media/playback/p1/stop").some((b) => b["playSessionId"] === "ps-2"), "stale prepare stop");

    // The third plan has not started. A further switch still closes it.
    quality.value = "20000000";
    quality.dispatchEvent(new Event("change"));
    await until(() => video.getAttribute("src") === "/api/media/resources/ps-4", "fourth plan");
    window.dispatchEvent(new Event("pagehide"));
    teardown?.();
    await until(() => bodies("/api/media/playback/p1/stop").length >= 4, "all session stops");

    const stops = bodies("/api/media/playback/p1/stop");
    expect(stops.map((body) => body["playSessionId"]).sort()).toEqual(["ps-1", "ps-2", "ps-3", "ps-4"]);
    expect(stops).toHaveLength(4);
    const stopCalls = calls().filter((call) => call.url === "/api/media/playback/p1/stop");
    expect(stopCalls[stopCalls.length - 1]?.init.keepalive).toBe(true);
  });
});

describe("track pickers (streams projection, §5.9 report indices)", () => {
  it("renders the pickers from the streams inventory and reports the defaults on start", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/media/items/p1") return jsonResponse(200, STREAMED_ITEM);
      if (url === "/api/media/playback/p1/prepare") return jsonResponse(200, PLAN);
      throw new Error(`unexpected fetch ${url}`);
    });
    const video = mountPlayer(0);
    await until(() => video.getAttribute("src") !== null, "video src");
    const audio = byTestId("media-player-audio-w1") as HTMLSelectElement;
    const subtitle = byTestId("media-player-subtitle-w1") as HTMLSelectElement;
    // Options are the upstream display strings (product data, verbatim);
    // defaults = the IsDefault audio stream, subtitles Off (upstream -1).
    expect(audio.options).toHaveLength(2);
    expect(audio.options[0]?.textContent).toBe("English - AAC - 2ch");
    expect(audio.options[1]?.textContent).toBe("Deutsch - AC3 - 6ch");
    expect(audio.value).toBe("1");
    expect(subtitle.options).toHaveLength(2);
    expect(subtitle.options[0]?.textContent).toBe(t("media.player.tracks.off"));
    expect(subtitle.value).toBe("-1");
    // The §5.9 report carries the selection (至い保持: start included).
    video.dispatchEvent(new Event("loadedmetadata"));
    await until(() => bodies("/api/media/playback/p1/start").length > 0, "start report");
    const startBody = firstBody("/api/media/playback/p1/start");
    expect(startBody["audioStreamIndex"]).toBe(1);
    expect(startBody["subtitleStreamIndex"]).toBe(-1);
  });

  it("reports a track pick as a progress report with the chosen indices", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/media/items/p1") return jsonResponse(200, STREAMED_ITEM);
      if (url === "/api/media/playback/p1/prepare") return jsonResponse(200, PLAN);
      if (url.startsWith("/api/media/playback/p1/")) return new Response(null, { status: 204 });
      throw new Error(`unexpected fetch ${url}`);
    });
    const video = mountPlayer(0);
    await until(() => video.getAttribute("src") !== null, "video src");
    video.dispatchEvent(new Event("loadedmetadata"));
    await until(() => bodies("/api/media/playback/p1/start").length > 0, "start report");

    const audio = byTestId("media-player-audio-w1") as HTMLSelectElement;
    audio.value = "2";
    audio.dispatchEvent(new Event("change"));
    await until(() => bodies("/api/media/playback/p1/progress").length > 0, "audio pick report");
    const audioPick = bodies("/api/media/playback/p1/progress")[0];
    expect(audioPick?.["audioStreamIndex"]).toBe(2);
    expect(audioPick?.["subtitleStreamIndex"]).toBe(-1);

    const subtitle = byTestId("media-player-subtitle-w1") as HTMLSelectElement;
    subtitle.value = "3";
    subtitle.dispatchEvent(new Event("change"));
    await until(() => bodies("/api/media/playback/p1/progress").length >= 2, "subtitle pick report");
    const subtitlePick = bodies("/api/media/playback/p1/progress")[1];
    expect(subtitlePick?.["subtitleStreamIndex"]).toBe(3);
    // The audio selection rides along (§5.9: every report keeps the fields).
    expect(subtitlePick?.["audioStreamIndex"]).toBe(2);
  });

  it("renders a track pick refusal verbatim (a silent swallow would fake the switch)", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === "/api/media/items/p1") return jsonResponse(200, STREAMED_ITEM);
      if (url === "/api/media/playback/p1/prepare") return jsonResponse(200, PLAN);
      if (url === "/api/media/playback/p1/start") return new Response(null, { status: 204 });
      if (url === "/api/media/playback/p1/progress" && method === "POST") {
        return jsonResponse(403, { error: { code: "PERMISSION_DENIED", message: "jellyfin denied the request" } });
      }
      throw new Error(`unexpected fetch ${url} ${method}`);
    });
    const video = mountPlayer(0);
    await until(() => video.getAttribute("src") !== null, "video src");
    video.dispatchEvent(new Event("loadedmetadata"));
    await until(() => bodies("/api/media/playback/p1/start").length > 0, "start report");
    const audio = byTestId("media-player-audio-w1") as HTMLSelectElement;
    audio.value = "2";
    audio.dispatchEvent(new Event("change"));
    const expected = formatRefusal("PERMISSION_DENIED", "jellyfin denied the request");
    await until(() => byTestId("media-player-error-w1").textContent === expected, "verbatim pick refusal");
    // Same layered wordless leg (naslo-0wfp): mapped lead + action around
    // the verbatim line, technical record folded away.
    expect(byTestId("media-player-error-w1-message").textContent).toBe(t("errmap.PERMISSION_DENIED.message"));
    expect(byTestId("media-player-error-w1-action").textContent).toBe(t("errmap.PERMISSION_DENIED.action"));
    expect((byTestId("media-player-error-w1-details") as HTMLDetailsElement).open).toBe(false);
  });

  it("renders no pickers when the wire carries no streams inventory (phase-1 face)", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/media/items/p1") return jsonResponse(200, ITEM);
      if (url === "/api/media/playback/p1/prepare") return jsonResponse(200, PLAN);
      throw new Error(`unexpected fetch ${url}`);
    });
    mountPlayer(0);
    await until(() => byTestId("media-player-quality-w1") !== null, "settings panel");
    expect(document.querySelector('[data-testid="media-player-audio-w1"]')).toBeNull();
    expect(document.querySelector('[data-testid="media-player-subtitle-w1"]')).toBeNull();
  });

  it("states the honest switch limit next to the pickers, and only when pickers exist (naslo-6xx.27)", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/media/items/p1") return jsonResponse(200, STREAMED_ITEM);
      if (url === "/api/media/playback/p1/prepare") return jsonResponse(200, PLAN);
      throw new Error(`unexpected fetch ${url}`);
    });
    const video = mountPlayer(0);
    await until(() => video.getAttribute("src") !== null, "video src");
    // The pickers stay (the §5.9 report surface is not removed)…
    byTestId("media-player-audio-w1");
    byTestId("media-player-subtitle-w1");
    // …and the honest limit rides WITH them, pinned to its catalog key
    // (naslo-w2uw landed the key; the copy now states the NEW semantics:
    // a pick feeds the next prepare, which carries the indices).
    const note = document.querySelector('[data-testid="media-player-track-note-w1"]');
    if (note === null) throw new Error("no [data-testid=\"media-player-track-note-w1\"]");
    expect(note.textContent).toBe(t("media.player.tracks.deferredNote"));
  });

  it("renders no switch-limit note without a streams inventory (phase-1 face)", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/media/items/p1") return jsonResponse(200, ITEM);
      if (url === "/api/media/playback/p1/prepare") return jsonResponse(200, PLAN);
      throw new Error(`unexpected fetch ${url}`);
    });
    mountPlayer(0);
    await until(() => byTestId("media-player-quality-w1") !== null, "settings panel");
    expect(document.querySelector('[data-testid="media-player-track-note-w1"]')).toBeNull();
  });
});

describe("selection params on prepare (naslo-w2uw)", () => {
  it("carries mediaSourceId and track indices from the navigation selection", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/media/items/p1") return jsonResponse(200, ITEM);
      if (url === "/api/media/playback/p1/prepare") return jsonResponse(200, PLAN);
      throw new Error(`unexpected fetch ${url}`);
    });
    const handle = renderPlayerView(
      { winId: "w1", content, navigate: () => {}, back: () => {}, adminVisible: true },
      "p1",
      0,
      { mediaSourceId: "src-9", audioStreamIndex: 2 },
    );
    teardown = handle.teardown;
    await until(() => byTestId("media-player-video-w1").getAttribute("src") !== null, "video src");
    // The picked version + track ride the prepare (subtitle unset → the
    // field never reaches the wire).
    const prepareBody = firstBody("/api/media/playback/p1/prepare");
    expect(prepareBody["mediaSourceId"]).toBe("src-9");
    expect(prepareBody["audioStreamIndex"]).toBe(2);
    expect(prepareBody).not.toHaveProperty("subtitleStreamIndex");
  });

  it("keeps the default prepare byte-identical without a selection", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/media/items/p1") return jsonResponse(200, STREAMED_ITEM);
      if (url === "/api/media/playback/p1/prepare") return jsonResponse(200, PLAN);
      throw new Error(`unexpected fetch ${url}`);
    });
    const video = mountPlayer(0);
    await until(() => video.getAttribute("src") !== null, "video src");
    // Defaults (IsDefault audio / subtitles Off) set the §5.9 REPORT state
    // but never leak into the prepare: a playback nobody picked tracks for
    // keeps the historical body shape.
    const prepareBody = firstBody("/api/media/playback/p1/prepare");
    expect(prepareBody).not.toHaveProperty("mediaSourceId");
    expect(prepareBody).not.toHaveProperty("audioStreamIndex");
    expect(prepareBody).not.toHaveProperty("subtitleStreamIndex");
  });

  it("rides the picked track indices on the next prepare (quality rebuild)", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/media/items/p1") return jsonResponse(200, STREAMED_ITEM);
      if (url === "/api/media/playback/p1/prepare") return jsonResponse(200, PLAN);
      if (url.startsWith("/api/media/playback/p1/")) return new Response(null, { status: 204 });
      throw new Error(`unexpected fetch ${url}`);
    });
    const video = mountPlayer(0);
    await until(() => video.getAttribute("src") !== null, "video src");
    video.dispatchEvent(new Event("loadedmetadata"));
    await until(() => bodies("/api/media/playback/p1/start").length > 0, "start report");

    // Pick the German audio track, then force a stream rebuild (quality
    // switch = the next prepare): the pick must ride it — that is the
    // honest "next playback" the deferred note promises.
    const audio = byTestId("media-player-audio-w1") as HTMLSelectElement;
    audio.value = "2";
    audio.dispatchEvent(new Event("change"));
    await until(() => bodies("/api/media/playback/p1/progress").length > 0, "audio pick report");

    const quality = byTestId("media-player-quality-w1") as HTMLSelectElement;
    quality.value = "10000000";
    quality.dispatchEvent(new Event("change"));
    await until(() => bodies("/api/media/playback/p1/prepare").length >= 2, "rebuild prepare");
    const rebuild = bodies("/api/media/playback/p1/prepare")[1];
    expect(rebuild?.["audioStreamIndex"]).toBe(2);
    expect(rebuild).not.toHaveProperty("subtitleStreamIndex"); // never picked
    expect(rebuild).not.toHaveProperty("mediaSourceId"); // never chosen
  });
});

describe("playback speed (client-side, no wire surface)", () => {
  it("applies the chosen rate to the element", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/media/items/p1") return jsonResponse(200, ITEM);
      if (url === "/api/media/playback/p1/prepare") return jsonResponse(200, PLAN);
      throw new Error(`unexpected fetch ${url}`);
    });
    const video = mountPlayer(0);
    await until(() => video.getAttribute("src") !== null, "video src");
    const speed = byTestId("media-player-speed-w1") as HTMLSelectElement;
    speed.value = "1.5";
    speed.dispatchEvent(new Event("change"));
    expect(video.playbackRate).toBe(1.5);
  });
});

describe("capability profile", () => {
  it("is the phase-1 progressive profile with the requested start ticks and bitrate cap", () => {
    const caps = playerCapabilities(123, 640, 480, 4_000_000);
    expect(caps).toMatchObject({ hls: false, maxBitrate: 4_000_000, maxAudioChannels: 2, startTimeTicks: 123, maxWidth: 640, maxHeight: 480 });
    expect(caps.containers).toEqual(["mp4", "webm"]);
    expect(playerCapabilities(0, 640, 480, 0).maxBitrate).toBe(0);
  });
});
