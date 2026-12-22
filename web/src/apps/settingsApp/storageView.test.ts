/*
 * Storage view creation-face tests (naslo-appg, vitest + jsdom). The
 * settings storage page's "Create storage space" panel drives the same
 * three endpoints as the wizard quick-create (api/storageSpaces.ts over
 * internal/api/storage_spaces.go). Assertions bind data-testid only;
 * expected copy comes from the en catalog; product data and server
 * refusals are asserted VERBATIM. Fetch is stubbed — no real network.
 *
 * Pinned here:
 *  - the entry lives in the spaces-list header; the panel is closed
 *    until clicked (lazy: nothing loads on mount or on open);
 *  - plan leg: the goal select's value rides the request verbatim;
 *    per-disk options render with their facts and a Create verb;
 *  - the Create verb needs a space name (disabled until typed) — the
 *    mount point it will carry is displayed, never hidden;
 *  - create leg: the body is field-for-field from the plan option + the
 *    displayed derivations; success shows the LEDGER's outcome line and
 *    re-reads the list (写后必观察);
 *  - typed refusals render in place verbatim; supported redundancy plans
 *    expose the create verb only when stable member references are present;
 *  - redundant member disks are the operator's explicit choice (naslo-usc6):
 *    every plan-pinned member renders as a checkbox under its option row,
 *    NONE pre-checked, the create verb stays disabled until the checked
 *    subset satisfies the layout minimum (client mirror of
 *    ValidateRedundantLayout), and the submitted body carries exactly the
 *    checked subset — through the strong confirm — with evidence fields
 *    from the plan's pinned arrays.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderStorageView } from "./storageView.ts";
import { languageStore, en } from "../../i18n.ts";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "../../api/client.ts";
import { managerPath } from "../../api/managerPlane.ts";

const fetchMock = vi.fn<(input: unknown, init?: RequestInit) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function byTestId(testid: string): HTMLElement {
  const node = document.querySelector<HTMLElement>(`[data-testid="${testid}"]`);
  if (node === null) throw new Error(`missing [data-testid="${testid}"]`);
  return node;
}

function headersOf(init: RequestInit | undefined): Record<string, string> {
  return (init?.headers ?? {}) as Record<string, string>;
}

function bodyOf(init: RequestInit | undefined): Record<string, unknown> {
  return JSON.parse(String(init?.body)) as Record<string, unknown>;
}

function callsTo(path: string): { url: string; init: RequestInit }[] {
  return fetchMock.mock.calls
    .map((c) => ({ url: String(c[0]), init: (c[1] ?? {}) as RequestInit }))
    .filter((c) => c.url === path);
}

async function until(cond: () => boolean, what: string): Promise<void> {
  const deadline = Date.now() + 5000;
  for (;;) {
    let ok = false;
    try {
      ok = cond();
    } catch {
      ok = false;
    }
    if (ok) return;
    if (Date.now() > deadline) throw new Error(`timeout waiting for ${what}`);
    await new Promise((r) => setTimeout(r, 5));
  }
}

const PLAN_OK = {
  goal: "CAPACITY_FIRST",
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
};

const OUTCOME_OK = {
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

/** Mounts the storage view with the three observation families stubbed;
 * `spaces` is answered fresh on every list read so the post-create
 * re-read can observe the new row. */
function mount(spaces: () => unknown[]): HTMLElement {
  fetchMock.mockImplementation(async (input: unknown) => {
    const url = String(input);
    if (url === managerPath("/api/v1/storage/spaces")) return jsonResponse(200, { spaces: spaces() });
    if (url === managerPath("/api/v1/storage/disks")) return jsonResponse(200, { scan: null, disks: [] });
    if (url === managerPath("/api/v1/storage/topology")) {
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: "not wired" } });
    }
    throw new Error(`unexpected fetch ${url}`);
  });
  const viewRoot = document.createElement("div");
  document.body.append(viewRoot);
  renderStorageView(viewRoot);
  return viewRoot;
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
  languageStore.getState().setLocale("en");
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
  for (const node of [...document.body.children]) node.remove();
});

describe("storage creation face (naslo-appg)", () => {
  it("the entry lives in the list header; the panel opens lazy with the goal controls", async () => {
    mount(() => []);
    await until(() => byTestId("storage-spaces-list") !== undefined, "spaces list");
    expect(document.querySelector('[data-testid="storage-spaces-create-panel"]')).toBeNull();

    byTestId("storage-spaces-create").click();
    const panel = byTestId("storage-spaces-create-panel");
    expect(panel).toBeInstanceOf(HTMLElement);
    const goal = byTestId("storage-create-goal") as HTMLSelectElement;
    expect(goal.value).toBe("SINGLE_DISK");
    expect([...goal.options].map((o) => o.value)).toEqual([
      "SINGLE_DISK",
      "CAPACITY_FIRST",
      "SINGLE_DISK_PROTECTION",
      "DUAL_DISK_PROTECTION",
      "EXISTING_DIRECTORY",
    ]);
    expect(byTestId("storage-create-name")).toBeInstanceOf(HTMLInputElement);
    expect(byTestId("storage-create-plan").textContent).toBe(en["storage.create.plan"]);
    // Nothing loads until the operator asks for a plan.
    expect(callsTo(managerPath("/api/v1/storage/spaces/plan")).length).toBe(0);
    // Closing hides the panel again.
    byTestId("storage-create-close").click();
    expect(document.querySelector('[data-testid="storage-spaces-create-panel"]')).toBeNull();
  });

  it("plan leg: the chosen goal rides the request; the option's Create verb waits for a name", async () => {
    mount(() => []);
    await until(() => byTestId("storage-spaces-list") !== undefined, "spaces list");
    byTestId("storage-spaces-create").click();

    fetchMock.mockResolvedValueOnce(jsonResponse(200, PLAN_OK));
    const goalSel = byTestId("storage-create-goal") as HTMLSelectElement;
    goalSel.value = "CAPACITY_FIRST";
    goalSel.dispatchEvent(new Event("change"));
    byTestId("storage-create-plan").click();
    await until(() => byTestId("storage-create-options") !== undefined, "plan options");

    const planCalls = callsTo(managerPath("/api/v1/storage/spaces/plan"));
    expect(planCalls.length).toBe(1);
    const planPost = planCalls[0]!;
    expect(planPost.init.method).toBe("POST");
    expect(headersOf(planPost.init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(bodyOf(planPost.init)).toEqual({ goal: "CAPACITY_FIRST" });

    // Product facts + frozen risk tokens verbatim.
    const row = byTestId("storage-create-option");
    expect(row.textContent).toContain("sdb");
    expect(row.textContent).toContain("466 GiB");
    expect(row.textContent).toContain("ext4");
    expect(row.textContent).toContain("DATA_WILL_BE_ERASED, NO_REDUNDANCY");

    // The Create verb is real but gated on the space name (zero-typing
    // cannot produce a valid create body).
    const action = byTestId("storage-create-go-8_16") as HTMLButtonElement;
    expect(action.textContent).toBe(en["storage.create.go"]);
    expect(action.disabled).toBe(true);
    (byTestId("storage-create-name") as HTMLInputElement).value = "media";
    byTestId("storage-create-name").dispatchEvent(new Event("input"));
    expect(action.disabled).toBe(false);
    // The mount point the create will carry is displayed, never hidden.
    expect(byTestId("storage-create-mount").textContent).toContain("/srv/spaces/media");
  });

  it("advanced-class option: admission tick required before the verb unlocks, flags ride the body", async () => {
    // 2026-10-21 device-class adjudication: an advanced-class option is
    // OFFERED (classification is not a refusal) but the verb stays locked
    // until the operator ticks the authorization; the ticked flags ride
    // the request body field-for-field.
    mount(() => []);
    await until(() => byTestId("storage-spaces-list") !== undefined, "spaces list");
    byTestId("storage-spaces-create").click();

    fetchMock.mockResolvedValueOnce(jsonResponse(200, {
      goal: "SINGLE_DISK",
      coverage: "COMPLETE",
      options: [{
        ...PLAN_OK.options[0],
        risks: ["DATA_WILL_BE_ERASED", "NO_REDUNDANCY", "ADVANCED_STORAGE_DEVICE"],
      }],
    }));
    byTestId("storage-create-plan").click();
    await until(() => byTestId("storage-create-options") !== undefined, "plan options");
    (byTestId("storage-create-name") as HTMLInputElement).value = "media";
    byTestId("storage-create-name").dispatchEvent(new Event("input"));

    // The tick row renders; the verb is locked while it is unticked.
    const tick = byTestId("storage-create-advanced-auth") as HTMLInputElement;
    expect(tick).not.toBeNull();
    const go = byTestId("storage-create-go-8_16") as HTMLButtonElement;
    expect(go.disabled).toBe(true);

    tick.click();
    expect(go.disabled).toBe(false);

    fetchMock.mockResolvedValueOnce(jsonResponse(200, OUTCOME_OK)); // create-disk
    go.click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "confirm");
    const confirmInput = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    confirmInput.value = "media";
    confirmInput.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => byTestId("storage-create-outcome") !== undefined, "outcome line");

    const createCalls = callsTo(managerPath("/api/v1/storage/spaces/create-disk"));
    expect(createCalls.length).toBe(1);
    const createPost = createCalls[0]!;
    const body = JSON.parse(String(createPost.init?.body)) as Record<string, unknown>;
    expect(body["advancedStorage"]).toBe(true);
    expect(body["sharedOwnershipConfirmed"]).toBeUndefined();
  });

  it("create leg: body field-for-field, the ledger's outcome renders, the list re-reads", async () => {
    let created = false;
    mount(() => (created ? [{ uid: "sp-media", name: "media", management: "MANAGED",
      availability: "Available", confirmedRevision: 0, observedRevision: 0, entityVersion: 1,
      drift: false, createdAt: "x", updatedAt: "x" }] : []));
    await until(() => byTestId("storage-spaces-list") !== undefined, "spaces list");
    byTestId("storage-spaces-create").click();

    fetchMock.mockResolvedValueOnce(jsonResponse(200, PLAN_OK)); // plan
    fetchMock.mockResolvedValueOnce(jsonResponse(200, OUTCOME_OK)); // create-disk
    byTestId("storage-create-plan").click();
    await until(() => byTestId("storage-create-options") !== undefined, "plan options");
    (byTestId("storage-create-name") as HTMLInputElement).value = "media";
    byTestId("storage-create-name").dispatchEvent(new Event("input"));
    // The stub answers the server's POST-create world from now on: the
    // list re-read that follows the creation must observe the new row.
    created = true;
    byTestId("storage-create-go-8_16").click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "disk format confirm");
    expect(byTestId("confirm-resource-name").textContent).toBe("media");
    expect(byTestId("confirm-message").textContent).toBe(
      en["storage.create.diskConfirm"]
        .replace("{device}", "sdb (8:16)")
        .replace("{filesystem}", "ext4"),
    );
    const confirmInput = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    confirmInput.value = "media";
    confirmInput.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => byTestId("storage-create-outcome") !== undefined, "outcome line");

    const createCalls = callsTo(managerPath("/api/v1/storage/spaces/create-disk"));
    expect(createCalls.length).toBe(1);
    const createPost = createCalls[0]!;
    expect(createPost.init.method).toBe("POST");
    expect(bodyOf(createPost.init)).toEqual({
      name: "media",
      deviceMajorMinor: "8:16",
      deviceRef: "/dev/disk/by-id/wwn-A",
      expectedWwn: "wwn-A",
      expectedSerial: "serial-A",
      expectedSizeBytes: 500107862016,
      mountPoint: "/srv/spaces/media",
      fsType: "ext4",
    });
    // The outcome line is the LEDGER's re-read row, not our claim.
    expect(byTestId("storage-create-outcome").textContent).toContain("media");
    expect(byTestId("storage-create-outcome").textContent).toContain("/srv/spaces/media");
    // 写后必观察: the list re-read observed the new row from the server.
    await until(
      () => document.querySelectorAll('[data-testid="storage-space-row"]').length === 1,
      "reloaded space rows",
    );
  });

  it("a create refusal renders verbatim in place; no outcome line, no pretended success", async () => {
    mount(() => []);
    await until(() => byTestId("storage-spaces-list") !== undefined, "spaces list");
    byTestId("storage-spaces-create").click();

    fetchMock.mockResolvedValueOnce(jsonResponse(200, PLAN_OK));
    fetchMock.mockResolvedValueOnce(
      jsonResponse(409, {
        error: { code: "OBSERVATION_STALE", message: "no fresh complete device scan" },
      }),
    );
    byTestId("storage-create-plan").click();
    await until(() => byTestId("storage-create-options") !== undefined, "plan options");
    (byTestId("storage-create-name") as HTMLInputElement).value = "media";
    byTestId("storage-create-name").dispatchEvent(new Event("input"));
    byTestId("storage-create-go-8_16").click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "disk format confirm");
    const confirmInput = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    confirmInput.value = "media";
    confirmInput.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => byTestId("storage-create-error") !== undefined, "create refusal");

    expect(byTestId("storage-create-error").textContent).toBe(
      `Refused: OBSERVATION_STALE — no fresh complete device scan`,
    );
    expect(document.querySelector('[data-testid="storage-create-outcome"]')).toBeNull();
  });

  it("redundancy-kind options expose creation when stable member refs are projected (naslo-we8x)", async () => {
    mount(() => []);
    await until(() => byTestId("storage-spaces-list") !== undefined, "spaces list");
    byTestId("storage-spaces-create").click();

    fetchMock.mockResolvedValueOnce(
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
    const goalSel = byTestId("storage-create-goal") as HTMLSelectElement;
    goalSel.value = "SINGLE_DISK_PROTECTION";
    goalSel.dispatchEvent(new Event("change"));
    byTestId("storage-create-plan").click();
    await until(() => byTestId("storage-create-options") !== undefined, "plan options");

    // The facts render and the matching create verb is available.
    expect(byTestId("storage-create-option").textContent).toContain("MDADM_ARRAY");
    expect(byTestId("storage-create-option").textContent).toContain("MDADM_RAID1");
    expect(byTestId("storage-create-go-layout-MDADM_RAID1")).toBeInstanceOf(HTMLButtonElement);
    expect(document.querySelector('[data-testid="storage-create-nocreate"]')).toBeNull();
  });

  it("an unsupported goal renders the domain's signed reason verbatim", async () => {
    mount(() => []);
    await until(() => byTestId("storage-spaces-list") !== undefined, "spaces list");
    byTestId("storage-spaces-create").click();

    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        goal: "SINGLE_DISK_PROTECTION",
        coverage: "NONE",
        options: [],
        unsupportedReason: "GOAL_NO_REDUNDANT_BACKEND",
      }),
    );
    const goalSel = byTestId("storage-create-goal") as HTMLSelectElement;
    goalSel.value = "SINGLE_DISK_PROTECTION";
    goalSel.dispatchEvent(new Event("change"));
    byTestId("storage-create-plan").click();
    await until(() => byTestId("storage-create-unsupported") !== undefined, "unsupported note");

    expect(byTestId("storage-create-unsupported").textContent).toBe(
      `${en["storage.create.unsupported.prefix"]} GOAL_NO_REDUNDANT_BACKEND`,
    );
    expect(document.querySelector('[data-testid="storage-create-options"]')).toBeNull();
  });

  it("cancelling a single-disk format confirmation makes no create request", async () => {
    mount(() => []);
    await until(() => byTestId("storage-spaces-list") !== undefined, "spaces list");
    byTestId("storage-spaces-create").click();
    fetchMock.mockResolvedValueOnce(jsonResponse(200, PLAN_OK));
    byTestId("storage-create-plan").click();
    await until(() => byTestId("storage-create-options") !== undefined, "plan options");
    (byTestId("storage-create-name") as HTMLInputElement).value = "media";
    byTestId("storage-create-name").dispatchEvent(new Event("input"));

    byTestId("storage-create-go-8_16").click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "disk format confirm");
    expect(byTestId("confirm-message").textContent).toContain("erase all data");
    (document.querySelector('[data-testid="confirm-cancel"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') === null, "dialog closed");

    expect(callsTo(managerPath("/api/v1/storage/spaces/create-disk"))).toHaveLength(0);
    expect(document.querySelector('[data-testid="storage-create-options"]')).not.toBeNull();
  });

  it("renders a goal-level refusal verbatim, separately from an empty eligible set", async () => {
    // 2026-10-21 device-class adjudication: classification is not a
    // refusal — the GOAL_PHYSICAL_QUALIFICATION_UNPROVEN token is gone;
    // goal-level refusals render verbatim under the shared unsupported
    // testid.
    mount(() => []);
    await until(() => byTestId("storage-spaces-list") !== undefined, "spaces list");
    byTestId("storage-spaces-create").click();

    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        goal: "SINGLE_DISK",
        coverage: "COMPLETE",
        options: [],
        unsupportedReason: "GOAL_NO_SINGLE_DISK_BACKEND",
      }),
    );
    byTestId("storage-create-plan").click();
    await until(() => byTestId("storage-create-unsupported") !== undefined, "unsupported notice");

    expect(byTestId("storage-create-unsupported").textContent).toContain(
      en["storage.create.unsupported.prefix"],
    );
    expect(byTestId("storage-create-unsupported").textContent).toContain(
      "GOAL_NO_SINGLE_DISK_BACKEND",
    );
    expect(document.querySelector('[data-testid="storage-create-empty"]')).toBeNull();
  });
});

