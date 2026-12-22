/*
 * Shows-family wire-pin tests (naslo-6xx.35). Every assertion pins ONE
 * wire fact against internal/api/media.go (media_shows_test.go is the
 * server side):
 *
 *  - GET /api/media/nextup?limit=&seriesId= — limit/seriesId ride ONLY
 *    when set (the server defaults limit to 12);
 *  - GET /api/media/items/{id}/similar | /seasons | /episodes?seasonId=;
 *  - response decoding field-for-field: the Shows vocabulary on
 *    MediaItem (seriesId/seriesName/indexNumber/childCount/
 *    unplayedItemCount) and the {items,total} envelope.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  MEDIA_NEXT_UP_PATH,
  fetchMediaEpisodes,
  fetchMediaNextUp,
  fetchMediaSeasons,
  fetchMediaSimilar,
  type MediaItem,
} from "./media.ts";

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function lastURL(): string {
  const last = fetchMock.mock.calls[fetchMock.mock.calls.length - 1];
  if (last === undefined) throw new Error("no fetch call recorded");
  return String(last[0]);
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
});

afterEach(() => {
  vi.unstubAllGlobals();
});

const EPISODE: MediaItem = {
  id: "ep-2",
  name: "The Next One",
  type: "Episode",
  mediaType: "Video",
  seriesId: "ser-1",
  seriesName: "Battlestar",
  indexNumber: 2,
  isFolder: false,
  played: false,
  isFavorite: false,
};

const SEASON: MediaItem = {
  id: "sea-2",
  name: "Season 2",
  type: "Season",
  isFolder: true,
  played: false,
  isFavorite: false,
  childCount: 12,
  unplayedItemCount: 7,
};

describe("nextup read", () => {
  it("GETs /api/media/nextup with no params when the caller sets none", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { items: [EPISODE], total: 1 }));
    const page = await fetchMediaNextUp({});
    expect(lastURL()).toBe(MEDIA_NEXT_UP_PATH);
    expect(lastURL()).toBe("/api/media/nextup"); // media.go route literal
    expect(page.items[0]?.seriesName).toBe("Battlestar");
    expect(page.items[0]?.indexNumber).toBe(2);
    expect(page.total).toBe(1);
  });

  it("rides limit and seriesId only when set", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { items: [], total: 0 }));
    await fetchMediaNextUp({ limit: 7, seriesId: "ser-1" });
    expect(lastURL()).toBe("/api/media/nextup?limit=7&seriesId=ser-1");
    await fetchMediaNextUp({ seriesId: "ser-1" });
    expect(lastURL()).toBe("/api/media/nextup?seriesId=ser-1");
    await fetchMediaNextUp({ limit: 1 });
    expect(lastURL()).toBe("/api/media/nextup?limit=1");
  });
});

describe("similar / seasons / episodes reads", () => {
  it("GETs the item-scoped similar route and decodes the page", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { items: [EPISODE], total: 1 }),
    );
    const page = await fetchMediaSimilar("it-1");
    expect(lastURL()).toBe("/api/media/items/it-1/similar");
    expect(page.items[0]?.id).toBe("ep-2");
  });

  it("GETs seasons and decodes the counts projection", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { items: [SEASON], total: 1 }));
    const page = await fetchMediaSeasons("ser-1");
    expect(lastURL()).toBe("/api/media/items/ser-1/seasons");
    expect(page.items[0]?.childCount).toBe(12);
    expect(page.items[0]?.unplayedItemCount).toBe(7);
  });

  it("GETs episodes with seasonId only when set", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { items: [EPISODE], total: 1 }));
    await fetchMediaEpisodes("ser-1", "sea-2");
    expect(lastURL()).toBe("/api/media/items/ser-1/episodes?seasonId=sea-2");
    await fetchMediaEpisodes("ser-1");
    expect(lastURL()).toBe("/api/media/items/ser-1/episodes");
  });
});
