/*
 * Typed calls over the storage-space plan/create faces
 * (internal/api/storage_spaces.go). Moved here from api/setup.ts
 * (naslo-appg): the wizard quick-create step and the settings storage
 * page drive the same three endpoints, so the wire contract lives in one
 * module both consume — no setup-scoped duplicate faces. This module
 * composes request paths and DTOs — the HTTP wire shape (headers,
 * envelope, CSRF) stays exclusively in client.ts.
 *
 * Wire facts pinned against internal/api/storage_spaces.go (that Go file
 * is the single source of truth; the wire-pin tests in
 * storageSpaces.test.ts go red by construction if either side drifts):
 *
 *   POST /api/v1/storage/spaces/plan          {goal} from the frozen
 *                                             domain vocabulary
 *                                             (create_goals.go); the plan
 *                                             is a pure read — it never
 *                                             authorizes
 *   POST /api/v1/storage/spaces/create-disk   synchronous single-disk
 *                                             creation (gate → format →
 *                                             space+binding → mount)
 *   POST /api/v1/storage/spaces/create-redundant
 *                                             synchronous redundant
 *                                             creation (member gates →
 *                                             aggregate → audit → mount)
 *
 * Guard facts: plan accepts any live session (a bootstrap-issued wizard
 * session qualifies); both create endpoints are admin-only. The assembly
 * CSRF gate covers both unsafe methods — no new authorization surface on
 * the client.
 */
import { request } from "./managerPlane.ts";

/** POST /api/v1/storage/spaces/plan (storage_spaces.go handlePlan). */
export const STORAGE_SPACES_PLAN_PATH = "/api/v1/storage/spaces/plan";
/** POST /api/v1/storage/spaces/create-disk (storage_spaces.go
 * handleCreateDisk). */
export const STORAGE_SPACES_CREATE_DISK_PATH = "/api/v1/storage/spaces/create-disk";
/** POST /api/v1/storage/spaces/create-redundant (storage_spaces.go
 * handleCreateRedundantSpace). */
export const STORAGE_SPACES_CREATE_REDUNDANT_PATH = "/api/v1/storage/spaces/create-redundant";

/** The creation goals the product UI offers for the disk-family flows
 * (naslo-q2qs, widened by naslo-5v2r): the frozen domain vocabulary
 * (internal/domain/storage/create_goals.go) narrowed to the goals whose
 * plan options this UI can actually put on screen and drive. Per-disk
 * SINGLE_DISK_HOST_FS options go through create-disk. Supported mdadm,
 * LVM, Btrfs, and ZFS plans carry their backend/layout/member facts and go
 * through create-redundant — DUAL_DISK_PROTECTION included (RAID6 and
 * ZFS_RAIDZ2 are both creatable layouts; the ZFS pool leg shipped
 * naslo-bene, the UI vocabulary opened naslo-yoj9). mergerfs aggregates
 * existing directories (no member disks): its option carries no member
 * facts and drives the branch-directory form of create-redundant.
 * EXISTING_DIRECTORY stays in the vocabulary as the goal whose action
 * surface is NOT the plan leg: the fslocal import chain is not assembled,
 * so the plan face honestly signs GOAL_NO_DIRECTORY_IMPORT for it — the
 * wizard drives the registration directly through the Core root registry
 * (POST /api/v1/roots, naslo-zifo5; the settings storage view's
 * 登记已有目录 panel is the same face) instead of a plan option.
 * REMOTE_MOUNT stays excluded (its own flow is not offered anywhere
 * yet). */
export const STORAGE_SPACE_GOALS = [
  "SINGLE_DISK",
  "CAPACITY_FIRST",
  "SINGLE_DISK_PROTECTION",
  "DUAL_DISK_PROTECTION",
  "EXISTING_DIRECTORY",
] as const;

export type StorageSpaceGoal = (typeof STORAGE_SPACE_GOALS)[number];

/** One creation option (storage_spaces.go StorageOptionView, the api-layer
 * projection of domain CreationOption plus observed stable device refs).
 * omitempty fields stay absent when the observation has no fact. */
export interface StoragePlanOption {
  kind: string;
  deviceMajorMinor?: string;
  deviceName?: string;
  deviceRef?: string;
  expectedWwn?: string;
  expectedSerial?: string;
  expectedSizeBytes?: number;
  capacityBytes?: number;
  fileSystem?: string;
  risks?: string[];
  backend?: string;
  layout?: string;
  usableBytes?: number;
  minimumMembers?: number;
  memberMajorMinors?: string[];
  memberNames?: string[];
  memberDeviceRefs?: string[];
  memberExpectedWwns?: string[];
  memberExpectedSerials?: string[];
  memberExpectedSizeBytes?: number[];
}

/** Layouts whose create request shape this UI knows how to issue. This is
 * a client request vocabulary, NOT a capability claim: which layouts a
 * plan actually offers is decided by the server's plan face (naslo-98hg
 * — the backend probes the real command-class/format-action registration,
 * so options for missing tools never reach this UI). The member-disk
 * layouts (mdadm/LVM/Btrfs/ZFS) go through redundantCreateBodyForPlan
 * with plan-pinned member evidence; ZFS pool layouts are the native
 * pool leg (naslo-bene execution chain, UI opened naslo-yoj9 — the pool
 * IS the filesystem, no fsType rides the request); MERGERFS_AGGREGATE is
 * branch-directory based (mergerfsCreateBodyForPlan — no member facts,
 * the operator-typed branch paths are the aggregate, naslo-bene chain).
 * The tokens are pinned field-for-field against the frozen wire
 * vocabulary (docs/api/openapi.yaml create-redundant layout enum
 * wording; the pin test goes red if either side drifts). */
