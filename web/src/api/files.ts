/*
 * Files read-plane client (issue naslo-53j.3, C 流; naslo-oivm.2 重锚).
 * Wire contract pinned against internal/api/files.go / files_roots.go:
 *
 *   GET  /api/v1/files/roots → {roots: [{id(spc-*), name, nestedUnder?}],
 *        virtualRootId} — the principal's covered Storage set; rootId 的
 *        唯一词形由此签发;空数组 = 诚实无存储空态。
 *   POST /api/v1/files/list  {rootId, path?, limit?, cursor?,
 *     sort?, order?, afterValue?}
 *     → {entries: [{name,isDir,size,modTime,objectToken?}], nextCursor?,
 *        nextCursorValue?, complete} — limit defaults to 100 server-side,
 *     max 500 (422 outside 1..500); the cursor is a server-signed OPAQUE
 *     string that is passed back VERBATIM (NX-0388 continuation binding).
 *     Server-side sort (naslo-nub6p): sort ∈ {name,size,mtime} (default
 *     name), order ∈ {asc,desc} (default asc); the wire words are omitted
 *     when default so pre-sort requests stay byte-identical. A size/mtime
 *     continuation also echoes afterValue — the server's nextCursorValue
 *     (the key half of the anchor; an explicit 0 is a real anchor) — beside
 *     the cursor and the same sort/order words, every page; a mismatching
 *     echo answers 422 SCHEMA_INVALID (same code as the over-cap limit).
 *     A continuation that cannot be honored answers 410 RESCAN_REQUIRED —
 *     the client's only correct move is to relist from the head, never to
 *     stitch pages.
 *   POST /api/v1/files/stat  {rootId, path?, objectToken?}
 *     → {name,path,isDir,size,modTime,objectToken}
 *   POST /api/v1/files/read  {rootId, path, objectToken?, range?}
 *     → RAW byte stream (application/octet-stream, Content-Length, Range
 *     capable); refusals use the JSON envelope. Download = requestRaw.
 *
 * PATH FORMAT (pinned against normalizeReadPath, internal/api/files.go):
 * wire paths are ROOT-RELATIVE — no leading slash (the API refuses
 * absolute paths with a 422) and the empty string addresses the root.
 * The UI speaks DISPLAY paths (absolute, "/" = root); conversion lives in
 * apps/filesApp (displayToWirePath), this module passes wire paths
 * through untouched.
 *
 * ERROR SURFACE: files.go declares four 410 codes (RESCAN_REQUIRED /
 * OBJECT_TOKEN_EXPIRED / OBJECT_GONE / OBJECT_DRIFTED) plus 404 NOT_FOUND
 * for unregistered roots (no existence leak) and 403 PERMISSION_DENIED.
 * client.ts declares the 410 family in its ApiErrorCode union and
 * ERROR_STATUS map (naslo-99oc 注记更新:早先「联合类型早于 410 系、会经
 * wire-drift 折 INTERNAL」的状态已过时), so decodeErrorEnvelope passes
 * these typed envelopes through untouched. fileErrorCode/fileErrorMessage
 * keep tolerating the legacy collapsed shape (INTERNAL +
 * details.unexpectedCode) as defense for older-binary peers.
 */
import { request, requestRaw, isApiError } from "./client.ts";

/** naslo-oivm.2 roots 枚举面(internal/api/files_roots.go):当前主体有效
 * 授权覆盖的 Storage 集合 + 虚拟聚合根标记。rootId 的唯一词形由此签发
 * (spc-* 空间 UID);虚拟根 id 只可列出,动词对其 typed 拒。 */
