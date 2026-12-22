/*
 * Storage-space plan/create wire-pin tests (naslo-appg moved them here
 * from setup.test.ts — the two faces are no longer wizard-scoped: the
 * settings storage page drives the SAME endpoints, so the pins live with
 * the shared module api/storageSpaces.ts). Every assertion pins ONE wire
 * fact against the Go source of truth (internal/api/storage_spaces.go):
 *
 *  - plan leg: POST /api/v1/storage/spaces/plan (route literal) with
 *    {goal} — the goal is the caller's choice from the frozen domain
 *    vocabulary (create_goals.go); StoragePlanView/StorageOptionView
 *    decode field-for-field, omitempty fields stay absent, options []
 *    stays [];
 *  - create leg: POST /api/v1/storage/spaces/create-disk (route literal);
 *    StorageCreateDiskRequest body field-for-field (identity expectations
 *    omitted when the plan did not carry them — omitempty);
 *    StorageSpaceOutcomeView decodes field-for-field (no omitempty on the
 *    Go side — every field present);
 *  - the UI goal vocabulary (STORAGE_SPACE_GOALS) stays a subset of the
 *    domain's frozen tokens;
 *  - typed refusals ride the standard envelope: the four-leg gate's
 *    OBSERVATION_STALE (409) surfaces as ApiError with the server's code
 *    and message verbatim.
 *
 * Transport facts (CSRF double-submit, Content-Type) are client.ts's
 * contract; they are asserted here once per leg to prove these calls go
 * through the single boundary.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  adjudicateStorageMigration,
  createStorageSpaceDisk,
  deleteStorageGrant,
  isCreatableMergerfsOption,
  isCreatableRedundantOption,
  isCreatableStorageOption,
  listStorageGrants,
  mergerfsBranchDefect,
  mergerfsBranchesDefect,
  mergerfsCreateBodyForPlan,
  planStorageSpaces,
  redundantCreateBodyForPlan,
  redundantSelectionDefect,
  releaseStorageSpace,
  setStorageGrant,
  spaceNameDefect,
  STORAGE_GRANTS_PATH,
  STORAGE_GRANT_PATH,
  STORAGE_MIGRATIONS_ADJUDICATE_PATH,
  STORAGE_REDUNDANT_CREATE_LAYOUTS,
  STORAGE_SPACES_CREATE_DISK_PATH,
  STORAGE_SPACES_PLAN_PATH,
  STORAGE_SPACES_RELEASE_PATH,
  STORAGE_SPACE_GOALS,
} from "./storageSpaces.ts";
import { ApiError, CSRF_COOKIE_NAME, CSRF_HEADER_NAME, isApiError } from "./client.ts";
import { managerPath } from "./managerPlane.ts";

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function lastCall(): { url: string; init: RequestInit } {
  const last = fetchMock.mock.calls[fetchMock.mock.calls.length - 1];
  if (last === undefined) throw new Error("no fetch call recorded");
  return { url: String(last[0]), init: last[1] as RequestInit };
}

function headersOf(init: RequestInit): Record<string, string> {
  return (init.headers ?? {}) as Record<string, string>;
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
});

describe("UI goal vocabulary (naslo-q2qs, naslo-5v2r)", () => {
  it("stays inside the domain's frozen goal tokens (create_goals.go)", () => {
    // The UI may narrow, never extend: an unknown goal is a typed
    // SCHEMA_INVALID server-side, so a typo here would be a guaranteed
    // refusal on every plan click.
    expect([...STORAGE_SPACE_GOALS]).toEqual([
      "SINGLE_DISK",
      "CAPACITY_FIRST",
      "SINGLE_DISK_PROTECTION",
      "DUAL_DISK_PROTECTION",
      "EXISTING_DIRECTORY",
    ]);
  });
});

describe("redundant layout vocabulary (naslo-yoj9)", () => {
  it("matches the frozen wire layout vocabulary field-for-field (openapi.yaml create-redundant layout)", () => {
    // docs/api/openapi.yaml StorageCreateRedundantSpaceRequest.layout is
    // the frozen enum: MDADM_RAID0/1/5/6/10, LVM_LINEAR, BTRFS_RAID1,
    // BTRFS_SINGLE, MERGERFS_AGGREGATE, ZFS_SINGLE/ZFS_MIRROR/ZFS_RAIDZ2.
    // The UI opened zfs (pool leg shipped naslo-bene) and mergerfs (the
    // branch aggregate) — a token missing here keeps a creatable plan
    // read-only; a token beyond the wire enum is a guaranteed
    // SCHEMA_INVALID on every create.
    expect([...STORAGE_REDUNDANT_CREATE_LAYOUTS]).toEqual([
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
    ]);
  });

  /** A ZFS_MIRROR plan option the way the plan face projects it: member
   * disks pinned with boot identity + stable refs (the pool erases its
   * members, so the plan carries the member facts). */
  const ZFS_MIRROR_OPTION = {
    kind: "ZFS_POOL",
    backend: "zfs",
    layout: "ZFS_MIRROR",
    usableBytes: 500107862016,
    minimumMembers: 2,
    memberMajorMinors: ["8:16", "8:32"],
    memberNames: ["sdb", "sdc"],
    memberDeviceRefs: ["/dev/disk/by-id/wwn-A", "/dev/disk/by-id/wwn-B"],
    memberExpectedWwns: ["wwn-A", "wwn-B"],
    memberExpectedSerials: ["serial-A", "serial-B"],
    memberExpectedSizeBytes: [500107862016, 500107862016],
    risks: ["DATA_WILL_BE_ERASED"],
  };

  it("a ZFS pool option with pinned member evidence is creatable through the member face", () => {
    expect(isCreatableRedundantOption(ZFS_MIRROR_OPTION)).toBe(true);
    expect(isCreatableStorageOption(ZFS_MIRROR_OPTION)).toBe(true);
    // Backend/layout drift stays read-only (the wire gate refuses it
    // server-side; the UI never sends a mismatched pair).
    expect(isCreatableRedundantOption({ ...ZFS_MIRROR_OPTION, backend: "btrfs" })).toBe(false);
    // Missing stable refs = incomplete evidence = read-only, never a guess.
    const { memberDeviceRefs: _refs, ...noRefs } = ZFS_MIRROR_OPTION;
    expect(isCreatableRedundantOption(noRefs)).toBe(false);
  });

  it("redundantCreateBodyForPlan builds the ZFS body with NO fsType (the pool is the filesystem)", () => {
    const body = redundantCreateBodyForPlan(ZFS_MIRROR_OPTION, "vault");
    expect(body.layout).toBe("ZFS_MIRROR");
    expect(body.mountPoint).toBe("/srv/spaces/vault");
    expect(body.fsType).toBeUndefined();
    expect(body.branches).toBeUndefined();
    expect(body.members!.map((m) => m.deviceMajorMinor)).toEqual(["8:16", "8:32"]);
    // ZFS_MIRROR's minimum is 2: a one-disk subset is refused here, the
    // same rule the executor's SCHEMA_INVALID leg enforces.
    expect(() => redundantCreateBodyForPlan(ZFS_MIRROR_OPTION, "vault", ["8:16"])).toThrow();
  });

  it("the mergerfs aggregate option is branch-creatable and never member-creatable", () => {
    // The plan face pins NO member facts for mergerfs (it formats nothing
    // and consumes no disks) — the member face must stay closed to it.
    const option = {
      kind: "MERGERFS_MOUNT",
      backend: "mergerfs",
      layout: "MERGERFS_AGGREGATE",
      usableBytes: 0,
      minimumMembers: 2,
      risks: ["NO_REDUNDANCY"],
    };
    expect(isCreatableRedundantOption(option)).toBe(false);
    expect(isCreatableMergerfsOption(option)).toBe(true);
    expect(isCreatableStorageOption(option)).toBe(true);
    // Shape drift stays read-only.
    expect(isCreatableMergerfsOption({ ...option, backend: "zfs" })).toBe(false);
    const { minimumMembers: _absent, ...noMinimum } = option;
    expect(isCreatableMergerfsOption(noMinimum)).toBe(false);
  });

  it("mergerfsCreateBodyForPlan carries branches and refuses every unsendable shape", () => {
    const option = {
      kind: "MERGERFS_MOUNT",
      backend: "mergerfs",
      layout: "MERGERFS_AGGREGATE",
      minimumMembers: 2,
      risks: ["NO_REDUNDANCY"],
    };
    const body = mergerfsCreateBodyForPlan(option, "vault", ["/mnt/disk1/media", "/mnt/disk2/media"]);
    expect(body).toEqual({
      name: "vault",
      layout: "MERGERFS_AGGREGATE",
      branches: ["/mnt/disk1/media", "/mnt/disk2/media"],
      mountPoint: "/srv/spaces/vault",
    });
    // members/fsType/mountOptions never ride the aggregate body (each is
    // a word-form refusal server-side — the client must not send one).
    expect(body.members).toBeUndefined();
    expect(body.fsType).toBeUndefined();
    expect(body.mountOptions).toBeUndefined();
    // Below the plan-pinned branch minimum; unsafe name; word-shape
    // violations (relative path, trailing slash, dot-dot, bad charset);
    // duplicate branch — all refused before any wire verb.
    expect(() => mergerfsCreateBodyForPlan(option, "vault", ["/mnt/one"])).toThrow();
    expect(() => mergerfsCreateBodyForPlan(option, "../foo", ["/mnt/one", "/mnt/two"])).toThrow();
    expect(() => mergerfsCreateBodyForPlan(option, "vault", ["mnt/one", "/mnt/two"])).toThrow();
    expect(() => mergerfsCreateBodyForPlan(option, "vault", ["/mnt/one/", "/mnt/two"])).toThrow();
    expect(() => mergerfsCreateBodyForPlan(option, "vault", ["/mnt/../one", "/mnt/two"])).toThrow();
    expect(() => mergerfsCreateBodyForPlan(option, "vault", ["/mnt/on:e", "/mnt/two"])).toThrow();
    expect(() => mergerfsCreateBodyForPlan(option, "vault", ["/mnt/one", "/mnt/one"])).toThrow();
  });

  it("mergerfsBranchDefect / mergerfsBranchesDefect pin the client mirror of the branch word form", () => {
    expect(mergerfsBranchDefect("/mnt/disk1/media")).toBeNull();
    expect(mergerfsBranchDefect("/Data_2024.vault-2")).toBeNull();
    expect(mergerfsBranchDefect("")).toBe("BRANCH_EMPTY");
    expect(mergerfsBranchDefect("mnt/one")).toBe("BRANCH_NOT_ABSOLUTE");
    expect(mergerfsBranchDefect("/mnt/one/")).toBe("BRANCH_NOT_NORMALIZED");
    expect(mergerfsBranchDefect("/mnt//one")).toBe("BRANCH_NOT_NORMALIZED");
    expect(mergerfsBranchDefect("/mnt/./one")).toBe("BRANCH_NOT_NORMALIZED");
    expect(mergerfsBranchDefect("/")).toBe("BRANCH_NOT_NORMALIZED");
    expect(mergerfsBranchDefect("/mnt/on:e")).toBe("BRANCH_BAD_CHAR");
    expect(mergerfsBranchDefect("/mnt/one two")).toBe("BRANCH_BAD_CHAR");
    expect(mergerfsBranchDefect("/媒体")).toBe("BRANCH_BAD_CHAR");
    expect(mergerfsBranchesDefect(["/a", "/b"], 2)).toBeNull();
    expect(mergerfsBranchesDefect(["/a"], 2)).toBe("BRANCHES_BELOW_MINIMUM");
    expect(mergerfsBranchesDefect(["/a", "/a"], 2)).toBe("BRANCH_DUPLICATE");
    expect(mergerfsBranchesDefect(["/a", "b"], 2)).toBe("BRANCH_NOT_ABSOLUTE");
  });
});