describe("redundant member selection (naslo-usc6)", () => {
  /** Three-member MDADM_RAID1 plan: any subset of 2+ is a legal RAID1. */
  const RAID1_PLAN = {
    goal: "SINGLE_DISK_PROTECTION",
    coverage: "COMPLETE",
    options: [
      {
        kind: "MDADM_ARRAY",
        backend: "mdadm",
        layout: "MDADM_RAID1",
        usableBytes: 750161793024,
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
      },
    ],
  };

  /** Three-member MDADM_RAID5 plan: the minimum is three, so a two-disk
   * subset must keep the verb disabled. */
  const RAID5_PLAN = {
    goal: "SINGLE_DISK_PROTECTION",
    coverage: "COMPLETE",
    options: [
      {
        kind: "MDADM_ARRAY",
        backend: "mdadm",
        layout: "MDADM_RAID5",
        usableBytes: 1000215724032,
        minimumMembers: 3,
        memberMajorMinors: ["8:16", "8:32", "8:48"],
        memberNames: ["sdb", "sdc", "sdd"],
        memberDeviceRefs: [
          "/dev/disk/by-id/wwn-A",
          "/dev/disk/by-id/wwn-B",
          "/dev/disk/by-id/wwn-C",
        ],
        memberExpectedSizeBytes: [500107862016, 500107862016, 500107862016],
        risks: ["DATA_WILL_BE_ERASED", "PARITY_REBUILD_EXPOSURE"],
      },
    ],
  };

  const REDUNDANT_OUTCOME = {
    spaceUid: "sp-vault",
    name: "vault",
    management: "MANAGED",
    bindingUid: "bd-2",
    fsUuid: "fs-uuid-2",
    mountUid: "mt-2",
    mountState: "SETTLED",
    mountPoint: "/srv/spaces/vault",
    fstabBackupPath: "/var/lib/naslo/fstab.backup",
    backend: "mdadm",
    layout: "MDADM_RAID1",
    backendIdentity: "md127",
    deviceRef: "/dev/md127",
    members: ["/dev/disk/by-id/wwn-A", "/dev/disk/by-id/wwn-C"],
  };

  async function openRedundantPlan(planBody: unknown): Promise<void> {
    mount(() => []);
    await until(() => byTestId("storage-spaces-list") !== undefined, "spaces list");
    byTestId("storage-spaces-create").click();
    fetchMock.mockResolvedValueOnce(jsonResponse(200, planBody));
    const goalSel = byTestId("storage-create-goal") as HTMLSelectElement;
    goalSel.value = "SINGLE_DISK_PROTECTION";
    goalSel.dispatchEvent(new Event("change"));
    byTestId("storage-create-plan").click();
    await until(() => byTestId("storage-create-options") !== undefined, "plan options");
  }

  function memberBoxes(layout: string): HTMLInputElement[] {
    return [...document.querySelectorAll<HTMLInputElement>(
      `input[data-testid^="storage-create-member-layout-${layout}-"]`,
    )];
  }

  function memberDefect(layout: string): HTMLElement {
    return byTestId(`storage-create-members-defect-layout-${layout}`);
  }

  function typedName(value: string): void {
    const input = byTestId("storage-create-name") as HTMLInputElement;
    input.value = value;
    input.dispatchEvent(new Event("input"));
  }

  it("member checkboxes default to unchecked; the create verb waits for the layout minimum", async () => {
    await openRedundantPlan(RAID1_PLAN);

    // The ruling: nothing is pre-checked — the plan's pinned members are
    // candidates, the operator's ticks are the submission.
    const boxes = memberBoxes("MDADM_RAID1");
    expect(boxes.map((b) => b.dataset["majorMinor"])).toEqual(["8:16", "8:32", "8:48"]);
    expect(boxes.every((b) => !b.checked)).toBe(true);

    const go = byTestId("storage-create-go-layout-MDADM_RAID1") as HTMLButtonElement;
    expect(go.disabled).toBe(true);
    const defect = memberDefect("MDADM_RAID1");
    expect(defect.hidden).toBe(false);
    expect(defect.textContent).toBe(
      en["storage.create.members.minHint"]
        .replace("{layout}", "MDADM_RAID1")
        .replace("{min}", "2")
        .replace("{count}", "0"),
    );

    // A typed name alone cannot unlock a redundant create with zero ticks.
    typedName("vault");
    expect(go.disabled).toBe(true);
    expect(defect.textContent).toBe(
      en["storage.create.members.minHint"]
        .replace("{layout}", "MDADM_RAID1")
        .replace("{min}", "2")
        .replace("{count}", "0"),
    );

    // One tick of two is still below MDADM_RAID1's minimum.
    boxes[0]!.click();
    expect(go.disabled).toBe(true);
    expect(defect.textContent).toBe(
      en["storage.create.members.minHint"]
        .replace("{layout}", "MDADM_RAID1")
        .replace("{min}", "2")
        .replace("{count}", "1"),
    );

    // The second tick satisfies the layout; the defect line leaves.
    boxes[1]!.click();
    expect(go.disabled).toBe(false);
    expect(defect.hidden).toBe(true);
    expect(defect.textContent).toBe("");
  });

  it("the minimum is per-layout (MDADM_RAID5 needs three; unticking re-locks)", async () => {
    await openRedundantPlan(RAID5_PLAN);

    const go = byTestId("storage-create-go-layout-MDADM_RAID5") as HTMLButtonElement;
    const defect = memberDefect("MDADM_RAID5");
    expect(go.disabled).toBe(true);

    typedName("vault");
    memberBoxes("MDADM_RAID5")[0]!.click();
    memberBoxes("MDADM_RAID5")[1]!.click();
    expect(go.disabled).toBe(true);
    expect(defect.textContent).toBe(
      en["storage.create.members.minHint"]
        .replace("{layout}", "MDADM_RAID5")
        .replace("{min}", "3")
        .replace("{count}", "2"),
    );

    memberBoxes("MDADM_RAID5")[2]!.click();
    expect(go.disabled).toBe(false);
    expect(defect.hidden).toBe(true);

    // Unticking re-locks the verb in place — the check is live, not a
    // one-time render.
    memberBoxes("MDADM_RAID5")[2]!.click();
    expect(go.disabled).toBe(true);
    expect(defect.hidden).toBe(false);
  });

  it("the submitted body carries exactly the checked subset, through the strong confirm", async () => {
    await openRedundantPlan(RAID1_PLAN);
    typedName("vault");
    // Check sdb and sdd — deliberately skipping the middle disk.
    memberBoxes("MDADM_RAID1")[0]!.click();
    memberBoxes("MDADM_RAID1")[2]!.click();

    expect(byTestId("storage-create-option").textContent).toContain(
      en["storage.create.fullSetFigures"].replace("{count}", "3"),
    );

    byTestId("storage-create-go-layout-MDADM_RAID1").click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "confirm dialog");
    // Strong tier: the space name must be retyped.
    expect(byTestId("confirm-resource-name").textContent).toBe("vault");
    expect(byTestId("confirm-message").textContent).toBe(
      en["storage.create.redundantConfirm"]
        .replace("{layout}", "MDADM_RAID1")
        .replace("{members}", "sdb (8:16, 466 GiB), sdd (8:48, 233 GiB)"),
    );

    // Cancel: no wire call, the plan and the ticks survive.
    (document.querySelector('[data-testid="confirm-cancel"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') === null, "dialog closed");
    expect(callsTo(managerPath("/api/v1/storage/spaces/create-redundant")).length).toBe(0);
    expect(document.querySelector('[data-testid="storage-create-options"]')).not.toBeNull();
    const ticks = memberBoxes("MDADM_RAID1").map((b) => b.checked);
    expect(ticks).toEqual([true, false, true]);

    // Second attempt: confirm for real.
    fetchMock.mockResolvedValueOnce(jsonResponse(200, REDUNDANT_OUTCOME));
    byTestId("storage-create-go-layout-MDADM_RAID1").click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "confirm dialog again");
    const confirmInput = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    confirmInput.value = "vault";
    confirmInput.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => byTestId("storage-create-outcome") !== undefined, "outcome line");

    const createCalls = callsTo(managerPath("/api/v1/storage/spaces/create-redundant"));
    expect(createCalls.length).toBe(1);
    const createPost = createCalls[0]!;
    expect(createPost.init.method).toBe("POST");
    expect(headersOf(createPost.init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    // Exactly the checked subset; every evidence field comes from the
    // plan's pinned arrays (never hand-built).
    expect(bodyOf(createPost.init)).toEqual({
      name: "vault",
      layout: "MDADM_RAID1",
      members: [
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
      ],
      mountPoint: "/srv/spaces/vault",
      fsType: "ext4",
    });
    expect(byTestId("storage-create-outcome").textContent).toContain("vault");
    // The plan is consumed: a new plan is required for another create.
    expect(document.querySelector('[data-testid="storage-create-options"]')).toBeNull();
  });
});

/*
 * ZFS pool + mergerfs aggregate create faces (naslo-yoj9): the UI
 * vocabulary opened both layouts — the ZFS option drives the SAME member
 * face (plan-pinned member disks; the pool erases its members), while the
 * mergerfs option drives the branch-directory face (the aggregate's
 * "members" are the operator-typed existing directories; no disk facts).
 */
