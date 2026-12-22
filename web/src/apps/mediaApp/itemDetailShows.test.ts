/*
 * Item-detail Shows-family tests (naslo-6xx.35). Wire pins live in
 * api/mediaShows.test.ts; these pin the DETAIL page's behavior:
 *
 *  - Similar row: every detail renders the related-content row when the
 *    server carries items (shared itemGrid; cards navigate to the item);
 *    zero items keep the row hidden; a refusal renders in place without
 *    taking the detail down;
 *  - Season/episode structure: a Series renders its seasons (episode
 *    count / unplayed count / progress verbatim off the wire fields);
 *    opening a season fetches ITS episodes (seasonId on the wire); an
 *    episode click plays it at the server's resume position;
 *  - a Season detail renders its episodes directly (no seasonId).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderItemDetailView } from "./itemDetailView.ts";
import { t } from "../../i18n.ts";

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
  return fetchMock.mock.calls.filter((c) => String(c[0]).startsWith(path)).length;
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

const MOVIE = {
  id: "mv-1", name: "Feature", type: "Movie", mediaType: "Video",
  isFolder: false, played: false, isFavorite: false,
};

const SERIES = {
  id: "ser-1", name: "Battlestar", type: "Series",
  isFolder: true, played: false, isFavorite: false,
};

const SEASON = {
  id: "sea-2", name: "Season 2", type: "Season", parentId: "ser-1",
  isFolder: true, played: false, isFavorite: false,
  childCount: 12, unplayedItemCount: 7, playedPercentage: 41.7,
};

const EPISODE = {
  id: "ep-2", name: "The Next One", type: "Episode", parentId: "sea-2",
  seriesId: "ser-1", indexNumber: 2, runtimeTicks: 2_700_000_0000,
  playbackPositionTicks: 600_000_000,
  isFolder: false, played: false, isFavorite: false,
};

/** Routes the detail-page fetch family: the item itself, the playlist/
 * collection pickers (leaf items) and the Shows-family reads. */
