/*
 * Photos read/write-plane client (issue naslo-6xx.5.1.1). Wire contract
 * pinned field-for-field against internal/api/photos.go (route table in
 * the file head, §6.15 of docs/integrated-apps/immich.md = the only
 * contract source). Every wire DTO below mirrors one Go wire projection:
 *
 *   PhotosAssetRef          → api.PhotosAssetRef
 *   PhotosPersonRef         → api.PhotosPersonRef
 *   PhotosTimelineBucketView → api.PhotosTimelineBucketView
 *   PhotosAssetView         → api.PhotosAssetView
 *   PhotosAlbumView         → api.PhotosAlbumView
 *   PhotosPersonView        → api.PhotosPersonView
 *   PhotosMemoryView        → api.PhotosMemoryView
 *   PhotosMapMarkerView     → api.PhotosMapMarkerView
 *   PhotosLibraryView       → api.PhotosLibraryView
 *   PhotosScanState         → api.PhotosScanState
 *   PhotosUploadCheckRequest/Result/Entry → api.PhotosUploadCheck*
 *
 * Face discipline (photos.go head, verbatim): the client depends ONLY on
 * these Naslo routes; Immich DTOs and paths never leak here (the browser
 * gets no Immich accessToken and never sees the Immich URL — assets only
 * flow through this plane's streaming routes); upload metadata uses the
 * Naslo vocabulary (query parameters + the X-Photos-Checksum header),
 * never Immich multipart field names.
 *
 * Streaming routes (thumbnail/original/video/resources) are GETs: the
 * session cookie rides same-origin automatically, so <img>/<video> src
 * and <a download> use the URL builders directly; requestRaw powers the
 * byte-honest download path. Range/206 passthrough is the server's job
 * (photos_test.go TestPhotosStreamAndResourceRoutes) — the client never
 * fabricates range math.
 *
 * ERROR SURFACE: all refusals arrive as the shared {"error":{...}}
 * envelope with the same errs codes the rest of the SPA already carries
 * (UNAUTHORIZED 401 / PERMISSION_DENIED 403 / NOT_FOUND 404 /
 * SCHEMA_INVALID 422 / PAYLOAD_TOO_LARGE 413 / INTERNAL 500). The UI
 * renders code+message verbatim (UIP), never invents reasons.
 *
 * MOUNT STATUS: /api/photos IS mounted in cmd/nasd (wiring.go, the
 * photos route item CSRF-wrapped by api.CSRFMiddleware — the same
 * per-face gate as /api/media); this client talks to the live route.
 */
import { request, requestRaw, isApiError } from "./client.ts";

export const PHOTOS_TIMELINE_BUCKETS_PATH = "/api/photos/timeline/buckets";
export const PHOTOS_TIMELINE_BUCKET_PATH = "/api/photos/timeline/bucket";
export const PHOTOS_UPLOADS_PATH = "/api/photos/uploads";
export const PHOTOS_UPLOADS_CHECK_PATH = "/api/photos/uploads/check";
export const PHOTOS_ALBUMS_PATH = "/api/photos/albums";
export const PHOTOS_SEARCH_PATH = "/api/photos/search";
export const PHOTOS_PEOPLE_PATH = "/api/photos/people";
export const PHOTOS_MEMORIES_PATH = "/api/photos/memories";
export const PHOTOS_MAP_PATH = "/api/photos/map";
export const PHOTOS_LIBRARIES_PATH = "/api/photos/libraries";
export const PHOTOS_TRASH_RESTORE_PATH = "/api/photos/trash/restore";
export const PHOTOS_TRASH_EMPTY_PATH = "/api/photos/trash/empty";

/** The Naslo-vocabulary checksum header (photos.go serveUpload reads it;
 * the Immich field vocabulary is mapped adapter-side, never here). */
export const PHOTOS_CHECKSUM_HEADER = "X-Photos-Checksum";

/** Thumbnail size vocabulary (photos.go serveThumbnail: thumbnail|preview,
 * default thumbnail, foreign values 422). */
export type PhotosThumbnailSize = "thumbnail" | "preview";

/** Asset type vocabulary as projected by the wire (photos_test.go uses
 * "IMAGE"; the upstream Immich AssetType projects through verbatim). */
export type PhotosAssetType = "IMAGE" | "VIDEO" | "AUDIO" | string;

