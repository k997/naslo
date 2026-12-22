/*
 * Media product-plane client (issue naslo-6xx.6.1, phase-2 consumption
 * naslo-6xx.6.2). Wire contract pinned field-for-field against
 * internal/api/media.go (route table in the file header, Handler()):
 *
 *   GET    /api/media/home                → {libraries:[],resume:[],latest:[]}
 *   GET    /api/media/libraries           → {libraries:[MediaLibraryView]}
 *   POST   /api/media/libraries           201 → MediaLibraryView
 *   PATCH  /api/media/libraries/{id}      → MediaLibraryView (ACL only)
 *   DELETE /api/media/libraries/{id}      204
 *   POST   /api/media/libraries/{id}/scan → starts instance-wide scan
 *   GET    /api/media/scan               → {running,progressPercentage?}
 *   GET    /api/media/items               → {items:[],total}
 *   GET    /api/media/items/{id}          → MediaItemView
 *   GET    /api/media/search?q=           → {items:[]} (missing/blank q = 422)
 *   POST   /api/media/items/{id}/favorite       → {id,isFavorite}
 *   DELETE /api/media/items/{id}/favorite       → {id,isFavorite}
 *   POST   /api/media/items/{id}/played         → {id,played}
 *   DELETE /api/media/items/{id}/played         → {id,played}
 *   POST   /api/media/playback/{id}/prepare     → MediaPlaybackPlan
 *   POST   /api/media/playback/{id}/start       204
 *   POST   /api/media/playback/{id}/progress    204
 *   POST   /api/media/playback/{id}/stop        204
 *   GET    /api/media/resources/{ticket}  raw byte stream (session
 *                                                 re-validated per
 *                                                 request, Range/206
 *                                                 passthrough — media.go
 *                                                 serveResource)
 *
 * Phase-2 additions (naslo-6xx.6.2; optional capability faces on the Go
 * side — an assembly without them answers typed NOT_IMPLEMENTED, rendered
 * verbatim by the UI, never folded into a fake success):
 *
 *   POST   /api/media/playlists                 201 → MediaItem (Type=Playlist)
 *   PATCH  /api/media/playlists/{id}            → MediaItem (rename)
 *   DELETE /api/media/playlists/{id}            204
 *   GET    /api/media/playlists/{id}/items      → {items:[],total}
 *   POST   /api/media/playlists/{id}/items      204 body {itemIds}
 *   DELETE /api/media/playlists/{id}/items      204 body {itemIds} — the
 *          request body carries the entry ITEM ids; the server resolves
 *          them to the upstream entry ids (media.go playlistItemsVerb).
 *   POST   /api/media/items/{id}/download       → MediaDownloadPlan — the
 *          plan's resourceUrl is a TICKET route (§5.8 mechanism); the
 *          upstream permission (EnableContentDownloading) is enforced at
 *          the byte fetch, typed-passthrough there.
 *   POST   /api/media/collections               201 → MediaItem (Type=BoxSet)
 *   DELETE /api/media/collections/{id}          204
 *   POST   /api/media/collections/{id}/items    204 body {itemIds}
 *   DELETE /api/media/collections/{id}/items    204 body {itemIds}
 *
 * Shows-family reads (naslo-6xx.35; optional MediaShowsBackend capability
 * face on the Go side — absent assembly answers typed NOT_IMPLEMENTED,
 * rendered verbatim, never folded into a fake success):
 *
 *   GET    /api/media/nextup?limit=&seriesId=  → {items:[],total}
 *          (limit defaults server-side to 12; seriesId presence means
 *          "the next episode of THIS series" — the server excludes
 *          resumable entries so a naturally-finished episode never
 *          comes back as its own next-up)
 *   GET    /api/media/items/{id}/similar       → {items:[],total} (limit
 *          pinned to 12 server-side)
 *   GET    /api/media/items/{id}/seasons       → {items:[],total} (season
 *          entries carry childCount = episode count and
 *          unplayedItemCount from the UserData projection)
 *   GET    /api/media/items/{id}/episodes?seasonId=  → {items:[],total}
 *          (seasonId omitted = all seasons)
 *
 * Collection wire facts (media.go + integration pins): there is NO
 * collection rename route (playlists have PATCH; collections do not — no
 * rename UI is invented) and NO /collections/{id}/items read route — the
 * collection's content read face is the generic items query with
 * parentId (the upstream ParentId browse; GET /Items/{collId}/Items is
 * 404 upstream — playlist.go AddCollectionItems reads back through it).
 *
 * WIRE FACTS (media.go is the single source; upstream Jellyfin DTOs never
 * cross the integration boundary — §7.3):
 *   - MediaItemView: id,name,type,mediaType?,parentId?,year?,runtimeTicks?,
 *     container?,isFolder,played,isFavorite,playbackPositionTicks?,
 *     playedPercentage?,posterUrl?,backdropUrls?,streams?,mediaSources?
 *     (media.go; streams/mediaSources ride the DETAIL face only).
 *   - MediaLibraryView: libraryUid,name,collectionType,mountPath,
 *     sharedFolders,allowedPrincipals,refreshStatus,drift? (media.go:88-97).
 *   - items query params: parentId, recursive=true, types, sortBy,
 *     sortOrder, searchTerm, genre (repeatable), year (repeatable),
 *     filters, startIndex (non-negative int), limit (positive int)
 *     (media.go:376-418); response {items,total} with total = the upstream
 *     count projected verbatim.
 *   - create library body {name,collectionType,folders:[{id,mountPath,
 *     allowedPrincipals}]}; missing name/collectionType/folders = 422
 *     (media.go:300-330). PATCH body {allowedPrincipals} only.
 *   - prepare body MediaPlaybackRequest (media.go): the player reports
 *     CLIENT capabilities, the server builds the DeviceProfile — the
 *     client never touches upstream profile vocabulary (§5.7). The
 *     optional selection fields (naslo-w2uw: mediaSourceId /
 *     audioStreamIndex / subtitleStreamIndex) ride ONLY when set — unset
 *     keeps the historical body byte-identical. Plan:
 *     {playSessionId,method,resourceUrl,container?,runtimeTicks?} — the
 *     resourceUrl is a Naslo TICKET route (/api/media/resources/{ticket}),
 *     never an upstream URL (§5.8). The browser never sees a Jellyfin
 *     token or URL.
 *   - playback reports MediaPlaybackReport (media.go:152-161): start/
 *     progress/stop all REQUIRE playSessionId (missing = 422), answer 204
 *     (media.go:509-539).
 *   - errors: the shared errs envelope; every refusal renders verbatim
 *     through client.ts ApiError (client.ts discipline; formatRefusal in
 *     the UI). An upstream 401/403 passes through typed — no layer retries
 *     with different credentials (media.go header).
 *
 * Streaming: there is NO client-side fetch helper for resources — the
 * player hands the plan's resourceUrl to a native <video> src verbatim
 * (the session cookie rides same-origin; the element issues its own
 * Range requests and owns 206 handling; media.go passes Range through
 * to the gateway).
 */
