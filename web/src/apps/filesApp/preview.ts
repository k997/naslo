/*
 * Preview/thumbnail support for the Files app (naslo-d9x.8).
 *
 * Server authority, UI honesty: the server's capability report is the
 * ONLY source for which preview entries render (无能力不显示入口 — the UI
 * never guesses a capability server-side); the server's typed refusals
 * are the ONLY source for failure states (visible, verbatim — never a
 * fabricated placeholder or a silent blank).
 *
 * The extension lists below are ENTRY hints only (which rows get a
 * preview/thumbnail affordance). Content authority stays server-side:
 * a renamed binary gets its preview refused with UNSUPPORTED and shows
 * the failure state; a "photo.jpg" that is actually text is answered as
 * text by the sniffer. Thumbnail entries are narrowed to png/jpeg/gif —
 * the server generates PNG thumbnails for those only (its stdlib
 * decoders), so firing requests it must refuse would manufacture fake
 * failure states for every webp row.
 *
 * Thumbnails cache by (rootId, wirePath, modTime) in a bounded FIFO —
 * the wire's modTime is the entry's content-identity word, so a same-name
 * replacement lands on a fresh key and the row re-render refetches
 * instead of serving the replaced file's old blob (naslo-lh0b; the
 * photosApp thumbhash URL version key is the precedent). A failure is
 * cached too (no auto-retry — the row keeps its visible failed marker
 * until a real reload of the listing). Requests run through a 2-slot
 * queue matching the server's generation budget (SERVER_BUSY is an
 * honest answer, not one to manufacture with unbounded parallelism).
 */
import {
  fetchThumbnail,
  fileErrorCode,
  fileErrorMessage,
  previewCapabilities,
  type PreviewCapabilities,
} from "../../api/files.ts";

/** Bounded cache: at most this many thumbnails stay resolved (FIFO). */
// Covers two complete 500-item Files grids without evicting their heads.
export const THUMBNAIL_CACHE_LIMIT = 1024;

/** In-flight thumbnail requests (the server generates at most 2
 * concurrently; matching the budget keeps honest failures rare). */
export const THUMBNAIL_CONCURRENCY = 2;

export type PreviewKind = "image" | "text" | "video" | "audio";

export interface PreviewFormat {
  kind: PreviewKind;
  /** Server-side thumbnail generation applies (png/jpeg/gif only). */
  thumbnail: boolean;
}

const IMAGE_EXTS = new Set(["png", "jpg", "jpeg", "gif", "webp", "bmp", "ico"]);
/** The server's thumbnail generation supports png/jpeg/gif; the UI only
 * offers it where the server will not refuse. */
const THUMBNAIL_EXTS = new Set(["png", "jpg", "jpeg", "gif"]);
const TEXT_EXTS = new Set([
  "txt", "md", "markdown", "log", "csv", "tsv", "json", "yaml", "yml", "toml",
  "ini", "conf", "cfg", "xml", "html", "htm", "js", "mjs", "cjs", "ts", "tsx",
  "jsx", "css", "sh", "bash", "zsh", "py", "rb", "go", "rs", "java", "c", "h",
  "cpp", "hpp", "sql", "env", "properties", "service", "desktop", "plist",
]);
const VIDEO_EXTS = new Set(["mp4", "webm", "mkv", "mov", "avi"]);
/** Audio (naslo-btdnk): the browser-decodable common set — the
 * capability report carries no audio axis (preview.{image,text,video}),
 * so the entry is extension-driven only (the ticket's letter of
 * 无能力不显示入口: the extension IS the front-end capability; the
 * bytes ride the authorized read face, and a server refusal — an
 * absent/forbidden path — still renders verbatim in the pane). */
const AUDIO_EXTS = new Set(["mp3", "m4a", "aac", "flac", "wav", "ogg", "oga", "opus", "weba"]);

/** The entry's preview shape for the CURRENT capability answer, or null
 * when this build offers no preview for it (no entry rendered). Audio is
 * the one extension-driven exception (no capability flag exists for it —
 * see AUDIO_EXTS). */