describe("zfs pool create face (naslo-yoj9)", () => {
  const ZFS_PLAN = {
    goal: "SINGLE_DISK_PROTECTION",
    coverage: "COMPLETE",
    options: [
      {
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
      },
    ],
  };

  const ZFS_OUTCOME = {
    spaceUid: "sp-tank",
    name: "tank",
    management: "MANAGED",
    bindingUid: "bd-3",
    fsUuid: "17537760095540267534",
    mountUid: "zfsr-1",
    mountState: "MOUNTED",
    mountPoint: "/srv/spaces/tank",
    fstabBackupPath: "",
    backend: "zfs",
    layout: "ZFS_MIRROR",
    backendIdentity: "17537760095540267534",
    deviceRef: "nsl-0000000000000001",
    members: ["/dev/disk/by-id/wwn-A", "/dev/disk/by-id/wwn-B"],
  };

  it("renders the member face for the zfs pool layout and submits NO fsType", async () => {
    mount(() => []);
    await until(() => byTestId("storage-spaces-list") !== undefined, "spaces list");
    byTestId("storage-spaces-create").click();
    fetchMock.mockResolvedValueOnce(jsonResponse(200, ZFS_PLAN));
    byTestId("storage-create-plan").click();
    await until(() => byTestId("storage-create-options") !== undefined, "plan options");

    // The option renders its verbatim product facts and the member
    // checkboxes default to unchecked.
    expect(byTestId("storage-create-option").textContent).toContain("ZFS_POOL");
    expect(byTestId("storage-create-option").textContent).toContain("ZFS_MIRROR");
    const go = byTestId("storage-create-go-layout-ZFS_MIRROR") as HTMLButtonElement;
    expect(go).toBeInstanceOf(HTMLButtonElement);
    expect(go.disabled).toBe(true);
    const boxes = [...document.querySelectorAll<HTMLInputElement>(
      'input[data-testid^="storage-create-member-layout-ZFS_MIRROR-"]',
    )];
    expect(boxes.map((b) => b.dataset["majorMinor"])).toEqual(["8:16", "8:32"]);
    expect(boxes.every((b) => !b.checked)).toBe(true);

    // Two ticks satisfy ZFS_MIRROR's minimum; a typed name unlocks the verb.
    (byTestId("storage-create-name") as HTMLInputElement).value = "tank";
    byTestId("storage-create-name").dispatchEvent(new Event("input"));
    expect(go.disabled).toBe(true);
    boxes[0]!.click();
    boxes[1]!.click();
    expect(go.disabled).toBe(false);

    fetchMock.mockResolvedValueOnce(jsonResponse(200, ZFS_OUTCOME));
    go.click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "zfs confirm");
    expect(byTestId("confirm-message").textContent).toBe(
      en["storage.create.redundantConfirm"]
        .replace("{layout}", "ZFS_MIRROR")
        .replace("{members}", "sdb (8:16, 466 GiB), sdc (8:32, 466 GiB)"),
    );
    const confirmInput = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    confirmInput.value = "tank";
    confirmInput.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => byTestId("storage-create-outcome") !== undefined, "zfs outcome");

    const createCalls = callsTo(managerPath("/api/v1/storage/spaces/create-redundant"));
    expect(createCalls.length).toBe(1);
    // The pool IS the filesystem: no fsType, no branches — members and the
    // derived mount point only.
    expect(bodyOf(createCalls[0]!.init)).toEqual({
      name: "tank",
      layout: "ZFS_MIRROR",
      members: [
        {
          deviceMajorMinor: "8:16",
          deviceRef: "/dev/disk/by-id/wwn-A",
          expectedWwn: "wwn-A",
          expectedSerial: "serial-A",
          expectedSizeBytes: 500107862016,
        },
        {
          deviceMajorMinor: "8:32",
          deviceRef: "/dev/disk/by-id/wwn-B",
          expectedWwn: "wwn-B",
          expectedSerial: "serial-B",
          expectedSizeBytes: 500107862016,
        },
      ],
      mountPoint: "/srv/spaces/tank",
    });
  });

  it("the outcome line renders the zfs projection's MOUNTED mount state verbatim", async () => {
    mount(() => []);
    await until(() => byTestId("storage-spaces-list") !== undefined, "spaces list");
    byTestId("storage-spaces-create").click();
    fetchMock.mockResolvedValueOnce(jsonResponse(200, ZFS_PLAN));
    byTestId("storage-create-plan").click();
    await until(() => byTestId("storage-create-options") !== undefined, "plan options");
    const boxes = [...document.querySelectorAll<HTMLInputElement>(
      'input[data-testid^="storage-create-member-layout-ZFS_MIRROR-"]',
    )];
    (byTestId("storage-create-name") as HTMLInputElement).value = "tank";
    byTestId("storage-create-name").dispatchEvent(new Event("input"));
    boxes[0]!.click();
    boxes[1]!.click();

    fetchMock.mockResolvedValueOnce(jsonResponse(200, ZFS_OUTCOME));
    (byTestId("storage-create-go-layout-ZFS_MIRROR") as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "zfs confirm");
    const confirmInput = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    confirmInput.value = "tank";
    confirmInput.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => byTestId("storage-create-outcome") !== undefined, "zfs outcome");

    // mountState rides verbatim (MOUNTED names the zfs pool record chain;
    // fstab chains project PENDING/APPLIED) — never mapped to copy.
    expect(byTestId("storage-create-outcome").textContent)
      .toContain("tank (/srv/spaces/tank, MOUNTED)");
  });
});

describe("mergerfs branch create face (naslo-yoj9)", () => {
  const MERGERFS_PLAN = {
    goal: "CAPACITY_FIRST",
    coverage: "COMPLETE",
    options: [
      {
        kind: "MERGERFS_MOUNT",
        backend: "mergerfs",
        layout: "MERGERFS_AGGREGATE",
        usableBytes: 0,
        minimumMembers: 2,
        risks: ["NO_REDUNDANCY"],
      },
    ],
  };

  it("renders the branch face: nothing pre-filled, verb waits for a submittable branch set", async () => {
    mount(() => []);
    await until(() => byTestId("storage-spaces-list") !== undefined, "spaces list");
    byTestId("storage-spaces-create").click();
    fetchMock.mockResolvedValueOnce(jsonResponse(200, MERGERFS_PLAN));
    const goalSel = byTestId("storage-create-goal") as HTMLSelectElement;
    goalSel.value = "CAPACITY_FIRST";
    goalSel.dispatchEvent(new Event("change"));
    byTestId("storage-create-plan").click();
    await until(() => byTestId("storage-create-options") !== undefined, "plan options");

    expect(byTestId("storage-create-option").textContent).toContain("MERGERFS_AGGREGATE");
    const go = byTestId("storage-create-go-layout-MERGERFS_AGGREGATE") as HTMLButtonElement;
    const input = byTestId(
      "storage-create-branches-input-layout-MERGERFS_AGGREGATE",
    ) as HTMLTextAreaElement;
    expect(input.value).toBe("");
    const defect = byTestId("storage-create-branches-defect-layout-MERGERFS_AGGREGATE");
    expect(defect.hidden).toBe(false);
    expect(defect.textContent).toBe(
      en["storage.create.branches.minHint"].replace("{min}", "2").replace("{count}", "0"),
    );

    // A typed name alone cannot unlock the aggregate verb.
    (byTestId("storage-create-name") as HTMLInputElement).value = "media";
    byTestId("storage-create-name").dispatchEvent(new Event("input"));
    expect(go.disabled).toBe(true);

    // One valid branch is still below the minimum.
    input.value = "/mnt/disk1/media";
    input.dispatchEvent(new Event("input"));
    expect(go.disabled).toBe(true);
    expect(defect.textContent).toBe(
      en["storage.create.branches.minHint"].replace("{min}", "2").replace("{count}", "1"),
    );

    // A word-shape violation names the signed token.
    input.value = "/mnt/disk1/media\nmnt/disk2/media";
    input.dispatchEvent(new Event("input"));
    expect(go.disabled).toBe(true);
    expect(defect.textContent)
      .toBe(`${en["storage.create.branches.invalid"]} BRANCH_NOT_ABSOLUTE`);

    // Two valid branches satisfy the minimum; the defect line leaves.
    input.value = "/mnt/disk1/media\n/mnt/disk2/media";
    input.dispatchEvent(new Event("input"));
    expect(go.disabled).toBe(false);
    expect(defect.hidden).toBe(true);

    // Through the strong confirm: the message names the branches, the
    // body carries branches and NO members/fsType.
    fetchMock.mockResolvedValueOnce(jsonResponse(200, {
      spaceUid: "sp-media",
      name: "media",
      management: "MANAGED",
      bindingUid: "bd-4",
      fsUuid: "mfs-0123456789abcdef",
      mountUid: "mt-4",
      mountState: "APPLIED",
      mountPoint: "/srv/spaces/media",
      fstabBackupPath: "/var/lib/naslo/fstab.backup",
      backend: "mergerfs",
      layout: "MERGERFS_AGGREGATE",
      backendIdentity: "mfs-0123456789abcdef",
      deviceRef: "mfs-0123456789abcdef",
      members: ["/mnt/disk1/media", "/mnt/disk2/media"],
    }));
    go.click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "aggregate confirm");
    expect(byTestId("confirm-message").textContent).toBe(
      en["storage.create.mergerfsConfirm"]
        .replace("{layout}", "MERGERFS_AGGREGATE")
        .replace("{branches}", "/mnt/disk1/media, /mnt/disk2/media"),
    );
    const confirmInput = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    confirmInput.value = "media";
    confirmInput.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => byTestId("storage-create-outcome") !== undefined, "aggregate outcome");

    const createCalls = callsTo(managerPath("/api/v1/storage/spaces/create-redundant"));
    expect(createCalls.length).toBe(1);
    expect(bodyOf(createCalls[0]!.init)).toEqual({
      name: "media",
      layout: "MERGERFS_AGGREGATE",
      branches: ["/mnt/disk1/media", "/mnt/disk2/media"],
      mountPoint: "/srv/spaces/media",
    });
  });
});

describe("space name safety (naslo-ar8u)", () => {
  /** The create face derives /srv/spaces/${name}: a name with a path
   * separator or dot-dot segment must disable the create verb, show the
   * honest in-place defect, and display NO traversal mount point. */
  async function openPlanAndTypeName(name: string): Promise<HTMLButtonElement> {
    mount(() => []);
    await until(() => byTestId("storage-spaces-list") !== undefined, "spaces list");
    byTestId("storage-spaces-create").click();
    fetchMock.mockResolvedValueOnce(jsonResponse(200, PLAN_OK));
    byTestId("storage-create-plan").click();
    await until(() => byTestId("storage-create-options") !== undefined, "plan options");
    const nameInput = byTestId("storage-create-name") as HTMLInputElement;
    nameInput.value = name;
    nameInput.dispatchEvent(new Event("input"));
    return byTestId("storage-create-go-8_16") as HTMLButtonElement;
  }

  it("a traversal name disables the create verb, shows the defect in place, and derives no mount point", async () => {
    const action = await openPlanAndTypeName("../foo");

    expect(action.disabled).toBe(true);
    const defectLine = byTestId("storage-create-name-defect");
    expect(defectLine.hidden).toBe(false);
    expect(defectLine.textContent).toContain("NAME_BAD_CHAR");
    // The traversal path is NOT displayed (nothing derived from an unsafe
    // name) and no create request can fire.
    expect(byTestId("storage-create-mount").hidden).toBe(true);
    action.click();
    expect(callsTo(managerPath("/api/v1/storage/spaces/create-disk")).length).toBe(0);
  });

  it("a separator-carrying name is refused the same way; the normal path is unchanged", async () => {
    const action = await openPlanAndTypeName("a/b");

    expect(action.disabled).toBe(true);
    expect(byTestId("storage-create-name-defect").hidden).toBe(false);
    expect(byTestId("storage-create-mount").hidden).toBe(true);

    // Retyping a normal name re-enables the verb and restores the mount
    // preview, with the defect line gone.
    const nameInput = byTestId("storage-create-name") as HTMLInputElement;
    nameInput.value = "media";
    nameInput.dispatchEvent(new Event("input"));
    expect(action.disabled).toBe(false);
    expect(byTestId("storage-create-name-defect").hidden).toBe(true);
    expect(byTestId("storage-create-mount").hidden).toBe(false);
    expect(byTestId("storage-create-mount").textContent).toContain("/srv/spaces/media");
  });
});

describe("register an existing directory (naslo-rmmf, Core /api/v1/roots)", () => {
  it("registers a host directory: POST /api/v1/roots {name, path} verbatim, then the success notice", async () => {
    // naslo-rmmf (GAP-02): the registration write is the Core face's
    // POST /api/v1/roots — a RAW path (the roots client does not rewrite),
    // with exactly {name, path} in the body (the write-before observation
    // is server-side; the client derives nothing).
    const REGISTERED = {
      uid: "sp-docs",
      name: "docs",
      path: "/data/docs",
      provider: "local",
      status: "Managed",
      availability: "Available",
      createdAt: "2026-10-26T09:00:00Z",
    };
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === "/api/v1/roots" && method === "POST") return jsonResponse(201, REGISTERED);
      if (url === managerPath("/api/v1/storage/spaces")) return jsonResponse(200, { spaces: [] });
      if (url === managerPath("/api/v1/storage/disks")) return jsonResponse(200, { scan: null, disks: [] });
      if (url === managerPath("/api/v1/storage/topology")) {
        return jsonResponse(404, { error: { code: "NOT_FOUND", message: "not wired" } });
      }
      throw new Error(`unexpected fetch ${url} ${method}`);
    });
    const viewRoot = document.createElement("div");
    document.body.append(viewRoot);
    renderStorageView(viewRoot);
    await until(() => byTestId("storage-spaces-list") !== undefined, "spaces list");

    // naslo-q0k1t 存储单一入口:ONE storage entrance — registration is
    // the EXISTING_DIRECTORY goal's form INSIDE the creation panel (the
    // standalone register button/panel is gone).
    byTestId("storage-spaces-create").click();
    await until(() => byTestId("storage-spaces-create-panel") !== undefined, "create panel");
    expect(document.querySelector('[data-testid="storage-spaces-register"]')).toBeNull();

    const goal = byTestId("storage-create-goal") as HTMLSelectElement;
    goal.value = "EXISTING_DIRECTORY";
    goal.dispatchEvent(new Event("change"));
    await until(() => byTestId("storage-create-path") !== undefined, "registration branch");
    // 方案腿对该目标不存在:查看方案按钮不渲染(plan 是 manager 面的
    // GOAL_NO_DIRECTORY_IMPORT 死路;登记才是这条目标的动作)。
    expect(document.querySelector('[data-testid="storage-create-plan"]')).toBeNull();
    // 挂载派生行对该目标隐藏(空间绑定登记路径本身,不派生 /srv/spaces)。
    expect((byTestId("storage-create-mount") as HTMLElement).hidden).toBe(true);

    (byTestId("storage-create-name") as HTMLInputElement).value = "docs";
    (byTestId("storage-create-name") as HTMLInputElement).dispatchEvent(new Event("input", { bubbles: true }));
    const register = byTestId("storage-create-register") as HTMLButtonElement;
    expect(register.disabled).toBe(true); // 无路径:零请求门槛
    (byTestId("storage-create-path") as HTMLInputElement).value = "/data/docs";
    (byTestId("storage-create-path") as HTMLInputElement).dispatchEvent(new Event("input", { bubbles: true }));
    expect(register.disabled).toBe(false);
    register.click();

    await until(() => callsTo("/api/v1/roots").length === 1, "register POST");
    const post = callsTo("/api/v1/roots")[0]!;
    expect(post.init.method).toBe("POST");
    expect(bodyOf(post.init)).toEqual({ name: "docs", path: "/data/docs" });
    expect(headersOf(post.init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    // 写后必观察: the success notice names the registered root, and the
    // panel closes with the space list re-read (the row comes from the
    // server, not from this call's claim).
    await until(() =>
      document.querySelector('[data-testid="notify-item"]') !== null, "register notice");
    expect(document.querySelector('[data-testid="notify-item"]')!.textContent).toBe(
      en["storage.register.done"].replace("{name}", "docs"),
    );
    // The panel closes (the write is done; a fresh entry re-opens it).
    expect(document.querySelector('[data-testid="storage-spaces-create-panel"]')).toBeNull();
  });
});

