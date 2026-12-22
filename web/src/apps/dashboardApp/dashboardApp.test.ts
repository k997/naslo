/*
 * Dashboard App component tests (naslo-9fl; §5 rewrite pins, naslo-omsy).
 * Assertions bind data-testid only; expected copy comes from the main
 * catalog (en) — switching language never breaks a test; product data
 * (UPS condition words, sensor names, coverage words, notification
 * severities/titles, operation targets/error messages, server
 * refusal envelopes) is asserted VERBATIM. The api clients have their own
 * wire-pin tests; this file covers RENDERING over the §5 five-block
 * structure:
 *
 *   - structure: storage and health in the primary overview, with metrics
 *     and history following; shortcuts/tasks share the secondary rail;
 *   - fragment parity: every dashboard.* key resolves in BOTH locales;
 *   - NAS name: the recorded wizard identity, "(not set)" when skipped,
 *     the honest Unknown word + in-place retry when the face refuses;
 *   - big numbers come from SERVER values (cpu 12.5%; memory 37.5% from
 *     the server's own byte ledger + the aux bytes rows); an absent axis
 *     renders the "not observable" word, NEVER a zero;
 *   - network: link state gets a user label; interface names, addresses,
 *     routes, coverage and sourceErrs remain in the closed detail fold;
 *   - trend charts: fewer than five points or a range below one minute
 *     draws no curve; sufficient history carries its measured range, and
 *     same-length updates interpolate over the 200ms rAF window;
 *   - storage: space rows + drift badge, disk summary + coverage,
 *     deduped capacity total and a composition bar from server group
 *     shares (75%/25%); unobserved groups get no segment and the
 *     used-space caveat stays in details; the unwired 404 face renders
 *     the unavailable note without taking the block down;
 *   - tasks/notifications: row counts come from the server arrays, the
 *     six-state vocabulary labeled (interrupted its OWN state, mapped
 *     operation kinds get a user label with wire values in details),
 *     unread = readAt's absence sieved client-side with
 *     NO state filter on the wire.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  DASHBOARD_HIDDEN_BACKOFF_FACTOR,
  POLL_MS,
  operationStateLabel,
  renderDashboardApp,
} from "./dashboardApp.ts";
import { en, translate } from "../../i18n.ts";
import type { CatalogKey } from "../../i18n.ts";

/** The main catalog's dashboard.* section (merged back in naslo-7m82 ⑤). */
const DASHBOARD_COPY_KEYS = (Object.keys(en) as CatalogKey[]).filter((k) =>
  k.startsWith("dashboard."),
);
import { windowManager } from "../../wm/windowManager.ts";
import type { WindowRecord } from "../../wm/types.ts";
import { capabilitiesStore } from "../../store/capabilities.ts";
import { managerPath } from "../../api/managerPlane.ts";

const fetchMock = vi.fn<(input: unknown, init?: RequestInit) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

/** Routes a fetch call by path prefix (the dashboard's own fetches carry
 * query strings; the pins below match on the route literal). Re-routing
 * the same prefix REPLACES the earlier pin (later tests override). */
function route(prefix: string, status: number, body: unknown): void {
  routed = routed.filter((r) => r.prefix !== prefix);
  routed.push({
    prefix,
    match: (url: string) => url.startsWith(prefix),
    respond: () => jsonResponse(status, body),
  });
}

interface Routed {
  prefix: string;
  match: (url: string) => boolean;
  respond: () => Response | Promise<Response>;
}

let routed: Routed[] = [];

function callsTo(prefix: string) {
  return fetchMock.mock.calls.filter((c) => String(c[0]).startsWith(prefix));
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

function q(root: ParentNode, testid: string): HTMLElement {
  const node = root.querySelector<HTMLElement>(`[data-testid="${testid}"]`);
  if (node === null) throw new Error(`missing [data-testid="${testid}"]`);
  return node;
}

function summaryText(root: ParentNode, testid: string): string {
  const copy = q(root, testid).cloneNode(true) as HTMLElement;
  copy.querySelectorAll("details").forEach((details) => details.remove());
  return copy.textContent ?? "";
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  fetchMock.mockImplementation((input: unknown) => {
    const url = String(input);
    // Longest matching prefix wins — "/api/v1/status/history" must not
    // be captured by the "/api/v1/status" pin regardless of pin order.
    let best: Routed | undefined;
    for (const r of routed) {
      if (r.match(url) && (best === undefined || r.prefix.length > best.prefix.length)) best = r;
    }
    if (best !== undefined) return Promise.resolve(best.respond());
    return Promise.reject(new Error(`unrouted fetch: ${url}`));
  });
  routed = [];
  capabilitiesStore.getState().reset();
  setManagerAxes(true);
  installDefaults();
});

afterEach(() => {
  // renderDashboardApp is mounted directly with a synthetic record (it is
  // not registered in the desktop WM). Closing the store notifies those
  // instances so their five-second polling timer is torn down before the
  // jsdom document is discarded.
  windowManager.getState().closeAll();
  capabilitiesStore.getState().reset();
  vi.unstubAllGlobals();
});

const RECORD: WindowRecord = {
  id: "w1",
  appId: "dashboard",
  resourceKey: "",
  status: "normal",
  geometry: { x: 0, y: 0, w: 580, h: 640 },
  restoreGeometry: null,
  z: 1,
};

/* --- happy-path documents (one per read face) ----------------------------- */

const SETUP_DOC = {
  bootstrap: "ESTABLISHED",
  adminUid: "usr-1",
  adminName: "admin",
  nasName: { source: "SET", value: "boxy" },
  timezone: { source: "SET", value: "Asia/Shanghai" },
  network: { source: "SKIPPED" },
  storage: { source: "SET", value: "8:0" },
  storageSpace: { source: "SKIPPED" },
  completed: true,
  completedAt: "2026-10-01T00:00:00Z",
  updatedAt: "2026-10-01T00:00:00Z",
};

const SETUP_NAME_SKIPPED = {
  ...SETUP_DOC,
  nasName: { source: "SKIPPED" },
};

const STATUS_FULL = {
  collectedAt: "2026-10-08T00:30:00Z",
  cpuPercent: 12.5,
  mem: { totalBytes: 17179869184, availableBytes: 10737418240, usedBytes: 6442450944 },
  temps: [{ name: "thermal_zone0", type: "x86_pkg_temp", celsius: 45.5 }],
  disks: [],
  ups: { condition: "ON_BATTERY", onBattery: true, upsName: "ups-1" },
};

const STATUS_ABSENT_AXES = {
  collectedAt: "2026-10-08T00:30:00Z",
  temps: [] as unknown[],
  disks: [] as unknown[],
  notes: ["cpu: first sample, no baseline yet"],
};

/** Every sample carries both axes — each polyline draws one point per
 * sample (point count = history length). */
const HISTORY_DOC = {
  samples: [
    { collectedAt: "2026-10-08T00:00:00Z", cpuPercent: 7.5, mem: { totalBytes: 17179869184, availableBytes: 10737418240, usedBytes: 6442450944 } },
    { collectedAt: "2026-10-08T00:00:15Z", cpuPercent: 21.25, mem: { totalBytes: 17179869184, availableBytes: 9663676416, usedBytes: 7516192768 } },
    { collectedAt: "2026-10-08T00:00:30Z", cpuPercent: 30, mem: { totalBytes: 17179869184, availableBytes: 10737418240, usedBytes: 6442450944 } },
    { collectedAt: "2026-10-08T00:00:45Z", cpuPercent: 15, mem: { totalBytes: 17179869184, availableBytes: 11274289152, usedBytes: 5905580032 } },
    { collectedAt: "2026-10-08T00:01:00Z", cpuPercent: 7.5, mem: { totalBytes: 17179869184, availableBytes: 10737418240, usedBytes: 6442450944 } },
  ],
};

/** First sample carries NO axis — the polylines skip it (2 points), never
 * folding the absent sample into zero. */
const HISTORY_PARTIAL = {
  samples: [
    { collectedAt: "2026-10-08T00:00:00Z" },
    {
      collectedAt: "2026-10-08T00:00:15Z",
      cpuPercent: 21.25,
      mem: { totalBytes: 17179869184, availableBytes: 9663676416, usedBytes: 7516192768 },
    },
    {
      collectedAt: "2026-10-08T00:00:30Z",
      cpuPercent: 30,
      mem: { totalBytes: 17179869184, availableBytes: 10737418240, usedBytes: 6442450944 },
    },
    {
      collectedAt: "2026-10-08T00:00:45Z",
      cpuPercent: 10,
      mem: { totalBytes: 17179869184, availableBytes: 11274289152, usedBytes: 5905580032 },
    },
    {
      collectedAt: "2026-10-08T00:01:00Z",
      cpuPercent: 18,
      mem: { totalBytes: 17179869184, availableBytes: 10093173146, usedBytes: 7086690538 },
    },
    {
      collectedAt: "2026-10-08T00:01:15Z",
      cpuPercent: 11,
      mem: { totalBytes: 17179869184, availableBytes: 10737418240, usedBytes: 6442450944 },
    },
  ],
};

/** The reload target for the 200ms update-transition pin: SAME sample
 * count, different server values. */