export const STORAGE_REDUNDANT_CREATE_LAYOUTS = [
  "MDADM_RAID0",
  "MDADM_RAID1",
  "MDADM_RAID5",
  "MDADM_RAID6",
  "MDADM_RAID10",
  "LVM_LINEAR",
  "BTRFS_RAID1",
  "BTRFS_SINGLE",
  "ZFS_SINGLE",
  "ZFS_MIRROR",
  "ZFS_RAIDZ2",
  "MERGERFS_AGGREGATE",
] as const;

export type StorageRedundantLayout = (typeof STORAGE_REDUNDANT_CREATE_LAYOUTS)[number];

const REDUNDANT_BACKENDS_BY_LAYOUT: Readonly<Record<StorageRedundantLayout, string>> = {
  MDADM_RAID0: "mdadm",
  MDADM_RAID1: "mdadm",
  MDADM_RAID5: "mdadm",
  MDADM_RAID6: "mdadm",
  MDADM_RAID10: "mdadm",
  LVM_LINEAR: "lvm",
  BTRFS_RAID1: "btrfs",
  BTRFS_SINGLE: "btrfs",
  ZFS_SINGLE: "zfs",
  ZFS_MIRROR: "zfs",
  ZFS_RAIDZ2: "zfs",
  MERGERFS_AGGREGATE: "mergerfs",
};

export type CreatableRedundantStorageOption = StoragePlanOption & {
  backend: "mdadm" | "lvm" | "btrfs" | "zfs";
  layout: StorageRedundantLayout;
  minimumMembers: number;
  memberMajorMinors: string[];
  memberDeviceRefs: string[];
  memberExpectedSizeBytes: number[];
};

/** Why a member count cannot form this layout using the minimum carried by
 * the plan plus RAID10's even-count rule. null = acceptable. */
export type RedundantSelectionDefect = "MEMBERS_BELOW_MINIMUM" | "MEMBERS_NOT_EVEN";

/** The member-count check for a plan option: missing minimum evidence fails
 * closed, and MDADM_RAID10 also requires an even member count. */
export function redundantSelectionDefect(
  layout: string,
  memberCount: number,
  minimumMembers?: number,
): RedundantSelectionDefect | null {
  if (!Number.isSafeInteger(memberCount) || !Number.isSafeInteger(minimumMembers) ||
    minimumMembers === undefined || minimumMembers < 1 || memberCount < minimumMembers) {
    return "MEMBERS_BELOW_MINIMUM";
  }
  if (layout === "MDADM_RAID10" && memberCount % 2 !== 0) return "MEMBERS_NOT_EVEN";
  return null;
}

/** True only when the plan contains enough facts for a known create effect.
 * Incomplete or future plan kinds remain read-only instead of guessing.
 * MERGERFS_AGGREGATE options never pass here: their aggregate is the
 * operator-typed branch set, not plan-pinned member disks — see
 * isCreatableMergerfsOption. */
export function isCreatableRedundantOption(
  option: StoragePlanOption,
): option is CreatableRedundantStorageOption {
  const layout = option.layout;
  if (layout === undefined || !STORAGE_REDUNDANT_CREATE_LAYOUTS.includes(
    layout as StorageRedundantLayout,
  )) return false;
  const typedLayout = layout as StorageRedundantLayout;
  const minimumMembers = option.minimumMembers;
  if (!Number.isSafeInteger(minimumMembers) || minimumMembers === undefined || minimumMembers < 1) {
    return false;
  }
  const majors = option.memberMajorMinors;
  const refs = option.memberDeviceRefs;
  const sizes = option.memberExpectedSizeBytes;
  return option.backend === REDUNDANT_BACKENDS_BY_LAYOUT[typedLayout] &&
    majors !== undefined && majors.length > 0 &&
    refs !== undefined && refs.length === majors.length &&
    sizes !== undefined && sizes.length === majors.length &&
    sizes.every((size) => Number.isSafeInteger(size) && size > 0) &&
    (option.memberExpectedWwns === undefined || option.memberExpectedWwns.length === majors.length) &&
    (option.memberExpectedSerials === undefined || option.memberExpectedSerials.length === majors.length) &&
    majors.every((major) => /^\d+:\d+$/.test(major)) &&
    refs.every((ref) => isStableStorageDeviceRef(ref));
}

/** A creatable mergerfs plan option: the aggregate layout on the mergerfs
 * backend with the branch-count minimum the server pinned (the plan leg
 * carries no member facts for mergerfs — it formats nothing and consumes
 * no disks; the branch directories the operator types ARE the members). */
export type CreatableMergerfsStorageOption = StoragePlanOption & {
  backend: "mergerfs";
  layout: "MERGERFS_AGGREGATE";
  minimumMembers: number;
};

/** Whether the option is a mergerfs aggregate this UI can drive (branch
 * form). Any other shape stays read-only — never guessed. */
export function isCreatableMergerfsOption(
  option: StoragePlanOption,
): option is CreatableMergerfsStorageOption {
  return option.layout === "MERGERFS_AGGREGATE" && option.backend === "mergerfs" &&
    Number.isSafeInteger(option.minimumMembers) && option.minimumMembers !== undefined &&
    option.minimumMembers >= 1;
}

/** Signed defect tokens for one branch-directory line (client mirror of the
 * domain's branch word form, normalizeMergerfsBranches — the server
 * re-checks every branch anyway; these tokens only keep an unsendable
 * shape off the wire). */
export type MergerfsBranchDefect =
  | "BRANCH_EMPTY"
  | "BRANCH_NOT_ABSOLUTE"
  | "BRANCH_NOT_NORMALIZED"
  | "BRANCH_BAD_CHAR";

/** One branch line's word-shape check: absolute, normalized (no trailing
 * slash, no dot-dot, not "/"), charset exactly [A-Za-z0-9/_-.] (colon is
 * the branch-table separator on the wire; whitespace is hostile in the
 * fstab/mountinfo ecosystem). null = the word form is sendable. */
