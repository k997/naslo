/*
 * Protection overview client (naslo-dpt.3). The wire contract is pinned
 * field-for-field against internal/api/protection_overview.go — that Go
 * file is the single source of truth; if either side drifts the wire-pin
 * tests (protection.test.ts) go red by construction.
 *
 * Route (protection_overview.go Handler):
 *
 *   GET /api/v1/protection/overview            → ProtectionOverviewView (global)
 *   GET /api/v1/protection/overview?spaceUid&path → ProtectionOverviewView (folder)
 *
 * Vocabulary (domain, verbatim on the wire — the client never normalizes):
 *   scope:               "global" | "folder"
 *   partition:           "snapshot" | "backup" | "sync" | "versionHistory"
 *   partition absence reasons (rendered verbatim):
 *     SNAPSHOT_ENGINE_NOT_WIRED / SNAPSHOT_PROBE_FAILED /
 *     BACKEND_NO_SNAPSHOT_SUPPORT / engine words verbatim /
 *     NO_BACKUP_TASKS / NO_BACKUP_HISTORY / NO_BACKUP_COVERAGE /
 *     SYNC_SURFACE_NOT_WIRED / NO_SYNC_JOBS / NO_SYNC_COVERAGE
 *
 * Honesty defaults (protection_overview.go header): every partition's
 * absence carries its typed reason verbatim — the aggregate never claims
 * "all is well" (architecture.md §8.1); lastActivity stays absent when a
 * task never ran (no zero-value fabrication); folder addressing requires
 * BOTH spaceUid and path (one-sided = 422 SCHEMA_INVALID, surfaced
 * verbatim). The folder answer is the aggregate filtered by the folder —
 * the client invents no backend fact.
 *
 * Pure read: GET only, no request body, no idempotency key (nothing to
 * replay).
 */
import { request } from "./client.ts";

export const PROTECTION_OVERVIEW_PATH = "/api/v1/protection/overview";
/** naslo-y6b1: task manual run (internal/api/backup.go Handler). */
export const BACKUP_TASK_RUN_PATH = "/api/v1/backup/tasks/{taskUid}/run";
/** naslo-y7nqz: task orphan-snapshot read face (internal/api/backup.go
 * Handler) — the task-detail orphan segment. */
export const BACKUP_TASK_ORPHANS_PATH = "/api/v1/backup/tasks/{taskUid}/orphans";

/** One accepted manual-run Operation row (202 projection of
 * api.BackupOperationView). Acceptance is never completion — the row's own
 * state is the truth. */
export interface BackupOperationAccepted {
  uid: string;
  kind: string;
  target: string;
  state: string;
  danger: string;
  confirm: string;
  errorMessage?: string;
  result?: string;
}

/** One partition's availability verdict
 * (api.ProtectionPartitionView). An absent reason word stays verbatim. */
export interface ProtectionPartition {
  partition: string;
  available: boolean;
  reason?: string;
}

/** One backup task's overview fact (api.BackupTaskFactView).
 * lastActivity stays absent when the task never ran. */
export interface BackupTaskFact {
  uid: string;
  name: string;
  source: string;
  enabled: boolean;
  lastActivity?: string;
}

/** One sync job's overview fact (api.SyncJobFactView). Empty scope =
 * space root (covers everything); activeRunState absent = no run in
 * flight; deleteAuthorized is always present (false included). */
export interface SyncJobFact {
  uid: string;
  direction: string;
  mode?: string;
  sourceSpaceUid: string;
  sourceScope?: string;
  destSpaceUid: string;
  destScope?: string;
  activeRunState?: string;
  openConflicts: number;
  deleteAuthorized: boolean;
}

/** backup partition answer (api.BackupOverviewView). */
export interface BackupOverview {
  status: ProtectionPartition;
  lastActivity?: string;
  tasks: BackupTaskFact[];
}

/** sync partition answer (api.SyncOverviewView). */
export interface SyncOverview {
  status: ProtectionPartition;
  jobs: SyncJobFact[];
}