const HISTORY_NEXT = {
  samples: [
    { collectedAt: "2026-10-08T00:01:15Z", cpuPercent: 10, mem: { totalBytes: 17179869184, availableBytes: 10737418240, usedBytes: 6442450944 } },
    { collectedAt: "2026-10-08T00:01:30Z", cpuPercent: 20, mem: { totalBytes: 17179869184, availableBytes: 10737418240, usedBytes: 6442450944 } },
    { collectedAt: "2026-10-08T00:01:45Z", cpuPercent: 90, mem: { totalBytes: 17179869184, availableBytes: 10737418240, usedBytes: 6442450944 } },
    { collectedAt: "2026-10-08T00:02:00Z", cpuPercent: 30, mem: { totalBytes: 17179869184, availableBytes: 10737418240, usedBytes: 6442450944 } },
    { collectedAt: "2026-10-08T00:02:15Z", cpuPercent: 40, mem: { totalBytes: 17179869184, availableBytes: 10737418240, usedBytes: 6442450944 } },
  ],
};

const HISTORY_EMPTY = { samples: [] };

const SPACES_DOC = {
  spaces: [
    {
      uid: "spc-1",
      name: "media",
      management: "Managed",
      availability: "Available",
      confirmedRevision: 3,
      observedRevision: 3,
      entityVersion: 7,
      drift: false,
      createdAt: "2026-10-01T00:00:00Z",
      updatedAt: "2026-10-01T00:00:00Z",
    },
    {
      uid: "spc-2",
      name: "vault",
      management: "External",
      availability: "Unknown",
      confirmedRevision: 1,
      observedRevision: 1,
      entityVersion: 2,
      drift: false,
      createdAt: "2026-10-01T00:00:00Z",
      updatedAt: "2026-10-01T00:00:00Z",
    },
    {
      uid: "spc-3",
      name: "drifty",
      management: "Managed",
      availability: "Available",
      confirmedRevision: 1,
      observedRevision: 2,
      entityVersion: 3,
      drift: true,
      createdAt: "2026-10-01T00:00:00Z",
      updatedAt: "2026-10-01T00:00:00Z",
    },
  ],
};

const DISKS_DOC = {
  scan: {
    scanId: "scan-1",
    bootId: "boot-1",
    coverage: "COMPLETE",
    fresh: true,
    startedAt: "2026-10-08T00:00:00Z",
    collectedAt: "2026-10-08T00:00:01Z",
    committedAt: "2026-10-08T00:00:02Z",
  },
  disks: [
    { majorMinor: "8:0", name: "sda", deviceType: "disk", sizeBytes: 21474836480, judgement: "BLANK", reasons: [] },
    { majorMinor: "8:16", name: "sdb", deviceType: "disk", sizeBytes: 21474836480, judgement: "IN_USE", reasons: ["fs"] },
  ],
};

const DISKS_UNSCANNED = { scan: null, disks: [] };

/** Two observed backend filesystem groups (75% + 25% of the deduped
 * total) and one unobserved group — the bar widths must come from the
 * server's byte share. */
const TOPOLOGY_DOC = {
  spaces: [],
  aggregate: {
    backendFsCount: 3,
    groups: [
      { fsUuid: "fs-aaa", spaceUids: ["spc-1"], bytesTotal: 1610612736, observed: true },
      { fsUuid: "fs-bbb", spaceUids: ["spc-2"], bytesTotal: 536870912, observed: true },
      { fsUuid: "fs-ccc", spaceUids: [], bytesTotal: 0, observed: false },
    ],
    totalBytes: 2147483648,
    unobservedFs: 1,
    unboundSpaces: 0,
  },
};

const NETWORK_DOC = {
  observation: {
    links: [
      {
        index: 1,
        name: "lo",
        flags: ["LOOPBACK", "UP"],
        state: "UNKNOWN",
        mtu: 65536,
        addresses: [],
      },
      {
        index: 2,
        name: "eth0",
        flags: ["UP"],
        state: "UP",
        mtu: 1500,
        addresses: [{ family: "inet", cidr: "192.168.1.10/24", scope: "global", dynamic: true }],
      },
    ],
    routes: [
      { default: true, via: "192.168.1.1", dev: "eth0", metric: 100 },
      { default: false, dst: "192.168.1.0/24", dev: "eth0", metric: 100 },
    ],
    coverage: "COMPLETE",
    observedAt: "2026-10-08T00:00:00Z",
  },
};

const NETWORK_EMPTY_LINKS = {
  observation: {
    links: [],
    routes: [],
    coverage: "PARTIAL",
    sourceErrs: { "netlink-list": "permission denied" },
    observedAt: "2026-10-08T00:00:00Z",
  },
};

const ALERTS_DOC = {
  notifications: [
    {
      uid: "ntf-1",
      kind: "ALERT",
      title: "Disk /dev/sdb SMART verdict changed",
      body: "healthPassed=false",
      severity: "CRITICAL",
      state: "UNREAD",
      attempts: 1,
      occurrences: 3,
      createdAt: "2026-10-08T00:10:00Z",
      updatedAt: "2026-10-08T00:10:00Z",
    },
  ],
  complete: false,
};

const ALERTS_EMPTY = { notifications: [], complete: true };

// naslo-cmaf: one page carrying BOTH read facts — readAt present (already
// read) and absent (unread). The panel must sieve client-side; the request
// must never carry a state=unread filter (the delivery-state axis refuses
// it with typed SCHEMA_INVALID).
const ALERTS_MIXED = {
  notifications: [
    {
      uid: "ntf-read",
      kind: "ALERT",
      title: "Already read record",
      body: "readAt present",
      severity: "INFO",
      state: "SENT",
      attempts: 1,
      occurrences: 1,
      readAt: "2026-10-08T00:11:00Z",
      createdAt: "2026-10-08T00:10:00Z",
      updatedAt: "2026-10-08T00:11:00Z",
    },
    {
      uid: "ntf-unread",
      kind: "ALERT",
      title: "Unread record",
      body: "readAt absent",
      severity: "WARNING",
      state: "SENT",
      attempts: 1,
      occurrences: 1,
      createdAt: "2026-10-08T00:12:00Z",
      updatedAt: "2026-10-08T00:12:00Z",
    },
  ],
  complete: true,
};

const OPS_DOC = {
  operations: [
    { uid: "op-1", kind: "RESTORE", target: "photos/", state: "queued", danger: "NORMAL", confirm: "NOT_REQUIRED", progressDone: 0, progressTotal: 0, createdAt: "2026-10-08T00:20:00Z", updatedAt: "2026-10-08T00:20:00Z" },
    { uid: "op-2", kind: "RESTORE", target: "docs/", state: "running", danger: "NORMAL", confirm: "NOT_REQUIRED", progressDone: 3, progressTotal: 10, createdAt: "2026-10-08T00:19:00Z", updatedAt: "2026-10-08T00:20:00Z" },
    { uid: "op-3", kind: "SNAPSHOT", target: "vault/", state: "succeeded", danger: "NORMAL", confirm: "NOT_REQUIRED", progressDone: 5, progressTotal: 5, createdAt: "2026-10-08T00:18:00Z", updatedAt: "2026-10-08T00:18:30Z" },
    { uid: "op-4", kind: "RESTORE", target: "media/", state: "failed", danger: "DANGEROUS", confirm: "CONFIRMED", progressDone: 1, progressTotal: 9, errorMessage: "target occupied: media/keep.txt", createdAt: "2026-10-08T00:17:00Z", updatedAt: "2026-10-08T00:17:40Z" },
    { uid: "op-5", kind: "SYNC", target: "backup/", state: "cancelled", danger: "NORMAL", confirm: "NOT_REQUIRED", progressDone: 0, progressTotal: 0, createdAt: "2026-10-08T00:16:00Z", updatedAt: "2026-10-08T00:16:10Z" },
    { uid: "op-6", kind: "BACKUP", target: "vault/", state: "interrupted", danger: "NORMAL", confirm: "NOT_REQUIRED", progressDone: 2, progressTotal: 8, createdAt: "2026-10-08T00:15:00Z", updatedAt: "2026-10-08T00:15:30Z" },
    { uid: "op-7", kind: "FUTURE_KIND", target: "x/", state: "transmogrified", danger: "NORMAL", confirm: "NOT_REQUIRED", progressDone: 0, progressTotal: 0, createdAt: "2026-10-08T00:14:00Z", updatedAt: "2026-10-08T00:14:00Z" },
  ],
  complete: true,
};

const OPS_EMPTY = { operations: [], complete: true };

const REFUSED = { error: { code: "NOT_FOUND", message: "route not wired in this assembly" } };

/** Installs the happy-path answer for every face (individual tests
 * re-route a specific prefix to override). */
function installDefaults(): void {
  route("/api/v1/setup", 200, SETUP_DOC);
  route("/api/v1/status/history", 200, HISTORY_DOC);
  // Manager-plane faces route through the manager prefix (api/
  // managerPlane.ts; the default fixture set is the combined
  // deployment — the manager module axes hold in beforeEach).
  route(managerPath("/api/v1/storage/topology"), 200, TOPOLOGY_DOC);
  route(managerPath("/api/v1/storage/spaces"), 200, SPACES_DOC);
  route(managerPath("/api/v1/storage/disks"), 200, DISKS_DOC);
  route("/api/v1/status", 200, STATUS_FULL);
  route(managerPath("/api/v1/network"), 200, NETWORK_DOC);
  route("/api/v1/notifications", 200, ALERTS_DOC);
  route("/api/v1/operations", 200, OPS_DOC);
}