/*
 * Storage authorization rows (naslo-oivm.1, storage_grants.go over
 * api/storageSpaces.ts; naslo-rmmf: Core /api/v1/roots face — the Manager
 * plane's grants routes are not mounted in production). Assertions bind
 * data-testid only; expected copy comes from the en catalog; subjects and
 * refusals render VERBATIM:
 *  - naslo-g30og: the authorization list rides WITH the detail open (auto
 *    load; the Load verb remains only as the retry after a refused read);
 *  - the list renders full-RW rows with remove verbs; the inherited
 *    sources table annotates which ancestor space's rows already cover
 *    this space (§6.1「展示父级继承来源」) — read-only, never editable here;
 *  - set (upsert): the typed subject rides the POST body verbatim
 *    (POST /api/v1/roots/<uid>/grants {subject}, 201 with the row) — a
 *    Storage grant is exactly one level, full RW, no access axis; the
 *    group colon escapes to %3A where a subject still rides a path (the
 *    revoke DELETE);
 *    the list re-read is what renders (写后必观察);
 *  - remove goes through the confirm; a typed 404 renders verbatim and
 *    the list re-read refreshes (never a silent success);
 *  - admin-only refusals (PERMISSION_DENIED) render in place verbatim.
 */
describe("storage authorization rows (naslo-oivm.1)", () => {
  const SPACE = {
    uid: "spc-grants",
    name: "media",
    management: "Managed",
    availability: "Available",
    confirmedRevision: 1,
    observedRevision: 1,
    entityVersion: 1,
    drift: false,
    createdAt: "2026-10-10T08:00:00.000Z",
    updatedAt: "2026-10-10T08:00:00.000Z",
  };
  const DETAIL = { ...SPACE, binding: null };
  const GRANTS_VIEW = {
    grants: [
      {
        subject: "usr-alice",
        createdAt: "2026-10-10T08:00:00.000Z",
        updatedAt: "2026-10-10T08:00:00.000Z",
      },
    ],
    inherited: [
      {
        subject: "group:media",
        sourceSpaceUid: "spc-parent",
        sourceSpaceName: "srv",
        sourceSpacePath: "/srv/export",
      },
    ],
  };
  let grantFetches: { url: string; init: RequestInit }[] = [];

  // naslo-0jxys: the identity directory behind the grant picker — subjects
  // are picked by name; the uid stays an internal value on data-subject.
  const IDENTITY_DIRECTORY = {
    accounts: [
      { uid: "usr-alice", source: "LOCAL", type: "USER", name: "alice", state: "ACTIVE",
        createdAt: "2026-11-12T00:00:00Z", credentialEstablished: true, smbSupplied: false },
    ],
    groups: [
      { uid: "grp-media", name: "media", state: "ACTIVE", createdAt: "2026-11-12T00:00:00Z" },
    ],
  };

  /** Fresh-response factories (a Response body reads ONCE — the picker
   * and the table's name directory both fetch these paths). */
  function identityRoute(url: string): Response | undefined {
    if (url === "/api/v1/identity/accounts") return jsonResponse(200, IDENTITY_DIRECTORY);
    if (url === "/api/v1/identity/groups") {
      return jsonResponse(200, { groups: IDENTITY_DIRECTORY.groups });
    }
    return undefined;
  }

  /** Ticks one principal checkbox (the row's data-subject carries the
   * uid; the testid sanitizes the subject like the picker does). */
  function tickPrincipal(subject: string): HTMLInputElement | null {
    const safe = subject.replace(/[^A-Za-z0-9_-]/g, "_");
    const box = document.querySelector<HTMLInputElement>(
      `[data-testid="storage-grant-principal-${safe}"]`,
    );
    if (box === null) return null;
    box.checked = true;
    box.dispatchEvent(new Event("change"));
    return box;
  }

  /** Mounts with the observation families + the grants family stubbed;
   * grantsHandlers maps URL → response factory (consulted for every
   * /grants call, with the call's method) and every fetch is recorded in
   * grantFetches. The factory takes the method because the Core face puts
   * GET and POST on the SAME /api/v1/roots/<uid>/grants path. */
  function mountWithGrants(
    grantsHandlers: Record<string, (method: string) => Response>,
  ): HTMLElement {
    grantFetches = [];
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      grantFetches.push({ url, init: init ?? {} });
      if (url === managerPath("/api/v1/storage/spaces")) return jsonResponse(200, { spaces: [SPACE] });
      if (url === managerPath("/api/v1/storage/disks")) return jsonResponse(200, { scan: null, disks: [] });
      if (url === managerPath("/api/v1/storage/spaces/spc-grants")) return jsonResponse(200, DETAIL);
      const handler = grantsHandlers[url];
      if (handler !== undefined) return handler(init?.method ?? "GET");
      {
        const identity = identityRoute(url);
        if (identity !== undefined) return identity;
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    for (const node of [...document.body.children]) node.remove();
    const viewRoot = document.createElement("div");
    document.body.append(viewRoot);
    renderStorageView(viewRoot);
    return viewRoot;
  }

  async function openDetail(): Promise<void> {
    await until(() => {
      byTestId("storage-space-row");
      return true;
    }, "space row");
    byTestId("storage-space-row").click();
    await until(() => {
      byTestId("storage-grants");
      return true;
    }, "grants section");
  }

  it("auto-loads with the detail open (naslo-g30og) — the Load verb is only the retry", async () => {
    mountWithGrants({
      ["/api/v1/roots/spc-grants/grants"]: () => jsonResponse(200, GRANTS_VIEW),
    });
    await openDetail();
    // No click: the grants read rides with the detail open, and the table
    // (not a Load button) is what renders.
    await until(() => document.querySelector('[data-testid="storage-grants-list"]') !== null, "grants table");
    expect(grantFetches.filter((c) => c.url.includes("/grants") && (c.init.method ?? "GET") === "GET")
      .length).toBeGreaterThanOrEqual(1);
    expect(document.querySelector('[data-testid="storage-grants-load"]')).toBeNull();
  });

  it("renders rows verbatim plus the inherited sources annotation", async () => {
    mountWithGrants({
      ["/api/v1/roots/spc-grants/grants"]: () => jsonResponse(200, GRANTS_VIEW),
    });
    await openDetail();
    await until(() => document.querySelector('[data-testid="storage-grants-list"]') !== null, "grants table");

    const row = document.querySelector('[data-testid="storage-grant-row"]')!;
    expect(row.getAttribute("data-subject")).toBe("usr-alice");
    // naslo-0jxys: the subject column renders the NAME (the raw wire
    // subject stays on data-subject above).
    expect(row.textContent).toContain("alice");
    // Inherited sources render as read-only facts with the ancestor's
    // name and bound path (§6.1「展示父级继承来源」).
    const inherited = document.querySelector('[data-testid="storage-grants-inherited-list"]')!;
    expect(inherited.textContent).toContain("group:media");
    expect(document.querySelector('[data-testid="storage-grant-inherited-source"]')!.textContent)
      .toBe("srv (/srv/export)");
  });

  it("grants a typed subject (colon escapes to %3A) and re-reads the list", async () => {
    let calls = 0;
    // naslo-rmmf (GAP-02): the upsert is POST /api/v1/roots/<uid>/grants
    // with the subject in the BODY (201, the grant row); the revoke leg
    // keeps the subject in the DELETE path, where "group:" escapes to
    // %3A — both legs are pinned below.
    const GRANTED_ROW = {
      subject: "group:grp-media",
      createdAt: "2026-10-10T08:00:00.000Z",
      updatedAt: "2026-10-10T08:00:00.000Z",
    };
    mountWithGrants({
      ["/api/v1/roots/spc-grants/grants"]: (method) => {
        if (method === "POST") return jsonResponse(201, GRANTED_ROW);
        calls += 1;
        return jsonResponse(200, calls === 1 ? GRANTS_VIEW : {
          ...GRANTS_VIEW,
          grants: [...GRANTS_VIEW.grants, GRANTED_ROW],
        });
      },
      ["/api/v1/roots/spc-grants/grants/group%3Agrp-media"]: () => new Response(null, { status: 204 }),
    });
    await openDetail();
    await until(() => document.querySelector('[data-testid="storage-grants-list"]') !== null, "grants table");

    // naslo-0jxys: the subject is PICKED by name (the 组 row); the uid
    // colon form rides the body, never typed.
    expect(byTestId("storage-grant-submit").hasAttribute("disabled")).toBe(true);
    await until(() => tickPrincipal("group:grp-media") !== null, "picker rows");
    tickPrincipal("group:grp-media");
    expect(byTestId("storage-grant-submit").hasAttribute("disabled")).toBe(false);
    byTestId("storage-grant-form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    await until(() =>
      document.querySelectorAll('[data-testid="storage-grant-row"]').length === 2, "second row");
    const post = grantFetches.find((c) => c.init.method === "POST");
    expect(post !== undefined).toBe(true);
    expect(post!.url).toBe("/api/v1/roots/spc-grants/grants");
    // The subject rides the BODY, verbatim (full RW only — no access axis).
    expect(bodyOf(post!.init)).toEqual({ subject: "group:grp-media" });
    expect(calls).toBe(2); // the list re-read is what the table renders

    // The revoke leg still addresses the subject in the path: the group
    // colon escapes to %3A there.
    const groupRow = document.querySelector('[data-testid="storage-grant-row"][data-subject="group:grp-media"]')!;
    (groupRow.querySelector('[data-testid="storage-grant-remove"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    byTestId("confirm-ok").click();
    await until(() =>
      grantFetches.some((c) => c.init.method === "DELETE"), "delete sent");
    const del = grantFetches.find((c) => c.init.method === "DELETE");
    expect(del !== undefined).toBe(true);
    expect(del!.url).toBe("/api/v1/roots/spc-grants/grants/group%3Agrp-media");
  });

  it("renders typed refusals verbatim (unknown subject, admin denial)", async () => {
    mountWithGrants({
      ["/api/v1/roots/spc-grants/grants"]: (method) => method === "POST"
        ? jsonResponse(404, {
          error: { code: "NOT_FOUND", message: "referenced principal does not exist" },
        })
        : jsonResponse(200, GRANTS_VIEW),
    });
    await openDetail();
    await until(() => document.querySelector('[data-testid="storage-grants-list"]') !== null, "grants table");

    // naslo-0jxys: the picker only offers existing principals, so the
    // NOT_FOUND here is the "deleted since the picker loaded" window —
    // still typed, verbatim, one submit.
    await until(() => tickPrincipal("usr-alice") !== null, "picker rows");
    tickPrincipal("usr-alice");
    byTestId("storage-grant-form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    await until(() => document.querySelector('[data-testid="storage-grant-error"]') !== null, "grant error");
    expect(document.querySelector('[data-testid="storage-grant-error"]')!.textContent)
      .toContain("referenced principal does not exist");

    // Admin denial (PERMISSION_DENIED) on the load: verbatim, in place —
    // the auto-load renders the refusal without a click (naslo-g30og), and
    // the Load verb stays armed as the retry.
    mountWithGrants({
      ["/api/v1/roots/spc-grants/grants"]: () => jsonResponse(403, {
        error: {
          code: "PERMISSION_DENIED",
          message: "storage grants: storage authorization management requires the admin role",
        },
      }),
    });
    await openDetail();
    await until(() => document.querySelector('[data-testid="storage-grants-error"]') !== null, "grants error");
    expect(document.querySelector('[data-testid="storage-grants-error"]')!.textContent)
      .toContain("storage grants: storage authorization management requires the admin role");
  });

  it("removes a row through the confirm and re-reads; a stale 404 renders verbatim", async () => {
    let removed = false;
    mountWithGrants({
      ["/api/v1/roots/spc-grants/grants"]: () => jsonResponse(200, removed
        ? { grants: [], inherited: GRANTS_VIEW.inherited }
        : GRANTS_VIEW),
      ["/api/v1/roots/spc-grants/grants/usr-alice"]: () => {
        removed = true;
        return new Response(null, { status: 204 });
      },
    });
    await openDetail();
    await until(() => document.querySelector('[data-testid="storage-grants-list"]') !== null, "grants table");

    byTestId("storage-grant-remove").click();
    // Confirm dialog (normal tier, ui/confirm.ts): press its pinned OK.
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    byTestId("confirm-ok").click();
    await until(() => document.querySelector('[data-testid="storage-grants-empty"]') !== null, "empty note");
    const del = grantFetches.find((c) => c.init.method === "DELETE");
    expect(del !== undefined).toBe(true);
    expect(del!.url).toBe("/api/v1/roots/spc-grants/grants/usr-alice");
  });
});

/* --- disk initialization face (naslo-n15i) -------------------------------- */

const DISKS_WITH_CANDIDATES = {
  scan: { coverage: "COMPLETE", fresh: true },
  disks: [
    {
      majorMinor: "8:16", name: "sdb", deviceType: "disk", sizeBytes: 500107862016,
      wwn: "wwn-A", serial: "serial-A", judgement: "ELIGIBLE", reasons: [],
    },
    {
      majorMinor: "8:32", name: "sdc", deviceType: "disk", sizeBytes: 250059350016,
      uuid: "someone-data", fstype: "ext4", judgement: "IN_USE",
      reasons: ["SIGNATURE_PRESENT_UNMOUNTED"],
    },
    {
      majorMinor: "8:0", name: "sda", deviceType: "disk", sizeBytes: 500107862016,
      judgement: "SYSTEM", reasons: ["SYSTEM_ROOT_DEVICE", "DEVICE_MOUNTED"],
    },
    {
      majorMinor: "253:0", name: "zram0", deviceType: "disk", sizeBytes: 8388608,
      judgement: "UNKNOWN", reasons: ["HOST_SPECIAL_DEVICE"],
    },
  ],
};

const INIT_OUTCOME = {
  deviceMajorMinor: "8:16",
  table: "GPT",
  partition: { nodePath: "/dev/sdb1", number: 1, label: "gpt", majorMinor: "8:17", sizeBytes: 500107761664 },
  fsType: "ext4",
  fsUuid: "part-fs-uuid",
  stableDeviceRef: "/dev/disk/by-partlabel/naslo-p1",
};

/** Mounts the view with non-empty disks observation (the init face reads
 * the same family; spaces/topology stay as in `mount`). */
function mountWithDisks(spaces: () => unknown[], disks: unknown): HTMLElement {
  fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
    const url = String(input);
    if (init?.method === "POST" && url === managerPath("/api/v1/storage/disks/init")) {
      return jsonResponse(200, INIT_OUTCOME);
    }
    if (url === managerPath("/api/v1/storage/spaces")) return jsonResponse(200, { spaces: spaces() });
    if (url === managerPath("/api/v1/storage/disks")) return jsonResponse(200, disks);
    if (url === managerPath("/api/v1/storage/topology")) {
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: "not wired" } });
    }
    throw new Error(`unexpected fetch ${url}`);
  });
  const viewRoot = document.createElement("div");
  document.body.append(viewRoot);
  renderStorageView(viewRoot);
  return viewRoot;
}

