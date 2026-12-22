/*
 * Photos upload queue (issue naslo-6xx.5.1.1, §6.7). The queue lives in a
 * module-level zustand vanilla singleton: it OUTLIVES the Photos window
 * (长任务关闭窗口后继续), same discipline as apps/filesApp/transferStore.
 *
 * State machine per item — §6.7's vocabulary, one asset = one atomic
 * retry unit (NO byte-offset resume is claimed on this wire; a retry
 * re-runs check + upload for the WHOLE asset):
 *
 *   pending → hashing → checking → uploading → done
 *                                    ├→ duplicate   (server verdict)
 *                                    └→ failed      (server refusal, verbatim)
 *   stopped ← (user stop at any running state; honest stop, never faked)
 *
 * Failure recovery (phase-1 legs):
 *   - `failed` items offer Retry: hashing is deterministic, so the SHA-1
 *     computed once is kept on the record; retry re-checks (dedup may
 *     have changed server-side) and re-uploads the asset.
 *   - `stopped` items resume through the same Retry path.
 *   - `duplicate` is a first-class terminal state — the server's dedup
 *     decision is projected verbatim, never rendered as failure.
 *
 * UIP: errorCode/errorMessage are the server's verbatim answer; the UI
 * renders them in place + a notify() supplement (callers own that). The
 * client never invents reasons and never retries on its own authority —
 * retry is an explicit user action.
 */
import { createStore } from "zustand/vanilla";
import {
  photosUploadCheck,
  photosUpload,
  photosErrorCode,
  photosErrorMessage,
} from "../../api/photos.ts";
import { integratedAppStateOf, type IntegratedAppState } from "../../api/integratedApps.ts";
import { Sha1Stream } from "./sha1.ts";
import { notify } from "../../ui/notify.ts";
import { formatRefusal } from "../../ui/refusal.ts";

export type UploadItemState =
  | "pending"
  | "hashing"
  | "checking"
  | "uploading"
  | "done"
  | "duplicate"
  | "failed"
  | "stopped";

export interface UploadItem {
  id: string;
  fileName: string;
  size: number;
  state: UploadItemState;
  /** SHA-1 hex once hashing finished (kept for retries — hashing is
   * deterministic, re-hashing would burn a full pass for the same
   * answer). */
  checksum?: string;
  /** Server refusal, verbatim (UIP). */
  errorCode?: string;
  errorMessage?: string;
  /** The nine-state word when the refusal carried one
   * (details.photosError, naslo-6xx.10) — the uploads row renders this
   * state's actionable reason; absent = generic verbatim refusal only. */
  errorState?: IntegratedAppState;
  /** The stable ref the server answered on success (photos.go 201). */
  assetId?: string;
}

/** A new opaque queue-item id (client-asset id for the dedup check;
 * different wire role from Idempotency-Key, same randomness discipline
 * as client.ts newIdempotencyKey). */
function newItemId(): string {
  if (typeof crypto.randomUUID === "function") {
    return crypto.randomUUID();
  }
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  return Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
}

export interface UploadQueueState {
  items: UploadItem[];
  /** Enqueues files and starts executing them (serialized: one upload on
   * the wire at a time — the family NAS uplink is the bottleneck and the
   * server-side adapter maps one request to one upstream asset POST). */
  enqueue: (files: File[]) => void;
  patch: (id: string, patch: Partial<Omit<UploadItem, "id">>) => void;
  /** Clears the refusal/asset fields and puts one item back to
   * "pending" (retry entry; the pinned checksum is KEPT — hashing is
   * deterministic). */
  reset: (id: string) => void;
  /** Removes one TERMINAL record (dismiss). */
  remove: (id: string) => void;
  list: () => UploadItem[];
}

export const uploadQueueStore = createStore<UploadQueueState>((set, get) => ({
  items: [],
  enqueue: (files) => {
    const inits: UploadItem[] = files.map((f) => ({
      id: newItemId(),
      fileName: f.name,
      size: f.size,
      state: "pending",
    }));
    set((s) => ({ items: [...s.items, ...inits] }));
    inits.forEach((item, i) => {
      const file = files[i];
      if (file === undefined) return;
      schedule(item.id, file);
    });
  },
  patch: (id, p) => {
    set((s) => ({ items: s.items.map((r) => (r.id === id ? { ...r, ...p } : r)) }));
  },
  reset: (id) => {
    set((s) => ({
      items: s.items.map((r) => {
        if (r.id !== id) return r;
        const next = { ...r, state: "pending" as const };
        delete next.errorCode;
        delete next.errorMessage;
        delete next.errorState;
        delete next.assetId;
        return next;
      }),
    }));
  },
  remove: (id) => {
    set((s) => ({ items: s.items.filter((r) => r.id !== id) }));
  },
  list: () => get().items,
}));