import { request } from "./client.ts";

export const MEDIA_HOME_PATH = "/api/media/home";
export const MEDIA_LIBRARIES_PATH = "/api/media/libraries";
export const MEDIA_LIBRARY_SCAN_PATH = "/api/media/libraries/{id}/scan";
export const MEDIA_ITEMS_PATH = "/api/media/items";
export const MEDIA_ITEM_PATH = "/api/media/items/{id}";
export const MEDIA_SEARCH_PATH = "/api/media/search";
export const MEDIA_ITEM_FAVORITE_PATH = "/api/media/items/{id}/favorite";
export const MEDIA_ITEM_PLAYED_PATH = "/api/media/items/{id}/played";
export const MEDIA_PLAYBACK_PREPARE_PATH = "/api/media/playback/{id}/prepare";
export const MEDIA_PLAYBACK_START_PATH = "/api/media/playback/{id}/start";
export const MEDIA_PLAYBACK_PROGRESS_PATH = "/api/media/playback/{id}/progress";
export const MEDIA_PLAYBACK_STOP_PATH = "/api/media/playback/{id}/stop";
export const MEDIA_RESOURCES_PATH = "/api/media/resources/{ticket}";
export const MEDIA_PLAYLISTS_PATH = "/api/media/playlists";
export const MEDIA_PLAYLIST_ITEMS_PATH = "/api/media/playlists/{id}/items";
export const MEDIA_COLLECTIONS_PATH = "/api/media/collections";
export const MEDIA_COLLECTION_ITEMS_PATH = "/api/media/collections/{id}/items";
export const MEDIA_ITEM_DOWNLOAD_PATH = "/api/media/items/{id}/download";
export const MEDIA_NEXT_UP_PATH = "/api/media/nextup";
export const MEDIA_ITEM_SIMILAR_PATH = "/api/media/items/{id}/similar";
export const MEDIA_ITEM_SEASONS_PATH = "/api/media/items/{id}/seasons";
export const MEDIA_ITEM_EPISODES_PATH = "/api/media/items/{id}/episodes";