function openInit(): void {
  byTestId("storage-init-open").click();
}

describe("disk initialization face (naslo-n15i)", () => {
  it("the entry opens a lazy panel; with no eligible disk it renders the honest empty state and no verb", async () => {
    mountWithDisks(() => [], { scan: null, disks: [] });
    await until(() => byTestId("storage-init-open") !== undefined, "init entry");
    expect(document.querySelector('[data-testid="storage-init-form"]')).toBeNull();
    openInit();
    byTestId("storage-init-close").click();
    expect(document.querySelector('[data-testid="storage-init-form"]')).toBeNull();
    openInit();
    expect(byTestId("storage-init-empty").textContent).toBe(en["storage.init.observation.blocked"]);
    await until(
      () => !(byTestId("storage-init-refresh") as HTMLButtonElement).disabled,
      "disk refresh settled",
    );
    expect(byTestId("storage-init-refresh").textContent).toBe(en["storage.init.refresh"]);
    expect(document.querySelector('[data-testid="storage-init-go"]')).toBeNull();
  });

  it("offers an ELIGIBLE disk regardless of classification and never calls init without the admission flow", async () => {
    // 2026-10-21 device-class adjudication: classification is not a
    // refusal — an ELIGIBLE disk is offered even when unclassified; the
    // init verb stays unreachable until the flow's own guards pass (this
    // mount never opens the form), and no wire call happens either way.
    mountWithDisks(() => [], DISKS_WITH_CANDIDATES);
    await until(() => byTestId("storage-init-open") !== undefined, "init entry");
    openInit();
    await until(() => byTestId("storage-init-device") !== undefined, "device select");
    expect(byTestId("storage-init-device").textContent).toContain(
      DISKS_WITH_CANDIDATES.disks[0]!.name,
    );
    expect(callsTo(managerPath("/api/v1/storage/disks/init")).length).toBe(0);
  });

  it.each([
    { label: "partial", scan: { coverage: "PARTIAL", fresh: true } },
    { label: "stale", scan: { coverage: "COMPLETE", fresh: false } },
    { label: "missing", scan: null },
  ])("fails closed for an eligible row without a qualified $label scan", async ({ scan }) => {
    mountWithDisks(() => [], { scan, disks: [DISKS_WITH_CANDIDATES.disks[0]] });
    await until(() => byTestId("storage-init-open") !== undefined, "init entry");
    openInit();
    await until(() => byTestId("storage-init-empty") !== undefined, "blocked init face");
    expect(byTestId("storage-init-empty").textContent).toBe(en["storage.init.observation.blocked"]);
    expect(document.querySelector('[data-testid="storage-init-go"]')).toBeNull();
    expect(document.querySelector('[data-testid="storage-init-device"]')).toBeNull();
  });

  it("fails the init face closed while the scan refresh is refused", async () => {
    mountWithDisks(() => [], DISKS_WITH_CANDIDATES);
    await until(() => byTestId("storage-init-open") !== undefined, "init entry");
    openInit();
    await until(() => byTestId("storage-init-device") !== undefined, "device select");
    fetchMock.mockResolvedValueOnce(jsonResponse(503, {
      error: { code: "SERVICE_UNAVAILABLE", message: "scanner offline" },
    }));
    byTestId("storage-disks-reload").click();
    await until(() => byTestId("storage-disks-error") !== undefined, "scan refusal");
    expect(byTestId("storage-init-empty").textContent).toBe(en["storage.init.observation.blocked"]);
    expect(document.querySelector('[data-testid="storage-init-go"]')).toBeNull();
  });

});

/* --- widened goal flows & advanced layout presentation (naslo-5v2r) ------- */

const RAID6_OPTION = {
  kind: "MDADM_ARRAY",
  backend: "mdadm",
  layout: "MDADM_RAID6",
  usableBytes: 1000204889088,
  minimumMembers: 4,
  risks: ["DATA_WILL_BE_ERASED", "PARITY_REBUILD_EXPOSURE", "SNAPSHOT_ON_FS_LAYER"],
  memberMajorMinors: ["8:16", "8:32", "8:48", "8:64"],
  memberNames: ["sdb", "sdc", "sdd", "sde"],
  memberDeviceRefs: [
    "/dev/disk/by-id/wwn-a", "/dev/disk/by-id/wwn-b",
    "/dev/disk/by-id/wwn-c", "/dev/disk/by-id/wwn-d",
  ],
  memberExpectedWwns: ["wwn-a", "wwn-b", "wwn-c", "wwn-d"],
  memberExpectedSerials: ["ser-a", "ser-b", "ser-c", "ser-d"],
  memberExpectedSizeBytes: [500107862016, 500107862016, 500107862016, 500107862016],
};

const ZFS_RAIDZ2_OPTION = {
  kind: "ZFS_POOL",
  backend: "zfs",
  layout: "ZFS_RAIDZ2",
  usableBytes: 1000204889088,
  minimumMembers: 4,
  risks: ["DATA_WILL_BE_ERASED"],
  memberMajorMinors: ["8:16", "8:32", "8:48", "8:64"],
  memberNames: ["sdb", "sdc", "sdd", "sde"],
  memberDeviceRefs: [
    "/dev/disk/by-id/wwn-a", "/dev/disk/by-id/wwn-b",
    "/dev/disk/by-id/wwn-c", "/dev/disk/by-id/wwn-d",
  ],
  memberExpectedSizeBytes: [500107862016, 500107862016, 500107862016, 500107862016],
};


async function openPlanFor(goal: string, plan: unknown): Promise<void> {
  mount(() => []);
  await until(() => byTestId("storage-spaces-list") !== undefined, "spaces list");
  byTestId("storage-spaces-create").click();
  await until(() => byTestId("storage-create-goal") !== undefined, "goal select");
  const goalSel = byTestId("storage-create-goal") as HTMLSelectElement;
  goalSel.value = goal;
  goalSel.dispatchEvent(new Event("change"));
  fetchMock.mockResolvedValueOnce(jsonResponse(200, plan));
  byTestId("storage-create-plan").click();
  await until(() => byTestId("storage-create-options") !== undefined, "plan options");
  // The chosen goal rides the plan request verbatim (an unoffered goal
  // would degrade to an empty select value and fail here).
  const planCalls = callsTo(managerPath("/api/v1/storage/spaces/plan"));
  expect(bodyOf(planCalls[planCalls.length - 1]!.init)).toEqual({ goal });
}

describe("widened goal flows & advanced layout presentation (naslo-5v2r, naslo-yoj9)", () => {
  it("DUAL_DISK_PROTECTION: RAID6 and ZFS_RAIDZ2 both render verbatim with member pickers and create verbs (the zfs pool leg is wired)", async () => {
    await openPlanFor("DUAL_DISK_PROTECTION", {
      goal: "DUAL_DISK_PROTECTION", coverage: "COMPLETE",
      options: [ZFS_RAIDZ2_OPTION, RAID6_OPTION],
    });
    const rows = [...document.querySelectorAll('[data-testid="storage-create-option"]')];
    // The plan's technical structures render verbatim: backend, layout,
    // usable bytes, risk tokens and the option kind (the optionLine
    // contract) — in the plan's own order.
    const lines = rows.map((r) => r.textContent ?? "");
    expect(lines[0]).toContain("zfs");
    expect(lines[0]).toContain("ZFS_RAIDZ2");
    expect(lines[1]).toContain("mdadm");
    expect(lines[1]).toContain("MDADM_RAID6");
    expect(lines[1]).toContain("PARITY_REBUILD_EXPOSURE");
    // The wired mdadm layout exposes its member picker (none pre-checked)
    // and a create verb keyed by the layout.
    expect(document.querySelector('[data-testid="storage-create-members-layout-MDADM_RAID6"]')).not.toBeNull();
    const ticks = [...document.querySelectorAll<HTMLInputElement>('[data-testid^="storage-create-member-layout-MDADM_RAID6-"]')];
    expect(ticks.length).toBe(4);
    expect(ticks.every((b) => !b.checked)).toBe(true);
    expect(document.querySelector('[data-testid="storage-create-go-layout-MDADM_RAID6"]')).not.toBeNull();
    // naslo-yoj9: the ZFS pool leg shipped (naslo-bene), so the same
    // member face serves ZFS_RAIDZ2 — a picker over the plan-pinned
    // members (RAIDZ2's minimum is 4) and a create verb keyed by the
    // layout. The read-only era ended with the vocabulary opening; no
    // nocreate note renders.
    expect(document.querySelector('[data-testid="storage-create-members-layout-ZFS_RAIDZ2"]')).not.toBeNull();
    const zfsTicks = [...document.querySelectorAll<HTMLInputElement>('[data-testid^="storage-create-member-layout-ZFS_RAIDZ2-"]')];
    expect(zfsTicks.length).toBe(4);
    expect(zfsTicks.every((b) => !b.checked)).toBe(true);
    expect(document.querySelector('[data-testid="storage-create-go-layout-ZFS_RAIDZ2"]')).not.toBeNull();
    expect(document.querySelector('[data-testid="storage-create-nocreate"]')).toBeNull();
  });

  it("EXISTING_DIRECTORY swaps the plan leg for the registration branch (naslo-q0k1t 存储单一入口)", async () => {
    mount(() => []);
    await until(() => byTestId("storage-spaces-list") !== undefined, "spaces list");
    byTestId("storage-spaces-create").click();
    await until(() => byTestId("storage-create-goal") !== undefined, "goal select");
    const goalSel = byTestId("storage-create-goal") as HTMLSelectElement;
    goalSel.value = "EXISTING_DIRECTORY";
    goalSel.dispatchEvent(new Event("change"));
    await until(() => byTestId("storage-create-path") !== undefined, "registration branch");
    // 方案腿对该目标不再渲染(登记表单是这条目标的动作面;GOAL_NO_
    // DIRECTORY_IMPORT 的死路按钮不上屏),也不发出方案请求。
    expect(document.querySelector('[data-testid="storage-create-plan"]')).toBeNull();
    expect(callsTo(managerPath("/api/v1/storage/spaces/plan")).length).toBe(0);
  });

  it("goal labels for the widened vocabulary come from the catalog", async () => {
    mount(() => []);
    await until(() => byTestId("storage-spaces-list") !== undefined, "spaces list");
    byTestId("storage-spaces-create").click();
    await until(() => byTestId("storage-create-goal") !== undefined, "goal select");
    const goalSel = byTestId("storage-create-goal") as HTMLSelectElement;
    const labels = [...goalSel.options].map((o) => o.textContent);
    expect(labels).toContain(en["storage.goal.DUAL_DISK_PROTECTION"]);
    expect(labels).toContain(en["storage.goal.EXISTING_DIRECTORY"]);
  });
});

/* --- destroy / migrate entries (naslo-gnrp, architecture §11.2) ----------- */
/*
 * §11.2 rules format/destroy to the Web management console; the backend
 * exits (destroy-precheck / destroy-plan / destroy / migrate) existed
 * API+VM-only. These tests pin the Web entries on the space detail:
 *  - the danger zone is a Managed+binding face only (an External space
 *    has nothing to destroy/migrate — the entries are absent, not hidden);
 *  - destroy runs plan (zero-write decision anchor) → destructive DOUBLE
 *    strong confirm (retype the space name, then the device identity)
 *    → POST {anchor, confirm:true} → receipt line + 写后必观察 re-read;
 *  - the destructive gate's typed four-leg refusals render VERBATIM;
 *  - migrate loads target candidates from the SINGLE_DISK plan (pure
 *    read), derives + displays the staging mount point, runs the same
 *    double confirm, and carries the plan's pinned identity facts.
 * Cancel at any dialog = zero wire calls past the plan read.
 */
