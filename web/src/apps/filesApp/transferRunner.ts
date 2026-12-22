/*
 * Transfer executor (issue naslo-53j.3, C 流). One async task per
 * transfer; records live in transferStore (module singleton — transfers
 * continue after their window closes). Wire facts this file is written
 * against (internal/api/upload_tus.go + web/src/api/upload.ts):
 *
 *  - Server frontier is the ONLY progress authority. `sent` is patched
 *    exclusively from accepted Upload-Offset values (HEAD / successful
 *    PATCH) — never from the client's in-flight XHR progress.
 *  - tus PATCH bodies are at most 8 MiB. Resume starts with HEAD, and an
 *    offset conflict gets one fresh HEAD before continuing.
 *  - The final PATCH publishes inline. OPERATION_UNCERTAIN remains an
 *    uncertain row with the server's message; tus-js-client retries are
 *    disabled. A resumed HEAD at Upload-Length proves only that all bytes
 *    arrived, so it stays uncertain because HEAD does not expose publish
 *    state.
 *  - Stop aborts the in-flight request without terminating the server
 *    resource, preserving partial bytes for a later HEAD-based resume.
 *    A stopped transfer is never reported as success.
 *  - A no-response transport failure (断网: the channel died before any
 *    HTTP answer, naslo-ku1q) is TRANSIENT, not final: with a known
 *    uploadUid the row lands aborted (HEAD-resumable; the staging session
 *    survives until the ~24h idle GC) and carries the transport message
 *    as evidence. Failed rows that still carry an uploadUid keep the
 *    Resume verb open — HEAD is the authority either way; a terminated
 *    session refuses typed (404), never a blind re-send.
 *  - Restored records (naslo-kri7): aborted/uncertain uploads persist
 *    their METADATA in transferStore (uploadUid/path/size/state — never
 *    the File handle, which cannot cross a reload). A restored row states
 *    the handle is gone (resume still refuses honestly with the same
 *    client-side typed answer) while the server keeps the in-book staging
 *    session until SweepAbandoned's ~24h idle GC. Adjudication is a pure
 *    wire verb — a restored UNCERTAIN row remains settleable.
 *  - Downloads (naslo-e5cw) never buffer unbounded. With the File System
 *    Access API (showSaveFilePicker) the read stream writes chunk-by-chunk
 *    straight into the picked file — the JS heap stays flat at one chunk
 *    regardless of file size. Without it, the blob fallback is capped by
 *    DOWNLOAD_BLOB_FALLBACK_MAX_BYTES and over-cap downloads are
 *    typed-refused (DOWNLOAD_TOO_LARGE) — never silently degraded into an
 *    OOM (a 20 GiB ISO used to buffer whole in the heap).
 *  - Download commit gates on the RECEIVED byte count (naslo-2a1u): a
 *    body that ends without the listing's declared size (server cut the
 *    response short, proxy truncated it without an error) is a typed
 *    client refusal (DOWNLOAD_TRUNCATED), never a "completed" transfer
 *    with a partial file on disk.
 *
 * All outbound traffic goes through the api layer (upload.ts / files.ts);
 * all refusals render verbatim (UIP) — in place in the transfer panel row
 * plus a short notify() as the supplement.
 */
import {
  MAX_UPLOAD_CHUNK_BYTES,
  Sha256Stream,
  adjudicateUpload,
  isNoResponseUploadError,
  terminateTusUpload,
  uploadTusFile,
  type UploadAdjudicationDecision,
} from "../../api/upload.ts";
import {
  createFileDirectory,
  readFile,
  statFile,
  fileErrorCode,
  fileErrorMessage,
  type FileEntry,
  type FileReadQuery,
} from "../../api/files.ts";
import { isApiError } from "../../api/client.ts";
import { notify } from "../../ui/notify.ts";
import { formatRefusal } from "../../ui/refusal.ts";
import { t } from "../../i18n.ts";
import { transferStore, type TransferRecord } from "./transferStore.ts";
import { displayToWirePath, joinDisplayPath, parentDisplayPath } from "./paths.ts";
import { candidateNames, RENAME_RETRY_MAX_CANDIDATES } from "./dragdrop.ts";

/** Live handles per running transfer: the abort switch and the File
 * object (kept for resume — a File cannot be re-acquired after a page
 * reload, and resume says so honestly when it is gone). */
const controllers = new Map<string, AbortController>();
const files = new Map<string, File>();
const fileDigests = new Map<string, string>();
const fileWirePaths = new Map<string, string>();

/* --------------------------------------------------------------------- */
/* Path helpers: display paths (absolute, "/" = root) vs wire paths      */
/* (root-relative — internal/api/files.go normalizeReadPath refuses      */
/* absolute paths; "" addresses the root). The display↔wire conversions  */
/* are shared with the Files window in paths.ts (naslo-3gf dedup); only  */
/* the wire-side join, which the upload/download legs own, lives here.   */
/* --------------------------------------------------------------------- */

function joinWirePath(dirWire: string, name: string): string {
  return dirWire === "" ? name : `${dirWire}/${name}`;
}

/* --------------------------------------------------------------------- */
/* Uploads                                                               */
/* --------------------------------------------------------------------- */

/** Pass 1 of 2 over a newly selected file: stream SHA-256 via Blob.slice so
 * the complete file is never buffered. */