/** The combined-deployment capability snapshot: the manager module
 * usable by an admin (the axes the storage/network blocks read). */
function setManagerAxes(usable: boolean): void {
  capabilitiesStore.setState({
    modules: usable
      ? { manager: { id: "manager", installed: true, enabled: true, available: true, permitted: true } }
      : {},
    loaded: true,
  });
}

function mount(): HTMLElement {
  return renderDashboardApp(RECORD);
}

/* --- §5 structure ------------------------------------------------------------ */

describe("dashboard §5 structure", () => {
  it("keeps storage and live metrics prominent, with health details and task rail available", () => {
    const root = mount();
    const ids = Array.from(root.querySelectorAll("section.dashboard-block")).map((s) =>
      s.getAttribute("data-testid"),
    );
    expect(ids).toEqual([
      "dashboard-metrics",
      "dashboard-storage",
      "dashboard-health",
      "dashboard-history",
      "dashboard-shortcuts",
      "dashboard-network",
      "dashboard-tasks",
    ]);
    expect(root.querySelector(".dashboard-primary")?.contains(q(root, "dashboard-metrics"))).toBe(true);
    expect(root.querySelector(".dashboard-primary")?.contains(q(root, "dashboard-storage"))).toBe(true);
    expect(root.querySelector(".dashboard-primary")?.contains(q(root, "dashboard-health"))).toBe(true);
    expect(root.querySelector(".dashboard-secondary")?.contains(q(root, "dashboard-shortcuts"))).toBe(true);
    expect(root.querySelector(".dashboard-secondary")?.contains(q(root, "dashboard-network"))).toBe(true);
    expect(root.querySelector(".dashboard-secondary")?.contains(q(root, "dashboard-tasks"))).toBe(true);
  });

  it("the key-services block is gone (services is not in §5's content list)", () => {
    const root = mount();
    expect(root.querySelector('[data-testid="dashboard-services"]')).toBeNull();
  });

  it("mounts under the registry contract: root testid app-dashboard-<id>", () => {
    const root = mount();
    expect(root.getAttribute("data-testid")).toBe("app-dashboard-w1");
  });
});

/* --- fragment parity -------------------------------------------------------- */

describe("dashboard i18n fragment", () => {
  it("every key resolves in both locales (parity by key set, non-empty values)", () => {
    expect(DASHBOARD_COPY_KEYS.length).toBeGreaterThan(0);
    for (const key of DASHBOARD_COPY_KEYS) {
      expect(en[key]).toBeTypeOf("string");
      expect(translate("en", key)).toBe(en[key]);
      expect((translate("zh", key) as string).length).toBeGreaterThan(0);
    }
  });

  it("zh is a real translation, not a lazy en copy (spot check)", () => {
    // Axis words like CPU/UPS are legitimately identical in both locales;
    // this check pins that the zh TABLE is a real translation where the
    // languages differ, without outlawing identical product words.
    for (const key of ["dashboard.reload", "dashboard.health.title", "dashboard.ops.state.interrupted"] as const) {
      expect(translate("zh", key)).not.toBe(translate("en", key));
    }
  });
});

/* --- §5 item 1: NAS name + system health ------------------------------------- */

describe("dashboard NAS name (setup face)", () => {
  it("renders the recorded wizard identity", async () => {
    const root = mount();
    await until(() => q(root, "dashboard-nas-name").textContent === "boxy", "nas name");
  });

  it("a skipped name renders the honest not-set word, never a guess", async () => {
    route("/api/v1/setup", 200, SETUP_NAME_SKIPPED);
    const root = mount();
    await until(
      () => q(root, "dashboard-nas-name").textContent === translate("en", "overview.identity.notSet"),
      "nas name not-set",
    );
  });

  it("a refused identity face renders Unknown + an in-place retry, never a fake name", async () => {
    route("/api/v1/setup", 500, { error: { code: "INTERNAL", message: "boom" } });
    const root = mount();
    await until(() => q(root, "dashboard-identity-error") !== undefined, "identity error");
    expect(q(root, "dashboard-nas-name").textContent).toBe("Unknown");
    // Recovery through the face's own retry.
    route("/api/v1/setup", 200, SETUP_DOC);
    q(root, "dashboard-identity-error-retry").dispatchEvent(new Event("click"));
    await until(() => q(root, "dashboard-nas-name").textContent === "boxy", "nas name after retry");
  });
});

describe("dashboard health block (§5 item 1)", () => {
  it("shows localized user-level health values and keeps the original fields in technical details", async () => {
    const root = mount();
    await until(() => q(root, "dashboard-collected-at").textContent!.length > 0, "collected at");
    const expectedLocalTime = new Intl.DateTimeFormat("en-US", {
      dateStyle: "medium",
      timeStyle: "short",
    }).format(new Date("2026-10-08T00:30:00Z"));
    expect(q(root, "dashboard-collected-at").textContent).toBe(expectedLocalTime);
    const summary = summaryText(root, "dashboard-health-summary");
    expect(summary).toContain("Device temperature");
    expect(summary).toContain("45.5 °C");
    expect(summary).toContain("Battery power");
    expect(summary).not.toContain("thermal_zone0");
    expect(summary).not.toContain("ON_BATTERY");
    expect(summary).not.toContain("true");
    expect(summary).not.toContain("2026-10-08T00:30:00Z");

    const details = q(root, "dashboard-health-details") as HTMLDetailsElement;
    expect(details.open).toBe(false);
    expect(q(details, "dashboard-health-raw-collected-at").textContent).toContain("2026-10-08T00:30:00Z");
    expect(q(details, "dashboard-health-raw-temp-name-0").textContent).toContain("thermal_zone0");
    expect(q(details, "dashboard-ups-condition").textContent).toContain("ON_BATTERY");
    expect(q(details, "dashboard-ups-battery").textContent).toContain("true");
    expect(q(details, "dashboard-ups-name").textContent).toContain("ups-1");
  });

  it("maps UPS condition and battery facts only when their semantics agree", async () => {
    route("/api/v1/status", 200, {
      ...STATUS_FULL,
      ups: { condition: "ONLINE", onBattery: true, upsName: "ups-contradictory" },
    });
    const root = mount();
    await until(() => q(root, "dashboard-ups-summary").textContent === translate("en", "dashboard.health.ups.unconfirmed"), "contradictory UPS state");
    expect(q(root, "dashboard-health-badge").getAttribute("data-tone")).toBe("unknown");
    expect(summaryText(root, "dashboard-health-summary")).not.toContain("ONLINE");
    expect(summaryText(root, "dashboard-health-summary")).not.toContain("true");
  });

  it("does not guess a user-level UPS state for an unknown enum", async () => {
    route("/api/v1/status", 200, {
      ...STATUS_FULL,
      ups: { condition: "FUTURE_CONDITION", onBattery: false, upsName: "ups-new" },
    });
    const root = mount();
    await until(() => q(root, "dashboard-ups-summary").textContent === translate("en", "dashboard.health.ups.unconfirmed"), "unknown UPS state");
    expect(q(root, "dashboard-health-badge").getAttribute("data-tone")).toBe("unknown");
    expect(summaryText(root, "dashboard-health-summary")).not.toContain("FUTURE_CONDITION");
    expect(q(root, "dashboard-ups-condition").textContent).toContain("FUTURE_CONDITION");
  });

  it("absent axes render the face's own absence words, never zeros", async () => {
    route("/api/v1/status", 200, STATUS_ABSENT_AXES);
    const root = mount();
    await until(() => q(root, "dashboard-temps-unavailable") !== undefined, "temps unavailable");
    expect(q(root, "dashboard-temps-unavailable").textContent).toBe(translate("en", "dashboard.health.temps.unavailable"));
    // No observation source means the status was not received; it does not
    // claim that a physical UPS is absent or disconnected.
    expect(q(root, "dashboard-ups-absent").textContent).toBe(translate("en", "dashboard.health.ups.unavailable"));
    expect(summaryText(root, "dashboard-health-summary")).toContain(translate("en", "dashboard.health.notes.summary"));
    expect(summaryText(root, "dashboard-health-summary")).not.toContain("cpu: first sample");
    const details = q(root, "dashboard-health-details") as HTMLDetailsElement;
    expect(q(details, "dashboard-note").textContent).toContain("cpu: first sample, no baseline yet");
  });

  it("a status refusal is shown once for health and shared by metrics, then recovers on retry", async () => {
    route("/api/v1/status", 409, { error: { code: "OBSERVATION_STALE", message: "no fresh observation yet" } });
    const root = mount();
    await until(() => q(root, "dashboard-health-error") !== undefined, "health error");
    // §I.2: the stable code maps to the localized message + action (the
    // SHARED refusal box's -message slot); the raw code+message stay in
    // the verbatim alert line + the details fold.
    expect(q(root, "dashboard-health-error-message").textContent).toBe(
      translate("en", "errmap.OBSERVATION_STALE.message"),
    );
    expect(q(root, "dashboard-health-error").textContent).toContain("OBSERVATION_STALE");
    // Health and metrics share this API. Keep one retry/details panel and
    // identify the shared dependency from the metrics card.
    expect(root.querySelector('[data-testid="dashboard-metrics-error"]')).toBeNull();
    expect(q(root, "dashboard-metrics-shared-error").textContent).toBe(
      translate("en", "dashboard.metrics.sharedUnavailable"),
    );
    expect(root.querySelectorAll('[data-testid="dashboard-health-error-retry"]')).toHaveLength(1);
    expect(q(root, "dashboard-storage").textContent).toContain("media");

    route("/api/v1/status", 200, STATUS_FULL);
    q(root, "dashboard-health-error-retry").dispatchEvent(new Event("click"));
    await until(() => q(root, "dashboard-cpu-value").textContent === "12.5%", "cpu after retry");
  });

  it("keeps an unwired health and network refusal visible on its own face", async () => {
    route("/api/v1/status", 404, REFUSED);
    route(managerPath("/api/v1/network"), 404, REFUSED);
    const root = mount();
    await until(() => q(root, "dashboard-health-error") !== undefined && q(root, "dashboard-network-error") !== undefined,
      "health and network refusals");

    expect(q(root, "dashboard-health-badge").getAttribute("data-tone")).toBe("unknown");
    expect(q(root, "dashboard-health-badge").getAttribute("data-i18n")).toBe(
      "dashboard.health.unconfirmed.short",
    );
    expect(q(root, "dashboard-network-rate-unobservable").hidden).toBe(true);
    expect(q(root, "dashboard-health-error-details-code").textContent).toContain("NOT_FOUND");
    expect(q(root, "dashboard-network-error-details-code").textContent).toContain("NOT_FOUND");
    expect(root.querySelector("[data-testid='dashboard-unavailable-summary']")).toBeNull();

    route("/api/v1/status", 200, STATUS_FULL);
    q(root, "dashboard-health-error-retry").dispatchEvent(new Event("click"));
    await until(() => q(root, "dashboard-cpu-value").textContent === "12.5%", "health face recovers");
  });
});

