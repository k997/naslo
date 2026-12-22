/*
 * System Overview component tests (naslo-53j.6). Assertions bind
 * data-testid only; expected copy comes from the en catalog; product
 * data (timestamps, UPS condition words, sensor names, dispute reasons,
 * diagnostics notes, server refusal text) is asserted VERBATIM. The api
 * clients have their own wire-pin tests (api/status.test.ts,
 * api/services.test.ts); this file covers the RENDERING over four read
 * faces:
 *
 *   - identity: NAS name/timezone from the wizard state verbatim, an
 *     unset step as "(not set)", and the registered face gap (no
 *     hostname/version face) as the scope note — never invented rows;
 *   - health: CPU/memory readings, the sample-absence vocabulary (nil
 *     cpu/mem → "not observable", empty temps → "no sensors", nil ups →
 *     "no UPS source"), temps and UPS verbatim, diagnostics notes
 *     verbatim;
 *   - storage: the capacity fold is CLOSED by default and opens on
 *     demand; the aggregate numbers are the server's deduped projection
 *     verbatim (formatSize presentation only); an unwired face (404)
 *     renders the honest unavailability note verbatim;
 *   - services: registry rows verbatim including a disputed identity's
 *     reason, plus the registry-vs-live-state scope note;
 *   - typed refusals (OBSERVATION_STALE among them) render in place
 *     verbatim, per section, without taking the other sections down.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderOverviewView, formatPercent } from "./overviewView.ts";
import { renderSettingsApp } from "./settingsApp.ts";
import { MANAGER_SETTINGS_TABS } from "../managerApp/managerSettingsTabs.ts";
import { registerSettingsContributions, resetSettingsContributions } from "./settingsContributions.ts";
import { sessionStore } from "../../store/session.ts";
import { formatSize } from "./storageView.ts";
import { en } from "../../i18n.ts";
import type { WindowRecord } from "../../wm/types.ts";
import { managerPath } from "../../api/managerPlane.ts";

const fetchMock = vi.fn<(input: unknown, init?: RequestInit) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function callsTo(path: string): unknown[] {
  return fetchMock.mock.calls.filter((c) => String(c[0]) === path);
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

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  // naslo-8rqx: these legs exercise admin tabs through the mounted
  // shell; the session role fact is ADMIN (reset clears it between legs).
  sessionStore.getState().reset();
  sessionStore.getState().setRole("ADMIN");
});

afterEach(() => {
  vi.unstubAllGlobals();
  sessionStore.getState().reset();
  resetSettingsContributions();
});

const SETUP_DOC = {
  bootstrap: "ESTABLISHED",
  adminUid: "usr-admin",
  adminName: "admin",
  nasName: { source: "SET", value: "homenas" },
  timezone: { source: "SET", value: "Asia/Shanghai" },
  network: { source: "SET", mode: "dhcp" },
  storage: { source: "SET", deviceId: "8:0" },
  storageSpace: { source: "SET", spaceUid: "spc-1", name: "media" },
  completed: true,
  completedAt: "2026-10-06T00:00:00Z",
  updatedAt: "2026-10-06T00:00:00Z",
};

const STATUS_FULL = {
  collectedAt: "2026-10-06T08:00:00Z",
  cpuPercent: 12.5,
  mem: { totalBytes: 17179869184, availableBytes: 10737418240, usedBytes: 6442450944 },
  temps: [{ name: "thermal_zone0", type: "x86_pkg_temp", celsius: 45.5 }],
  disks: [
    { device: "/dev/sda", temperatureCelsius: 0, healthPassed: true },
    {
      device: "/dev/sdb",
      detail: "smartctl exited 2: Smartctl open device: /dev/sdb failed: Permission denied",
    },
  ],
  ups: { condition: "ON_BATTERY", onBattery: true, upsName: "ups-1" },
  notes: ["cpu: first sample, no baseline yet"],
};

const BUILD_DOC = { version: "0.0.0-dev", goVersion: "go1.25.0", goos: "linux", goarch: "amd64" };
const HOST_DOC = { hostname: "homenas-host" };
const HISTORY_DOC = {
  samples: [
    { collectedAt: "2026-10-06T07:00:00Z" },
    {
      collectedAt: "2026-10-06T07:00:15Z",
      cpuPercent: 7.5,
      mem: { totalBytes: 17179869184, availableBytes: 10737418240, usedBytes: 6442450944 },
      tempMax: 44.0,
    },
    {
      collectedAt: "2026-10-06T07:00:30Z",
      cpuPercent: 21.25,
      mem: { totalBytes: 17179869184, availableBytes: 9663676416, usedBytes: 7516192768 },
      tempMax: 45.5,
    },
  ],
};


const TOPOLOGY = {
  spaces: [],
  aggregate: {
    backendFsCount: 2,
    groups: [
      { fsUuid: "uuid-a", spaceUids: ["spc-1", "spc-2"], bytesTotal: 500107862016, observed: true },
      { fsUuid: "uuid-b", spaceUids: ["spc-3"], bytesTotal: 0, observed: false },
    ],
    totalBytes: 500107862016,
    unobservedFs: 1,
    unboundSpaces: 1,
  },
};

const SERVICE_OK = {
  uid: "pin-aaaaaaaaaaaaaaaaaaaaaa",
  unit: "naslo-helper.service",
  binary: "/usr/local/bin/nas-helper",
  identityState: "CONFIRMED",
  creation: "REGISTERED",
  createdAt: "2026-10-06T08:00:00Z",
  updatedAt: "2026-10-06T08:00:00Z",
};

const SERVICE_DISPUTED = {
  uid: "pin-bbbbbbbbbbbbbbbbbbbbbb",
  unit: "smbd.service",
  identityState: "DISPUTED",
  disputeReason: "unit predates NAS management",
  creation: "IMPORTED",
  createdAt: "2026-10-06T08:01:00Z",
  updatedAt: "2026-10-06T08:01:00Z",
};
const SERVICE_OK_LIVE = {
  ...SERVICE_OK,
  active: { word: "active", known: true },
  enabled: { word: "enabled", known: true },
};
const SERVICE_DISPUTED_LIVE = {
  ...SERVICE_DISPUTED,
  active: { word: "", known: false, detail: "EXEC_CLASS_UNREGISTERED: nativesvc.is-active class is not registered" },
  enabled: { word: "", known: false, detail: "EXEC_CLASS_UNREGISTERED: nativesvc.is-enabled class is not registered" },
};

function routeAll(overrides: {
  setup?: () => unknown;
  topology?: () => { status: number; body: unknown };
  services?: () => { status: number; body: unknown };
} = {}): void {
  fetchMock.mockImplementation(async (input: unknown) => {
    const url = String(input);
    if (url === "/api/v1/setup") {
      const s = overrides.setup;
      return s ? jsonResponse(200, s()) : jsonResponse(200, SETUP_DOC);
    }
    if (url === "/api/v1/status") return jsonResponse(200, STATUS_FULL);
    if (url === "/api/v1/status/history") return jsonResponse(200, HISTORY_DOC);
    if (url === "/api/v1/build") return jsonResponse(200, BUILD_DOC);
    if (url === "/api/v1/host") return jsonResponse(200, HOST_DOC);
    if (url === managerPath("/api/v1/storage/topology")) {
      const s = overrides.topology;
      return s ? jsonResponse(s().status, s().body) : jsonResponse(200, TOPOLOGY);
    }
    if (url === managerPath("/api/v1/services")) {
      const s = overrides.services;
      return s
        ? jsonResponse(s().status, s().body)
        : jsonResponse(200, [SERVICE_OK_LIVE, SERVICE_DISPUTED_LIVE]);
    }
    throw new Error(`unexpected fetch ${url}`);
  });
}

async function mounted(): Promise<HTMLElement> {
  const root = document.createElement("div");
  renderOverviewView(root);
  document.body.append(root);
  await until(() => root.querySelector('[data-testid="overview-collected-at"]') !== null, "health");
  return root;
}

describe("overview view (naslo-53j.6)", () => {
  it("renders identity, health, storage fold and services verbatim over the four read faces", async () => {
    routeAll();
    const root = await mounted();

    // Identity: wizard answers verbatim; the build face renders the build
    // fact and the host face the kernel hostname (two facts, two faces —
    // neither invented while loading, neither folded into the other).
    expect(root.querySelector('[data-testid="overview-identity-name"]')?.textContent).toBe("homenas");
    expect(root.querySelector('[data-testid="overview-identity-timezone"]')?.textContent).toBe("Asia/Shanghai");
    expect(root.querySelector('[data-testid="overview-identity-version"]')?.textContent).toBe("0.0.0-dev");
    expect(root.querySelector('[data-testid="overview-identity-hostname"]')?.textContent).toBe("homenas-host");

    // Health: readings verbatim (percent/size are presentation formatting).
    // The collected instant renders through the localized short format
    // (naslo-9o28c) — the expectation computes the same Intl shape so the
    // assertion stays timezone-independent; an unparseable wire value would
    // render verbatim (the format function's documented fallback).
    expect(root.querySelector('[data-testid="overview-collected-at"]')?.textContent).toBe(
      new Intl.DateTimeFormat("en-US", {
        year: "numeric",
        month: "short",
        day: "numeric",
        hour: "2-digit",
        minute: "2-digit",
        hour12: false,
      }).format(new Date("2026-10-06T08:00:00Z")),
    );
    expect(root.querySelector('[data-testid="overview-cpu-value"]')?.textContent).toBe("12.5%");
    expect(root.querySelector('[data-testid="overview-mem-total"]')?.textContent).toContain(formatSize(17179869184));
    expect(root.querySelector('[data-testid="overview-mem-used"]')?.textContent).toContain(formatSize(6442450944));
    expect(root.querySelector('[data-testid="overview-mem-available"]')?.textContent).toContain(formatSize(10737418240));
    const tempRow = root.querySelector('[data-testid="overview-temps-row"]');
    expect(tempRow?.textContent).toContain("thermal_zone0");
    expect(tempRow?.textContent).toContain("x86_pkg_temp");
    expect(tempRow?.textContent).toContain("45.5");
    // Disks (naslo-jaq): readings verbatim — the 0 temperature is a REAL
    // device-reported reading (virtio), the open-denied axis stays
    // "not observable" with smartctl's own words.
    const diskRows = [...root.querySelectorAll('[data-testid="overview-disks-row"]')];
    expect(diskRows).toHaveLength(2);
    expect(diskRows[0]?.textContent).toContain("/dev/sda");
    // naslo-9o28c: the health boolean reads as its verdict word, not a
    // bare "true".
    expect(diskRows[0]?.querySelector('[data-testid="overview-disk-health"]')?.textContent)
      .toBe(en["overview.disks.health.passed"]);
    expect(diskRows[0]?.querySelector('[data-testid="overview-disk-temp"]')?.textContent).toBe("0");
    expect(diskRows[1]?.querySelector('[data-testid="overview-disk-health"]')?.textContent).toContain(
      en["overview.disks.unobservable"],
    );
    expect(diskRows[1]?.querySelector('[data-testid="overview-disk-health"]')?.textContent).toContain(
      "Permission denied",
    );
    expect(diskRows[1]?.querySelector('[data-testid="overview-disk-temp"]')?.textContent).toContain(
      en["overview.disks.unobservable"],
    );
    // History: samples render as two sparklines with the sample-count line.
    expect(root.querySelector('[data-testid="overview-history-cpu-chart"]')).not.toBeNull();
    expect(root.querySelector('[data-testid="overview-history-mem-chart"]')).not.toBeNull();
    expect(root.querySelector('[data-testid="overview-history-count"]')?.textContent).toContain("3");
    // naslo-wk6j: the fixed 0..100 percent band's min/max is named under
    // each chart (same scale wording as the dashboard face).
    expect(root.querySelector('[data-testid="overview-history-cpu-scale"]')?.textContent).toBe(
      en["overview.history.scale"],
    );
    expect(root.querySelector('[data-testid="overview-history-mem-scale"]')?.textContent).toBe(
      en["overview.history.scale"],
    );
    // naslo-9o28c: the UPS condition enum renders its localized word.
    expect(root.querySelector('[data-testid="overview-ups-condition"]')?.textContent)
      .toContain(en["labels.upsCondition.ON_BATTERY"]);
    expect(root.querySelector('[data-testid="overview-ups-battery"]')?.textContent).toContain("true");
    expect(root.querySelector('[data-testid="overview-ups-name"]')?.textContent).toContain("ups-1");
    expect(root.querySelector('[data-testid="overview-note"]')?.textContent).toBe(
      "cpu: first sample, no baseline yet",
    );

    // Storage fold: CLOSED by default; the aggregate opens to the
    // server's deduped numbers verbatim (unobserved group never read as
    // zero).
    const details = root.querySelector<HTMLDetailsElement>('[data-testid="overview-storage-details"]');
    expect(details?.open).toBe(false);
    details!.open = true;
    expect(root.querySelector('[data-testid="overview-storage-total"]')?.textContent).toContain(
      formatSize(500107862016),
    );
    expect(root.querySelector('[data-testid="overview-storage-fscount"]')?.textContent).toContain("2");
    expect(root.querySelector('[data-testid="overview-storage-unobserved"]')?.textContent).toContain("1");
    expect(root.querySelector('[data-testid="overview-storage-unbound"]')?.textContent).toContain("1");
    const groups = [...root.querySelectorAll('[data-testid="overview-storage-group"]')];
    expect(groups).toHaveLength(2);
    expect(groups[0]?.textContent).toContain("uuid-a");
    expect(groups[0]?.textContent).toContain("spc-1, spc-2");
    expect(groups[0]?.querySelector('[data-testid="overview-storage-group-bytes"]')?.textContent).toBe(
      formatSize(500107862016),
    );
    expect(groups[1]?.querySelector('[data-testid="overview-storage-group-unobserved"]')?.textContent).toBe(
      en["storage.topology.groupUnobserved"],
    );

    // Services: the unit name and live words render; the internal creation
    // word and identity state have NO column (naslo-mu545 实例内部化).
    const rows = [...root.querySelectorAll('[data-testid="overview-service-row"]')];
    expect(rows).toHaveLength(2);
    expect(rows[0]?.getAttribute("data-service-uid")).toBe("pin-aaaaaaaaaaaaaaaaaaaaaa");
    expect(rows[0]?.textContent).toContain("naslo-helper.service");
    // The registry uid is NOT a column — it folds inside the unit cell's
    // advanced disclosure.
    expect(rows[0]?.textContent).toContain("pin-aaaaaaaaaaaaaaaaaaaaaa"); // inside the fold
    const uidFold = rows[0]?.querySelector<HTMLDetailsElement>('[data-testid="overview-service-uid-fold"]');
    expect(uidFold).not.toBeNull();
    expect(uidFold?.open).toBe(false);
    expect(uidFold?.textContent).toContain("pin-aaaaaaaaaaaaaaaaaaaaaa");
    expect(root.querySelector('[data-testid="overview-service-identity"]')).toBeNull();
    expect(rows[0]?.textContent).not.toContain("CONFIRMED");
    expect(rows[0]?.textContent).not.toContain("REGISTERED");
    // Live words render as their user words (naslo-9o28c: the common
    // systemd words localize); an unobserved word says so and carries
    // its reason (never a guessed state).
    expect(rows[0]?.querySelector('[data-testid^="overview-service-active"]')?.textContent)
      .toBe(en["labels.serviceState.active"]);
    expect(rows[0]?.querySelector('[data-testid^="overview-service-enabled"]')?.textContent)
      .toBe(en["labels.serviceState.enabled"]);
    // A disputed identity is a plain-language note + next step; the raw
    // state word never renders.
    const dispute = rows[1]?.querySelector('[data-testid="overview-service-dispute"]');
    expect(dispute?.textContent).toBe(en["overview.services.disputed"]);
    expect(dispute?.getAttribute("title")).toBeNull();
    expect(rows[1]?.textContent).not.toContain("DISPUTED");
    expect(rows[1]?.textContent).not.toContain("unit predates NAS management");
    expect(rows[1]?.textContent).not.toContain("IMPORTED");
    expect(
      rows[1]?.querySelector('[data-testid^="overview-service-active"]')?.textContent,
    ).toContain(en["overview.services.state.unobserved"]);
    expect(
      rows[1]?.querySelector('[data-testid^="overview-service-active"]')?.textContent,
    ).toContain("EXEC_CLASS_UNREGISTERED");
    expect(root.querySelector('[data-testid="overview-services-scope"]')?.textContent).toBe(
      en["overview.services.scope"],
    );

    // All seven faces were read exactly once.
    expect(callsTo("/api/v1/status")).toHaveLength(1);
    expect(callsTo("/api/v1/setup")).toHaveLength(1);
    expect(callsTo("/api/v1/build")).toHaveLength(1);
    expect(callsTo("/api/v1/host")).toHaveLength(1);
    expect(callsTo("/api/v1/status/history")).toHaveLength(1);
    expect(callsTo(managerPath("/api/v1/storage/topology"))).toHaveLength(1);
    expect(callsTo(managerPath("/api/v1/services"))).toHaveLength(1);
  });

  it("renders the services table WITHOUT creation/identity columns (naslo-mu545 实例内部化)", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/status") return jsonResponse(200, STATUS_FULL);
      if (url === "/api/v1/setup") return jsonResponse(200, SETUP_DOC);
      if (url === "/api/v1/build") return jsonResponse(200, BUILD_DOC);
      if (url === "/api/v1/host") return jsonResponse(200, HOST_DOC);
      if (url === "/api/v1/status/history") return jsonResponse(200, HISTORY_DOC);
      if (url === managerPath("/api/v1/storage/topology")) return jsonResponse(200, TOPOLOGY);
      if (url === managerPath("/api/v1/services")) {
        return jsonResponse(200, [SERVICE_OK_LIVE, SERVICE_DISPUTED_LIVE]);
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    const root = document.createElement("div");
    document.body.append(root);
    renderOverviewView(root);
    await until(() => root.querySelectorAll('[data-testid="overview-service-row"]').length === 2, "service rows");

    // Header shape: unit / active / enabled only.
    const heads = [...root.querySelectorAll('[data-testid="overview-services-list"] th')].map((th) => th.textContent);
    expect(heads).toEqual([
      en["overview.services.col.unit"],
      en["overview.services.col.active"],
      en["overview.services.col.enabled"],
    ]);
    // No creation/identity cell, and no CELL renders a raw registry word
    // (a server-provided reason string may legitimately contain one as a
    // substring — e.g. EXEC_CLASS_UNREGISTERED — so compare whole cells).
    expect(root.querySelector('[data-testid="overview-service-identity"]')).toBeNull();
    const cellTexts = [...root.querySelectorAll('[data-testid="overview-services-list"] td')]
      .map((td) => (td.textContent ?? "").trim());
    for (const word of ["CONFIRMED", "DISPUTED", "REGISTERED", "IMPORTED", "Confirmed", "Disputed", "NASCreated", "External"]) {
      expect(cellTexts).not.toContain(word);
    }
  });

  it("keeps the absence vocabulary: nil cpu/mem, empty temps and nil ups are honest notes, never zeros", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/status") {
        return jsonResponse(200, { collectedAt: "2026-10-06T08:00:00Z", temps: [], disks: [] });
      }
      if (url === "/api/v1/setup") return jsonResponse(200, SETUP_DOC);
      if (url === "/api/v1/build") return jsonResponse(200, BUILD_DOC);
      if (url === "/api/v1/host") return jsonResponse(200, HOST_DOC);
      if (url === "/api/v1/status/history") return jsonResponse(200, { samples: [] });
      if (url === managerPath("/api/v1/storage/topology")) return jsonResponse(200, TOPOLOGY);
      if (url === managerPath("/api/v1/services")) return jsonResponse(200, []);
      throw new Error(`unexpected fetch ${url}`);
    });
    const root = document.createElement("div");
    renderOverviewView(root);
    document.body.append(root);
    await until(() => root.querySelector('[data-testid="overview-cpu-absent"]') !== null, "cpu absence");

    expect(root.querySelector('[data-testid="overview-cpu-value"]')).toBeNull();
    expect(root.querySelector('[data-testid="overview-cpu-absent"]')?.textContent).toBe(
      en["overview.status.unobservable"],
    );
    expect(root.querySelector('[data-testid="overview-mem-absent"]')?.textContent).toBe(
      en["overview.status.unobservable"],
    );
    expect(root.querySelector('[data-testid="overview-temps-empty"]')?.textContent).toBe(en["overview.temps.empty"]);
    expect(root.querySelector('[data-testid="overview-ups-absent"]')?.textContent).toBe(en["overview.ups.absent"]);
    expect(root.querySelector('[data-testid="overview-temps-row"]')).toBeNull();
    // Disk channel absent = its own empty note (reason lives in notes).
    expect(root.querySelector('[data-testid="overview-disks-empty"]')?.textContent).toBe(
      en["overview.disks.empty"],
    );
    // An empty history ring is the honest "none yet" note, never a chart.
    expect(root.querySelector('[data-testid="overview-history-empty"]')?.textContent).toBe(
      en["overview.history.empty"],
    );
    expect(root.querySelector('[data-testid="overview-history-cpu-chart"]')).toBeNull();
  });

  it("renders the identity faces' typed refusals in place without inventing values", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/build") {
        return jsonResponse(404, { error: { code: "NOT_FOUND", message: "build: no such face" } });
      }
      if (url === "/api/v1/host") {
        return jsonResponse(500, {
          error: { code: "INTERNAL", message: "system: host hostname is not readable: boom" },
        });
      }
      if (url === "/api/v1/status") return jsonResponse(200, STATUS_FULL);
      if (url === "/api/v1/status/history") return jsonResponse(200, HISTORY_DOC);
      if (url === "/api/v1/setup") return jsonResponse(200, SETUP_DOC);
      if (url === managerPath("/api/v1/storage/topology")) return jsonResponse(200, TOPOLOGY);
      if (url === managerPath("/api/v1/services")) return jsonResponse(200, []);
      throw new Error(`unexpected fetch ${url}`);
    });
    const root = document.createElement("div");
    renderOverviewView(root);
    document.body.append(root);
    await until(() => root.querySelector('[data-testid="overview-identity-version-error"]') !== null, "build refusal");

    expect(root.querySelector('[data-testid="overview-identity-version-error"]')?.textContent).toBe(
      "Refused: NOT_FOUND — build: no such face",
    );
    expect(root.querySelector('[data-testid="overview-identity-hostname-error"]')?.textContent).toBe(
      "Refused: INTERNAL — system: host hostname is not readable: boom",
    );
    expect(root.querySelector('[data-testid="overview-identity-version"]')).toBeNull();
    expect(root.querySelector('[data-testid="overview-identity-hostname"]')).toBeNull();
    // The other identity rows are untouched by the refused faces.
    expect(root.querySelector('[data-testid="overview-identity-name"]')?.textContent).toBe("homenas");
  });

  it("renders an unset wizard step as (not set)", async () => {
    routeAll({
      setup: () => ({
        ...SETUP_DOC,
        nasName: { source: "SKIPPED" },
        timezone: { source: "SKIPPED" },
      }),
    });
    const root = await mounted();
    expect(root.querySelector('[data-testid="overview-identity-name"]')?.textContent).toBe(en["overview.identity.notSet"]);
    expect(root.querySelector('[data-testid="overview-identity-timezone"]')?.textContent).toBe(
      en["overview.identity.notSet"],
    );
  });

  it("renders OBSERVATION_STALE verbatim in the health section without taking the other sections down", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/status") {
        return jsonResponse(409, {
          error: {
            code: "OBSERVATION_STALE",
            message: "status: no fresh health observation is available yet; poll again shortly",
          },
        });
      }
      if (url === "/api/v1/setup") return jsonResponse(200, SETUP_DOC);
      if (url === "/api/v1/build") return jsonResponse(200, BUILD_DOC);
      if (url === "/api/v1/host") return jsonResponse(200, HOST_DOC);
      if (url === "/api/v1/status/history") return jsonResponse(200, { samples: [] });
      if (url === managerPath("/api/v1/storage/topology")) return jsonResponse(200, TOPOLOGY);
      if (url === managerPath("/api/v1/services")) return jsonResponse(200, [SERVICE_OK]);
      throw new Error(`unexpected fetch ${url}`);
    });
    const root = document.createElement("div");
    renderOverviewView(root);
    document.body.append(root);
    await until(() => root.querySelector('[data-testid="overview-status-error"]') !== null, "status refusal");

    expect(root.querySelector('[data-testid="overview-status-error"]')?.textContent).toBe(
      "Refused: OBSERVATION_STALE — status: no fresh health observation is available yet; poll again shortly",
    );
    // The other faces' sections still render.
    expect(root.querySelector('[data-testid="overview-identity-name"]')?.textContent).toBe("homenas");
    expect(root.querySelector('[data-testid="overview-services-list"]')).not.toBeNull();
  });

  it("renders the unwired topology face as the honest unavailability note inside the fold", async () => {
    routeAll({
      topology: () => ({
        status: 404,
        body: { error: { code: "NOT_FOUND", message: "storage: no such face" } },
      }),
    });
    const root = await mounted();
    root.querySelector<HTMLDetailsElement>('[data-testid="overview-storage-details"]')!.open = true;
    expect(root.querySelector('[data-testid="overview-storage-unavailable"]')?.textContent).toBe(
      en["storage.topology.unavailable"],
    );
    expect(root.querySelector('[data-testid="overview-storage-error-details"]')?.hasAttribute("open")).toBe(false);
    expect(root.querySelector('[data-testid="overview-storage-error-details-code"]')?.textContent).toContain("NOT_FOUND");
    expect(root.querySelector('[data-testid="overview-storage-error-details-message"]')?.textContent)
      .toContain("storage: no such face");
    expect(root.querySelector('[data-testid="overview-storage-total"]')).toBeNull();
  });

  it("reloads all seven faces on the reload button", async () => {
    routeAll();
    const root = await mounted();
    (root.querySelector('[data-testid="overview-reload"]') as HTMLButtonElement).click();
    await until(() => callsTo("/api/v1/status").length === 2, "status re-read");
    await until(() => callsTo("/api/v1/setup").length === 2, "setup re-read");
    await until(() => callsTo("/api/v1/build").length === 2, "build re-read");
    await until(() => callsTo("/api/v1/host").length === 2, "host re-read");
    await until(() => callsTo("/api/v1/status/history").length === 2, "history re-read");
    await until(() => callsTo(managerPath("/api/v1/storage/topology")).length === 2, "topology re-read");
    await until(() => callsTo(managerPath("/api/v1/services")).length === 2, "services re-read");
  });
});

describe("formatPercent presentation", () => {
  it("formats one decimal + the unit sign without mutating the wire number", () => {
    expect(formatPercent(12.5)).toBe("12.5%");
    expect(formatPercent(0)).toBe("0.0%");
    expect(formatPercent(87.25)).toBe("87.3%");
  });
});

describe("overview tab registration in the manager settings host (接线观察)", () => {
  it("renders the System Overview tab; clicking it mounts the view over the four faces", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/status") return jsonResponse(200, STATUS_FULL);
      if (url === "/api/v1/setup") return jsonResponse(200, SETUP_DOC);
      if (url === "/api/v1/build") return jsonResponse(200, BUILD_DOC);
      if (url === "/api/v1/host") return jsonResponse(200, HOST_DOC);
      if (url === "/api/v1/status/history") return jsonResponse(200, { samples: [] });
      if (url === managerPath("/api/v1/storage/topology")) return jsonResponse(200, TOPOLOGY);
      if (url === managerPath("/api/v1/services")) return jsonResponse(200, [SERVICE_OK]);
      // The storage tab's face routes (the host's default tab is desktop,
      // so these only fire if something clicks storage).
      if (url === managerPath("/api/v1/storage/spaces")) return jsonResponse(200, { spaces: [] });
      if (url === managerPath("/api/v1/storage/disks")) return jsonResponse(200, { scan: null, disks: [] });
      throw new Error(`unexpected fetch ${url}`);
    });
    // 统一设置宿主 (naslo-occ4i): the overview tab is a manager-chunk
    // contribution over the ONE settings host — register it, then mount
    // the core host and click through.
    registerSettingsContributions(MANAGER_SETTINGS_TABS);
    const record: WindowRecord = {
      id: "w1",
      appId: "settings",
      resourceKey: "",
      status: "normal",
      geometry: { x: 0, y: 0, w: 720, h: 480 },
      restoreGeometry: null,
      z: 1,
    };
    const shell = renderSettingsApp(record);
    document.body.append(shell);
    await until(() => shell.querySelector('[data-testid="settings-tab-overview"]') !== null, "overview tab");
    expect(shell.querySelector('[data-testid="settings-tab-overview"]')?.textContent).toBe(
      en["settings.nav.overview"],
    );
    (shell.querySelector('[data-testid="settings-tab-overview"]') as HTMLButtonElement).click();
    await until(() => shell.querySelector('[data-testid="overview-identity-name"]') !== null, "overview view data");
    expect(shell.querySelector('[data-testid="overview-health"]')).not.toBeNull();
    expect(shell.querySelector('[data-testid="overview-identity-name"]')?.textContent).toBe("homenas");
    expect(shell.querySelector('[data-testid="overview-cpu-value"]')?.textContent).toBe("12.5%");
  });
});