/** One timeline-bucket/memory asset reference. thumbhash (naslo-p72a) is
 * the upstream thumbnail-version word (base64, verbatim): present once the
 * bucket-face columnar decode / memory asset word lands in the projection,
 * so ref thumbnail URLs attach c=<thumbhash> (see photosThumbnailUrl).
 * Absent/empty = honest upstream absence — no invented version word. */
export interface PhotosAssetRef {
  id: string;
  thumbhash?: string;
}

export interface PhotosPersonRef {
  id: string;
  name?: string;
}

/** One timeline bucket: count face (buckets route) and asset face (bucket
 * route); the front end virtualizes per bucket — Naslo builds no photo
 * index of its own (§6.6). */
export interface PhotosTimelineBucketView {
  timeBucket: string;
  count: number;
  assets?: PhotosAssetRef[];
}

/** One asset's wire projection. EXIF/taken-time/location/OCR/people/
 * favorite/description facts are Immich's (§6.11) — rendered verbatim,
 * never recomputed client-side.
 *
 * thumbhash (naslo-6xx.30) is the upstream thumbnail-version word
 * (base64, verbatim): the official client keys thumbnail URLs with
 * c=<thumbhash> because the upstream thumbnail answer is HARD-cached
 * (live-pinned v3.2.4: Cache-Control "private, max-age=86400,
 * no-transform, stale-while-revalidate=2592000, stale-if-error=2592000")
 * — negotiation caching never happens within max-age, so after an asset
 * replacement/edit/thumbnail regeneration the same URL serves stale
 * bytes. Present on detail/search projections and on timeline-bucket/
 * memory refs (PhotosAssetRef, naslo-p72a: the bucket-face columnar
 * decode + adapter projection hops are landed); URLs attach the key
 * exactly when the word is present (no invented version word). */
export interface PhotosAssetView {
  id: string;
  type: PhotosAssetType;
  originalFileName?: string;
  fileCreatedAt?: string;
  fileModifiedAt?: string;
  duration?: string;
  isFavorite: boolean;
  thumbhash?: string;
  city?: string;
  country?: string;
  description?: string;
  ocr?: string;
  people?: PhotosPersonRef[];
}

export interface PhotosAlbumView {
  id: string;
  name: string;
  description?: string;
  assetCount: number;
  ownerId?: string;
  ownerName?: string;
  shared: boolean;
  canManageSharing?: boolean;
  members?: PhotosAlbumMemberView[];
}

export interface PhotosAlbumMemberView {
  userId: string;
  name: string;
  role: "owner" | "editor" | "viewer";
}

export interface PhotosAlbumShareUserView {
  id: string;
  name: string;
}

export interface PhotosAlbumAssetResultView {
  assetId: string;
  status: "success" | "duplicate" | "permission_denied" | "not_found" | "invalid" | "failed";
  reason?: string;
}

export interface PhotosPersonView {
  id: string;
  name: string;
  assetCount: number;
}

export interface PhotosMemoryView {
  id: string;
  title?: string;
  assets: PhotosAssetRef[];
}

export interface PhotosMapMarkerView {
  assetId: string;
  lat: number;
  lng: number;
  city?: string;
}

/** External Library projection (§6.12: paths and exclusion rules are
 * observable facts; owner is an Immich user, unrelated to file ACLs). */
export interface PhotosLibraryView {
  id: string;
  name: string;
  ownerId: string;
  importPaths: string[];
  exclusionPatterns?: string[];
  assetCount: number;
}

/** Create body: owner is server-derived from the session's §6.9 stable
 * mapping (naslo-6xx.33 — the client does not choose the owner; sending
 * one is an unknown field and 422s under strict decoding). The source is
 * ONLY a Shared Folder stable id — mount paths are curated facts derived
 * by the curation plane, never client parameters (photos.go
 * serveLibrariesCreate refuses raw paths with 422). */
export interface PhotosLibraryCreate {
  name: string;
  folderId: string;
  exclusionPatterns?: string[];
}

/** PATCH body (PATCH semantics here; upstream PUT details do not leak,
 * §6.12). Omitted fields are unchanged; the server refuses no-op patches
 * with 422. */
export interface PhotosLibraryUpdate {
  name?: string;
  exclusionPatterns?: string[];
}

/** Immich scan acknowledgement. A 204 means the request was accepted into
 * its queue; the pinned API exposes no per-library running/idle status. */
export interface PhotosScanState {
  status: "accepted" | "running" | "idle";
}