/** version history partition answer (api.VersionsOverviewView): the
 * dpt.2 per-source gate verbatim (VersionSource from versions.ts). */
export interface VersionsOverview {
  status: ProtectionPartition;
  sources: import("./versions.ts").VersionSource[];
}

/** The four-partition aggregate (api.ProtectionOverviewView). scope
 * echoes the question; spaceUid/path echo folder addressing (path is the
 * canonicalized form). */
export interface ProtectionOverviewView {
  scope: string;
  spaceUid?: string;
  path?: string;
  snapshot: ProtectionPartition;
  backup: BackupOverview;
  sync: SyncOverview;
  versionHistory: VersionsOverview;
}

/** Folder addressing (Shared Folder detail): BOTH fields are required —
 * the server refuses one-sided addressing, so the shape makes the
 * complete question the only one the client can ask. */
export interface FolderAddress {
  spaceUid: string;
  path: string;
}

/** GET /api/v1/protection/overview — the four-partition aggregate.
 * Without an address this is the global question; with one, the folder
 * question (backup/sync carry only tasks associated with the folder).
 * All-absent is a 200 answer with verbatim reasons (hiding entries is
 * the client's move, not the server's). */
export function protectionOverview(
  folder?: FolderAddress,
): Promise<ProtectionOverviewView> {
  if (folder === undefined) {
    return request<ProtectionOverviewView>(PROTECTION_OVERVIEW_PATH);
  }
  const q = new URLSearchParams({
    spaceUid: folder.spaceUid,
    path: folder.path,
  });
  return request<ProtectionOverviewView>(
    `${PROTECTION_OVERVIEW_PATH}?${q}`,
  );
}


/** POST /api/v1/backup/tasks/{taskUid}/run — manual Run Now (admin role
 * gate; Idempotency-Key required). 202 + the accepted Operation row: the
 * same Protection/Restic run chain the schedule uses; the manual run
 * changes no Schedule/Retention/Snapshot configuration and creates no
 * repository. */
export async function runBackupTask(
  taskUid: string,
  opts: { idempotencyKey?: string } = {},
): Promise<BackupOperationAccepted> {
  return request<BackupOperationAccepted>(
    BACKUP_TASK_RUN_PATH.replace("{taskUid}", encodeURIComponent(taskUid)),
    {
      method: "POST",
      ...(opts.idempotencyKey !== undefined ? { idempotencyKey: opts.idempotencyKey } : {}),
    },
  );
}

/** One orphan-snapshot registration row (api.BackupOrphanView — the wire
 * contract pinned field-for-field against internal/api/backup.go). state
 * is OPEN|RECLAIMED|PROVEN_ABSENT verbatim (ANCHORED rows are the ledger
 * mirror and never appear here); note stays absent until the row is
 * settled; slot absent = manual run. */
export interface BackupOrphanRow {
  uid: string;
  snapshotId: string;
  slot?: string;
  runKey: string;
  discoveredAt: string;
  state: string;
  note?: string;
}

/** One task's orphan segment (api backupOrphansResponse). openCount counts
 * OPEN rows only — the live-leak figure; orphans carries the settled
 * audit history too (oldest discovery first). */
export interface BackupOrphansView {
  taskUid: string;
  orphans: BackupOrphanRow[];
  openCount: number;
}

/** GET /api/v1/backup/tasks/{taskUid}/orphans — the task's orphan segment.
 * The read gate is the task recovery points' OWN chain (same gate, same
 * authorizer); an unauthorized subject and an unknown task get the SAME
 * honest empty answer (200 + orphans: [] + openCount: 0 — the naslo-xdp3
 * ruling verbatim), so a 200 here never claims the task exists. Orphans
 * are NOT recovery points: they never appear in a points list, and this
 * segment is the only face that shows them. */
export function listBackupOrphans(taskUid: string): Promise<BackupOrphansView> {
  return request<BackupOrphansView>(
    BACKUP_TASK_ORPHANS_PATH.replace("{taskUid}", encodeURIComponent(taskUid)),
  );
}