describe("storage/spaces/plan wire pin (storage_spaces.go)", () => {
  it("POSTs the route literal with the requested goal", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { goal: "SINGLE_DISK", coverage: "COMPLETE", options: [] }),
    );
    await planStorageSpaces({ goal: "SINGLE_DISK" });
    const { url, init } = lastCall();
    // storage_spaces.go mux literal.
    expect(STORAGE_SPACES_PLAN_PATH).toBe("/api/v1/storage/spaces/plan");
    expect(url).toBe(managerPath(STORAGE_SPACES_PLAN_PATH));
    expect(init.method).toBe("POST");
    expect(headersOf(init)["Content-Type"]).toBe("application/json");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(JSON.parse(String(init.body))).toEqual({ goal: "SINGLE_DISK" });
  });

  it("carries a non-default goal verbatim (naslo-q2qs: the caller chooses)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { goal: "SINGLE_DISK_PROTECTION", coverage: "COMPLETE", options: [] }),
    );
    await planStorageSpaces({ goal: "SINGLE_DISK_PROTECTION" });
    expect(JSON.parse(String(lastCall().init.body))).toEqual({ goal: "SINGLE_DISK_PROTECTION" });
  });

  it("decodes StoragePlanView field-for-field; omitempty fields stay absent", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        goal: "SINGLE_DISK",
        coverage: "COMPLETE",
        options: [
          {
            kind: "SINGLE_DISK_HOST_FS",
            deviceMajorMinor: "8:16",
            deviceName: "sdb",
            deviceRef: "/dev/disk/by-id/wwn-A",
            expectedWwn: "wwn-A",
            expectedSerial: "serial-A",
            expectedSizeBytes: 500107862016,
            capacityBytes: 500107862016,
            fileSystem: "ext4",
            risks: ["DATA_WILL_BE_ERASED", "NO_REDUNDANCY"],
          },
        ],
        // no unsupportedReason — omitempty stays absent
      }),
    );
    const plan = await planStorageSpaces({ goal: "SINGLE_DISK" });
    expect(plan.goal).toBe("SINGLE_DISK");
    expect(plan.coverage).toBe("COMPLETE");
    expect(plan.unsupportedReason).toBeUndefined();
    expect(plan.options).toEqual([
      {
        kind: "SINGLE_DISK_HOST_FS",
        deviceMajorMinor: "8:16",
        deviceName: "sdb",
        deviceRef: "/dev/disk/by-id/wwn-A",
        expectedWwn: "wwn-A",
        expectedSerial: "serial-A",
        expectedSizeBytes: 500107862016,
        capacityBytes: 500107862016,
        fileSystem: "ext4",
        risks: ["DATA_WILL_BE_ERASED", "NO_REDUNDANCY"],
      },
    ]);
  });

  it("keeps options [] and passes the signed unsupportedReason through verbatim", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        goal: "SINGLE_DISK_PROTECTION",
        coverage: "NONE",
        options: [],
        unsupportedReason: "GOAL_NO_REDUNDANT_BACKEND",
      }),
    );
    const plan = await planStorageSpaces({ goal: "SINGLE_DISK_PROTECTION" });
    expect(plan.options).toEqual([]); // [] stays [] (server nil-guards to [])
    // The domain's token is the answer — the client never maps it.
    expect(plan.unsupportedReason).toBe("GOAL_NO_REDUNDANT_BACKEND");
  });

  it("decodes a redundancy-family option with its projected create facts (naslo-we8x)", async () => {
    // The API projection carries the backend/layout and the selected
    // members' boot identity plus stable provider-accepted references.
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        goal: "SINGLE_DISK_PROTECTION",
        coverage: "COMPLETE",
        options: [
          {
            kind: "MDADM_ARRAY",
            backend: "mdadm",
            layout: "MDADM_RAID1",
            usableBytes: 500107862016,
            minimumMembers: 2,
            memberMajorMinors: ["8:16", "8:32"],
            memberNames: ["sdb", "sdc"],
            memberDeviceRefs: ["/dev/disk/by-id/wwn-A", "/dev/disk/by-id/wwn-B"],
            memberExpectedWwns: ["wwn-A", "wwn-B"],
            memberExpectedSerials: ["serial-A", "serial-B"],
            memberExpectedSizeBytes: [500107862016, 500107862016],
            risks: ["DATA_WILL_BE_ERASED"],
          },
        ],
      }),
    );
    const plan = await planStorageSpaces({ goal: "SINGLE_DISK_PROTECTION" });
    expect(plan.options).toEqual([
      {
        kind: "MDADM_ARRAY",
        backend: "mdadm",
        layout: "MDADM_RAID1",
        usableBytes: 500107862016,
        minimumMembers: 2,
        memberMajorMinors: ["8:16", "8:32"],
        memberNames: ["sdb", "sdc"],
        memberDeviceRefs: ["/dev/disk/by-id/wwn-A", "/dev/disk/by-id/wwn-B"],
        memberExpectedWwns: ["wwn-A", "wwn-B"],
        memberExpectedSerials: ["serial-A", "serial-B"],
        memberExpectedSizeBytes: [500107862016, 500107862016],
        risks: ["DATA_WILL_BE_ERASED"],
      },
    ]);
  });
});

