/*
 * Manager settings tab contributions over the unified Settings host
 * (统一设置宿主, naslo-occ4i): the integration pin that the nine
 * management tabs join the ONE core host at runtime and that the storage
 * contribution REPLACES the Core roots face by plain registration.
 *
 * Legs:
 *   - one nav, full vocabulary: content tabs AND management tabs in the
 *     same host (root testid app-settings-*, catalog labels);
 *   - the storage face flip: core roots face before registration, full
 *     storage plane after (no capability guessing — the chunk IS the
 *     fact, the shell re-renders on the registration notification);
 *   - sharing/network/protocols/services mounting (the legs that moved
 *     here from the retired managerSettingsApp host test);
 *   - the deep-link resourceKey (dashboard/adminSurface contract): a
 *     contributed tab id opens its face directly; an unknown/not-yet-
 *     contributed id falls back to the first visible tab;
 *   - role trim: a USER never sees a contributed tab even though the
 *     registry holds it (the backend g.admin gates stay the authority).
 *
 * View behavior itself stays pinned beside the view files
 * (settingsApp/*.test.ts, protocolsApp/*.test.ts).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderSettingsApp } from "../settingsApp/settingsApp.ts";
import {
  MANAGER_SETTINGS_TABS,
} from "./managerSettingsTabs.ts";
import {
  registerSettingsContributions,
  resetSettingsContributions,
} from "../settingsApp/settingsContributions.ts";
import { en, languageStore } from "../../i18n.ts";
import { sessionStore } from "../../store/session.ts";
import { managerPath } from "../../api/managerPlane.ts";
import type { WindowRecord } from "../../wm/types.ts";

const fetchMock = vi.fn<(input: unknown, init?: RequestInit) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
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

function recordFixture(resourceKey = ""): WindowRecord {
  return {
    id: "w1",
    appId: "settings",
    resourceKey,
    status: "normal",
    geometry: { x: 0, y: 0, w: 720, h: 480 },
    restoreGeometry: null,
    z: 1,
  };
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  sessionStore.getState().reset();
  sessionStore.getState().setRole("ADMIN");
});

afterEach(() => {
  vi.unstubAllGlobals();
  resetSettingsContributions();
  sessionStore.getState().reset();
  languageStore.getState().setLocale("en");
  for (const node of [...document.body.children]) node.remove();
});

const MANAGEMENT_TABS = [
  "storage",
  "sharing",
  "protocols",
  "users",
  "services",
  "apps",
  "logs",
  "overview",
  "network",
] as const;

const CONTENT_TABS = ["desktop", "notifications", "security", "protection"] as const;

function mount(): HTMLElement {
  registerSettingsContributions(MANAGER_SETTINGS_TABS);
  const root = renderSettingsApp(recordFixture());
  document.body.append(root);
  return root;
}

describe("unified settings host with manager contributions (naslo-occ4i)", () => {
  it("carries the full unified vocabulary in ONE nav with catalog labels", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === managerPath("/api/v1/storage/spaces")) return jsonResponse(200, { spaces: [] });
      if (url === managerPath("/api/v1/storage/disks")) return jsonResponse(200, { scan: null, disks: [] });
      throw new Error(`unexpected fetch ${url}`);
    });
    const root = mount();

    expect(root.getAttribute("data-testid")).toBe("app-settings-w1");
    for (const tab of CONTENT_TABS) {
      expect(root.querySelector(`[data-testid="settings-tab-${tab}"]`), `${tab} (content)`).not.toBeNull();
    }
    for (const tab of MANAGEMENT_TABS) {
      expect(root.querySelector(`[data-testid="settings-tab-${tab}"]`), `${tab} (management)`).not.toBeNull();
    }
    expect(root.querySelector<HTMLButtonElement>('[data-testid="settings-tab-storage"]')?.textContent)
      .toBe(en["settings.nav.storage"]);
    expect(root.querySelector<HTMLButtonElement>('[data-testid="settings-tab-network"]')?.textContent)
      .toBe(en["settings.nav.network"]);
  });

  // naslo-9o28c: an ADMIN's landing tab is the system overview (when the
  // manager chunk has contributed it); every other role keeps the first
  // visible tab (desktop — pinned in the role-trim leg below).
  it("lands an ADMIN on the system overview by default (naslo-9o28c)", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/status") return jsonResponse(200, { collectedAt: "2026-10-06T08:00:00Z", temps: [], disks: [] });
      if (url === "/api/v1/setup") {
        return jsonResponse(200, {
          bootstrap: "ESTABLISHED",
          nasName: { source: "SET", value: "homenas" },
          timezone: { source: "SET", value: "UTC" },
        });
      }
      if (url === "/api/v1/build") return jsonResponse(200, { version: "0.0.0-dev" });
      if (url === "/api/v1/host") return jsonResponse(200, { hostname: "homenas-host" });
      if (url === "/api/v1/status/history") return jsonResponse(200, { samples: [] });
      if (url === managerPath("/api/v1/storage/topology")) {
        return jsonResponse(200, {
          spaces: [],
          aggregate: { backendFsCount: 0, groups: [], totalBytes: 0, unobservedFs: 0, unboundSpaces: 0 },
        });
      }
      if (url === managerPath("/api/v1/services")) return jsonResponse(200, []);
      throw new Error(`unexpected fetch ${url}`);
    });
    const root = mount();
    await until(() => root.querySelector('[data-testid="overview-health"]') !== null, "overview panel");
    expect(root.querySelector('[data-testid="settings-tab-overview"]')?.getAttribute("aria-selected")).toBe("true");
    expect(root.querySelector('[data-testid="settings-preferences"]')).toBeNull();
  });

  it("the storage contribution replaces the Core roots face: core face before, full plane after registration", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/roots") return jsonResponse(200, { roots: [] });
      if (url === managerPath("/api/v1/storage/spaces")) return jsonResponse(200, { spaces: [] });
      if (url === managerPath("/api/v1/storage/disks")) return jsonResponse(200, { scan: null, disks: [] });
      throw new Error(`unexpected fetch ${url}`);
    });
    // BEFORE the chunk registers: the storage tab mounts the Core face.
    const root = renderSettingsApp(recordFixture());
    document.body.append(root);
    (root.querySelector('[data-testid="settings-tab-storage"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="core-storage-header"]') !== null, "core face");
    expect(root.querySelector('[data-testid="storage-spaces-list"]')).toBeNull();

    // The chunk registers (register.ts module-scope statement): the shell
    // re-renders on the notification; the SAME tab now mounts the full
    // storage plane — replace-by-id, no remount, no capability read.
    registerSettingsContributions(MANAGER_SETTINGS_TABS);
    await until(() => root.querySelector('[data-testid="storage-spaces-list"]') !== null, "manager face");
    expect(root.querySelector('[data-testid="core-storage-header"]')).toBeNull();
  });

  it("renders the storage plane on the storage tab and switches to sharing", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === managerPath("/api/v1/sharing/folders")) return jsonResponse(200, { folders: [] });
      if (url === managerPath("/api/v1/storage/spaces")) return jsonResponse(200, { spaces: [] });
      if (url === managerPath("/api/v1/storage/disks")) return jsonResponse(200, { scan: null, disks: [] });
      throw new Error(`unexpected fetch ${url}`);
    });
    const root = mount();
    await until(() => root.querySelector('[data-testid="settings-tab-storage"]') !== null, "tabs");
    (root.querySelector('[data-testid="settings-tab-storage"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="storage-spaces-list"]') !== null, "storage list");

    (root.querySelector('[data-testid="settings-tab-sharing"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="sharing-folders-list"]') !== null, "sharing list");
  });

  it("opens the shared Network management view from the unified host", async () => {
    const observation = {
      links: [{ index: 2, name: "enp1s0", flags: ["UP"], state: "UP", mtu: 1500, addresses: [] }],
      routes: [],
      coverage: "FULL",
      observedAt: "2026-10-08T09:00:00Z",
      haveLinkDetail: false,
      haveNetworkd: false,
    };
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === managerPath("/api/v1/storage/spaces")) return jsonResponse(200, { spaces: [] });
      if (url === managerPath("/api/v1/storage/disks")) return jsonResponse(200, { scan: null, disks: [] });
      if (url === managerPath("/api/v1/network")) return jsonResponse(200, { observation });
      if (url === managerPath("/api/v1/network/changes/pending")) return jsonResponse(200, { pending: null });
      throw new Error(`unexpected fetch ${url}`);
    });
    const root = mount();

    const tab = root.querySelector<HTMLButtonElement>('[data-testid="settings-tab-network"]');
    expect(tab?.textContent).toBe(en["settings.nav.network"]);
    tab?.click();
    await until(() => root.querySelector('[data-testid="network-links"]') !== null, "network links");
    expect(root.querySelector('[data-testid="network-mode-basic"]')?.getAttribute("aria-pressed")).toBe("true");
  });

  // --- naslo-mn89 registration leg (carried over from the retired
  // managerSettingsApp host test): the two tabs exist, carry their
  // catalog labels, and mount their views.
  it("renders the protocols + native services tabs and mounts their views on click", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === managerPath("/api/v1/storage/spaces")) return jsonResponse(200, { spaces: [] });
      if (url === managerPath("/api/v1/storage/disks")) return jsonResponse(200, { scan: null, disks: [] });
      if (url === managerPath("/api/v1/services")) return jsonResponse(200, []);
      throw new Error(`unexpected fetch ${url}`);
    });
    const root = mount();
    await until(() => root.querySelector('[data-testid="settings-tab-storage"]') !== null, "base tabs");

    const protocolsTab = root.querySelector<HTMLButtonElement>('[data-testid="settings-tab-protocols"]');
    const servicesTab = root.querySelector<HTMLButtonElement>('[data-testid="settings-tab-services"]');
    expect(protocolsTab?.textContent).toBe(en["settings.nav.protocols"]);
    expect(servicesTab?.textContent).toBe(en["settings.nav.services"]);

    (protocolsTab as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="protocols-view"]') !== null, "protocols view");
    // Each plane names its backend source (qna/02 F1: one surface, the
    // source named).
    expect(root.querySelector('[data-testid="ftpsftp-plane"]')).not.toBeNull();
    expect(root.querySelector('[data-testid="gerbera-plane"]')).not.toBeNull();
    expect(root.querySelector('[data-testid="s3gateway-plane"]')).not.toBeNull();

    (servicesTab as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="services-list-empty"]') !== null, "services view");
    expect(root.querySelector('[data-testid="services-register"]')).not.toBeNull();
  });

  it("honors a deep-link resourceKey naming a contributed tab (dashboard/adminSurface contract)", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === managerPath("/api/v1/storage/spaces")) return jsonResponse(200, { spaces: [] });
      if (url === managerPath("/api/v1/storage/disks")) return jsonResponse(200, { scan: null, disks: [] });
      throw new Error(`unexpected fetch ${url}`);
    });
    registerSettingsContributions(MANAGER_SETTINGS_TABS);
    const root = renderSettingsApp(recordFixture("storage"));
    document.body.append(root);
    // Opens DIRECTLY on the contributed storage face — no click needed.
    await until(() => root.querySelector('[data-testid="storage-spaces-list"]') !== null, "storage face");
  });

  it("falls back to the first visible tab when the deep-link names a not-yet-contributed tab", async () => {
    fetchMock.mockImplementation(() => {
      throw new Error("unexpected fetch");
    });
    // "sharing" without contributions: not in the visible set — the shell
    // lands on the first visible tab (Desktop & Preferences) instead of
    // a dead panel.
    const root = renderSettingsApp(recordFixture("sharing"));
    document.body.append(root);
    await until(() => root.querySelector('[data-testid="settings-preferences"]') !== null, "desktop panel");
  });

  it("trims every contributed tab for a USER role (the backend g.admin gates stay the authority)", async () => {
    fetchMock.mockImplementation(() => {
      throw new Error("unexpected fetch");
    });
    sessionStore.getState().reset();
    sessionStore.getState().setRole("USER");
    registerSettingsContributions(MANAGER_SETTINGS_TABS);
    const root = renderSettingsApp(recordFixture());
    document.body.append(root);
    await until(() => root.querySelector('[data-testid="settings-tab-desktop"]') !== null, "content tabs");
    for (const tab of MANAGEMENT_TABS) {
      expect(root.querySelector(`[data-testid="settings-tab-${tab}"]`), tab).toBeNull();
    }
  });
});
