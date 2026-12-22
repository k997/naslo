/*
 * Player up-next tests (naslo-6xx.35). Wire pins live in
 * api/mediaShows.test.ts; these pin the player's post-end autoplay on
 * that contract:
 *
 *  - TRIGGER (钉死): a NATURAL end only — the element's `ended` event,
 *    and only for an Episode that carries a seriesId. A user-initiated
 *    stop (pause/teardown) never triggers; a Movie never queries next-up.
 *  - ORDER: the ended session's stop report rides the wire BEFORE the
 *    next-up observation (§5.9: upstream's played state is as fresh as
 *    this session allows when the query lands).
 *  - QUERY: GET /api/media/nextup?seriesId=<id>&limit=1 (the server
 *    excludes resumable entries for a series-scoped query).
 *  - GUARD (误连播比不连播更伤用户): no overlay and no navigation when
 *    the answer is empty or names the SAME episode back.
 *  - COUNTDOWN (upstream UpNextDialog semantics, conservative constant):
 *    cancellable — Cancel removes the overlay and never navigates; a
 *    user restart (the element's `play` event after ended) cancels too;
 *    expiry navigates to the next episode's player at position 0.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderPlayerView } from "./playerView.ts";

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function byTestId(id: string): HTMLElement {
  const node = document.querySelector(`[data-testid="${id}"]`);
  if (node === null) throw new Error(`no [data-testid="${id}"]`);
  return node as HTMLElement;
}

function tryTestId(id: string): HTMLElement | null {
  return document.querySelector(`[data-testid="${id}"]`);
}

function callsTo(path: string): number {
  return fetchMock.mock.calls.filter((c) => String(c[0]) === path).length;
}

function bodies(url: string): Array<Record<string, unknown>> {
  return fetchMock.mock.calls
    .filter((c) => String(c[0]) === url)
    .map((c) => JSON.parse(String((c[1] as RequestInit | undefined)?.body ?? "{}")) as Record<string, unknown>);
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

const PLAN = { playSessionId: "ps-1", method: "DirectPlay", resourceUrl: "/api/media/resources/tkt-1" };
const EPISODE = {
  id: "ep-1", name: "The First One", type: "Episode", mediaType: "Video",
  seriesId: "ser-1", seriesName: "Battlestar", indexNumber: 1,
  isFolder: false, played: false, isFavorite: false,
};
const NEXT = {
  id: "ep-2", name: "The Next One", type: "Episode", mediaType: "Video",
  seriesId: "ser-1", seriesName: "Battlestar", indexNumber: 2,
  isFolder: false, played: false, isFavorite: false,
};
const MOVIE = {
  id: "mv-1", name: "Feature", type: "Movie", mediaType: "Video",
  isFolder: false, played: false, isFavorite: false,
};

function routeFetch(detail: unknown, nextUp: unknown): void {
  fetchMock.mockImplementation(async (input: unknown) => {
    const url = String(input);
    if (/^\/api\/media\/items\/[^/?]+$/.test(url)) return jsonResponse(200, detail);
    if (url === "/api/media/playback/ep-1/prepare" || url === "/api/media/playback/mv-1/prepare") {
      return jsonResponse(200, PLAN);
    }
    if (url.startsWith("/api/media/playback/")) return jsonResponse(204, null);
    if (url.startsWith("/api/media/nextup")) return jsonResponse(200, nextUp);
    throw new Error(`unexpected fetch ${url}`);
  });
}

let content: HTMLElement;
let teardown: (() => void) | null = null;
const navigations: unknown[] = [];

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.body.innerHTML = '<div id="app"></div>';
  const app = document.getElementById("app");
  if (app === null) throw new Error("no #app");
  content = document.createElement("div");
  app.append(content);
  teardown = null;
  navigations.length = 0;
});

afterEach(() => {
  teardown?.();
  teardown = null;
  vi.unstubAllGlobals();
});

function mountPlayer(itemId: string): HTMLVideoElement {
  const handle = renderPlayerView(
    {
      winId: "w1",
      content,
      navigate: (view) => {
        navigations.push(view);
      },
      back: () => {},
    adminVisible: true,
    },
    itemId,
    0,
    {},
    // 1s countdown: the constant itself is a production default (10s);
    // the test injects a short one instead of sleeping through it.
    { nextEpisodeCountdownSeconds: 1 },
  );
  teardown = handle.teardown;
  return byTestId("media-player-video-w1") as HTMLVideoElement;
}

describe("player up-next", () => {
  it("on a natural end of an episode: stop first, then the series-scoped next-up query, then the cancellable countdown", async () => {
    routeFetch(EPISODE, { items: [NEXT], total: 1 });
    const video = mountPlayer("ep-1");
    await until(() => tryTestId("media-player-video-w1")?.getAttribute("src") !== null, "src");
    video.dispatchEvent(new Event("ended"));
    await until(() => tryTestId("media-player-upnext-w1") !== null, "up-next panel");
    // §5.9 order: the ended session's stop report precedes the observation.
    expect(callsTo("/api/media/playback/ep-1/stop")).toBe(1);
    expect(bodies("/api/media/playback/ep-1/stop")[0]?.["playSessionId"]).toBe("ps-1");
    const nextUpURL = String(fetchMock.mock.calls.find((c) => String(c[0]).startsWith("/api/media/nextup"))?.[0]);
    const parsed = new URL(nextUpURL, "http://x");
    expect(parsed.pathname).toBe("/api/media/nextup");
    expect(parsed.searchParams.get("seriesId")).toBe("ser-1");
    expect(parsed.searchParams.get("limit")).toBe("1");
    const panel = byTestId("media-player-upnext-w1");
    expect(panel.textContent).toContain("Next episode");
    expect(panel.textContent).toContain("The Next One");
    expect(byTestId("media-player-upnext-cancel-w1")).not.toBeNull();
    expect(navigations).toEqual([]); // nothing plays until the countdown runs out
  });

  it("cancel stops the countdown and never navigates", async () => {
    routeFetch(EPISODE, { items: [NEXT], total: 1 });
    const video = mountPlayer("ep-1");
    await until(() => tryTestId("media-player-video-w1")?.getAttribute("src") !== null, "src");
    video.dispatchEvent(new Event("ended"));
    await until(() => tryTestId("media-player-upnext-w1") !== null, "up-next panel");
    byTestId("media-player-upnext-cancel-w1").click();
    await new Promise((r) => setTimeout(r, 1400)); // outlive the 1s countdown
    expect(tryTestId("media-player-upnext-w1")).toBeNull();
    expect(navigations).toEqual([]);
  });

  it("countdown expiry navigates to the next episode's player at position 0", async () => {
    routeFetch(EPISODE, { items: [NEXT], total: 1 });
    const video = mountPlayer("ep-1");
    await until(() => tryTestId("media-player-video-w1")?.getAttribute("src") !== null, "src");
    video.dispatchEvent(new Event("ended"));
    await until(() => tryTestId("media-player-upnext-w1") !== null, "up-next panel");
    await until(() => navigations.length > 0, "navigation");
    expect(navigations).toEqual([{ kind: "player", itemId: "ep-2", startTicks: 0 }]);
  });

  it("never queues the same episode back (resumable guard)", async () => {
    routeFetch(EPISODE, { items: [EPISODE], total: 1 });
    const video = mountPlayer("ep-1");
    await until(() => tryTestId("media-player-video-w1")?.getAttribute("src") !== null, "src");
    video.dispatchEvent(new Event("ended"));
    await new Promise((r) => setTimeout(r, 120)); // the observation lands, the guard holds
    expect(tryTestId("media-player-upnext-w1")).toBeNull();
    expect(navigations).toEqual([]);
  });

  it("a movie's natural end never queries next-up", async () => {
    routeFetch(MOVIE, { items: [NEXT], total: 1 });
    const video = mountPlayer("mv-1");
    await until(() => tryTestId("media-player-video-w1")?.getAttribute("src") !== null, "src");
    video.dispatchEvent(new Event("ended"));
    await new Promise((r) => setTimeout(r, 120));
    expect(callsTo("/api/media/nextup?seriesId=ser-1&limit=1")).toBe(0);
    expect(callsTo("/api/media/nextup")).toBe(0);
    expect(tryTestId("media-player-upnext-w1")).toBeNull();
  });

  it("a user restart after the end cancels the countdown", async () => {
    routeFetch(EPISODE, { items: [NEXT], total: 1 });
    const video = mountPlayer("ep-1");
    await until(() => tryTestId("media-player-video-w1")?.getAttribute("src") !== null, "src");
    video.dispatchEvent(new Event("ended"));
    await until(() => tryTestId("media-player-upnext-w1") !== null, "up-next panel");
    video.dispatchEvent(new Event("play")); // the user hit play again (restart)
    await new Promise((r) => setTimeout(r, 1400));
    expect(tryTestId("media-player-upnext-w1")).toBeNull();
    expect(navigations).toEqual([]);
  });

  it("an empty next-up answer renders nothing", async () => {
    routeFetch(EPISODE, { items: [], total: 0 });
    const video = mountPlayer("ep-1");
    await until(() => tryTestId("media-player-video-w1")?.getAttribute("src") !== null, "src");
    video.dispatchEvent(new Event("ended"));
    await new Promise((r) => setTimeout(r, 120));
    expect(tryTestId("media-player-upnext-w1")).toBeNull();
    expect(navigations).toEqual([]);
  });
});