/** One media stream (field-for-field with api.MediaStreamView) — the
 * audio/subtitle/video track selector vocabulary. `index` is the value
 * the playback reports carry (MediaPlaybackReport.audioStreamIndex /
 * subtitleStreamIndex). Only the item DETAIL face carries streams (the
 * list faces omit the field — payload discipline, media.go MediaItemView). */
export interface MediaStream {
  index: number;
  type: string; // Video | Audio | Subtitle
  codec: string;
  language?: string;
  displayTitle?: string;
  title?: string;
  isDefault: boolean;
  isExternal: boolean;
  channels?: number;
}

/** One version of a multi-version item (field-for-field with
 * api.MediaSourceView, naslo-w2uw). `name` is the version label (the
 * upstream MediaSourceInfo.Name); `id` is the mediaSourceId the prepare
 * face takes. Only the item DETAIL face carries the list. */
export interface MediaSource {
  id: string;
  name?: string;
  container?: string;
  runtimeTicks?: number;
}

/** One media item (field-for-field with api.MediaItemView). */
export interface MediaItem {
  id: string;
  name: string;
  type: string;
  mediaType?: string;
  parentId?: string;
  year?: number;
  runtimeTicks?: number;
  container?: string;
  isFolder: boolean;
  played: boolean;
  isFavorite: boolean;
  playbackPositionTicks?: number;
  playedPercentage?: number;
  /** Naslo media resource ticket URLs; tag query is Jellyfin's image cache key. */
  posterUrl?: string;
  /** Index-addressed Backdrop ticket URLs for the item detail hero. */
  backdropUrls?: string[];
  streams?: MediaStream[];
  /** Version inventory for multi-version items (naslo-w2uw; detail face
   * only, omitted otherwise). */
  mediaSources?: MediaSource[];
  /** Shows-family vocabulary (naslo-6xx.35; all optional — omitted when
   * the server did not carry them): seriesId/seriesName hang an episode
   * back onto its series (the autoplay next-up query key / the NextUp
   * row's series label); indexNumber is the episode number; childCount
   * is the season's episode count (upstream fields=ItemCounts);
   * unplayedItemCount is the season's unplayed count (UserData). */
  seriesId?: string;
  seriesName?: string;
  indexNumber?: number;
  childCount?: number;
  unplayedItemCount?: number;
}

/** One media library (field-for-field with api.MediaLibraryView). */
export interface MediaLibrary {
  libraryUid: string;
  name: string;
  collectionType: string;
  mountPath: string;
  sharedFolders: string[];
  allowedPrincipals: string[];
  refreshStatus: string;
  drift?: string;
}

/** One page of the items read surface ({items,total}). */
export interface MediaItemsPage {
  items: MediaItem[];
  /** The upstream count projected verbatim (media.go:99-103). */
  total: number;
}

/** The Media Home aggregate. */
export interface MediaHome {
  libraries: MediaItem[];
  resume: MediaItem[];
  latest: MediaItem[];
}

/** One media source in a create-library request (api.MediaLibraryFolder). */
export interface MediaLibraryFolderInput {
  id: string;
  mountPath: string;
  allowedPrincipals: string[];
}

/** Items query — mirroring MediaItemsFilter through the query string
 * (media.go serveItems). genre/year are repeatable; startIndex/limit are
 * only sent when set; recursive is only sent as "true" (the server reads
 * the literal). */