export function mergerfsBranchDefect(raw: string): MergerfsBranchDefect | null {
  const branch = raw.trim();
  if (branch === "") return "BRANCH_EMPTY";
  if (!branch.startsWith("/")) return "BRANCH_NOT_ABSOLUTE";
  // Client mirror of the domain's Clean-then-compare rule: the normalized
  // word form never carries a trailing slash, a dot segment, or a doubled
  // slash.
  const segs = branch.split("/").slice(1);
  const normalized = segs.length > 0 && segs.every((s) => s !== "" && s !== "." && s !== "..");
  if (!normalized) return "BRANCH_NOT_NORMALIZED";
  // The domain charset is exactly [A-Za-z0-9/_-.] (whitespace and the
  // colon separator are hostile/outside — normalizeMergerfsBranches loop).
  if (!/^[A-Za-z0-9/_.-]+$/.test(branch)) return "BRANCH_BAD_CHAR";
  return null;
}

/** The branch-set check for the whole input: every line sendable, no
 * duplicate (a directory cannot enter an aggregate twice — word-form
 * level deterministic violation), and at least the plan-pinned minimum
 * (the domain interprets the layout minimum as the branch count).
 * null = the branch set is submittable. */
export function mergerfsBranchesDefect(
  branches: ReadonlyArray<string>,
  minimumBranches: number,
): MergerfsBranchDefect | "BRANCH_DUPLICATE" | "BRANCHES_BELOW_MINIMUM" | null {
  const seen = new Set<string>();
  for (const raw of branches) {
    const defect = mergerfsBranchDefect(raw);
    if (defect !== null) return defect;
    const branch = raw.trim();
    if (seen.has(branch)) return "BRANCH_DUPLICATE";
    seen.add(branch);
  }
  if (branches.length < minimumBranches) return "BRANCHES_BELOW_MINIMUM";
  return null;
}

/** Build the mergerfs create request from a signed plan option and the
 * operator-typed branch directories. The aggregate HAS no member disks
 * and formats nothing: members/fsType/mountOptions never ride the body
 * (each is a word-form refusal server-side — never silently dropped).
 * Branch word shape and the minimum are refused here, before any wire
 * verb. */
export function mergerfsCreateBodyForPlan(
  option: StoragePlanOption,
  name: string,
  branches: ReadonlyArray<string>,
): StorageCreateRedundantSpaceBody {
  const nameDefect = spaceNameDefect(name);
  if (nameDefect !== null) {
    throw new Error(
      `space name rejected (${nameDefect}): the derived mount point must stay inside /srv/spaces`,
    );
  }
  if (!isCreatableMergerfsOption(option)) {
    throw new Error("storage plan does not carry a supported mergerfs aggregate option");
  }
  const defect = mergerfsBranchesDefect(branches, option.minimumMembers);
  if (defect !== null) {
    throw new Error(`mergerfs branch set rejected (${defect})`);
  }
  return {
    name,
    layout: "MERGERFS_AGGREGATE",
    branches: branches.map((branch) => branch.trim()),
    mountPoint: `/srv/spaces/${name}`,
  };
}

/** Whether the UI has a matching create endpoint for this plan option. */
export function isCreatableStorageOption(option: StoragePlanOption): boolean {
  if (option.kind === "SINGLE_DISK_HOST_FS") {
    return option.deviceMajorMinor !== undefined && /^\d+:\d+$/.test(option.deviceMajorMinor) &&
      isStableStorageDeviceRef(option.deviceRef) && option.expectedSizeBytes !== undefined &&
      Number.isSafeInteger(option.expectedSizeBytes) && option.expectedSizeBytes > 0;
  }
  return isCreatableRedundantOption(option) || isCreatableMergerfsOption(option);
}

function isStableStorageDeviceRef(ref: string | undefined): ref is string {
  return ref !== undefined && (ref.startsWith("/dev/disk/by-id/") ||
    ref.startsWith("/dev/disk/by-path/")) && ref.length <= 4096 &&
    !/[ \t\r\n\0]/.test(ref);
}

/** One goal plan (storage_spaces.go StoragePlanView). options is [] (never
 * null); unsupportedReason is the domain's signed refusal token for a goal
 * this deployment does not support — rendered verbatim, never mapped. */
export interface StoragePlan {
  goal: string;
  coverage: string;
  options: StoragePlanOption[];
  unsupportedReason?: string;
}

/** POST /api/v1/storage/spaces/create-disk request body
 * (storage_spaces.go StorageCreateDiskRequest, field-for-field). The
 * identity expectations (expectedWwn/expectedSerial/expectedSizeBytes)
 * come from the plan presentation moment — the executor re-checks them
 * against the freshest observation; fields the plan did not carry stay
 * omitted (omitempty) and the gate closes identity on major:minor + blank
 * assumption. deviceRef is the stable device reference (absolute path);
 * deviceMajorMinor is the boot-generation kernel identity from the plan. */
export interface StorageCreateDiskBody {
  name: string;
  deviceMajorMinor: string;
  deviceRef: string;
  expectedWwn?: string;
  expectedSerial?: string;
  expectedSizeBytes?: number;
  mountPoint: string;
  fsType: string;
  mountOptions?: string;
  /** Advanced-admission authorization (2026-10-21 device-class
   * adjudication): required when the target is an advanced-class device
   * (usb et al.); absent → typed 428 zero effect. */
  advancedStorage?: boolean;
  /** Shared-ownership confirmation: required when the target may be
   * reachable by multiple hosts (iscsi/nvme-fabric). */
  sharedOwnershipConfirmed?: boolean;
}

/** POST /api/v1/storage/spaces/create-redundant body. Member identity is
 * taken from the plan's major:minor and observed stable by-id/by-path pairs;
 * the server re-resolves and rechecks each member against its latest scan.
 * Member-disk layouts (mdadm/LVM/Btrfs/ZFS) carry members; the mergerfs
 * aggregate carries branches instead (operator-typed existing directory
 * paths — members/fsType/mountOptions are word-form refusals for that
 * layout, so the client never sends them). */
