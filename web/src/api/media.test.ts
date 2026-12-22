/*
 * Media product-plane wire-pin tests (naslo-6xx.6.1 + phase-2 pins for
 * the 6xx.6.2 consumption). Every assertion pins ONE wire fact against
 * internal/api/media.go (route table in the file header, Handler()):
 *
 *  - route literals, method per route;
 *  - request bodies field-for-field (create library, prepare capabilities,
 *    playback reports with omitempty semantics, playlist create/add/
 *    remove/rename);
 *  - the items query string mapping (parentId/recursive/types/searchTerm/
 *    startIndex/limit + repeatable genre/year; nothing else);
 *  - response decoding field-for-field (MediaItemView/MediaLibraryView/
 *    MediaItemsPage/MediaHomeView/MediaPlaybackPlan/MediaScanState/
 *    MediaStreamView/MediaDownloadPlan);
 *  - POST/DELETE on favorite/played and the server's authoritative
 *    response body;
 *  - CSRF double-submit on unsafe methods and Idempotency-Key presence
 *    (client.ts contract, unchanged by this module);
 *  - envelope refusals surface as typed ApiError with the server's
 *    verbatim code/message (422 SCHEMA_INVALID from media.go handlers).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  MEDIA_HOME_PATH,
  MEDIA_ITEMS_PATH,
  MEDIA_ITEM_DOWNLOAD_PATH,
  MEDIA_LIBRARIES_PATH,
  MEDIA_PLAYLISTS_PATH,
  MEDIA_COLLECTIONS_PATH,
  MEDIA_SEARCH_PATH,
  createMediaLibrary,
  createMediaCollection,
  createMediaPlaylist,
  deleteMediaLibrary,
  deleteMediaCollection,
  deleteMediaPlaylist,
  downloadMediaItem,
  addMediaCollectionItems,
  addMediaPlaylistItems,
  fetchMediaHome,
  fetchMediaItem,
  fetchMediaItems,
  fetchMediaLibraries,
  fetchMediaPlaylistItems,
  prepareMediaPlayback,
  removeMediaCollectionItems,
  removeMediaPlaylistItems,
  renameMediaPlaylist,
  reportMediaPlaybackProgress,
  scanMediaLibrary,
  fetchMediaScanStatus,
  searchMediaItems,
  setMediaFavorite,
  setMediaPlayed,
  startMediaPlayback,
  stopMediaPlayback,
  updateMediaLibraryACL,
  type MediaItem,
} from "./media.ts";
import { ApiError, CSRF_HEADER_NAME, IDEMPOTENCY_HEADER_NAME, isApiError } from "./client.ts";
import { CSRF_COOKIE_NAME } from "./client.ts";

type FetchCall = { url: string; init: RequestInit };

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function lastCall(): FetchCall {
  const calls = fetchMock.mock.calls;
  const last = calls[calls.length - 1];
  if (last === undefined) throw new Error("no fetch call recorded");
  return { url: String(last[0]), init: last[1] as RequestInit };
}

function headersOf(init: RequestInit): Record<string, string> {
  return (init.headers ?? {}) as Record<string, string>;
}

function bodyOf(init: RequestInit): Record<string, unknown> {
  return JSON.parse(String(init.body)) as Record<string, unknown>;
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-media-1`;
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
});

const ITEM: MediaItem = {
  id: "i1",
  name: "Feature",
  type: "Movie",
  mediaType: "Video",
  parentId: "lib1",
  year: 2020,
  runtimeTicks: 72000000000,
  container: "mp4",
  isFolder: false,
  played: false,
  isFavorite: true,
  playbackPositionTicks: 1234567,
  playedPercentage: 1.7,
};

describe("media read routes", () => {
  it("GETs /api/media/home and decodes the aggregate field-for-field", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { libraries: [{ ...ITEM, isFolder: true }], resume: [ITEM], latest: [] }),
    );
    const home = await fetchMediaHome();
    const { url, init } = lastCall();
    expect(url).toBe(MEDIA_HOME_PATH);
    expect(url).toBe("/api/media/home"); // media.go route literal
    expect(init.method).toBe("GET");
    // GET is safe: no CSRF echo, no Idempotency-Key (client.ts contract).
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBeUndefined();
    expect(headersOf(init)[IDEMPOTENCY_HEADER_NAME]).toBeUndefined();
    expect(home.libraries[0]?.isFolder).toBe(true);
    expect(home.resume[0]?.playbackPositionTicks).toBe(1234567);
    expect(home.latest).toEqual([]);
  });

  it("maps the items filter onto the exact query string vocabulary", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { items: [], total: 0 }));
    await fetchMediaItems({
      parentId: "lib1",
      recursive: true,
      types: "Movie",
      startIndex: 20,
      limit: 10,
      searchTerm: "feat",
      genres: ["Drama", "SciFi"],
      years: ["2020"],
    });
    const { url } = lastCall();
    expect(url).toBe(MEDIA_ITEMS_PATH + "?parentId=lib1&recursive=true&types=Movie&startIndex=20&limit=10&searchTerm=feat&genre=Drama&genre=SciFi&year=2020");
    expect(url.startsWith("/api/media/items?")).toBe(true); // media.go route literal
  });

  it("omits absent items params entirely (recursive only ever 'true')", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { items: [], total: 0 }));
    await fetchMediaItems({ parentId: "p1", recursive: false });
    expect(lastCall().url).toBe("/api/media/items?parentId=p1");
    await fetchMediaItems({});
    expect(lastCall().url).toBe("/api/media/items");
  });

  it("decodes the items page with the upstream total verbatim", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { items: [ITEM], total: 41 }));
    const page = await fetchMediaItems({ types: "Movie" });
    expect(page.total).toBe(41);
    expect(page.items[0]).toEqual(ITEM);
  });

  it("GETs one item by id (path-escaped verbatim)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, ITEM));
    const item = await fetchMediaItem("i/1");
    expect(lastCall().url).toBe("/api/media/items/i%2F1");
    expect(item).toEqual(ITEM);
  });

  it("searches with q and decodes the items array", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { items: [ITEM] }));
    const items = await searchMediaItems("fe a");
    expect(lastCall().url).toBe(MEDIA_SEARCH_PATH + "?q=fe%20a");
    expect(lastCall().url.startsWith("/api/media/search?")).toBe(true);
    expect(items).toEqual([ITEM]);
  });

  it("surfaces the server's 422 envelope verbatim (search q required, media.go serveSearch)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(422, {
        error: { code: "SCHEMA_INVALID", message: "media: search term q is required", details: { field: "q" } },
      }),
    );
    const err = await searchMediaItems("").catch((e: unknown) => e);
    expect(isApiError(err)).toBe(true);
    const apiErr = err as ApiError;
    expect(apiErr.status).toBe(422);
    expect(apiErr.code).toBe("SCHEMA_INVALID");
    expect(apiErr.message).toBe("media: search term q is required");
  });
});

describe("media favorite/played toggles", () => {
  it.each([
    ["favorite", "isFavorite", setMediaFavorite],
    ["played", "played", setMediaPlayed],
  ] as const)("%s: POST turns on, DELETE turns off, the response body is authoritative", async (
    segment,
    key,
    call,
  ) => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { id: "i1", [key]: true }));
    expect(await call("i1", true)).toBe(true);
    expect(lastCall().url).toBe(`/api/media/items/i1/${segment}`);
    expect(lastCall().init.method).toBe("POST");
    expect(headersOf(lastCall().init)[CSRF_HEADER_NAME]).toBe("csrf-media-1");
    expect(headersOf(lastCall().init)[IDEMPOTENCY_HEADER_NAME]).toBeTruthy();

    fetchMock.mockImplementation(async () => jsonResponse(200, { id: "i1", [key]: false }));
    expect(await call("i1", false)).toBe(false);
    expect(lastCall().init.method).toBe("DELETE");
  });
});

describe("media library admin routes", () => {
  const LIB = {
    libraryUid: "lib-1",
    name: "Movies",
    collectionType: "movies",
    mountPath: "/naslo/media/sf_movies",
    sharedFolders: ["sf_movies"],
    allowedPrincipals: ["p1"],
    refreshStatus: "Idle",
    drift: "",
  };

  it("lists libraries and unwraps {libraries}", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { libraries: [LIB] }));
    const libs = await fetchMediaLibraries();
    expect(lastCall().url).toBe(MEDIA_LIBRARIES_PATH);
    expect(lastCall().init.method).toBe("GET");
    expect(libs).toEqual([LIB]);
    expect(libs[0]?.drift).toBe("");
  });

  it("creates a library: 201 body field-for-field with folders projected", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(201, LIB));
    const lib = await createMediaLibrary({
      name: "Movies",
      collectionType: "movies",
      folders: [{ id: "sf_movies", mountPath: "/naslo/media/sf_movies", allowedPrincipals: ["p1"] }],
    });
    const { url, init } = lastCall();
    expect(url).toBe(MEDIA_LIBRARIES_PATH);
    expect(init.method).toBe("POST");
    expect(bodyOf(init)).toEqual({
      name: "Movies",
      collectionType: "movies",
      folders: [{ id: "sf_movies", mountPath: "/naslo/media/sf_movies", allowedPrincipals: ["p1"] }],
    });
    expect(lib.libraryUid).toBe("lib-1");
  });

  it("patches ACL only ({allowedPrincipals})", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { ...LIB, allowedPrincipals: ["p2"] }));
    const lib = await updateMediaLibraryACL("lib-1", ["p2"]);
    expect(lastCall().url).toBe("/api/media/libraries/lib-1");
    expect(lastCall().init.method).toBe("PATCH");
    expect(bodyOf(lastCall().init)).toEqual({ allowedPrincipals: ["p2"] });
    expect(lib.allowedPrincipals).toEqual(["p2"]);
  });

  it("deletes a library (204 → undefined)", async () => {
    fetchMock.mockImplementation(async () => new Response(null, { status: 204 }));
    await deleteMediaLibrary("lib-1");
    expect(lastCall().url).toBe("/api/media/libraries/lib-1");
    expect(lastCall().init.method).toBe("DELETE");
  });

  it("posts global scan and reads its status without triggering another scan", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { running: true, progressPercentage: 42.5 }),
    );
    const st = await scanMediaLibrary("lib-1");
    expect(lastCall().url).toBe("/api/media/libraries/lib-1/scan");
    expect(lastCall().init.method).toBe("POST");
    expect(st).toEqual({ running: true, progressPercentage: 42.5 });

    fetchMock.mockImplementation(async () => jsonResponse(200, { running: true, progressPercentage: 42.5 }));
    const status = await fetchMediaScanStatus();
    expect(lastCall().url).toBe("/api/media/scan");
    expect(lastCall().init.method).toBe("GET");
    expect(status).toEqual({ running: true, progressPercentage: 42.5 });
  });
});

describe("media playback chain", () => {
  it("prepares with the capability report body field-for-field", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        playSessionId: "ps-1",
        method: "DirectPlay",
        resourceUrl: "/api/media/resources/tkt-1",
        container: "mp4",
        runtimeTicks: 72000000000,
      }),
    );
    const plan = await prepareMediaPlayback("i1", {
      containers: ["mp4", "webm"],
      videoCodecs: ["h264", "vp9"],
      audioCodecs: ["aac", "opus"],
      hls: false,
      subtitleFormats: [],
      maxWidth: 1920,
      maxHeight: 1080,
      maxBitrate: 0,
      maxAudioChannels: 2,
      startTimeTicks: 1234567,
    });
    const { url, init } = lastCall();
    expect(url).toBe("/api/media/playback/i1/prepare"); // media.go route literal
    expect(init.method).toBe("POST");
    expect(bodyOf(init)).toEqual({
      containers: ["mp4", "webm"],
      videoCodecs: ["h264", "vp9"],
      audioCodecs: ["aac", "opus"],
      hls: false,
      subtitleFormats: [],
      maxWidth: 1920,
      maxHeight: 1080,
      maxBitrate: 0,
      maxAudioChannels: 2,
      startTimeTicks: 1234567,
    });
    // The resource URL is a Naslo ticket route, never an upstream URL (§5.8).
    expect(plan.resourceUrl.startsWith("/api/media/resources/")).toBe(true);
    expect(plan.playSessionId).toBe("ps-1");
    expect(plan.method).toBe("DirectPlay");
    expect(plan.runtimeTicks).toBe(72000000000);
  });

  it("carries the version/track selection params only when set (naslo-w2uw)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { playSessionId: "ps-1", method: "DirectPlay", resourceUrl: "/api/media/resources/tkt-1" }),
    );
    await prepareMediaPlayback("i1", {
      containers: ["mp4"],
      videoCodecs: ["h264"],
      audioCodecs: ["aac"],
      hls: false,
      subtitleFormats: [],
      maxWidth: 1920,
      maxHeight: 1080,
      maxBitrate: 0,
      maxAudioChannels: 2,
      startTimeTicks: 0,
      // Version pick (api.MediaSourceView.id) + track picks; subtitle -1
      // is the upstream "off" vocabulary.
      mediaSourceId: "src-9",
      audioStreamIndex: 2,
      subtitleStreamIndex: -1,
    });
    expect(bodyOf(lastCall().init)).toEqual({
      containers: ["mp4"],
      videoCodecs: ["h264"],
      audioCodecs: ["aac"],
      hls: false,
      subtitleFormats: [],
      maxWidth: 1920,
      maxHeight: 1080,
      maxBitrate: 0,
      maxAudioChannels: 2,
      startTimeTicks: 0,
      mediaSourceId: "src-9",
      audioStreamIndex: 2,
      subtitleStreamIndex: -1,
    });

    // Default (no selection) omits the fields entirely — the historical
    // request body stays byte-identical (pinned by the test above's
    // toEqual on the bare capability body).
    await prepareMediaPlayback("i1", {
      containers: ["mp4"],
      videoCodecs: ["h264"],
      audioCodecs: ["aac"],
      hls: false,
      subtitleFormats: [],
      maxWidth: 1920,
      maxHeight: 1080,
      maxBitrate: 0,
      maxAudioChannels: 2,
      startTimeTicks: 0,
    });
    expect(bodyOf(lastCall().init)).not.toHaveProperty("mediaSourceId");
    expect(bodyOf(lastCall().init)).not.toHaveProperty("audioStreamIndex");
    expect(bodyOf(lastCall().init)).not.toHaveProperty("subtitleStreamIndex");
  });

  it("start/progress/stop POST the report with playSessionId required and omitempty fields", async () => {
    fetchMock.mockImplementation(async () => new Response(null, { status: 204 }));

    await startMediaPlayback("i1", {
      playSessionId: "ps-1",
      positionTicks: 0,
      isPaused: false,
      playMethod: "DirectPlay",
    });
    expect(lastCall().url).toBe("/api/media/playback/i1/start");
    expect(bodyOf(lastCall().init)).toEqual({
      playSessionId: "ps-1",
      positionTicks: 0,
      isPaused: false,
      playMethod: "DirectPlay",
    });

    await reportMediaPlaybackProgress("i1", { playSessionId: "ps-1", positionTicks: 5 });
    expect(lastCall().url).toBe("/api/media/playback/i1/progress");
    expect(bodyOf(lastCall().init)).toEqual({ playSessionId: "ps-1", positionTicks: 5 });

    await stopMediaPlayback("i1", { playSessionId: "ps-1" });
    expect(lastCall().url).toBe("/api/media/playback/i1/stop");
    expect(bodyOf(lastCall().init)).toEqual({ playSessionId: "ps-1" });
    expect(lastCall().init.keepalive).toBeUndefined();

    await stopMediaPlayback("i1", { playSessionId: "ps-1" }, { keepalive: true });
    expect(lastCall().url).toBe("/api/media/playback/i1/stop");
    expect(lastCall().init.keepalive).toBe(true);
    for (const c of fetchMock.mock.calls) {
      expect((c[1] as RequestInit).method).toBe("POST");
    }
  });
});

describe("media streams projection (detail face)", () => {
  it("decodes the streams inventory field-for-field when the wire carries it", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        ...ITEM,
        streams: [
          { index: 0, type: "Video", codec: "h264", isDefault: true, isExternal: false },
          { index: 1, type: "Audio", codec: "aac", language: "eng", displayTitle: "English - AAC - 2ch", isDefault: true, isExternal: false, channels: 2 },
          { index: 2, type: "Subtitle", codec: "subrip", language: "ger", title: "German", isDefault: false, isExternal: true },
        ],
      }),
    );
    const item = await fetchMediaItem("i1");
    expect(item.streams).toHaveLength(3);
    expect(item.streams?.[1]).toEqual({
      index: 1,
      type: "Audio",
      codec: "aac",
      language: "eng",
      displayTitle: "English - AAC - 2ch",
      isDefault: true,
      isExternal: false,
      channels: 2,
    });
  });

  it("leaves streams undefined when the wire omits the field (list faces)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, ITEM));
    const item = await fetchMediaItem("i1");
    expect(item.streams).toBeUndefined();
  });
});

describe("media playlist write routes (phase-2)", () => {
  const PLAYLIST = { id: "pl1", name: "Road trip", type: "Playlist", isFolder: true, played: false, isFavorite: false };

  it("POSTs /api/media/playlists with {name,itemIds} and decodes the read-back projection", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(201, PLAYLIST));
    const created = await createMediaPlaylist("Road trip", ["mv1"]);
    const { url, init } = lastCall();
    expect(url).toBe(MEDIA_PLAYLISTS_PATH); // media.go route literal
    expect(url).toBe("/api/media/playlists");
    expect(init.method).toBe("POST");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-media-1");
    expect(headersOf(init)[IDEMPOTENCY_HEADER_NAME]).toBeTruthy();
    expect(bodyOf(init)).toEqual({ name: "Road trip", itemIds: ["mv1"] });
    expect(created).toEqual(PLAYLIST);
  });

  it("sends itemIds: [] when no initial content is requested (server omits the upstream Ids)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(201, PLAYLIST));
    await createMediaPlaylist("Solo");
    expect(bodyOf(lastCall().init)).toEqual({ name: "Solo", itemIds: [] });
  });

  it("PATCHes the rename and adopts the server's read-back name", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { ...PLAYLIST, name: "Renamed" }));
    const updated = await renameMediaPlaylist("pl1", "Renamed");
    const { url, init } = lastCall();
    expect(url).toBe("/api/media/playlists/pl1");
    expect(init.method).toBe("PATCH");
    expect(bodyOf(init)).toEqual({ name: "Renamed" });
    expect(updated.name).toBe("Renamed");
  });

  it("DELETEs the playlist to 204", async () => {
    fetchMock.mockImplementation(async () => new Response(null, { status: 204 }));
    await deleteMediaPlaylist("pl/1");
    expect(lastCall().url).toBe("/api/media/playlists/pl%2F1"); // path-escaped
    expect(lastCall().init.method).toBe("DELETE");
  });

  it("GETs the playlist entries page", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { items: [ITEM], total: 1 }));
    const page = await fetchMediaPlaylistItems("pl1");
    expect(lastCall().url).toBe("/api/media/playlists/pl1/items"); // media.go route literal
    expect(lastCall().init.method).toBe("GET");
    expect(page).toEqual({ items: [ITEM], total: 1 });
  });

  it("adds entries with a POST body {itemIds} (204)", async () => {
    fetchMock.mockImplementation(async () => new Response(null, { status: 204 }));
    await addMediaPlaylistItems("pl1", ["mv1", "mv2"]);
    const { init } = lastCall();
    expect(lastCall().url).toBe("/api/media/playlists/pl1/items");
    expect(init.method).toBe("POST");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-media-1");
    expect(headersOf(init)[IDEMPOTENCY_HEADER_NAME]).toBeTruthy();
    expect(bodyOf(init)).toEqual({ itemIds: ["mv1", "mv2"] });
  });

  it("removes entries with a DELETE BODY {itemIds} — item ids, server resolves entry ids", async () => {
    fetchMock.mockImplementation(async () => new Response(null, { status: 204 }));
    await removeMediaPlaylistItems("pl1", ["mv1"]);
    const { init } = lastCall();
    expect(lastCall().url).toBe("/api/media/playlists/pl1/items");
    expect(init.method).toBe("DELETE");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-media-1");
    expect(bodyOf(init)).toEqual({ itemIds: ["mv1"] });
  });

  it("surfaces the typed NOT_IMPLEMENTED envelope verbatim (assembly without the capability face)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(501, {
        error: { code: "NOT_IMPLEMENTED", message: "media playlists are not wired into this assembly" },
      }),
    );
    const err = await createMediaPlaylist("X").catch((e: unknown) => e);
    expect(isApiError(err)).toBe(true);
    expect((err as ApiError).status).toBe(501);
    expect((err as ApiError).code).toBe("NOT_IMPLEMENTED");
  });
});

describe("media download egress (phase-2)", () => {
  it("POSTs /api/media/items/{id}/download and decodes the ticket plan", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { id: "i1", resourceUrl: "/api/media/resources/tkt-dl" }),
    );
    const plan = await downloadMediaItem("i1");
    const { url, init } = lastCall();
    expect(url).toBe("/api/media/items/i1/download"); // media.go route literal
    expect(MEDIA_ITEM_DOWNLOAD_PATH).toBe("/api/media/items/{id}/download");
    expect(init.method).toBe("POST");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-media-1");
    expect(headersOf(init)[IDEMPOTENCY_HEADER_NAME]).toBeTruthy();
    // The resourceUrl is a Naslo TICKET route — never an upstream URL (§5.8).
    expect(plan.id).toBe("i1");
    expect(plan.resourceUrl).toBe("/api/media/resources/tkt-dl");
    expect(plan.resourceUrl.startsWith("/api/media/resources/")).toBe(true);
  });
});

describe("media collection write routes (phase-2)", () => {
  const COLLECTION = { id: "col9", name: "Space trilogy", type: "BoxSet", isFolder: true, played: false, isFavorite: false };

  it("POSTs /api/media/collections with {name,itemIds} and decodes the read-back projection", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(201, COLLECTION));
    const created = await createMediaCollection("Space trilogy", ["mv1"]);
    const { url, init } = lastCall();
    expect(url).toBe(MEDIA_COLLECTIONS_PATH); // media.go route literal
    expect(url).toBe("/api/media/collections");
    expect(init.method).toBe("POST");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-media-1");
    expect(headersOf(init)[IDEMPOTENCY_HEADER_NAME]).toBeTruthy();
    expect(bodyOf(init)).toEqual({ name: "Space trilogy", itemIds: ["mv1"] });
    expect(created).toEqual(COLLECTION);
  });

  it("sends itemIds: [] when no initial content is requested (server omits the upstream Ids)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(201, COLLECTION));
    await createMediaCollection("Empty set");
    expect(bodyOf(lastCall().init)).toEqual({ name: "Empty set", itemIds: [] });
  });

  it("DELETEs the collection to 204 (path-escaped)", async () => {
    fetchMock.mockImplementation(async () => new Response(null, { status: 204 }));
    await deleteMediaCollection("col/9");
    expect(lastCall().url).toBe("/api/media/collections/col%2F9");
    expect(lastCall().init.method).toBe("DELETE");
  });

  it("adds entries with a POST body {itemIds} (204)", async () => {
    fetchMock.mockImplementation(async () => new Response(null, { status: 204 }));
    await addMediaCollectionItems("col9", ["mv1"]);
    const { init } = lastCall();
    expect(lastCall().url).toBe("/api/media/collections/col9/items");
    expect(lastCall().url.startsWith("/api/media/collections/")).toBe(true); // media.go route literal
    expect(init.method).toBe("POST");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-media-1");
    expect(headersOf(init)[IDEMPOTENCY_HEADER_NAME]).toBeTruthy();
    expect(bodyOf(init)).toEqual({ itemIds: ["mv1"] });
  });

  it("removes entries with a DELETE BODY {itemIds} — item ids, server verifies absence", async () => {
    fetchMock.mockImplementation(async () => new Response(null, { status: 204 }));
    await removeMediaCollectionItems("col9", ["mv1"]);
    const { init } = lastCall();
    expect(lastCall().url).toBe("/api/media/collections/col9/items");
    expect(init.method).toBe("DELETE");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-media-1");
    expect(bodyOf(init)).toEqual({ itemIds: ["mv1"] });
  });

  it("surfaces the typed 422 blank-name envelope verbatim (media.go serveCollectionCreate)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(422, {
        error: { code: "SCHEMA_INVALID", message: "media: collection name is required", details: { field: "name" } },
      }),
    );
    const err = await createMediaCollection(" ").catch((e: unknown) => e);
    expect(isApiError(err)).toBe(true);
    expect((err as ApiError).status).toBe(422);
    expect((err as ApiError).message).toBe("media: collection name is required");
  });
});