function routeFetch(item: unknown, overrides: Record<string, () => Response> = {}): void {
  fetchMock.mockImplementation(async (input: unknown) => {
    const url = String(input);
    const override = overrides[url];
    if (override !== undefined) return override();
    if (/^\/api\/media\/items\/[^/?]+$/.test(url)) return jsonResponse(200, item);
    if (url.startsWith("/api/media/items?") && url.includes("types=Playlist")) {
      return jsonResponse(200, { items: [], total: 0 });
    }
    if (url.startsWith("/api/media/items?") && url.includes("types=BoxSet")) {
      return jsonResponse(200, { items: [], total: 0 });
    }
    if (url.startsWith("/api/media/items/mv-1/similar")) {
      return jsonResponse(200, { items: [MOVIE], total: 1 });
    }
    if (url.startsWith("/api/media/items/ser-1/seasons")) {
      return jsonResponse(200, { items: [SEASON], total: 1 });
    }
    if (url.startsWith("/api/media/items/ser-1/episodes")) {
      return jsonResponse(200, { items: [EPISODE], total: 1 });
    }
    if (url.startsWith("/api/media/items/sea-2/episodes")) {
      return jsonResponse(200, { items: [EPISODE], total: 1 });
    }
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

function mount(itemId: string): void {
  const handle = renderItemDetailView(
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
  );
  teardown = handle.teardown;
}

describe("similar row", () => {
  it("renders similar items and navigates on click", async () => {
    routeFetch(MOVIE);
    mount("mv-1");
    await until(() => tryTestId("media-detail-similar-w1") !== null, "similar block");
    const card = byTestId("media-card-w1-0");
    expect(card.textContent).toContain("Feature");
    card.click();
    expect(navigations).toEqual([{ kind: "item", itemId: "mv-1" }]);
  });

  it("keeps the row hidden when the server carries none", async () => {
    routeFetch(MOVIE, {
      "/api/media/items/mv-1/similar": () => jsonResponse(200, { items: [], total: 0 }),
    });
    mount("mv-1");
    await until(() => {
      const grid = tryTestId("media-detail-similar-w1");
      return grid !== null && grid.hidden;
    }, "similar grid to stay hidden");
    expect(tryTestId("media-card-w1-0")).toBeNull();
  });

  it("renders a similar refusal in place without taking the detail down", async () => {
    routeFetch(MOVIE, {
      "/api/media/items/mv-1/similar": () => jsonResponse(422, {
        error: { code: "SCHEMA_INVALID", message: "nope" },
      }),
    });
    mount("mv-1");
    await until(() => {
      const box = tryTestId("media-detail-similar-error-w1");
      return box !== null && box.hidden === false;
    }, "similar error box");
    expect(byTestId("media-detail-similar-error-w1").textContent).toContain("SCHEMA_INVALID");
    // The wordless refusal leg rides the layered face (naslo-0wfp): the
    // verbatim alert line keeps its original testid and bytes, led by the
    // mapped human message + suggested action, technical record folded.
    expect(byTestId("media-detail-similar-error-w1-message").textContent).toBe(t("errmap.SCHEMA_INVALID.message"));
    expect(byTestId("media-detail-similar-error-w1-action").textContent).toBe(t("errmap.SCHEMA_INVALID.action"));
    expect((byTestId("media-detail-similar-error-w1-details") as HTMLDetailsElement).open).toBe(false);
    // The detail itself survived.
    expect(tryTestId("media-detail-name-w1")).not.toBeNull();
  });
});

describe("season/episode structure", () => {
  it("renders seasons with counts and fetches a season's episodes on open", async () => {
    routeFetch(SERIES);
    mount("ser-1");
    await until(() => tryTestId("media-detail-season-w1-sea-2") !== null, "season row");
    const row = byTestId("media-detail-season-w1-sea-2");
    // 集数/未看数/进度如实(投影词,不发明)。
    expect(row.textContent).toContain("Season 2");
    expect(row.textContent).toContain("12 episodes");
    expect(row.textContent).toContain("7 unplayed");
    expect(row.textContent).toContain("41.7%");

    expect(callsTo("/api/media/items/ser-1/episodes")).toBe(0); // lazy per season
    // The accordion machine handles clicks from its focused state; real
    // clicks focus the trigger, jsdom's .click() does not.
    row.focus();
    row.click();
    await until(() => tryTestId("media-card-w1-0") !== null, "episode card");
    expect(callsTo("/api/media/items/ser-1/episodes")).toBe(1);
    const episodeCall = fetchMock.mock.calls.find((c) => String(c[0]).includes("/episodes"));
    expect(String(episodeCall?.[0])).toBe("/api/media/items/ser-1/episodes?seasonId=sea-2");
    expect(byTestId("media-card-w1-0").textContent).toContain("The Next One");
  });

  it("plays an episode at the server's resume position on click", async () => {
    routeFetch(SERIES);
    mount("ser-1");
    await until(() => tryTestId("media-detail-season-w1-sea-2") !== null, "season row");
    byTestId("media-detail-season-w1-sea-2").focus(); // same jsdom discipline
    byTestId("media-detail-season-w1-sea-2").click();
    await until(() => tryTestId("media-card-w1-0") !== null, "episode card");
    byTestId("media-card-w1-0").click();
    expect(navigations).toEqual([{ kind: "player", itemId: "ep-2", startTicks: 600000000 }]);
  });

  it("renders a season detail's episodes directly without a seasonId", async () => {
    routeFetch(SEASON);
    mount("sea-2");
    await until(() => tryTestId("media-card-w1-0") !== null, "episode card");
    const episodeCall = fetchMock.mock.calls.find((c) => String(c[0]).includes("/episodes"));
    expect(String(episodeCall?.[0])).toBe("/api/media/items/sea-2/episodes");
    expect(tryTestId("media-detail-season-w1-sea-2")).toBeNull(); // no seasons block on a season
  });

  it("renders a seasons-read refusal in place without taking the detail down", async () => {
    routeFetch(SERIES, {
      "/api/media/items/ser-1/seasons": () => jsonResponse(404, {
        error: { code: "NOT_FOUND", message: "gone" },
      }),
    });
    mount("ser-1");
    await until(() => {
      const box = tryTestId("media-detail-seasons-error-w1");
      return box !== null && box.hidden === false;
    }, "seasons error box");
    expect(byTestId("media-detail-seasons-error-w1").textContent).toContain("NOT_FOUND");
    // Same layered wordless leg (naslo-0wfp): mapped lead + action around
    // the verbatim line, technical record folded away.
    expect(byTestId("media-detail-seasons-error-w1-message").textContent).toBe(t("errmap.NOT_FOUND.message"));
    expect(byTestId("media-detail-seasons-error-w1-action").textContent).toBe(t("errmap.NOT_FOUND.action"));
    expect((byTestId("media-detail-seasons-error-w1-details") as HTMLDetailsElement).open).toBe(false);
    expect(tryTestId("media-detail-name-w1")).not.toBeNull();
  });
});