export interface StorageCreateRedundantSpaceBody {
  name: string;
  layout: StorageRedundantLayout;
  members?: {
    deviceMajorMinor: string;
    deviceRef: string;
    expectedWwn?: string;
    expectedSerial?: string;
    expectedSizeBytes: number;
  }[];
  /** Existing directory branches (MERGERFS_AGGREGATE only). */
  branches?: string[];
  mountPoint: string;
  /** Required for mdadm/LVM block layouts; absent for native Btrfs and
   * ZFS pools (the pool is the filesystem — fsType is a word-form refusal). */
  fsType?: string;
  mountOptions?: string;
  /** Advanced-admission authorization for the member set (advanced-class
   * devices); absent when required → typed 428 zero effect. Mergerfs
   * branches consume neither flag. */
  advancedStorage?: boolean;
  /** Shared-ownership confirmation for shared-access members (iscsi/
   * nvme-fabric). */
  sharedOwnershipConfirmed?: boolean;
}

/** Space-name word shape for the product create faces (naslo-ar8u). The
 * create UI derives `mountPoint = /srv/spaces/${name}` (redundantCreateBodyForPlan
 * below and the settings storage view), so a name carrying a path separator
 * or a dot-dot segment would derive a mount point OUTSIDE /srv/spaces. The
 * backend domain face enforces the same word shape (validSpaceName via
 * SpaceSpec.validate, internal/domain/storage/storage_spaces.go: non-empty,
 * at most 127 bytes, never "."/"..", no leading "-", charset
 * [A-Za-z0-9._+-]) — a traversal-shaped name is refused on both faces.
 * This client shape is therefore the PRODUCT create chain's own early
 * admission rule, same spirit as the provider-plane
 * validLVMName (internal/providers/lvm/commands_effect.go), rendered
 * before the round trip: non-empty, at most SPACE_NAME_MAX_BYTES bytes,
 * never "."/"..", no leading "-"
 * (option-shaped), charset [A-Za-z0-9._+-] — which excludes "/", any
 * whitespace, control characters and non-ASCII, so no traversal segment
 * can ever be derived. The tokens are signed refusal facts: rendered
 * verbatim in the UI, never mapped to friendlier copy. */
export const SPACE_NAME_MAX_BYTES = 127;

export type SpaceNameDefect =
  | "NAME_EMPTY"
  | "NAME_TOO_LONG"
  | "NAME_DOT"
  | "NAME_LEADING_DASH"
  | "NAME_BAD_CHAR";

const SAFE_NAME_CHARS = /^[A-Za-z0-9._+-]+$/;

/** null = the name is safe to derive a /srv/spaces mount point from. */
export function spaceNameDefect(name: string): SpaceNameDefect | null {
  if (name === "") return "NAME_EMPTY";
  if (name === "." || name === "..") return "NAME_DOT";
  if (name.startsWith("-")) return "NAME_LEADING_DASH";
  // The charset is pure ASCII, so past this gate string length IS the
  // byte length (the LVM bound is byte-based).
  if (!SAFE_NAME_CHARS.test(name)) return "NAME_BAD_CHAR";
  if (name.length > SPACE_NAME_MAX_BYTES) return "NAME_TOO_LONG";
  return null;
}

/** Build the exact redundant-create request from a signed plan option.
 * Unsupported/incomplete options are rejected locally and never acquire a
 * guessed layout or member list. `selectedMajorMinors` (naslo-usc6)
 * narrows the request to the operator's checked subset — every entry must
 * be one of the plan's pinned major:minor identities (a selection outside
 * the plan is a caller bug, never a fact to invent), evidence fields ride
 * the plan's arrays by index, and a subset below the layout minimum is
 * rejected here too (the same rule the executor's SCHEMA_INVALID leg
 * enforces). Omitting the selection keeps the plan's full member set. */
export function redundantCreateBodyForPlan(
  option: StoragePlanOption,
  name: string,
  selectedMajorMinors?: ReadonlyArray<string>,
): StorageCreateRedundantSpaceBody {
  // naslo-ar8u: the mount point is DERIVED from the name below — a name
  // that could push that derivation outside /srv/spaces is refused here,
  // before anything is built (no partial body, no guessed mount point).
  const nameDefect = spaceNameDefect(name);
  if (nameDefect !== null) {
    throw new Error(
      `space name rejected (${nameDefect}): the derived mount point must stay inside /srv/spaces`,
    );
  }
  if (!isCreatableRedundantOption(option)) {
    throw new Error("storage plan does not carry a supported redundant-create option");
  }
  if (selectedMajorMinors !== undefined) {
    for (const majorMinor of selectedMajorMinors) {
      if (!option.memberMajorMinors.includes(majorMinor)) {
        throw new Error(`selected member ${majorMinor} is not pinned by the plan option`);
      }
    }
  }
  // The submitted members keep the plan's deterministic order, whatever
  // the checkbox order was.
  const wantedMembers = selectedMajorMinors === undefined
    ? option.memberMajorMinors
    : option.memberMajorMinors.filter((majorMinor) => selectedMajorMinors.includes(majorMinor));
  const defect = redundantSelectionDefect(option.layout, wantedMembers.length, option.minimumMembers);
  if (defect !== null) {
    throw new Error(
      `redundant member selection rejected (${defect}): ${wantedMembers.length} of ` +
        `${option.memberMajorMinors.length} pinned members for ${option.layout}`,
    );
  }
  const body: StorageCreateRedundantSpaceBody = {
    name,
    layout: option.layout,
    members: wantedMembers.map((deviceMajorMinor) => {
      const index = option.memberMajorMinors.indexOf(deviceMajorMinor);
      const member: NonNullable<StorageCreateRedundantSpaceBody["members"]>[number] = {
        deviceMajorMinor,
        deviceRef: option.memberDeviceRefs[index]!,
        expectedSizeBytes: option.memberExpectedSizeBytes[index]!,
      };
      const expectedWwn = option.memberExpectedWwns?.[index];
      const expectedSerial = option.memberExpectedSerials?.[index];
      if (expectedWwn !== undefined && expectedWwn !== "") member.expectedWwn = expectedWwn;
      if (expectedSerial !== undefined && expectedSerial !== "") member.expectedSerial = expectedSerial;
      return member;
    }),
    mountPoint: `/srv/spaces/${name}`,
  };
  // Product quick-create uses ext4 for block-device layouts. Native Btrfs
  // layouts format themselves and the API rejects a separate fsType.
  if (option.backend === "mdadm" || option.backend === "lvm") body.fsType = "ext4";
  return body;
}