/* --- §5 item 2: live metrics (big numbers) ------------------------------------- */

describe("dashboard health badge (head)", () => {
  it("an explicit battery event is the bad tone — the only unhealthy claim", async () => {
    const root = mount();
    // STATUS_FULL carries ups ON_BATTERY: the domain's own health event.
    await until(() => q(root, "dashboard-cpu-value") !== undefined, "status answered");
    expect(q(root, "dashboard-health-badge").getAttribute("data-tone")).toBe("bad");
  });

  it("a clean snapshot (UPS online, no diagnostics notes) reads ok", async () => {
    route("/api/v1/status", 200, { ...STATUS_FULL, ups: { condition: "ONLINE", onBattery: false } });
    const root = mount();
    await until(() => q(root, "dashboard-cpu-value") !== undefined, "status answered");
    expect(q(root, "dashboard-health-badge").getAttribute("data-tone")).toBe("ok");
  });

  it("diagnostics notes on the snapshot keep the badge honest-unknown", async () => {
    route("/api/v1/status", 200, STATUS_ABSENT_AXES);
    const root = mount();
    await until(() => q(root, "dashboard-temps-unavailable") !== undefined, "status answered");
    expect(q(root, "dashboard-health-badge").getAttribute("data-tone")).toBe("unknown");
  });

  it("a refused status face keeps the badge unknown — no health word without an observation", async () => {
    route("/api/v1/status", 409, { error: { code: "OBSERVATION_STALE", message: "no fresh observation yet" } });
    const root = mount();
    await until(() => q(root, "dashboard-health-error") !== undefined, "status refusal");
    expect(q(root, "dashboard-health-badge").getAttribute("data-tone")).toBe("unknown");
  });
});

describe("dashboard metrics block (§5 item 2)", () => {
  it("the big numbers come from the server values", async () => {
    const root = mount();
    await until(() => q(root, "dashboard-cpu-value").textContent === "12.5%", "cpu value");
    // Memory: the percent is the ratio INSIDE the server's own mem
    // ledger (6442450944 / 17179869184 → 37.5%), the aux rows carry the
    // server's byte counts verbatim through formatSize.
    expect(q(root, "dashboard-mem-value").textContent).toBe("37.5%");
    expect(q(root, "dashboard-mem-total").textContent).toBe("16.0 GiB");
    expect(q(root, "dashboard-mem-used").textContent).toBe("6.0 GiB");
    expect(q(root, "dashboard-mem-available").textContent).toBe("10.0 GiB");
  });

  it("an absent axis renders the unobservable word, never a zero big number", async () => {
    route("/api/v1/status", 200, STATUS_ABSENT_AXES);
    const root = mount();
    await until(() => q(root, "dashboard-cpu-absent") !== undefined, "cpu absent");
    expect(q(root, "dashboard-cpu-absent").textContent).toBe(translate("en", "dashboard.health.unobservable"));
    expect(q(root, "dashboard-mem-absent").textContent).toBe(translate("en", "dashboard.health.unobservable"));
    expect(root.querySelector('[data-testid="dashboard-cpu-value"]')).toBeNull();
    expect(root.querySelector('[data-testid="dashboard-mem-value"]')).toBeNull();
  });

  it("the network group always carries the honest no-rate-plane note", async () => {
    const root = mount();
    // The note exists BEFORE the observation face answers — the absence
    // of a live-traffic data plane is a static fact, not a loading state.
    expect(q(root, "dashboard-network-rate-unobservable") !== null).toBe(true);
    expect(q(root, "dashboard-network-rate-unobservable").textContent).toBe(
      translate("en", "dashboard.network.rate.unobservable"),
    );
    await until(() => root.querySelectorAll('[data-testid="dashboard-network-link-row"]').length === 2, "link rows");
    expect(q(root, "dashboard-network-rate-unobservable") !== null).toBe(true);
    expect(q(root, "dashboard-network-rate-details").textContent).toBe(
      translate("en", "dashboard.network.rate.unobservable.details"),
    );
  });
});

/* --- network group (observation face) ------------------------------------------- */

describe("dashboard network observation", () => {
  it("renders links, default routes and the face's honesty fields verbatim", async () => {
    const root = mount();
    await until(() => root.querySelectorAll('[data-testid="dashboard-network-link-row"]').length === 2, "link rows");
    expect(q(root, "dashboard-network-status").textContent).toBe(
      translate("en", "dashboard.network.status.connected"),
    );
    expect(q(root, "dashboard-network-summary").textContent).not.toContain("eth0");
    expect(q(root, "dashboard-network-summary").textContent).not.toContain("192.168.");
    expect((q(root, "dashboard-network-details") as HTMLDetailsElement).open).toBe(false);
    const rows = root.querySelectorAll('[data-testid="dashboard-network-link-row"]');
    expect(rows[0]?.textContent).toContain("lo");
    expect(rows[1]?.querySelector('[data-testid="dashboard-network-link-addresses"]')?.textContent).toBe(
      "192.168.1.10/24",
    );
    expect(rows[0]?.querySelector('[data-testid="dashboard-network-link-addresses"]')?.textContent).toBe(
      translate("en", "dashboard.network.addresses.none"),
    );
    expect(root.querySelectorAll('[data-testid="dashboard-network-route-row"]').length).toBe(1);
    expect(q(root, "dashboard-network-route-row").textContent).toContain("192.168.1.1");
    expect(q(root, "dashboard-network-coverage").textContent).toContain("COMPLETE");
  });

  it("an empty link set and source errors render verbatim, not fabricated", async () => {
    route(managerPath("/api/v1/network"), 200, NETWORK_EMPTY_LINKS);
    const root = mount();
    await until(() => q(root, "dashboard-network-links-empty") !== undefined, "links empty");
    expect(q(root, "dashboard-network-links-empty").textContent).toBe(
      translate("en", "dashboard.network.links.empty"),
    );
    expect(q(root, "dashboard-network-routes-empty").textContent).toBe(
      translate("en", "dashboard.network.routes.empty"),
    );
    expect(q(root, "dashboard-network-source-err").textContent).toBe("netlink-list: permission denied");
    expect(q(root, "dashboard-network-coverage").textContent).toContain("PARTIAL");
    expect(q(root, "dashboard-network-summary").textContent).toContain(
      translate("en", "dashboard.network.status.partial"),
    );
    expect(q(root, "dashboard-network-summary").textContent).not.toContain("permission denied");
  });

  it("a network refusal renders in place with a retry", async () => {
    route(managerPath("/api/v1/network"), 500, { error: { code: "INTERNAL", message: "boom" } });
    const root = mount();
    await until(() => q(root, "dashboard-network-error") !== undefined, "network error");
    expect(q(root, "dashboard-network-error-message").textContent).toBe(
      translate("en", "errmap.INTERNAL.message"),
    );
  });

  it("the manage-network jump opens the network app via the wm", async () => {
    const openSpy = vi.spyOn(windowManager.getState(), "open");
    const root = mount();
    await until(() => q(root, "dashboard-network-link-row") !== undefined, "link rows");
    q(root, "dashboard-network-open-network").dispatchEvent(new Event("click"));
    expect(openSpy).toHaveBeenCalledWith("network");
    openSpy.mockRestore();
  });
});

/* --- §5 item 3: trend charts ------------------------------------------------------- */

