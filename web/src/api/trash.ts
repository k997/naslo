/*
 * Trash client (naslo-5ms8) — the recycle-bin faces over
 * internal/api/trash.go (that Go file is the single source of truth;
 * wire-pin tests in trash.test.ts).
 *
 * Routes (trash.go Handler):
 *
 *   GET  /api/v1/files/trash/entries           → {entries: TrashEntry[]}
 *   GET  /api/v1/files/trash/folders?rootId=…  → {folders: Folder[]} (the
 *                                                submit flow's folderUid
 *                                                resolution face — session
 *                                                gated, per-subject
 *                                                filtered; naslo-atbqu)
 *   POST /api/v1/files/trash/submit            {folderUid,rootId,path}
 *                                              → TrashEntry (sync 200)
 *   POST /api/v1/files/trash/batch             {folderUid,rootId,items:[{path}]}
 *                                              → 202 TrashPurge (Operation
 *                                                files.trash.batch; the
 *                                                per-item evidence rows and
 *                                                terminal verdicts live in
 *                                                the ledger/result — naslo-
 *                                                7wqby. Idempotency-Key
 *                                                required.)
 *   POST /api/v1/files/trash/{uid}/restore     → TrashEntry (sync 200)
 *   POST /api/v1/files/trash/purge             → 202 TrashPurge (queued,
 *                                                PENDING until confirm;
 *                                                Idempotency-Key rides
 *                                                client.ts's unsafe contract)
 *   POST /api/v1/files/trash/purge/{uid}/confirm → TrashPurge (sync 200;
 *                                                deletion runs async)
 *
 * Semantics pinned from the Go face (callers must not re-guess them):
 *   - submit/restore are PER-CALLER verbs (the domain authorizes by
 *     origin path, files.trash / files.restore); the entries listing is
 *     per-subject filtered ASSEMBLY-side (naslo-jalr) — the client never
 *     sees rows outside its covered storages.
 *   - submit refusal vocabulary is domain-typed verbatim:
 *     TRASH_DISABLED (no enabled folder covers the path), MOUNT_BOUNDARY,
 *     NOT_FOUND, TRASH_UNSETTLED — render, never retry.
 *   - restore of a name-conflicted entry answers TARGET_OCCUPIED and the
 *     entry STAYS ACTIVE — the listing re-read is the source of truth.
 *   - purge is ADMIN-only, two-phase, whole-ledger (the frozen decision
 *     set is server-side; the client cannot narrow it). The confirm's
 *     200 means the Operation is dispatched — deletion progresses async
 *     and surfaces in the task center.
 */
import { request } from "./client.ts";

/** GET route literal (internal/api/trash.go). */
export const TRASH_ENTRIES_PATH = "/api/v1/files/trash/entries";
/** GET route literal (internal/api/trash.go; naslo-atbqu resolution face). */
export const TRASH_FOLDERS_PATH = "/api/v1/files/trash/folders";
/** POST route literal (internal/api/trash.go). */
export const TRASH_SUBMIT_PATH = "/api/v1/files/trash/submit";
/** POST route literal (internal/api/trash.go; naslo-7wqby batch verb). */
export const TRASH_BATCH_PATH = "/api/v1/files/trash/batch";
/** POST route literal (internal/api/trash.go). */
export const TRASH_RESTORE_PATH = "/api/v1/files/trash/{uid}/restore";
/** POST route literal (internal/api/trash.go). */
export const TRASH_PURGE_PATH = "/api/v1/files/trash/purge";
/** POST route literal (internal/api/trash.go). */
export const TRASH_PURGE_CONFIRM_PATH = "/api/v1/files/trash/purge/{uid}/confirm";

/** One trash ledger row (api.TrashEntryView projection; slot/inode
 * internals never cross the wire). State is the six-state ledger
 * vocabulary; the view lists ACTIVE rows. */
export interface TrashEntry {
  uid: string;
  folderUid: string;
  rootId: string;
  principal: string;
  originRel: string;
  state: string;
  deletedAt?: string;
  retentionUntil?: string;
  errorCode?: string;
  errorReason?: string;
  updatedAt?: string;
}

/** One purge operation row (api.TrashPurgeView projection). */
export interface TrashPurge {
  uid: string;
  kind: string;
  target: string;
  state: string;
  danger: string;
  confirm: string;
  errorMessage?: string;
  result?: unknown;
}