export interface PhotosUploadCheckAsset {
  /** The client-asset id (§6.7: the caller's own identifier). */
  id: string;
  /** SHA-1 hex (40 chars) — computed client-side per §6.7. */
  checksum: string;
}

/** One check verdict, as the wire writes it (photos.go
 * PhotosUploadCheckEntry / openapi.yaml photosUploadCheckResultResultsInner):
 * `id` is the CLIENT-asset id echoed back — the correlation key the queue
 * matches on. `duplicate` is the compat word for reason=="duplicate";
 * action/existingAssetId/isTrashed/reason ride along verbatim
 * (naslo-6xx.20; the web client drifted to `assetId` and never matched —
 * naslo-kjrfj). */
export interface PhotosUploadCheckEntry {
  id: string;
  action?: string;
  duplicate: boolean;
  existingAssetId?: string;
  isTrashed?: boolean;
  reason?: string;
}

export interface PhotosUploadCheckResult {
  results: PhotosUploadCheckEntry[];
}

/** POST /api/photos/uploads readback: `status` is the upstream dedup verdict
 * word ("created" | "duplicate", naslo-6xx.20) — a duplicate upload answers
 * 200+status=duplicate instead of 201, and the queue renders that as the
 * first-class duplicate terminal, never as a plain done (naslo-kjrfj). */
export interface PhotosUploadResult {
  id: string;
  status: "created" | "duplicate";
}

/** Upload declaration metadata (Naslo vocabulary). fileCreatedAt /
 * fileModifiedAt / duration are RFC3339/verbatim strings; isFavorite is
 * only sent when true (server reads isFavorite=="true"). */
export interface PhotosUploadMeta {
  filename: string;
  fileCreatedAt?: string;
  fileModifiedAt?: string;
  duration?: string;
  isFavorite?: boolean;
}

/** Search body (§6.8: the vocabulary projection of semantic/structured
 * search; at least one criterion is required server-side — an empty
 * filter answers 422 SCHEMA_INVALID and renders verbatim). limit must be
 * ≥ 1 when present. cursor (naslo-6xx.38) is the server's opaque
 * continuation token: absent on the first query, echoed back verbatim to
 * load the next page (structured face only — the smart face answers a
 * single page upstream). */
export interface PhotosSearchFilter {
  term?: string;
  personId?: string;
  albumId?: string;
  type?: string;
  city?: string;
  country?: string;
  takenAfter?: string;
  takenBefore?: string;
  favorite?: boolean;
  withArchived?: boolean;
  limit?: number;
  cursor?: string;
}

/* --------------------------------------------------------------------- */
/* Timeline                                                              */
/* --------------------------------------------------------------------- */