describe("dashboard trend charts (§5 item 3)", () => {
  it("renders trend charts only after enough history and labels the actual time range", async () => {
    const root = mount();
    await until(
      () => root.querySelector('[data-testid="dashboard-history-cpu-chart"] polyline') !== null,
      "cpu chart",
    );
    const cpuPoints = q(root, "dashboard-history-cpu-chart").querySelector("polyline")!.getAttribute("points");
    const memPoints = q(root, "dashboard-history-mem-chart").querySelector("polyline")!.getAttribute("points");
    // Point count = history length (5 samples over a full minute).
    expect(cpuPoints?.trim().split(/\s+/)).toHaveLength(5);
    expect(memPoints?.trim().split(/\s+/)).toHaveLength(5);
    expect(q(root, "dashboard-history-cpu-legend").textContent).toBe(translate("en", "dashboard.history.cpu"));
    expect(q(root, "dashboard-history-mem-legend").textContent).toBe(translate("en", "dashboard.history.mem"));
    expect(q(root, "dashboard-history-cpu-chart").getAttribute("role")).toBe("img");
    expect(q(root, "dashboard-history-cpu-chart").getAttribute("aria-label")).toContain("0 to 100");
    expect(q(root, "dashboard-history-cpu-current").textContent).toBe("Current 12.5%");
    expect(q(root, "dashboard-history-mem-current").textContent).toBe("Current 37.5%");
    expect(q(root, "dashboard-history-cpu-range").textContent).toBe("Last 1 min · 5 samples");
    expect(q(root, "dashboard-history-mem-range").textContent).toBe("Last 1 min · 5 samples");
    expect(q(root, "dashboard-history-cpu").querySelectorAll(".dashboard-chart-axis span")).toHaveLength(3);
    expect(q(root, "dashboard-history-cpu").querySelector(".dashboard-chart-axis")?.textContent).toBe("100%50%0%");
  });

  it("samples without the axis are skipped, not folded to zero", async () => {
    route("/api/v1/status/history", 200, HISTORY_PARTIAL);
    const root = mount();
    await until(
      () => root.querySelector('[data-testid="dashboard-history-cpu-chart"] polyline') !== null,
      "cpu chart",
    );
    const cpuPoints = q(root, "dashboard-history-cpu-chart").querySelector("polyline")!.getAttribute("points");
    expect(cpuPoints?.trim().split(/\s+/)).toHaveLength(5);
  });

  it("keeps the current metrics without drawing a trend from too few nearby samples", async () => {
    route("/api/v1/status/history", 200, {
      samples: [
        { collectedAt: "2026-10-08T00:00:00Z", cpuPercent: 12, mem: { totalBytes: 1000, availableBytes: 600, usedBytes: 400 } },
        { collectedAt: "2026-10-08T00:00:15Z", cpuPercent: 12.2, mem: { totalBytes: 1000, availableBytes: 598, usedBytes: 402 } },
      ],
    });
    const root = mount();
    await until(() => q(root, "dashboard-history-insufficient") !== undefined, "insufficient history note");
    expect(root.querySelector('[data-testid="dashboard-history-cpu-chart"]')).toBeNull();
    expect(root.querySelector('[data-testid="dashboard-history-mem-chart"]')).toBeNull();
    expect(q(root, "dashboard-cpu-value").textContent).toBe("12.5%");
    expect(q(root, "dashboard-history-count").textContent).toBe("Last 15 sec · 2 samples");
  });

  it("does not substitute a historical value when the current metric is unavailable", async () => {
    route("/api/v1/status", 200, { ...STATUS_FULL, cpuPercent: undefined, mem: undefined });
    const root = mount();
    await until(() => q(root, "dashboard-history-cpu-chart") !== undefined, "historical CPU chart");
    expect(q(root, "dashboard-history-cpu-current").textContent).toBe(
      translate("en", "dashboard.history.currentUnavailable"),
    );
    expect(q(root, "dashboard-history-mem-current").textContent).toBe(
      translate("en", "dashboard.history.currentUnavailable"),
    );
    expect(root.querySelector("[data-testid='dashboard-cpu-value']")).toBeNull();
    expect(root.querySelector("[data-testid='dashboard-mem-value']")).toBeNull();
  });

  it("formats a non-round history range without rounding away its span", async () => {
    route("/api/v1/status/history", 200, {
      samples: [0, 15, 30, 45, 60, 75, 90].map((seconds, index) => ({
        collectedAt: new Date(Date.parse("2026-10-08T00:00:00Z") + seconds * 1000).toISOString(),
        cpuPercent: index * 5,
        mem: { totalBytes: 1000, availableBytes: 600, usedBytes: 400 },
      })),
    });
    const root = mount();
    await until(() => q(root, "dashboard-history-cpu-chart") !== undefined, "history chart");
    expect(q(root, "dashboard-history-cpu-range").textContent).toBe("Last 1 min 30 sec · 7 samples");
  });

  it("an empty ring renders its own honest note, never a flat line", async () => {
    route("/api/v1/status/history", 200, HISTORY_EMPTY);
    const root = mount();
    await until(() => q(root, "dashboard-history-empty") !== undefined, "history empty");
    expect(q(root, "dashboard-history-empty").textContent).toBe(translate("en", "dashboard.history.empty"));
    expect(root.querySelector('[data-testid="dashboard-history-cpu-chart"]')).toBeNull();
  });

  it("a same-length update interpolates to the new server values over the 200ms window", async () => {
    const root = mount();
    await until(
      () => root.querySelector('[data-testid="dashboard-history-cpu-chart"] polyline') !== null,
      "cpu chart",
    );
    const before = q(root, "dashboard-history-cpu-chart").querySelector("polyline")!.getAttribute("points");
    expect(before).toBe("0.00,21.35 25.00,18.32 50.00,16.40 75.00,19.70 100.00,21.35");

    // jsdom carries no rAF — stub it so the update-transition path is
    // exercised deterministically (a manual pump).
    const rafQueue: FrameRequestCallback[] = [];
    vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback): number => {
      rafQueue.push(cb);
      return rafQueue.length;
    });
    vi.stubGlobal("cancelAnimationFrame", () => {});

    route("/api/v1/status/history", 200, HISTORY_NEXT);
    q(root, "dashboard-reload").dispatchEvent(new Event("click"));
    await until(() => rafQueue.length > 0, "update rAF queued");
    // Pump: every queued frame answers with a timestamp past the 200ms
    // window, so the FIRST frame settles the final points (eased k = 1).
    let guard = 0;
    while (rafQueue.length > 0 && guard++ < 100) {
      const cbs = rafQueue.splice(0);
      for (const cb of cbs) cb(performance.now() + 1000);
    }
    const after = q(root, "dashboard-history-cpu-chart").querySelector("polyline")!.getAttribute("points");
    // Values remain on the true 0–100 band; no visual exaggeration.
    expect(after).toBe("0.00,20.80 25.00,18.60 50.00,3.20 75.00,16.40 100.00,14.20");
  });

  it("a history refusal stays in the shared notice with a retry", async () => {
    route("/api/v1/status/history", 500, { error: { code: "INTERNAL", message: "boom" } });
    const root = mount();
    await until(() => q(root, "dashboard-history-error") !== undefined, "history error");
    expect(q(root, "dashboard-history-error-message").textContent).toBe(
      translate("en", "errmap.INTERNAL.message"),
    );
    expect(q(root, "dashboard-history-error").closest(".dashboard-unavailable-details")).not.toBeNull();
    expect(q(root, "dashboard-history-unavailable").textContent).toBe(
      translate("en", "dashboard.sectionUnavailable"),
    );
    expect(q(root, "dashboard-history-slot").querySelector(".dashboard-refusal")).toBeNull();
  });

  it("summarizes status snapshot and history service failures once", async () => {
    route("/api/v1/status", 503, { error: { code: "INTERNAL", message: "status service unavailable" } });
    route("/api/v1/status/history", 503, { error: { code: "INTERNAL", message: "status service unavailable" } });
    const root = mount();
    await until(() => root.querySelectorAll(".dashboard-unavailable-item").length === 2, "shared status failures");

    expect(root.querySelectorAll("[data-testid='dashboard-unavailable-summary']")).toHaveLength(1);
    expect(root.querySelectorAll(".dashboard-refusal")).toHaveLength(2);
    expect(q(root, "dashboard-health-error").closest(".dashboard-unavailable-details")).not.toBeNull();
    expect(q(root, "dashboard-history-error").closest(".dashboard-unavailable-details")).not.toBeNull();
    expect(q(root, "dashboard-health-unavailable").textContent).toBe(translate("en", "dashboard.sectionUnavailable"));
    expect(q(root, "dashboard-history-unavailable").textContent).toBe(translate("en", "dashboard.sectionUnavailable"));
    expect(q(root, "dashboard-health-slot").querySelector(".dashboard-refusal")).toBeNull();
    expect(q(root, "dashboard-history-slot").querySelector(".dashboard-refusal")).toBeNull();
  });

  it("keeps the loading note while the face has not answered", () => {
    const pending = new Promise<Response>(() => {});
    routed = routed.filter((r) => !r.match("/api/v1/status/history"));
    routed.unshift({
      prefix: "/api/v1/status/history",
      match: (url: string) => url.startsWith("/api/v1/status/history"),
      respond: () => pending,
    });
    const root = mount();
    expect(q(root, "dashboard-history-loading").textContent).toBe(translate("en", "dashboard.loading"));
  });
});

/* --- §5 item 4: storage ---------------------------------------------------------------- */