async function digestFile(file: File, signal: AbortSignal): Promise<string> {
  const stream = new Sha256Stream();
  for (let off = 0; off < file.size; off += MAX_UPLOAD_CHUNK_BYTES) {
    if (signal.aborted) throw abortError();
    const buf = await blobToArrayBuffer(file.slice(off, Math.min(off + MAX_UPLOAD_CHUNK_BYTES, file.size)));
    if (signal.aborted) throw abortError();
    stream.update(new Uint8Array(buf));
  }
  return stream.digestHex();
}

function abortError(): Error {
  return new DOMException("the transfer was stopped", "AbortError");
}

/** Blob → ArrayBuffer: standard fast path with a FileReader fallback for
 * engines whose Blob lacks arrayBuffer() (and jsdom unit tests). */
function blobToArrayBuffer(blob: Blob): Promise<ArrayBuffer> {
  if (typeof blob.arrayBuffer === "function") return blob.arrayBuffer();
  return new Promise<ArrayBuffer>((resolve, reject) => {
    const reader = new FileReader();
    reader.addEventListener("load", () => resolve(reader.result as ArrayBuffer));
    reader.addEventListener("error", () => reject(reader.error ?? new Error("file read failed")));
    reader.readAsArrayBuffer(blob);
  });
}

/** Enqueues one upload transfer and starts executing it. */
export function enqueueUpload(file: File, rootId: string, dirPath: string): string {
  const id = transferStore.getState().enqueue({
    kind: "upload",
    rootId,
    path: joinDisplayPath(dirPath, file.name),
    fileName: file.name,
    totalSize: file.size,
    sent: 0,
    state: "queued",
  });
  files.set(id, file);
  void runUpload(id, file, rootId, dirPath, file.name, []);
  return id;
}

/** Enqueues one upload from a DROP (naslo-w8r0v): the file keeps its
 * path relative to the dropped tree (`relPath` may carry subdirectories,
 * e.g. "docs/sub/a.txt"), and `mkdirDirs` lists the ancestor directories
 * (root-relative wire paths) that must exist before the tus session can
 * publish — the server refuses the publish with a typed
 * SCHEMA_INVALID ("the destination parent directory is not reachable")
 * when the parent is absent, so the mkdir legs run FIRST, level by
 * level. An ALREADY_EXISTS mkdir answer is the sanctioned "exists →
 * skip" (single-level mkdir refuses occupied targets); any other
 * refusal fails this transfer verbatim before any byte moves. */
export function enqueueDropUpload(
  file: File,
  rootId: string,
  dirPath: string,
  relPath: string,
  mkdirDirs: string[],
): string {
  const id = transferStore.getState().enqueue({
    kind: "upload",
    rootId,
    path: joinDisplayPath(dirPath, relPath),
    fileName: relPath,
    totalSize: file.size,
    sent: 0,
    state: "queued",
  });
  files.set(id, file);
  void runUpload(id, file, rootId, dirPath, relPath, mkdirDirs);
  return id;
}

/** The mkdir-first phase (naslo-w8r0v). Levels run strictly in the
 * caller's parents-before-children order (dragdrop.collectMkdirDirs);
 * ALREADY_EXISTS means the level exists — the only tolerated refusal;
 * everything else is terminal for this file (typed verbatim, no blind
 * retry — a deterministic refusal never heals by itself). */
async function ensureAncestorDirs(rootId: string, dirs: readonly string[], ac: AbortController): Promise<void> {
  for (const dir of dirs) {
    if (ac.signal.aborted) throw abortError();
    try {
      await createFileDirectory({ rootId, path: dir }, { signal: ac.signal });
    } catch (err: unknown) {
      if (fileErrorCode(err) === "ALREADY_EXISTS") continue;
      throw err;
    }
  }
}

/** The drop's BATCH mkdir phase (naslo-w8r0v): one sequential, level-by-
 * level pass over the whole tree's missing ancestors BEFORE any file
 * uploads are enqueued (mkdir-first is forced by the server's publish
 * refusal on a missing parent). Each level's ALREADY_EXISTS answer is the
 * sanctioned skip; the first other refusal throws typed verbatim so the
 * caller can report it and keep doomed uploads out of the queue. The
 * per-file legs re-check through enqueueDropUpload's mkdirDirs when the
 * caller supplies them. */
export async function ensureDropDirs(rootId: string, dirs: readonly string[]): Promise<void> {
  await ensureAncestorDirs(rootId, dirs, new AbortController());
}

async function runUpload(
  id: string,
  file: File,
  rootId: string,
  dirPath: string,
  relPath: string,
  mkdirDirs: string[],
): Promise<void> {
  const ac = new AbortController();
  controllers.set(id, ac);
  transferStore.getState().patch(id, { state: "active" });
  try {
    await ensureAncestorDirs(rootId, mkdirDirs, ac);
    await runUploadToPath(id, file, rootId, joinWirePath(displayToWirePath(dirPath), relPath), ac);
  } catch (err: unknown) {
    handleFailure(id, err, ac);
  } finally {
    controllers.delete(id);
  }
}

/** The digest + tus legs against one fixed wire destination (shared by
 * the plain enqueue, the drop flow, and rename-retry). */
async function runUploadToPath(
  id: string,
  file: File,
  rootId: string,
  wirePath: string,
  ac: AbortController,
): Promise<void> {
  const digest = await digestFile(file, ac.signal);
  fileDigests.set(id, digest);
  fileWirePaths.set(id, wirePath);
  await transferUpload(id, file, rootId, wirePath, digest, ac);
}

/** Drives one create/resume leg. tus-js-client reports accepted bytes from
 * Upload-Offset after HEAD and successful PATCH; client-side XHR progress is
 * deliberately ignored. A 409 offset conflict gets one correction by
 * starting a fresh client against the same URL, which first HEADs authority. */