export interface MediaItemsQuery {
  parentId?: string;
  recursive?: boolean;
  types?: string;
  sortBy?: string;
  sortOrder?: string;
  startIndex?: number;
  limit?: number;
  searchTerm?: string;
  genres?: string[];
  years?: string[];
  filters?: string;
}

/** Player capability report (api.MediaPlaybackRequest, §5.7). The
 * selection fields (naslo-w2uw) are OPTIONAL: absent fields are omitted
 * from the wire body entirely (the server's zero values keep the
 * historical behavior byte-for-byte). */
export interface MediaPlaybackCapabilities {
  containers: string[];
  videoCodecs: string[];
  audioCodecs: string[];
  hls: boolean;
  subtitleFormats: string[];
  maxWidth: number;
  maxHeight: number;
  maxBitrate: number;
  maxAudioChannels: number;
  /** Seek target in 100ns ticks (resume/start-from-beginning). */
  startTimeTicks: number;
  /** Version pick for multi-version items (a MediaSource.id); omitted
   * when unset — the upstream default-order source plays. */
  mediaSourceId?: string;
  /** Track picks for the NEXT prepare (values from MediaStream.index;
   * subtitle -1 = the upstream "off" vocabulary). Omitted when unset. */
  audioStreamIndex?: number;
  subtitleStreamIndex?: number;
}

/** The playback decision (api.MediaPlaybackPlan, §5.8). resourceUrl is a
 * Naslo ticket route — carried VERBATIM into the <video> src. */
export interface MediaPlaybackPlan {
  playSessionId: string;
  method: string;
  resourceUrl: string;
  container?: string;
  runtimeTicks?: number;
}

/** Playback state report (api.MediaPlaybackReport, §5.9). Optional fields
 * are omitted when undefined (omitempty on the Go side). */
export interface MediaPlaybackReport {
  playSessionId: string;
  positionTicks?: number;
  isPaused?: boolean;
  volumeLevel?: number;
  audioStreamIndex?: number;
  subtitleStreamIndex?: number;
  playMethod?: string;
}

/** The observed Jellyfin instance-wide scan task state. */
export interface MediaScanState {
  running: boolean;
  progressPercentage?: number;
}

/** The download egress decision (api.MediaDownloadPlan): the plan's
 * resourceUrl is a Naslo ticket route — hand it to the browser VERBATIM
 * (an <a download href>); the session cookie rides same-origin and the
 * gateway answers with the pinned headers (Content-Disposition rides —
 * gateway.go:281). Never an upstream URL (§5.8). */
export interface MediaDownloadPlan {
  id: string;
  resourceUrl: string;
}

function itemsQueryString(q: MediaItemsQuery): string {
  const v = new URLSearchParams();
  if (q.parentId !== undefined && q.parentId !== "") v.set("parentId", q.parentId);
  if (q.recursive === true) v.set("recursive", "true");
  if (q.types !== undefined && q.types !== "") v.set("types", q.types);
  if (q.sortBy !== undefined && q.sortBy !== "") v.set("sortBy", q.sortBy);
  if (q.sortOrder !== undefined && q.sortOrder !== "") v.set("sortOrder", q.sortOrder);
  if (q.startIndex !== undefined) v.set("startIndex", String(q.startIndex));
  if (q.limit !== undefined) v.set("limit", String(q.limit));
  if (q.searchTerm !== undefined && q.searchTerm !== "") v.set("searchTerm", q.searchTerm);
  for (const g of q.genres ?? []) v.append("genre", g);
  for (const y of q.years ?? []) v.append("year", y);
  if (q.filters !== undefined && q.filters !== "") v.set("filters", q.filters);
  const s = v.toString();
  return s === "" ? "" : `?${s}`;
}