export const FILE_ROOTS_PATH = "/api/v1/files/roots";
export const FILE_LIST_PATH = "/api/v1/files/list";
export const FILE_STAT_PATH = "/api/v1/files/stat";
export const FILE_READ_PATH = "/api/v1/files/read";
/** naslo-d9x.8 preview/thumbnail face (internal/api/files_preview.go). */
export const FILE_PREVIEW_PATH = "/api/v1/files/preview";
export const FILE_THUMBNAIL_PATH = "/api/v1/files/thumbnail";
export const FILE_PREVIEW_CAPABILITIES_PATH = "/api/v1/files/preview/capabilities";
/** Operation-backed immutable archive creation (internal/api/files_archive.go). */
export const FILE_ARCHIVE_CREATE_PATH = "/api/v1/files/archive-create";
export const FILE_ARCHIVE_PATH = "/api/v1/files/archives/{uid}";

/** One visible Storage root (field-for-field with api.FilesRoot). nestedUnder
 * is the parent storage's id by binding-path prefix — present only when the
 * parent is itself visible to this principal (可见树只画可见边). */
export interface FileRoot {
  id: string;
  name: string;
  nestedUnder?: string;
}

/** GET /api/v1/files/roots answer. An EMPTY roots array is the honest
 * no-storage answer (never a fabricated default root); virtualRootId is the
 * listing-only aggregate marker (verbs on it are typed-refused). */
export interface FileRootsResult {
  roots: FileRoot[];
  virtualRootId: string;
}