export function previewFormatOf(name: string, caps: PreviewCapabilities | null): PreviewFormat | null {
  const ext = extensionOf(name);
  if (ext === "") return null;
  if (AUDIO_EXTS.has(ext)) return { kind: "audio", thumbnail: false };
  if (caps === null) return null;
  if (IMAGE_EXTS.has(ext)) {
    if (!caps.preview.image) return null;
    return { kind: "image", thumbnail: caps.thumbnail.image && THUMBNAIL_EXTS.has(ext) };
  }
  if (TEXT_EXTS.has(ext) && caps.preview.text) return { kind: "text", thumbnail: false };
  if (VIDEO_EXTS.has(ext) && caps.preview.video) return { kind: "video", thumbnail: false };
  return null;
}

function extensionOf(name: string): string {
  const idx = name.lastIndexOf(".");
  if (idx <= 0 || idx === name.length - 1) return "";
  return name.slice(idx + 1).toLowerCase();
}

/* --------------------------------------------------------------------- */
/* Capability report cache (one fetch per page load; a failed fetch is    */
/* retried on the next window render — no capability is invented).        */
/* --------------------------------------------------------------------- */

let capsPromise: Promise<PreviewCapabilities> | null = null;

/** Loads (and caches) the server capability report. A refusal clears the
 * cache so the next caller retries; the rejection propagates verbatim. */
export function loadPreviewCapabilities(): Promise<PreviewCapabilities> {
  if (capsPromise === null) {
    capsPromise = previewCapabilities().catch((err: unknown) => {
      capsPromise = null; // failed evidence is not cached evidence
      throw err;
    });
  }
  return capsPromise;
}

/** Test seam: drops the cached capability report. */
export function resetPreviewCapabilitiesForTest(): void {
  capsPromise = null;
}

/* --------------------------------------------------------------------- */
/* Thumbnail cache + bounded queue                                        */
/* --------------------------------------------------------------------- */

export type ThumbnailState =
  | { state: "loading" }
  | { state: "ok"; url: string }
  | { state: "failed"; code: string; message: string };

interface ThumbFacts {
  rootId: string;
  path: string;
  token?: string;
}

const cache = new Map<string, ThumbnailState>();
const facts = new Map<string, ThumbFacts>();
const listeners = new Map<string, Set<(key: string) => void>>();
const queued = new Set<string>();
const waiting: string[] = [];
let inFlight = 0;

/** The cache key for one entry's thumbnail: root, wire path AND the
 * listing's modTime — the content-identity word. A same-name replacement
 * (new modTime on the relist) lands on a fresh key, so the row re-render
 * refetches instead of serving the replaced file's cached blob
 * (naslo-lh0b). */
export function thumbnailKey(rootId: string, wirePath: string, modTime: string): string {
  return `${rootId}\u0000${wirePath}\u0000${modTime}`;
}

/** Splits a cache key back into its (rootId, wirePath, modTime) parts
 * (invalidation judges entries by identity; NUL cannot occur in wire
 * paths or RFC3339 timestamps, so the separator is unambiguous). */
function splitKey(key: string): { rootId: string; path: string; modTime: string } {
  const parts = key.split("\u0000");
  return { rootId: parts[0] ?? "", path: parts[1] ?? "", modTime: parts.slice(2).join("\u0000") };
}

/** Synchronous cache read (the row renderer runs off this). */
export function thumbnailState(key: string): ThumbnailState | undefined {
  return cache.get(key);
}

/** Test seam: clears the cache and queue accounting (in-flight fetches
 * still land but settle on keys nobody reads). */
export function resetThumbnailsForTest(): void {
  for (const s of cache.values()) {
    if (s.state === "ok") URL.revokeObjectURL(s.url);
  }
  cache.clear();
  facts.clear();
  listeners.clear();
  queued.clear();
  waiting.length = 0;
  inFlight = 0;
}

/** Requests the thumbnail for one entry. Dedup: an already cached or
 * queued key never refires — the key carries the entry's modTime, so the
 * dedup is per CONTENT VERSION: a same-name replacement (new modTime on
 * the relist) is a fresh key and refires (naslo-lh0b). The listener fires
 * on every state transition for the key (the row renderer patches DOM by
 * data-thumb-key, surviving virtual-list churn). Returns the key. */