describe("redundant member selection (naslo-usc6)", () => {
  /** Three-member MDADM_RAID1 plan option: the operator may check any
   * subset of at least two. */
  const RAID1_OPTION = {
    kind: "MDADM_ARRAY",
    backend: "mdadm",
    layout: "MDADM_RAID1",
    usableBytes: 1500323586048,
    minimumMembers: 2,
    memberMajorMinors: ["8:16", "8:32", "8:48"],
    memberNames: ["sdb", "sdc", "sdd"],
    memberDeviceRefs: [
      "/dev/disk/by-id/wwn-A",
      "/dev/disk/by-id/wwn-B",
      "/dev/disk/by-id/wwn-C",
    ],
    memberExpectedWwns: ["wwn-A", "wwn-B", "wwn-C"],
    memberExpectedSerials: ["serial-A", "serial-B", "serial-C"],
    memberExpectedSizeBytes: [500107862016, 500107862016, 250059350016],
    risks: ["DATA_WILL_BE_ERASED"],
  };

  it("uses the server-provided minimum for current and future layouts", () => {
    expect(redundantSelectionDefect("MDADM_RAID5", 2, 3)).toBe("MEMBERS_BELOW_MINIMUM");
    expect(redundantSelectionDefect("MDADM_RAID5", 3, 3)).toBeNull();
    expect(redundantSelectionDefect("ZFS_SINGLE", 0, 1)).toBe("MEMBERS_BELOW_MINIMUM");
    expect(redundantSelectionDefect("ZFS_SINGLE", 1, 1)).toBeNull();
    expect(redundantSelectionDefect("ZFS_MIRROR", 1, 2)).toBe("MEMBERS_BELOW_MINIMUM");
    expect(redundantSelectionDefect("ZFS_RAIDZ2", 3, 4)).toBe("MEMBERS_BELOW_MINIMUM");
    expect(redundantSelectionDefect("MERGERFS_AGGREGATE", 1, 2)).toBe("MEMBERS_BELOW_MINIMUM");
    expect(redundantSelectionDefect("MDADM_RAID10", 4, 4)).toBeNull();
    expect(redundantSelectionDefect("MDADM_RAID10", 5, 4)).toBe("MEMBERS_NOT_EVEN");
    expect(redundantSelectionDefect("MDADM_RAID10", 6, 4)).toBeNull();
    expect(redundantSelectionDefect("ZFS_SINGLE", 1)).toBe("MEMBERS_BELOW_MINIMUM");
  });

  it("redundantCreateBodyForPlan without a selection keeps the plan's full pinned member set", () => {
    const body = redundantCreateBodyForPlan(RAID1_OPTION, "vault");
    expect(body.members!.map((m) => m.deviceMajorMinor)).toEqual(["8:16", "8:32", "8:48"]);
    expect(body.mountPoint).toBe("/srv/spaces/vault");
  });

  it("redundantCreateBodyForPlan builds the checked subset from plan-pinned evidence fields only", () => {
    const body = redundantCreateBodyForPlan(RAID1_OPTION, "vault", ["8:16", "8:48"]);
    expect(body.name).toBe("vault");
    expect(body.layout).toBe("MDADM_RAID1");
    expect(body.members).toEqual([
      {
        deviceMajorMinor: "8:16",
        deviceRef: "/dev/disk/by-id/wwn-A",
        expectedWwn: "wwn-A",
        expectedSerial: "serial-A",
        expectedSizeBytes: 500107862016,
      },
      {
        deviceMajorMinor: "8:48",
        deviceRef: "/dev/disk/by-id/wwn-C",
        expectedWwn: "wwn-C",
        expectedSerial: "serial-C",
        expectedSizeBytes: 250059350016,
      },
    ]);
    expect(body.mountPoint).toBe("/srv/spaces/vault");
    expect(body.fsType).toBe("ext4"); // block-device layout (mdadm) keeps the product fsType
  });

  it("keeps the plan's member order regardless of the checkbox order", () => {
    const body = redundantCreateBodyForPlan(RAID1_OPTION, "vault", ["8:48", "8:16"]);
    expect(body.members!.map((m) => m.deviceMajorMinor)).toEqual(["8:16", "8:48"]);
  });

  it("rejects a subset below the layout minimum and a selection outside the plan", () => {
    expect(() => redundantCreateBodyForPlan(RAID1_OPTION, "vault", [])).toThrow();
    expect(() => redundantCreateBodyForPlan(RAID1_OPTION, "vault", ["8:16"])).toThrow();
    expect(() => redundantCreateBodyForPlan(RAID1_OPTION, "vault", ["8:16", "9:99"])).toThrow();
  });
});