/** GET /api/photos/timeline/buckets — the count face. */
export function photosTimelineBuckets(opts: { signal?: AbortSignal } = {}): Promise<{ buckets: PhotosTimelineBucketView[] }> {
  return request(PHOTOS_TIMELINE_BUCKETS_PATH, {
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** GET /api/photos/timeline/bucket?timeBucket=X — one bucket's assets.
 * timeBucket is the server's opaque bucket string, echoed verbatim. */
export function photosTimelineBucket(timeBucket: string, opts: { signal?: AbortSignal } = {}): Promise<PhotosTimelineBucketView> {
  const q = new URLSearchParams({ timeBucket });
  return request(`${PHOTOS_TIMELINE_BUCKET_PATH}?${q.toString()}`, {
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/* --------------------------------------------------------------------- */
/* Assets + streaming routes                                             */
/* --------------------------------------------------------------------- */

const PHOTOS_ASSETS_PATH = "/api/photos/assets";

/** GET /api/photos/assets/{id} — the asset detail projection. */
export function photosAsset(assetId: string, opts: { signal?: AbortSignal } = {}): Promise<PhotosAssetView> {
  return request(`${PHOTOS_ASSETS_PATH}/${encodeURIComponent(assetId)}`, {
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** Streaming URL builders (GET + session cookie; safe for <img src>,
 * <video src>, <a download>). size is the pinned thumbnail|preview
 * vocabulary; the default (no query) means thumbnail server-side.
 *
 * cacheKey (naslo-6xx.30) is the upstream thumbhash word: when present it
 * rides the query as c=<thumbhash> so a regenerated/replaced asset gets a
 * fresh browser cache entry instead of the stale hard-cached bytes.
 * Absent/empty key = honest upstream absence (no invented version word).
 * Naslo's api plane neither reads nor forwards c= (live-pinned: upstream
 * ignores its value; it only participates in the browser cache key). */
export function photosThumbnailUrl(assetId: string, size?: PhotosThumbnailSize, cacheKey?: string): string {
  const base = `${PHOTOS_ASSETS_PATH}/${encodeURIComponent(assetId)}/thumbnail`;
  const q = new URLSearchParams();
  if (size !== undefined) q.set("size", size);
  if (cacheKey) q.set("c", cacheKey);
  const qs = q.toString();
  return qs === "" ? base : `${base}?${qs}`;
}

export function photosOriginalUrl(assetId: string): string {
  return `${PHOTOS_ASSETS_PATH}/${encodeURIComponent(assetId)}/original`;
}

export function photosVideoUrl(assetId: string): string {
  return `${PHOTOS_ASSETS_PATH}/${encodeURIComponent(assetId)}/video`;
}

/** Byte-honest original fetch (download flows): requestRaw hands back the
 * unread Response; refusals arrive as typed ApiError. */
export function photosFetchOriginal(assetId: string, opts: { signal?: AbortSignal } = {}): Promise<Response> {
  return requestRaw(photosOriginalUrl(assetId), {
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/* --------------------------------------------------------------------- */
/* Uploads (§6.7)                                                        */
/* --------------------------------------------------------------------- */

/** POST /api/photos/uploads/check — batch dedup check. The checksums are
 * client-computed SHA-1 hex digests; the server forwards the decision
 * (accept/duplicate per asset) without second-guessing it here. */
export function photosUploadCheck(assets: PhotosUploadCheckAsset[], opts: { signal?: AbortSignal } = {}): Promise<PhotosUploadCheckResult> {
  return request(PHOTOS_UPLOADS_CHECK_PATH, {
    method: "POST",
    jsonBody: { assets },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** POST /api/photos/uploads — one asset, one request (the atomic retry
 * unit, §6.7: "单个 asset 是重试原子单元"; no byte-offset resume is
 * claimed or supported on this wire). Metadata rides the Naslo query
 * vocabulary; the SHA-1 rides X-Photos-Checksum (may be empty); the byte
 * stream is the raw body (the plane does not parse multipart). 201 answers
 * the created readback; a duplicate answers 200 with
 * status="duplicate" (naslo-6xx.20 — dedup must be perceivable). */
export function photosUpload(
  meta: PhotosUploadMeta,
  body: Blob,
  checksum: string,
  opts: { signal?: AbortSignal } = {},
): Promise<PhotosUploadResult> {
  const q = new URLSearchParams();
  q.set("filename", meta.filename);
  if (meta.fileCreatedAt !== undefined && meta.fileCreatedAt !== "") q.set("fileCreatedAt", meta.fileCreatedAt);
  if (meta.fileModifiedAt !== undefined && meta.fileModifiedAt !== "") q.set("fileModifiedAt", meta.fileModifiedAt);
  if (meta.duration !== undefined && meta.duration !== "") q.set("duration", meta.duration);
  if (meta.isFavorite === true) q.set("isFavorite", "true");
  return request(`${PHOTOS_UPLOADS_PATH}?${q.toString()}`, {
    method: "POST",
    rawBody: body,
    headers: {
      // Content-Type passes through verbatim (the adapter maps the byte
      // stream; the plane never parses it).
      "Content-Type": body.type !== "" ? body.type : "application/octet-stream",
      ...(checksum !== "" ? { [PHOTOS_CHECKSUM_HEADER]: checksum } : {}),
    },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/* --------------------------------------------------------------------- */
/* Albums                                                                */
/* --------------------------------------------------------------------- */

export function photosAlbums(opts: { signal?: AbortSignal } = {}): Promise<{ albums: PhotosAlbumView[] }> {
  return request(PHOTOS_ALBUMS_PATH, {
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

export function photosCreateAlbum(name: string, description: string, opts: { signal?: AbortSignal } = {}): Promise<PhotosAlbumView> {
  return request(PHOTOS_ALBUMS_PATH, {
    method: "POST",
    jsonBody: { name, description },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

export function photosAlbum(albumId: string, opts: { signal?: AbortSignal } = {}): Promise<PhotosAlbumView> {
  return request(`${PHOTOS_ALBUMS_PATH}/${encodeURIComponent(albumId)}`, {
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** PATCH /api/photos/albums/{id} — both fields optional pointers; sending
 * neither is a server-side 422 (no-op patch), so callers pass at least
 * one changed field. */
export function photosUpdateAlbum(
  albumId: string,
  patch: { name?: string; description?: string },
  opts: { signal?: AbortSignal } = {},
): Promise<PhotosAlbumView> {
  return request(`${PHOTOS_ALBUMS_PATH}/${encodeURIComponent(albumId)}`, {
    method: "PATCH",
    jsonBody: {
      ...(patch.name !== undefined ? { name: patch.name } : {}),
      ...(patch.description !== undefined ? { description: patch.description } : {}),
    },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

export function photosDeleteAlbum(albumId: string, opts: { signal?: AbortSignal } = {}): Promise<void> {
  return request(`${PHOTOS_ALBUMS_PATH}/${encodeURIComponent(albumId)}`, {
    method: "DELETE",
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

export function photosAddAlbumAssets(albumId: string, assetIds: string[], opts: { signal?: AbortSignal } = {}): Promise<{ album: PhotosAlbumView; results: PhotosAlbumAssetResultView[] }> {
  return request(`${PHOTOS_ALBUMS_PATH}/${encodeURIComponent(albumId)}/assets`, {
    method: "PUT",
    jsonBody: { assetIds },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

export function photosRemoveAlbumAssets(albumId: string, assetIds: string[], opts: { signal?: AbortSignal } = {}): Promise<{ album: PhotosAlbumView; results: PhotosAlbumAssetResultView[] }> {
  return request(`${PHOTOS_ALBUMS_PATH}/${encodeURIComponent(albumId)}/assets`, {
    method: "DELETE",
    jsonBody: { assetIds },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

export function photosAlbumShareUsers(albumId: string, opts: { signal?: AbortSignal } = {}): Promise<{ users: PhotosAlbumShareUserView[] }> {
  return request(`${PHOTOS_ALBUMS_PATH}/${encodeURIComponent(albumId)}/share-users`, {
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

export function photosShareAlbum(albumId: string, userId: string, role: "editor" | "viewer", opts: { signal?: AbortSignal } = {}): Promise<{ album: PhotosAlbumView; status: string }> {
  return request(`${PHOTOS_ALBUMS_PATH}/${encodeURIComponent(albumId)}/users`, {
    method: "PUT",
    jsonBody: { userId, role },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

export function photosUnshareAlbum(albumId: string, userId: string, opts: { signal?: AbortSignal } = {}): Promise<{ album: PhotosAlbumView; status: string }> {
  return request(`${PHOTOS_ALBUMS_PATH}/${encodeURIComponent(albumId)}/users/${encodeURIComponent(userId)}`, {
    method: "DELETE",
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/* --------------------------------------------------------------------- */
/* Search                                                                */
/* --------------------------------------------------------------------- */

/** POST /api/photos/search — the only structured/semantic search face.
 * The filter is passed through verbatim; the server owns criterion
 * validation (an empty filter is a typed 422). nextCursor (naslo-6xx.38)
 * is the continuation word: present = more pages (echo it back as
 * cursor), absent = end of pages — including the smart face, which
 * answers a single page upstream and never offers one (honest absence). */
export function photosSearch(filter: PhotosSearchFilter, opts: { signal?: AbortSignal } = {}): Promise<{ assets: PhotosAssetView[]; nextCursor?: string }> {
  return request(PHOTOS_SEARCH_PATH, {
    method: "POST",
    jsonBody: {
      ...(filter.term !== undefined && filter.term !== "" ? { term: filter.term } : {}),
      ...(filter.personId !== undefined && filter.personId !== "" ? { personId: filter.personId } : {}),
      ...(filter.albumId !== undefined && filter.albumId !== "" ? { albumId: filter.albumId } : {}),
      ...(filter.type !== undefined && filter.type !== "" ? { type: filter.type } : {}),
      ...(filter.city !== undefined && filter.city !== "" ? { city: filter.city } : {}),
      ...(filter.country !== undefined && filter.country !== "" ? { country: filter.country } : {}),
      ...(filter.takenAfter !== undefined && filter.takenAfter !== "" ? { takenAfter: filter.takenAfter } : {}),
      ...(filter.takenBefore !== undefined && filter.takenBefore !== "" ? { takenBefore: filter.takenBefore } : {}),
      ...(filter.favorite !== undefined ? { favorite: filter.favorite } : {}),
      ...(filter.withArchived === true ? { withArchived: true } : {}),
      ...(filter.limit !== undefined ? { limit: filter.limit } : {}),
      ...(filter.cursor !== undefined && filter.cursor !== "" ? { cursor: filter.cursor } : {}),
    },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/* --------------------------------------------------------------------- */
/* People / Memories / Map                                               */
/* --------------------------------------------------------------------- */

export function photosPeople(opts: { signal?: AbortSignal } = {}): Promise<{ people: PhotosPersonView[] }> {
  return request(PHOTOS_PEOPLE_PATH, {
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

export function photosPerson(personId: string, opts: { signal?: AbortSignal } = {}): Promise<PhotosPersonView> {
  return request(`${PHOTOS_PEOPLE_PATH}/${encodeURIComponent(personId)}`, {
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

export function photosMemories(opts: { signal?: AbortSignal } = {}): Promise<{ memories: PhotosMemoryView[] }> {
  return request(PHOTOS_MEMORIES_PATH, {
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

export function photosMap(opts: { signal?: AbortSignal } = {}): Promise<{ markers: PhotosMapMarkerView[] }> {
  return request(PHOTOS_MAP_PATH, {
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/* --------------------------------------------------------------------- */
/* Libraries (External Library, §6.12)                                   */
/* --------------------------------------------------------------------- */

export function photosLibraries(opts: { signal?: AbortSignal } = {}): Promise<{ libraries: PhotosLibraryView[] }> {
  return request(PHOTOS_LIBRARIES_PATH, {
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

export function photosCreateLibrary(req: PhotosLibraryCreate, opts: { signal?: AbortSignal } = {}): Promise<PhotosLibraryView> {
  return request(PHOTOS_LIBRARIES_PATH, {
    method: "POST",
    jsonBody: {
      name: req.name,
      folderId: req.folderId,
      ...(req.exclusionPatterns !== undefined ? { exclusionPatterns: req.exclusionPatterns } : {}),
    },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

export function photosUpdateLibrary(
  libraryId: string,
  patch: PhotosLibraryUpdate,
  opts: { signal?: AbortSignal } = {},
): Promise<PhotosLibraryView> {
  return request(`${PHOTOS_LIBRARIES_PATH}/${encodeURIComponent(libraryId)}`, {
    method: "PATCH",
    jsonBody: {
      ...(patch.name !== undefined ? { name: patch.name } : {}),
      ...(patch.exclusionPatterns !== undefined ? { exclusionPatterns: patch.exclusionPatterns } : {}),
    },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

export function photosDeleteLibrary(libraryId: string, opts: { signal?: AbortSignal } = {}): Promise<void> {
  return request(`${PHOTOS_LIBRARIES_PATH}/${encodeURIComponent(libraryId)}`, {
    method: "DELETE",
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** POST /api/photos/libraries/{id}/scan — returns accepted when Immich's
 * scan endpoint acknowledges the queue; it does not report running/idle. */
export function photosScanLibrary(libraryId: string, opts: { signal?: AbortSignal } = {}): Promise<PhotosScanState> {
  return request(`${PHOTOS_LIBRARIES_PATH}/${encodeURIComponent(libraryId)}/scan`, {
    method: "POST",
    jsonBody: {},
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/* --------------------------------------------------------------------- */
/* Trash                                                                 */
/* --------------------------------------------------------------------- */

/** POST /api/photos/trash/restore — restore explicit asset ids. */
export function photosTrashRestore(assetIds: string[], opts: { signal?: AbortSignal } = {}): Promise<void> {
  return request(PHOTOS_TRASH_RESTORE_PATH, {
    method: "POST",
    jsonBody: { assetIds },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** POST /api/photos/trash/empty — dangerous, unparameterized. */
export function photosTrashEmpty(opts: { signal?: AbortSignal } = {}): Promise<void> {
  return request(PHOTOS_TRASH_EMPTY_PATH, {
    method: "POST",
    jsonBody: {},
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/* --------------------------------------------------------------------- */
/* Error surfacing (same convention as api/files.ts helpers)             */
/* --------------------------------------------------------------------- */

/** The server's verbatim refusal code ("INTERNAL" for non-envelope
 * transport failures — the client never invents a server reason). */
export function photosErrorCode(err: unknown): string {
  if (isApiError(err)) return err.code;
  return "INTERNAL";
}

export function photosErrorMessage(err: unknown): string {
  if (isApiError(err)) return err.message;
  if (err instanceof Error && err.name === "AbortError") return "";
  return err instanceof Error ? err.message : "";
}
