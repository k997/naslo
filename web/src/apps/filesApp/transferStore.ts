/*
 * Transfer records store (issue naslo-53j.3, architecture.md §11.1):
 * module-level zustand vanilla singleton — transfers OUTLIVE the window
 * that started them (长任务关闭窗口后继续): closing a Files window never
 * touches this store, only the transfer panel reads it.
 *
 * The store holds presentation facts only; the wire is the authority:
 *  - upload progress (`sent`) is the SERVER's frontier from accepted
 *    Upload-Offset values (HEAD / PATCH, never client-side progress);
 *  - `errorCode`/`errorMessage` are the server's verbatim answer (UIP);
 *  - `uncertain` is a first-class state (COMMIT_UNCERTAIN) and is NEVER
 *    rendered as success.
 *
 * Session-surviving persistence (naslo-kri7): records the SERVER still
 * knows about (uploads with an uploadUid in aborted/uncertain state)
 * persist their METADATA to localStorage on every store change, and the
 * module rehydrates them at load marked `restored` — the File handle is
 * deliberately NOT persisted (it cannot cross a reload): the point is
 * keeping the {uploadUid, path, size, state} facts and the server-side
 * session线索 visible instead of losing them to an F5 (the in-book
 * staging session otherwise lingers until SweepAbandoned's 24h idle GC).
 * Persistence is best-effort presentation metadata — the wire stays the
 * authority; a storage failure degrades to in-memory-only rows.
 */
import { createStore } from "zustand/vanilla";

/** naslo-s5747: "move"/"copy" are Operation-backed file verbs (files.move /
 * files.copy) mirrored into the panel — same row vocabulary, item-count
 * progress. Uploads keep the tus session semantics; the two new kinds
 * never persist (isRestorable stays upload-only: an Operation observation
 * mirror has no client-side session to resume). */
export type TransferKind = "upload" | "download" | "move" | "copy";

export type TransferStatus =
  | "queued"
  | "active"
  | "committed"
  | "uncertain"
  | "failed"
  | "aborted";

export interface TransferRecord {
  id: string;
  kind: TransferKind;
  rootId: string;
  /** Display path of the TARGET object (file), absolute form. Product
   * data — rendered verbatim, never through the catalog. */
  path: string;
  fileName: string;
  totalSize: number;
  /** Authoritative progress: upload = server frontier accumulator;
   * download = bytes received so far. */
  sent: number;
  state: TransferStatus;
  /** tus upload resource UID — HEAD is the resumption authority.
   * `| undefined` (exactOptionalPropertyTypes): adjudication settling
   * clears the field through patch (ABANDON terminates the session, so
   * the resume address must read as absent afterwards). */
  uploadUid?: string | undefined;
  /** Operation uid (naslo-s5747) for move/copy rows — GET
   * /api/v1/operations/{uid} is the observation authority when the row
   * lands uncertain (the observing window closed). Absent on
   * upload/download rows. */
  operationUid?: string | undefined;
  /** Server refusal, verbatim (code + message). Cleared on settlement. */
  errorCode?: string | undefined;
  errorMessage?: string | undefined;
  /** True while an adjudication verb for this record is in flight
   * (naslo-1a86): the panel disables the verbs; one settlement at a time. */
  adjudicating?: boolean | undefined;
  /** True when this record was rebuilt from the previous page's persisted
   * metadata (naslo-kri7): the File handle is NOT recoverable — the panel
   * states that fact plus the server-side session fact; resume still
   * refuses honestly. Runtime-only (never persisted). */
  restored?: boolean | undefined;
}

/** A new opaque transfer id (not an Idempotency-Key — different wire role,
 * same randomness discipline as client.ts newIdempotencyKey). */
export function newTransferId(): string {
  if (typeof crypto.randomUUID === "function") {
    return crypto.randomUUID();
  }
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  return Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
}

/** Record fields supplied at enqueue time (the store mints the id). */
export type TransferInit = Omit<TransferRecord, "id">;

export interface TransferState {
  transfers: TransferRecord[];
  /** Adds one record in "inserted" order; returns the minted id. */
  enqueue: (init: TransferInit) => string;
  /** Merges a partial patch into one record (id is immutable here). */
  patch: (id: string, patch: Partial<Omit<TransferRecord, "id">>) => void;
  remove: (id: string) => void;
  list: () => TransferRecord[];
}

export const transferStore = createStore<TransferState>((set, get) => ({
  transfers: [],
  enqueue: (init) => {
    const id = newTransferId();
    set((s) => ({ transfers: [...s.transfers, { ...init, id }] }));
    return id;
  },
  patch: (id, p) => {
    set((s) => ({
      transfers: s.transfers.map((r) => (r.id === id ? { ...r, ...p } : r)),
    }));
  },
  remove: (id) => {
    set((s) => ({ transfers: s.transfers.filter((r) => r.id !== id) }));
  },
  list: () => get().transfers,
}));

/* --------------------------------------------------------------------- */
/* Session-surviving persistence (naslo-kri7)                             */
/* --------------------------------------------------------------------- */

/** Storage key, versioned: an unknown version drops whole (see
 * rehydrateTransfers) instead of being half-understood. */
const TRANSFER_PERSIST_KEY = "naslo.transferRecords.v1";

/** A restorable record: an UPLOAD the server still knows (an uploadUid in
 * aborted/uncertain state — the states whose meaning survives the page).
 * Downloads have no server session; records without an uploadUid carry no
 * session address; queued/active rows die with their runner, and
 * committed/failed rows leave nothing actionable server-side. */