describe("space name shape (naslo-ar8u)", () => {
  /** Three-member RAID1 option reused for the derivation refusals: the
   * member facts are all valid here, so any throw can only come from the
   * name leg. */
  const RAID1_OPTION = {
    kind: "MDADM_ARRAY",
    backend: "mdadm",
    layout: "MDADM_RAID1",
    usableBytes: 1500323586048,
    minimumMembers: 2,
    memberMajorMinors: ["8:16", "8:32", "8:48"],
    memberNames: ["sdb", "sdc", "sdd"],
    memberDeviceRefs: [
      "/dev/disk/by-id/wwn-A",
      "/dev/disk/by-id/wwn-B",
      "/dev/disk/by-id/wwn-C",
    ],
    memberExpectedWwns: ["wwn-A", "wwn-B", "wwn-C"],
    memberExpectedSerials: ["serial-A", "serial-B", "serial-C"],
    memberExpectedSizeBytes: [500107862016, 500107862016, 250059350016],
    risks: ["DATA_WILL_BE_ERASED"],
  };

  it("redundantCreateBodyForPlan refuses an unsafe name instead of deriving a mount point outside /srv/spaces", () => {
    // The derived mount point is /srv/spaces/${name}: a name carrying a
    // path separator or a dot-dot segment must NEVER reach a request body.
    expect(() => redundantCreateBodyForPlan(RAID1_OPTION, "../foo")).toThrow();
    expect(() => redundantCreateBodyForPlan(RAID1_OPTION, "a/b")).toThrow();
    expect(() => redundantCreateBodyForPlan(RAID1_OPTION, "..")).toThrow();
    expect(() => redundantCreateBodyForPlan(RAID1_OPTION, ".")).toThrow();
    expect(() => redundantCreateBodyForPlan(RAID1_OPTION, "")).toThrow();
  });

  it("spaceNameDefect pins the safe word shape (validLVMName spirit, naslo-ar8u)", () => {
    // Safe names: alphanumeric start, [A-Za-z0-9._+-], bounded.
    expect(spaceNameDefect("media")).toBeNull();
    expect(spaceNameDefect("vault_2024-v2.backup+offsite")).toBeNull();
    expect(spaceNameDefect("a".repeat(127))).toBeNull();
    // Empty is the not-yet-typed state, still never derivable.
    expect(spaceNameDefect("")).toBe("NAME_EMPTY");
    // Traversal shapes: no "/", no bare dot segments.
    expect(spaceNameDefect("..")).toBe("NAME_DOT");
    expect(spaceNameDefect(".")).toBe("NAME_DOT");
    expect(spaceNameDefect("../foo")).toBe("NAME_BAD_CHAR");
    expect(spaceNameDefect("a/b")).toBe("NAME_BAD_CHAR");
    expect(spaceNameDefect("a..b")).toBeNull(); // dots INSIDE are inert without a separator
    // Option-shaped and unsafe characters (whitespace, control, non-ASCII).
    expect(spaceNameDefect("-leading")).toBe("NAME_LEADING_DASH");
    expect(spaceNameDefect("a b")).toBe("NAME_BAD_CHAR");
    expect(spaceNameDefect("a\tb")).toBe("NAME_BAD_CHAR");
    expect(spaceNameDefect("a\nb")).toBe("NAME_BAD_CHAR");
    expect(spaceNameDefect("a\\b")).toBe("NAME_BAD_CHAR");
    expect(spaceNameDefect("媒体库")).toBe("NAME_BAD_CHAR");
    expect(spaceNameDefect("a".repeat(128))).toBe("NAME_TOO_LONG");
  });

  it("keeps accepting a normal name (zero change on the safe path)", () => {
    const body = redundantCreateBodyForPlan(RAID1_OPTION, "vault");
    expect(body.mountPoint).toBe("/srv/spaces/vault");
  });
});