/* --------------------------------------------------------------------- */
/* Execution (module singleton; survives window close)                    */
/* --------------------------------------------------------------------- */

const files = new Map<string, File>();
const controllers = new Map<string, AbortController>();
const settledListeners = new Set<(item: UploadItem) => void>();

/** Registers the Photos host's immediate refresh callback for a determinate
 * upload result. Each listener owns its own unsubscribe lifecycle. */
export function subscribeUploadSettled(listener: (item: UploadItem) => void): () => void {
  settledListeners.add(listener);
  return () => settledListeners.delete(listener);
}

function notifySettled(id: string): void {
  const item = findItem(id);
  if (item === undefined) return;
  for (const listener of settledListeners) {
    try {
      listener(item);
    } catch (err: unknown) {
      // A host refresh observer must not rewrite a completed transfer as a
      // failed upload. Keep the result and make the observer fault visible.
      console.error("Photos upload settled listener failed", err);
    }
  }
}

/** The one-at-a-time wire: every item chains onto this tail. */
let chain: Promise<void> = Promise.resolve();

function schedule(id: string, file: File): void {
  files.set(id, file);
  chain = chain.then(() => runItem(id)).catch(() => {
    // The chain itself never rejects; runItem owns its failure surface.
  });
}

async function runItem(id: string): Promise<void> {
  const file = files.get(id);
  if (file === undefined) return;
  // A stop may have landed while this item waited on the chain: a
  // terminal record is never re-run by the chain (Retry schedules its
  // own turn explicitly).
  const current = findItem(id)?.state;
  if (current === "stopped" || current === "done" || current === "duplicate" || current === "failed") {
    return;
  }
  const ac = new AbortController();
  controllers.set(id, ac);
  const store = uploadQueueStore.getState();
  try {
    // 1. hashing (skipped on retry: the checksum is already pinned).
    let checksum = store.list().find((r) => r.id === id)?.checksum;
    if (checksum === undefined || checksum === "") {
      store.patch(id, { state: "hashing" });
      checksum = await sha1HexOfFile(file, ac.signal);
      if (ac.signal.aborted) throw abortError();
      store.patch(id, { checksum });
    }
    if (ac.signal.aborted) throw abortError();

    // 2. checking — the server's dedup decision is projected verbatim;
    //    duplicate is a first-class DONE-SHAPED terminal state, not a
    //    failure and not a silent skip.
    store.patch(id, { state: "checking" });
    const check = await photosUploadCheck([{ id, checksum }], { signal: ac.signal });
    if (ac.signal.aborted) throw abortError();
    const verdict = check.results.find((r) => r.id === id);
    if (verdict?.duplicate === true) {
      store.patch(id, { state: "duplicate" });
      notifySettled(id);
      return;
    }

    // 3. uploading — one asset, one request (the atomic retry unit).
    store.patch(id, { state: "uploading" });
    const meta = {
      filename: file.name,
      // RFC3339 from the file's lastModified: honest declared metadata
      // (created == modified is what the browser can prove).
      fileCreatedAt: new Date(file.lastModified).toISOString(),
      fileModifiedAt: new Date(file.lastModified).toISOString(),
    };
    const ref = await photosUpload(meta, file, checksum, { signal: ac.signal });
    // The upload readback carries the server's dedup verdict (naslo-6xx.20):
    // status="duplicate" (200) renders the same first-class duplicate
    // terminal the check leg produces — never a plain done (naslo-kjrfj).
    store.patch(id, { state: ref.status === "duplicate" ? "duplicate" : "done", assetId: ref.id });
    notifySettled(id);
  } catch (err: unknown) {
    if (ac.signal.aborted) {
      // Stop = stop. Nothing is faked; Retry re-enters at checking.
      uploadQueueStore.getState().patch(id, { state: "stopped" });
      return;
    }
    const code = photosErrorCode(err);
    const message = photosErrorMessage(err);
    // The nine-state word rides along when the envelope carried one
    // (naslo-6xx.10) — the row renders that state's actionable reason;
    // never folded into the generic refusal.
    const errorState = integratedAppStateOf("photos", err);
    uploadQueueStore.getState().patch(id, {
      state: "failed",
      errorCode: code,
      errorMessage: message,
      ...(errorState !== null ? { errorState } : {}),
    });
    notify(formatRefusal(code, message), { kind: "error" });
  } finally {
    controllers.delete(id);
  }
}