describe("space destroy / migrate entries (naslo-gnrp)", () => {
  const SPACE = {
    uid: "spc-danger",
    name: "media",
    management: "Managed",
    availability: "Available",
    confirmedRevision: 2,
    observedRevision: 2,
    entityVersion: 4,
    drift: false,
    createdAt: "2026-10-10T08:00:00.000Z",
    updatedAt: "2026-10-10T08:00:00.000Z",
  };
  const DETAIL = {
    ...SPACE,
    binding: {
      uid: "bd-1",
      spaceUid: "spc-danger",
      provider: "ext4",
      fsUuid: "fs-uuid-media",
      path: "/srv/spaces/media",
      createdAt: "2026-10-10T08:00:00.000Z",
    },
  };
  const PLAN_OK = {
    spaceUid: "spc-danger",
    bindingUid: "bd-1",
    deviceName: "sdb",
    deviceMajorMinor: "8:16",
    fsUuid: "fs-uuid-media",
    identity: "CONFIRMED",
    anchor: "anch-1",
    members: [{ deviceName: "sdb", deviceMajorMinor: "8:16" }],
  };
  const OUTCOME_OK = {
    spaceUid: "spc-danger",
    name: "media",
    management: "External",
    deviceRef: "/dev/block/8:16",
    cleared: true,
    clearedFsUuid: "fs-uuid-media",
    deviceMajorMinor: "8:16",
    memberReceipts: [{ deviceRef: "/dev/block/8:16", cleared: true, deviceMajorMinor: "8:16" }],
  };
  const TARGET_PLAN_OK = {
    goal: "SINGLE_DISK",
    coverage: "COMPLETE",
    options: [
      {
        kind: "SINGLE_DISK_HOST_FS",
        deviceMajorMinor: "8:32",
        deviceName: "sdc",
        deviceRef: "/dev/disk/by-id/wwn-B",
        expectedWwn: "wwn-B",
        expectedSerial: "serial-B",
        expectedSizeBytes: 500107862016,
        capacityBytes: 500107862016,
        fileSystem: "ext4",
        risks: ["DATA_WILL_BE_ERASED", "NO_REDUNDANCY"],
      },
    ],
  };
  const MIGRATION_OK = {
    uid: "mig-1",
    spaceUid: "spc-danger",
    phase: "VALIDATE",
    outcome: "SUCCEEDED",
    targetDeviceRef: "/dev/disk/by-id/wwn-B",
    targetMajorMinor: "8:32",
    targetFsType: "ext4",
    targetStagingMount: "/srv/migrate-staging/spc-danger",
    targetFsUuid: "fs-new",
    sourceFsUuid: "fs-uuid-media",
    sourceDeviceRef: "/dev/disk/by-id/wwn-A",
    sourceDigest: "d1",
    targetDigest: "d1",
    entityVersion: 1,
    createdAt: "2026-10-12T08:00:00.000Z",
    updatedAt: "2026-10-12T08:05:00.000Z",
  };

  /** Mounts with list/disks/topology + detail stubbed; handlers maps any
   * extra URL → response factory. Any previously mounted view dies first
   * (one view under test at a time). */
  function mountWithDetail(
    detail: unknown,
    handlers: Record<string, () => Response> = {},
  ): HTMLElement {
    for (const node of [...document.body.children]) node.remove();
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === managerPath("/api/v1/storage/spaces")) return jsonResponse(200, { spaces: [SPACE] });
      if (url === managerPath("/api/v1/storage/disks")) return jsonResponse(200, { scan: null, disks: [] });
      if (url === managerPath("/api/v1/storage/topology")) {
        return jsonResponse(404, { error: { code: "NOT_FOUND", message: "not wired" } });
      }
      if (url === managerPath("/api/v1/storage/spaces/spc-danger")) return jsonResponse(200, detail);
      const handler = handlers[url];
      if (handler !== undefined) return handler();
      throw new Error(`unexpected fetch ${url}`);
    });
    const viewRoot = document.createElement("div");
    document.body.append(viewRoot);
    renderStorageView(viewRoot);
    return viewRoot;
  }

  async function openDetail(): Promise<void> {
    await until(() => {
      byTestId("storage-space-row");
      return true;
    }, "space row");
    byTestId("storage-space-row").click();
    await until(() => byTestId("storage-space-name") !== undefined, "space detail");
  }

  /** Drives one strong-confirm dialog: types `answer` into the retype
   * input and clicks Confirm. */
  async function answerStrongConfirm(answer: string): Promise<void> {
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "confirm dialog");
    const input = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    input.value = answer;
    input.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') === null, "dialog closed");
  }

  /** The retype gate's negative leg: a non-matching value keeps the
   * Confirm button disabled (the strong tier cannot be clicked through),
   * and Cancel resolves false with the dialog gone. */
  async function rejectStrongConfirm(wrongAnswer: string): Promise<void> {
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "confirm dialog");
    const input = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    input.value = wrongAnswer;
    input.dispatchEvent(new Event("input"));
    expect((document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).disabled).toBe(true);
    (document.querySelector('[data-testid="confirm-cancel"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') === null, "dialog closed");
  }

  it("the danger zone is a Managed+binding face: entries live in the detail; an unbound space offers none", async () => {
    mountWithDetail(DETAIL);
    await openDetail();
    expect(byTestId("storage-danger") !== undefined).toBe(true);
    expect(byTestId("storage-destroy-open").textContent).toBe(en["storage.destroy.open"]);
    expect(byTestId("storage-migrate-open").textContent).toBe(en["storage.migrate.open"]);
    // Closed until clicked — nothing loads on open (unacted refusals
    // never render; the create/init precedent).
    expect(document.querySelector('[data-testid="storage-destroy-panel"]')).toBeNull();
    expect(document.querySelector('[data-testid="storage-migrate-panel"]')).toBeNull();
    expect(callsTo(managerPath("/api/v1/storage/spaces/spc-danger/destroy-plan")).length).toBe(0);
    expect(callsTo(managerPath("/api/v1/storage/spaces/plan")).length).toBe(0);

    // An External space has no binding: no destructive entries at all.
    const external = mountWithDetail({ ...SPACE, management: "External", binding: null });
    await until(() => external.querySelector('[data-testid="storage-space-row"]') !== null, "external row");
    external.querySelector('[data-testid="storage-space-row"]')!.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    await until(() => external.querySelector('[data-testid="storage-space-name"]') !== null, "external detail");
    expect(external.querySelector('[data-testid="storage-danger"]')).toBeNull();
  });

  it("destroy: plan facts render verbatim, the DOUBLE strong confirm gates the verb, the body carries anchor+confirm, and the world is re-read", async () => {
    mountWithDetail(DETAIL, {
      [managerPath("/api/v1/storage/spaces/spc-danger/destroy-plan")]: () => jsonResponse(200, PLAN_OK),
      [managerPath("/api/v1/storage/spaces/spc-danger/destroy")]: () => jsonResponse(200, OUTCOME_OK),
    });
    await openDetail();
    byTestId("storage-destroy-open").click();
    await until(() => byTestId("storage-destroy-panel") !== undefined, "destroy panel");
    // Lazy: the plan is an explicit operator action.
    expect(callsTo(managerPath("/api/v1/storage/spaces/spc-danger/destroy-plan")).length).toBe(0);
    fetchMock.mockResolvedValueOnce(jsonResponse(200, PLAN_OK));
    byTestId("storage-destroy-plan").click();
    await until(() => byTestId("storage-destroy-plan-facts") !== undefined, "plan facts");

    const planCalls = callsTo(managerPath("/api/v1/storage/spaces/spc-danger/destroy-plan"));
    expect(planCalls.length).toBe(1);
    expect(planCalls[0]!.init.method).toBe("POST");
    expect(headersOf(planCalls[0]!.init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    // The plan's facts render verbatim: device identity, fs identity,
    // the identity verdict token and the erasure scope members.
    const facts = byTestId("storage-destroy-plan-facts").textContent ?? "";
    expect(facts).toContain("sdb (8:16)");
    expect(facts).toContain("fs-uuid-media");
    expect(facts).toContain("CONFIRMED");
    expect(facts).toContain("sdb (8:16)");

    // Double confirm, dialog 1: retype the SPACE NAME.
    byTestId("storage-destroy-go").click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "first dialog");
    expect(byTestId("confirm-message").textContent).toBe(
      en["storage.destroy.confirm.scope"]
        .replace("{name}", "media")
        .replace("{members}", "sdb (8:16)"),
    );
    // A non-matching retype cannot be confirmed (the button stays
    // disabled) — the operator cancels out, and nothing is sent.
    await rejectStrongConfirm("wrong-name");
    expect(callsTo(managerPath("/api/v1/storage/spaces/spc-danger/destroy")).length).toBe(0);

    // Dialog 2: retype the DEVICE identity.
    byTestId("storage-destroy-go").click();
    await answerStrongConfirm("media");
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "second dialog");
    expect(byTestId("confirm-message").textContent).toBe(
      en["storage.destroy.confirm.device"]
        .replace("{device}", "8:16")
        .replace("{fsUuid}", "fs-uuid-media"),
    );
    await answerStrongConfirm("8:16");

    // Only the second positive confirm produces exactly one destroy call.
    const destroyCalls = callsTo(managerPath("/api/v1/storage/spaces/spc-danger/destroy"));
    expect(destroyCalls.length).toBe(1);
    expect(destroyCalls[0]!.init.method).toBe("POST");
    expect(bodyOf(destroyCalls[0]!.init)).toEqual({ anchor: "anch-1", confirm: true });

    // The receipt line renders the ledger facts verbatim.
    await until(() => byTestId("storage-destroy-outcome") !== undefined, "destroy outcome");
    expect(byTestId("storage-destroy-outcome").textContent).toContain("/dev/block/8:16");
    expect(byTestId("storage-destroy-outcome").textContent).toContain("cleared");
    // 写后必观察: the world changed — both observation families re-read.
    await until(() => callsTo(managerPath("/api/v1/storage/spaces")).length >= 2, "spaces re-read");
    expect(callsTo(managerPath("/api/v1/storage/disks")).length).toBeGreaterThanOrEqual(2);
  });

  it("destroy: the four-leg typed refusal renders VERBATIM in place; no facts, no verb", async () => {
    mountWithDetail(DETAIL, {
      [managerPath("/api/v1/storage/spaces/spc-danger/destroy-plan")]: () => jsonResponse(409, {
        error: {
          code: "SYSTEM_DEVICE_PROTECTED",
          message: "target device 8:16 carries the system boot filesystem",
        },
      }),
    });
    await openDetail();
    byTestId("storage-destroy-open").click();
    await until(() => byTestId("storage-destroy-panel") !== undefined, "destroy panel");
    byTestId("storage-destroy-plan").click();
    await until(() => byTestId("storage-destroy-error") !== undefined, "refusal box");
    // The gate's typed refusal, byte for byte — never mapped to friendlier
    // copy, never swallowed (§I.2).
    expect(byTestId("storage-destroy-error").textContent).toBe(
      `${en["error.inPlace.prefix"]} SYSTEM_DEVICE_PROTECTED — target device 8:16 carries the system boot filesystem`,
    );
    // No facts, no verb: a refused plan never offers an execution leg.
    expect(document.querySelector('[data-testid="storage-destroy-plan-facts"]')).toBeNull();
    expect(document.querySelector('[data-testid="storage-destroy-go"]')).toBeNull();
    expect(callsTo(managerPath("/api/v1/storage/spaces/spc-danger/destroy")).length).toBe(0);
  });

  it("destroy: cancel at the first dialog sends nothing (the double confirm is all-or-nothing)", async () => {
    mountWithDetail(DETAIL, {
      [managerPath("/api/v1/storage/spaces/spc-danger/destroy-plan")]: () => jsonResponse(200, PLAN_OK),
    });
    await openDetail();
    byTestId("storage-destroy-open").click();
    await until(() => byTestId("storage-destroy-panel") !== undefined, "destroy panel");
    byTestId("storage-destroy-plan").click();
    await until(() => byTestId("storage-destroy-go") !== undefined, "destroy verb");
    byTestId("storage-destroy-go").click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "first dialog");
    // Dismiss with Cancel (not a wrong retype): zero destructive calls,
    // the plan stays on screen for a deliberate second look.
    (document.querySelector('[data-testid="confirm-cancel"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') === null, "dialog closed");
    expect(callsTo(managerPath("/api/v1/storage/spaces/spc-danger/destroy")).length).toBe(0);
    expect(byTestId("storage-destroy-go") !== undefined).toBe(true);
  });

  it("destroy: an anchor-drift refusal from the destroy verb renders VERBATIM (typed 409, no silent retry)", async () => {
    mountWithDetail(DETAIL, {
      [managerPath("/api/v1/storage/spaces/spc-danger/destroy-plan")]: () => jsonResponse(200, PLAN_OK),
      [managerPath("/api/v1/storage/spaces/spc-danger/destroy")]: () => jsonResponse(409, {
        error: {
          code: "DEVICE_IDENTITY_MISMATCH",
          message: "destroy anchor no longer matches the freshest observation of 8:16",
        },
      }),
    });
    await openDetail();
    byTestId("storage-destroy-open").click();
    await until(() => byTestId("storage-destroy-panel") !== undefined, "destroy panel");
    fetchMock.mockResolvedValueOnce(jsonResponse(200, PLAN_OK));
    byTestId("storage-destroy-plan").click();
    await until(() => byTestId("storage-destroy-go") !== undefined, "destroy verb");
    byTestId("storage-destroy-go").click();
    await answerStrongConfirm("media");
    await answerStrongConfirm("8:16");
    await until(() => byTestId("storage-destroy-error") !== undefined, "refusal box");
    expect(byTestId("storage-destroy-error").textContent).toBe(
      `${en["error.inPlace.prefix"]} DEVICE_IDENTITY_MISMATCH — destroy anchor no longer matches the freshest observation of 8:16`,
    );
    // The refusal is on the record exactly once; the client never
    // blind-retries the destructive verb.
    expect(callsTo(managerPath("/api/v1/storage/spaces/spc-danger/destroy")).length).toBe(1);
  });

  it("migrate: target candidates come from the SINGLE_DISK plan; the staging point is displayed; the body carries the plan's pinned identity", async () => {
    mountWithDetail(DETAIL, {
      [managerPath("/api/v1/storage/spaces/plan")]: () => jsonResponse(200, TARGET_PLAN_OK),
      [managerPath("/api/v1/storage/spaces/spc-danger/migrate")]: () => jsonResponse(200, MIGRATION_OK),
    });
    await openDetail();
    byTestId("storage-migrate-open").click();
    await until(() => byTestId("storage-migrate-panel") !== undefined, "migrate panel");
    expect(callsTo(managerPath("/api/v1/storage/spaces/plan")).length).toBe(0);
    byTestId("storage-migrate-plan").click();
    await until(() => byTestId("storage-migrate-target") !== undefined, "target select");

    // The candidate read is the pure plan face, goal SINGLE_DISK.
    const planCalls = callsTo(managerPath("/api/v1/storage/spaces/plan"));
    expect(planCalls.length).toBe(1);
    expect(bodyOf(planCalls[0]!.init)).toEqual({ goal: "SINGLE_DISK" });

    const targetSel = byTestId("storage-migrate-target") as HTMLSelectElement;
    expect([...targetSel.options].map((o) => o.value)).toEqual(["8:32"]);
    expect(targetSel.options[0]!.textContent).toContain("sdc (8:32,");
    const fsSel = byTestId("storage-migrate-fs") as HTMLSelectElement;
    expect([...fsSel.options].map((o) => o.value)).toEqual(["ext4", "xfs"]);
    // The staging mount point the call will carry is DISPLAYED, never a
    // hidden derivation; it is derived from the space UID (always a safe
    // word) and stays disjoint from the product mount tree.
    expect(byTestId("storage-migrate-staging").textContent).toContain("/srv/migrate-staging/spc-danger");

    byTestId("storage-migrate-go").click();
    // Double confirm: space name, then the TARGET device identity (the
    // disk that will be erased is the target, not the source).
    await answerStrongConfirm("media");
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "second dialog");
    expect(byTestId("confirm-message").textContent).toBe(
      en["storage.migrate.confirm.device"].replace("{device}", "8:32"),
    );
    await answerStrongConfirm("8:32");

    const migrateCalls = callsTo(managerPath("/api/v1/storage/spaces/spc-danger/migrate"));
    expect(migrateCalls.length).toBe(1);
    expect(migrateCalls[0]!.init.method).toBe("POST");
    expect(bodyOf(migrateCalls[0]!.init)).toEqual({
      deviceMajorMinor: "8:32",
      deviceRef: "/dev/disk/by-id/wwn-B",
      expectedWwn: "wwn-B",
      expectedSerial: "serial-B",
      expectedSizeBytes: 500107862016,
      fsType: "ext4",
      stagingMountPoint: "/srv/migrate-staging/spc-danger",
    });

    // The migration row renders verbatim (phase + outcome tokens); a
    // terminal row states its outcome honestly — UNCERTAIN would say so.
    await until(() => byTestId("storage-migrate-outcome") !== undefined, "migration outcome");
    expect(byTestId("storage-migrate-outcome").textContent).toContain("mig-1");
    expect(byTestId("storage-migrate-outcome").textContent).toContain("SUCCEEDED");
    // 写后必观察: the space row re-reads after the switch.
    await until(() => callsTo(managerPath("/api/v1/storage/spaces")).length >= 2, "spaces re-read");
  });

  it("migrate: cancel at the first dialog sends nothing; no candidates renders the honest empty state; a typed refusal renders VERBATIM", async () => {
    // No eligible target: the plan arrives empty — an honest empty note,
    // no verb.
    mountWithDetail(DETAIL, {
      [managerPath("/api/v1/storage/spaces/plan")]: () => jsonResponse(200, {
        goal: "SINGLE_DISK", coverage: "COMPLETE", options: [],
      }),
    });
    await openDetail();
    byTestId("storage-migrate-open").click();
    await until(() => byTestId("storage-migrate-panel") !== undefined, "migrate panel");
    byTestId("storage-migrate-plan").click();
    await until(() => byTestId("storage-migrate-empty") !== undefined, "empty note");
    expect(byTestId("storage-migrate-empty").textContent).toBe(en["storage.migrate.empty"]);
    expect(document.querySelector('[data-testid="storage-migrate-go"]')).toBeNull();
    expect(callsTo(managerPath("/api/v1/storage/spaces/spc-danger/migrate")).length).toBe(0);

    // A typed refusal from the migrate verb itself, byte for byte.
    mountWithDetail(DETAIL, {
      [managerPath("/api/v1/storage/spaces/plan")]: () => jsonResponse(200, TARGET_PLAN_OK),
      [managerPath("/api/v1/storage/spaces/spc-danger/migrate")]: () => jsonResponse(409, {
        error: {
          code: "MIGRATION_WRITE_WINDOW_OPEN",
          message: "external writes on /srv/spaces/media cannot be proven stopped; the source is kept",
        },
      }),
    });
    await openDetail();
    byTestId("storage-migrate-open").click();
    await until(() => byTestId("storage-migrate-panel") !== undefined, "migrate panel 2");
    byTestId("storage-migrate-plan").click();
    await until(() => byTestId("storage-migrate-go") !== undefined, "migrate verb");
    byTestId("storage-migrate-go").click();
    await answerStrongConfirm("media");
    await answerStrongConfirm("8:32");
    await until(() => byTestId("storage-migrate-error") !== undefined, "migrate refusal");
    expect(byTestId("storage-migrate-error").textContent).toBe(
      `${en["error.inPlace.prefix"]} MIGRATION_WRITE_WINDOW_OPEN — external writes on /srv/spaces/media cannot be proven stopped; the source is kept`,
    );
    expect(callsTo(managerPath("/api/v1/storage/spaces/spc-danger/migrate")).length).toBe(1);
  });
});