describe("dashboard storage block (§5 item 4)", () => {
  it("renders space status labels, retains the wire value, and shows the drift badge", async () => {
    const root = mount();
    await until(() => root.querySelectorAll('[data-testid="dashboard-storage-space-row"]').length === 3, "space rows");
    const rows = root.querySelectorAll('[data-testid="dashboard-storage-space-row"]');
    expect(rows[0]?.textContent).toContain("media");
    // English keeps the frozen domain label readable as-is; the raw value
    // remains available for inspection independently of localized copy.
    expect(rows[1]?.textContent).toContain("Unknown");
    expect(rows[1]?.querySelector('[data-testid="dashboard-storage-space-management"]')?.getAttribute("data-management"))
      .toBe("External");
    expect(root.querySelectorAll('[data-testid="dashboard-storage-space-drift"]').length).toBe(1);
    expect(q(root, "dashboard-storage-disks-summary").textContent).toContain("2");
    expect(q(root, "dashboard-storage-disks-coverage").textContent).toContain(
      translate("en", "storage.disks.scan.status.complete"),
    );
  });

  it("maps partial scan coverage to a user-level label", async () => {
    route(managerPath("/api/v1/storage/disks"), 200, {
      scan: { coverage: "PARTIAL", fresh: true, errors: [] },
      disks: DISKS_DOC.disks,
    });
    const root = mount();
    await until(() => q(root, "dashboard-storage-disks-coverage").textContent?.includes(
      translate("en", "storage.disks.scan.status.partial"),
    ) ?? false, "localized partial scan state");
    expect(q(root, "dashboard-storage-disks-coverage").textContent).toContain("Scan incomplete");
    expect(q(root, "dashboard-storage-disks-coverage").textContent).not.toContain("PARTIAL");
  });

  it("capacity: labels a segmented composition bar and keeps usage caveats in technical details", async () => {
    const root = mount();
    await until(() =>
      q(root, "dashboard-storage-capacity-total") !== undefined &&
      q(root, "dashboard-storage-group-name")?.textContent === "media",
    "capacity total and friendly filesystem label");
    const total = q(root, "dashboard-storage-capacity-total");
    expect(total.textContent).toContain("2.0 GiB");
    expect(total.classList.contains("dashboard-capacity-value")).toBe(true);
    const groups = Array.from(root.querySelectorAll('[data-testid="dashboard-storage-group"]'));
    expect(groups).toHaveLength(3);
    expect(q(groups[0] as ParentNode, "dashboard-storage-group-name").textContent).toBe("media");
    const composition = q(root, "dashboard-storage-bar");
    expect(composition.getAttribute("role")).toBe("img");
    expect(composition.getAttribute("aria-label")).toContain("Capacity composition");
    expect(q(groups[0] as ParentNode, "dashboard-storage-group-share").textContent).toBe("75.0% of total");
    expect(q(groups[1] as ParentNode, "dashboard-storage-group-share").textContent).toBe("25.0% of total");
    const capacityDetails = root.querySelector<HTMLDetailsElement>(
      '[data-testid="dashboard-storage-capacity-details"]',
    );
    expect(capacityDetails?.open).toBe(false);
    expect(capacityDetails?.textContent).toContain("fs-aaa");
    expect(q(capacityDetails!, "dashboard-storage-usage-unobservable")).not.toBeNull();
    // The count of groups without a capacity observation (absence is not zero)
    // stays available without occupying the default summary.
    expect(q(capacityDetails!, "dashboard-storage-capacity-unobserved").textContent).toContain("1");
    // Observed groups: bytes remain verbatim; the segmented composition
    // uses each server group's share of the server total.
    expect(q(groups[0] as ParentNode, "dashboard-storage-group-bytes").textContent).toBe("1.5 GiB");
    const segments = Array.from(composition.querySelectorAll<HTMLElement>('[data-testid="dashboard-storage-bar-fill"]'));
    expect(segments).toHaveLength(2);
    expect(Number.parseFloat(segments[0]!.style.width)).toBe(75);
    expect(Number.parseFloat(segments[1]!.style.width)).toBe(25);
    const swatches = Array.from(root.querySelectorAll<HTMLElement>("[data-testid='dashboard-storage-capacity-swatch']"));
    expect(swatches).toHaveLength(2);
    expect(swatches.map((swatch) => swatch.dataset["segmentTone"])).toEqual(
      segments.map((segment) => segment.dataset["segmentTone"]),
    );
    expect(new Set(swatches.map((swatch) => swatch.dataset["segmentTone"])).size).toBe(2);
    // Unobserved group: the domain's word, with no invented bar segment.
    expect(q(groups[2] as ParentNode, "dashboard-storage-group-unobserved").textContent).toBe(
      translate("en", "dashboard.storage.capacity.groupUnavailable"),
    );
    expect(groups[2]?.querySelector('[data-testid="dashboard-storage-bar-fill"]')).toBeNull();
  });

  it("a group holding most of the deduped total remains a neutral composition segment", async () => {
    route(managerPath("/api/v1/storage/topology"), 200, {
      spaces: [],
      aggregate: {
        backendFsCount: 1,
        groups: [{ fsUuid: "fs-big", spaceUids: ["spc-1"], bytesTotal: 1932735284, observed: true }],
        totalBytes: 2147483648,
        unobservedFs: 0,
        unboundSpaces: 0,
      },
    });
    const root = mount();
    await until(() => q(root, "dashboard-storage-bar-fill") !== undefined, "bar fill");
    // 1.8 GiB / 2 GiB → 90%; a large capacity share is not an error state.
    expect(Number.parseFloat(q(root, "dashboard-storage-bar-fill").style.width)).toBeCloseTo(90, 1);
    expect(q(root, "dashboard-storage-bar-fill").classList.contains("dashboard-barfill-high")).toBe(false);
    expect(q(root, "dashboard-storage-group-share").textContent).toBe("90.0% of total");
  });

  it("labels tiny positive shares without rounding them to zero", async () => {
    route(managerPath("/api/v1/storage/topology"), 200, {
      spaces: [],
      aggregate: {
        backendFsCount: 2,
        groups: [
          { fsUuid: "fs-tiny", spaceUids: ["spc-tiny"], bytesTotal: 1, observed: true },
          { fsUuid: "fs-large", spaceUids: ["spc-large"], bytesTotal: 10_000, observed: true },
        ],
        totalBytes: 10_001,
        unobservedFs: 0,
        unboundSpaces: 0,
      },
    });
    const root = mount();
    await until(() => q(root, "dashboard-storage-group-share").textContent !== "", "tiny capacity share");
    expect(q(root, "dashboard-storage-group-share").textContent).toBe("Less than 0.1% of total");
    expect(q(root, "dashboard-storage-group-share").textContent).not.toContain("0.0%");
    expect(q(root, "dashboard-storage-bar").getAttribute("aria-label")).toContain("Less than 0.1%");
    expect(q(root, "dashboard-storage-bar-fill").style.width).not.toBe("0%");
  });

  it("does not present a zero aggregate as confirmed capacity", async () => {
    route(managerPath("/api/v1/storage/topology"), 200, {
      spaces: [],
      aggregate: { backendFsCount: 0, groups: [], totalBytes: 0, unobservedFs: 0, unboundSpaces: 0 },
    });
    const root = mount();
    await until(() => q(root, "dashboard-storage-capacity-total").textContent === translate("en", "dashboard.storage.capacity.totalUnavailable"), "unconfirmed capacity total");
    expect(root.querySelector("[data-testid='dashboard-storage-bar']")).toBeNull();
    expect(q(root, "dashboard-storage-composition-unavailable").textContent).toBe(
      translate("en", "dashboard.storage.capacity.shareUnavailable"),
    );
  });

  it("no settled disk scan renders the honest empty note", async () => {
    route(managerPath("/api/v1/storage/disks"), 200, DISKS_UNSCANNED);
    const root = mount();
    await until(() => q(root, "dashboard-storage-disks-empty") !== undefined, "disks empty");
    expect(q(root, "dashboard-storage-disks-empty").textContent).toBe(
      translate("en", "dashboard.storage.disks.empty"),
    );
  });

  it("an unwired topology face shows its refusal and retry without failing the block", async () => {
    route(managerPath("/api/v1/storage/topology"), 404, REFUSED);
    const root = mount();
    await until(() => q(root, "dashboard-storage-capacity-unavailable") !== undefined, "capacity unavailable");
    expect(q(root, "dashboard-storage-capacity-unavailable").textContent).toContain(
      translate("en", "dashboard.storage.capacity.unavailable"),
    );
    expect(q(root, "dashboard-storage-capacity-unavailable").textContent).not.toContain("NOT_FOUND");
    expect(q(root, "dashboard-storage-capacity-unavailable").textContent).not.toContain(
      "route not wired in this assembly",
    );
    expect(q(root, "dashboard-storage-capacity-error").closest(".naslo-refusal")?.getAttribute("role")).toBe("alert");
    const details = q(root, "dashboard-storage-capacity-error-details") as HTMLDetailsElement;
    expect(details.open).toBe(false);
    expect(q(root, "dashboard-storage-capacity-error-details-code").textContent).toContain("NOT_FOUND");
    expect(q(root, "dashboard-storage-capacity-error-details-message").textContent).toContain(
      "route not wired in this assembly",
    );
    // No bars anywhere (nothing was observed — no fabricated geometry).
    expect(root.querySelector('[data-testid="dashboard-storage-bar"]')).toBeNull();
    // The spaces and disks faces of the SAME block stay up.
    expect(q(root, "dashboard-storage-disks-summary").textContent).toContain("2");
    expect(q(root, "dashboard-storage-space-row").textContent).toContain("media");
  });

  it("keeps optional endpoint refusals visible in their own cards with retries", async () => {
    route("/api/v1/status/history", 404, REFUSED);
    route(managerPath("/api/v1/storage/topology"), 404, REFUSED);
    route(managerPath("/api/v1/network"), 404, REFUSED);
    const root = mount();
    await until(() => q(root, "dashboard-history-error") !== undefined &&
      q(root, "dashboard-storage-capacity-error") !== undefined &&
      q(root, "dashboard-network-error") !== undefined, "optional errors rendered");

    expect(root.querySelector("[data-testid='dashboard-unavailable-summary']")).toBeNull();
    for (const testid of ["dashboard-history-error", "dashboard-storage-capacity-error", "dashboard-network-error"]) {
      const raw = q(root, testid);
      const face = raw.closest<HTMLElement>(".naslo-refusal")!;
      expect(face.getAttribute("role")).toBe("alert");
      expect(face.querySelector(".naslo-refusal-details")?.getAttribute("open")).toBeNull();
      expect(face.querySelector(".dashboard-error-retry")).not.toBeNull();
      expect(raw.textContent).toContain("NOT_FOUND");
    }
  });

  it("is jump-only: the storage block's one button deep-links the unified Settings host's storage tab via the wm (naslo-occ4i; was the retired manager-settings host pre-unification)", async () => {
    const openSpy = vi.spyOn(windowManager.getState(), "open");
    const root = mount();
    await until(() => q(root, "dashboard-storage-space-row") !== undefined, "space rows");
    const buttons = Array.from(root.querySelectorAll<HTMLButtonElement>('[data-testid="dashboard-storage"] button'));
    expect(buttons.map((b) => b.getAttribute("data-testid"))).toEqual(["dashboard-storage-open-settings"]);
    q(root, "dashboard-storage-open-settings").dispatchEvent(new Event("click"));
    expect(openSpy).toHaveBeenCalledWith("settings", { resourceKey: "storage" });
    openSpy.mockRestore();
  });
});

