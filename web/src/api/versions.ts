/*
 * File-history (Version History) client (naslo-dpt.2). The wire contract
 * is pinned field-for-field against internal/api/versions.go — that Go
 * file is the single source of truth; if either side drifts the wire-pin
 * tests (versions.test.ts) go red by construction.
 *
 * Routes (versions.go Handler):
 *
 *   GET  /api/v1/protection/versions/sources          → {sources}
 *   GET  /api/v1/protection/versions/object?rootId&rel → ObjectVersionsView
 *   POST /api/v1/protection/versions/restore/preview  → ObjectRestorePreviewView
 *   POST /api/v1/protection/versions/restore          → ObjectRestoreSubmitView
 *                                                        (Idempotency-Key required)
 *
 * Vocabulary (domain, verbatim on the wire — the client never normalizes):
 *   source:        "snapshot" | "backup"
 *   accessibility: "RESTORABLE" | "READ_ONLY"
 *   targetMode:    "original" | "explicit"
 *   source reasons (absent-source words, rendered verbatim):
 *     SNAPSHOT_ENGINE_NOT_WIRED / OBJECT_OUTSIDE_SPACES /
 *     SNAPSHOT_PROBE_FAILED / BACKEND_NO_SNAPSHOT_SUPPORT /
 *     NO_BACKUP_TASKS / NO_BACKUP_HISTORY / NO_BACKUP_COVERAGE
 *
 * Honesty defaults (versions.go header): absent sources carry their
 * reason verbatim (the snapshot engine being unwired is the CURRENT
 * product fact — the entry shows what exists and nothing else); a
 * truncated answer (truncated=true) is disclosed, never a silently cut
 * list; notes disclose provably-unrestorable points instead of invented
 * entries.
 *
 * The object address is the Files read face's vocabulary (rootId + rel —
 * Storage UID (spc-*) is the root identifier; the assembly resolves it
 * to the absolute path and space the domain needs.
 *
 * Restore is a WRITE: submitObjectRestore always carries an
 * Idempotency-Key (client.ts mints one per call; replay legs pin it) and
 * returns the operation handle — the caller polls
 * GET /api/v1/operations/{uid} via api/operations.ts getOperation, the
 * operations read face's SINGLE client (写后必观察: the 202 is an
 * admission, the terminal state is the observation; naslo-jj21 removed
 * this module's duplicate read face).
 */
import { request } from "./client.ts";

export const VERSIONS_SOURCES_PATH = "/api/v1/protection/versions/sources";
export const VERSIONS_OBJECT_PATH = "/api/v1/protection/versions/object";
export const VERSIONS_RESTORE_PREVIEW_PATH =
  "/api/v1/protection/versions/restore/preview";
export const VERSIONS_RESTORE_PATH = "/api/v1/protection/versions/restore";

/** One source's availability verdict (api.VersionSourceView). An absent
 * reason word stays verbatim — the UI never translates wire words into
 * invented copy. */
export interface VersionSource {
  source: string;
  available: boolean;
  reason?: string;
}

/** One aggregated version entry (api.ObjectVersionView). taskUid/taskName/
 * snapshotId arrive only for backup-sourced versions; time stays absent
 * when the backend never reported one. */
export interface ObjectVersion {
  source: string;
  name: string;
  time?: string;
  itemType: string;
  size: number;
  accessibility: string;
  taskUid?: string;
  taskName?: string;
  snapshotId?: string;
}

/** One disclosed non-entry (api.VersionNoteView): a ledger point that
 * could not prove the object's membership. */
export interface VersionNote {
  ref: string;
  reason: string;
}

/** One object's aggregated history (api.ObjectVersionsView). */
export interface ObjectVersionsView {
  rootId: string;
  rel: string;
  path: string;
  spaceUid: string;
  sources: VersionSource[];
  versions: ObjectVersion[];
  notes: VersionNote[];
  truncated: boolean;
}

/** The restore request (api.ObjectRestorePlan). */
export interface ObjectRestorePlan {
  source: string;
  rootId: string;
  rel: string;
  pointUid?: string;
  snapshotName?: string;
  targetMode: string;
  targetRootId?: string;
  targetRel?: string;
  overwrite?: boolean;
}

/** The submit-handle operation-row projection (api.BackupOperationView —
 * both restore kinds land in this shape; the READ face's OperationView
 * with progress/timestamps belongs to api/operations.ts alone). */
export interface OperationRow {
  uid: string;
  kind: string;
  target: string;
  state: string;
  danger: string;
  confirm: string;
  errorMessage?: string;
  result?: unknown;
}

/** backup leg preview: api.RestorePreviewView (source/target/coverage/
 * dependency, verbatim wire tags). */
export interface BackupRestorePreview {
  taskUid: string;
  taskName: string;
  pointUid: string;
  snapshotId: string;
  capturedAt: string;
  source: string;
  repository: string;
  target: string;
  coverage: { relativePath: string; type: string; size: number }[];
  coverageDigest: string;
  include?: string[];
  planKey: string;
}

/** snapshot leg preview: api.SnapshotRestorePreviewView (occupied is the
 * conflict set for plain restores, the confirmation scope when
 * overwrite). */
export interface SnapshotRestorePreview {
  spaceUid: string;
  snapshotName: string;
  snapshotCreatedAt?: string;
  target: string;
  overwrite: boolean;
  coverage: { relativePath: string; type: string; size: number }[];
  coverageDigest: string;
  occupied: { relPath: string; size: number }[];
  scopeDigest: string;
  planKey: string;
}

/** api.ObjectRestorePreviewView — exactly one source leg is present. */
export interface ObjectRestorePreviewView {
  source: string;
  original: boolean;
  backup?: BackupRestorePreview;
  snapshot?: SnapshotRestorePreview;
}

/** api.ObjectRestoreSubmitView — the operation handle plus the frozen
 * decision's display. */
export interface ObjectRestoreSubmitView {
  operation: OperationRow;
  preview: ObjectRestorePreviewView;
}

/** GET /api/v1/protection/versions/sources — the entry gate: the caller
 * hides the whole entry when no source is available (§6.3 没有历史提供
 * 者时不显示虚构历史); the server answers 200 either way. */
export function listVersionSources(): Promise<{ sources: VersionSource[] }> {
  return request<{ sources: VersionSource[] }>(VERSIONS_SOURCES_PATH);
}

/** GET /api/v1/protection/versions/object — one object's versions across
 * both sources. rel is percent-encoded verbatim (query parameter). */
export function listObjectVersions(
  rootId: string,
  rel: string,
): Promise<ObjectVersionsView> {
  const q = new URLSearchParams({ rootId, rel });
  return request<ObjectVersionsView>(`${VERSIONS_OBJECT_PATH}?${q}`);
}

/** POST /api/v1/protection/versions/restore/preview — pure derivation
 * (no operation, no idempotency key). */
export function previewObjectRestore(
  plan: ObjectRestorePlan,
): Promise<ObjectRestorePreviewView> {
  return request<ObjectRestorePreviewView>(VERSIONS_RESTORE_PREVIEW_PATH, {
    method: "POST",
    jsonBody: plan,
  });
}

/** POST /api/v1/protection/versions/restore — the WRITE. A fresh
 * Idempotency-Key is minted per call (client.ts); replay legs pin their
 * own key. The 202 carries the operation handle, never a completion. */
export function submitObjectRestore(
  plan: ObjectRestorePlan,
): Promise<ObjectRestoreSubmitView> {
  return request<ObjectRestoreSubmitView>(VERSIONS_RESTORE_PATH, {
    method: "POST",
    jsonBody: plan,
  });
}