async function transferUpload(
  id: string,
  file: File,
  rootId: string,
  wirePath: string,
  digest: string,
  ac: AbortController,
  existingUid?: string,
): Promise<void> {
  let correctionsLeft = 1;
  let uid = existingUid;
  for (;;) {
    try {
      const outcome = await uploadTusFile({
        file,
        rootId,
        path: wirePath,
        sha256: digest,
        ...(uid !== undefined ? { uploadUid: uid } : {}),
        signal: ac.signal,
        onUploadUid: (serverUID) => {
          uid = serverUID;
          transferStore.getState().patch(id, { uploadUid: serverUID });
        },
        onOffset: (offset) => {
          transferStore.getState().patch(id, { sent: offset });
        },
      });
      if (outcome.completedBy === "HEAD") {
        markUploadUncertain(
          id,
          "OPERATION_UNCERTAIN",
          "the server confirmed the full byte offset, but has not confirmed that the file is published",
        );
        return;
      }
      // Commit clears any stale refusal evidence: a recovered row (failed
      // → resume → committed, naslo-ku1q) must not carry the old answer.
      transferStore.getState().patch(id, {
        state: "committed",
        sent: file.size,
        uploadUid: outcome.uid,
        errorCode: undefined,
        errorMessage: undefined,
      });
      return;
    } catch (err: unknown) {
      if (isApiError(err) && err.code === "OPERATION_UNCERTAIN") {
        markUploadUncertain(id, err.code, err.message);
        return;
      }
      if (isApiError(err) && err.code === "CHUNK_OFFSET_CONFLICT" && correctionsLeft > 0 && uid !== undefined) {
        correctionsLeft -= 1;
        continue; // next tus client HEADs the same resource before sending
      }
      throw err;
    }
  }
}

function markUploadUncertain(id: string, code: string, message: string): void {
  transferStore.getState().patch(id, { state: "uncertain", errorCode: code, errorMessage: message });
  notify(formatRefusal(code, message), { kind: "error" });
}

/* --------------------------------------------------------------------- */
/* Downloads (方向 download;状态机简化:active → committed/failed)       */
/* --------------------------------------------------------------------- */

export function enqueueDownload(rootId: string, dirPath: string, entry: FileEntry): string {
  const id = transferStore.getState().enqueue({
    kind: "download",
    rootId,
    path: joinDisplayPath(dirPath, entry.name),
    fileName: entry.name,
    totalSize: entry.size,
    sent: 0,
    state: "queued",
  });
  void runDownload(id, rootId, dirPath, entry);
  return id;
}

/** The File System Access save picker (not in TS's DOM lib — Chromium/Safari
 * engine surface). Capability-gated at runtime: present → downloads stream
 * chunk-by-chunk straight into the picked file; absent → the capped blob
 * fallback applies. */
type SaveFilePicker = (options: { suggestedName: string }) => Promise<FileSystemFileHandle>;

function windowSavePicker(): SaveFilePicker | undefined {
  const picker = (window as { showSaveFilePicker?: SaveFilePicker }).showSaveFilePicker;
  return typeof picker === "function" ? picker : undefined;
}

/** Heap ceiling of the blob fallback (naslo-e5cw): without the File System
 * Access path the WHOLE file must live in the JS heap (chunk accumulation
 * plus a second copy when the Blob is built), so the fallback is capped at
 * 256 MiB — worst case ≈2× the file size keeps the ceiling ≈512 MiB,
 * inside every modern engine's per-tab budget with headroom for the app
 * itself. Over-cap downloads on such engines are typed-refused honestly
 * (never silently degraded); engines WITH the streaming path have NO cap —
 * the heap stays flat at one chunk regardless of file size. */
export const DOWNLOAD_BLOB_FALLBACK_MAX_BYTES = 256 * 1024 * 1024;

/** Client-side refusal code for the fallback cap. Deliberately NOT a wire
 * code: the limit lives entirely in this client, and the panel renders it
 * verbatim ("Refused: DOWNLOAD_TOO_LARGE — …") as the client's own typed
 * answer — never dressed up as a server or transport failure (INTERNAL). */
export const DOWNLOAD_TOO_LARGE_CODE = "DOWNLOAD_TOO_LARGE";

/** Internal signal: the blob fallback saw bytes beyond its cap. Never
 * rendered directly — runDownload converts it into the typed refusal
 * (BlobFallbackLimitError carries no user-facing text on purpose). */
class BlobFallbackLimitError extends Error {}

/** Client-side refusal code for a download body that ended (clean done,
 * no transport error) without matching the listing's declared size
 * (naslo-2a1u). Deliberately NOT a wire code (DOWNLOAD_TOO_LARGE_CODE
 * discipline): the byte check and its vocabulary live entirely in this
 * client — the received count is the evidence, and a truncated file must
 * never land as "completed". */
export const DOWNLOAD_TRUNCATED_CODE = "DOWNLOAD_TRUNCATED";

/** Internal signal: the received-byte count at commit time does not equal
 * the declared size (short OR long — a proxy injecting trailing bytes is
 * the same broken contract). Never rendered directly — runDownload
 * converts it into the typed refusal. */
class TruncatedDownloadError extends Error {
  readonly received: number;
  readonly declared: number;
  constructor(received: number, declared: number) {
    super("download body ended without the declared size");
    this.received = received;
    this.declared = declared;
  }
}

/** The typed honest refusal for a truncated download: the localized
 * truncation text ({received}/{declared} from the byte counts the guard
 * compared), surfaced in the transfer panel row plus a notify()
 * supplement, like every other refusal. */