/** GET /api/v1/files/roots — the principal's covered Storage set. */
export function listFileRoots(opts: { signal?: AbortSignal } = {}): Promise<FileRootsResult> {
  return request<FileRootsResult>(FILE_ROOTS_PATH, {
    method: "GET",
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** One directory entry (field-for-field with fileEntryWire). objectToken
 * is a server-minted handle for the entry's exact object identity
 * (Dev/Ino) — carried on download/stat so the backend can refuse drifted
 * objects with OBJECT_DRIFTED instead of serving the wrong bytes. */
export interface FileEntry {
  name: string;
  isDir: boolean;
  size: number;
  /** RFC3339 timestamp string, rendered verbatim (product data). */
  modTime: string;
  objectToken?: string;
}

export interface FileListResult {
  entries: FileEntry[];
  /** Opaque signed continuation; "" / absent = no further page. */
  nextCursor?: string;
  /** The window edge's sort-key value for the size/mtime sorts (naslo-nub6p):
   * the client echoes it back as afterValue beside the cursor and the same
   * sort/order words. A name-sort page carries none — the name is the whole
   * anchor there. */
  nextCursorValue?: number;
  complete: boolean;
}

export interface FileListQuery {
  rootId: string;
  /** Wire path: root-relative, "" = the root itself. */
  path?: string;
  limit?: number;
  cursor?: string;
  /** Server-side sort key (naslo-nub6p). "name" is the wire default and is
   * omitted from the body, so pre-sort requests stay byte-identical. */
  sort?: "name" | "size" | "mtime";
  /** Sort direction; "asc" is the wire default and is omitted. */
  order?: "asc" | "desc";
  /** Echo of nextCursorValue for a size/mtime continuation (explicit 0 is
   * a real anchor — an empty file's size or the epoch for mtime). */
  afterValue?: number;
}

export interface FileStat {
  name: string;
  path: string;
  isDir: boolean;
  size: number;
  modTime: string;
  objectToken: string;
}

export interface FileStatQuery {
  rootId: string;
  path?: string;
  objectToken?: string;
}

export interface FileArchiveCreateRequest {
  rootId: string;
  items: Array<{ path: string; objectToken: string }>;
  format: "zip" | "tar.gz";
  output: { mode: "download" } | { mode: "save"; rootId: string; path: string };
}

export interface FileArchiveSubmission {
  uid: string;
  operationId: string;
  state: string;
  progressDone: number;
  progressTotal: number;
}

/** POST /api/v1/files/archive-create — freeze selected object tokens into
 * an Operation-backed archive. Callers pin a key across an explicitly
 * retried submission whose first response may have been lost. */
export function createFileArchive(q: FileArchiveCreateRequest, opts: { signal?: AbortSignal; idempotencyKey?: string } = {}): Promise<FileArchiveSubmission> {
  return request<FileArchiveSubmission>(FILE_ARCHIVE_CREATE_PATH, {
    method: "POST",
    jsonBody: q,
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
    ...(opts.idempotencyKey !== undefined ? { idempotencyKey: opts.idempotencyKey } : {}),
  });
}

/** GET/HEAD /api/v1/files/archives/{uid} — HEAD observes operation progress
 * and completed download metadata without buffering archive bytes. */
export function headFileArchive(uid: string, opts: { signal?: AbortSignal } = {}): Promise<Response> {
  return requestRaw(FILE_ARCHIVE_PATH.replace("{uid}", encodeURIComponent(uid)), {
    method: "HEAD",
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** GET /api/v1/files/archives/{uid} — the completed archive's byte stream,
 * through the shared client boundary (naslo-twfx): a typed refusal decodes
 * into ApiError and a 401 raises the session-death event, exactly like
 * every other call — the browser-download shortcut is retired. */
export function downloadFileArchive(uid: string, opts: { signal?: AbortSignal } = {}): Promise<Response> {
  return requestRaw(FILE_ARCHIVE_PATH.replace("{uid}", encodeURIComponent(uid)), {
    method: "GET",
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

export interface FileReadQuery {
  rootId: string;
  /** Wire path: root-relative, never empty for read. */
  path: string;
  objectToken?: string;
  /** HTTP-Range style request, passed through verbatim. */
  range?: string;
}

/** POST /api/v1/files/list — one page of a directory walk. The cursor is
 * echoed back byte-for-byte; the caller owns page assembly. The sort word
 * form (naslo-nub6p) rides every page: sort/order are omitted when they
 * equal the wire defaults (pre-sort requests stay byte-identical), and a
 * size/mtime continuation carries the echoed afterValue key value. */
export function listFiles(q: FileListQuery, opts: { signal?: AbortSignal } = {}): Promise<FileListResult> {
  return request<FileListResult>(FILE_LIST_PATH, {
    method: "POST",
    jsonBody: {
      rootId: q.rootId,
      ...(q.path !== undefined && q.path !== "" ? { path: q.path } : {}),
      ...(q.limit !== undefined ? { limit: q.limit } : {}),
      ...(q.cursor !== undefined && q.cursor !== "" ? { cursor: q.cursor } : {}),
      ...(q.sort !== undefined && q.sort !== "name" ? { sort: q.sort } : {}),
      ...(q.order !== undefined && q.order !== "asc" ? { order: q.order } : {}),
      ...(q.afterValue !== undefined ? { afterValue: q.afterValue } : {}),
    },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** POST /api/v1/files/stat — one object's metadata (no content). */
export function statFile(q: FileStatQuery, opts: { signal?: AbortSignal } = {}): Promise<FileStat> {
  return request<FileStat>(FILE_STAT_PATH, {
    method: "POST",
    jsonBody: {
      rootId: q.rootId,
      ...(q.path !== undefined && q.path !== "" ? { path: q.path } : {}),
      ...(q.objectToken !== undefined && q.objectToken !== "" ? { objectToken: q.objectToken } : {}),
    },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** POST /api/v1/files/read — the byte stream escape hatch: hands back the
 * live Response UNREAD (caller streams body). Refusals still decode the
 * shared envelope into ApiError. Download uses this with the entry's
 * objectToken when one was minted. */
export function readFile(q: FileReadQuery, opts: { signal?: AbortSignal } = {}): Promise<Response> {
  return requestRaw(FILE_READ_PATH, {
    method: "POST",
    jsonBody: {
      rootId: q.rootId,
      path: q.path,
      ...(q.objectToken !== undefined && q.objectToken !== "" ? { objectToken: q.objectToken } : {}),
      ...(q.range !== undefined && q.range !== "" ? { range: q.range } : {}),
    },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/* --------------------------------------------------------------------- */
/* Server-refusal surfacing (UIP: the server's answer, verbatim)         */
/* --------------------------------------------------------------------- */

/** The server's error code for a files refusal. Works around the client.ts
 * union lag: codes outside the declared set collapse to INTERNAL with the
 * original code preserved in details.unexpectedCode — that detail IS the
 * server's answer and is surfaced, never re-derived or guessed. */
export function fileErrorCode(err: unknown): string {
  if (!isApiError(err)) return "INTERNAL";
  const unexpected = err.wire.details?.["unexpectedCode"];
  if (err.code === "INTERNAL" && unexpected !== undefined && unexpected !== "") return unexpected;
  return err.code;
}

/** The server's error message for a files refusal (see fileErrorCode). */
export function fileErrorMessage(err: unknown): string {
  if (!isApiError(err)) return err instanceof Error ? err.message : String(err);
  const serverMessage = err.wire.details?.["serverMessage"];
  if (err.code === "INTERNAL" && serverMessage !== undefined && serverMessage !== "") {
    return serverMessage;
  }
  return err.message;
}

/** True for the files.go 410 family (RESCAN_REQUIRED / OBJECT_TOKEN_EXPIRED
 * / OBJECT_GONE / OBJECT_DRIFTED — all fixed status 410). Every one of
 * them invalidates the client's local page/cursor state: the only correct
 * handling is to drop local pages and re-read from the head. Status-based
 * on purpose — it holds regardless of which side of the envelope collapse
 * the code landed on. */
export function isFilesRescanRequired(err: unknown): boolean {
  return isApiError(err) && err.status === 410;
}

/* --------------------------------------------------------------------- */
/* Preview / thumbnail face (naslo-d9x.8, internal/api/files_preview.go)  */
/* --------------------------------------------------------------------- */

/** The server's capability report (无能力不显示入口: the UI renders
 * preview entries strictly from this answer — it never guesses a
 * capability server-side). `limits` echoes the enforced budgets so
 * oversize files can be refused predictably; the server enforces
 * regardless. `office` is the ONLYOFFICE DS axis (naslo-wsgw7): a
 * connected document server upgrades the lightweight read-only office
 * viewers (docx/xlsx) and the officeMissing fallbacks (doc/ppt/…) to
 * engine editing sessions; unconnected deployments answer
 * {available:false, formats:[]} and planOpen keeps the lightweight
 * verdicts. */
export interface PreviewCapabilities {
  preview: { image: boolean; text: boolean; video: boolean };
  thumbnail: { image: boolean };
  limits: {
    maxPreviewBytes: number;
    maxTextSampleBytes: number;
    maxThumbnailSourceBytes: number;
  };
  office: { available: boolean; formats: string[] };
  /** 归档解压路由是否挂载(naslo-9o28c,files_extract.go 条件装配的同一
   * 事实):未接线的部署不渲染解压入口(§2 无能力不显示入口)。 */
  extract: boolean;
}

/** POST /api/v1/files/preview/capabilities — the static capability answer
 * (session-gated; names no object, so no per-path authorization). */
export function previewCapabilities(opts: { signal?: AbortSignal } = {}): Promise<PreviewCapabilities> {
  return request<PreviewCapabilities>(FILE_PREVIEW_CAPABILITIES_PATH, {
    method: "POST",
    jsonBody: {},
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

export interface PreviewQuery {
  rootId: string;
  /** Wire path: root-relative, never empty. */
  path: string;
  objectToken?: string;
}

/** POST /api/v1/files/preview — image bytes / text sample / video bytes
 * (capability-flagged). The successful Response is handed back UNREAD
 * (caller picks img/pre consumption); refusals decode the shared envelope
 * (413 PAYLOAD_TOO_LARGE / 422 UNSUPPORTED / 403 PERMISSION_DENIED). */
export function fetchPreview(q: PreviewQuery, opts: { signal?: AbortSignal } = {}): Promise<Response> {
  return requestRaw(FILE_PREVIEW_PATH, {
    method: "POST",
    jsonBody: {
      rootId: q.rootId,
      path: q.path,
      ...(q.objectToken !== undefined && q.objectToken !== "" ? { objectToken: q.objectToken } : {}),
    },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** POST /api/v1/files/thumbnail — the server-generated PNG thumbnail.
 * Same raw-Response shape; generation failures are the engine's typed
 * refusals (SERVER_BUSY / PAYLOAD_TOO_LARGE / UNSUPPORTED / TIMEOUT) and
 * surface as visible failure states, never as a fabricated placeholder. */
export function fetchThumbnail(q: PreviewQuery, opts: { signal?: AbortSignal } = {}): Promise<Response> {
  return requestRaw(FILE_THUMBNAIL_PATH, {
    method: "POST",
    jsonBody: {
      rootId: q.rootId,
      path: q.path,
      ...(q.objectToken !== undefined && q.objectToken !== "" ? { objectToken: q.objectToken } : {}),
    },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

// ---------------------------------------------------------------------------
// naslo-tijz write plane (internal/api/files_write.go): synchronous
// single-object verbs (200 + post-effect observation) and the batch face
// (202 + accepted Operation view). All verbs are session-gated with
// per-request Storage authorization server-side; the wire never carries
// identity decisions.

/** POST /api/v1/files/mkdir — create one directory level (the parent must
 * exist; an occupied target refuses ALREADY_EXISTS). Synchronous. */
export const FILE_MKDIR_PATH = "/api/v1/files/mkdir";
/** POST /api/v1/files/create — create an empty file (O_EXCL atomic
 * semantics; an occupied target refuses ALREADY_EXISTS). Synchronous. */
export const FILE_CREATE_PATH = "/api/v1/files/create";
/** POST /api/v1/files/rename — same-root rename/relocate through the token
 * handshake (never overwrites an occupied destination). Synchronous. */
export const FILE_RENAME_PATH = "/api/v1/files/rename";
/** POST /api/v1/files/delete — single-object PERMANENT delete (the trash
 * verb is a separate endpoint; the two semantics are never conflated).
 * Synchronous. */
export const FILE_DELETE_PATH = "/api/v1/files/delete";
/** POST /api/v1/files/move — same root answers 200 (synchronous rename);
 * cross root answers 202 (files.move Operation: copy+verify, then the
 * conditional source delete). */
export const FILE_MOVE_PATH = "/api/v1/files/move";
/** POST /api/v1/files/copy — always 202 (files.copy Operation: staged copy
 * with digest verification and atomic publish; directory trees included). */
export const FILE_COPY_PATH = "/api/v1/files/copy";
/** POST /api/v1/files/batch — multi-select batch (Idempotency-Key
 * required); per-item verdicts; a files.delete batch is DANGEROUS and
 * parks queued until confirmed. */
export const FILE_BATCH_PATH = "/api/v1/files/batch";

/** The post-effect observation of a synchronous write verb (wire shape of
 * api.FilesWriteResult). */
export interface FileWriteResult {
  rootId: string;
  path: string;
  srcPath?: string;
  isDir: boolean;
  size: number;
}

export interface FileWriteQuery {
  rootId: string;
  /** Wire path: root-relative (rename/delete/move/copy source or target). */
  path?: string;
  src?: string;
  dst?: string;
  /** Target root for cross-root move/copy (absent = same root). */
  dstRootId?: string;
  /** Optional object-token cache guard (rename/delete): a drifted token
   * refuses OBJECT_DRIFTED before any effect. */
  objectToken?: string;
}

/** POST /api/v1/files/mkdir — 200 + observation. */
export function createFileDirectory(q: FileWriteQuery, opts: { signal?: AbortSignal } = {}): Promise<FileWriteResult> {
  return request<FileWriteResult>(FILE_MKDIR_PATH, {
    method: "POST",
    jsonBody: { rootId: q.rootId, path: q.path },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** POST /api/v1/files/create — 200 + observation. */
export function createEmptyFile(q: FileWriteQuery, opts: { signal?: AbortSignal } = {}): Promise<FileWriteResult> {
  return request<FileWriteResult>(FILE_CREATE_PATH, {
    method: "POST",
    jsonBody: { rootId: q.rootId, path: q.path },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** POST /api/v1/files/rename — 200 + observation. */
export function renameFileEntry(q: FileWriteQuery, opts: { signal?: AbortSignal } = {}): Promise<FileWriteResult> {
  return request<FileWriteResult>(FILE_RENAME_PATH, {
    method: "POST",
    jsonBody: {
      rootId: q.rootId,
      src: q.src,
      dst: q.dst,
      ...(q.objectToken !== undefined ? { objectToken: q.objectToken } : {}),
    },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** POST /api/v1/files/delete — 200 + observation. */
export function deleteFileEntry(q: FileWriteQuery, opts: { signal?: AbortSignal } = {}): Promise<FileWriteResult> {
  return request<FileWriteResult>(FILE_DELETE_PATH, {
    method: "POST",
    jsonBody: {
      rootId: q.rootId,
      path: q.path,
      ...(q.objectToken !== undefined ? { objectToken: q.objectToken } : {}),
    },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** POST /api/v1/files/move — 200 (same root) or 202 (cross-root Operation). */
export function moveFileEntry(q: FileWriteQuery, opts: { signal?: AbortSignal } = {}): Promise<FileWriteResult | FileOperationAccepted> {
  return request<FileWriteResult | FileOperationAccepted>(FILE_MOVE_PATH, {
    method: "POST",
    jsonBody: {
      rootId: q.rootId,
      src: q.src,
      dst: q.dst,
      ...(q.dstRootId !== undefined ? { dstRootId: q.dstRootId } : {}),
    },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/* --------------------------------------------------------------------- */
/* Extract face (naslo-d9x.9, internal/api/files_extract.go) — client     */
/* binding (naslo-9o28c): the backend face shipped without a client; the  */
/* UI gates the entry on the capability report's `extract` axis.          */
/* --------------------------------------------------------------------- */

export const FILE_EXTRACT_PATH = "/api/v1/files/extract";

/** One extraction settlement (files_extract.go FilesExtractResult,
 * field-for-field). State is the honest three-state business fact —
 * UNCERTAIN means effects are visible but durability is unproven; the UI
 * renders it as evidence, never as failure-or-success. */
export interface FilesExtractResult {
  uid: string;
  state: string;
  total: number;
  done: number;
  failed: number;
  unresolved: number;
  failures?: Array<{ entry: string; code: string; reason: string }>;
  failuresTruncated?: boolean;
  errors?: string[];
}

export interface FilesExtractQuery {
  rootId: string;
  /** Wire path of the archive (zip/tar.gz/tar). */
  path: string;
  destRootId: string;
  /** Wire path of the destination directory (must exist within destRootId). */
  destDir: string;
}

/** POST /api/v1/files/extract — 200 with the three-state settlement (the
 * wire carries per-entry failure rows; typed refusals ride the shared
 * envelope verbatim). */
export function extractArchive(q: FilesExtractQuery, opts: { signal?: AbortSignal } = {}): Promise<FilesExtractResult> {
  return request<FilesExtractResult>(FILE_EXTRACT_PATH, {
    method: "POST",
    jsonBody: {
      rootId: q.rootId,
      path: q.path,
      destRootId: q.destRootId,
      destDir: q.destDir,
    },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** POST /api/v1/files/copy — 202 + accepted Operation. */
export function copyFileEntry(q: FileWriteQuery, opts: { signal?: AbortSignal } = {}): Promise<FileOperationAccepted> {
  return request<FileOperationAccepted>(FILE_COPY_PATH, {
    method: "POST",
    jsonBody: {
      rootId: q.rootId,
      src: q.src,
      dst: q.dst,
      ...(q.dstRootId !== undefined ? { dstRootId: q.dstRootId } : {}),
    },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** One accepted Operation row (wire shape of api.OperationView). */
export interface FileOperationAccepted {
  uid: string;
  kind: string;
  target: string;
  state: string;
  danger: string;
  confirm: string;
  progressDone: number;
  progressTotal: number;
  errorMessage?: string;
  createdAt: string;
}

export interface FileBatchItem {
  src: string;
  dst?: string;
}

export interface FileBatchQuery {
  kind: "files.copy" | "files.move" | "files.delete";
  rootId: string;
  dstRootId?: string;
  items: FileBatchItem[];
}

/** POST /api/v1/files/batch — 202 + accepted Operation (Idempotency-Key
 * required; a DANGEROUS delete batch parks until confirmed through
 * POST /api/v1/operations/{uid}/confirm). */
export function submitFileBatch(q: FileBatchQuery, opts: { signal?: AbortSignal; idempotencyKey: string }): Promise<FileOperationAccepted> {
  return request<FileOperationAccepted>(FILE_BATCH_PATH, {
    method: "POST",
    jsonBody: {
      kind: q.kind,
      rootId: q.rootId,
      ...(q.dstRootId !== undefined ? { dstRootId: q.dstRootId } : {}),
      items: q.items,
    },
    idempotencyKey: opts.idempotencyKey,
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/* --------------------------------------------------------------------- */
/* naslo-98xy conditional overwrite face (internal/api/files_update.go):  */
/* the ONLY channel that replaces the content of an EXISTING regular      */
/* file. New-object content still goes through the TUS upload face (its   */
/* publish never overwrites). objectToken is the ifMatch precondition: a  */
/* version drift answers 409 RESOURCE_VERSION_CONFLICT — never a silent   */
/* overwrite; omitting it is the explicit unconditional form.             */

/** POST /api/v1/files/update — conditional content replacement. The inline
 * base64 body carries a 32 MiB decoded budget (server-enforced; 413 beyond).
 * The 200 answer carries the NEW version evidence (fresh objectToken + strong
 * ETag + RFC3339 mtime) — the same vocabulary as stat/read. */
export const FILE_UPDATE_PATH = "/api/v1/files/update";

/** The post-update observation (wire shape of api filesUpdateResponse). */
export interface FileUpdateResult {
  rootId: string;
  path: string;
  size: number;
  objectToken: string;
  etag: string;
  modTime: string;
}

export interface FileUpdateQuery {
  rootId: string;
  /** Wire path: root-relative, never empty, must be an existing regular file. */
  path: string;
  /** ifMatch precondition (objectToken from stat/list/previous update). */
  objectToken?: string;
  /** Complete replacement content ("" = explicit empty replacement). */
  content: Uint8Array;
}

/** UTF-8 bytes → standard base64 (chunked — String.fromCharCode spread
 * blows the call stack on large inputs). */
export function bytesToBase64(bytes: Uint8Array): string {
  let binary = "";
  const chunk = 0x8000;
  for (let i = 0; i < bytes.length; i += chunk) {
    binary += String.fromCharCode(...bytes.subarray(i, i + chunk));
  }
  return btoa(binary);
}

export function updateFileContent(q: FileUpdateQuery, opts: { signal?: AbortSignal } = {}): Promise<FileUpdateResult> {
  return request<FileUpdateResult>(FILE_UPDATE_PATH, {
    method: "POST",
    jsonBody: {
      rootId: q.rootId,
      path: q.path,
      content: bytesToBase64(q.content),
      ...(q.objectToken !== undefined && q.objectToken !== "" ? { objectToken: q.objectToken } : {}),
    },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}
