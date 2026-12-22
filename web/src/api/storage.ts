/*
 * Storage observation-plane client (naslo-53j.4). The wire contract is
 * pinned field-for-field against internal/api/storage.go (naslo-axg) —
 * that Go file is the single source of truth; if either side drifts the
 * wire-pin tests (storage.test.ts) go red by construction.
 *
 * Routes (storage.go Handler):
 *
 *   GET  /api/v1/storage/spaces          → {spaces: StorageSpaceView[]}
 *   GET  /api/v1/storage/spaces/{uid}    → StorageSpaceDetailView
 *   POST /api/v1/storage/spaces/{uid}/baseline  (If-Match: entityVersion)
 *                                        → {uid}
 *   GET  /api/v1/storage/disks           → {scan, disks}
 *   GET  /api/v1/storage/disks/{device}  → StorageDiskView
 *
 * Vocabulary (domain, verbatim on the wire — the client never normalizes):
 *   management:    "External" | "Managed"        (§3.2 管理轴)
 *   availability:  "Available" | "Unavailable" | "Unknown"
 *                  (Unknown = observation missing, NOT unhealthy)
 *   drift: server-computed (SpaceDrift = Managed && confirmed != observed;
 *          External spaces NEVER drift, §4.2) — rendered as a fact.
 *
 * Honesty defaults (storage.go header, naslo-axg): the domain observation
 * vector has NO model/temperature/SMART fields — the views omit them and
 * this client does not invent placeholders. Disk "purpose" arrives as the
 * scan's judgement + reasons (typed evidence, rendered verbatim).
 *
 * §4.3 baseline acceptance: confirmBaseline(uid, entityVersion) sends the
 * caller's read version as If-Match. Missing/non-integer → 428; a stale
 * version → 409 RESOURCE_VERSION_CONFLICT carrying the CURRENT version
 * (classifyVersionConflict) — the caller re-reads and re-decides based on
 * B, never blind-retries.
 */
import { request } from "./managerPlane.ts";

export const STORAGE_SPACES_PATH = "/api/v1/storage/spaces";
export const STORAGE_BASELINE_PATH = "/api/v1/storage/spaces/{uid}/baseline";
export const STORAGE_DISKS_PATH = "/api/v1/storage/disks";

/** One storage_spaces row (field-for-field with api.StorageSpaceView,
 * storage.go:74-85). */
export interface StorageSpace {
  uid: string;
  name: string;
  management: string;
  availability: string;
  confirmedRevision: number;
  observedRevision: number;
  entityVersion: number;
  drift: boolean;
  createdAt: string;
  updatedAt: string;
}

/** One space_bindings row (api.StorageSpaceBindingView, storage.go:91-100).
 * Strong identity fields (fsUuid/wwn/serial) are omitempty server-side —
 * absent fields stay absent ("未记录不参与身份比对"); path is a location,
 * never identity (§3.2). */
export interface StorageSpaceBinding {
  uid: string;
  spaceUid: string;
  provider: string;
  fsUuid?: string;
  wwn?: string;
  serial?: string;
  path?: string;
  createdAt: string;
}

/** Space detail = list row + backend binding (api.StorageSpaceDetailView).
 * An External space has no binding row: binding is null — rendered as the
 * honest fact it is, never fabricated. */
export interface StorageSpaceDetail extends StorageSpace {
  binding: StorageSpaceBinding | null;
}

/** One settled device scan (api.StorageScanView, storage.go:114-123).
 * coverage: COMPLETE/PARTIAL/FAILED; fresh is the domain's latestFresh
 * verdict. sourceErrs is a GAP list (PARTIAL/FAILED), not an empty set. */
export interface StorageScan {
  scanId: string;
  bootId: string;
  coverage: string;
  fresh: boolean;
  startedAt: string;
  collectedAt: string;
  committedAt: string;
  sourceErrs?: string[];
}

/** One judged candidate disk (api.StorageDiskView, storage.go:130-144).
 * majorMinor is the boot-generation identity key (device names are
 * aliases, §3.2); ioErrCount === undefined means the count is absent or
 * unreadable (Unknown — never zero, never health). */
export interface StorageDisk {
  majorMinor: string;
  name: string;
  deviceType: string;
  sizeBytes: number;
  readOnly?: boolean;
  fstype?: string;
  uuid?: string;
  label?: string;
  wwn?: string;
  serial?: string;
  /** Device-classification presentation facts (2026-10-21 device-class
   * adjudication): classification rides SEPARATELY from `judgement` and
   * never constitutes a destructive refusal. transport is the sysfs
   * evidence word (sata/sas/nvme/nvme-fabric/virtio/usb/iscsi/mmc; none =
   * virtual block device; unknown = unclassifiable); deviceClass projects
   * it (standard/advanced/unknown); sharedAccess=true marks devices that
   * may be reachable by multiple hosts (iscsi/nvme-fabric) — admission
   * requires the operator's ownership confirmation. */
  transport?: string;
  deviceClass?: string;
  sharedAccess?: boolean;
  ioErrCount?: number;
  judgement: string;
  reasons: string[];
}

export interface StorageSpacesResponse {
  spaces: StorageSpace[];
}

export interface StorageDisksResponse {
  scan: StorageScan | null;
  disks: StorageDisk[];
}

/** GET /api/v1/storage/spaces — every space; nil list arrives as []. */
export function listSpaces(): Promise<StorageSpacesResponse> {
  return request<StorageSpacesResponse>(STORAGE_SPACES_PATH);
}

/** GET /api/v1/storage/spaces/{uid} — one space + binding (or null). */
export function getSpace(uid: string): Promise<StorageSpaceDetail> {
  return request<StorageSpaceDetail>(`${STORAGE_SPACES_PATH}/${encodeURIComponent(uid)}`);
}

/** POST /api/v1/storage/spaces/{uid}/baseline — §4.3 "accept B = update
 * the baseline only". `entityVersion` is the caller's read version, sent
 * VERBATIM as If-Match (upload-commit precedent). Resolves with {uid};
 * the post-write truth comes from re-reading GET spaces/{uid}. */
export function confirmBaseline(
  uid: string,
  entityVersion: number,
): Promise<{ uid: string }> {
  return request<{ uid: string }>(
    STORAGE_BASELINE_PATH.replace("{uid}", encodeURIComponent(uid)),
    { method: "POST", ifMatch: String(entityVersion) },
  );
}

/** GET /api/v1/storage/disks — this boot generation's latest settled scan.
 * scan is null when no scan has settled this boot (never last boot's
 * rows); disks is [] then. */
export function listDisks(): Promise<StorageDisksResponse> {
  return request<StorageDisksResponse>(STORAGE_DISKS_PATH);
}

/** GET /api/v1/storage/disks/{device} — {device} is major:minor (e.g.
 * "8:0"), never a device name (§3.2 identity discipline). */
export function getDisk(device: string): Promise<StorageDisk> {
  return request<StorageDisk>(`${STORAGE_DISKS_PATH}/${encodeURIComponent(device)}`);
}