/* --- naslo-rpjx Phase 3: manager-module gating ------------------------------------------- */

describe("dashboard manager-module gating (naslo-rpjx Phase 3)", () => {
  it("core-only deployments render the content home without the storage/network blocks", async () => {
    setManagerAxes(false);
    const root = mount();
    await until(() => q(root, "dashboard-cpu-value") !== undefined, "core faces settle");
    expect(root.querySelector('[data-testid="dashboard-storage"]')).toBeNull();
    expect(root.querySelector('[data-testid="dashboard-network"]')).toBeNull();
    // The content faces keep their structure: shortcuts + tasks stay.
    expect(q(root, "dashboard-shortcuts")).not.toBeNull();
    expect(q(root, "dashboard-tasks")).not.toBeNull();
  });

  it("core-only deployments make NO manager-plane fetches (no refused calls, no invented state)", async () => {
    setManagerAxes(false);
    const managerFetches: string[] = [];
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url.startsWith("/api/v1/manager/")) managerFetches.push(url);
      throw new Error(`unrouted fetch: ${url}`);
    });
    mount();
    await new Promise((resolve) => setTimeout(resolve, 20));
    expect(managerFetches).toEqual([]);
  });

  it("a manager module appearing mid-session adds the blocks and starts the reads once", async () => {
    setManagerAxes(false);
    const root = mount();
    await until(() => q(root, "dashboard-cpu-value") !== undefined, "core faces settle");
    expect(root.querySelector('[data-testid="dashboard-storage"]')).toBeNull();
    setManagerAxes(true);
    await until(() => root.querySelector('[data-testid="dashboard-storage"]') !== null, "storage block after flip");
    expect(q(root, "dashboard-network")).not.toBeNull();
    await until(() => q(root, "dashboard-storage-space-row") !== undefined, "space rows after flip");
  });
});

/* --- §5 item 5: tasks + notifications ---------------------------------------------------- */

describe("dashboard tasks block (§5 item 5)", () => {
  it("recent tasks: one row per server row, six states labeled, interrupted its OWN state", async () => {
    const root = mount();
    await until(() => root.querySelectorAll('[data-testid="dashboard-op-row"]').length === 7, "op rows");
    const states = Array.from(root.querySelectorAll('[data-testid="dashboard-op-state"]'));
    const labels = states.map((s) => s.textContent);
    expect(labels).toEqual([
      translate("en", "dashboard.ops.state.queued"),
      translate("en", "dashboard.ops.state.running"),
      translate("en", "dashboard.ops.state.succeeded"),
      translate("en", "dashboard.ops.state.failed"),
      translate("en", "dashboard.ops.state.cancelled"),
      // interrupted is NOT folded into failed — its own word, its own label.
      translate("en", "dashboard.ops.state.interrupted"),
      // A word outside the frozen six renders verbatim (never invented).
      "transmogrified",
    ]);
    const rows = Array.from(root.querySelectorAll('[data-testid="dashboard-op-row"]'));
    expect((rows[5] as HTMLElement).getAttribute("data-state")).toBe("interrupted");
    expect(q(rows[1] as ParentNode, "dashboard-op-progress").textContent).toBe("3/10");
    // queued/total=0 rows carry no progress (0/0 is not a fact).
    expect(rows[0]?.querySelector('[data-testid="dashboard-op-progress"]')).toBeNull();
    expect(q(rows[3] as ParentNode, "dashboard-op-error").textContent).toBe("target occupied: media/keep.txt");
    // naslo-9o28c (running 进度): a live row's done/total rides beside the
    // state chip (queued too); uncertain/interrupted/terminal rows get
    // none — the collapsed details keep their copy.
    expect(q(rows[1] as ParentNode, "dashboard-op-progress-inline").textContent).toBe("3/10");
    expect(rows[0]?.querySelector('[data-testid="dashboard-op-progress-inline"]')).toBeNull();
    expect(rows[5]?.querySelector('[data-testid="dashboard-op-progress-inline"]')).toBeNull();
    expect(rows[2]?.querySelector('[data-testid="dashboard-op-progress-inline"]')).toBeNull();
    // naslo-9o28c (操作行时间本地化): every row carries a coarse relative
    // age for its creation moment (expected computed with the same
    // catalog word over the fixture's fixed timestamps; the elapsed time
    // from 2026-10-08 to now dwarfs a day, so the day bucket is stable).
    const expectedAge = translate("en", "dashboard.time.days-ago").replace(
      "{n}",
      String(Math.floor((Date.now() - Date.parse("2026-10-08T00:19:00Z")) / 60000 / 60 / 24)),
    );
    expect(q(rows[1] as ParentNode, "dashboard-op-created").textContent).toBe(expectedAge);
  });

  it("shows familiar task names while keeping wire operation kinds in details", async () => {
    route("/api/v1/operations", 200, {
      operations: [
        { uid: "backup", kind: "protection.backup.run", target: "照片归档/", state: "running", danger: "NORMAL", confirm: "NOT_REQUIRED", progressDone: 68, progressTotal: 100, createdAt: "2026-10-08T00:00:00Z", updatedAt: "2026-10-08T00:00:30Z" },
        { uid: "snapshot", kind: "protection.snapshot.create", target: "家庭资料/", state: "succeeded", danger: "NORMAL", confirm: "NOT_REQUIRED", progressDone: 1, progressTotal: 1, createdAt: "2026-10-08T00:00:00Z", updatedAt: "2026-10-08T00:00:30Z" },
        { uid: "future", kind: "plugin.internal.maintenance.v2", target: "NAS", state: "queued", danger: "NORMAL", confirm: "NOT_REQUIRED", progressDone: 0, progressTotal: 0, createdAt: "2026-10-08T00:00:00Z", updatedAt: "2026-10-08T00:00:30Z" },
      ],
      complete: true,
    });
    const root = mount();
    await until(() => root.querySelectorAll('[data-testid="dashboard-op-row"]').length === 3, "mapped task rows");
    const rows = root.querySelectorAll('[data-testid="dashboard-op-row"]');
    expect(q(rows[0] as ParentNode, "dashboard-op-kind").textContent).toBe("Backup");
    expect(q(rows[0] as ParentNode, "dashboard-op-target").textContent).toBe("照片归档/");
    expect(q(rows[0] as ParentNode, "dashboard-op-kind-technical").textContent).toBe("protection.backup.run");
    expect((q(rows[0] as ParentNode, "dashboard-op-details") as HTMLDetailsElement).open).toBe(false);
    expect(q(rows[1] as ParentNode, "dashboard-op-kind").textContent).toBe("Create snapshot");
    expect(q(rows[2] as ParentNode, "dashboard-op-kind").textContent).toBe(
      translate("en", "dashboard.ops.kind.other"),
    );
    expect(q(rows[2] as ParentNode, "dashboard-op-kind").textContent).not.toContain("plugin.internal");
    expect(q(rows[2] as ParentNode, "dashboard-op-kind-technical").textContent).toBe("plugin.internal.maintenance.v2");
  });

  it("asks the wire for the small page and renders the honest empty note", async () => {
    route("/api/v1/operations", 200, OPS_EMPTY);
    const root = mount();
    await until(() => q(root, "dashboard-ops-empty") !== undefined, "ops empty");
    expect(q(root, "dashboard-ops-empty").textContent).toBe(translate("en", "dashboard.ops.empty"));
    const opCalls = callsTo("/api/v1/operations");
    expect(String(opCalls[0]![0])).toBe("/api/v1/operations?limit=8");
  });

  it("notifications: only the readAt-absent rows, no state filter on the wire (naslo-cmaf)", async () => {
    route("/api/v1/notifications", 200, ALERTS_MIXED);
    const root = mount();
    await until(() => q(root, "dashboard-alert-row") !== undefined, "alert row");
    const notifCalls = fetchMock.mock.calls.filter((c) => String(c[0]).startsWith("/api/v1/notifications"));
    expect(String(notifCalls[0]![0])).toBe("/api/v1/notifications?limit=100");
    const rows = Array.from(root.querySelectorAll('[data-testid="dashboard-alert-row"]'));
    // Row count comes from the server array AFTER the read sieve: one
    // unread row, not two records, not a fabricated zero.
    expect(rows).toHaveLength(1);
    expect((rows[0] as HTMLElement).getAttribute("data-notification-uid")).toBe("ntf-unread");
    expect(q(root, "dashboard-alert-severity").textContent).toBe("WARNING");
    // Complete page, nothing sliced away → no truncation note.
    expect(root.querySelector('[data-testid="dashboard-alerts-more"]')).toBeNull();
  });

  it("notifications: the default page carries severity/title/occurrences and the truncation note", async () => {
    const root = mount();
    await until(() => q(root, "dashboard-alert-row") !== undefined, "alert row");
    expect(q(root, "dashboard-alert-severity").textContent).toBe("CRITICAL");
    expect(q(root, "dashboard-alert-title").textContent).toBe("Disk /dev/sdb SMART verdict changed");
    expect(q(root, "dashboard-alert-occurrences").textContent).toBe("×3");
    // naslo-9o28c (通知行时间本地化): the arrival moment renders in the
    // user's locale/zone, not raw RFC3339 — expected computed through the
    // same authoritative Intl shape (en-US, medium date + short time).
    expect(q(root, "dashboard-alert-created").textContent).toBe(
      new Intl.DateTimeFormat("en-US", { dateStyle: "medium", timeStyle: "short" })
        .format(Date.parse("2026-10-08T00:10:00Z")),
    );
    expect(q(root, "dashboard-alerts-more").textContent).toBe(translate("en", "dashboard.alerts.more"));
  });

  it("no unread alerts renders the honest empty note", async () => {
    route("/api/v1/notifications", 200, ALERTS_EMPTY);
    const root = mount();
    await until(() => q(root, "dashboard-alerts-empty") !== undefined, "alerts empty");
    expect(q(root, "dashboard-alerts-empty").textContent).toBe(translate("en", "dashboard.alerts.empty"));
  });

  it("an alerts refusal renders in place with a retry", async () => {
    route("/api/v1/notifications", 404, REFUSED);
    const root = mount();
    await until(() => q(root, "dashboard-alerts-error") !== undefined, "alerts error");
    expect(q(root, "dashboard-alerts-error-message").textContent).toBe(
      translate("en", "dashboard.data.unavailable"),
    );
  });

  it("one shared tasks/alerts refusal shows one message and one retry", async () => {
    route("/api/v1/operations", 404, REFUSED);
    route("/api/v1/notifications", 404, REFUSED);
    const root = mount();
    await until(() => q(root, "dashboard-tasks-shared-error") !== undefined, "shared tasks refusal");
    expect(q(root, "dashboard-tasks-shared-error-message").textContent).toBe(
      translate("en", "dashboard.data.unavailable"),
    );
    expect(root.querySelector('[data-testid="dashboard-ops-error"]')).toBeNull();
    expect(root.querySelector('[data-testid="dashboard-alerts-error"]')).toBeNull();
    expect((q(root, "dashboard-ops-slot") as HTMLElement).hidden).toBe(false);
    expect((q(root, "dashboard-alerts-slot") as HTMLElement).hidden).toBe(true);
    const operationCallsBefore = callsTo("/api/v1/operations").length;
    const notificationCallsBefore = callsTo("/api/v1/notifications").length;
    q(root, "dashboard-tasks-shared-error-retry").dispatchEvent(new Event("click"));
    await until(
      () => callsTo("/api/v1/operations").length > operationCallsBefore
        && callsTo("/api/v1/notifications").length > notificationCallsBefore,
      "both reads retried",
    );
  });

  it("operationStateLabel maps the frozen six and falls back verbatim", () => {
    expect(operationStateLabel("queued")).toBe(translate("en", "dashboard.ops.state.queued"));
    expect(operationStateLabel("running")).toBe(translate("en", "dashboard.ops.state.running"));
    expect(operationStateLabel("succeeded")).toBe(translate("en", "dashboard.ops.state.succeeded"));
    expect(operationStateLabel("failed")).toBe(translate("en", "dashboard.ops.state.failed"));
    expect(operationStateLabel("cancelled")).toBe(translate("en", "dashboard.ops.state.cancelled"));
    expect(operationStateLabel("interrupted")).toBe(translate("en", "dashboard.ops.state.interrupted"));
    expect(operationStateLabel("interrupted")).not.toBe(translate("en", "dashboard.ops.state.failed"));
    expect(operationStateLabel("some-future-word")).toBe("some-future-word");
  });
});