/** POST /api/v1/storage/spaces/create-disk response
 * (storage_spaces.go StorageSpaceOutcomeView): re-read ledger facts of the
 * creation chain, not an in-memory projection. Every field is always
 * present (no omitempty on the Go side). */
export interface StorageSpaceOutcome {
  spaceUid: string;
  name: string;
  management: string;
  bindingUid: string;
  fsUuid: string;
  mountUid: string;
  mountState: string;
  mountPoint: string;
  fstabBackupPath: string;
}

/** Redundant creation outcome: ledger rows plus effect receipt facts. */
export interface StorageRedundantSpaceOutcome extends StorageSpaceOutcome {
  backend: string;
  layout: string;
  backendIdentity: string;
  deviceRef: string;
  members: string[];
}

/** POST /api/v1/storage/spaces/plan — goal plan display (pure read: it
 * never authorizes; the create executor re-checks everything against the
 * freshest scan). options arrives as [] when the deployment does not
 * support the goal or no eligible disk exists. */
export function planStorageSpaces(body: { goal: string }): Promise<StoragePlan> {
  return request<StoragePlan>(STORAGE_SPACES_PLAN_PATH, { method: "POST", jsonBody: body });
}

/** POST /api/v1/storage/spaces/create-disk — synchronous single-disk
 * creation (gate → format → space+binding → mount). Refusals are the
 * domain's typed codes verbatim (SCHEMA_INVALID, OBSERVATION_STALE,
 * DEVICE_IDENTITY_MISMATCH, SYSTEM_DEVICE_PROTECTED, DEVICE_REFERENCED;
 * the format effect runs through the nas-helper disk.format.<fs> family,
 * so an unreachable helper answers DEPENDENCY_BLOCKED and a call that
 * landed without a provable receipt answers UNCERTAIN) — a refusal means
 * ZERO writes (no space row, no mount record, format effect never
 * invoked). The plan face only offers options the running deployment can
 * actually execute (naslo-98hg): a missing mkfs/blkid keeps single-disk
 * options out of the plan entirely. */
export function createStorageSpaceDisk(body: StorageCreateDiskBody): Promise<StorageSpaceOutcome> {
  return request<StorageSpaceOutcome>(STORAGE_SPACES_CREATE_DISK_PATH, {
    method: "POST",
    jsonBody: body,
  });
}

/** POST /api/v1/storage/spaces/create-redundant — synchronous redundant
 * creation. The server validates all member gates before the aggregate
 * effect and returns typed UNSUPPORTED when a layout has no effect leg.
 * ZFS outcomes project mountState=MOUNTED from the zfs pool record (the
 * dataset mount settles through the provider-native verb, not fstab —
 * fstabBackupPath is an honest ""); fstab-family layouts project
 * PENDING/APPLIED as before. */
export function createStorageSpaceRedundant(
  body: StorageCreateRedundantSpaceBody,
): Promise<StorageRedundantSpaceOutcome> {
  return request<StorageRedundantSpaceOutcome>(STORAGE_SPACES_CREATE_REDUNDANT_PATH, {
    method: "POST",
    jsonBody: body,
  });
}

/*
 * Disk initialization face (naslo-n15i, internal/api/storage_spaces.go
 * handleDiskInit): the controlled GPT/MBR init flow behind POST
 * /api/v1/storage/disks/init (admin-only). The server resolves the
 * stable by-id reference from the major:minor (the disks observation
 * carries no refs); the domain's confirm gate (428 without confirm),
 * the shared create serial gate and the destructive four-leg gate all
 * run before the partition effects. registerSpace is GPT-only (MBR
 * carries no stable cross-boot reference — the server answers typed
 * UNSUPPORTED).
 */

/** POST /api/v1/storage/disks/init (storage_spaces.go handleDiskInit). */
export const STORAGE_DISKS_INIT_PATH = "/api/v1/storage/disks/init";

/** Disk-initialization request body (StorageDiskInitRequest, field-for-
 * field). Identity expectations come from the disks observation; the
 * executor re-checks them against the freshest scan. `confirm: false`
 * is a typed 428 zero-effect answer — the client sends true only after
 * the strong confirm dialog resolved positively. */
export interface StorageDiskInitBody {
  name?: string;
  deviceMajorMinor: string;
  deviceRef?: string;
  expectedWwn?: string;
  expectedSerial?: string;
  expectedSizeBytes?: number;
  /** Partition-table product word (GPT | MBR). */
  table: "GPT" | "MBR";
  fsType: string;
  registerSpace?: boolean;
  mountPoint?: string;
  /** Advanced-admission authorization / shared-ownership confirmation
   * (2026-10-21 device-class adjudication) — required per the target
   * device's classification; absent when required → typed 428. */
  advancedStorage?: boolean;
  sharedOwnershipConfirmed?: boolean;
  confirm: boolean;
}

/** One partition-table receipt (sfdisk read-back facts the helper
 * observed after the effect; nodePath is the real kernel node name). */