export function requestThumbnail(
  rootId: string,
  wirePath: string,
  modTime: string,
  objectToken: string | undefined,
  onChange?: (key: string) => void,
): string {
  const key = thumbnailKey(rootId, wirePath, modTime);
  if (onChange !== undefined && (queued.has(key) || !cache.has(key))) {
    let callbacks = listeners.get(key);
    if (callbacks === undefined) {
      callbacks = new Set();
      listeners.set(key, callbacks);
    }
    callbacks.add(onChange);
  }
  if (cache.has(key) || queued.has(key)) return key;
  queued.add(key);
  cache.set(key, { state: "loading" });
  facts.set(key, {
    rootId,
    path: wirePath,
    ...(objectToken !== undefined && objectToken !== "" ? { token: objectToken } : {}),
  });
  waiting.push(key);
  pump();
  return key;
}

/** Removes one view's settled-state callback without disturbing other
 * windows that are observing the same cached thumbnail. */
export function removeThumbnailListener(key: string, onChange: (key: string) => void): void {
  const callbacks = listeners.get(key);
  callbacks?.delete(onChange);
  if (callbacks?.size === 0) listeners.delete(key);
}

/** Drops every settled thumbnail of `rootId` whose (path, modTime)
 * identity `drop` rejects, revoking its object URL. A reset listing runs
 * this once its fresh page has landed: entries the fresh listing does not
 * confirm are stale evidence of replaced/removed files (naslo-lh0b) —
 * dropped now so a re-render refetches them, instead of serving the old
 * blob until FIFO eviction. Returns the number of entries dropped.
 * In-flight requests are left alone: they settle onto their own keys,
 * which nobody reads once the fresh listing is rendered. */
export function invalidateThumbnails(
  rootId: string,
  drop: (path: string, modTime: string) => boolean,
): number {
  let dropped = 0;
  for (const key of [...cache.keys()]) {
    const parts = splitKey(key);
    if (parts.rootId !== rootId || !drop(parts.path, parts.modTime)) continue;
    const state = cache.get(key);
    if (state !== undefined && state.state === "ok") URL.revokeObjectURL(state.url);
    cache.delete(key);
    dropped += 1;
  }
  return dropped;
}

function pump(): void {
  while (inFlight < THUMBNAIL_CONCURRENCY && waiting.length > 0) {
    const key = waiting.shift();
    if (key === undefined) return;
    inFlight += 1;
    void runThumbnail(key);
  }
}

async function runThumbnail(key: string): Promise<void> {
  const f = facts.get(key);
  try {
    if (f === undefined) throw new Error("preview: thumbnail facts lost before dispatch");
    const res = await fetchThumbnail({
      rootId: f.rootId,
      path: f.path,
      ...(f.token !== undefined ? { objectToken: f.token } : {}),
    });
    const blob = await res.blob();
    settle(key, { state: "ok", url: URL.createObjectURL(blob) });
  } catch (err: unknown) {
    settle(key, { state: "failed", code: fileErrorCode(err), message: fileErrorMessage(err) });
  } finally {
    inFlight -= 1;
    facts.delete(key);
    listeners.delete(key);
    pump();
  }
}

function settle(key: string, state: ThumbnailState): void {
  queued.delete(key);
  const previous = cache.get(key);
  if (previous !== undefined && previous.state === "ok") URL.revokeObjectURL(previous.url);
  cache.set(key, state);
  evictOverflow();
  for (const listener of listeners.get(key) ?? []) listener(key);
}

function evictOverflow(): void {
  let settled = [...cache.values()].filter((state) => state.state !== "loading").length;
  while (settled > THUMBNAIL_CACHE_LIMIT) {
    const oldest = [...cache.keys()].find((key) => !queued.has(key));
    if (oldest === undefined) break;
    const state = cache.get(oldest);
    if (state !== undefined && state.state === "ok") URL.revokeObjectURL(state.url);
    cache.delete(oldest);
    settled -= 1;
  }
}