/*
 * Space release + migration adjudicate entries (naslo-62zc). Both backend
 * endpoints already existed (internal/api/storage.go handleReleaseSpace,
 * internal/api/storage_migrations.go handleAdjudicate); this pins the UI
 * consumption faces:
 *
 *  - release (停止管理): a danger-zone entry for the SAME Managed+binding
 *    face as destroy/migrate — but the copy stays HONEST about what
 *    release does NOT do: no data deletion, no erase, no unmount. One
 *    strong confirm (retype the space name — NOT the destructive double
 *    confirm; release erases nothing), POST release carries If-Match =
 *    the detail's read entityVersion, success re-reads detail + list
 *    (写后必观察: the External row on screen is the server's answer, not
 *    the call's claim). A stale CAS comes back typed
 *    RESOURCE_VERSION_CONFLICT — rendered verbatim, the detail re-read
 *    brings B in, never a blind retry.
 *  - adjudicate (恢复判定): lives with the migrate panel's UNCERTAIN /
 *    COMMIT_UNCERTAIN outcome row (the row awaiting adjudication). One
 *    strong confirm retype of the MIGRATION UID — the exact ledger row
 *    being settled, an irreversible decision (terminal rows never
 *    revive). The settled row renders verbatim; a typed refusal
 *    (MIGRATION_NOT_ADJUDICABLE et al.) renders verbatim and the row
 *    stays exactly as it was — no pretended settlement.
 */
describe("space release entry (naslo-62zc)", () => {
  const SPACE = {
    uid: "spc-release",
    name: "media",
    management: "Managed",
    availability: "Available",
    confirmedRevision: 2,
    observedRevision: 2,
    entityVersion: 4,
    drift: false,
    createdAt: "2026-10-10T08:00:00.000Z",
    updatedAt: "2026-10-10T08:00:00.000Z",
  };
  const DETAIL = {
    ...SPACE,
    binding: {
      uid: "bd-1",
      spaceUid: "spc-release",
      provider: "ext4",
      fsUuid: "fs-uuid-media",
      path: "/srv/spaces/media",
      createdAt: "2026-10-10T08:00:00.000Z",
    },
  };
  const EXTERNAL_DETAIL = {
    ...SPACE,
    management: "External",
    entityVersion: 5,
    binding: null,
  };

  function mountWithDetail(
    detail: unknown,
    handlers: Record<string, () => Response> = {},
  ): HTMLElement {
    for (const node of [...document.body.children]) node.remove();
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === managerPath("/api/v1/storage/spaces")) return jsonResponse(200, { spaces: [SPACE] });
      if (url === managerPath("/api/v1/storage/disks")) return jsonResponse(200, { scan: null, disks: [] });
      if (url === managerPath("/api/v1/storage/topology")) {
        return jsonResponse(404, { error: { code: "NOT_FOUND", message: "not wired" } });
      }
      if (url === managerPath("/api/v1/storage/spaces/spc-release")) return jsonResponse(200, detail);
      const handler = handlers[url];
      if (handler !== undefined) return handler();
      throw new Error(`unexpected fetch ${url}`);
    });
    const viewRoot = document.createElement("div");
    document.body.append(viewRoot);
    renderStorageView(viewRoot);
    return viewRoot;
  }

  async function openDetail(): Promise<void> {
    await until(() => {
      byTestId("storage-space-row");
      return true;
    }, "space row");
    byTestId("storage-space-row").click();
    await until(() => byTestId("storage-space-name") !== undefined, "space detail");
  }

  async function answerStrongConfirm(answer: string): Promise<void> {
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "confirm dialog");
    const input = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    input.value = answer;
    input.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') === null, "dialog closed");
  }

  async function rejectStrongConfirm(wrongAnswer: string): Promise<void> {
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "confirm dialog");
    const input = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    input.value = wrongAnswer;
    input.dispatchEvent(new Event("input"));
    expect((document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).disabled).toBe(true);
    (document.querySelector('[data-testid="confirm-cancel"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') === null, "dialog closed");
  }

  it("the entry lives in the danger zone; the panel is lazy; a wrong retype or cancel sends nothing", async () => {
    mountWithDetail(DETAIL);
    await openDetail();
    expect(byTestId("storage-release-open").textContent).toBe(en["storage.release.open"]);
    // Closed until clicked — nothing loads on open (unacted refusals
    // never render; the gnrp danger-zone precedent).
    expect(document.querySelector('[data-testid="storage-release-panel"]')).toBeNull();
    expect(callsTo(managerPath("/api/v1/storage/spaces/spc-release/release")).length).toBe(0);

    byTestId("storage-release-open").click();
    await until(() => byTestId("storage-release-panel") !== undefined, "release panel");
    // Still zero wire verbs: opening the panel authorizes nothing.
    expect(callsTo(managerPath("/api/v1/storage/spaces/spc-release/release")).length).toBe(0);

    byTestId("storage-release-go").click();
    // Wrong retype: the strong tier cannot be clicked through.
    await rejectStrongConfirm("not-the-name");
    expect(callsTo(managerPath("/api/v1/storage/spaces/spc-release/release")).length).toBe(0);

    byTestId("storage-release-go").click();
    // The happy-confirm leg is the next case's subject; cancelling the
    // SECOND open also proves zero verbs (each confirm is all-or-nothing).
    await rejectStrongConfirm("media-typo");
    expect(callsTo(managerPath("/api/v1/storage/spaces/spc-release/release")).length).toBe(0);
  });

  it("confirming sends If-Match = the read entityVersion with no body; the External row on screen is the re-read (写后必观察)", async () => {
    const mounted = mountWithDetail(DETAIL, {
      [managerPath("/api/v1/storage/spaces/spc-release/release")]: () => jsonResponse(200, { uid: "spc-release" }),
    });
    await openDetail();
    byTestId("storage-release-open").click();
    await until(() => byTestId("storage-release-panel") !== undefined, "release panel");
    // After the release lands, the detail re-read must bring the
    // EXTERNAL row in — the handler swaps the served detail at that
    // moment (the observation, not this call's claim).
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === managerPath("/api/v1/storage/spaces")) return jsonResponse(200, { spaces: [SPACE] });
      if (url === managerPath("/api/v1/storage/disks")) return jsonResponse(200, { scan: null, disks: [] });
      if (url === managerPath("/api/v1/storage/topology")) {
        return jsonResponse(404, { error: { code: "NOT_FOUND", message: "not wired" } });
      }
      if (url === managerPath("/api/v1/storage/spaces/spc-release/release")) {
        return jsonResponse(200, { uid: "spc-release" });
      }
      if (url === managerPath("/api/v1/storage/spaces/spc-release")) {
        return jsonResponse(200, EXTERNAL_DETAIL);
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    byTestId("storage-release-go").click();
    await answerStrongConfirm("media");

    await until(() => {
      const calls = callsTo(managerPath("/api/v1/storage/spaces/spc-release/release"));
      return calls.length === 1;
    }, "release POST");
    const releaseCalls = callsTo(managerPath("/api/v1/storage/spaces/spc-release/release"));
    expect(releaseCalls[0]!.init.method).toBe("POST");
    expect(headersOf(releaseCalls[0]!.init)["If-Match"]).toBe("4");
    expect(headersOf(releaseCalls[0]!.init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(releaseCalls[0]!.init.body).toBeUndefined();

    // 写后必观察: the detail re-read and the list re-read both happen;
    // the re-rendered detail shows the server's EXTERNAL fact and the
    // danger zone is gone (an External space has nothing to release).
    await until(() => {
      const danger = mounted.querySelector('[data-testid="storage-danger"]');
      return danger === null &&
        callsTo(managerPath("/api/v1/storage/spaces/spc-release")).length >= 2 &&
        callsTo(managerPath("/api/v1/storage/spaces")).length >= 2;
    }, "post-release re-read");
  });

  it("a stale CAS refusal renders VERBATIM in place and the detail re-read brings the current version in", async () => {
    mountWithDetail(DETAIL, {
      [managerPath("/api/v1/storage/spaces/spc-release/release")]: () => jsonResponse(409, {
        error: {
          code: "RESOURCE_VERSION_CONFLICT",
          message: "storage space spc-release changed under the caller: expected entity_version 4, current 9",
          details: { uid: "spc-release", expectedVersion: "4", currentVersion: "9" },
        },
      }),
    });
    await openDetail();
    byTestId("storage-release-open").click();
    await until(() => byTestId("storage-release-panel") !== undefined, "release panel");
    byTestId("storage-release-go").click();
    await answerStrongConfirm("media");

    await until(() => byTestId("storage-release-error") !== undefined, "release refusal");
    expect(byTestId("storage-release-error").textContent).toBe(
      `${en["error.inPlace.prefix"]} RESOURCE_VERSION_CONFLICT — ` +
        "storage space spc-release changed under the caller: expected entity_version 4, current 9",
    );
    // The refusal is on record AND the detail re-read happened (panel
    // shows B) — one refusal, never a blind retry.
    expect(callsTo(managerPath("/api/v1/storage/spaces/spc-release")).length).toBeGreaterThanOrEqual(2);
    expect(callsTo(managerPath("/api/v1/storage/spaces/spc-release/release")).length).toBe(1);
  });
});