export interface StoragePartitionReceipt {
  nodePath: string;
  number: number;
  label: string;
  majorMinor: string;
  sizeBytes: number;
}

/** The optional register leg's re-read ledger row. */
export interface StorageInitSpaceOutcome {
  spaceUid: string;
  name: string;
  mountPoint: string;
  mountState: string;
}

/** Disk-initialization outcome: effect receipts + the optional register
 * leg's ledger row. stableDeviceRef is the by-partlabel reference the
 * GPT chain verified against the partition's kernel identity. */
export interface StorageDiskInitOutcome {
  deviceMajorMinor: string;
  table: string;
  partition: StoragePartitionReceipt;
  fsType: string;
  fsUuid: string;
  stableDeviceRef: string;
  space?: StorageInitSpaceOutcome;
}

/** POST /api/v1/storage/disks/init — synchronous init chain (confirm
 * gate → serial gate → destructive gate → mklabel → mkpart → mkfs →
 * post-effect observation → optional register). Refusals are the
 * domain's typed codes verbatim; a refusal before the effects means
 * ZERO effects (the partition actions never ran). */
export function initStorageDisk(body: StorageDiskInitBody): Promise<StorageDiskInitOutcome> {
  return request<StorageDiskInitOutcome>(STORAGE_DISKS_INIT_PATH, {
    method: "POST",
    jsonBody: body,
  });
}

/*
 * Storage authorization rows (naslo-oivm.1, internal/api/storage_grants.go
 * — the wire contract; §5.1/§6.1). Storage grants are FULL RW only —
 * there is no access axis (the share-folder RW/RO/DENY vocabulary
 * deliberately does not exist on this face), so PUT carries NO body and
 * the whole family is admin-only.
 *
 *   GET    /api/v1/storage/spaces/{uid}/grants           → StorageGrantsResponse
 *   PUT    /api/v1/storage/spaces/{uid}/grants/{subject} → StorageGrant
 *   DELETE /api/v1/storage/spaces/{uid}/grants/{subject} → {spaceUid, subject}
 */

/** GET /api/v1/storage/spaces/{uid}/grants (storage_grants.go
 * handleStorageGrantsList). */
export const STORAGE_GRANTS_PATH = "/api/v1/storage/spaces/{uid}/grants";
/** PUT/DELETE /api/v1/storage/spaces/{uid}/grants/{subject}
 * (storage_grants.go handleStorageGrantSet / handleStorageGrantDelete). */
export const STORAGE_GRANT_PATH = "/api/v1/storage/spaces/{uid}/grants/{subject}";

/** One storage_grants row (api.StorageGrantView, storage_grants.go).
 * subject is the policy subject string VERBATIM — the bare principal UID
 * or the "group:<uid>" form (the colon escapes to %3A on the wire); the
 * client never parses or rewrites it. */
export interface StorageGrant {
  spaceUid: string;
  subject: string;
  createdAt: string;
  updatedAt: string;
}

/** One inherited-authorization source line (api.StorageGrantInheritanceView):
 * an ancestor space's grant row covers THIS space (this space's bound path
 * strictly below the ancestor's — segment-boundary prefix; equal paths are
 * never descendants; an unbound space is unreachable and inherits
 * nothing). */
export interface StorageGrantInheritance {
  subject: string;
  sourceSpaceUid: string;
  sourceSpaceName: string;
  sourceSpacePath: string;
}

/** GET /api/v1/storage/{uid}/grants response (api.StorageGrantsView).
 * grants are THIS space's own rows (what PUT/DELETE edit); inherited
 * annotates which ancestor rows already cover the space. Empty sets are
 * [] (never null). */
export interface StorageGrantsResponse {
  spaceUid: string;
  grants: StorageGrant[];
  inherited: StorageGrantInheritance[];
}

/** GET /api/v1/storage/spaces/{uid}/grants — direct rows + inherited sources
 * (admin-only; unknown space is typed NOT_FOUND pass-through). */
export function listStorageGrants(uid: string): Promise<StorageGrantsResponse> {
  return request<StorageGrantsResponse>(
    STORAGE_GRANTS_PATH.replace("{uid}", encodeURIComponent(uid)),
  );
}

/** PUT /api/v1/storage/{uid}/grants/{subject} — set (or overwrite) one
 * direct authorization row (upsert, latest write wins; NO body — Storage
 * grants have exactly one level, full RW). Unknown subject / unbound
 * space (DEPENDENCY_BLOCKED) come back typed, pass-through. The 200
 * response is the STORED row (overwrite is a normal outcome, not a 201). */
export function setStorageGrant(uid: string, subject: string): Promise<StorageGrant> {
  return request<StorageGrant>(
    STORAGE_GRANT_PATH
      .replace("{uid}", encodeURIComponent(uid))
      .replace("{subject}", encodeURIComponent(subject)),
    { method: "PUT" },
  );
}

/** DELETE /api/v1/storage/{uid}/grants/{subject} — remove the row (the
 * subject is back to "unauthorized"). A missing row is a typed 404
 * NOT_FOUND: the caller's view is stale and the refusal renders verbatim
 * — never a silent success. */
export function deleteStorageGrant(
  uid: string,
  subject: string,
): Promise<{ spaceUid: string; subject: string }> {
  return request<{ spaceUid: string; subject: string }>(
    STORAGE_GRANT_PATH
      .replace("{uid}", encodeURIComponent(uid))
      .replace("{subject}", encodeURIComponent(subject)),
    { method: "DELETE" },
  );
}