/* --- shell integration ------------------------------------------------------------------------- */

describe("dashboard shell integration", () => {
  it("the head reload refires the read faces", async () => {
    const root = mount();
    await until(() => q(root, "dashboard-cpu-value") !== undefined, "first render");
    const before = callsTo("/api/v1/status").length;
    expect(before).toBeGreaterThan(0);
    q(root, "dashboard-reload").dispatchEvent(new Event("click"));
    await until(() => callsTo("/api/v1/status").length > before, "reload refetch");
    // The identity face rides the same reload.
    await until(() => callsTo("/api/v1/setup").length > 1, "setup refetch");
  });
});

/* --- live re-poll (naslo-l7g4: the panelPoll convergence) ------------------
 *
 * The Dashboard was the LAST polling face still on a raw 5s setInterval
 * (taskCenter / notificationCenter / mediaApp admin scan already run the
 * shared ui/panelPoll.ts chain). Pin: the visible cadence keeps blocks
 * 2/3 live, hidden ticks SKIP their fetches through the backed-off
 * window, and the visibilitychange leg refreshes immediately on return.
 * -------------------------------------------------------------------------- */

describe("dashboard live re-poll (naslo-l7g4)", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });
  afterEach(() => {
    // Tear the mounted instance down under the same fake clock (the
    // poll loop's timer must leave with the window), then restore.
    windowManager.getState().closeAll();
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  /** Exact-path fetch counter — callsTo("/api/v1/status") would also
   * count the history reads (prefix match). */
  const exactCalls = (path: string): number =>
    fetchMock.mock.calls.filter((c) => String(c[0]) === path).length;

  it("re-reads status+history on the 5s cadence while visible", async () => {
    mount();
    await vi.advanceTimersByTimeAsync(0); // initial mount reads settle
    const s0 = exactCalls("/api/v1/status");
    const h0 = exactCalls("/api/v1/status/history");
    expect(s0).toBe(1); // sanity: the mount read fired exactly once
    expect(h0).toBe(1);
    await vi.advanceTimersByTimeAsync(POLL_MS);
    expect(exactCalls("/api/v1/status")).toBe(s0 + 1);
    expect(exactCalls("/api/v1/status/history")).toBe(h0 + 1);
  });

  it("hidden ticks skip their fetches; re-visible refreshes immediately, then resumes the cadence", async () => {
    mount();
    await vi.advanceTimersByTimeAsync(0);
    const s0 = exactCalls("/api/v1/status");
    const h0 = exactCalls("/api/v1/status/history");
    // Tab switched away: the pending tick skips its work and reschedules
    // at the backed-off delay — one open cadence AND the full backoff
    // window bring no new reads.
    const hiddenSpy = vi.spyOn(document, "hidden", "get").mockReturnValue(true);
    await vi.advanceTimersByTimeAsync(POLL_MS * 2);
    expect(exactCalls("/api/v1/status")).toBe(s0);
    await vi.advanceTimersByTimeAsync(POLL_MS * DASHBOARD_HIDDEN_BACKOFF_FACTOR);
    expect(exactCalls("/api/v1/status")).toBe(s0);
    expect(exactCalls("/api/v1/status/history")).toBe(h0);
    // Back visible: the visibilitychange leg refreshes immediately …
    hiddenSpy.mockRestore();
    document.dispatchEvent(new Event("visibilitychange"));
    await vi.advanceTimersByTimeAsync(0);
    expect(exactCalls("/api/v1/status")).toBe(s0 + 1);
    expect(exactCalls("/api/v1/status/history")).toBe(h0 + 1);
    // … and the visible cadence resumes from there.
    await vi.advanceTimersByTimeAsync(POLL_MS);
    expect(exactCalls("/api/v1/status")).toBe(s0 + 2);
  });

  it("closing the window tears the poll loop down (no fetch past teardown)", async () => {
    mount();
    await vi.advanceTimersByTimeAsync(0);
    windowManager.getState().closeAll();
    const atClose = exactCalls("/api/v1/status");
    await vi.advanceTimersByTimeAsync(POLL_MS * (1 + DASHBOARD_HIDDEN_BACKOFF_FACTOR));
    document.dispatchEvent(new Event("visibilitychange"));
    await vi.advanceTimersByTimeAsync(POLL_MS);
    expect(exactCalls("/api/v1/status")).toBe(atClose);
  });
});