function refuseTruncatedDownload(id: string, received: number, declared: number): void {
  const message = t("transfer.download.truncated")
    .replace("{received}", String(received))
    .replace("{declared}", String(declared));
  transferStore.getState().patch(id, {
    state: "failed",
    errorCode: DOWNLOAD_TRUNCATED_CODE,
    errorMessage: message,
  });
  notify(formatRefusal(DOWNLOAD_TRUNCATED_CODE, message), { kind: "error" });
}

/** The typed honest refusal for over-cap downloads: the localized
 * limitation text ({limit} filled from the SAME constant the guard
 * enforces — one source of truth), surfaced in the transfer panel row
 * plus a notify() supplement, like every other refusal. */
function refuseOverBlobFallbackLimit(id: string): void {
  const limit = `${DOWNLOAD_BLOB_FALLBACK_MAX_BYTES / (1024 * 1024)} MiB`;
  const message = t("transfer.download.overFallbackLimit").replace("{limit}", limit);
  transferStore.getState().patch(id, {
    state: "failed",
    errorCode: DOWNLOAD_TOO_LARGE_CODE,
    errorMessage: message,
  });
  notify(formatRefusal(DOWNLOAD_TOO_LARGE_CODE, message), { kind: "error" });
}

function isAbortError(err: unknown): boolean {
  return err instanceof DOMException && err.name === "AbortError";
}

/** The shared files/read query for a download leg (objectToken only when
 * the listing minted one — verbatim passthrough). */
function downloadReadQuery(rootId: string, wirePath: string, entry: FileEntry): FileReadQuery {
  return {
    rootId,
    path: wirePath,
    ...(entry.objectToken !== undefined && entry.objectToken !== ""
      ? { objectToken: entry.objectToken }
      : {}),
  };
}

async function runDownload(id: string, rootId: string, dirPath: string, entry: FileEntry): Promise<void> {
  const ac = new AbortController();
  controllers.set(id, ac);
  try {
    // Size discipline BEFORE any byte moves (naslo-e5cw): with the File
    // System Access path every chunk goes straight to disk (no cap);
    // without it the only honest options are the capped blob fallback or
    // this typed refusal. The listing's size is the server's declared fact
    // at enqueue time — enough to refuse here, and the fallback loop
    // re-checks the stream's own byte count as the authoritative evidence.
    const savePicker = windowSavePicker();
    if (savePicker === undefined && entry.size > DOWNLOAD_BLOB_FALLBACK_MAX_BYTES) {
      refuseOverBlobFallbackLimit(id);
      return;
    }
    transferStore.getState().patch(id, { state: "active" });
    // No small-file shortcut: every download rides the same read stream
    // (诚实单一路径 — one honest code path for 1 byte and 8 GiB alike).
    const wirePath = joinWirePath(displayToWirePath(dirPath), entry.name);
    if (savePicker !== undefined) {
      const completed = await downloadToPickedFile(id, rootId, entry, wirePath, savePicker, ac);
      if (!completed) return; // user cancelled the save dialog → already "aborted"
    } else {
      await downloadToBlob(id, rootId, entry, wirePath, ac);
    }
    transferStore.getState().patch(id, { state: "committed" });
  } catch (err: unknown) {
    if (err instanceof BlobFallbackLimitError) {
      refuseOverBlobFallbackLimit(id);
      return;
    }
    if (err instanceof TruncatedDownloadError) {
      refuseTruncatedDownload(id, err.received, err.declared);
      return;
    }
    handleFailure(id, err, ac);
  } finally {
    controllers.delete(id);
  }
}

/** Streaming download (File System Access API): reader chunks are written
 * into the picked file as they arrive — the JS heap never holds more than
 * one chunk, which is what makes NAS-sized downloads survivable
 * (naslo-e5cw). The picker runs BEFORE the fetch: it consumes the download
 * click's transient user activation, which a network wait could outlive.
 * Returns false when the user cancelled the save dialog (the record is
 * already "aborted" then); true = every byte is on disk. */
async function downloadToPickedFile(
  id: string,
  rootId: string,
  entry: FileEntry,
  wirePath: string,
  savePicker: SaveFilePicker,
  ac: AbortController,
): Promise<boolean> {
  let handle: FileSystemFileHandle;
  try {
    handle = await savePicker({ suggestedName: entry.name });
  } catch (err: unknown) {
    if (isAbortError(err)) {
      // The user cancelled the save dialog: stop = stop — the transfer
      // never started, so an honest "Stopped", never a fake failure or an
      // invented server reason.
      transferStore.getState().patch(id, { state: "aborted" });
      return false;
    }
    throw err;
  }
  const writable = await handle.createWritable();
  try {
    const res = await readFile(downloadReadQuery(rootId, wirePath, entry), { signal: ac.signal });
    let received = 0;
    const body = res.body;
    if (body === null) {
      // Pre-streams engine: one-shot read + one write; progress updates
      // once (no fabricated intermediate progress). The single buffer is
      // the only shape such engines can produce.
      const all = new Uint8Array(await res.arrayBuffer());
      if (ac.signal.aborted) throw abortError();
      await writable.write(all);
      received = all.byteLength;
      transferStore.getState().patch(id, { sent: received });
    } else {
      const reader = body.getReader();
      for (;;) {
        if (ac.signal.aborted) {
          await reader.cancel();
          throw abortError();
        }
        const next = await reader.read();
        if (next.done) break;
        // Reader chunks are freshly allocated per read in every engine
        // this runs on; the write consumes the view directly — no copy,
        // no accumulation.
        await writable.write(next.value);
        received += next.value.byteLength;
        transferStore.getState().patch(id, { sent: received });
      }
    }
    // Commit gate (naslo-2a1u): a clean EOF is NOT proof of completeness —
    // a body cut short by the server or a proxy still ends done. The
    // listing's declared size is the contract; a mismatch throws (the
    // catch below aborts the writable, never closes it, so no partial
    // file pretends to be complete).
    if (received !== entry.size) throw new TruncatedDownloadError(received, entry.size);
    await writable.close();
    return true;
  } catch (err: unknown) {
    // Discard whatever reached the picked file: a failed/stopped download
    // must not leave partial bytes pretending to be the complete file
    // (abort() rolls the writes back to the empty pre-write state — the
    // picked-but-empty file remains, that much is the API's shape).
    try {
      await writable.abort();
    } catch {
      // cleanup only — never masks the original failure
    }
    throw err;
  }
}

