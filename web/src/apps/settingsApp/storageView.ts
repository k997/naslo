/*
 * Storage & Disks admin view (naslo-53j.4) over api/storage.ts
 * (internal/api/storage.go — the wire contract; this file only renders).
 *
 * Layout (architecture.md §11.1 管理页形状): list → detail; the disk
 * observation plane renders under the space list (one scan banner + one
 * table). The space-topology projection (naslo-d3z.6, §3.1 nested spaces
 * / one-disk-many-spaces) renders between them: the deduplicated capacity
 * aggregate (each backend filesystem counted ONCE — nested members never
 * add their capacity again) and the destructive-operation warning for
 * spaces that share a backend filesystem or physical disk / nest within
 * each other. The topology face is an OPTIONAL surface (naslo-bnw
 * Unwired precedent): a 404/unavailable answer renders as an honest
 * unavailable note — never fabricated relations, never silently skipped.
 *
 * §4.3 drift three-column: a Managed space whose confirmed revision
 * differs from the observed one renders 原状态(基线 A) / 当前实际(B) /
 * 本次修改(接受 B 只更新基线). Accept sends the READ entityVersion as
 * If-Match; a stale submit comes back typed (409
 * RESOURCE_VERSION_CONFLICT carrying the current version) — the refusal
 * renders verbatim and the detail is RE-READ so the panel shows B; the
 * client never blind-retries (lessons: 三态结果/不盲重试).
 *
 * Honesty: External spaces never drift (§4.2) and get no accept control;
 * model/temperature/SMART are not projected by the plane (scope note);
 * an absent ioErrCount renders as unknown, never zero; an unobserved
 * capacity group is declared unobserved, never read as zero.
 *
 * Lifecycle: the shell (settingsApp.ts) re-renders this view on locale
 * switches and drops it with the window; in-flight responses are dropped
 * by the seq guard, never applied to a stale view.
 *
 * Creation face (naslo-appg, storage_spaces.go plan/create-disk/create-redundant): the
 * wizard quick-create's sibling management entry — goal → plan → create
 * over the SAME three endpoints (api/storageSpaces.ts, the shared module).
 * The plan is an explicit operator action (nothing loads on mount or on
 * open); the derived mount point is displayed, never hidden; option
 * kinds this UI cannot drive render read-only behind an honest note
 * (naslo-q2qs ruling); a created space re-reads the list (写后必观察).
 *
 * Member selection (naslo-usc6): a redundant option's plan-pinned members
 * are CANDIDATES, not the submission — each renders as a checkbox under
 * the option row, none pre-checked (explicit ruling: the default全不选,
 * the operator's ticks are the only source of the submitted subset), and
 * the create verb stays disabled until the selection satisfies the
 * layout's minimum (client mirror of ValidateRedundantLayout; the server
 * re-checks every member anyway). Evidence fields still come from the
 * plan's pinned arrays — never hand-built identities.
 */
import { t, type CatalogKey } from "../../i18n.ts";
import {
  listDisks,
  listSpaces,
  getSpace,
  confirmBaseline,
  type StorageSpace,
  type StorageSpaceDetail,
  type StorageScan,
  type StorageDisk,
} from "../../api/storage.ts";
import {
  getSpaceTopology,
  type SpaceRelationKind,
  type StorageSpaceTopology,
} from "../../api/storageTopology.ts";
import {
  adjudicateStorageMigration,
  createStorageSpaceRedundant,
  createStorageSpaceDisk,
  destroyStorageSpace,
  initStorageDisk,
  isCreatableMergerfsOption,
  isCreatableRedundantOption,
  isCreatableStorageOption,
  mergerfsBranchesDefect,
  mergerfsCreateBodyForPlan,
  migrateStorageSpace,
  planStorageSpaces,
  redundantCreateBodyForPlan,
  redundantSelectionDefect,
  releaseStorageSpace,
  spaceNameDefect,
  storageSpaceDestroyPlan,
  STORAGE_SPACE_GOALS,
  type CreatableMergerfsStorageOption,
  type CreatableRedundantStorageOption,
  type StorageDestroyOutcome,
  type StorageDestroyPlan,
  type StorageDiskInitOutcome,
  type StorageMigration,
  type StoragePlan,
  type StoragePlanOption,
  type StorageRedundantLayout,
  type StorageRedundantSpaceOutcome,
  type StorageSpaceOutcome,
  type StorageSpaceGoal,
} from "../../api/storageSpaces.ts";
import {
  grantRoot,
  listRootGrants,
  registerRoot,
  revokeRoot,
  type RootGrantInheritance,
} from "../../api/roots.ts";
import { confirmDialog } from "../../ui/confirm.ts";
import { notify } from "../../ui/notify.ts";
import { el } from "../../ui/dom.ts";
import {
  createPrincipalPicker,
  loadPrincipalDirectory,
  type PrincipalDirectory,
} from "../../ui/principalPicker.ts";
import { errorBox, refuseOf, type Refusal } from "../../ui/refusal.ts";
import { pageHeader } from "../../ui/pageHeader.ts";
import { skeleton } from "../../ui/skeleton.ts";
import { storageAvailabilityLabel, storageManagementLabel } from "../storageLabels.ts";
import {
  applyStoragePrototypeLayout,
  registerStoragePrototype,
} from "./storagePrototype.ts";

/** Dev-only Spaces & Disks visual prototype (naslo-ywch): the layout helper
 * recomposes this view's live nodes after render; excluded from vitest and
 * production builds. */
const storagePrototypeEnabled = import.meta.env.DEV && import.meta.env.MODE !== "test";
if (storagePrototypeEnabled) void import("../../styles/storagePrototype.css");

/** Binary size presentation for a byte count (product data formatted for
 * display; the wire value stays authoritative). */
export function formatSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  const units = ["KiB", "MiB", "GiB", "TiB", "PiB"] as const;
  let value = bytes;
  let unit: (typeof units)[number] | "B" = "B";
  for (const u of units) {
    if (value < 1024) break;
    value /= 1024;
    unit = u;
  }
  return `${value >= 100 ? Math.round(value) : value.toFixed(1)} ${unit}`;
}

/** One label/value row; the value is product data rendered verbatim. */
export function fieldRow(labelKey: CatalogKey, value: string): HTMLElement {
  const row = el("div", { class: "settings-field" });
  row.append(
    el("span", { class: "settings-fieldlabel", "data-i18n": labelKey }, t(labelKey)),
    el("span", { class: "settings-mono" }, value),
  );
  return row;
}

/** A row whose label is a raw wire field name (not a catalog key). */
export function rawRow(label: string, value: string): HTMLElement {
  const row = el("div", { class: "settings-field" });
  row.append(
    el("span", { class: "settings-fieldlabel" }, label),
    el("span", { class: "settings-mono" }, value),
  );
  return row;
}

/** Relation-kind labels: the wire tokens are the keys' final segments, so
 * the frozen vocabulary stays greppable from the wire to the catalog. */
const RELATION_LABEL_KEYS: Record<SpaceRelationKind, CatalogKey> = {
  NESTED_UNDER: "storage.topology.kind.NESTED_UNDER",
  CARRIES: "storage.topology.kind.CARRIES",
  SHARED_BACKEND_FS: "storage.topology.kind.SHARED_BACKEND_FS",
  SHARED_DISK: "storage.topology.kind.SHARED_DISK",
};

/** Goal labels for the creation face (naslo-q2qs vocabulary, shared with
 * the wizard quick-create). */
const GOAL_LABEL_KEYS: Record<StorageSpaceGoal, CatalogKey> = {
  SINGLE_DISK: "storage.goal.SINGLE_DISK",
  CAPACITY_FIRST: "storage.goal.CAPACITY_FIRST",
  SINGLE_DISK_PROTECTION: "storage.goal.SINGLE_DISK_PROTECTION",
  DUAL_DISK_PROTECTION: "storage.goal.DUAL_DISK_PROTECTION",
  EXISTING_DIRECTORY: "storage.goal.EXISTING_DIRECTORY",
};

/** One plan-option line (verbatim shape, same family as the wizard's):
 * device/capacity/fs are product facts, risk tokens are the domain's
 * frozen vocabulary, the kind token names the plan structure. */
function optionLine(o: StoragePlanOption): string {
  const parts: string[] = [];
  if (o.deviceName !== undefined) parts.push(o.deviceName);
  if (o.capacityBytes !== undefined) parts.push(formatSize(o.capacityBytes));
  if (o.fileSystem !== undefined) parts.push(o.fileSystem);
  if (o.backend !== undefined) parts.push(o.backend);
  if (o.layout !== undefined) parts.push(o.layout);
  if (o.memberMajorMinors !== undefined && o.memberMajorMinors.length > 0) {
    parts.push(t("storage.create.fullSetFigures").replace("{count}", String(o.memberMajorMinors.length)));
  }
  if (o.usableBytes !== undefined && o.usableBytes > 0) parts.push(formatSize(o.usableBytes));
  if (o.memberMajorMinors !== undefined && o.memberMajorMinors.length > 0) {
    const members = o.memberMajorMinors.map((majorMinor, i) =>
      `${o.memberNames?.[i] ?? majorMinor} (${majorMinor}${o.memberExpectedSizeBytes?.[i] !== undefined
        ? `, ${formatSize(o.memberExpectedSizeBytes[i]!)}`
        : ""})`);
    parts.push(`${t("storage.create.members")}: ${members.join(", ")}`);
  }
  if (o.risks !== undefined && o.risks.length > 0) parts.push(o.risks.join(", "));
  if (o.kind !== undefined && o.kind !== "") parts.push(o.kind);
  return parts.join(" · ");
}

/** Device ids are product data; only their testid form is sanitized
 * (wizard.ts convention). */
function safeTestId(id: string): string {
  return id.replace(/[^A-Za-z0-9_-]/g, "_");
}

/** naslo-usc6: the member-disk picker for one creatable redundant option —
 * one checkbox per plan-pinned member, NONE pre-checked (the operator's
 * explicit ticks are the submission; the default全不选 is the ruling this
 * face implements). Member facts render from the plan's pinned arrays;
 * the usable-capacity/risk figures stay the plan's full-set wording (the
 * scope note says so), and the defect line names the layout minimum
 * (mirrored from ValidateRedundantLayout) while the selection cannot form
 * the layout. `update` re-renders the defect line after any tick. */
function memberPicker(
  option: CreatableRedundantStorageOption,
  selection: Set<string>,
  onChange: () => void,
): { node: HTMLElement; update: () => void } {
  const testId = safeTestId(`layout-${option.layout}`);
  const pick = el("div", {
    class: "settings-memberpick",
    "data-testid": `storage-create-members-${testId}`,
  });
  pick.append(el("p", { class: "settings-label", "data-i18n": "storage.create.members" },
    t("storage.create.members")));
  const defectLine = el("p", {
    class: "settings-scope",
    "data-testid": `storage-create-members-defect-${testId}`,
  });
  const update = (): void => {
    const defect = redundantSelectionDefect(option.layout, selection.size, option.minimumMembers);
    if (defect === null) {
      defectLine.hidden = true;
      defectLine.textContent = "";
      return;
    }
    defectLine.hidden = false;
    defectLine.textContent = defect === "MEMBERS_BELOW_MINIMUM"
      ? t("storage.create.members.minHint")
        .replace("{layout}", option.layout)
        .replace("{min}", String(option.minimumMembers))
        .replace("{count}", String(selection.size))
      : t("storage.create.members.evenHint")
        .replace("{layout}", option.layout)
        .replace("{count}", String(selection.size));
  };
  option.memberMajorMinors.forEach((majorMinor, index) => {
    const box = el("input", {
      type: "checkbox",
      "data-testid": `storage-create-member-${testId}-${safeTestId(majorMinor)}`,
      "data-major-minor": majorMinor,
    });
    box.checked = selection.has(majorMinor);
    box.addEventListener("change", () => {
      if (box.checked) selection.add(majorMinor);
      else selection.delete(majorMinor);
      update();
      onChange();
    });
    const label = el("label", {
      class: "settings-label settings-check",
      "data-testid": `storage-create-member-row-${testId}-${safeTestId(majorMinor)}`,
    },
    `${option.memberNames?.[index] ?? majorMinor} (${majorMinor}` +
      (option.memberExpectedSizeBytes[index] !== undefined
        ? `, ${formatSize(option.memberExpectedSizeBytes[index]!)}`
        : "") + ")");
    label.append(box);
    pick.append(label);
  });
  pick.append(el("p", {
    class: "settings-scope",
    "data-testid": `storage-create-members-scope-${testId}`,
    "data-i18n": "storage.create.members.scope",
  }, t("storage.create.members.scope")));
  pick.append(defectLine);
  return { node: pick, update };
}

/** naslo-yoj9: the branch-directory input for one creatable mergerfs
 * option (the aggregate's "members" are the operator-typed EXISTING
 * directory paths, not plan-pinned disks — the plan carries none). One
 * absolute path per line, nothing pre-filled; the defect line names the
 * signed token while the typed set cannot form the aggregate (word-shape
 * defect, duplicate, or below the plan-pinned branch minimum). The
 * domain re-checks every branch (existence + directory) at execution. */
function branchPicker(
  option: CreatableMergerfsStorageOption,
  text: () => string,
  onChange: (text: string) => void,
): { node: HTMLElement; update: () => void; branchesOf: () => string[] } {
  const testId = safeTestId(`layout-${option.layout}`);
  const wrap = el("div", {
    class: "settings-memberpick",
    "data-testid": `storage-create-branches-${testId}`,
  });
  wrap.append(el("p", { class: "settings-label", "data-i18n": "storage.create.branches" },
    t("storage.create.branches")));
  const input = el("textarea", {
    "data-testid": `storage-create-branches-input-${testId}`,
    "data-i18n-placeholder": "storage.create.branches.placeholder",
    rows: "3",
    autocomplete: "off",
    spellcheck: "false",
  }) as HTMLTextAreaElement;
  input.value = text();
  const defectLine = el("p", {
    class: "settings-scope",
    "data-testid": `storage-create-branches-defect-${testId}`,
  });
  const branchesOf = (): string[] =>
    input.value.split("\n").map((line) => line.trim()).filter((line) => line !== "");
  const update = (): void => {
    const branches = branchesOf();
    const defect = mergerfsBranchesDefect(branches, option.minimumMembers);
    if (defect === null) {
      defectLine.hidden = true;
      defectLine.textContent = "";
      return;
    }
    defectLine.hidden = false;
    if (defect === "BRANCHES_BELOW_MINIMUM") {
      defectLine.textContent = t("storage.create.branches.minHint")
        .replace("{min}", String(option.minimumMembers))
        .replace("{count}", String(branches.length));
    } else {
      defectLine.textContent = `${t("storage.create.branches.invalid")} ${defect}`;
    }
  };
  input.addEventListener("input", () => {
    // The textarea is the live source between in-place updates; the map
    // (written via onChange) is what survives re-renders — same lifecycle
    // split as the name input.
    onChange(input.value);
    update();
  });
  wrap.append(input, defectLine);
  return { node: wrap, update, branchesOf };
}

/** One relation badge: kind label + the OTHER space's display name (the
 * face carries UIDs only; the name resolves from the already-loaded space
 * list, falling back to the raw UID — never a guess). */
export function relationBadge(relation: { kind: SpaceRelationKind; otherSpaceUid: string },
  nameOf: (uid: string) => string): HTMLElement {
  const label = `${t(RELATION_LABEL_KEYS[relation.kind])} ${nameOf(relation.otherSpaceUid)}`;
  return el("span", {
    class: "settings-badge",
    "data-testid": `storage-relation-badge-${relation.kind}`,
    "data-relation-kind": relation.kind,
    "data-other-space": relation.otherSpaceUid,
  }, label);
}

/** Renders the storage view into `root` (called fresh on every tab switch
 * and locale change; the caller owns the node). */