function isRestorable(r: TransferRecord): boolean {
  return (
    r.kind === "upload" &&
    r.uploadUid !== undefined &&
    (r.state === "aborted" || r.state === "uncertain")
  );
}

/** The persisted projection — METADATA ONLY, one typed shape. The File
 * handle lives in the runner's module maps and is deliberately absent: a
 * handle cannot cross a reload, and persisting a placeholder would fake
 * resumability. Key order is fixed by this interface's writer
 * (persistedRecord), which is what makes the identical-payload write-skip
 * below sound. */
interface PersistedTransfer {
  id: string;
  kind: "upload";
  rootId: string;
  path: string;
  fileName: string;
  totalSize: number;
  sent: number;
  state: "aborted" | "uncertain";
  uploadUid: string;
  errorCode?: string;
  errorMessage?: string;
}

function persistedRecord(r: TransferRecord): PersistedTransfer {
  return {
    id: r.id,
    kind: "upload",
    rootId: r.rootId,
    path: r.path,
    fileName: r.fileName,
    totalSize: r.totalSize,
    sent: r.sent,
    state: r.state === "uncertain" ? "uncertain" : "aborted",
    uploadUid: r.uploadUid ?? "",
    ...(r.errorCode !== undefined ? { errorCode: r.errorCode } : {}),
    ...(r.errorMessage !== undefined ? { errorMessage: r.errorMessage } : {}),
  };
}

/** Last payload written (in-memory): progress churn on non-restorable rows
 * serializes to an identical restorable subset and writes nothing. */
let lastPersistedPayload = "";

/** Persists the restorable subset. Best-effort presentation metadata: a
 * storage failure (quota/privacy mode) degrades to in-memory-only rows —
 * the wire remains the authority and the session keeps running. */
function persistTransfers(): void {
  try {
    const records = transferStore.getState().transfers.filter(isRestorable).map(persistedRecord);
    const payload = JSON.stringify({ v: 1, records });
    if (payload === lastPersistedPayload) return;
    lastPersistedPayload = payload;
    localStorage.setItem(TRANSFER_PERSIST_KEY, payload);
  } catch {
    // 诚实降级:不中断传输,只是本次不落盘。
  }
}

function isPersistedRecord(v: unknown): v is PersistedTransfer {
  if (v === null || typeof v !== "object") return false;
  const r = v as Record<string, unknown>;
  return (
    typeof r["id"] === "string" && r["id"] !== "" &&
    r["kind"] === "upload" &&
    typeof r["rootId"] === "string" &&
    typeof r["path"] === "string" &&
    typeof r["fileName"] === "string" &&
    typeof r["totalSize"] === "number" &&
    typeof r["sent"] === "number" &&
    (r["state"] === "aborted" || r["state"] === "uncertain") &&
    typeof r["uploadUid"] === "string" && r["uploadUid"] !== "" &&
    (r["errorCode"] === undefined || typeof r["errorCode"] === "string") &&
    (r["errorMessage"] === undefined || typeof r["errorMessage"] === "string")
  );
}

/** Clears the persisted transfer records (naslo-sw06): the shell's
 * logout/401 teardown calls this at the very place it clears the
 * open-apps list (pages/desktop.ts). The payload carries
 * {fileName, path, rootId} — content-shaped residue of the session's
 * principal that must not survive into the NEXT login on a shared
 * browser (module-load rehydrate would resurrect the previous user's
 * upload facts). The in-memory rows stay untouched — transfers outlive
 * the shell by design (header) and the wire stays the authority.
 * lastPersistedPayload is kept deliberately: an unchanged restorable
 * set serializes to the same payload and stays SKIPPED after the clear,
 * so only genuinely new facts (a post-teardown state flip) can ever
 * re-record. Storage failures stay silent — persistence is a courtesy,
 * never a blocker (wm/persistence.ts same posture). */
export function clearTransferPersistence(): void {
  try {
    localStorage.removeItem(TRANSFER_PERSIST_KEY);
  } catch {
    // storage unavailable: nothing recorded, nothing to clear.
  }
}

/** Rebuilds the previous session's restorable records into the store,
 * marked `restored` (handle not recoverable). Runs at module load (a real
 * page reload) and is callable again for the reload simulation in tests.
 * A corrupt or foreign payload is dropped WHOLE — evidence that cannot be
 * validated is refused, never partially guessed into rows. Returns the
 * number of restored records. */
export function rehydrateTransfers(): number {
  let raw: string | null;
  try {
    raw = localStorage.getItem(TRANSFER_PERSIST_KEY);
  } catch {
    return 0;
  }
  if (raw === null || raw === "") return 0;
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return 0;
  }
  if (parsed === null || typeof parsed !== "object") return 0;
  const envelope = parsed as { v?: unknown; records?: unknown };
  if (envelope["v"] !== 1 || !Array.isArray(envelope["records"])) return 0;
  const incoming = envelope["records"] as unknown[];
  if (!incoming.every(isPersistedRecord)) return 0;
  const present = new Set(transferStore.getState().transfers.map((r) => r.id));
  const restored = incoming
    .filter((r) => !present.has((r as PersistedTransfer).id))
    .map((r): TransferRecord => ({ ...(r as PersistedTransfer), restored: true }));
  if (restored.length === 0) return 0;
  transferStore.setState((s) => ({ transfers: [...s.transfers, ...restored] }));
  return restored.length;
}

transferStore.subscribe(persistTransfers);
rehydrateTransfers();