/** Blob fallback (no File System Access API): the buffer-in-heap path,
 * capped twice (naslo-e5cw). The enqueue-time gate checked the listing's
 * size; this loop additionally watches the stream's OWN byte count — the
 * served bytes are the real evidence, and if they exceed the cap (e.g. the
 * object drifted past its listed size) the reader is cancelled and the
 * download typed-refused instead of OOMing. */
async function downloadToBlob(
  id: string,
  rootId: string,
  entry: FileEntry,
  wirePath: string,
  ac: AbortController,
): Promise<void> {
  const res = await readFile(downloadReadQuery(rootId, wirePath, entry), { signal: ac.signal });
  const chunks: Uint8Array[] = [];
  let received = 0;
  const body = res.body;
  if (body === null) {
    // Pre-streams engine: one-shot read; progress updates once (no
    // fabricated intermediate progress). Only the enqueue-time size gate
    // guards such an engine — it has no incremental read to watch.
    const all = new Uint8Array(await res.arrayBuffer());
    chunks.push(all);
    received = all.byteLength;
    transferStore.getState().patch(id, { sent: received });
  } else {
    const reader = body.getReader();
    for (;;) {
      if (ac.signal.aborted) {
        await reader.cancel();
        throw abortError();
      }
      const next = await reader.read();
      if (next.done) break;
      chunks.push(next.value);
      received += next.value.byteLength;
      transferStore.getState().patch(id, { sent: received });
      if (received > DOWNLOAD_BLOB_FALLBACK_MAX_BYTES) {
        await reader.cancel();
        throw new BlobFallbackLimitError();
      }
    }
  }
  // Commit gate (naslo-2a1u), same contract as the streaming path: a
  // short (or over-running) body must never reach the save flow as a
  // "completed" file.
  if (received !== entry.size) throw new TruncatedDownloadError(received, entry.size);
  saveBlob(
    // The reader hands back ArrayBufferLike views; Blob requires
    // ArrayBuffer-backed parts. Reader chunks are freshly allocated
    // per read in every engine this runs on — the cast documents the
    // type-level gap (same discipline as upload.ts's BodyInit copy).
    new Blob(chunks as unknown as BlobPart[]),
    entry.name,
  );
}

/** Hands the completed bytes to the browser's save flow (temporary
 * a[download] link, revoked after the click). Exported for the archive
 * byte-save leg (naslo-twfx) — one home for the save flow. */
export function saveBlob(blob: Blob, fileName: string): void {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = fileName;
  document.body.append(a);
  a.click();
  a.remove();
  setTimeout(() => {
    // Engines without object URLs skip the revoke; the leak window is the
    // document's lifetime (bounded, never a correctness issue).
    if (typeof URL.revokeObjectURL === "function") URL.revokeObjectURL(url);
  }, 0);
}

/* --------------------------------------------------------------------- */
/* Archive byte-save (naslo-twfx): the same download discipline applied */
/* to an already-answered archive GET — the Files archive flow's disk    */
/* leg. The response came through requestRaw (envelope decoding + 401    */
/* event happen at the client boundary BEFORE this runs), so this half   */
/* owns only the disk discipline: streaming picker / capped blob        */
/* fallback / received-vs-declared commit gate.                          */
/* --------------------------------------------------------------------- */

/** Result of one archive byte-save leg. Every terminal is a VALUE (this
 * discipline never throws at its caller): "saved" = every declared byte
 * is on disk; "cancelled" = the user closed the save picker (stop =
 * stop, no invented failure); "refused" = the client's own typed
 * refusal (code + localized message) for the caller's in-place surface. */
export type ArchiveSaveResult =
  | { outcome: "saved" }
  | { outcome: "cancelled" }
  | { outcome: "refused"; code: string; message: string };

function archiveOverLimitRefusal(): { outcome: "refused"; code: string; message: string } {
  const limit = `${DOWNLOAD_BLOB_FALLBACK_MAX_BYTES / (1024 * 1024)} MiB`;
  return {
    outcome: "refused",
    code: DOWNLOAD_TOO_LARGE_CODE,
    message: t("files.archive.download.overLimit").replace("{limit}", limit),
  };
}

function archiveTruncatedRefusal(received: number, declared: number): { outcome: "refused"; code: string; message: string } {
  return {
    outcome: "refused",
    code: DOWNLOAD_TRUNCATED_CODE,
    message: t("files.archive.download.truncated")
      .replace("{received}", String(received))
      .replace("{declared}", String(declared)),
  };
}