export function renderStorageView(root: HTMLElement): void {
  const prototypeEnabled = storagePrototypeEnabled;
  let prototypeOn = true;
  let selected: string | null = null;
  let spaces: StorageSpace[] = [];
  let detail: StorageSpaceDetail | null = null;
  let scan: StorageScan | null = null;
  let disks: StorageDisk[] = [];
  let disksLoading = false;
  // Space topology (naslo-d3z.6): null = not loaded yet; error keeps the
  // honest unavailable note (optional face — a 404 unwired answer is a
  // fact to render, not a reason to fabricate or to hide the section).
  let topology: StorageSpaceTopology | null = null;
  let topologyError: Refusal | null = null;
  let listError: Refusal | null = null;
  let detailError: Refusal | null = null;
  // The record of a REFUSED submit (stale If-Match, §4.3): survives the
  // re-read that brings B in — the user is entitled to see what happened
  // to their own action even when B resolved the drift. Cleared only by a
  // new submit attempt or leaving the detail view.
  let submitRefusal: Refusal | null = null;
  let disksError: Refusal | null = null;
  // Creation face (naslo-appg, storage_spaces.go plan/create-disk): the
  // wizard quick-create's sibling entry. Closed by default; its state is
  // this presenter's (the view re-renders fresh on every render()). The
  // plan/create leg has its own seq guard — it never invalidates the
  // space/disk/topology families.
  let createOpen = false;
  let createBusy = false;
  let createGoal: StorageSpaceGoal = "SINGLE_DISK";
  let createName = "";
  let createPlan: StoragePlan | null = null;
  // naslo-usc6: checked member disks per redundant option, keyed by the
  // option's index in the CURRENT plan (a new plan resets every set). The
  // ruling: nothing is pre-checked — the operator's explicit ticks are the
  // only source of the submitted member subset.
  let memberSelection = new Map<number, Set<string>>();
  // naslo-yoj9: the mergerfs branch-directory textarea text per option
  // index (same lifecycle as memberSelection — a new plan resets it; the
  // typed branches are the aggregate, nothing pre-filled).
  let branchInput = new Map<number, string>();
  // 2026-10-21 device-class adjudication: per-option advanced-admission
  // authorization and shared-ownership confirmation ticks (same lifecycle
  // as branchInput — a new plan resets them; nothing pre-ticked, the
  // operator's explicit ticks are the only source of the request flags).
  let advancedAuth = new Map<number, boolean>();
  let sharedOwnership = new Map<number, boolean>();
  let createError: Refusal | null = null;
  let createOutcome: StorageSpaceOutcome | StorageRedundantSpaceOutcome | null = null;
  let createSeq = 0;
  // Register-existing-directory verb (naslo-rmmf, GAP-02: Core
  // POST /api/v1/roots — the authoritative registration write).
  // naslo-q0k1t 存储单一入口:the standalone register panel is GONE —
  // registration rides the ONE creation entrance as the
  // EXISTING_DIRECTORY goal's form (the wizard's deployment-shaped face),
  // so the management face offers exactly one storage entrance. The write
  // observes the host directory server-side (absolute path, must exist
  // and be a directory); duplicates answer ALREADY_EXISTS verbatim.
  let registerBusy = false;
  let createPath = "";
  let registerError: Refusal | null = null;
  // Storage authorization rows (naslo-oivm.1, §6.1): lazy-loaded per
  // detail (the load button owns the fetch; the whole family is
  // admin-only, so refusals render verbatim — an unwired/unauthorized
  // answer is a fact to render, never to hide). null = not loaded yet.
  let grants: { grants: import("../../api/roots.ts").RootGrant[]; inherited: RootGrantInheritance[] } | null = null;
  let grantsLoading = false;
  let grantsError: Refusal | null = null;
  let grantError: Refusal | null = null;
  let settingGrant = false;
  let removingSubject: string | null = null;
  let grantSeq = 0;
  // naslo-0jxys uid internalization: subjects are picked by name (the
  // principal picker — ONE instance per view mount, its node re-attaches
  // across re-renders); uids stay internal values. The directory is the
  // best-effort uid→name map behind the subject columns (unresolved
  // subjects render verbatim).
  let grantSelection: string[] = [];
  let grantSubmitBtn: HTMLButtonElement | null = null;
  let pickerFetchInFlight = false;
  const grantPicker = createPrincipalPicker({ prefix: "storage-grant" });
  grantPicker.onChange(() => {
    grantSelection = grantPicker.getSelected().map((p) => p.subject);
    if (grantSubmitBtn !== null) {
      grantSubmitBtn.disabled = settingGrant || removingSubject !== null || grantSelection.length === 0;
    }
  });
  let directory: PrincipalDirectory | null = null;
  // Disk initialization face (naslo-n15i, api/storage_spaces.go
  // handleDiskInit): a multi-step advanced flow over the disks
  // observation — choose an ELIGIBLE (blank) disk, confirm the erasure
  // through the strong confirm dialog, choose GPT/MBR + file system,
  // optionally register the partition as a storage space (GPT only).
  // The server owns every gate (confirm gate, serial gate, destructive
  // four-leg gate); the client only narrows what it offers (eligible
  // disks only) and renders refusals verbatim.
  let initOpen = false;
  // 2026-10-21 device-class adjudication: the selected init target's
  // admission ticks (nothing pre-ticked; a target/device change resets
  // them — the authorization binds to the concrete target, point 10).
  let initAdvanced = false;
  let initShared = false;
  let initBusy = false;
  let initDevice = "";
  let initTable: "GPT" | "MBR" = "GPT";
  let initFs = "ext4";
  let initRegister = false;
  let initName = "";
  let initError: Refusal | null = null;
  let initOutcome: StorageDiskInitOutcome | null = null;
  let initSeq = 0;
  // Space destroy / migrate faces (naslo-gnrp, architecture §11.2 格式化、
  // 销毁存储归 Web 管理台): detail-level danger zone over the space's own
  // backend — Managed + bound spaces only (an External space has nothing
  // to destroy or migrate; the entries are ABSENT, not hidden). The
  // server owns every gate (the destructive four-leg gate on both legs,
  // the anchor CAS, migrate's write-window proof); the client narrows
  // what it offers and renders typed refusals verbatim. Both flows run
  // the destructive DOUBLE strong confirm (retype the space name, then
  // the device identity that gets erased) before any wire verb past the
  // zero-write plan read.
  let destroyOpen = false;
  let destroyBusy = false;
  let destroyPlan: StorageDestroyPlan | null = null;
  let destroyError: Refusal | null = null;
  let destroyOutcome: StorageDestroyOutcome | null = null;
  let destroySeq = 0;
  let migrateOpen = false;
  let migrateBusy = false;
  let migratePlan: StoragePlan | null = null;
  let migrateTarget = "";
  // 2026-10-21 device-class adjudication: the selected migrate target's
  // admission ticks (reset on target change — the authorization binds to
  // the concrete target, point 10).
  let migrateAdvanced = false;
  let migrateShared = false;
  let migrateFs = "ext4";
  let migrateError: Refusal | null = null;
  let migrateOutcome: StorageMigration | null = null;
  let migrateSeq = 0;
  // Release face (naslo-62zc, storage.go handleReleaseSpace): 停止管理 —
  // Managed → External (If-Match CAS) + binding row removal. NOT a
  // destructive verb: no data deletion, no erase, no unmount — so ONE
  // strong confirm (the space name), not the destructive double. The
  // server's CAS carries the version this detail view read; a stale one
  // comes back typed and the detail re-read brings the current fact in
  // (acceptBaseline precedent: refusal stays on record + observe B, never
  // a blind retry).
  let releaseOpen = false;
  let releaseBusy = false;
  let releaseError: Refusal | null = null;
  // Adjudication face (naslo-62zc, storage_migrations.go handleAdjudicate):
  // the recovery verdict for the migrate panel's UNCERTAIN /
  // COMMIT_UNCERTAIN ledger row. One strong confirm retype of the
  // MIGRATION UID (the exact row being settled — terminal rows never
  // revive). The 200 answer IS the settled row projection; a typed
  // refusal leaves the row exactly as it was.
  let adjudicateBusy = false;
  let adjudicateError: Refusal | null = null;
  let loading = false;
  let accepting = false;
  // Three independent guards: the space family (list/detail/baseline), the
  // disk family and the topology family refresh in parallel and never
  // invalidate each other.
  let seq = 0;
  let diskSeq = 0;
  let topoSeq = 0;

  /** Display name of a space UID (raw UID when the list has no row —
   * never a guess). */
  const nameOf = (uid: string): string =>
    spaces.find((s) => s.uid === uid)?.name ?? uid;

  /** Relations of one space from the loaded topology ([] when topology is
   * absent/unavailable — the row badges simply don't render then). */
  const relationsOf = (uid: string) =>
    topology?.spaces.find((e) => e.spaceUid === uid)?.relations ?? [];

  /** The checked set for one option of the current plan (empty = the
   * default nothing-checked state; the Set is stored so ticks survive the
   * in-place re-renders this panel does). */
  const selectionFor = (optionIndex: number): Set<string> => {
    let sel = memberSelection.get(optionIndex);
    if (sel === undefined) {
      sel = new Set<string>();
      memberSelection.set(optionIndex, sel);
    }
    return sel;
  };

  /** The typed branch text for one option of the current plan ("" = the
   * not-yet-typed state). */
  const branchTextFor = (optionIndex: number): string =>
    branchInput.get(optionIndex) ?? "";

  /** The typed branch lines for one option (trimmed, empty lines dropped) —
   * the freshest parse the verb and the defect line share. */
  const branchLinesOf = (optionIndex: number): string[] =>
    branchTextFor(optionIndex).split("\n")
      .map((line) => line.trim())
      .filter((line) => line !== "");

  function render(): void {
    root.replaceChildren();
    if (selected !== null) renderDetail();
    else renderList();
    if (prototypeEnabled) {
      applyStoragePrototypeLayout(root, prototypeOn, (next) => {
        prototypeOn = next;
        render();
      });
    }
  }

  /* --- spaces list ------------------------------------------------------ */
  function renderList(): void {
    const reload = el(
      "button",
      { type: "button", class: "settings-action", "data-testid": "storage-spaces-reload" },
      t("storage.spaces.reload"),
    );
    reload.setAttribute("data-i18n", "storage.spaces.reload");
    reload.addEventListener("click", () => void loadSpaces());
    // The creation entry (naslo-appg): creation no longer dies with the
    // wizard — this toggle opens the goal → plan → create panel below.
    const createToggle = el(
      "button",
      { type: "button", class: "settings-action settings-action-primary",
        "data-testid": "storage-spaces-create" },
      t("storage.create.open"),
    );
    createToggle.setAttribute("data-i18n", "storage.create.open");
    createToggle.addEventListener("click", () => {
      createOpen = !createOpen;
      render();
    });
    // naslo-q0k1t 存储单一入口:ONE storage entrance — the creation
    // toggle owns both fill methods; EXISTING_DIRECTORY renders the
    // registration form inside the same panel (the standalone register
    // button/panel is gone).
    root.append(pageHeader("storage.spaces.title", { actions: [reload, createToggle] }));

    if (listError !== null) root.append(errorBox("storage-spaces-error", listError));

    // First load renders a skeleton — the empty word stays an observation.
    if (loading && spaces.length === 0 && listError === null) {
      root.append(skeleton("storage-spaces-loading", { rows: 3 }));
      return;
    }

    const table = el("table", {
      class: "settings-table",
      "data-testid": "storage-spaces-list",
      "data-mobile-cards": "true",
    });
    const thead = el("thead");
    const headRow = el("tr");
    const colKeys: CatalogKey[] = ["storage.spaces.col.name", "storage.spaces.col.management",
      "storage.spaces.col.availability"];
    for (const key of colKeys) {
      headRow.append(el("th", { "data-i18n": key }, t(key)));
    }
    thead.append(headRow);
    table.append(thead);
    const tbody = el("tbody");
    for (const space of spaces) {
      const row = el("tr", {
        class: "settings-row",
        "data-testid": "storage-space-row",
        "data-space-uid": space.uid,
      });
      const nameCell = el("td", {
        class: "settings-name",
        "data-label": t("storage.spaces.col.name"),
      }, el("span", { class: "settings-space-name" }, space.name));
      if (space.drift) {
        nameCell.append(" ", el("span", { class: "settings-badge settings-badge-drift",
          "data-testid": `storage-drift-badge-${space.uid}`,
          "data-i18n": "storage.spaces.driftBadge" }, t("storage.spaces.driftBadge")));
      }
      // Relation badges (naslo-d3z.6): nested/shared facts on the row,
      // one badge per relation (kind label + other space's name).
      const relations = relationsOf(space.uid);
      if (relations.length > 0) {
        const badgeWrap = el("span", {
          "data-testid": `storage-space-relations-${space.uid}`,
        });
        for (const relation of relations) badgeWrap.append(" ", relationBadge(relation, nameOf));
        nameCell.append(badgeWrap);
      }
      const managementLabel = storageManagementLabel(space.management);
      const availabilityLabel = storageAvailabilityLabel(space.availability);
      row.append(
        nameCell,
        el("td", {
          class: "settings-space-management",
          "data-label": t("storage.spaces.col.management"),
          "data-management": space.management,
          "aria-label": `${t("storage.spaces.col.management")}: ${managementLabel}`,
        }, el("span", { class: "settings-space-chip" }, managementLabel)),
        el("td", {
          class: "settings-space-availability",
          "data-label": t("storage.spaces.col.availability"),
          "data-availability": space.availability,
          "aria-label": `${t("storage.spaces.col.availability")}: ${availabilityLabel}`,
        }, el("span", { class: "settings-space-chip" }, availabilityLabel)),
      );
      row.addEventListener("click", () => {
        selected = space.uid;
        detail = null;
        detailError = null;
        submitRefusal = null;
        grants = null;
        grantsError = null;
        grantError = null;
        resetDangerZone();
        render();
        // naslo-g30og: “who can access” rides WITH the detail open — the
        // authorization list is the review the detail exists for, not a
        // second click behind a Load button.
        void loadDetail(selected);
        void loadGrants(selected);
      });
      tbody.append(row);
    }
    table.append(tbody);
    root.append(table);
    if (spaces.length === 0 && listError === null && !loading) {
      root.append(el("p", { class: "settings-empty", "data-testid": "storage-spaces-empty" },
        t("storage.spaces.empty")));
    }

    renderCreatePanel();
    renderTopology();
    renderDisks();
    renderInit();
  }

  /* --- register an existing directory (naslo-rmmf, Core /api/v1/roots) --- */
  /** The registration panel: name + host path over POST /api/v1/roots.
   * The server observes the directory before writing (absolute, exists,
   * is a directory) and refuses duplicates with ALREADY_EXISTS — both
   * render verbatim. On success the space list re-reads (写后必观察: the
   * answer is the registered root, the list is the fact that it is
   * addressable). */


  async function submitRegister(name: string, path: string): Promise<void> {
    if (registerBusy || name === "" || path === "") return;
    registerBusy = true;
    registerError = null;
    render();
    try {
      const root = await registerRoot({ name, path });
      registerBusy = false;
      createName = "";
      createPath = "";
      createOpen = false;
      notify(t("storage.register.done").replace("{name}", root.name));
      // 写后必观察: the registered root is the answer; the list re-read is
      // what proves it is addressable.
      await loadSpaces();
    } catch (e) {
      registerBusy = false;
      // NOT_FOUND (the directory does not resolve on this host) /
      // SCHEMA_INVALID (relative path, not a directory) / ALREADY_EXISTS
      // (same path or same directory identity) — typed, verbatim, in place.
      registerError = refuseOf(e);
      render();
    }
  }

  /* --- create storage space (naslo-appg, storage_spaces.go) --------------- */
  /** The management face's creation panel: goal → plan → create, over the
   * same three endpoints the wizard quick-create drives. Lazy: nothing
   * loads until the panel is opened and plan is clicked (unacted
   * refusals never render on mount — the wizard's discipline). */
  function renderCreatePanel(): void {
    if (!createOpen) return;
    const section = el("div", {
      class: "settings-subsection",
      "data-testid": "storage-spaces-create-panel",
    });
    section.append(el("h3", { "data-i18n": "storage.create.title" }, t("storage.create.title")));

    const close = el("button", { type: "button", class: "settings-action",
      "data-testid": "storage-create-close", "data-i18n": "storage.create.close" },
    t("storage.create.close"));
    close.addEventListener("click", () => {
      createOpen = false;
      render();
    });
    section.append(close);

    if (createError !== null) section.append(errorBox("storage-create-error", createError));
    if (createOutcome !== null) {
      const line = el("p", { class: "settings-scan", "data-testid": "storage-create-outcome" });
      line.append(
        el("span", { "data-i18n": "storage.create.created.prefix" }, t("storage.create.created.prefix")),
        el("span", { class: "settings-sep" }, " "),
        // The mount state rides verbatim (init-outcome convention): fstab
        // chains settle PENDING/APPLIED while zfs pool spaces project
        // MOUNTED from the pool record — the word names which chain owns
        // the mount, never mapped to friendlier copy.
        el("span", { class: "settings-mono" },
          `${createOutcome.name} (${createOutcome.mountPoint}, ${createOutcome.mountState})`),
      );
      section.append(line);
    }

    const form = el("div", { class: "settings-form" });
    const goalSel = el("select", { "data-testid": "storage-create-goal" }) as HTMLSelectElement;
    for (const goal of STORAGE_SPACE_GOALS) {
      const opt = el("option", { value: goal }, t(GOAL_LABEL_KEYS[goal]));
      if (goal === createGoal) opt.selected = true;
      goalSel.append(opt);
    }
    goalSel.addEventListener("change", () => {
      createGoal = goalSel.value as StorageSpaceGoal;
      // A new goal is a new candidate list: the plan (and its per-option
      // state) dies with the old one; the branch swap re-renders the
      // panel's shape (naslo-q0k1t 存储单一入口: EXISTING_DIRECTORY swaps
      // the plan leg for the registration form).
      createPlan = null;
      createError = null;
      render();
    });
    const nameInput = el("input", { type: "text", "data-testid": "storage-create-name",
      "data-i18n-placeholder": "storage.create.name.placeholder",
      autocomplete: "off", spellcheck: "false" }) as HTMLInputElement;
    nameInput.value = createName;
    form.append(goalSel, nameInput);
    section.append(form);

    // The mount point the create call will carry is DISPLAYED, never a
    // hidden derivation (wizard quick-create convention). Typing updates
    // the derived bits IN PLACE — a full re-render per keystroke would
    // drop the input's focus. naslo-ar8u: a name that fails the shared
    // word shape (spaceNameDefect) derives NOTHING — the preview hides
    // and an honest in-place defect line names the signed token; the
    // traversal-shaped mount point is never rendered.
    // The shared name input's listener attaches HERE (before the goal
    // branch's early return — naslo-q0k1t: the registration branch must
    // not skip it, or the shared name never reaches createName).
    nameInput.addEventListener("input", () => {
      createName = nameInput.value.trim();
      // naslo-ar8u: an unsafe name derives nothing on screen either — the
      // preview text is cleared WITH the line hidden, never left showing
      // a traversal path.
      const unsafe = spaceNameDefect(createName) !== null;
      mountPath.textContent = createName === "" || unsafe ? "" : ` /srv/spaces/${createName}`;
      mount.hidden = createName === "" || unsafe || createGoal === "EXISTING_DIRECTORY";
      updateNameDefect();
      for (const refresh of createRefreshers) refresh();
    });

    const nameDefect = el("p", {
      class: "settings-scope",
      "data-testid": "storage-create-name-defect",
    });
    nameDefect.hidden = true;
    const updateNameDefect = (): void => {
      const defect = spaceNameDefect(createName);
      if (createName === "" || defect === null) {
        // An empty name is the not-yet-typed state (button disabled, no
        // error); only a TYPED unsafe name is an honest refusal to show.
        nameDefect.hidden = true;
        nameDefect.replaceChildren();
        return;
      }
      nameDefect.hidden = false;
      nameDefect.replaceChildren(
        el("span", { "data-i18n": "storage.create.name.invalid" },
          t("storage.create.name.invalid")),
        el("span", { class: "settings-mono" }, ` ${defect}`),
      );
    };
    const mount = el("p", { class: "settings-scope", "data-testid": "storage-create-mount" });
    mount.append(
      el("span", { "data-i18n": "storage.create.mount.prefix" }, t("storage.create.mount.prefix")),
      el("span", { class: "settings-sep" }, " "),
    );
    const mountPath = el("span", { class: "settings-mono" }, ` /srv/spaces/${createName}`);
    mount.append(mountPath);
    mount.hidden = createName === "" || spaceNameDefect(createName) !== null ||
      createGoal === "EXISTING_DIRECTORY";
    section.append(mount);
    section.append(nameDefect);
    const createRefreshers: Array<() => void> = [];

    // naslo-q0k1t 存储单一入口: EXISTING_DIRECTORY rides the registration
    // form inside this ONE panel — no plan leg (the plan face for this
    // goal honestly signs GOAL_NO_DIRECTORY_IMPORT; the authoritative
    // write is the Core root registry, POST /api/v1/roots). The shared
    // name input keeps the word-shape defect line; the path input and the
    // register verb are this goal's own fields.
    if (createGoal === "EXISTING_DIRECTORY") {
      section.append(el("p", { class: "settings-scope",
        "data-i18n": "storage.register.scope" }, t("storage.register.scope")));
      const pathInput = el("input", { type: "text", class: "settings-input",
        "data-testid": "storage-create-path", value: createPath,
        placeholder: t("storage.register.path.placeholder"), autocomplete: "off" });
      pathInput.setAttribute("aria-label", t("storage.register.path"));
      const registerBtn = el("button", { type: "button",
        class: "settings-action settings-action-primary",
        "data-testid": "storage-create-register" },
      registerBusy ? t("storage.register.submitting") : t("storage.register.submit"));
      const refreshRegister = (): void => {
        registerBtn.disabled = registerBusy || createName === "" ||
          createPath.trim() === "" || spaceNameDefect(createName) !== null;
      };
      pathInput.addEventListener("input", () => {
        createPath = pathInput.value;
        registerError = null;
        refreshRegister();
      });
      createRefreshers.push(refreshRegister);
      refreshRegister();
      registerBtn.addEventListener("click", () =>
        void submitRegister(createName, createPath.trim()));
      section.append(pathInput, registerBtn);
      if (registerError !== null) {
        section.append(errorBox("storage-register-error", registerError));
      }
      root.append(section);
      return;
    }

    const planBtn = el("button", { type: "button", class: "settings-action",
      "data-testid": "storage-create-plan" },
    createBusy ? t("storage.create.working") : t("storage.create.plan"));
    planBtn.setAttribute("data-i18n", createBusy ? "storage.create.working" : "storage.create.plan");
    planBtn.disabled = createBusy;
    planBtn.addEventListener("click", () => void loadCreatePlan());
    section.append(planBtn);

    // Every create verb's disabled state derives from busy + name + (for
    // redundant options) the checked member set; the closures re-derive it
    // in place on name typing and checkbox ticks.
    if (createPlan !== null) {
      if (createPlan.unsupportedReason !== undefined) {
        // Goal refusals remain signed by the domain and render verbatim
        // (2026-10-21 device-class adjudication: classification is not a
        // refusal — the signed GOAL_PHYSICAL_QUALIFICATION_UNPROVEN token
        // no longer exists; advanced/shared targets are offered with the
        // authorization ticks below).
        const note = el("p", { class: "settings-scope", "data-testid": "storage-create-unsupported" });
        note.append(
          el("span", { "data-i18n": "storage.create.unsupported.prefix" },
            t("storage.create.unsupported.prefix")),
          el("span", { class: "settings-mono" }, ` ${createPlan.unsupportedReason}`),
        );
        section.append(note);
      } else if (createPlan.options.length === 0) {
        section.append(el("p", { class: "settings-empty", "data-testid": "storage-create-empty" },
          t("storage.create.empty")));
      } else {
        const table = el("table", { class: "settings-table", "data-testid": "storage-create-options" });
        const tbody = el("tbody");
        let nonCreatable = false;
        for (const [optionIndex, option] of createPlan.options.entries()) {
          const row = el("tr", { class: "settings-row", "data-testid": "storage-create-option" });
          row.append(el("td", { class: "settings-mono" }, optionLine(option)));
          const redundant = isCreatableRedundantOption(option);
          // naslo-yoj9: the mergerfs aggregate's "members" are the typed
          // branch directories (the plan pins no disks for it).
          const aggregate = isCreatableMergerfsOption(option);
          if (isCreatableStorageOption(option)) {
            // Advanced-admission authorization ticks (2026-10-21 device-
            // class adjudication points 5/8): derived from the option's
            // classification risks; the mergerfs aggregate consumes neither
            // (its members are directories, no disks). State is per option
            // index; a new plan resets it.
            const needsAdvanced = !aggregate
              && option.risks?.includes("ADVANCED_STORAGE_DEVICE") === true;
            const needsShared = !aggregate
              && option.risks?.includes("SHARED_DEVICE_ACCESS") === true;
            if (needsAdvanced || needsShared) {
              const auth = el("div", { class: "settings-scope",
                "data-testid": `storage-create-auth-${safeTestId(redundant ? option.layout : option.deviceMajorMinor ?? String(optionIndex))}` });
              if (needsAdvanced) {
                const cb = el("input", { type: "checkbox",
                  "data-testid": "storage-create-advanced-auth" }) as HTMLInputElement;
                cb.checked = advancedAuth.get(optionIndex) === true;
                cb.addEventListener("change", () => {
                  advancedAuth.set(optionIndex, cb.checked);
                  if (!cb.checked) sharedOwnership.set(optionIndex, false);
                  for (const refresh of createRefreshers) refresh();
                });
                auth.append(cb,
                  el("span", { "data-i18n": "storage.create.advancedAuth" }, t("storage.create.advancedAuth")));
              }
              if (needsShared) {
                const cb = el("input", { type: "checkbox",
                  "data-testid": "storage-create-shared-ownership" }) as HTMLInputElement;
                cb.checked = sharedOwnership.get(optionIndex) === true;
                cb.addEventListener("change", () => {
                  sharedOwnership.set(optionIndex, cb.checked);
                  for (const refresh of createRefreshers) refresh();
                });
                auth.append(cb,
                  el("span", { "data-i18n": "storage.create.sharedOwnership" }, t("storage.create.sharedOwnership")));
              }
              row.append(el("td", { class: "settings-scope" }, auth));
            }
            const actionKey = redundant || aggregate
              ? `layout-${option.layout}`
              : option.deviceMajorMinor ?? option.deviceName ?? "";
            const action = el("button", { type: "button", class: "settings-action settings-action-primary",
              "data-testid": `storage-create-go-${safeTestId(actionKey)}`,
              "data-device-minor": option.deviceMajorMinor ?? "",
              "data-option-kind": option.kind,
              ...(redundant || aggregate ? { "data-option-layout": option.layout } : {}) },
            t("storage.create.go"));
            action.setAttribute("data-i18n", "storage.create.go");
            // naslo-usc6: the checked subset rides the option's index in
            // the current plan; null for per-disk options (no selection).
            const selection: Set<string> | null = redundant ? selectionFor(optionIndex) : null;
            const selectionLayout: StorageRedundantLayout | null = redundant
              ? option.layout
              : null;
            // The pinned majors as a plain array (guaranteed present for a
            // creatable redundant option; unused for per-disk ones).
            const pinnedMajors = option.memberMajorMinors ?? [];
            if (redundant) {
              // The member checklist renders BELOW the option row: one
              // checkbox per plan-pinned member, none pre-checked.
              // (selectionFor returns the same stored set `selection` holds;
              // the second call only recovers the non-null type.)
              const pick = memberPicker(option, selectionFor(optionIndex), () => {
                for (const refresh of createRefreshers) refresh();
              });
              const pickCell = el("td", { colspan: "2" });
              pickCell.append(pick.node);
              const pickRow = el("tr", { class: "settings-row",
                "data-testid": "storage-create-option-members" });
              pickRow.append(pickCell);
              tbody.append(row);
              tbody.append(pickRow);
              pick.update();
            } else if (aggregate) {
              // The branch-directory textarea renders BELOW the option row:
              // one absolute existing-directory path per line, nothing
              // pre-filled (the operator's typed branches are the aggregate).
              const pick = branchPicker(option,
                () => branchTextFor(optionIndex), (text) => {
                  branchInput.set(optionIndex, text);
                  for (const refresh of createRefreshers) refresh();
                });
              const pickCell = el("td", { colspan: "2" });
              pickCell.append(pick.node);
              const pickRow = el("tr", { class: "settings-row",
                "data-testid": "storage-create-option-branches" });
              pickRow.append(pickCell);
              tbody.append(row);
              tbody.append(pickRow);
              pick.update();
            } else {
              tbody.append(row);
            }
            action.addEventListener("click", () => {
              if (aggregate) {
                void createFromMergerfsOption(option, branchLinesOf(optionIndex));
                return;
              }
              void createFromOption(
                option,
                optionIndex,
                selection === null
                  ? undefined
                  : pinnedMajors.filter((majorMinor) => selection.has(majorMinor)),
              );
            });
            const actionCell = el("td");
            actionCell.append(action);
            row.append(actionCell);
            createRefreshers.push(() => {
              const defect = selection !== null && selectionLayout !== null
                ? redundantSelectionDefect(selectionLayout, selection.size, option.minimumMembers)
                : null;
              // naslo-yoj9: the mergerfs verb waits for a submittable
              // branch set exactly like the member verb waits for ticks.
              const branchDefect = aggregate
                ? mergerfsBranchesDefect(branchLinesOf(optionIndex), option.minimumMembers)
                : null;
              // naslo-ar8u: an unsafe name locks the create verb exactly
              // like an empty one — nothing may be submitted that this
              // module would have to refuse at derivation time.
              const authDefect = (needsAdvanced && advancedAuth.get(optionIndex) !== true)
                || (needsShared && sharedOwnership.get(optionIndex) !== true);
              action.disabled = createBusy || createName === "" ||
                defect !== null || branchDefect !== null || spaceNameDefect(createName) !== null
                || authDefect;
            });
            for (const refresh of createRefreshers) refresh();
          } else {
            // This plan kind has no matching create effect in this build;
            // its available facts render verbatim without inventing a verb.
            nonCreatable = true;
            row.append(el("td", { class: "settings-scope" }, t("storage.create.nocreate")));
            tbody.append(row);
          }
        }
        table.append(tbody);
        section.append(table);
        if (nonCreatable) {
          section.append(el("p", { class: "settings-scope", "data-testid": "storage-create-nocreate",
            "data-i18n": "storage.create.nocreate" }, t("storage.create.nocreate")));
        }
      }
    }
    root.append(section);
  }

  async function loadCreatePlan(): Promise<void> {
    const mine = ++createSeq;
    createBusy = true;
    createError = null;
    createOutcome = null;
    render();
    try {
      const plan = await planStorageSpaces({ goal: createGoal });
      if (mine !== createSeq) return;
      createPlan = plan;
      // A new plan is a new candidate list: every checked set dies with
      // the old one (default全不选 again — nothing rides over).
      memberSelection = new Map();
      branchInput = new Map(); // typed branches die with the plan too
      advancedAuth = new Map(); // admission ticks die with the plan too
      sharedOwnership = new Map();
    } catch (e) {
      if (mine !== createSeq) return;
      createError = refuseOf(e);
    } finally {
      if (mine === createSeq) {
        createBusy = false;
        render();
      }
    }
  }

  async function createFromOption(
    option: StoragePlanOption,
    optionIndex: number,
    selectedMajorMinors?: string[],
  ): Promise<void> {
    const name = createName;
    // naslo-ar8u: an unsafe name never reaches a request body — the verb
    // is already disabled; this guard is the second lock (fail closed).
    if (createBusy || name === "" || spaceNameDefect(name) !== null) return;
    const redundant = isCreatableRedundantOption(option);
    // The admission requirements re-derive from the option's own risks
    // (defense beyond the disabled verb): an advanced/shared option whose
    // ticks are absent never reaches a wire call.
    const needsAdvanced = option.risks?.includes("ADVANCED_STORAGE_DEVICE") === true;
    const needsShared = option.risks?.includes("SHARED_DEVICE_ACCESS") === true;
    if (needsAdvanced && advancedAuth.get(optionIndex) !== true) return;
    if (needsShared && sharedOwnership.get(optionIndex) !== true) return;
    if (redundant) {
      // naslo-usc6: the submitted members are exactly the checked subset —
      // never a default, never a fabricated identity. A selection that is
      // empty or reaches outside the plan's pinned members is refused here
      // instead of being silently widened (fail closed, no guess).
      if (selectedMajorMinors === undefined || selectedMajorMinors.length === 0) return;
      for (const majorMinor of selectedMajorMinors) {
        if (!option.memberMajorMinors.includes(majorMinor)) return;
      }
    }
    const mine = ++createSeq;
    createBusy = true;
    createError = null;
    render();
    try {
      if (redundant) {
        const selected = selectedMajorMinors ?? [];
        const members = selected.map((majorMinor) => {
          const i = option.memberMajorMinors.indexOf(majorMinor);
          return `${option.memberNames?.[i] ?? majorMinor} (${majorMinor}, ${formatSize(option.memberExpectedSizeBytes[i]!)})`;
        }).join(", ");
        const message = t("storage.create.redundantConfirm")
          .replace("{layout}", option.layout)
          .replace("{members}", members);
        const confirmed = await confirmDialog({
          tier: "strong",
          titleKey: "confirm.strong.title",
          message,
          resourceName: name,
        });
        if (mine !== createSeq || createName !== name || !confirmed) return;
        createPlan = null; // require a new plan after any refusal/uncertain result
        memberSelection = new Map(); // the checked set dies with the plan
        render();
      } else {
        const device = `${option.deviceName ?? option.deviceMajorMinor} (${option.deviceMajorMinor})`;
        const message = t("storage.create.diskConfirm")
          .replace("{device}", device)
          .replace("{filesystem}", option.fileSystem ?? "");
        const confirmed = await confirmDialog({
          tier: "strong",
          titleKey: "confirm.strong.title",
          message,
          resourceName: name,
        });
        if (mine !== createSeq || createName !== name || !confirmed) return;
        createPlan = null; // require a fresh identity observation before another format attempt
        render();
      }
      const outcome = redundant
        ? await createStorageSpaceRedundant({
          ...redundantCreateBodyForPlan(option, name, selectedMajorMinors),
          ...(needsAdvanced ? { advancedStorage: true } : {}),
          ...(needsShared ? { sharedOwnershipConfirmed: true } : {}),
        })
        : await createStorageSpaceDisk({
          name,
          deviceMajorMinor: option.deviceMajorMinor ?? "",
          deviceRef: option.deviceRef ?? "",
          mountPoint: `/srv/spaces/${name}`,
          fsType: option.fileSystem ?? "",
          expectedSizeBytes: option.expectedSizeBytes ?? 0,
          ...(option.expectedWwn !== undefined && option.expectedWwn !== ""
            ? { expectedWwn: option.expectedWwn }
            : {}),
          ...(option.expectedSerial !== undefined && option.expectedSerial !== ""
            ? { expectedSerial: option.expectedSerial }
            : {}),
          ...(needsAdvanced ? { advancedStorage: true } : {}),
          ...(needsShared ? { sharedOwnershipConfirmed: true } : {}),
        });
      if (mine !== createSeq) return;
      // 写后必观察: the outcome is the ledger's re-read row; the list
      // reloads so the new space row comes from the server, not from
      // this call's claim.
      createOutcome = outcome;
      createPlan = null;
      await Promise.all([loadSpaces(), ...(redundant ? [loadDisks()] : [])]);
    } catch (e) {
      if (mine !== createSeq) return;
      createError = refuseOf(e);
    } finally {
      if (mine === createSeq) {
        createBusy = false;
        render();
      }
    }
  }

  /** naslo-yoj9: the mergerfs create flow — the aggregate's branches (no
   * member disks, no format). The typed branch set carries the same
   * fail-closed guards as the member flow (name, busy, word shape,
   * minimum) before any wire verb; the strong confirm names the branch
   * directories, not member disks. */
  async function createFromMergerfsOption(
    option: StoragePlanOption,
    branches: ReadonlyArray<string>,
  ): Promise<void> {
    const name = createName;
    if (createBusy || name === "" || spaceNameDefect(name) !== null) return;
    if (!isCreatableMergerfsOption(option)) return;
    if (mergerfsBranchesDefect(branches, option.minimumMembers) !== null) return;
    const mine = ++createSeq;
    createBusy = true;
    createError = null;
    render();
    try {
      const message = t("storage.create.mergerfsConfirm")
        .replace("{layout}", option.layout)
        .replace("{branches}", branches.join(", "));
      const confirmed = await confirmDialog({
        tier: "strong",
        titleKey: "confirm.strong.title",
        message,
        resourceName: name,
      });
      if (mine !== createSeq || createName !== name || !confirmed) return;
      createPlan = null; // require a new plan after any refusal/uncertain result
      branchInput = new Map(); // the typed branches die with the plan
      render();
      const outcome = await createStorageSpaceRedundant(
        mergerfsCreateBodyForPlan(option, name, branches),
      );
      if (mine !== createSeq) return;
      createOutcome = outcome;
      createPlan = null;
      await loadSpaces();
    } catch (e) {
      if (mine !== createSeq) return;
      createError = refuseOf(e);
    } finally {
      if (mine === createSeq) {
        createBusy = false;
        render();
      }
    }
  }

  /* --- topology (naslo-d3z.6) -------------------------------------------- */
  /** The topology subsection: deduplicated capacity aggregate (each
   * backend filesystem counted ONCE) + the destructive-operation warning
   * for related spaces. Unavailable face renders as an honest note — the
   * aggregate numbers only ever come from the server's deduped projection,
   * never from a client-side re-sum (one truth, §3.1 容量不重复累加). */
  function renderTopology(): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "storage-topology" });
    section.append(el("h3", { "data-i18n": "storage.topology.title" }, t("storage.topology.title")));
    if (topologyError !== null) {
      const fold = el("details", {
        class: "settings-advanced settings-topology-error",
        "data-testid": "storage-topology-error-fold",
      });
      const summary = el("summary", {});
      summary.append(el("span", {
        "data-testid": "storage-topology-unavailable",
        "data-i18n": "storage.topology.unavailable",
      }, t("storage.topology.unavailable")));
      fold.append(summary, errorBox("storage-topology-error", topologyError));
      section.append(fold);
      root.append(section);
      return;
    }
    if (topology === null) return; // still loading — nothing invented
    const agg = topology.aggregate;
    const summary = el("div", { class: "settings-scan", "data-testid": "storage-topology-summary" });
    summary.append(
      el("span", { "data-i18n": "storage.topology.fscount" }, t("storage.topology.fscount")),
      el("span", { class: "settings-sep" }, ": "),
      el("span", { class: "settings-mono", "data-testid": "storage-topology-fscount" }, String(agg.backendFsCount)),
      el("span", { class: "settings-sep" }, " · "),
      el("span", { "data-i18n": "storage.topology.total" }, t("storage.topology.total")),
      el("span", { class: "settings-sep" }, ": "),
      el("span", { class: "settings-mono", "data-testid": "storage-topology-total" }, formatSize(agg.totalBytes)),
      el("span", { class: "settings-sep" }, " · "),
      el("span", { "data-i18n": "storage.topology.unobserved" }, t("storage.topology.unobserved")),
      el("span", { class: "settings-sep" }, ": "),
      el("span", { class: "settings-mono", "data-testid": "storage-topology-unobserved" }, String(agg.unobservedFs)),
      el("span", { class: "settings-sep" }, " · "),
      el("span", { "data-i18n": "storage.topology.unbound" }, t("storage.topology.unbound")),
      el("span", { class: "settings-sep" }, ": "),
      el("span", { class: "settings-mono", "data-testid": "storage-topology-unbound" }, String(agg.unboundSpaces)),
    );
    section.append(summary);
    // One line per backend-filesystem group: members listed together with
    // the group's ONE capacity — the dedup is visible, not implied.
    for (const group of agg.groups) {
      const line = el("div", { class: "settings-scan", "data-testid": "storage-topology-group" });
      line.append(
        el("span", { class: "settings-mono" }, group.fsUuid),
        el("span", { class: "settings-sep" }, ": "),
        el("span", { class: "settings-mono" }, (group.spaceUids ?? []).map(nameOf).join(", ")),
        el("span", { class: "settings-sep" }, " · "),
        el("span", { "data-i18n": "storage.topology.countedOnce" }, t("storage.topology.countedOnce")),
        el("span", { class: "settings-sep" }, " · "),
        group.observed
          ? el("span", { class: "settings-mono", "data-testid": "storage-topology-group-bytes" }, formatSize(group.bytesTotal))
          : el("span", { "data-i18n": "storage.topology.groupUnobserved", "data-testid": "storage-topology-group-unobserved" },
            t("storage.topology.groupUnobserved")),
      );
      section.append(line);
    }
    // Destructive-operation warning: every space carrying relations gets a
    // line naming the related spaces (format/destroy/remove blast radius).
    const related = topology.spaces.filter((e) => e.relations.length > 0);
    if (related.length > 0) {
      const warn = el("div", { class: "settings-error settings-warning", role: "alert", "data-testid": "storage-topology-warning" });
      warn.append(el("div", { "data-i18n": "storage.topology.warning" }, t("storage.topology.warning")));
      for (const entry of related) {
        const line = el("div", { "data-testid": "storage-topology-warning-line" });
        line.append(el("span", { class: "settings-mono" }, nameOf(entry.spaceUid)));
        for (const relation of entry.relations) line.append(" ", relationBadge(relation, nameOf));
        warn.append(line);
      }
      section.append(warn);
    }
    root.append(section);
  }

  /* --- disks ------------------------------------------------------------ */
  function renderDisks(): void {
    const section = el("div", { class: "settings-subsection" });
    const reload = el("button", { type: "button", class: "settings-action",
      "data-testid": "storage-disks-reload", "data-i18n": "storage.disks.reload" },
    t("storage.disks.reload"));
    reload.addEventListener("click", () => void loadDisks());
    section.append(pageHeader("storage.disks.title", { actions: [reload] }));

    if (disksError !== null) {
      section.append(errorBox("storage-disks-error", disksError));
    } else if (scan !== null) {
      const banner = el("div", { class: "settings-scan", "data-testid": "storage-scan-banner" });
      const coverageKey = scanCoverageKey(scan.coverage);
      banner.append(
        el("span", { "data-i18n": "storage.disks.scan.coverage" }, t("storage.disks.scan.coverage")),
        el("span", { class: "settings-sep" }, ": "),
        el("span", {
          class: "settings-badge settings-scan-state",
          "data-testid": "storage-scan-coverage",
          "data-coverage": scan.coverage,
          "data-i18n": coverageKey,
        }, t(coverageKey)),
        el("span", { class: "settings-sep" }, " · "),
        el("span", { class: "settings-badge", "data-testid": "storage-scan-fresh" },
          scan.fresh ? t("storage.disks.scan.fresh") : t("storage.disks.scan.stale")),
      );
      const sourceErrs = scan.sourceErrs ?? [];
      const fold = el("details", {
        class: "settings-advanced storage-scan-errs-fold",
        "data-testid": "storage-scan-errs-fold",
      });
      fold.append(el("summary", {}, sourceErrs.length > 0
        ? t("storage.disks.scan.errs").replace("{n}", String(sourceErrs.length))
        : t("storage.disks.scan.details")));
      const raw = el("div", { class: "settings-scan-details" });
      raw.append(
        rawRow("coverage", scan.coverage),
        rawRow("scanId", scan.scanId),
        rawRow("bootId", scan.bootId),
        rawRow("startedAt", scan.startedAt),
        rawRow("collectedAt", scan.collectedAt),
        rawRow("committedAt", scan.committedAt),
      );
      fold.append(raw);
      if (sourceErrs.length > 0) {
        const errs = el("ul", { class: "settings-scanerrs", "data-testid": "storage-scan-errs" });
        for (const e of sourceErrs) errs.append(el("li", { class: "settings-mono" }, e));
        fold.append(errs);
      }
      banner.append(fold);
      section.append(banner);
    }

    if (scan !== null && disks.length > 0) {
      const table = el("table", {
        class: "settings-table",
        "data-testid": "storage-disks-list",
        "data-mobile-cards": "true",
      });
      const thead = el("thead");
      const headRow = el("tr");
      const colKeys: CatalogKey[] = ["storage.disks.col.device", "storage.disks.col.size",
        "storage.disks.col.status", "storage.disks.col.details"];
      for (const key of colKeys) headRow.append(el("th", { "data-i18n": key }, t(key)));
      thead.append(headRow);
      table.append(thead);
      const tbody = el("tbody");
      const wholeDisks = disks.filter((disk) => disk.deviceType === "disk");
      const otherDevices = disks.filter((disk) => disk.deviceType !== "disk");
      for (const [group, labelKey] of [
        [wholeDisks, "storage.disks.group.whole"],
        [otherDevices, "storage.disks.group.other"],
      ] as const) {
        if (group.length === 0) continue;
        const groupRow = el("tr", { class: "settings-group-row" });
        groupRow.append(el("th", { colspan: "4", "data-i18n": labelKey }, t(labelKey)));
        tbody.append(groupRow);
        for (const disk of group) {
          const statusKey = diskStatusKey(disk.judgement);
          const detailFold = el("details", {
            class: "settings-advanced settings-device-details",
            "data-testid": `storage-disk-details-${disk.majorMinor.replaceAll(":", "_")}`,
          });
          detailFold.append(el("summary", { "data-i18n": "storage.disks.details" }, t("storage.disks.details")));
          const detailBody = el("div", { class: "settings-device-details-body" });
          detailBody.append(
            rawRow("deviceType", disk.deviceType),
            rawRow("majorMinor", disk.majorMinor),
            rawRow("judgement", disk.judgement),
          );
          if (disk.fstype !== undefined) detailBody.append(rawRow("fstype", disk.fstype));
          if (disk.uuid !== undefined) detailBody.append(rawRow("uuid", disk.uuid));
          if (disk.label !== undefined) detailBody.append(rawRow("label", disk.label));
          if (disk.wwn !== undefined) detailBody.append(rawRow("wwn", disk.wwn));
          if (disk.serial !== undefined) detailBody.append(rawRow("serial", disk.serial));
          if (disk.readOnly !== undefined) detailBody.append(rawRow("readOnly", String(disk.readOnly)));
          if (disk.ioErrCount !== undefined) detailBody.append(rawRow("ioErrCount", String(disk.ioErrCount)));
          detailBody.append(rawRow("reasons", disk.reasons.join(", ") || "—"));
          detailFold.append(detailBody);
          const row = el("tr", { class: "settings-row", "data-testid": "storage-disk-row",
            "data-device": disk.majorMinor });
          const deviceCell = el("td", { class: "settings-device-name", "data-label": t("storage.disks.col.device") });
          deviceCell.append(
            el("span", { class: "settings-device-title" }, disk.name),
            el("span", { class: "settings-device-type", "data-api-type": disk.deviceType },
              disk.deviceType === "disk" ? t("storage.disks.type.whole") : t("storage.disks.type.other")),
          );
          row.append(
            deviceCell,
            el("td", { "data-label": t("storage.disks.col.size") }, formatSize(disk.sizeBytes)),
            el("td", { "data-label": t("storage.disks.col.status") },
              el("span", { class: "settings-device-state", "data-state": disk.judgement,
                "data-testid": "storage-disk-status", "data-i18n": statusKey }, t(statusKey))),
            el("td", { class: "settings-device-detail-cell", "data-label": t("storage.disks.col.details") }, detailFold),
          );
          tbody.append(row);
        }
      }
      table.append(tbody);
      section.append(table);
    } else if (disksLoading && disksError === null) {
      // The scan read is still in flight — a skeleton, never the empty
      // copy (a loading read is not "no settled scan").
      section.append(skeleton("storage-disks-loading", { rows: 2 }));
    } else if (disksError === null) {
      section.append(el("p", { class: "settings-empty", "data-testid": "storage-disks-empty" },
        t("storage.disks.empty")));
    }
    const scope = el("p", { class: "settings-scope", "data-testid": "storage-disks-scope",
      "data-i18n": "storage.disks.scan.explanation.hint" }, t("storage.disks.scan.explanation.hint"));
    section.append(scope);
    const explanation = el("details", {
      class: "settings-advanced settings-scan-explanation",
      "data-testid": "storage-disks-scan-explanation",
    });
    explanation.append(el("summary", { "data-i18n": "storage.disks.scan.explanation.title" },
      t("storage.disks.scan.explanation.title")));
    const explanationBody = el("div", { class: "settings-scan-explanation-body" });
    explanationBody.append(
      el("p", { class: "settings-scope", "data-testid": "storage-disks-group-scope",
        "data-i18n": "storage.disks.group.scope" }, t("storage.disks.group.scope")),
      el("p", { class: "settings-scope", "data-testid": "storage-disks-detail-scope",
        "data-i18n": "storage.disks.scope" }, t("storage.disks.scope")),
    );
    explanation.append(explanationBody);
    section.append(explanation);
    root.append(section);
  }

  function diskStatusKey(judgement: string): CatalogKey {
    switch (judgement) {
      case "ELIGIBLE": return "storage.disks.status.blankObserved";
      case "IN_USE": return "storage.disks.status.inUse";
      case "SYSTEM": return "storage.disks.status.system";
      case "AMBIGUOUS": return "storage.disks.status.review";
      case "UNKNOWN": return "storage.disks.status.unverified";
      default: return "storage.disks.status.unverified";
    }
  }

  function scanCoverageKey(coverage: string): CatalogKey {
    switch (coverage) {
      case "COMPLETE": return "storage.disks.scan.status.complete";
      case "PARTIAL": return "storage.disks.scan.status.partial";
      case "FAILED": return "storage.disks.scan.status.failed";
      default: return "storage.disks.scan.status.unknown";
    }
  }

  /* --- space detail ------------------------------------------------------ */
  function renderDetail(): void {
    if (detail === null) {
      if (detailError !== null) root.append(errorBox("storage-space-detail-error", detailError));
      else {
        root.append(skeleton("storage-detail-loading", { rows: 4 }));
      }
      root.append(backButton());
      return;
    }
    const d = detail;
    // A refused submit is recorded across re-reads (see submitRefusal).
    if (submitRefusal !== null) root.append(errorBox("storage-drift-error", submitRefusal));
    root.append(
      el("h3", { class: "settings-detailtitle", "data-testid": "storage-space-name" }, d.name),
      fieldRow("storage.detail.uid", d.uid),
      fieldRow("storage.detail.management", storageManagementLabel(d.management)),
      fieldRow("storage.detail.availability", storageAvailabilityLabel(d.availability)),
      fieldRow("storage.detail.baseline", String(d.confirmedRevision)),
      fieldRow("storage.detail.observed", String(d.observedRevision)),
      fieldRow("storage.detail.created", d.createdAt),
      fieldRow("storage.detail.updated", d.updatedAt),
    );

    const binding = el("div", { class: "settings-subsection", "data-testid": "storage-binding" });
    binding.append(el("h4", { "data-i18n": "storage.detail.binding.title" },
      t("storage.detail.binding.title")));
    if (d.binding === null) {
      binding.append(el("p", { class: "settings-empty", "data-testid": "storage-binding-none",
        "data-i18n": "storage.detail.binding.none" }, t("storage.detail.binding.none")));
    } else {
      binding.append(
        fieldRow("storage.detail.binding.provider", d.binding.provider),
        rawRow("spaceUid", d.binding.spaceUid),
      );
      for (const [label, value] of [
        ["fsUuid", d.binding.fsUuid], ["wwn", d.binding.wwn], ["serial", d.binding.serial],
      ] as const) {
        if (value !== undefined && value !== "") binding.append(rawRow(label, value));
      }
      if (d.binding.path !== undefined && d.binding.path !== "") {
        binding.append(fieldRow("storage.detail.binding.path", d.binding.path));
      }
    }
    root.append(binding);

    // Storage authorization rows (naslo-oivm.1): per-subject full-RW rows
    // + inherited-source annotation (§6.1 权限界面形状「完整 RW 或未授权
    // 状态,并展示父级继承来源」).
    renderGrants();

    // Destructive-operation warning (naslo-d3z.6): the space shares a
    // backend filesystem or disk / nests within another — format/destroy/
    // remove on it affect the related spaces too.
    const relations = relationsOf(d.uid);
    if (relations.length > 0) {
      const warn = el("div", { class: "settings-error settings-warning", role: "alert",
        "data-testid": "storage-detail-relations-warning" });
      warn.append(el("div", { "data-i18n": "storage.topology.detailWarning" },
        t("storage.topology.detailWarning")));
      for (const relation of relations) warn.append(relationBadge(relation, nameOf));
      root.append(warn);
    }

    // Destroy / migrate entries (naslo-gnrp, §11.2 销毁存储归 Web 管理台):
    // a Managed+bound space only — an External space has no backend to
    // destroy or migrate, so the danger zone is absent (not hidden).
    if (d.management === "Managed" && d.binding !== null) renderDangerZone();

    if (d.drift) renderDriftPanel();
    root.append(backButton());
  }

  /** §4.3 three-column drift panel: A(原状态基线) / B(当前实际) / C(本次修改). */
  function renderDriftPanel(): void {
    const d = detail;
    if (d === null || !d.drift) return;
    const panel = el("div", { class: "settings-drift", "data-testid": "storage-drift-panel" });
    panel.append(el("h4", { "data-i18n": "storage.drift.title" }, t("storage.drift.title")));

    const cols = el("div", { class: "settings-driftcols" });
    cols.append(
      driftCol("original", t("storage.drift.col.original"), String(d.confirmedRevision)),
      driftCol("current", t("storage.drift.col.current"), String(d.observedRevision)),
    );
    const change = driftCol("change", t("storage.drift.col.change"), t("storage.drift.scope"));
    const accept = el(
      "button",
      {
        type: "button",
        class: "settings-action settings-action-primary",
        "data-testid": "storage-baseline-accept",
      },
      accepting ? t("storage.drift.accepting") : t("storage.drift.accept"),
    );
    accept.setAttribute("data-i18n", accepting ? "storage.drift.accepting" : "storage.drift.accept");
    accept.disabled = accepting;
    accept.addEventListener("click", () => void acceptBaseline());
    change.append(accept);
    cols.append(change);
    panel.append(cols);
    root.append(panel);
  }

  async function acceptBaseline(): Promise<void> {
    const d = detail;
    if (d === null || accepting) return;
    accepting = true;
    submitRefusal = null;
    render();
    try {
      await confirmBaseline(d.uid, d.entityVersion);
      notify(t("storage.drift.accepted"));
      await loadDetail(d.uid);
    } catch (e) {
      // §4.3: the server refused the old submit and carries the current
      // state — keep the refusal on record (it is what happened to YOUR
      // submit), re-read B, never blind-retry. loadDetail's success must
      // not wipe this record; only a new submit attempt does. Transport
      // failures (fetch reject / bad JSON) fold the same way (refuseOf:
      // INTERNAL + String(e)) — the outcome is unverifiable, so the
      // refusal stays and the re-read is the observation; loadDetail's
      // finally clears `accepting` on every path.
      submitRefusal = refuseOf(e);
      await loadDetail(d.uid);
    }
  }

  /* --- storage authorizations (naslo-oivm.1, storage_grants.go) ---------- */
  /** Per-subject full-RW rows + inherited-source annotation (§6.1 权限界
   * 面形状). Lazy: the load button owns the fetch (an unacted refusal
   * never renders on mount). Subjects render by NAME (naslo-0jxys uid
   * internalization — the raw subject stays on the row's data-subject;
   * an unresolvable subject renders verbatim, never a guessed name). */
  function subjectDisplay(subject: string): string {
    return directory?.displayName(subject) ?? subject;
  }

  function renderGrants(): void {
    const d = detail;
    if (d === null) return;
    const section = el("div", { class: "settings-subsection", "data-testid": "storage-grants" });
    section.append(el("h4", { "data-i18n": "storage.grants.title" }, t("storage.grants.title")));

    if (grantsError !== null) section.append(errorBox("storage-grants-error", grantsError));

    if (grants === null) {
      if (grantsLoading) {
        section.append(skeleton("storage-grants-loading", { rows: 2 }));
      } else {
        // Auto-load covers the normal open; this verb stays as the retry
        // after a refused read (the refusal renders above, in place).
        const load = el("button", { type: "button", class: "settings-action",
          "data-testid": "storage-grants-load" },
        t("storage.grants.load"));
        load.addEventListener("click", () => void loadGrants(d.uid));
        section.append(load);
      }
    } else if (grants.grants.length === 0) {
      section.append(el("p", { class: "settings-empty", "data-testid": "storage-grants-empty",
        "data-i18n": "storage.grants.empty" }, t("storage.grants.empty")));
    } else {
      const table = el("table", { class: "settings-table", "data-testid": "storage-grants-list" });
      const thead = el("thead");
      const hr = el("tr");
      for (const key of ["storage.grants.col.subject", "storage.grants.col.updated"] as const) {
        hr.append(el("th", { "data-i18n": key }, t(key)));
      }
      thead.append(hr);
      table.append(thead);
      const tbody = el("tbody");
      for (const g of grants.grants) {
        const row = el("tr", { class: "settings-row", "data-testid": "storage-grant-row",
          "data-subject": g.subject });
        row.append(
          el("td", { class: "settings-mono" }, subjectDisplay(g.subject)),
          el("td", { class: "settings-mono" }, g.updatedAt),
        );
        const actionCell = el("td", {});
        const removing = removingSubject === g.subject;
        const removeBtn = el("button", { type: "button", class: "settings-action settings-action-danger",
          "data-testid": "storage-grant-remove" },
        removing ? t("storage.grants.removing") : t("storage.grants.remove"));
        removeBtn.disabled = removingSubject !== null || settingGrant;
        removeBtn.addEventListener("click", () => void removeGrant(g.subject));
        actionCell.append(removeBtn);
        row.append(actionCell);
        tbody.append(row);
      }
      table.append(tbody);
      section.append(table);
    }

    // Inherited sources (§6.1「展示父级继承来源」): which ancestor space's
    // grant rows already cover this space — read-only facts, never
    // editable here (editing happens on the source space).
    if (grants !== null && grants.inherited.length > 0) {
      const wrap = el("div", { "data-testid": "storage-grants-inherited" });
      wrap.append(el("h5", { "data-i18n": "storage.grants.inherited.title" },
        t("storage.grants.inherited.title")));
      const table = el("table", { class: "settings-table", "data-testid": "storage-grants-inherited-list" });
      const thead = el("thead");
      const hr = el("tr");
      for (const key of ["storage.grants.col.subject", "storage.grants.col.source"] as const) {
        hr.append(el("th", { "data-i18n": key }, t(key)));
      }
      thead.append(hr);
      table.append(thead);
      const tbody = el("tbody");
      for (const inh of grants.inherited) {
        const row = el("tr", { class: "settings-row", "data-testid": "storage-grant-inherited-row",
          "data-subject": inh.subject });
        const source = `${inh.sourceSpaceName} (${inh.sourceSpacePath})`;
        row.append(
          el("td", { class: "settings-mono" }, subjectDisplay(inh.subject)),
          el("td", { class: "settings-mono", "data-testid": "storage-grant-inherited-source" }, source),
        );
        tbody.append(row);
      }
      table.append(tbody);
      wrap.append(table);
      section.append(wrap);
    }

    // Set row (upsert): subjects are PICKED by name (principal picker —
    // ACTIVE users, groups, protocol accounts; uids stay internal). One
    // upsert POST per picked subject. No access axis: Storage grants are
    // full RW only. The picker is ONE instance per view mount: its node
    // re-attaches here, rows rebuild from the cache, the selection
    // restores from the view's snapshot.
    const form = el("form", { class: "settings-form", "data-testid": "storage-grant-form" });
    const subjectLabel = el("span", { class: "settings-fieldlabel",
      "data-i18n": "storage.grants.subjectLabel" }, t("storage.grants.subjectLabel"));
    grantPicker.rerender();
    grantPicker.setSelected(grantSelection);
    const submit = el("button", { type: "submit", class: "settings-action settings-action-primary",
      "data-testid": "storage-grant-submit" },
    settingGrant ? t("storage.grants.adding") : t("storage.grants.add"));
    submit.disabled = settingGrant || removingSubject !== null || grantSelection.length === 0;
    grantSubmitBtn = submit;
    form.append(subjectLabel, grantPicker.node, submit);
    form.addEventListener("submit", (ev) => {
      ev.preventDefault();
      void submitGrant();
    });
    section.append(form);
    if (grantError !== null) section.append(errorBox("storage-grant-error", grantError));
    root.append(section);
    // First paint of the picker rows (the mount-time load; the LIVE
    // refresh happens on every grants (re)load — see refreshGrantPicker).
    // Rows appear in place (no view re-render — the form's other inputs
    // are untouched). A refusal renders INSIDE the picker (an honest
    // error, never an empty list dressed up as fact) and auto-retries
    // only on the next user-triggered re-render — never a loop.
    if (!grantPicker.isLoaded() && !pickerFetchInFlight) {
      pickerFetchInFlight = true;
      grantPicker.load().then(() => {
        pickerFetchInFlight = false;
      }).catch((e: unknown) => {
        pickerFetchInFlight = false;
        grantPicker.node.append(errorBox("storage-grant-picker-error", refuseOf(e)));
      });
    }
  }

  /** The picker rows refresh on every grants (re)load — principals created
   * after the view mounted stay pickable without leaving the view; the
   * mount-time load is the first paint, not a frozen directory. A refusal
   * surfaces INSIDE the picker (an honest error; the stale rows stay). */
  function refreshGrantPicker(): void {
    grantPicker.load().catch((e: unknown) => {
      grantPicker.node.append(errorBox("storage-grant-picker-error", refuseOf(e)));
    });
  }

  async function loadGrants(uid: string): Promise<void> {
    const mine = ++grantSeq;
    refreshGrantPicker();
    grantsLoading = true;
    render();
    try {
      const [res, dir] = await Promise.all([
        listRootGrants(uid),
        loadPrincipalDirectory().catch(() => null),
      ]);
      if (mine !== grantSeq) return;
      // Shape guard at the boundary (same discipline as loadTopology): a
      // 200 body without the promised arrays is wire drift — rendered as
      // the honest refusal, never crashed on.
      if (typeof res !== "object" || res === null || !Array.isArray(res.grants) || !Array.isArray(res.inherited)) {
        grantsError = { code: "INTERNAL", message: "malformed grants payload" };
        return;
      }
      grants = res;
      directory = dir;
      grantsError = null;
    } catch (e) {
      if (mine !== grantSeq) return;
      grantsError = refuseOf(e);
    } finally {
      if (mine === grantSeq) {
        grantsLoading = false;
        render();
      }
    }
  }

  async function reloadGrants(uid: string): Promise<void> {
    const mine = ++grantSeq;
    refreshGrantPicker();
    try {
      const [res, dir] = await Promise.all([
        listRootGrants(uid),
        loadPrincipalDirectory().catch(() => null),
      ]);
      if (mine !== grantSeq) return;
      // Shape guard at the boundary (same discipline as loadTopology): a
      // 200 body without the promised arrays is wire drift — rendered as
      // the honest refusal, never crashed on.
      if (typeof res !== "object" || res === null || !Array.isArray(res.grants) || !Array.isArray(res.inherited)) {
        grantsError = { code: "INTERNAL", message: "malformed grants payload" };
        return;
      }
      grants = res;
      directory = dir;
      grantsError = null;
    } catch (e) {
      if (mine !== grantSeq) return;
      grantsError = refuseOf(e);
    } finally {
      if (mine === grantSeq) render();
    }
  }

  /** One upsert POST per picked subject (sequential ordinary writes; the
   * first refusal stops the loop — the rows that landed stay and the
   * list re-read shows exactly what the server holds). */
  async function submitGrant(): Promise<void> {
    const d = detail;
    if (d === null || settingGrant) return;
    const subjects = [...grantSelection];
    if (subjects.length === 0) return;
    settingGrant = true;
    grantError = null;
    render();
    let refused: Refusal | null = null;
    for (const subject of subjects) {
      try {
        await grantRoot(d.uid, subject);
      } catch (e) {
        // Unknown principal (NOT_FOUND), unbound space (DEPENDENCY_BLOCKED)
        // — typed, verbatim, in place; the loop stops, no blind retry.
        refused = refuseOf(e);
        break;
      }
    }
    settingGrant = false;
    if (refused === null) notify(t("storage.grants.set.saved"));
    else grantError = refused;
    // 写后必观察: the re-read is what the table renders — also after a
    // refusal (the earlier subjects of this submit may have landed).
    await reloadGrants(d.uid);
  }

  async function removeGrant(subject: string): Promise<void> {
    const d = detail;
    if (d === null || removingSubject !== null) return;
    const ok = await confirmDialog({
      tier: "normal",
      titleKey: "confirm.normal.title",
      message: t("storage.grants.remove.confirm"),
    });
    if (!ok) return;
    removingSubject = subject;
    grantError = null;
    render();
    try {
      await revokeRoot(d.uid, subject);
      removingSubject = null;
      notify(t("storage.grants.removed"));
      await reloadGrants(d.uid);
    } catch (e) {
      removingSubject = null;
      // A missing row is a typed NOT_FOUND: this window's list was stale —
      // verbatim, and the list re-read refreshes it. Never a silent success.
      grantError = refuseOf(e);
      await reloadGrants(d.uid);
    }
  }

  /* --- data --------------------------------------------------------------- */
  async function loadSpaces(): Promise<void> {
    const mine = ++seq;
    loading = true;
    try {
      const res = await listSpaces();
      if (mine !== seq) return;
      spaces = res.spaces;
      listError = null;
    } catch (e) {
      if (mine !== seq) return;
      listError = refuseOf(e);
    } finally {
      if (mine === seq) {
        loading = false;
        render();
      }
    }
  }

  async function loadDetail(uid: string): Promise<void> {
    const mine = ++seq;
    try {
      const res = await getSpace(uid);
      if (mine !== seq) return;
      detail = res;
      detailError = null;
    } catch (e) {
      if (mine !== seq) return;
      detailError = refuseOf(e);
    } finally {
      if (mine === seq) {
        accepting = false;
        render();
      }
    }
  }

  async function loadDisks(): Promise<void> {
    const mine = ++diskSeq;
    disksLoading = true;
    render();
    try {
      const res = await listDisks();
      if (mine !== diskSeq) return;
      scan = res.scan;
      disks = res.disks;
      disksError = null;
    } catch (e) {
      if (mine !== diskSeq) return;
      disksError = refuseOf(e);
    } finally {
      if (mine === diskSeq) {
        disksLoading = false;
        render();
      }
    }
  }

  async function loadTopology(): Promise<void> {
    const mine = ++topoSeq;
    try {
      const res = await getSpaceTopology();
      if (mine !== topoSeq) return;
      // Shape guard at the boundary: a 200 body without the promised
      // arrays is wire drift — rendered as the honest unavailable note,
      // never crashed on (诚实降级,不 fail-open 也不崩视图)。
      const agg = res?.aggregate;
      const shapeOk = Array.isArray(res?.spaces)
        && typeof agg === "object" && agg !== null
        && Array.isArray(agg.groups)
        && Number.isFinite(agg.totalBytes);
      if (!shapeOk) {
        topology = null;
        topologyError = { code: "INTERNAL", message: "malformed topology payload" };
        return;
      }
      topology = res;
      topologyError = null;
    } catch (e) {
      if (mine !== topoSeq) return;
      // Unwired optional face (404) and refusals alike: recorded and
      // rendered as the honest unavailable note — one render, no retry.
      topologyError = refuseOf(e);
    } finally {
      if (mine === topoSeq) render();
    }
  }

  /* --- disk initialization (naslo-n15i) ---------------------------------- */
  /** The advanced init flow over the disks observation: only ELIGIBLE
   * (blank, complete-observation) disks are offered — the server's
   * destructive gate re-checks everything anyway, but the client must
   * not even offer a signed/mounted disk. Multi-step: disk → strong
   * confirm → GPT/MBR + fs → effects → optional space registration
   * (GPT only: MBR has no stable cross-boot reference, the server
   * answers typed UNSUPPORTED). Success re-reads the disks and spaces
   * families (写后必观察). */
  function initScanQualified(): boolean {
    return disksError === null && !disksLoading && scan !== null
      && scan.coverage === "COMPLETE" && scan.fresh;
  }

  function eligibleInitDisks(): StorageDisk[] {
    // The API's judgement is meaningful only inside a settled, fresh,
    // complete observation. Keep the client fail-closed while a refresh is
    // pending or refused. Device classification (2026-10-21 adjudication)
    // rides separately from the judgement: advanced/shared targets stay
    // offerable here and their request flags are collected below.
    if (!initScanQualified()) return [];
    return disks.filter((d) => d.judgement === "ELIGIBLE");
  }

  function renderInit(): void {
    const toggle = el("button", { type: "button", class: "settings-action",
      "data-testid": "storage-init-open", "data-i18n": "storage.init.open" },
    t("storage.init.open"));
    toggle.addEventListener("click", () => {
      initOpen = !initOpen;
      render();
    });
    const section = el("div", { class: "settings-subsection", "data-testid": "storage-init" });
    section.append(pageHeader("storage.init.title", { actions: [toggle] }));
    if (!initOpen) {
      root.append(section);
      return;
    }
    section.append(el("p", { class: "settings-scope", "data-testid": "storage-init-hint",
      "data-i18n": "storage.init.hint" }, t("storage.init.hint")));

    const close = el("button", { type: "button", class: "settings-action",
      "data-testid": "storage-init-close", "data-i18n": "storage.create.close" },
    t("storage.create.close"));
    close.addEventListener("click", () => {
      initOpen = false;
      render();
    });
    section.append(close);

    if (initError !== null) section.append(errorBox("storage-init-error", initError));
    if (initOutcome !== null) {
      const line = el("p", { class: "settings-scan", "data-testid": "storage-init-outcome" });
      line.append(
        el("span", { "data-i18n": "storage.init.done.prefix" }, t("storage.init.done.prefix")),
        el("span", { class: "settings-sep" }, " "),
        el("span", { class: "settings-mono" },
          `${initOutcome.partition.nodePath} (${initOutcome.table}, ${initOutcome.fsType}, ${initOutcome.fsUuid})`),
      );
      section.append(line);
      if (initOutcome.space !== undefined) {
        const spaceLine = el("p", { class: "settings-scan", "data-testid": "storage-init-space" });
        spaceLine.append(
          el("span", { "data-i18n": "storage.create.created.prefix" }, t("storage.create.created.prefix")),
          el("span", { class: "settings-sep" }, " "),
          el("span", { class: "settings-mono" },
            `${initOutcome.space.name} (${initOutcome.space.mountPoint}, ${initOutcome.space.mountState})`),
        );
        section.append(spaceLine);
      }
    }

    const eligible = eligibleInitDisks();
    if (eligible.length === 0) {
      const qualified = initScanQualified();
      const messageKey = !qualified
        ? "storage.init.observation.blocked"
        : "storage.init.device.empty";
      section.append(el("p", {
        class: `settings-init-guard${qualified ? "" : " is-blocked"}`,
        "data-testid": "storage-init-empty",
        "data-i18n": messageKey,
      }, t(messageKey)));
      if (!qualified) {
        const refresh = el("button", {
          type: "button",
          class: "settings-action",
          "data-testid": "storage-init-refresh",
          "data-i18n": disksLoading ? "storage.init.refreshing" : "storage.init.refresh",
          ...(disksLoading ? { disabled: "true", "aria-busy": "true" } : {}),
        }, t(disksLoading ? "storage.init.refreshing" : "storage.init.refresh"));
        refresh.addEventListener("click", () => void loadDisks());
        section.append(refresh);
      }
      root.append(section);
      return;
    }
    const form = el("div", { class: "settings-form", "data-testid": "storage-init-form" });
    const deviceSel = el("select", { "data-testid": "storage-init-device" }) as HTMLSelectElement;
    for (const d of eligible) {
      const opt = el("option", { value: d.majorMinor },
        `${d.name} (${d.majorMinor}, ${formatSize(d.sizeBytes)})`);
      if (d.majorMinor === initDevice) opt.selected = true;
      deviceSel.append(opt);
    }
    if (initDevice === "" || !eligible.some((d) => d.majorMinor === initDevice)) {
      initDevice = eligible[0]!.majorMinor;
    }
    deviceSel.addEventListener("change", () => {
      initDevice = deviceSel.value;
      // The authorization binds to the concrete target: a device change
      // resets both ticks (adjudication point 10).
      initAdvanced = false;
      initShared = false;
      render();
    });
    const tableSel = el("select", { "data-testid": "storage-init-table" }) as HTMLSelectElement;
    for (const table of ["GPT", "MBR"] as const) {
      const opt = el("option", { value: table }, table);
      if (table === initTable) opt.selected = true;
      tableSel.append(opt);
    }
    tableSel.addEventListener("change", () => {
      initTable = tableSel.value as "GPT" | "MBR";
      if (initTable === "MBR") initRegister = false;
      render();
    });
    const fsSel = el("select", { "data-testid": "storage-init-fs" }) as HTMLSelectElement;
    for (const fs of ["ext4", "xfs"]) {
      const opt = el("option", { value: fs }, fs);
      if (fs === initFs) opt.selected = true;
      fsSel.append(opt);
    }
    fsSel.addEventListener("change", () => {
      initFs = fsSel.value;
    });
    const tableLabel = el("span", { class: "settings-label", "data-i18n": "storage.init.table" },
      t("storage.init.table"));
    tableLabel.append(tableSel);
    const fsLabel = el("span", { class: "settings-label", "data-i18n": "storage.init.fs" },
      t("storage.init.fs"));
    fsLabel.append(fsSel);
    form.append(deviceSel, tableLabel, fsLabel);

    // Advanced-admission authorization ticks (2026-10-21 device-class
    // adjudication points 5/8): derived from the SELECTED target's
    // classification facts; both reset on a target change.
    const selectedDisk = eligible.find((d) => d.majorMinor === initDevice);
    const initNeedsAdvanced = selectedDisk !== undefined
      && (selectedDisk.deviceClass === "advanced" || selectedDisk.deviceClass === "unknown");
    const initNeedsShared = selectedDisk !== undefined
      && (selectedDisk.sharedAccess === true || selectedDisk.deviceClass === "unknown");
    const initAuthSatisfied = (): boolean =>
      (!initNeedsAdvanced || initAdvanced) && (!initNeedsShared || initShared);
    if (initNeedsAdvanced) {
      const cb = el("input", { type: "checkbox", "data-testid": "storage-init-advanced-auth" }) as HTMLInputElement;
      cb.checked = initAdvanced;
      cb.addEventListener("change", () => {
        initAdvanced = cb.checked;
        if (!cb.checked) initShared = false;
        render();
      });
      const label = el("label", { class: "settings-label settings-check",
        "data-testid": "storage-init-advanced-auth-row" });
      label.append(cb,
        el("span", { "data-i18n": "storage.create.advancedAuth" }, t("storage.create.advancedAuth")));
      form.append(label);
    }
    if (initNeedsShared) {
      const cb = el("input", { type: "checkbox", "data-testid": "storage-init-shared-ownership" }) as HTMLInputElement;
      cb.checked = initShared;
      cb.addEventListener("change", () => {
        initShared = cb.checked;
        render();
      });
      const label = el("label", { class: "settings-label settings-check",
        "data-testid": "storage-init-shared-ownership-row" });
      label.append(cb,
        el("span", { "data-i18n": "storage.create.sharedOwnership" }, t("storage.create.sharedOwnership")));
      form.append(label);
    }

    // The init verb exists regardless of the register leg; the register
    // branch's defect tracker re-derives its disabled state in place.
    const go = el("button", { type: "button", class: "settings-action settings-action-danger",
      "data-testid": "storage-init-go" },
    initBusy ? t("storage.create.working") : t("storage.init.go"));
    go.setAttribute("data-i18n", initBusy ? "storage.create.working" : "storage.init.go");
    go.disabled = initBusy || initDevice === "" || !initAuthSatisfied();
    go.addEventListener("click", () => void submitInit());

    // Register leg (optional, GPT only): the space-name word shape and
    // the derived mount point mirror the create face — an unsafe name
    // derives nothing and locks the verb.
    const register = el("input", { type: "checkbox", "data-testid": "storage-init-register" }) as HTMLInputElement;
    register.checked = initRegister && initTable === "GPT";
    register.disabled = initTable === "MBR";
    register.addEventListener("change", () => {
      initRegister = register.checked;
      render();
    });
    const registerLabel = el("label", { class: "settings-label settings-check",
      "data-testid": "storage-init-register-row", "data-i18n": "storage.init.register" },
    t("storage.init.register"));
    registerLabel.append(register);
    form.append(registerLabel);
    if (initRegister && initTable === "GPT") {
      const nameInput = el("input", { type: "text", "data-testid": "storage-init-name",
        "data-i18n-placeholder": "storage.create.name.placeholder",
        autocomplete: "off", spellcheck: "false" }) as HTMLInputElement;
      nameInput.value = initName;
      form.append(nameInput);
      const nameDefect = el("p", { class: "settings-scope", "data-testid": "storage-init-name-defect" });
      nameDefect.hidden = true;
      const mount = el("p", { class: "settings-scope", "data-testid": "storage-init-mount" });
      mount.append(
        el("span", { "data-i18n": "storage.create.mount.prefix" }, t("storage.create.mount.prefix")),
        el("span", { class: "settings-sep" }, " "),
      );
      const mountPath = el("span", { class: "settings-mono" }, ` /srv/spaces/${initName}`);
      mount.append(mountPath);
      form.append(mount, nameDefect);
      const updateDefects = (): void => {
        const defect = spaceNameDefect(initName);
        const unsafe = initName !== "" && defect !== null;
        mount.hidden = initName === "" || unsafe;
        mountPath.textContent = initName === "" || unsafe ? "" : ` /srv/spaces/${initName}`;
        nameDefect.hidden = !unsafe;
        nameDefect.replaceChildren();
        if (unsafe) {
          nameDefect.append(
            el("span", { "data-i18n": "storage.create.name.invalid" }, t("storage.create.name.invalid")),
            el("span", { class: "settings-mono" }, ` ${defect}`),
          );
        }
        go.disabled = initBusy || initDevice === "" || initName === "" || defect !== null
          || !initAuthSatisfied();
      };
      nameInput.addEventListener("input", () => {
        initName = nameInput.value.trim();
        updateDefects();
      });
      updateDefects();
    }

    form.append(go);
    section.append(form);
    root.append(section);
  }

  async function submitInit(): Promise<void> {
    if (initBusy || initDevice === "" || !initScanQualified()) return;
    const disk = eligibleInitDisks().find((d) => d.majorMinor === initDevice);
    if (disk === undefined || disk.judgement !== "ELIGIBLE") return;
    // The admission requirements re-derive from the target's own facts
    // (defense beyond the disabled verb): an advanced/shared target whose
    // ticks are absent never reaches a wire call.
    const initNeedsAdvanced = disk.deviceClass === "advanced" || disk.deviceClass === "unknown";
    const initNeedsShared = disk.sharedAccess === true || disk.deviceClass === "unknown";
    if (initNeedsAdvanced && !initAdvanced) return;
    if (initNeedsShared && !initShared) return;
    if (initRegister && initTable === "GPT" && (initName === "" || spaceNameDefect(initName) !== null)) return;
    // 强确认（删除共享/销毁的确认门先例）:逐字点名设备与后果,资源名
    // 必须重打。取消 = 零 wire 调用。
    const registerSuffix = initRegister && initTable === "GPT"
      ? t("storage.init.confirm.register").replace("{mount}", ` /srv/spaces/${initName}`)
      : "";
    const confirmed = await confirmDialog({
      tier: "strong",
      titleKey: "confirm.strong.title",
      message: t("storage.init.confirm.message")
        .replace("{device}", `${disk.name} (${disk.majorMinor})`)
        .replace("{size}", formatSize(disk.sizeBytes))
        .replace("{table}", initTable)
        .replace("{fs}", initFs) + registerSuffix,
      resourceName: disk.majorMinor,
    });
    if (!confirmed || !initScanQualified()) return;
    const stillObserved = eligibleInitDisks().find((d) => d.majorMinor === initDevice);
    if (stillObserved === undefined || stillObserved.sizeBytes !== disk.sizeBytes
      || stillObserved.wwn !== disk.wwn || stillObserved.serial !== disk.serial) return;
    const mine = ++initSeq;
    initBusy = true;
    initError = null;
    initOutcome = null;
    render();
    try {
      const diskWwn = disk.wwn !== "" ? disk.wwn : undefined;
      const diskSerial = disk.serial !== "" ? disk.serial : undefined;
      const outcome = await initStorageDisk({
        deviceMajorMinor: disk.majorMinor,
        ...(diskWwn !== undefined ? { expectedWwn: diskWwn } : {}),
        ...(diskSerial !== undefined ? { expectedSerial: diskSerial } : {}),
        expectedSizeBytes: disk.sizeBytes,
        table: initTable,
        fsType: initFs,
        ...(initRegister && initTable === "GPT"
          ? { registerSpace: true, name: initName, mountPoint: `/srv/spaces/${initName}` }
          : {}),
        ...(initNeedsAdvanced ? { advancedStorage: initAdvanced } : {}),
        ...(initNeedsShared ? { sharedOwnershipConfirmed: initShared } : {}),
        confirm: true,
      });
      if (mine !== initSeq) return;
      initOutcome = outcome;
      // 写后必观察: the world changed (partition table + fs, maybe a new
      // space) — both observation families re-read from the server.
      await Promise.all([loadDisks(), loadSpaces()]);
    } catch (e) {
      if (mine !== initSeq) return;
      initError = refuseOf(e);
    } finally {
      if (mine === initSeq) {
        initBusy = false;
        render();
      }
    }
  }

  /* --- space destroy / migrate / release / adjudicate (naslo-gnrp, -62zc) -- */
  /** The detail-level danger zone (§11.2 格式化、销毁存储归 Web 管理台).
   * Three flows, one discipline:
   *
   *  destroy  : POST destroy-plan (ZERO-WRITE decision anchor) → facts on
   *             screen → DOUBLE strong confirm (retype the space name,
   *             then the device identity) → POST destroy {anchor,
   *             confirm:true} → receipt line + 写后必观察 re-read.
   *  migrate  : POST plan {goal: SINGLE_DISK} (pure read, never
   *             authorizes) → target candidates on screen (staging mount
   *             point displayed, never a hidden derivation) → the same
   *             DOUBLE strong confirm (the TARGET disk gets erased) →
   *             POST migrate → the ledger row rendered verbatim.
   *  release  : ONE strong confirm (retype the space name) → POST
   *             release with If-Match = the read entityVersion → the
   *             detail + list re-read show the External row (写后必
   *             观察); the copy never claims a deletion that does not
   *             happen (naslo-62zc).
   *
   * The destructive gate's typed four-leg refusals (and migrate's own
   * MIGRATION_* codes) render verbatim in place — never mapped, never
   * swallowed; a refusal leaves no execution leg on screen. Cancel at
   * any dialog = zero wire verbs (the plan read already happened; it is
   * a pure read). */
  function renderDangerZone(): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "storage-danger" });
    section.append(el("h4", { "data-i18n": "storage.danger.title" }, t("storage.danger.title")));

    const destroyToggle = el("button", { type: "button", class: "settings-action settings-action-danger",
      "data-testid": "storage-destroy-open", "data-i18n": "storage.destroy.open" },
    t("storage.destroy.open"));
    destroyToggle.addEventListener("click", () => {
      destroyOpen = !destroyOpen;
      render();
    });
    const migrateToggle = el("button", { type: "button", class: "settings-action settings-action-danger",
      "data-testid": "storage-migrate-open", "data-i18n": "storage.migrate.open" },
    t("storage.migrate.open"));
    migrateToggle.addEventListener("click", () => {
      migrateOpen = !migrateOpen;
      render();
    });
    // Release (naslo-62zc) sits in the danger zone as a management verb,
    // but its styling stays calm (plain action): it erases nothing — the
    // danger class is reserved for the erase-data verbs.
    const releaseToggle = el("button", { type: "button", class: "settings-action",
      "data-testid": "storage-release-open", "data-i18n": "storage.release.open" },
    t("storage.release.open"));
    releaseToggle.addEventListener("click", () => {
      releaseOpen = !releaseOpen;
      render();
    });
    section.append(destroyToggle, migrateToggle, releaseToggle);
    section.append(el("p", { class: "settings-scope", "data-testid": "storage-danger-scope",
      "data-i18n": "storage.danger.scope" }, t("storage.danger.scope")));
    root.append(section);

    if (destroyOpen) renderDestroyPanel(section);
    if (migrateOpen) renderMigratePanel(section);
    if (releaseOpen) renderReleasePanel(section);
  }

  /** The member word used on screen and in the confirm copy:
   * "sdb (8:16)". */
  function memberWord(m: { deviceName: string; deviceMajorMinor: string }): string {
    return `${m.deviceName} (${m.deviceMajorMinor})`;
  }

  function renderDestroyPanel(section: HTMLElement): void {
    const d = detail;
    if (d === null) return;
    const panel = el("div", { "data-testid": "storage-destroy-panel" });
    panel.append(el("h5", { "data-i18n": "storage.destroy.title" }, t("storage.destroy.title")));

    if (destroyError !== null) panel.append(errorBox("storage-destroy-error", destroyError));
    if (destroyOutcome !== null) {
      const line = el("p", { class: "settings-scan", "data-testid": "storage-destroy-outcome" });
      line.append(
        el("span", { "data-i18n": "storage.destroy.done.prefix" }, t("storage.destroy.done.prefix")),
        el("span", { class: "settings-sep" }, " "),
        el("span", { class: "settings-mono" },
          `${destroyOutcome.deviceRef} (${destroyOutcome.cleared ? t("storage.destroy.cleared") : "NOT cleared"})`),
      );
      panel.append(line);
      for (const receipt of destroyOutcome.memberReceipts) {
        const memberLine = el("p", { class: "settings-scan", "data-testid": "storage-destroy-receipt" });
        memberLine.append(
          el("span", { class: "settings-mono" },
            `${receipt.deviceMajorMinor}: ${receipt.deviceRef} — ` +
            `${receipt.cleared ? t("storage.destroy.cleared") : "NOT cleared"}`),
        );
        panel.append(memberLine);
      }
    }

    if (destroyPlan === null) {
      const planBtn = el("button", { type: "button", class: "settings-action",
        "data-testid": "storage-destroy-plan" },
      destroyBusy ? t("storage.create.working") : t("storage.destroy.plan"));
      planBtn.setAttribute("data-i18n", destroyBusy ? "storage.create.working" : "storage.destroy.plan");
      planBtn.disabled = destroyBusy;
      planBtn.addEventListener("click", () => void loadDestroyPlan());
      panel.append(planBtn);
      section.append(panel);
      return;
    }

    // The plan's facts render verbatim — device identity, filesystem
    // identity, the identity verdict token and the erasure scope members
    // (what the confirm dialog is about to name).
    const facts = el("div", { "data-testid": "storage-destroy-plan-facts" });
    facts.append(
      rawRow("device", `${destroyPlan.deviceName} (${destroyPlan.deviceMajorMinor})`),
      rawRow("fsUuid", destroyPlan.fsUuid ?? ""),
      rawRow("identity", destroyPlan.identity),
      fieldRow("storage.destroy.scope.label",
        destroyPlan.members.map(memberWord).join(", ")),
    );
    panel.append(facts);
    const go = el("button", { type: "button", class: "settings-action settings-action-danger",
      "data-testid": "storage-destroy-go", "data-i18n": "storage.destroy.go" },
    destroyBusy ? t("storage.create.working") : t("storage.destroy.go"));
    go.disabled = destroyBusy;
    go.addEventListener("click", () => void submitDestroy());
    panel.append(go);
    section.append(panel);
  }

  async function loadDestroyPlan(): Promise<void> {
    const d = detail;
    if (d === null || destroyBusy) return;
    const mine = ++destroySeq;
    destroyBusy = true;
    destroyError = null;
    render();
    try {
      const plan = await storageSpaceDestroyPlan(d.uid);
      if (mine !== destroySeq) return;
      destroyPlan = plan;
    } catch (e) {
      if (mine !== destroySeq) return;
      // The destructive gate's typed four-leg refusals land here, verbatim.
      destroyError = refuseOf(e);
    } finally {
      if (mine === destroySeq) {
        destroyBusy = false;
        render();
      }
    }
  }

  async function submitDestroy(): Promise<void> {
    const d = detail;
    if (d === null || destroyBusy || destroyPlan === null) return;
    // 破坏性双确认 (docs/audit/nexora transport.md: only destroy-class
    // operations deserve the double confirm): ① retype the SPACE NAME
    // over the full erasure scope; ② retype the DEVICE identity — the
    // physical target of the erase. Either dismissal = zero wire verbs.
    const scopeConfirmed = await confirmDialog({
      tier: "strong",
      titleKey: "confirm.strong.title",
      message: t("storage.destroy.confirm.scope")
        .replace("{name}", d.name)
        .replace("{members}", destroyPlan.members.map(memberWord).join(", ")),
      resourceName: d.name,
    });
    if (!scopeConfirmed) return;
    const deviceConfirmed = await confirmDialog({
      tier: "strong",
      titleKey: "confirm.strong.title",
      message: t("storage.destroy.confirm.device")
        .replace("{device}", destroyPlan.deviceMajorMinor)
        .replace("{fsUuid}", destroyPlan.fsUuid ?? ""),
      resourceName: destroyPlan.deviceMajorMinor,
    });
    if (!deviceConfirmed) return;
    const mine = ++destroySeq;
    destroyBusy = true;
    destroyError = null;
    render();
    try {
      const outcome = await destroyStorageSpace(d.uid, {
        anchor: destroyPlan.anchor,
        confirm: true,
      });
      if (mine !== destroySeq) return;
      destroyOutcome = outcome;
      // The anchor is spent: a second destroy needs a fresh plan read.
      destroyPlan = null;
      // 写后必观察: the world changed (fs erased, binding + space rows
      // gone) — both observation families re-read from the server.
      await Promise.all([loadSpaces(), loadDisks()]);
    } catch (e) {
      if (mine !== destroySeq) return;
      // Anchor drift (typed 409 DEVICE_IDENTITY_MISMATCH et al.) is on
      // the record once; the client never blind-retries a destructive
      // verb (三态结果/不盲重试).
      destroyError = refuseOf(e);
    } finally {
      if (mine === destroySeq) {
        destroyBusy = false;
        render();
      }
    }
  }

  function renderMigratePanel(section: HTMLElement): void {
    const d = detail;
    if (d === null) return;
    const panel = el("div", { "data-testid": "storage-migrate-panel" });
    panel.append(el("h5", { "data-i18n": "storage.migrate.title" }, t("storage.migrate.title")));

    if (migrateError !== null) panel.append(errorBox("storage-migrate-error", migrateError));
    if (migrateOutcome !== null) {
      const line = el("p", { class: "settings-scan", "data-testid": "storage-migrate-outcome" });
      line.append(
        el("span", { "data-i18n": "storage.migrate.done.prefix" }, t("storage.migrate.done.prefix")),
        el("span", { class: "settings-sep" }, " "),
        el("span", { class: "settings-mono" },
          `${migrateOutcome.uid} — ${migrateOutcome.phase} / ${migrateOutcome.outcome} ` +
          `(${migrateOutcome.targetMajorMinor}, ${migrateOutcome.targetFsType})`),
      );
      panel.append(line);
      // Three-state honesty: UNCERTAIN / COMMIT_UNCERTAIN rows are 200
      // answers, not successes — the panel says so in as many words, and
      // the adjudication entry (naslo-62zc) lives right here with the
      // row that awaits it.
      if (migrateOutcome.outcome === "UNCERTAIN" || migrateOutcome.outcome === "COMMIT_UNCERTAIN") {
        panel.append(el("p", { class: "settings-scope", "data-testid": "storage-migrate-uncertain",
          "data-i18n": "storage.migrate.uncertain" }, t("storage.migrate.uncertain")));
        if (adjudicateError !== null) panel.append(errorBox("storage-adjudicate-error", adjudicateError));
        const adj = el("button", { type: "button", class: "settings-action settings-action-danger",
          "data-testid": "storage-adjudicate-go", "data-i18n": "storage.adjudicate.go" },
        adjudicateBusy ? t("storage.create.working") : t("storage.adjudicate.go"));
        adj.setAttribute("data-i18n", adjudicateBusy ? "storage.create.working" : "storage.adjudicate.go");
        adj.disabled = adjudicateBusy;
        adj.addEventListener("click", () => void submitAdjudicate());
        panel.append(adj);
      }
    }

    if (migratePlan === null) {
      const planBtn = el("button", { type: "button", class: "settings-action",
        "data-testid": "storage-migrate-plan" },
      migrateBusy ? t("storage.create.working") : t("storage.migrate.plan"));
      planBtn.setAttribute("data-i18n", migrateBusy ? "storage.create.working" : "storage.migrate.plan");
      planBtn.disabled = migrateBusy;
      planBtn.addEventListener("click", () => void loadMigratePlan());
      panel.append(planBtn);
      section.append(panel);
      return;
    }
    if (migratePlan.unsupportedReason !== undefined) {
      // Goal refusals render verbatim (2026-10-21 device-class adjudication:
      // the signed GOAL_PHYSICAL_QUALIFICATION_UNPROVEN token no longer
      // exists; advanced/shared targets are offered with the authorization
      // ticks below).
      const note = el("p", { class: "settings-scope", "data-testid": "storage-migrate-unsupported" });
      note.append(
        el("span", { "data-i18n": "storage.create.unsupported.prefix" },
          t("storage.create.unsupported.prefix")),
        el("span", { class: "settings-mono" }, ` ${migratePlan.unsupportedReason}`),
      );
      panel.append(note);
      section.append(panel);
      return;
    }
    if (migratePlan.options.length === 0) {
      panel.append(el("p", { class: "settings-empty", "data-testid": "storage-migrate-empty",
        "data-i18n": "storage.migrate.empty" }, t("storage.migrate.empty")));
      section.append(panel);
      return;
    }

    // Target candidates: the plan's options ARE the identity-fact source
    // (deviceRef + expected identity fields the disks observation does
    // not carry). The executor re-checks everything against the freshest
    // scan; the client only narrows the offer.
    const form = el("div", { class: "settings-form", "data-testid": "storage-migrate-form" });
    const targetSel = el("select", { "data-testid": "storage-migrate-target",
      "aria-label": t("storage.migrate.target") }) as HTMLSelectElement;
    for (const option of migratePlan.options) {
      const opt = el("option", { value: option.deviceMajorMinor ?? "" },
        `${option.deviceName ?? option.deviceMajorMinor} (${option.deviceMajorMinor}, ` +
        `${option.expectedSizeBytes !== undefined ? formatSize(option.expectedSizeBytes) : "?"})`);
      if (option.deviceMajorMinor === migrateTarget) opt.selected = true;
      targetSel.append(opt);
    }
    if (migrateTarget === "" || !migratePlan.options.some((o) => o.deviceMajorMinor === migrateTarget)) {
      migrateTarget = migratePlan.options[0]!.deviceMajorMinor ?? "";
    }
    targetSel.addEventListener("change", () => {
      migrateTarget = targetSel.value;
      // The authorization binds to the concrete target: a target change
      // resets both ticks (adjudication point 10).
      migrateAdvanced = false;
      migrateShared = false;
      render();
    });
    const fsSel = el("select", { "data-testid": "storage-migrate-fs",
      "aria-label": t("storage.migrate.fs") }) as HTMLSelectElement;
    for (const fs of ["ext4", "xfs"]) {
      const opt = el("option", { value: fs }, fs);
      if (fs === migrateFs) opt.selected = true;
      fsSel.append(opt);
    }
    fsSel.addEventListener("change", () => {
      migrateFs = fsSel.value;
    });
    const targetLabel = el("span", { class: "settings-label", "data-i18n": "storage.migrate.target" },
      t("storage.migrate.target"));
    targetLabel.append(targetSel);
    const fsLabel = el("span", { class: "settings-label", "data-i18n": "storage.migrate.fs" },
      t("storage.migrate.fs"));
    fsLabel.append(fsSel);
    form.append(targetLabel, fsLabel);
    // The staging mount point the call will carry is DISPLAYED, never a
    // hidden derivation. It derives from the space UID (always a safe
    // word — no name-shape dependency) and sits OUTSIDE the /srv/spaces
    // product tree; the domain refuses any nesting against the product
    // mount path anyway (typed, verbatim).
    const staging = el("p", { class: "settings-scope", "data-testid": "storage-migrate-staging" });
    staging.append(
      el("span", { "data-i18n": "storage.migrate.staging" }, t("storage.migrate.staging")),
      el("span", { class: "settings-sep" }, ": "),
      el("span", { class: "settings-mono" }, `/srv/migrate-staging/${d.uid}`),
    );
    form.append(staging);
    // Advanced-admission authorization ticks (2026-10-21 device-class
    // adjudication points 5/8): derived from the SELECTED target option's
    // classification risks; a target change resets them (point 10).
    const selectedTarget = migratePlan.options.find((o) => o.deviceMajorMinor === migrateTarget);
    const migrateNeedsAdvanced = selectedTarget?.risks?.includes("ADVANCED_STORAGE_DEVICE") === true;
    const migrateNeedsShared = selectedTarget?.risks?.includes("SHARED_DEVICE_ACCESS") === true;
    const migrateAuthSatisfied = (): boolean =>
      (!migrateNeedsAdvanced || migrateAdvanced) && (!migrateNeedsShared || migrateShared);
    if (migrateNeedsAdvanced) {
      const cb = el("input", { type: "checkbox", "data-testid": "storage-migrate-advanced-auth" }) as HTMLInputElement;
      cb.checked = migrateAdvanced;
      cb.addEventListener("change", () => {
        migrateAdvanced = cb.checked;
        if (!cb.checked) migrateShared = false;
        render();
      });
      const label = el("label", { class: "settings-label settings-check",
        "data-testid": "storage-migrate-advanced-auth-row" });
      label.append(cb,
        el("span", { "data-i18n": "storage.create.advancedAuth" }, t("storage.create.advancedAuth")));
      form.append(label);
    }
    if (migrateNeedsShared) {
      const cb = el("input", { type: "checkbox", "data-testid": "storage-migrate-shared-ownership" }) as HTMLInputElement;
      cb.checked = migrateShared;
      cb.addEventListener("change", () => {
        migrateShared = cb.checked;
        render();
      });
      const label = el("label", { class: "settings-label settings-check",
        "data-testid": "storage-migrate-shared-ownership-row" });
      label.append(cb,
        el("span", { "data-i18n": "storage.create.sharedOwnership" }, t("storage.create.sharedOwnership")));
      form.append(label);
    }
    const go = el("button", { type: "button", class: "settings-action settings-action-danger",
      "data-testid": "storage-migrate-go", "data-i18n": "storage.migrate.go" },
    migrateBusy ? t("storage.create.working") : t("storage.migrate.go"));
    go.disabled = migrateBusy || !migrateAuthSatisfied();
    go.addEventListener("click", () => void submitMigrate());
    form.append(go);
    panel.append(form);
    section.append(panel);
  }

  async function loadMigratePlan(): Promise<void> {
    const d = detail;
    if (d === null || migrateBusy) return;
    const mine = ++migrateSeq;
    migrateBusy = true;
    migrateError = null;
    render();
    try {
      // The SINGLE_DISK plan is the pure target-candidates read (never
      // authorizes): its options carry the stable deviceRef + expected
      // identity facts the request needs.
      const plan = await planStorageSpaces({ goal: "SINGLE_DISK" });
      if (mine !== migrateSeq) return;
      migratePlan = plan;
      migrateTarget = "";
    } catch (e) {
      if (mine !== migrateSeq) return;
      migrateError = refuseOf(e);
    } finally {
      if (mine === migrateSeq) {
        migrateBusy = false;
        render();
      }
    }
  }

  async function submitMigrate(): Promise<void> {
    const d = detail;
    if (d === null || migrateBusy || migratePlan === null) return;
    const target = migratePlan.options.find((o) => o.deviceMajorMinor === migrateTarget);
    if (target === undefined || target.deviceRef === undefined) return;
    // The admission requirements re-derive from the target option's own
    // risks (defense beyond the disabled verb): an advanced/shared target
    // whose ticks are absent never reaches a wire call.
    const migrateTargetNeedsAdvanced = target.risks?.includes("ADVANCED_STORAGE_DEVICE") === true;
    const migrateTargetNeedsShared = target.risks?.includes("SHARED_DEVICE_ACCESS") === true;
    if (migrateTargetNeedsAdvanced && !migrateAdvanced) return;
    if (migrateTargetNeedsShared && !migrateShared) return;
    // The same destructive DOUBLE confirm as destroy: ① the space name
    // over the whole migrate chain (target format + copy + switch); ② the
    // TARGET device identity — the disk that gets erased is the target,
    // not the source, and that distinction is exactly what the retype
    // pins.
    const scopeConfirmed = await confirmDialog({
      tier: "strong",
      titleKey: "confirm.strong.title",
      message: t("storage.migrate.confirm.scope").replace("{name}", d.name),
      resourceName: d.name,
    });
    if (!scopeConfirmed) return;
    const deviceConfirmed = await confirmDialog({
      tier: "strong",
      titleKey: "confirm.strong.title",
      message: t("storage.migrate.confirm.device").replace("{device}", target.deviceMajorMinor ?? ""),
      resourceName: target.deviceMajorMinor ?? "",
    });
    if (!deviceConfirmed) return;
    const mine = ++migrateSeq;
    migrateBusy = true;
    migrateError = null;
    render();
    try {
      const row = await migrateStorageSpace(d.uid, {
        deviceMajorMinor: target.deviceMajorMinor ?? "",
        deviceRef: target.deviceRef,
        ...(target.expectedWwn !== undefined && target.expectedWwn !== ""
          ? { expectedWwn: target.expectedWwn }
          : {}),
        ...(target.expectedSerial !== undefined && target.expectedSerial !== ""
          ? { expectedSerial: target.expectedSerial }
          : {}),
        ...(target.expectedSizeBytes !== undefined
          ? { expectedSizeBytes: target.expectedSizeBytes }
          : {}),
        fsType: migrateFs,
        stagingMountPoint: `/srv/migrate-staging/${d.uid}`,
        ...(migrateTargetNeedsAdvanced ? { advancedStorage: migrateAdvanced } : {}),
        ...(migrateTargetNeedsShared ? { sharedOwnershipConfirmed: migrateShared } : {}),
      });
      if (mine !== migrateSeq) return;
      migrateOutcome = row;
      // The candidates are spent: a second migration needs a fresh plan
      // read (and a fresh look at what disks remain).
      migratePlan = null;
      migrateTarget = "";
      // 写后必观察: the binding switched — the space row re-reads.
      await loadSpaces();
    } catch (e) {
      if (mine !== migrateSeq) return;
      // Typed refusals verbatim: the destructive gate's four legs,
      // MIGRATION_WRITE_WINDOW_OPEN (source kept — the destructive
      // switch is refused), MIGRATION_VERIFY_FAILED, …
      migrateError = refuseOf(e);
    } finally {
      if (mine === migrateSeq) {
        migrateBusy = false;
        render();
      }
    }
  }

  /* --- space release (naslo-62zc, storage.go handleReleaseSpace) ---------- */
  /** 停止管理 entry: the panel states UP FRONT what release does and —
   * just as firmly — what it does NOT do (no data deletion, no erase, no
   * unmount). One strong confirm retypes the space name; the submit
   * carries If-Match = the entityVersion this detail view read. Success
   * answers {uid} only, so the panel's re-read is the outcome: the
   * detail shows the server's External row and the danger zone is gone
   * (写后必观察). A stale CAS comes back typed RESOURCE_VERSION_CONFLICT
   * — refusal on record, detail re-read brings B in, never a blind
   * retry (acceptBaseline precedent). */
  function renderReleasePanel(section: HTMLElement): void {
    const d = detail;
    if (d === null) return;
    const panel = el("div", { "data-testid": "storage-release-panel" });
    panel.append(el("h5", { "data-i18n": "storage.release.title" }, t("storage.release.title")));
    panel.append(el("p", { class: "settings-scope", "data-testid": "storage-release-scope",
      "data-i18n": "storage.release.scope" }, t("storage.release.scope")));
    if (releaseError !== null) panel.append(errorBox("storage-release-error", releaseError));
    // Same calm styling as the entry: the verb erases nothing, and the
    // strong confirm is the friction it deserves — no more, no less.
    const go = el("button", { type: "button", class: "settings-action",
      "data-testid": "storage-release-go", "data-i18n": "storage.release.go" },
    releaseBusy ? t("storage.create.working") : t("storage.release.go"));
    go.setAttribute("data-i18n", releaseBusy ? "storage.create.working" : "storage.release.go");
    go.disabled = releaseBusy;
    go.addEventListener("click", () => void submitRelease());
    panel.append(go);
    section.append(panel);
  }

  async function submitRelease(): Promise<void> {
    const d = detail;
    if (d === null || releaseBusy) return;
    // One strong confirm — the space name (NOT the destructive double
    // confirm: nothing is erased; overdressing the dialog would lie
    // about the verb). Cancel = zero wire verbs.
    const confirmed = await confirmDialog({
      tier: "strong",
      titleKey: "confirm.strong.title",
      message: t("storage.release.confirm").replace("{name}", d.name),
      resourceName: d.name,
    });
    if (!confirmed) return;
    releaseBusy = true;
    releaseError = null;
    render();
    try {
      await releaseStorageSpace(d.uid, d.entityVersion);
      // Success answers {uid} only: the current facts come from the
      // re-read — the External row on screen is the server's answer.
      notify(t("storage.release.done"));
      releaseBusy = false;
      await loadDetail(d.uid);
      await loadSpaces();
    } catch (e) {
      // The typed refusal is what happened to THIS submit; the detail
      // re-read brings the current version/state in (B). The refusal
      // stays on record until a new attempt. Transport failures (fetch
      // reject / bad JSON) fold the same way (refuseOf: INTERNAL +
      // String(e)) — the outcome is unverifiable, so the refusal stays
      // and the re-read is the observation.
      releaseError = refuseOf(e);
      releaseBusy = false;
      await loadDetail(d.uid);
    }
  }

  /* --- migration adjudication (naslo-62zc, storage_migrations.go) ---------- */
  /** 恢复判定 for the migrate panel's awaiting row: one strong confirm
   * retypes the MIGRATION UID — the exact ledger row being settled, an
   * irreversible verdict (terminal rows never revive). The 200 answer IS
   * the settled row projection, so rendering it is the observation; the
   * spaces row re-reads again because a COMMIT_UNCERTAIN switch may have
   * landed after the migrate call's own re-read. A typed refusal
   * (MIGRATION_NOT_ADJUDICABLE, OBSERVATION_STALE, …) renders verbatim
   * and the row stays exactly as it was — no pretended settlement. */
  async function submitAdjudicate(): Promise<void> {
    const d = detail;
    const row = migrateOutcome;
    if (d === null || adjudicateBusy || row === null) return;
    // Second lock behind the render gate: only an awaiting row is
    // adjudicable from this panel.
    if (row.outcome !== "UNCERTAIN" && row.outcome !== "COMMIT_UNCERTAIN") return;
    const confirmed = await confirmDialog({
      tier: "strong",
      titleKey: "confirm.strong.title",
      message: t("storage.adjudicate.confirm"),
      resourceName: row.uid,
    });
    if (!confirmed) return;
    adjudicateBusy = true;
    adjudicateError = null;
    render();
    try {
      const settled = await adjudicateStorageMigration(row.uid);
      // The verdict is IRREVERSIBLE and already effective server-side —
      // it must never be silently dropped. A same-space re-read (release/
      // baseline legs share this detail and are not modal vs this verb)
      // replaces the detail OBJECT mid-flight, so object identity is the
      // wrong guard: only a real view switch (another space's uid)
      // refuses to apply — and even then the busy flag is reset, never
      // left stuck working.
      if (detail?.uid !== d.uid) {
        adjudicateBusy = false;
        render();
        return;
      }
      migrateOutcome = settled;
      adjudicateBusy = false;
      render();
      await loadSpaces();
    } catch (e) {
      if (detail?.uid !== d.uid) {
        // The view moved on: the refusal belongs to the departed panel —
        // not applied across spaces, but the busy flag is still ours to
        // reset (no other reset path exists for it).
        adjudicateBusy = false;
        render();
        return;
      }
      // The refusal proved nothing — the row stays on screen as it was.
      adjudicateError = refuseOf(e);
      adjudicateBusy = false;
      render();
    }
  }

  /* --- shared builders ----------------------------------------------------- */
  /** The danger zone's panel state dies with the detail view it belongs
   * to — a row switch or back never carries a plan/anchor across spaces. */
  function resetDangerZone(): void {
    destroyOpen = false;
    destroyBusy = false;
    destroyPlan = null;
    destroyError = null;
    destroyOutcome = null;
    migrateOpen = false;
    migrateBusy = false;
    migratePlan = null;
    migrateTarget = "";
    migrateError = null;
    migrateOutcome = null;
    releaseOpen = false;
    releaseBusy = false;
    releaseError = null;
    adjudicateBusy = false;
    adjudicateError = null;
  }

  function backButton(): HTMLElement {
    const back = el("button", { type: "button", class: "settings-action",
      "data-testid": "storage-detail-back", "data-i18n": "settings.common.back" },
    t("settings.common.back"));
    back.addEventListener("click", () => {
      selected = null;
      detail = null;
      detailError = null;
      submitRefusal = null;
      resetDangerZone();
      render();
      void loadSpaces();
    });
    return back;
  }

  if (prototypeEnabled) {
    prototypeOn = registerStoragePrototype();
  }
  render();
  void loadSpaces();
  void loadDisks();
  void loadTopology();
}

/* --- module-level view helpers (pure, exported for tests) ------------------ */

export function driftCol(testid: string, heading: string, body: string): HTMLElement {
  const col = el("div", { class: "settings-driftcol", "data-testid": `storage-drift-col-${testid}` });
  col.append(
    el("div", { class: "settings-driftcolhead" }, heading),
    el("div", { class: "settings-mono", "data-testid": `storage-drift-value-${testid}` }, body),
  );
  return col;
}