/** GET /api/v1/files/trash/entries (session-gated; per-subject filtered
 * assembly-side). */
export async function listTrashEntries(
  opts: { signal?: AbortSignal } = {},
): Promise<{ entries: TrashEntry[] }> {
  return request<{ entries: TrashEntry[] }>(TRASH_ENTRIES_PATH, {
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** One trash-enabled shared folder of a root (api.FolderView projection —
 * the roots/{uid}/folders entry shape verbatim; naslo-atbqu). The submit
 * flow consumes uid (the policy key) + path (the covering anchor). */
export interface TrashFolder {
  uid: string;
  rootUid: string;
  name: string;
  path: string;
  readOnly: boolean;
  protocolHidden: boolean;
  uiHidden: boolean;
  entityVersion: number;
  createdAt: string;
  updatedAt: string;
}

/** GET /api/v1/files/trash/folders?rootId=… (naslo-atbqu) — the submit
 * flow's folderUid resolution face. Session-gated (no role gate): the
 * answer holds only the trash-ENABLED folders of roots the caller holds an
 * effective Storage RW grant on (admin = all bound roots); an unauthorized
 * or unknown rootId answers typed 403/404. Render, never retry. */
export async function listTrashFolders(
  rootId: string,
  opts: { signal?: AbortSignal } = {},
): Promise<{ folders: TrashFolder[] }> {
  return request<{ folders: TrashFolder[] }>(
    `${TRASH_FOLDERS_PATH}?rootId=${encodeURIComponent(rootId)}`,
    {
      ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
    },
  );
}

/** POST /api/v1/files/trash/submit — one object into the trash (sync;
 * the answer is the post-submit ledger row). */
export async function submitToTrash(
  body: { folderUid: string; rootId: string; path: string },
  opts: { signal?: AbortSignal } = {},
): Promise<TrashEntry> {
  return request<TrashEntry>(TRASH_SUBMIT_PATH, {
    method: "POST",
    jsonBody: body,
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** POST /api/v1/files/trash/batch (naslo-7wqby) — multi-select bulk
 * quarantine through the Operation ledger verb (kind files.trash.batch,
 * 202 + accepted row; per-item trash evidence rows server-side). Requires
 * an Idempotency-Key (rides client.ts's unsafe contract, same discipline
 * as the files batch face): same key + same request replays the recorded
 * operation, a drifted request answers IDEMPOTENCY_KEY_REUSED. The
 * NORMAL-danger row needs no confirm; observe it to terminal through the
 * operations face. */
export async function submitTrashBatch(
  body: { folderUid: string; rootId: string; items: Array<{ path: string }> },
  opts: { signal?: AbortSignal; idempotencyKey: string },
): Promise<TrashPurge> {
  return request<TrashPurge>(TRASH_BATCH_PATH, {
    method: "POST",
    jsonBody: body,
    idempotencyKey: opts.idempotencyKey,
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** POST /api/v1/files/trash/{uid}/restore — back to the origin (sync;
 * TARGET_OCCUPIED keeps the entry ACTIVE). */
export async function restoreTrashEntry(
  uid: string,
  opts: { signal?: AbortSignal } = {},
): Promise<TrashEntry> {
  return request<TrashEntry>(TRASH_RESTORE_PATH.replace("{uid}", encodeURIComponent(uid)), {
    method: "POST",
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** POST /api/v1/files/trash/purge — admin, two-phase. Resolves on the
 * 202 with the queued operation (PENDING until confirm). */
export async function submitTrashPurge(
  opts: { signal?: AbortSignal } = {},
): Promise<TrashPurge> {
  return request<TrashPurge>(TRASH_PURGE_PATH, {
    method: "POST",
    jsonBody: {},
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** POST /api/v1/files/trash/purge/{uid}/confirm — admin; authorizes the
 * frozen decision set and dispatches the async deletion. */
export async function confirmTrashPurge(
  uid: string,
  opts: { signal?: AbortSignal } = {},
): Promise<TrashPurge> {
  return request<TrashPurge>(TRASH_PURGE_CONFIRM_PATH.replace("{uid}", encodeURIComponent(uid)), {
    method: "POST",
    jsonBody: {},
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}