/** Saves ONE archive response's bytes to disk under this file's download
 * discipline. The declared size is the response's own Content-Length
 * (the server sets it on the archive download route) — the same
 * evidence family as the transfer leg's listing size. The save picker
 * runs after a fetch that may follow minutes of archive polling, so its
 * transient user activation can be gone: a SecurityError degrades to
 * the capped blob fallback (honest capability downgrade, never a fake
 * failure); a user cancel is an honest "cancelled". */
export async function saveArchiveBytes(res: Response, fileName: string): Promise<ArchiveSaveResult> {
  const declaredRaw = res.headers.get("Content-Length") ?? "";
  const declared = /^\d+$/.test(declaredRaw) ? Number(declaredRaw) : null;

  const picker = windowSavePicker();
  let handle: FileSystemFileHandle | null = null;
  if (picker !== undefined) {
    try {
      handle = await picker({ suggestedName: fileName });
    } catch (err: unknown) {
      if (isAbortError(err)) return { outcome: "cancelled" };
      if (err instanceof DOMException && err.name === "SecurityError") {
        // Transient activation expired while the monitor polled — the
        // capped blob fallback below is the honest path (the retry verb
        // re-runs with a fresh click's activation).
        handle = null;
      } else {
        return { outcome: "refused", code: "INTERNAL", message: String(err) };
      }
    }
  }

  if (handle !== null) {
    // Streaming path (downloadToPickedFile discipline): chunk-per-read
    // writes keep the heap flat at one chunk regardless of archive size.
    const writable = await handle.createWritable();
    let received = 0;
    try {
      const body = res.body;
      if (body === null) {
        const all = new Uint8Array(await res.arrayBuffer());
        await writable.write(all);
        received = all.byteLength;
      } else {
        const reader = body.getReader();
        for (;;) {
          const next = await reader.read();
          if (next.done) break;
          await writable.write(next.value);
          received += next.value.byteLength;
        }
      }
      // Commit gate (naslo-2a1u): a clean EOF is not completeness —
      // abort (never close) so no partial file pretends to be the archive.
      if (declared !== null && received !== declared) {
        throw new TruncatedDownloadError(received, declared);
      }
      await writable.close();
      return { outcome: "saved" };
    } catch (err: unknown) {
      try {
        await writable.abort();
      } catch {
        // cleanup only — never masks the original failure
      }
      if (err instanceof TruncatedDownloadError) {
        return archiveTruncatedRefusal(err.received, err.declared);
      }
      return { outcome: "refused", code: "INTERNAL", message: String(err) };
    }
  }

  // Blob fallback (downloadToBlob discipline): capped at the same heap
  // ceiling — over-cap archives are typed-refused, never OOM'd.
  try {
    const chunks: Uint8Array[] = [];
    let received = 0;
    const body = res.body;
    if (body === null) {
      const all = new Uint8Array(await res.arrayBuffer());
      chunks.push(all);
      received = all.byteLength;
    } else {
      const reader = body.getReader();
      for (;;) {
        const next = await reader.read();
        if (next.done) break;
        chunks.push(next.value);
        received += next.value.byteLength;
        if (received > DOWNLOAD_BLOB_FALLBACK_MAX_BYTES) {
          await reader.cancel();
          throw new BlobFallbackLimitError();
        }
      }
    }
    if (declared !== null && received !== declared) {
      throw new TruncatedDownloadError(received, declared);
    }
    saveBlob(
      // Same type-level note as downloadToBlob: reader views are
      // ArrayBuffer-backed in every engine this runs on.
      new Blob(chunks as unknown as BlobPart[]),
      fileName,
    );
    return { outcome: "saved" };
  } catch (err: unknown) {
    if (err instanceof BlobFallbackLimitError) return archiveOverLimitRefusal();
    if (err instanceof TruncatedDownloadError) {
      return archiveTruncatedRefusal(err.received, err.declared);
    }
    return { outcome: "refused", code: "INTERNAL", message: String(err) };
  }
}

/* --------------------------------------------------------------------- */
/* Control surface (wired to the transfer panel buttons)                 */
/* --------------------------------------------------------------------- */

/** Cancel: abort the in-flight tus request and mark "aborted". The server
 * resource is not terminated, so confirmed frontier bytes remain resumable. */
export function cancelTransfer(id: string): void {
  const record = findRecord(id);
  if (record === undefined) return;
  if (record.state !== "active" && record.state !== "queued") return;
  controllers.get(id)?.abort();
  transferStore.getState().patch(id, { state: "aborted" });
}

/** Resume (uploads only): tus HEAD is the resumption authority. Downloads
 * have no server session to resume and are restart-only. Open to aborted
 * rows AND failed rows that still carry their uploadUid (naslo-ku1q): an
 * answered refusal may be transient after all (proxy 5xx, server restart)
 * and the HEAD either yields the authoritative offset or refuses typed
 * (a terminated session 404s honestly) — never a blind re-send. */
export function resumeTransfer(id: string): void {
  const record = findRecord(id);
  if (record === undefined) return;
  if (record.kind !== "upload") return;
  if (record.state !== "aborted" && record.state !== "failed") return;
  if (record.uploadUid === undefined) return;
  void runResume(id, record.uploadUid);
}