describe("storage/spaces/create-disk wire pin (storage_spaces.go)", () => {
  const outcome = {
    spaceUid: "sp-media",
    name: "media",
    management: "MANAGED",
    bindingUid: "bd-1",
    fsUuid: "fs-uuid-1",
    mountUid: "mt-1",
    mountState: "SETTLED",
    mountPoint: "/srv/spaces/media",
    fstabBackupPath: "/var/lib/naslo/fstab.backup",
  };

  it("POSTs the route literal; body field-for-field, identity expectations omitted when absent", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, outcome));
    await createStorageSpaceDisk({
      name: "media",
      deviceMajorMinor: "8:16",
      deviceRef: "/dev/sdb",
      expectedSizeBytes: 500107862016,
      mountPoint: "/srv/spaces/media",
      fsType: "ext4",
    });
    const { url, init } = lastCall();
    // storage_spaces.go mux literal.
    expect(STORAGE_SPACES_CREATE_DISK_PATH).toBe("/api/v1/storage/spaces/create-disk");
    expect(url).toBe(managerPath(STORAGE_SPACES_CREATE_DISK_PATH));
    expect(init.method).toBe("POST");
    expect(headersOf(init)["Content-Type"]).toBe("application/json");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    // expectedWwn/expectedSerial/mountOptions absent (omitempty) — the
    // plan did not carry strong fields, the gate closes on major:minor
    // + blank assumption; expectedSizeBytes IS the plan-moment expectation.
    expect(JSON.parse(String(init.body))).toEqual({
      name: "media",
      deviceMajorMinor: "8:16",
      deviceRef: "/dev/sdb",
      expectedSizeBytes: 500107862016,
      mountPoint: "/srv/spaces/media",
      fsType: "ext4",
    });
  });

  it("decodes StorageSpaceOutcomeView field-for-field (every field present)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, outcome));
    const got = await createStorageSpaceDisk({
      name: "media",
      deviceMajorMinor: "8:16",
      deviceRef: "/dev/sdb",
      expectedWwn: "0x5000cca",
      expectedSerial: "SERIAL-1",
      mountPoint: "/srv/spaces/media",
      fsType: "ext4",
      mountOptions: "defaults",
    });
    expect(got).toEqual(outcome);
    // When the plan DID carry strong fields they ride verbatim.
    expect(JSON.parse(String(lastCall().init.body))).toEqual({
      name: "media",
      deviceMajorMinor: "8:16",
      deviceRef: "/dev/sdb",
      expectedWwn: "0x5000cca",
      expectedSerial: "SERIAL-1",
      mountPoint: "/srv/spaces/media",
      fsType: "ext4",
      mountOptions: "defaults",
    });
  });

  it("surfaces a four-leg gate refusal as a typed OBSERVATION_STALE ApiError (409)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(409, {
        error: { code: "OBSERVATION_STALE", message: "no fresh complete device scan" },
      }),
    );
    const err = await createStorageSpaceDisk({
      name: "media",
      deviceMajorMinor: "8:16",
      deviceRef: "/dev/sdb",
      mountPoint: "/srv/spaces/media",
      fsType: "ext4",
    }).then(
      () => null,
      (e: unknown) => e,
    );
    expect(isApiError(err)).toBe(true);
    const apiErr = err as ApiError;
    expect(apiErr.code).toBe("OBSERVATION_STALE");
    expect(apiErr.status).toBe(409);
    expect(apiErr.message).toBe("no fresh complete device scan");
  });
});

/*
 * Storage authorization rows wire pins (naslo-oivm.1). Every assertion
 * pins ONE wire fact against internal/api/storage_grants.go:
 *
 *  - routes: GET /api/v1/storage/{uid}/grants,
 *    PUT/DELETE /api/v1/storage/{uid}/grants/{subject} (route literals);
 *  - the grants view decodes field-for-field (direct rows + inherited
 *    source annotation); empty sets stay [];
 *  - PUT carries NO body (Storage grants are FULL RW only — no access
 *    axis) and the subject escapes verbatim ("group:" → %3A);
 *  - DELETE answers {spaceUid, subject}; a missing row is typed 404
 *    NOT_FOUND, an unbound space is typed 409 DEPENDENCY_BLOCKED —
 *    pass-through, never retried.
 */