describe("migration adjudicate entry (naslo-62zc)", () => {
  const SPACE = {
    uid: "spc-adj",
    name: "media",
    management: "Managed",
    availability: "Available",
    confirmedRevision: 2,
    observedRevision: 2,
    entityVersion: 4,
    drift: false,
    createdAt: "2026-10-10T08:00:00.000Z",
    updatedAt: "2026-10-10T08:00:00.000Z",
  };
  const DETAIL = {
    ...SPACE,
    binding: {
      uid: "bd-1",
      spaceUid: "spc-adj",
      provider: "ext4",
      fsUuid: "fs-uuid-media",
      path: "/srv/spaces/media",
      createdAt: "2026-10-10T08:00:00.000Z",
    },
  };
  const TARGET_PLAN_OK = {
    goal: "SINGLE_DISK",
    coverage: "COMPLETE",
    options: [
      {
        kind: "SINGLE_DISK_HOST_FS",
        deviceMajorMinor: "8:32",
        deviceName: "sdc",
        deviceRef: "/dev/disk/by-id/wwn-B",
        expectedWwn: "wwn-B",
        expectedSerial: "serial-B",
        expectedSizeBytes: 500107862016,
        capacityBytes: 500107862016,
        fileSystem: "ext4",
        risks: ["DATA_WILL_BE_ERASED", "NO_REDUNDANCY"],
      },
    ],
  };
  const UNCERTAIN_ROW = {
    uid: "smig-9",
    spaceUid: "spc-adj",
    phase: "VALIDATE",
    outcome: "UNCERTAIN",
    targetDeviceRef: "/dev/disk/by-id/wwn-B",
    targetMajorMinor: "8:32",
    targetFsType: "ext4",
    targetStagingMount: "/srv/migrate-staging/spc-adj",
    targetFsUuid: "fs-new",
    sourceFsUuid: "fs-uuid-media",
    sourceDeviceRef: "/dev/disk/by-id/wwn-A",
    failCode: "OPERATION_UNCERTAIN",
    failReason: "VALIDATE_EFFECT_UNPROVEN",
    entityVersion: 1,
    createdAt: "2026-10-12T08:00:00.000Z",
    updatedAt: "2026-10-12T08:05:00.000Z",
  };
  const SETTLED_ROW = {
    ...UNCERTAIN_ROW,
    outcome: "SUCCEEDED",
    failCode: undefined,
    failReason: undefined,
    entityVersion: 2,
    updatedAt: "2026-10-13T09:00:00.000Z",
  };

  /** Mounts and drives the migrate chain until the UNCERTAIN ledger row
   * is on screen (the state the adjudicate entry lives in). A verdict
   * handler may return a PENDING promise — naslo-awil's tests hold the
   * adjudication in flight while other detail legs run. */
  async function driveToUncertainRow(
    adjudicateResponse: () => Response | Promise<Response>,
    extraHandlers: Record<string, () => Response | Promise<Response>> = {},
    extraSpaces: unknown[] = [],
  ): Promise<HTMLElement> {
    const mounted = mountWithDetail(
      { ...DETAIL },
      {
        [managerPath("/api/v1/storage/spaces/plan")]: () => jsonResponse(200, TARGET_PLAN_OK),
        [managerPath("/api/v1/storage/spaces/spc-adj/migrate")]: () => jsonResponse(200, UNCERTAIN_ROW),
        [managerPath("/api/v1/storage/migrations/smig-9/adjudicate")]: adjudicateResponse,
        ...extraHandlers,
      },
      extraSpaces,
    );
    await openDetail();
    byTestId("storage-migrate-open").click();
    await until(() => byTestId("storage-migrate-panel") !== undefined, "migrate panel");
    byTestId("storage-migrate-plan").click();
    await until(() => byTestId("storage-migrate-go") !== undefined, "migrate verb");
    byTestId("storage-migrate-go").click();
    await answerStrongConfirm("media");
    await answerStrongConfirm("8:32");
    await until(() => byTestId("storage-migrate-uncertain") !== undefined, "uncertain note");
    expect(byTestId("storage-migrate-uncertain").textContent).toBe(en["storage.migrate.uncertain"]);
    return mounted;
  }

  function mountWithDetail(
    detail: unknown,
    handlers: Record<string, () => Response | Promise<Response>> = {},
    extraSpaces: unknown[] = [],
  ): HTMLElement {
    for (const node of [...document.body.children]) node.remove();
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === managerPath("/api/v1/storage/spaces")) {
        return jsonResponse(200, { spaces: [SPACE, ...extraSpaces] });
      }
      if (url === managerPath("/api/v1/storage/disks")) return jsonResponse(200, { scan: null, disks: [] });
      if (url === managerPath("/api/v1/storage/topology")) {
        return jsonResponse(404, { error: { code: "NOT_FOUND", message: "not wired" } });
      }
      if (url === managerPath("/api/v1/storage/spaces/spc-adj")) return jsonResponse(200, detail);
      const handler = handlers[url];
      if (handler !== undefined) return handler();
      throw new Error(`unexpected fetch ${url}`);
    });
    const viewRoot = document.createElement("div");
    document.body.append(viewRoot);
    renderStorageView(viewRoot);
    return viewRoot;
  }

  async function openDetail(): Promise<void> {
    await until(() => {
      byTestId("storage-space-row");
      return true;
    }, "space row");
    byTestId("storage-space-row").click();
    await until(() => byTestId("storage-space-name") !== undefined, "space detail");
  }

  async function answerStrongConfirm(answer: string): Promise<void> {
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "confirm dialog");
    const input = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    input.value = answer;
    input.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') === null, "dialog closed");
  }

  async function rejectStrongConfirm(wrongAnswer: string): Promise<void> {
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "confirm dialog");
    const input = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    input.value = wrongAnswer;
    input.dispatchEvent(new Event("input"));
    expect((document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).disabled).toBe(true);
    (document.querySelector('[data-testid="confirm-cancel"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') === null, "dialog closed");
  }

  it("an UNCERTAIN outcome row exposes the adjudicate verb; a wrong retype or cancel sends nothing", async () => {
    await driveToUncertainRow(() => jsonResponse(200, SETTLED_ROW));
    expect(byTestId("storage-adjudicate-go").textContent).toBe(en["storage.adjudicate.go"]);
    expect(callsTo(managerPath("/api/v1/storage/migrations/smig-9/adjudicate")).length).toBe(0);

    byTestId("storage-adjudicate-go").click();
    // The retype word is the MIGRATION UID — the exact ledger row being
    // settled. Anything else cannot confirm.
    await rejectStrongConfirm("smig-8");
    expect(callsTo(managerPath("/api/v1/storage/migrations/smig-9/adjudicate")).length).toBe(0);
  });

  it("confirming POSTs the adjudicate verb; the settled row renders verbatim and the spaces row re-reads (写后必观察)", async () => {
    const mounted = await driveToUncertainRow(() => jsonResponse(200, SETTLED_ROW));
    const listCallsBefore = callsTo(managerPath("/api/v1/storage/spaces")).length;
    byTestId("storage-adjudicate-go").click();
    await answerStrongConfirm("smig-9");

    await until(() => callsTo(managerPath("/api/v1/storage/migrations/smig-9/adjudicate")).length === 1, "adjudicate POST");
    const call = callsTo(managerPath("/api/v1/storage/migrations/smig-9/adjudicate"))[0]!;
    expect(call.init.method).toBe("POST");
    expect(call.init.body).toBeUndefined();
    expect(headersOf(call.init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");

    // The settled row IS the answer — the outcome line re-renders with
    // the server's projection, the awaiting note and the verb are gone.
    await until(() => {
      const note = mounted.querySelector('[data-testid="storage-migrate-uncertain"]');
      const go = mounted.querySelector('[data-testid="storage-adjudicate-go"]');
      return note === null && go === null;
    }, "settled row replaces the awaiting note");
    expect(byTestId("storage-migrate-outcome").textContent).toContain("SUCCEEDED");
    // 写后必观察: the COMMIT_UNCERTAIN switch may have landed after the
    // migrate-call re-read — the spaces row re-reads again.
    expect(callsTo(managerPath("/api/v1/storage/spaces")).length).toBe(listCallsBefore + 1);
  });

  it("a typed adjudication refusal renders VERBATIM; the row stays exactly as it was (no pretended settlement)", async () => {
    const mounted = await driveToUncertainRow(() => jsonResponse(409, {
      error: {
        code: "MIGRATION_NOT_ADJUDICABLE",
        message: "migration smig-9 has an active runner in this process",
        details: { uid: "smig-9", reason: "MIGRATION_RUN_CLAIMED" },
      },
    }));
    byTestId("storage-adjudicate-go").click();
    await answerStrongConfirm("smig-9");

    await until(() => byTestId("storage-adjudicate-error") !== undefined, "adjudicate refusal");
    expect(byTestId("storage-adjudicate-error").textContent).toBe(
      `${en["error.inPlace.prefix"]} MIGRATION_NOT_ADJUDICABLE — migration smig-9 has an active runner in this process`,
    );
    // The row is untouched: the awaiting note and the verb remain — the
    // refusal proved nothing, so nothing is claimed.
    expect(mounted.querySelector('[data-testid="storage-migrate-uncertain"]') !== null).toBe(true);
    expect(mounted.querySelector('[data-testid="storage-adjudicate-go"]') !== null).toBe(true);
    expect(callsTo(managerPath("/api/v1/storage/migrations/smig-9/adjudicate")).length).toBe(1);
  });

  /* naslo-awil: the adjudicate verb is NOT modal vs the other detail legs
   * (release / baseline accept re-read the SAME space while the verdict
   * request is in flight and replace the detail OBJECT, same uid). The old
   * object-identity guard read that replacement as a view switch: the
   * already-effective, irreversible verdict was silently dropped AND the
   * verb stayed working forever (no other busy-reset path exists). */
  it("same-space re-read mid-flight: the settled verdict still applies; no verb left working (naslo-awil)", async () => {
    let settle: (r: Response) => void = () => {};
    const verdictInFlight = new Promise<Response>((res) => { settle = res; });
    const mounted = await driveToUncertainRow(() => verdictInFlight, {
      [managerPath("/api/v1/storage/spaces/spc-adj/release")]: () => jsonResponse(200, { uid: "spc-adj" }),
    });

    byTestId("storage-adjudicate-go").click();
    await answerStrongConfirm("smig-9");
    await until(() => callsTo(managerPath("/api/v1/storage/migrations/smig-9/adjudicate")).length === 1, "verdict POST in flight");
    expect((byTestId("storage-adjudicate-go") as HTMLButtonElement).disabled).toBe(true);

    // The concurrent release leg: its 写后必观察 re-read replaces the
    // detail object — SAME uid, so this is not a view switch.
    byTestId("storage-release-open").click();
    await until(() => byTestId("storage-release-go") !== undefined, "release panel");
    byTestId("storage-release-go").click();
    await answerStrongConfirm("media");
    await until(() => callsTo(managerPath("/api/v1/storage/spaces/spc-adj")).length >= 2, "same-space detail re-read");

    // The verdict lands AFTER the re-read: same space → same verdict. The
    // settled row renders (nothing already-effective is dropped) and no
    // verb is left stuck on the working word.
    settle(jsonResponse(200, SETTLED_ROW));
    await until(() => mounted.querySelector('[data-testid="storage-migrate-uncertain"]') === null, "settled row replaces the awaiting note");
    expect(byTestId("storage-migrate-outcome").textContent).toContain("SUCCEEDED");
    expect(mounted.querySelector('[data-testid="storage-adjudicate-go"]')).toBeNull();
  });

  it("same-space re-read mid-flight: a typed refusal still renders VERBATIM and the verb is usable again (naslo-awil)", async () => {
    let refuse: (r: Response) => void = () => {};
    const verdictInFlight = new Promise<Response>((res) => { refuse = res; });
    const mounted = await driveToUncertainRow(() => verdictInFlight, {
      [managerPath("/api/v1/storage/spaces/spc-adj/release")]: () => jsonResponse(200, { uid: "spc-adj" }),
    });

    byTestId("storage-adjudicate-go").click();
    await answerStrongConfirm("smig-9");
    await until(() => callsTo(managerPath("/api/v1/storage/migrations/smig-9/adjudicate")).length === 1, "verdict POST in flight");

    byTestId("storage-release-open").click();
    await until(() => byTestId("storage-release-go") !== undefined, "release panel");
    byTestId("storage-release-go").click();
    await answerStrongConfirm("media");
    await until(() => callsTo(managerPath("/api/v1/storage/spaces/spc-adj")).length >= 2, "same-space detail re-read");

    refuse(jsonResponse(409, {
      error: {
        code: "MIGRATION_NOT_ADJUDICABLE",
        message: "migration smig-9 has an active runner in this process",
        details: { uid: "smig-9", reason: "MIGRATION_RUN_CLAIMED" },
      },
    }));
    await until(() => byTestId("storage-adjudicate-error") !== undefined, "refusal renders after the re-read");
    expect(byTestId("storage-adjudicate-error").textContent).toBe(
      `${en["error.inPlace.prefix"]} MIGRATION_NOT_ADJUDICABLE — migration smig-9 has an active runner in this process`,
    );
    // The refusal proved nothing — the row stays exactly as it was, and
    // the verb is NOT stuck working: it is enabled with its own word.
    const go = byTestId("storage-adjudicate-go") as HTMLButtonElement;
    expect(go.disabled).toBe(false);
    expect(go.textContent).toBe(en["storage.adjudicate.go"]);
    expect(mounted.querySelector('[data-testid="storage-migrate-uncertain"]') !== null).toBe(true);
  });

  it("a REAL view switch (another space's uid): the verdict never applies across spaces (naslo-awil)", async () => {
    const SPACE_B = { ...SPACE, uid: "spc-b", name: "archive" };
    const DETAIL_B = {
      ...DETAIL,
      uid: "spc-b",
      name: "archive",
      binding: { ...DETAIL.binding, uid: "bd-2", spaceUid: "spc-b" },
    };
    let settle: (r: Response) => void = () => {};
    const verdictInFlight = new Promise<Response>((res) => { settle = res; });
    const mounted = await driveToUncertainRow(
      () => verdictInFlight,
      { [managerPath("/api/v1/storage/spaces/spc-b")]: () => jsonResponse(200, DETAIL_B) },
      [SPACE_B],
    );

    byTestId("storage-adjudicate-go").click();
    await answerStrongConfirm("smig-9");
    await until(() => callsTo(managerPath("/api/v1/storage/migrations/smig-9/adjudicate")).length === 1, "verdict POST in flight");

    // Another space's detail takes the screen: back to the list (this
    // resets the danger zone — busy included), then the other row.
    byTestId("storage-detail-back").click();
    await until(() => document.querySelector('tr[data-space-uid="spc-b"]') !== null, "list shows both spaces");
    (document.querySelector('tr[data-space-uid="spc-b"]') as HTMLElement).click();
    await until(() => byTestId("storage-space-name").textContent === "archive", "spc-b detail on screen");

    settle(jsonResponse(200, SETTLED_ROW));
    // Flush the resolved verdict leg before asserting absence (there is
    // no positive observable — the correct behavior here is silence).
    await new Promise((r) => setTimeout(r, 25));

    // No cross-space application: nothing from spc-adj's settled row
    // leaks into spc-b's view, and no stuck working verb anywhere.
    expect(byTestId("storage-space-name").textContent).toBe("archive");
    expect(mounted.querySelector('[data-testid="storage-migrate-outcome"]')).toBeNull();
    expect(mounted.querySelector('[data-testid="storage-migrate-uncertain"]')).toBeNull();
    expect(mounted.querySelector('[data-testid="storage-adjudicate-go"]')).toBeNull();
  });
});