async function runResume(id: string, uid: string): Promise<void> {
  const ac = new AbortController();
  controllers.set(id, ac);
  // Leaving the restored presentation (naslo-kri7): whatever happens next
  // renders its own honest answer instead of the handle-lost note.
  transferStore.getState().patch(id, { state: "active", restored: undefined });
  try {
    const file = files.get(id);
    if (file === undefined) {
      // The File handle is gone (e.g. page reload): the server session
      // keeps its frontier bytes but this client cannot produce more
      // chunks. Honest client-side refusal, no invented server reason.
      const message = "the source file is no longer available in this browser session";
      transferStore.getState().patch(id, { state: "failed", errorCode: "INTERNAL", errorMessage: message, restored: undefined });
      notify(formatRefusal("INTERNAL", message), { kind: "error" });
      return;
    }
    let digest = fileDigests.get(id);
    if (digest === undefined) {
      digest = await digestFile(file, ac.signal);
      fileDigests.set(id, digest);
    }
    const record = findRecord(id);
    if (record === undefined) return;
    const wirePath = fileWirePaths.get(id);
    if (wirePath === undefined) {
      throw new Error("transfer: upload target path is no longer available to this client");
    }
    await transferUpload(id, file, record.rootId, wirePath, digest, ac, uid);
  } catch (err: unknown) {
    handleFailure(id, err, ac);
  } finally {
    controllers.delete(id);
  }
}

/* --------------------------------------------------------------------- */
/* Rename-retry (naslo-w8r0v): TARGET_OCCUPIED rows only                  */
/*                                                                        */
/* A failed-with-TARGET_OCCUPIED upload has a destination whose name is   */
/* taken (the publish's NOREPLACE refusal — the tus session's destination */
/* path is fixed at creation, so the retry is a NEW session under a new   */
/* name). The flow: pick name(n).ext candidates → stat-probe each until   */
/* one answers typed NOT_FOUND (the only evidence of "free") → retire the */
/* superseded server session (tus termination releases its quota          */
/* reservation; a refused cleanup is not retried here — the ~24h idle GC  */
/* is the honest fallback) → re-run the digest+tus legs under the same    */
/* transfer id. Pure front-end: no new server verb, the existing queue    */
/* semantics carry the rest.                                              */
/* --------------------------------------------------------------------- */

/** The rename-retry verb: failed uploads carrying the server's
 * TARGET_OCCUPIED refusal only. Anything else is not an occupied target
 * and gets no verb (and none is honored). */
export function renameRetryUpload(id: string): void {
  const record = findRecord(id);
  if (record === undefined) return;
  if (record.kind !== "upload" || record.state !== "failed") return;
  if (record.errorCode !== "TARGET_OCCUPIED") return;
  if (renameRetrying.has(id)) return;
  void runRenameRetry(id, record);
}

const renameRetrying = new Set<string>();

async function runRenameRetry(id: string, record: TransferRecord): Promise<void> {
  renameRetrying.add(id);
  const ac = new AbortController();
  controllers.set(id, ac);
  try {
    const file = files.get(id);
    if (file === undefined) {
      // The File handle is gone (the session cannot produce chunks): the
      // same honest client refusal the resume leg gives, never a fake run.
      const message = "the source file is no longer available in this browser session";
      transferStore.getState().patch(id, { state: "failed", errorCode: "INTERNAL", errorMessage: message });
      notify(formatRefusal("INTERNAL", message), { kind: "error" });
      return;
    }
    transferStore.getState().patch(id, { state: "active", errorCode: undefined, errorMessage: undefined });
    const rootId = record.rootId;
    const dirDisplay = parentDisplayPath(record.path);
    const dirWire = displayToWirePath(dirDisplay);
    const free = await firstFreeCandidateName(rootId, dirWire, file.name, ac.signal);
    const wirePath = joinWirePath(dirWire, free);
    // Retire the superseded session (its quota reservation dies with it).
    // Best-effort by design: a refused termination leaves the session to
    // SweepAbandoned's idle GC and must not block the user's retry — the
    // retry's own outcome reports independently either way.
    const oldUid = record.uploadUid;
    if (oldUid !== undefined) {
      try {
        await terminateTusUpload(oldUid);
      } catch {
        // janitorial leg — GC covers it; the retry proceeds regardless.
      }
      transferStore.getState().patch(id, { uploadUid: undefined });
    }
    transferStore.getState().patch(id, {
      fileName: free,
      path: joinDisplayPath(dirDisplay, free),
      state: "active",
    });
    await runUploadToPath(id, file, rootId, wirePath, ac);
  } catch (err: unknown) {
    handleFailure(id, err, ac);
  } finally {
    controllers.delete(id);
    renameRetrying.delete(id);
  }
}

/** Probes name(1).ext, name(2).ext … through the stat face until one
 * answers typed NOT_FOUND — the ONLY evidence that the name is free. A
 * stat refusal of any other kind is not evidence either way and fails
 * the retry verbatim (诚实降级, never "assume free"). Exhausting the
 * bounded candidate list is the typed client refusal. */
async function firstFreeCandidateName(
  rootId: string,
  dirWire: string,
  originalName: string,
  signal: AbortSignal,
): Promise<string> {
  for (const candidate of candidateNames(originalName, RENAME_RETRY_MAX_CANDIDATES)) {
    if (signal.aborted) throw abortError();
    try {
      await statFile({ rootId, path: joinWirePath(dirWire, candidate) }, { signal });
      // Stat answered: the name is taken.
    } catch (err: unknown) {
      if (fileErrorCode(err) === "NOT_FOUND") return candidate;
      throw err;
    }
  }
  const message = t("transfer.renameRetry.exhausted")
    .replace("{limit}", String(RENAME_RETRY_MAX_CANDIDATES));
  // A plain client refusal: handleFailure renders it as the stable
  // INTERNAL row shape with this message verbatim (DOWNLOAD_TRUNCATED's
  // precedent — client-side refusals are their own honest vocabulary).
  throw new Error(message);
}