/*
 * Space destroy face (naslo-gnrp, internal/api/storage_spaces.go
 * handleDestroyPrecheck/handleDestroyPlan/handleDestroy; admin-only —
 * architecture.md §11.2 格式化、销毁存储归 Web 管理台). The plan is the
 * confirmation flow's decision anchor: a ZERO-WRITE read whose anchor the
 * destroy request must carry verbatim — any drift of the space, target
 * device or binding between plan and execute is a typed 409. The
 * destructive four-leg gate (destructive_gate.go) runs server-side on
 * both legs; its typed codes render verbatim, never mapped:
 *
 *   DEVICE_IDENTITY_MISMATCH | SYSTEM_DEVICE_PROTECTED |
 *   DEVICE_REFERENCED        | OBSERVATION_STALE
 *
 * destroy itself carries {anchor, confirm}: confirm=false is a typed 428
 * zero-effect answer — the client sends true only after BOTH strong
 * confirms resolved positively. This endpoint takes NO If-Match: the
 * anchor already carries the entity-version precondition (storage_spaces.go
 * endpoint ruling).
 */

/** POST /api/v1/storage/spaces/{uid}/destroy-precheck
 * (storage_spaces.go handleDestroyPrecheck). */
export const STORAGE_SPACES_DESTROY_PRECHECK_PATH =
  "/api/v1/storage/spaces/{uid}/destroy-precheck";
/** POST /api/v1/storage/spaces/{uid}/destroy-plan
 * (storage_spaces.go handleDestroyPlan). */
export const STORAGE_SPACES_DESTROY_PLAN_PATH = "/api/v1/storage/spaces/{uid}/destroy-plan";
/** POST /api/v1/storage/spaces/{uid}/destroy (storage_spaces.go
 * handleDestroy). */
export const STORAGE_SPACES_DESTROY_PATH = "/api/v1/storage/spaces/{uid}/destroy";

/** One member of the erasure scope (StorageDestroyScopeMemberView):
 * a multi-device filesystem destroys ALL its members (naslo-2bot). */
export interface StorageDestroyScopeMember {
  deviceName: string;
  deviceMajorMinor: string;
}

/** Destroy precheck answer (StorageDestroyPrecheckView): the destruction
 * object's identity facts for the confirmation dialog. */
export interface StorageDestroyPrecheck {
  spaceUid: string;
  bindingUid: string;
  deviceName: string;
  deviceMajorMinor: string;
  fsUuid?: string;
  identity: string;
  /** Device-classification presentation facts (risk hints; classification
   * never constitutes a refusal). sharedAccess=true → the confirm dialog
   * must present the shared-access risk. */
  deviceClass?: string;
  sharedAccess?: boolean;
}

/** Destroy plan answer (StorageDestroyPlanView) = precheck facts + the
 * decision anchor + the erasure scope. `anchor` rides the destroy request
 * VERBATIM; `members` is the scope the confirm dialog presents and the
 * executor settles against. */
export interface StorageDestroyPlan extends StorageDestroyPrecheck {
  anchor: string;
  members: StorageDestroyScopeMember[];
}

/** POST destroy request body (StorageDestroyRequest, field-for-field).
 * `anchor` must come from the same space's destroy-plan answer; a stale
 * anchor is a typed 409. */
export interface StorageDestroyBody {
  anchor: string;
  confirm: boolean;
}

/** One member's effect receipt (StorageDestroyMemberReceiptView): the
 * signed absence proof per erased member. */
export interface StorageDestroyMemberReceipt {
  deviceRef: string;
  cleared: boolean;
  deviceMajorMinor: string;
}

/** Destroy outcome (StorageDestroyOutcomeView): the re-read ledger facts
 * plus the signed absence receipts. clearedFsUuid is the PRECHECK's
 * filesystem identity — the post-effect re-observation proves it is gone
 * from the disk. */
export interface StorageDestroyOutcome {
  spaceUid: string;
  name: string;
  management: string;
  deviceRef: string;
  cleared: boolean;
  clearedFsUuid: string;
  deviceMajorMinor: string;
  memberReceipts: StorageDestroyMemberReceipt[];
}

/** POST destroy-plan — zero-write decision anchor read (typed four-leg
 * refusals pass through verbatim). */
export function storageSpaceDestroyPlan(uid: string): Promise<StorageDestroyPlan> {
  return request<StorageDestroyPlan>(
    STORAGE_SPACES_DESTROY_PLAN_PATH.replace("{uid}", encodeURIComponent(uid)),
    { method: "POST" },
  );
}

/** POST destroy — the highest-risk verb: synchronous erase of the space's
 * backend filesystem (ALL members), the binding row and the space row.
 * Refusals before the effects mean ZERO effects. The outcome is the
 * re-read ledger projection, not this call's claim. */
export function destroyStorageSpace(uid: string, body: StorageDestroyBody): Promise<StorageDestroyOutcome> {
  return request<StorageDestroyOutcome>(
    STORAGE_SPACES_DESTROY_PATH.replace("{uid}", encodeURIComponent(uid)),
    { method: "POST", jsonBody: body },
  );
}

/*
 * Space migrate face (naslo-gnrp, internal/api/storage_migrations.go over
 * the domain SpaceMigrator; migrate is admin-only — §5.1/§11.2: 替盘执行,
 * 目标准备含格式化目标盘,与创建/销毁同族). The request is target-side fact
 * (create-disk-shaped identity expectations) + the copy-window staging
 * mount point (absolute, disjoint from the product mount path — nested
 * staging is a typed refusal). Results are THREE-STATE, projected
 * honestly: refusals are typed and verbatim (zero write / terminal row);
 * UNCERTAIN / COMMIT_UNCERTAIN arrive as 200 + the row (outcome field as
 * fact) and await adjudication — an uncertain result is NOT a transport
 * error.
 */

/** POST /api/v1/storage/spaces/{uid}/migrate (storage_migrations.go
 * handleMigrate). */
export const STORAGE_SPACES_MIGRATE_PATH = "/api/v1/storage/spaces/{uid}/migrate";

/** Migrate request body (StorageMigrateRequest, field-for-field). The
 * identity expectations come from the plan/presentation moment; the
 * executor re-checks them against the freshest scan. */