describe("storage grants wire pin (naslo-oivm.1)", () => {
  it("GETs /api/v1/storage/spaces/{uid}/grants and decodes the view field-for-field", async () => {
    const row = {
      spaceUid: "spc-1",
      subject: "usr-alice",
      createdAt: "2026-10-10T08:00:00.000Z",
      updatedAt: "2026-10-10T08:00:00.000Z",
    };
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        spaceUid: "spc-1",
        grants: [row],
        inherited: [
          {
            subject: "group:media",
            sourceSpaceUid: "spc-parent",
            sourceSpaceName: "srv",
            sourceSpacePath: "/srv/export",
          },
        ],
      }),
    );
    const res = await listStorageGrants("spc-1");
    const { url, init } = lastCall();
    expect(STORAGE_GRANTS_PATH).toBe("/api/v1/storage/spaces/{uid}/grants"); // route literal
    expect(url).toBe(managerPath("/api/v1/storage/spaces/spc-1/grants"));
    expect(init.method).toBe("GET");
    expect(res.spaceUid).toBe("spc-1");
    expect(res.grants).toEqual([row]); // every StorageGrantView field survives
    expect(res.inherited).toEqual([
      {
        subject: "group:media",
        sourceSpaceUid: "spc-parent",
        sourceSpaceName: "srv",
        sourceSpacePath: "/srv/export",
      },
    ]);
  });

  it("serializes empty grants and inherited sets as [] (never null)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { spaceUid: "spc-1", grants: [], inherited: [] }),
    );
    const res = await listStorageGrants("spc-1");
    expect(res.grants).toEqual([]);
    expect(res.inherited).toEqual([]);
  });

  it("PUTs the subject verbatim (colon escapes to %3A) with NO body", async () => {
    const stored = {
      spaceUid: "spc-1",
      subject: "group:media",
      createdAt: "2026-10-10T08:00:00.000Z",
      updatedAt: "2026-10-10T08:00:00.000Z",
    };
    fetchMock.mockImplementation(async () => jsonResponse(200, stored));
    const row = await setStorageGrant("spc-1", "group:media");
    const { url, init } = lastCall();
    expect(STORAGE_GRANT_PATH).toBe("/api/v1/storage/spaces/{uid}/grants/{subject}"); // route literal
    expect(url).toBe(managerPath("/api/v1/storage/spaces/spc-1/grants/group%3Amedia"));
    expect(init.method).toBe("PUT");
    expect(init.body).toBeUndefined(); // full RW only — no access axis to set
    expect(row).toEqual(stored);
  });

  it("DELETEs the row and answers the location fact; typed refusals pass through", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { spaceUid: "spc-1", subject: "usr-alice" }),
    );
    const res = await deleteStorageGrant("spc-1", "usr-alice");
    const { url, init } = lastCall();
    expect(url).toBe(managerPath("/api/v1/storage/spaces/spc-1/grants/usr-alice"));
    expect(init.method).toBe("DELETE");
    expect(res).toEqual({ spaceUid: "spc-1", subject: "usr-alice" });

    fetchMock.mockImplementation(async () =>
      jsonResponse(404, {
        error: { code: "NOT_FOUND", message: "grant row not found" },
      }),
    );
    const missing = await deleteStorageGrant("spc-1", "usr-gone").catch((e) => e);
    expect(isApiError(missing)).toBe(true);
    expect((missing as ApiError).code).toBe("NOT_FOUND");

    fetchMock.mockImplementation(async () =>
      jsonResponse(409, {
        error: {
          code: "DEPENDENCY_BLOCKED",
          message: "storage space spc-1 carries no bound path: grants attach to an addressable space only",
        },
      }),
    );
    const unbound = await setStorageGrant("spc-1", "usr-alice").catch((e) => e);
    expect((unbound as ApiError).code).toBe("DEPENDENCY_BLOCKED");
  });
});

/*
 * Space destroy / migrate wire pins (naslo-gnrp). Every assertion pins
 * ONE wire fact against internal/api/storage_spaces.go (destroy family)
 * and internal/api/storage_migrations.go (migrate):
 *
 *  - destroy-plan: POST /api/v1/storage/spaces/{uid}/destroy-plan (route
 *    literal, NO body); StorageDestroyPlanView decodes field-for-field,
 *    omitempty fsUuid stays absent, members is the erasure scope;
 *  - destroy: POST /api/v1/storage/spaces/{uid}/destroy with the
 *    {anchor, confirm} body field-for-field (NO If-Match — the anchor IS
 *    the entity-version precondition); StorageDestroyOutcomeView decodes
 *    with the per-member receipts;
 *  - migrate: POST /api/v1/storage/spaces/{uid}/migrate with the
 *    StorageMigrateRequest body field-for-field (identity expectations
 *    omitted when absent — omitempty); StorageMigrationView decodes;
 *  - typed refusals pass through verbatim: the gate's
 *    SYSTEM_DEVICE_PROTECTED / DEVICE_IDENTITY_MISMATCH (409) and
 *    migrate's MIGRATION_WRITE_WINDOW_OPEN (409) surface as ApiError
 *    with the server's code and message verbatim.
 */
import {
  destroyStorageSpace,
  migrateStorageSpace,
  storageSpaceDestroyPlan,
  STORAGE_SPACES_DESTROY_PATH,
  STORAGE_SPACES_DESTROY_PLAN_PATH,
  STORAGE_SPACES_MIGRATE_PATH,
} from "./storageSpaces.ts";