/** Adjudicate (uploads in the UNCERTAIN terminal only, naslo-1a86): the
 * settlement channel the server's 503 COMMIT_UNCERTAIN answer names
 * (architecture.md §6.2 — the uncertain state MUST be settled by an
 * explicit adjudicate, never by re-sending the publish). CONFIRM asks the
 * server to re-derive the publish (proven → COMMITTED, refused → the row
 * STAYS uncertain with the new verbatim answer); ABANDON closes the
 * session ABORTED with the destination untouched. The 200 body is the
 * settled session row, so rendering it IS the observation (写后必观察) —
 * no second read needed. No File handle is involved: adjudication is a
 * pure wire verb, so it also works for records restored after a reload. */
export function adjudicateTransfer(id: string, decision: UploadAdjudicationDecision): void {
  const record = findRecord(id);
  if (record === undefined) return;
  if (record.kind !== "upload" || record.state !== "uncertain") return;
  if (record.uploadUid === undefined || record.adjudicating === true) return;
  void runAdjudicate(id, record.uploadUid, decision);
}

async function runAdjudicate(id: string, uid: string, decision: UploadAdjudicationDecision): Promise<void> {
  transferStore.getState().patch(id, { adjudicating: true });
  try {
    const view = await adjudicateUpload(uid, decision);
    if (view.state === "COMMITTED") {
      // Settled-success leg: the server row is the authority — frontier is
      // the durable byte count, the refusal fields are gone.
      transferStore.getState().patch(id, {
        state: "committed",
        sent: view.frontier,
        errorCode: undefined,
        errorMessage: undefined,
        adjudicating: false,
        restored: undefined,
      });
      return;
    }
    if (view.state === "ABORTED") {
      // Settled-success leg for ABANDON: attribution released, quota freed,
      // destination untouched. The session is terminal server-side — the
      // resume verb (which would 404 on the terminated resource) must not
      // render anymore.
      transferStore.getState().patch(id, {
        state: "aborted",
        uploadUid: undefined,
        errorCode: undefined,
        errorMessage: undefined,
        adjudicating: false,
        restored: undefined,
      });
      return;
    }
    // The server answered 200 with a state that settles nothing we know
    // how to render (wire drift): keep the row uncertain with the raw state
    // as evidence — never guessed into a terminal word.
    refuseAdjudication(id, "INTERNAL", `upload: the server returned an unexpected state ${view.state}`);
  } catch (err: unknown) {
    // Refusal leg — includes OPERATION_UNCERTAIN (CONFIRM could not
    // re-derive: the session STAYS COMMIT_UNCERTAIN). The row stays
    // uncertain with the server's latest verbatim answer; the verbs stay
    // available for a re-decision.
    refuseAdjudication(id, fileErrorCode(err), fileErrorMessage(err));
  }
}

/** Renders one adjudication refusal in place (row stays uncertain) plus the
 * short notify supplement — same presentation discipline as every other
 * refusal in this file. */
function refuseAdjudication(id: string, code: string, message: string): void {
  transferStore.getState().patch(id, { state: "uncertain", errorCode: code, errorMessage: message, adjudicating: false });
  notify(formatRefusal(code, message), { kind: "error" });
}

/** Dismiss: remove a TERMINAL record from the panel (and drop the kept
 * File handle). Non-terminal records are not dismissable — stop them
 * first (stop = stop, dismiss = remove; two different operations). */
export function dismissTransfer(id: string): void {
  const record = findRecord(id);
  if (record === undefined) return;
  if (record.state === "active" || record.state === "queued") return;
  transferStore.getState().remove(id);
  controllers.delete(id);
  files.delete(id);
  fileDigests.delete(id);
  fileWirePaths.delete(id);
}

/* --------------------------------------------------------------------- */
/* Shared failure surface                                                */
/* --------------------------------------------------------------------- */

function handleFailure(id: string, err: unknown, ac: AbortController): void {
  if (isApiError(err) && err.code === "OPERATION_UNCERTAIN") {
    markUploadUncertain(id, err.code, err.message);
    return;
  }
  if (ac.signal.aborted) {
    // 诚实:停止 = 停止。会话在服务端仍 ACTIVE(frontier 已收字节),
    // resume 走 tus HEAD 权威续传;绝不伪报 committed。
    transferStore.getState().patch(id, { state: "aborted" });
    return;
  }
  if (isNoResponseUploadError(err)) {
    // 瞬态失败(naslo-ku1q):请求无任何 HTTP 响应就死掉(断网/服务重启)
    // 说的是通道的事实,不是服务端会话的事实——uploadUid 已知时 staging
    // 会话仍在(直到 ~24h idle GC),行标 aborted 可恢复,resume 走 HEAD
    // 权威。证据(传输层原话)保留在行上;通知是补充,行内状态词为准。
    const record = findRecord(id);
    if (record !== undefined && record.kind === "upload" && record.uploadUid !== undefined) {
      const code = fileErrorCode(err);
      const message = fileErrorMessage(err);
      transferStore.getState().patch(id, { state: "aborted", errorCode: code, errorMessage: message });
      notify(formatRefusal(code, message), { kind: "error" });
      return;
    }
  }
  const code = fileErrorCode(err);
  const message = fileErrorMessage(err);
  transferStore.getState().patch(id, { state: "failed", errorCode: code, errorMessage: message });
  // Short notice as supplement; the panel row is the in-place surface.
  notify(formatRefusal(code, message), { kind: "error" });
}

function findRecord(id: string): TransferRecord | undefined {
  return transferStore.getState().list().find((r) => r.id === id);
}
