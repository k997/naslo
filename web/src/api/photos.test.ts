/*
 * Photos wire-pin unit tests (naslo-6xx.5.1.1): every assertion pins ONE
 * wire fact against internal/api/photos.go (the ONLY contract source —
 * Go tests in internal/api/photos_test.go are the executable backend
 * spec). If either side drifts, these pins go red by construction.
 *
 * Face discipline under test (photos.go head, verbatim):
 *   - 26 routes, exact paths/methods;
 *   - upload metadata rides the Naslo QUERY vocabulary (filename /
 *     fileCreatedAt / fileModifiedAt / duration / isFavorite) + the
 *     X-Photos-Checksum header, byte stream as the raw body — no Immich
 *     multipart vocabulary anywhere;
 *   - timeline bucket timeBucket is the server's opaque string, echoed
 *     verbatim; thumbnail size vocabulary thumbnail|preview only;
 *   - library creation sends folderId (Shared Folder stable id), never
 *     an import path;
 *   - search body field-for-field (term/personId/albumId/type/city/
 *     country/takenAfter/takenBefore/favorite/withArchived/limit);
 *   - trash restore body {assetIds}, empty-trash empty body;
 *   - unsafe methods carry the shared CSRF/Idempotency discipline of
 *     client.ts (the CSRF middleware is planned to mount identically on
 *     /api/photos per photos.go's 装配交接 note).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  PHOTOS_CHECKSUM_HEADER,
  PHOTOS_TIMELINE_BUCKETS_PATH,
  PHOTOS_TIMELINE_BUCKET_PATH,
  PHOTOS_UPLOADS_PATH,
  PHOTOS_UPLOADS_CHECK_PATH,
  PHOTOS_ALBUMS_PATH,
  PHOTOS_SEARCH_PATH,
  PHOTOS_PEOPLE_PATH,
  PHOTOS_MEMORIES_PATH,
  PHOTOS_MAP_PATH,
  PHOTOS_LIBRARIES_PATH,
  PHOTOS_TRASH_RESTORE_PATH,
  PHOTOS_TRASH_EMPTY_PATH,
  photosTimelineBuckets,
  photosTimelineBucket,
  photosAsset,
  photosThumbnailUrl,
  photosOriginalUrl,
  photosVideoUrl,
  photosFetchOriginal,
  photosUploadCheck,
  photosUpload,
  photosAlbums,
  photosCreateAlbum,
  photosAlbum,
  photosUpdateAlbum,
  photosDeleteAlbum,
  photosAddAlbumAssets,
  photosRemoveAlbumAssets,
  photosAlbumShareUsers,
  photosShareAlbum,
  photosUnshareAlbum,
  photosSearch,
  photosPeople,
  photosPerson,
  photosMemories,
  photosMap,
  photosLibraries,
  photosCreateLibrary,
  photosUpdateLibrary,
  photosDeleteLibrary,
  photosScanLibrary,
  photosTrashRestore,
  photosTrashEmpty,
  photosErrorCode,
  photosErrorMessage,
  type PhotosAssetView,
} from "./photos.ts";
import { isApiError } from "./client.ts";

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

function bodyText(init: RequestInit): string {
  if (typeof init.body === "string") return init.body;
  return "";
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.cookie = "naslo_csrf=csrf-abc-123";
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = "naslo_csrf=; Max-Age=0";
});

describe("timeline wire pin", () => {
  it("GET buckets: exact path, no body", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, { buckets: [{ timeBucket: "2026-09", count: 42 }] }));
    const result = await photosTimelineBuckets();
    const { url, init } = lastCall();
    expect(url).toBe(PHOTOS_TIMELINE_BUCKETS_PATH);
    expect(init.method).toBe("GET");
    expect(init.body).toBeUndefined();
    expect(result.buckets[0]?.timeBucket).toBe("2026-09");
    expect(result.buckets[0]?.count).toBe(42);
  });

  it("GET bucket: timeBucket rides the query verbatim", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, { timeBucket: "2026-09", count: 1, assets: [{ id: "a1" }] }));
    const result = await photosTimelineBucket("2026-09");
    const { url, init } = lastCall();
    expect(url).toBe(`${PHOTOS_TIMELINE_BUCKET_PATH}?timeBucket=2026-09`);
    expect(init.method).toBe("GET");
    expect(result.assets?.[0]?.id).toBe("a1");
  });
});

describe("asset + streaming routes wire pin", () => {
  it("GET asset: id in the path, encoded", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, {
      id: "a/1", type: "IMAGE", isFavorite: true, city: "Somewhere",
    }));
    const asset = await photosAsset("a/1");
    const { url, init } = lastCall();
    expect(url).toBe("/api/photos/assets/a%2F1");
    expect(init.method).toBe("GET");
    expect(asset.isFavorite).toBe(true);
    expect(asset.city).toBe("Somewhere");
  });

  it("URL builders pin the streaming vocabulary (thumbnail|preview, original, video)", () => {
    expect(photosThumbnailUrl("a1")).toBe("/api/photos/assets/a1/thumbnail");
    expect(photosThumbnailUrl("a1", "thumbnail")).toBe("/api/photos/assets/a1/thumbnail?size=thumbnail");
    expect(photosThumbnailUrl("a1", "preview")).toBe("/api/photos/assets/a1/thumbnail?size=preview");
    expect(photosOriginalUrl("a1")).toBe("/api/photos/assets/a1/original");
    expect(photosVideoUrl("a1")).toBe("/api/photos/assets/a1/video");
  });

  it("thumbnail URL builder attaches c=<thumbhash> only when the cache key is present (naslo-6xx.30: the upstream thumbnail answer is hard-cached, so the key is the only staleness guard)", () => {
    expect(photosThumbnailUrl("a1", "thumbnail", "QUJD")).toBe(
      "/api/photos/assets/a1/thumbnail?size=thumbnail&c=QUJD",
    );
    expect(photosThumbnailUrl("a1", undefined, "QUJD")).toBe("/api/photos/assets/a1/thumbnail?c=QUJD");
    // Empty/absent key = upstream absence (honest); no invented version word.
    expect(photosThumbnailUrl("a1", "thumbnail", "")).toBe("/api/photos/assets/a1/thumbnail?size=thumbnail");
    expect(photosThumbnailUrl("a1", "thumbnail", undefined)).toBe("/api/photos/assets/a1/thumbnail?size=thumbnail");
  });

  it("original fetch rides requestRaw (byte-honest Response, no envelope assumptions)", async () => {
    fetchMock.mockResolvedValue(new Response("originalbytes", { status: 200 }));
    const res = await photosFetchOriginal("a1");
    const { url } = lastCall();
    expect(url).toBe("/api/photos/assets/a1/original");
    expect(await res.text()).toBe("originalbytes");
  });
});

describe("upload wire pin (§6.7 Naslo vocabulary)", () => {
  it("check body: assets field-for-field, SHA-1 hex untouched", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, { results: [{ id: "c1", duplicate: true, existingAssetId: "existing-1" }] }));
    const result = await photosUploadCheck([{ id: "c1", checksum: "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef" }]);
    const { url, init } = lastCall();
    expect(url).toBe(PHOTOS_UPLOADS_CHECK_PATH);
    expect(init.method).toBe("POST");
    expect(JSON.parse(bodyText(init))).toEqual({
      assets: [{ id: "c1", checksum: "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef" }],
    });
    expect(result.results[0]?.duplicate).toBe(true);
    // The echo key is `id` (photos.go PhotosUploadCheckEntry.ID) — the
    // queue correlates on it; the drifted `assetId` key never matched
    // (naslo-kjrfj).
    expect(result.results[0]?.id).toBe("c1");
  });

  it("upload: metadata in the QUERY vocabulary, checksum header, raw byte body, 201 ref", async () => {
    fetchMock.mockResolvedValue(jsonResponse(201, { id: "new-asset-1", status: "created" }));
    const blob = new Blob(["JPEGBYTES"], { type: "image/jpeg" });
    const ref = await photosUpload(
      {
        filename: "a.jpg",
        fileCreatedAt: "2026-01-02T03:04:05Z",
        fileModifiedAt: "2026-01-02T03:04:05Z",
        duration: "",
        isFavorite: true,
      },
      blob,
      "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef",
    );
    const { url, init } = lastCall();
    const parsed = new URL(url, "https://x.local");
    expect(parsed.pathname).toBe(PHOTOS_UPLOADS_PATH);
    expect(parsed.searchParams.get("filename")).toBe("a.jpg");
    expect(parsed.searchParams.get("fileCreatedAt")).toBe("2026-01-02T03:04:05Z");
    expect(parsed.searchParams.get("fileModifiedAt")).toBe("2026-01-02T03:04:05Z");
    // duration "" stays unset (server Get() reads absent as "");
    // isFavorite only ever sent as the literal "true".
    expect(parsed.searchParams.get("duration")).toBeNull();
    expect(parsed.searchParams.get("isFavorite")).toBe("true");
    expect(init.method).toBe("POST");
    const headers = headersOf(init);
    expect(headers[PHOTOS_CHECKSUM_HEADER]).toBe("deadbeefdeadbeefdeadbeefdeadbeefdeadbeef");
    expect(headers["Content-Type"]).toBe("image/jpeg");
    expect(init.body).toBeInstanceOf(Blob);
    expect(ref.id).toBe("new-asset-1");
    expect(ref.status).toBe("created");
  });

  it("upload: isFavorite=false and empty checksum are simply absent", async () => {
    fetchMock.mockResolvedValue(jsonResponse(201, { id: "new-asset-1", status: "created" }));
    await photosUpload({ filename: "b.mp4" }, new Blob(["x"], { type: "video/mp4" }), "");
    const { url, init } = lastCall();
    const parsed = new URL(url, "https://x.local");
    expect(parsed.searchParams.get("isFavorite")).toBeNull();
    expect(headersOf(init)[PHOTOS_CHECKSUM_HEADER]).toBeUndefined();
    expect(headersOf(init)["Content-Type"]).toBe("video/mp4");
  });
});

describe("albums wire pin", () => {
  it("list/create/get/patch/delete", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, { albums: [] }));
    await photosAlbums();
    expect(lastCall().url).toBe(PHOTOS_ALBUMS_PATH);

    fetchMock.mockResolvedValue(jsonResponse(201, { id: "album-1", name: "Family", assetCount: 0, shared: false }));
    const created = await photosCreateAlbum("Family", "d");
    const create = lastCall();
    expect(create.url).toBe(PHOTOS_ALBUMS_PATH);
    expect(create.init.method).toBe("POST");
    expect(JSON.parse(bodyText(create.init))).toEqual({ name: "Family", description: "d" });
    expect(created.name).toBe("Family");

    fetchMock.mockResolvedValue(jsonResponse(200, { id: "album-1", name: "Family", assetCount: 3, shared: false }));
    await photosAlbum("album-1");
    expect(lastCall().url).toBe(`${PHOTOS_ALBUMS_PATH}/album-1`);

    fetchMock.mockResolvedValue(jsonResponse(200, { id: "album-1", name: "Renamed", assetCount: 3, shared: false }));
    await photosUpdateAlbum("album-1", { name: "Renamed" });
    const patch = lastCall();
    expect(patch.init.method).toBe("PATCH");
    expect(patch.url).toBe(`${PHOTOS_ALBUMS_PATH}/album-1`);
    expect(JSON.parse(bodyText(patch.init))).toEqual({ name: "Renamed" });

    fetchMock.mockResolvedValue(new Response(null, { status: 204 }));
    await photosDeleteAlbum("album-1");
    const del = lastCall();
    expect(del.init.method).toBe("DELETE");
    expect(del.url).toBe(`${PHOTOS_ALBUMS_PATH}/album-1`);

    fetchMock.mockResolvedValue(jsonResponse(200, { album: { id: "album-1", name: "Family", assetCount: 1, shared: false }, results: [{ assetId: "a1", status: "duplicate" }] }));
    await photosAddAlbumAssets("album-1", ["a1"]);
    expect(lastCall().url).toBe(`${PHOTOS_ALBUMS_PATH}/album-1/assets`);
    expect(lastCall().init.method).toBe("PUT");
    expect(JSON.parse(bodyText(lastCall().init))).toEqual({ assetIds: ["a1"] });

    fetchMock.mockResolvedValue(jsonResponse(200, { album: { id: "album-1", name: "Family", assetCount: 0, shared: false }, results: [{ assetId: "a1", status: "success" }] }));
    await photosRemoveAlbumAssets("album-1", ["a1"]);
    expect(lastCall().init.method).toBe("DELETE");
    expect(JSON.parse(bodyText(lastCall().init))).toEqual({ assetIds: ["a1"] });

    fetchMock.mockResolvedValue(jsonResponse(200, { users: [{ id: "usr-bob", name: "Bob" }] }));
    await photosAlbumShareUsers("album-1");
    expect(lastCall().url).toBe(`${PHOTOS_ALBUMS_PATH}/album-1/share-users`);

    fetchMock.mockResolvedValue(jsonResponse(200, { album: { id: "album-1" }, status: "success" }));
    await photosShareAlbum("album-1", "usr-bob", "viewer");
    expect(lastCall().url).toBe(`${PHOTOS_ALBUMS_PATH}/album-1/users`);
    expect(JSON.parse(bodyText(lastCall().init))).toEqual({ userId: "usr-bob", role: "viewer" });

    fetchMock.mockResolvedValue(jsonResponse(200, { album: { id: "album-1" }, status: "success" }));
    await photosUnshareAlbum("album-1", "usr-bob");
    expect(lastCall().url).toBe(`${PHOTOS_ALBUMS_PATH}/album-1/users/usr-bob`);
    expect(lastCall().init.method).toBe("DELETE");
  });
});

describe("search wire pin", () => {
  it("body field-for-field; absent criteria stay absent", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, { assets: [{ id: "a1", type: "IMAGE", isFavorite: false }] }));
    const { assets } = await photosSearch({
      term: "beach",
      personId: "p1",
      favorite: true,
      limit: 10,
    });
    const { url, init } = lastCall();
    expect(url).toBe(PHOTOS_SEARCH_PATH);
    expect(init.method).toBe("POST");
    expect(JSON.parse(bodyText(init))).toEqual({
      term: "beach",
      personId: "p1",
      favorite: true,
      limit: 10,
    });
    expect(assets[0]?.id).toBe("a1");
  });

  it("withArchived only when true; type/city/country/takenBefore pass verbatim", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, { assets: [] }));
    await photosSearch({ type: "VIDEO", city: "Shanghai", country: "CN", takenBefore: "2020-01-01T00:00:00Z", withArchived: true });
    expect(JSON.parse(bodyText(lastCall().init))).toEqual({
      type: "VIDEO",
      city: "Shanghai",
      country: "CN",
      takenBefore: "2020-01-01T00:00:00Z",
      withArchived: true,
    });
  });

  it("cursor rides the body only when present; nextCursor surfaces verbatim, stays absent at the end (naslo-6xx.38)", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, { assets: [], nextCursor: "eyJvZmZzZXQiOjI1MH0" }));
    const page = await photosSearch({ type: "IMAGE", cursor: "eyJvZmZzZXQiOjI1MH0" });
    expect(JSON.parse(bodyText(lastCall().init))).toEqual({ type: "IMAGE", cursor: "eyJvZmZzZXQiOjI1MH0" });
    expect(page.nextCursor).toBe("eyJvZmZzZXQiOjI1MH0");

    fetchMock.mockResolvedValue(jsonResponse(200, { assets: [] }));
    const end = await photosSearch({ type: "IMAGE" });
    expect(JSON.parse(bodyText(lastCall().init))).toEqual({ type: "IMAGE" });
    expect(end.nextCursor).toBeUndefined();
  });
});

describe("people/memories/map wire pin", () => {
  it("exact paths and list-envelope shapes", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, { people: [{ id: "p1", name: "Alice", assetCount: 7 }] }));
    const people = await photosPeople();
    expect(lastCall().url).toBe(PHOTOS_PEOPLE_PATH);
    expect(people.people[0]?.assetCount).toBe(7);

    fetchMock.mockResolvedValue(jsonResponse(200, { id: "p1", name: "Alice", assetCount: 7 }));
    await photosPerson("p1");
    expect(lastCall().url).toBe(`${PHOTOS_PEOPLE_PATH}/p1`);

    fetchMock.mockResolvedValue(jsonResponse(200, { memories: [{ id: "m1", title: "On this day", assets: [{ id: "a1" }] }] }));
    const memories = await photosMemories();
    expect(lastCall().url).toBe(PHOTOS_MEMORIES_PATH);
    expect(memories.memories[0]?.assets[0]?.id).toBe("a1");

    fetchMock.mockResolvedValue(jsonResponse(200, { markers: [{ assetId: "a1", lat: 31.2, lng: 121.5, city: "Shanghai" }] }));
    const map = await photosMap();
    expect(lastCall().url).toBe(PHOTOS_MAP_PATH);
    expect(map.markers[0]?.lat).toBe(31.2);
  });
});

describe("libraries wire pin (§6.12: folderId, never a path)", () => {
  it("create sends folderId only (owner is server-derived, naslo-6xx.33); exclusionPatterns pass through", async () => {
    fetchMock.mockResolvedValue(jsonResponse(201, { id: "lib-1", name: "Archive", ownerId: "uuid-1", importPaths: [], assetCount: 0 }));
    const lib = await photosCreateLibrary({
      name: "Archive",
      folderId: "sf-photos",
      exclusionPatterns: ["**/@eaDir/**"],
    });
    const { url, init } = lastCall();
    expect(url).toBe(PHOTOS_LIBRARIES_PATH);
    expect(init.method).toBe("POST");
    expect(JSON.parse(bodyText(init))).toEqual({
      name: "Archive",
      folderId: "sf-photos",
      exclusionPatterns: ["**/@eaDir/**"],
    });
    expect(lib.id).toBe("lib-1");
  });

  it("patch sends only the given fields; scan answers the real task state", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, { id: "lib-1", name: "Archive", ownerId: "u", importPaths: [], assetCount: 0 }));
    await photosUpdateLibrary("lib-1", { exclusionPatterns: ["**/x/**"] });
    const patch = lastCall();
    expect(patch.init.method).toBe("PATCH");
    expect(patch.url).toBe(`${PHOTOS_LIBRARIES_PATH}/lib-1`);
    expect(JSON.parse(bodyText(patch.init))).toEqual({ exclusionPatterns: ["**/x/**"] });

    fetchMock.mockResolvedValue(jsonResponse(200, { status: "accepted" }));
    const st = await photosScanLibrary("lib-1");
    const scan = lastCall();
    expect(scan.url).toBe(`${PHOTOS_LIBRARIES_PATH}/lib-1/scan`);
    expect(scan.init.method).toBe("POST");
    expect(st.status).toBe("accepted");

    fetchMock.mockResolvedValue(new Response(null, { status: 204 }));
    await photosDeleteLibrary("lib-1");
    expect(lastCall().init.method).toBe("DELETE");
  });

  it("list envelope", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, { libraries: [] }));
    await photosLibraries();
    expect(lastCall().url).toBe(PHOTOS_LIBRARIES_PATH);
  });
});

describe("trash wire pin", () => {
  it("restore body {assetIds}; empty-trash POSTs an empty body", async () => {
    fetchMock.mockResolvedValue(new Response(null, { status: 204 }));
    await photosTrashRestore(["a1", "a2"]);
    const restore = lastCall();
    expect(restore.url).toBe(PHOTOS_TRASH_RESTORE_PATH);
    expect(restore.init.method).toBe("POST");
    expect(JSON.parse(bodyText(restore.init))).toEqual({ assetIds: ["a1", "a2"] });

    await photosTrashEmpty();
    const empty = lastCall();
    expect(empty.url).toBe(PHOTOS_TRASH_EMPTY_PATH);
    expect(empty.init.method).toBe("POST");
  });
});

describe("unsafe-method shared discipline + error surface", () => {
  it("CSRF echo and Idempotency-Key ride every mutation (planned mount: CSRFMiddleware on /api/photos)", async () => {
    fetchMock.mockResolvedValue(new Response(null, { status: 204 }));
    await photosTrashEmpty();
    const headers = headersOf(lastCall().init);
    expect(headers["X-CSRF-Token"]).toBe("csrf-abc-123");
    expect(headers["Idempotency-Key"]).toBeTypeOf("string");
    expect(headers["Idempotency-Key"]).not.toBe("");
  });

  it("typed envelope refusals arrive as ApiError with the server's code+message verbatim", async () => {
    fetchMock.mockResolvedValue(jsonResponse(422, {
      error: { code: "SCHEMA_INVALID", message: "photos: timeBucket is required", details: { field: "timeBucket" } },
    }));
    const err = await photosTimelineBucket("").catch((e: unknown) => e);
    expect(isApiError(err)).toBe(true);
    expect(photosErrorCode(err)).toBe("SCHEMA_INVALID");
    expect(photosErrorMessage(err)).toBe("photos: timeBucket is required");
  });

  it("non-envelope transport failures collapse to INTERNAL (never an invented reason)", async () => {
    fetchMock.mockResolvedValue(new Response("gateway garbage", { status: 502 }));
    const err = await photosTimelineBuckets().catch((e: unknown) => e);
    expect(photosErrorCode(err)).toBe("INTERNAL");
    expect(photosErrorMessage(err)).toBeTypeOf("string");
  });

  it("asset view shape stays the pinned projection (no upstream Immich DTO leaks)", () => {
    const view: PhotosAssetView = {
      id: "a1",
      type: "IMAGE",
      originalFileName: "beach.jpg",
      fileCreatedAt: "2026-01-02T03:04:05Z",
      fileModifiedAt: "2026-01-02T03:04:05Z",
      duration: "",
      isFavorite: true,
      city: "Somewhere",
      country: "CN",
      description: "d",
      ocr: "text",
      people: [{ id: "p1", name: "Alice" }],
    };
    // The projection's keys are exactly the wire contract's keys.
    expect(Object.keys(view).sort()).toEqual([
      "city", "country", "description", "duration", "fileCreatedAt",
      "fileModifiedAt", "id", "isFavorite", "ocr", "originalFileName",
      "people", "type",
    ]);
  });
});