describe("space destroy wire pin (naslo-gnrp)", () => {
  beforeEach(() => {
    vi.stubGlobal("fetch", fetchMock);
    fetchMock.mockReset();
    document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
  });

  it("destroy-plan POSTs the route literal with NO body and decodes the plan field-for-field", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        spaceUid: "sp-1",
        bindingUid: "bd-1",
        deviceName: "sdb",
        deviceMajorMinor: "8:16",
        identity: "CONFIRMED",
        anchor: "anch-1",
        members: [{ deviceName: "sdb", deviceMajorMinor: "8:16" }],
      }),
    );
    const plan = await storageSpaceDestroyPlan("sp/1");
    expect(lastCall().url).toBe(managerPath(STORAGE_SPACES_DESTROY_PLAN_PATH.replace("{uid}", "sp%2F1")));
    expect(lastCall().init.method).toBe("POST");
    expect(lastCall().init.body).toBeUndefined();
    expect(headersOf(lastCall().init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    // Field-for-field: the omitempty fsUuid stays ABSENT (no invented "").
    expect("fsUuid" in plan).toBe(false);
    expect(plan).toEqual({
      spaceUid: "sp-1",
      bindingUid: "bd-1",
      deviceName: "sdb",
      deviceMajorMinor: "8:16",
      identity: "CONFIRMED",
      anchor: "anch-1",
      members: [{ deviceName: "sdb", deviceMajorMinor: "8:16" }],
    });
  });

  it("destroy POSTs {anchor, confirm} field-for-field and decodes the outcome with per-member receipts", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        spaceUid: "sp-1",
        name: "media",
        management: "External",
        deviceRef: "/dev/block/8:16",
        cleared: true,
        clearedFsUuid: "fs-1",
        deviceMajorMinor: "8:16",
        memberReceipts: [{ deviceRef: "/dev/block/8:16", cleared: true, deviceMajorMinor: "8:16" }],
      }),
    );
    const outcome = await destroyStorageSpace("sp-1", { anchor: "anch-1", confirm: true });
    expect(lastCall().url).toBe(managerPath(STORAGE_SPACES_DESTROY_PATH.replace("{uid}", "sp-1")));
    expect(lastCall().init.method).toBe("POST");
    expect(JSON.parse(String(lastCall().init.body))).toEqual({ anchor: "anch-1", confirm: true });
    expect(outcome.memberReceipts).toHaveLength(1);
    expect(outcome.cleared).toBe(true);
  });

  it("surfaces the gate's identity legs as typed ApiErrors (SYSTEM_DEVICE_PROTECTED / DEVICE_IDENTITY_MISMATCH, 409)", async () => {
    for (const [code, message] of [
      ["SYSTEM_DEVICE_PROTECTED", "target device 8:16 carries the system boot filesystem"],
      ["DEVICE_IDENTITY_MISMATCH", "destroy anchor no longer matches the freshest observation"],
    ] as const) {
      fetchMock.mockReset();
      fetchMock.mockImplementation(async () =>
        jsonResponse(409, { error: { code, message } }),
      );
      const err = await destroyStorageSpace("sp-1", { anchor: "anch-1", confirm: true }).then(
        () => null,
        (e: unknown) => e,
      );
      expect(isApiError(err)).toBe(true);
      const apiErr = err as ApiError;
      expect(apiErr.code).toBe(code);
      expect(apiErr.status).toBe(409);
      expect(apiErr.message).toBe(message);
    }
  });
});

describe("space migrate wire pin (naslo-gnrp)", () => {
  beforeEach(() => {
    vi.stubGlobal("fetch", fetchMock);
    fetchMock.mockReset();
    document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
  });

  it("POSTs the StorageMigrateRequest body field-for-field and decodes the ledger row", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        uid: "mig-1",
        spaceUid: "sp-1",
        phase: "VALIDATE",
        outcome: "SUCCEEDED",
        targetDeviceRef: "/dev/disk/by-id/wwn-B",
        targetMajorMinor: "8:32",
        targetFsType: "ext4",
        targetStagingMount: "/srv/migrate-staging/sp-1",
        targetFsUuid: "fs-new",
        sourceFsUuid: "fs-old",
        sourceDeviceRef: "/dev/disk/by-id/wwn-A",
        sourceDigest: "d1",
        targetDigest: "d1",
        entityVersion: 1,
        createdAt: "2026-10-12T08:00:00.000Z",
        updatedAt: "2026-10-12T08:05:00.000Z",
      }),
    );
    const row = await migrateStorageSpace("sp-1", {
      deviceMajorMinor: "8:32",
      deviceRef: "/dev/disk/by-id/wwn-B",
      expectedWwn: "wwn-B",
      fsType: "ext4",
      stagingMountPoint: "/srv/migrate-staging/sp-1",
    });
    expect(lastCall().url).toBe(managerPath(STORAGE_SPACES_MIGRATE_PATH.replace("{uid}", "sp-1")));
    expect(lastCall().init.method).toBe("POST");
    // Identity expectations ride omitempty: absent fields stay absent.
    expect(JSON.parse(String(lastCall().init.body))).toEqual({
      deviceMajorMinor: "8:32",
      deviceRef: "/dev/disk/by-id/wwn-B",
      expectedWwn: "wwn-B",
      fsType: "ext4",
      stagingMountPoint: "/srv/migrate-staging/sp-1",
    });
    // The frozen vocabulary rides verbatim.
    expect(row.phase).toBe("VALIDATE");
    expect(row.outcome).toBe("SUCCEEDED");
  });

  it("surfaces the write-window refusal as a typed MIGRATION_WRITE_WINDOW_OPEN ApiError (409)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(409, {
        error: {
          code: "MIGRATION_WRITE_WINDOW_OPEN",
          message: "external writes cannot be proven stopped; the source is kept",
        },
      }),
    );
    const err = await migrateStorageSpace("sp-1", {
      deviceMajorMinor: "8:32",
      deviceRef: "/dev/disk/by-id/wwn-B",
      fsType: "ext4",
      stagingMountPoint: "/srv/migrate-staging/sp-1",
    }).then(
      () => null,
      (e: unknown) => e,
    );
    expect(isApiError(err)).toBe(true);
    const apiErr = err as ApiError;
    expect(apiErr.code).toBe("MIGRATION_WRITE_WINDOW_OPEN");
    expect(apiErr.status).toBe(409);
    expect(apiErr.message).toBe("external writes cannot be proven stopped; the source is kept");
  });
});

/*
 * Space release + migration adjudicate wire pins (naslo-62zc). Both
 * endpoints already existed server-side; the typed client closes the
 * gap the gnrp ruling left honestly open (no UI consumption face — until
 * now, wired against the SAME Go files as source of truth):
 *
 *  - release leg: POST /api/v1/storage/spaces/{uid}/release
 *    (internal/api/storage.go handleReleaseSpace). If-Match carries the
 *    caller's READ entityVersion (baseline-confirm word shape):
 *    missing/non-integer is a typed 428 zero-effect answer; a stale
 *    version comes back RESOURCE_VERSION_CONFLICT (409) carrying the
 *    current version; an External space is SPACE_NOT_MANAGED (409).
 *    Success answers {uid} only — the current facts come from the
 *    client's re-read (写后必观察).
 *  - adjudicate leg: POST
 *    /api/v1/storage/migrations/{migrationUid}/adjudicate
 *    (internal/api/storage_migrations.go handleAdjudicate). No body —
 *    the handler decodes none. 200 answers the SETTLED row projection;
 *    terminal rows never revive and an active runner's row refuses
 *    MIGRATION_NOT_ADJUDICABLE (409) verbatim.
 */