/** GET /api/media/home — the home aggregate. */
export function fetchMediaHome(opts: { signal?: AbortSignal } = {}): Promise<MediaHome> {
  return request<MediaHome>(MEDIA_HOME_PATH, {
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** GET /api/media/libraries — the managed library list. */
export function fetchMediaLibraries(opts: { signal?: AbortSignal } = {}): Promise<MediaLibrary[]> {
  return request<{ libraries: MediaLibrary[] }>(MEDIA_LIBRARIES_PATH, {
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  }).then((body) => body.libraries);
}

/** POST /api/media/libraries — create a library from shared folders. */
export function createMediaLibrary(
  input: { name: string; collectionType: string; folders: MediaLibraryFolderInput[] },
  opts: { signal?: AbortSignal } = {},
): Promise<MediaLibrary> {
  return request<MediaLibrary>(MEDIA_LIBRARIES_PATH, {
    method: "POST",
    jsonBody: {
      name: input.name,
      collectionType: input.collectionType,
      folders: input.folders.map((f) => ({
        id: f.id,
        mountPath: f.mountPath,
        allowedPrincipals: f.allowedPrincipals,
      })),
    },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** PATCH /api/media/libraries/{id} — update the allowed principals only
 * (the route accepts nothing else; media.go:332-349). */
export function updateMediaLibraryACL(
  libraryUid: string,
  allowedPrincipals: string[],
  opts: { signal?: AbortSignal } = {},
): Promise<MediaLibrary> {
  return request<MediaLibrary>(MEDIA_LIBRARIES_PATH + "/" + encodeURIComponent(libraryUid), {
    method: "PATCH",
    jsonBody: { allowedPrincipals },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** DELETE /api/media/libraries/{id} — 204. */
export function deleteMediaLibrary(
  libraryUid: string,
  opts: { signal?: AbortSignal } = {},
): Promise<void> {
  return request<void>(MEDIA_LIBRARIES_PATH + "/" + encodeURIComponent(libraryUid), {
    method: "DELETE",
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** POST /api/media/libraries/{id}/scan — starts the instance-wide scan.
 * Jellyfin 12.1 has no per-library scan route; id is retained by Naslo's
 * route but does not narrow upstream scope. The response is an observation. */
export function scanMediaLibrary(
  libraryUid: string,
  opts: { signal?: AbortSignal } = {},
): Promise<MediaScanState> {
  return request<MediaScanState>(
    MEDIA_LIBRARIES_PATH + "/" + encodeURIComponent(libraryUid) + "/scan",
    {
      method: "POST",
      jsonBody: {},
      ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
    },
  );
}

/** GET /api/media/scan — observes the instance-wide scan without
 * enqueueing another one. */
export function fetchMediaScanStatus(opts: { signal?: AbortSignal } = {}): Promise<MediaScanState> {
  return request<MediaScanState>(
    "/api/media/scan",
    {
      method: "GET",
      ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
    },
  );
}

/** GET /api/media/items — one page of the item read surface. */
export function fetchMediaItems(
  q: MediaItemsQuery,
  opts: { signal?: AbortSignal } = {},
): Promise<MediaItemsPage> {
  return request<MediaItemsPage>(MEDIA_ITEMS_PATH + itemsQueryString(q), {
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** GET /api/media/items/{id} — one item. */
export function fetchMediaItem(
  itemID: string,
  opts: { signal?: AbortSignal } = {},
): Promise<MediaItem> {
  return request<MediaItem>(MEDIA_ITEMS_PATH + "/" + encodeURIComponent(itemID), {
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** GET /api/media/search?q= — server-side search (blank q is refused 422
 * server-side; the UI keeps the request keyed on a trimmed non-empty
 * term). */
export function searchMediaItems(
  term: string,
  opts: { signal?: AbortSignal } = {},
): Promise<MediaItem[]> {
  return request<{ items: MediaItem[] }>(
    MEDIA_SEARCH_PATH + "?q=" + encodeURIComponent(term),
    {
      ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
    },
  ).then((body) => body.items);
}

async function setItemFlag(
  itemID: string,
  segment: "favorite" | "played",
  on: boolean,
  opts: { signal?: AbortSignal },
): Promise<boolean> {
  const path =
    MEDIA_ITEMS_PATH +
    "/" +
    encodeURIComponent(itemID) +
    "/" +
    segment;
  const body = await request<Record<string, unknown>>(path, {
    method: on ? "POST" : "DELETE",
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
  const key = segment === "favorite" ? "isFavorite" : "played";
  return body[key] === true;
}

/** POST/DELETE /api/media/items/{id}/favorite — returns the server's
 * resulting state (the response body is authoritative, not the request). */
export function setMediaFavorite(
  itemID: string,
  on: boolean,
  opts: { signal?: AbortSignal } = {},
): Promise<boolean> {
  return setItemFlag(itemID, "favorite", on, opts);
}

/** POST/DELETE /api/media/items/{id}/played — returns the server's
 * resulting played state. */
export function setMediaPlayed(
  itemID: string,
  on: boolean,
  opts: { signal?: AbortSignal } = {},
): Promise<boolean> {
  return setItemFlag(itemID, "played", on, opts);
}

/** POST /api/media/playback/{id}/prepare — the capability report that
 * yields the playback plan (§5.7). */
export function prepareMediaPlayback(
  itemID: string,
  caps: MediaPlaybackCapabilities,
  opts: { signal?: AbortSignal } = {},
): Promise<MediaPlaybackPlan> {
  return request<MediaPlaybackPlan>(
    "/api/media/playback/" + encodeURIComponent(itemID) + "/prepare",
    {
      method: "POST",
      jsonBody: {
        containers: caps.containers,
        videoCodecs: caps.videoCodecs,
        audioCodecs: caps.audioCodecs,
        hls: caps.hls,
        subtitleFormats: caps.subtitleFormats,
        maxWidth: caps.maxWidth,
        maxHeight: caps.maxHeight,
        maxBitrate: caps.maxBitrate,
        maxAudioChannels: caps.maxAudioChannels,
        startTimeTicks: caps.startTimeTicks,
        // Selection params (naslo-w2uw): omitempty semantics — unset
        // fields never reach the wire (zero-regression default path).
        ...(caps.mediaSourceId !== undefined && caps.mediaSourceId !== ""
          ? { mediaSourceId: caps.mediaSourceId }
          : {}),
        ...(caps.audioStreamIndex !== undefined ? { audioStreamIndex: caps.audioStreamIndex } : {}),
        ...(caps.subtitleStreamIndex !== undefined
          ? { subtitleStreamIndex: caps.subtitleStreamIndex }
          : {}),
      },
      ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
    },
  );
}

async function playbackEvent(
  itemID: string,
  event: "start" | "progress" | "stop",
  report: MediaPlaybackReport,
  opts: { signal?: AbortSignal; keepalive?: boolean },
): Promise<void> {
  await request<void>("/api/media/playback/" + encodeURIComponent(itemID) + "/" + event, {
    method: "POST",
    jsonBody: {
      playSessionId: report.playSessionId,
      ...(report.positionTicks !== undefined ? { positionTicks: report.positionTicks } : {}),
      ...(report.isPaused !== undefined ? { isPaused: report.isPaused } : {}),
      ...(report.volumeLevel !== undefined ? { volumeLevel: report.volumeLevel } : {}),
      ...(report.audioStreamIndex !== undefined
        ? { audioStreamIndex: report.audioStreamIndex }
        : {}),
      ...(report.subtitleStreamIndex !== undefined
        ? { subtitleStreamIndex: report.subtitleStreamIndex }
        : {}),
      ...(report.playMethod !== undefined && report.playMethod !== ""
        ? { playMethod: report.playMethod }
        : {}),
    },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
    ...(opts.keepalive !== undefined ? { keepalive: opts.keepalive } : {}),
  });
}

/** POST /api/media/playback/{id}/start — 204. */
export function startMediaPlayback(
  itemID: string,
  report: MediaPlaybackReport,
  opts: { signal?: AbortSignal } = {},
): Promise<void> {
  return playbackEvent(itemID, "start", report, opts);
}

/** POST /api/media/playback/{id}/progress — 204. */
export function reportMediaPlaybackProgress(
  itemID: string,
  report: MediaPlaybackReport,
  opts: { signal?: AbortSignal } = {},
): Promise<void> {
  return playbackEvent(itemID, "progress", report, opts);
}

/** POST /api/media/playback/{id}/stop — 204. */
export function stopMediaPlayback(
  itemID: string,
  report: MediaPlaybackReport,
  opts: { signal?: AbortSignal; keepalive?: boolean } = {},
): Promise<void> {
  return playbackEvent(itemID, "stop", report, opts);
}

/* --- phase-2 consumption (naslo-6xx.6.2): playlists + download egress --- */

/** POST /api/media/playlists — create a playlist (201). itemIds is the
 * OPTIONAL initial content (the server omits the field when empty; the
 * upstream accepts a zero-entry creation — playlist.go pins the read-back). */
export function createMediaPlaylist(
  name: string,
  itemIDs: string[] = [],
  opts: { signal?: AbortSignal } = {},
): Promise<MediaItem> {
  return request<MediaItem>(MEDIA_PLAYLISTS_PATH, {
    method: "POST",
    jsonBody: { name, itemIds: itemIDs },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** PATCH /api/media/playlists/{id} — rename; the response is the server's
 * read-back projection (authoritative, never the request intent). */
export function renameMediaPlaylist(
  playlistID: string,
  name: string,
  opts: { signal?: AbortSignal } = {},
): Promise<MediaItem> {
  return request<MediaItem>(
    MEDIA_PLAYLISTS_PATH + "/" + encodeURIComponent(playlistID),
    {
      method: "PATCH",
      jsonBody: { name },
      ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
    },
  );
}

/** DELETE /api/media/playlists/{id} — 204. */
export function deleteMediaPlaylist(
  playlistID: string,
  opts: { signal?: AbortSignal } = {},
): Promise<void> {
  return request<void>(
    MEDIA_PLAYLISTS_PATH + "/" + encodeURIComponent(playlistID),
    {
      method: "DELETE",
      ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
    },
  );
}

/** GET /api/media/playlists/{id}/items — the playlist's entry page. */
export function fetchMediaPlaylistItems(
  playlistID: string,
  opts: { signal?: AbortSignal } = {},
): Promise<MediaItemsPage> {
  return request<MediaItemsPage>(
    MEDIA_PLAYLISTS_PATH + "/" + encodeURIComponent(playlistID) + "/items",
    {
      ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
    },
  );
}

async function playlistItemsVerb(
  playlistID: string,
  itemIDs: string[],
  method: "POST" | "DELETE",
  opts: { signal?: AbortSignal },
): Promise<void> {
  await request<void>(
    MEDIA_PLAYLISTS_PATH + "/" + encodeURIComponent(playlistID) + "/items",
    {
      method,
      jsonBody: { itemIds: itemIDs },
      ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
    },
  );
}

/** POST /api/media/playlists/{id}/items — add entries (204). */
export function addMediaPlaylistItems(
  playlistID: string,
  itemIDs: string[],
  opts: { signal?: AbortSignal } = {},
): Promise<void> {
  return playlistItemsVerb(playlistID, itemIDs, "POST", opts);
}

/** DELETE /api/media/playlists/{id}/items — remove entries (204). The
 * body carries the entries' ITEM ids; the server resolves the upstream
 * entry ids (media.go playlistItemsVerb → integration RemovePlaylistItems). */
export function removeMediaPlaylistItems(
  playlistID: string,
  itemIDs: string[],
  opts: { signal?: AbortSignal } = {},
): Promise<void> {
  return playlistItemsVerb(playlistID, itemIDs, "DELETE", opts);
}

/** POST /api/media/items/{id}/download — mint a download ticket. The
 * returned resourceUrl is the product resource route; visibility of the
 * button is NOT the authorization — an upstream refusal surfaces typed at
 * the byte fetch (media.go serveDownload; §5.3 UserPolicy is the real
 * execution point). */
export function downloadMediaItem(
  itemID: string,
  opts: { signal?: AbortSignal } = {},
): Promise<MediaDownloadPlan> {
  return request<MediaDownloadPlan>(
    "/api/media/items/" + encodeURIComponent(itemID) + "/download",
    {
      method: "POST",
      jsonBody: {},
      ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
    },
  );
}

/* --- phase-2 consumption: collections (BoxSet management surface) ------- */

/** POST /api/media/collections — create a collection (201). The 201 body
 * is the server's read-back projection (Type=BoxSet verified
 * upstream-side, playlist.go CreateCollection). Collection creation is a
 * MANAGEMENT verb upstream (a plain user's POST /Collections is 403 —
 * the control-plane face decides; a refusal renders verbatim). */
export function createMediaCollection(
  name: string,
  itemIDs: string[] = [],
  opts: { signal?: AbortSignal } = {},
): Promise<MediaItem> {
  return request<MediaItem>(MEDIA_COLLECTIONS_PATH, {
    method: "POST",
    jsonBody: { name, itemIds: itemIDs },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** DELETE /api/media/collections/{id} — 204. */
export function deleteMediaCollection(
  collectionID: string,
  opts: { signal?: AbortSignal } = {},
): Promise<void> {
  return request<void>(
    MEDIA_COLLECTIONS_PATH + "/" + encodeURIComponent(collectionID),
    {
      method: "DELETE",
      ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
    },
  );
}

/** POST /api/media/collections/{id}/items — add entries (204). The server
 * verifies presence by read-back through the ParentId browse face. */
export function addMediaCollectionItems(
  collectionID: string,
  itemIDs: string[],
  opts: { signal?: AbortSignal } = {},
): Promise<void> {
  return request<void>(
    MEDIA_COLLECTIONS_PATH + "/" + encodeURIComponent(collectionID) + "/items",
    {
      method: "POST",
      jsonBody: { itemIds: itemIDs },
      ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
    },
  );
}

/** DELETE /api/media/collections/{id}/items — remove entries (204). The
 * body carries the entries' ITEM ids; the server verifies absence by
 * read-back (playlist.go RemoveCollectionItems). */
export function removeMediaCollectionItems(
  collectionID: string,
  itemIDs: string[],
  opts: { signal?: AbortSignal } = {},
): Promise<void> {
  return request<void>(
    MEDIA_COLLECTIONS_PATH + "/" + encodeURIComponent(collectionID) + "/items",
    {
      method: "DELETE",
      jsonBody: { itemIds: itemIDs },
      ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
    },
  );
}

/* --- Shows-family reads (naslo-6xx.35) ----------------------------------- */

/** NextUp query — limit/seriesId ride ONLY when set (media.go serveNextUp
 * defaults limit to 12; seriesId presence switches the server to the
 * resumable-excluded "next episode of this series" semantics). */
export interface MediaNextUpQuery {
  limit?: number;
  seriesId?: string;
}

/** GET /api/media/nextup — the binge face (home NextUp row and the
 * player's post-end "next episode" both ride this route). */
export function fetchMediaNextUp(
  q: MediaNextUpQuery,
  opts: { signal?: AbortSignal } = {},
): Promise<MediaItemsPage> {
  const v = new URLSearchParams();
  if (q.limit !== undefined) v.set("limit", String(q.limit));
  if (q.seriesId !== undefined && q.seriesId !== "") v.set("seriesId", q.seriesId);
  const s = v.toString();
  return request<MediaItemsPage>(MEDIA_NEXT_UP_PATH + (s === "" ? "" : `?${s}`), {
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** GET /api/media/items/{id}/similar — the related-content row (page
 * length is pinned server-side; no client parameter exists). */
export function fetchMediaSimilar(
  itemID: string,
  opts: { signal?: AbortSignal } = {},
): Promise<MediaItemsPage> {
  return request<MediaItemsPage>(
    MEDIA_ITEMS_PATH + "/" + encodeURIComponent(itemID) + "/similar",
    {
      ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
    },
  );
}

/** GET /api/media/items/{id}/seasons — a series' season list (entries
 * carry childCount/unplayedItemCount when the server projected them). */
export function fetchMediaSeasons(
  seriesID: string,
  opts: { signal?: AbortSignal } = {},
): Promise<MediaItemsPage> {
  return request<MediaItemsPage>(
    MEDIA_ITEMS_PATH + "/" + encodeURIComponent(seriesID) + "/seasons",
    {
      ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
    },
  );
}

/** GET /api/media/items/{id}/episodes — a series' episode list; seasonID
 * narrows to one season, omitted = every season. */
export function fetchMediaEpisodes(
  seriesID: string,
  seasonID?: string,
  opts: { signal?: AbortSignal } = {},
): Promise<MediaItemsPage> {
  const suffix = seasonID !== undefined && seasonID !== "" ? `?seasonId=${encodeURIComponent(seasonID)}` : "";
  return request<MediaItemsPage>(
    MEDIA_ITEMS_PATH + "/" + encodeURIComponent(seriesID) + "/episodes" + suffix,
    {
      ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
    },
  );
}