export interface StorageMigrateBody {
  deviceMajorMinor: string;
  deviceRef: string;
  expectedWwn?: string;
  expectedSerial?: string;
  expectedSizeBytes?: number;
  fsType: string;
  stagingMountPoint: string;
  /** Advanced-admission authorization / shared-ownership confirmation
   * (2026-10-21 device-class adjudication) — required per the target
   * device's classification; absent when required → typed 428. */
  advancedStorage?: boolean;
  sharedOwnershipConfirmed?: boolean;
}

/** One migration attempt (StorageMigrationView): the ledger row with its
 * summary/failure/write-window evidence. phase: PREPARE | COPY | VERIFY |
 * WRITE_WINDOW | SWITCH | VALIDATE; outcome: RUNNING | SUCCEEDED |
 * FAILED | UNCERTAIN | COMMIT_UNCERTAIN (the domain's frozen vocabulary,
 * rendered verbatim). */
export interface StorageMigration {
  uid: string;
  spaceUid: string;
  phase: string;
  outcome: string;
  targetDeviceRef: string;
  targetMajorMinor: string;
  targetFsType: string;
  targetStagingMount: string;
  targetFsUuid?: string;
  sourceFsUuid?: string;
  sourceDeviceRef?: string;
  sourceDigest?: string;
  targetDigest?: string;
  failPhase?: string;
  failCode?: string;
  failReason?: string;
  note?: string;
  entityVersion: number;
  createdAt: string;
  updatedAt: string;
}

/** POST migrate — start and synchronously execute one explicit migration
 * (target prepare incl. format → copy/verify → write window → switch →
 * validate). Typed refusals (MIGRATION_WRITE_WINDOW_OPEN,
 * MIGRATION_VERIFY_FAILED, the destructive gate's four legs, …) pass
 * through verbatim; an uncertain landing returns 200 + the row. */
export function migrateStorageSpace(uid: string, body: StorageMigrateBody): Promise<StorageMigration> {
  return request<StorageMigration>(
    STORAGE_SPACES_MIGRATE_PATH.replace("{uid}", encodeURIComponent(uid)),
    { method: "POST", jsonBody: body },
  );
}

/*
 * Space release face (naslo-62zc, internal/api/storage.go
 * handleReleaseSpace over the domain ReleaseSpace, space_bindings.go;
 * admin-only — the baseline-confirm role gate, storage.go). Release is
 * the §4.1 停止管理 product verb: Managed → External (CAS) + the binding
 * row's deletion. It is NOT a destructive verb: no data deletion, no
 * erase, no unmount — the space row, the host filesystem and the mount
 * all stay (the domain comment is the ruling: DELETE only touches the
 * bindings table).
 *
 * Wire word shapes (pinned against storage.go / storage_release_test.go):
 *   - If-Match carries the caller's READ entityVersion (baseline-confirm
 *     word shape): missing/non-integer is a typed 428 zero-effect answer
 *     (PRECONDITION_REQUIRED), so the client always sends the integer it
 *     just read;
 *   - a stale submit is a typed 409 RESOURCE_VERSION_CONFLICT carrying
 *     the current version in details — re-read, never blind-retry;
 *   - an already-External space is a typed 409 SPACE_NOT_MANAGED;
 *   - success answers {uid} ONLY — the post-release facts come from the
 *     caller's re-read (写后必观察), never from this ack.
 */

/** POST /api/v1/storage/spaces/{uid}/release (storage.go
 * handleReleaseSpace). */
export const STORAGE_SPACES_RELEASE_PATH = "/api/v1/storage/spaces/{uid}/release";

/** POST release — stop managing this space (Managed → External + the
 * binding row removed; data/mount untouched). `entityVersion` is the
 * version the caller READ (GET space detail); a stale one comes back
 * typed 409 with the current version in details. */
export function releaseStorageSpace(uid: string, entityVersion: number): Promise<{ uid: string }> {
  return request<{ uid: string }>(
    STORAGE_SPACES_RELEASE_PATH.replace("{uid}", encodeURIComponent(uid)),
    { method: "POST", ifMatch: String(entityVersion) },
  );
}

/*
 * Migration adjudication face (naslo-62zc, internal/api/storage_migrations
 * .go handleAdjudicate; admin-only — naslo-7pn: an UNCERTAIN ledger row's
 * recovery verdict is an irreversible infrastructure decision). The
 * endpoint re-observes the world and settles the row SUCCEEDED/FAILED on
 * provable facts; it cannot prove the outcome → typed refusal and the row
 * stays EXACTLY as it was (domain migration.go Adjudicate: 绝不盲结算、
 * 绝不盲重试). Terminal rows are evidence, never revived; a row with an
 * active runner refuses MIGRATION_NOT_ADJUDICABLE (409) — both verbatim.
 * The 200 answer is the SETTLED row projection (the post-decision
 * re-read), so rendering it IS the observation — no second read needed.
 */

/** POST /api/v1/storage/migrations/{migrationUid}/adjudicate
 * (storage_migrations.go handleAdjudicate). */
export const STORAGE_MIGRATIONS_ADJUDICATE_PATH =
  "/api/v1/storage/migrations/{migrationUid}/adjudicate";

/** POST adjudicate — settle one migration ledger row (no body: the
 * handler decodes none). Resolves with the settled row; rejects with the
 * typed refusal verbatim (MIGRATION_NOT_ADJUDICABLE, OBSERVATION_STALE
 * when no fresh observation can prove the outcome, …). */
export function adjudicateStorageMigration(migrationUid: string): Promise<StorageMigration> {
  return request<StorageMigration>(
    STORAGE_MIGRATIONS_ADJUDICATE_PATH.replace("{migrationUid}", encodeURIComponent(migrationUid)),
    { method: "POST" },
  );
}