/* --------------------------------------------------------------------- */
/* Control surface                                                        */
/* --------------------------------------------------------------------- */

/** Stop a running item NOW (abort the in-flight hash/check/upload).
 * Honest: the record becomes "stopped", the server may or may not have
 * received the asset — the retry's dedup check is the arbiter. */
export function stopUpload(id: string): void {
  const item = findItem(id);
  if (item === undefined) return;
  if (item.state !== "pending" && item.state !== "hashing" && item.state !== "checking" && item.state !== "uploading") {
    return;
  }
  controllers.get(id)?.abort();
  if (item.state === "pending") {
    // Nothing started yet; mark stopped directly (the chain entry will
    // see a terminal state and return without touching the record).
    uploadQueueStore.getState().patch(id, { state: "stopped" });
  }
}

/** Retry a failed or stopped item: re-check + re-upload (the asset is
 * the atomic retry unit, §6.7). Kept checksum is reused. */
export function retryUpload(id: string): void {
  const item = findItem(id);
  if (item === undefined) return;
  if (item.state !== "failed" && item.state !== "stopped") return;
  const file = files.get(id);
  if (file === undefined) {
    // The File handle is gone (page reload): an honest client-side
    // refusal — no invented server reason, no fake success.
    const message = "photos upload: source file is no longer available to this client";
    uploadQueueStore.getState().patch(id, { state: "failed", errorCode: "INTERNAL", errorMessage: message });
    notify(formatRefusal("INTERNAL", message), { kind: "error" });
    return;
  }
  uploadQueueStore.getState().reset(id);
  schedule(id, file);
}

/** Dismiss a TERMINAL record (and drop the kept File handle).
 * Non-terminal records are not dismissable — stop them first
 * (stop = stop, dismiss = remove; two different operations). */
export function dismissUpload(id: string): void {
  const item = findItem(id);
  if (item === undefined) return;
  if (
    item.state === "pending" ||
    item.state === "hashing" ||
    item.state === "checking" ||
    item.state === "uploading"
  ) {
    return;
  }
  files.delete(id);
  uploadQueueStore.getState().remove(id);
}

function findItem(id: string): UploadItem | undefined {
  return uploadQueueStore.getState().list().find((r) => r.id === id);
}

function abortError(): Error {
  return new DOMException("the upload was stopped", "AbortError");
}

/** Streaming SHA-1 over the file: Blob.slice in fixed 8 MiB steps (no
 * whole-file buffering), aborting between and after every read. */
async function sha1HexOfFile(file: Blob, signal: AbortSignal): Promise<string> {
  const stream = new Sha1Stream();
  const STEP = 8 << 20;
  for (let off = 0; off < file.size; off += STEP) {
    if (signal.aborted) throw abortError();
    const buf = await blobToArrayBuffer(file.slice(off, Math.min(off + STEP, file.size)));
    if (signal.aborted) throw abortError();
    stream.update(new Uint8Array(buf));
  }
  return stream.digestHex();
}

/** Blob → ArrayBuffer: the standard fast path, with a FileReader fallback
 * for engines whose Blob lacks arrayBuffer() (jsdom in the unit tests). */
function blobToArrayBuffer(blob: Blob): Promise<ArrayBuffer> {
  if (typeof blob.arrayBuffer === "function") return blob.arrayBuffer();
  return new Promise<ArrayBuffer>((resolve, reject) => {
    const reader = new FileReader();
    reader.addEventListener("load", () => resolve(reader.result as ArrayBuffer));
    reader.addEventListener("error", () => {
      reject(reader.error ?? new Error("file read failed"));
    });
    reader.readAsArrayBuffer(blob);
  });
}