describe("space release + migration adjudicate wire pins (naslo-62zc)", () => {
  beforeEach(() => {
    vi.stubGlobal("fetch", fetchMock);
    fetchMock.mockReset();
    document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
  });

  it("release: POSTs the route literal with If-Match = the read entityVersion and no body; decodes {uid}", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { uid: "sp-1" }));
    const ack = await releaseStorageSpace("sp-1", 7);
    expect(STORAGE_SPACES_RELEASE_PATH).toBe("/api/v1/storage/spaces/{uid}/release");
    expect(lastCall().url).toBe(managerPath("/api/v1/storage/spaces/sp-1/release"));
    expect(lastCall().init.method).toBe("POST");
    // The CAS precondition rides the If-Match header VERBATIM (baseline
    // word shape): absent/non-integer is the server's typed 428 leg, so
    // the client always sends the integer it read.
    expect(headersOf(lastCall().init)["If-Match"]).toBe("7");
    expect(headersOf(lastCall().init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    // No body: the endpoint takes no request payload (storage.go).
    expect(lastCall().init.body).toBeUndefined();
    // Success answers only the uid — current facts come from the re-read.
    expect(ack).toEqual({ uid: "sp-1" });
  });

  it("release: a stale CAS submit surfaces RESOURCE_VERSION_CONFLICT verbatim (409, current version in details)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(409, {
        error: {
          code: "RESOURCE_VERSION_CONFLICT",
          message: "storage space sp-2 changed under the caller: expected entity_version 2, current 5",
          details: { uid: "sp-2", expectedVersion: "2", currentVersion: "5" },
        },
      }),
    );
    const err = await releaseStorageSpace("sp-2", 2).then(
      () => null,
      (e: unknown) => e,
    );
    expect(isApiError(err)).toBe(true);
    const apiErr = err as ApiError;
    expect(apiErr.code).toBe("RESOURCE_VERSION_CONFLICT");
    expect(apiErr.status).toBe(409);
    expect(apiErr.message).toBe(
      "storage space sp-2 changed under the caller: expected entity_version 2, current 5",
    );
    expect(apiErr.wire.details).toEqual({
      uid: "sp-2",
      expectedVersion: "2",
      currentVersion: "5",
    });
  });

  it("release: an already-External space surfaces SPACE_NOT_MANAGED verbatim (409)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(409, {
        error: {
          code: "SPACE_NOT_MANAGED",
          message: "space sp-3 is External: releasing requires a managed space",
          details: { uid: "sp-3" },
        },
      }),
    );
    const err = await releaseStorageSpace("sp-3", 4).then(
      () => null,
      (e: unknown) => e,
    );
    expect(isApiError(err)).toBe(true);
    const apiErr = err as ApiError;
    expect(apiErr.code).toBe("SPACE_NOT_MANAGED");
    expect(apiErr.status).toBe(409);
    expect(apiErr.message).toBe("space sp-3 is External: releasing requires a managed space");
  });

  it("adjudicate: POSTs the route literal with the migrationUid substituted and no body; decodes the settled row", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        uid: "smig-1",
        spaceUid: "sp-1",
        phase: "VALIDATE",
        outcome: "SUCCEEDED",
        targetDeviceRef: "/dev/disk/by-id/wwn-B",
        targetMajorMinor: "8:32",
        targetFsType: "ext4",
        targetStagingMount: "/srv/migrate-staging/sp-1",
        targetFsUuid: "fs-new",
        sourceFsUuid: "fs-old",
        sourceDeviceRef: "/dev/disk/by-id/wwn-A",
        sourceDigest: "d1",
        targetDigest: "d1",
        entityVersion: 2,
        createdAt: "2026-10-12T08:00:00.000Z",
        updatedAt: "2026-10-13T09:00:00.000Z",
      }),
    );
    const row = await adjudicateStorageMigration("smig-1");
    expect(STORAGE_MIGRATIONS_ADJUDICATE_PATH).toBe(
      "/api/v1/storage/migrations/{migrationUid}/adjudicate",
    );
    expect(lastCall().url).toBe(managerPath("/api/v1/storage/migrations/smig-1/adjudicate"));
    expect(lastCall().init.method).toBe("POST");
    // The handler decodes no body — the client sends none.
    expect(lastCall().init.body).toBeUndefined();
    expect(headersOf(lastCall().init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    // The 200 answer IS the settled row projection (post-decision
    // re-read), the frozen vocabulary verbatim.
    expect(row.outcome).toBe("SUCCEEDED");
    expect(row.phase).toBe("VALIDATE");
    expect(row.uid).toBe("smig-1");
    expect(row.spaceUid).toBe("sp-1");
    expect(row.entityVersion).toBe(2);
  });

  it("adjudicate: a terminal row refuses MIGRATION_NOT_ADJUDICABLE verbatim (409) — no silent success", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(409, {
        error: {
          code: "MIGRATION_NOT_ADJUDICABLE",
          message: "migration smig-1 is SUCCEEDED: terminal rows are evidence, never revived",
          details: { uid: "smig-1", outcome: "SUCCEEDED" },
        },
      }),
    );
    const err = await adjudicateStorageMigration("smig-1").then(
      () => null,
      (e: unknown) => e,
    );
    expect(isApiError(err)).toBe(true);
    const apiErr = err as ApiError;
    expect(apiErr.code).toBe("MIGRATION_NOT_ADJUDICABLE");
    expect(apiErr.status).toBe(409);
    expect(apiErr.message).toBe(
      "migration smig-1 is SUCCEEDED: terminal rows are evidence, never revived",
    );
  });
});
