/*
 * Settings App component tests (naslo-53j.4; Phase 3 split naslo-rpjx).
 * The MANAGEMENT-plane legs (storage/sharing/network/protocols/services
 * tab hosting) moved with the tabs to
 * apps/managerApp/managerSettingsApp.test.ts; this file pins the
 * CONTENT-plane host. Assertions bind data-testid only; expected copy
 * comes from the en catalog; product data (space/folder names, UIDs,
 * protocol tokens, revisions, judgement reasons, server refusal text)
 * is asserted VERBATIM. The api clients have their own wire-pin tests
 * (api/storage.test.ts, api/sharingAdmin.test.ts); this file covers the
 * RENDERING and the write loops over those clients:
 *
 *   - shell: Desktop & Preferences panel is the default, the security
 *     (sessions) view mounts on click, protection stays reachable;
 *   - sessions (security tab, naslo-hm4.3): rows verbatim (id prefix,
 *     current badge, three UTC timestamps), honest empty list and scope
 *     note; revoke after the normal-tier confirm (DELETE, row leaves on
 *     reload); refused revokes render the typed envelope verbatim
 *     (NOT_FOUND unknown/dead id, SCHEMA_INVALID ambiguous prefix) with
 *     exactly one submit; revoking the CURRENT session ends in a 401 on
 *     the list re-read and fires the 401 event (logout semantics).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderSettingsApp } from "./settingsApp.ts";
import { renderStorageView, formatSize } from "./storageView.ts";
import { renderSharingView } from "./sharingView.ts";
import { renderSessionsView } from "./sessionsView.ts";
import { languageStore, translate, en } from "../../i18n.ts";
import { themeStore } from "../../theme.ts";
import {
  registerShortcut,
  SHORTCUTS_ENABLED_STORAGE_KEY,
  shortcutsEnabledStore,
} from "../../shortcuts/shortcuts.ts";
import type { WindowRecord } from "../../wm/types.ts";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME, IF_MATCH_HEADER_NAME, on401 } from "../../api/client.ts";
import { wallpaperStore } from "../../wallpaper.ts";
import { prefsSyncStore } from "../../store/prefs.ts";
import { sessionStore } from "../../store/session.ts";
import { capabilitiesStore } from "../../store/capabilities.ts";
import type { CapabilityModule } from "../../api/capabilities.ts";
import { managerPath } from "../../api/managerPlane.ts";
import { resetOfficialConnectSectionForTest } from "./officialConnectSection.ts";

const fetchMock = vi.fn<(input: unknown, init?: RequestInit) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

type FetchCall = { url: string; init: RequestInit };

function calls(): FetchCall[] {
  return fetchMock.mock.calls.map((c) => ({ url: String(c[0]), init: (c[1] ?? {}) as RequestInit }));
}

function callsTo(path: string): FetchCall[] {
  return calls().filter((c) => c.url === path);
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

/** Fetch body of a JSON call (undefined for body-less calls). */
function bodyOf(call: FetchCall): unknown {
  if (call.init.body === undefined || call.init.body === null) return undefined;
  return JSON.parse(String(call.init.body));
}

const SPACE_CLEAN = {
  uid: "spc-clean",
  name: "archive",
  management: "External",
  availability: "Available",
  confirmedRevision: 0,
  observedRevision: 0,
  entityVersion: 1,
  drift: false,
  createdAt: "2026-10-06T00:00:00Z",
  updatedAt: "2026-10-06T00:00:00Z",
};

const SPACE_DRIFT = {
  uid: "spc-drift",
  name: "vault",
  management: "Managed",
  availability: "Available",
  confirmedRevision: 0,
  observedRevision: 3,
  entityVersion: 3,
  drift: true,
  createdAt: "2026-10-06T00:00:00Z",
  updatedAt: "2026-10-06T00:01:00Z",
};

const FOLDER = {
  uid: "shf-1",
  name: "library",
  spaceUid: "spc-drift",
  path: "library",
  readOnly: false,
  status: "Active",
  entityVersion: 1,
  createdAt: "2026-10-06T00:00:00Z",
  updatedAt: "2026-10-06T00:00:00Z",
};

function recordFixture(): WindowRecord {
  return {
    id: "w1",
    appId: "settings",
    resourceKey: "",
    status: "normal",
    geometry: { x: 0, y: 0, w: 720, h: 480 },
    restoreGeometry: null,
    z: 1,
  };
}

/** Routes the storage-plane GETs; unknown URLs throw (call-site evidence). */
function routeStorage(spaces: unknown[], detail: unknown, disks: { scan: unknown; disks: unknown[] }): void {
  fetchMock.mockImplementation(async (input: unknown) => {
    const url = String(input);
    if (url === managerPath("/api/v1/storage/spaces")) return jsonResponse(200, { spaces });
    if (url === managerPath("/api/v1/storage/spaces/spc-drift")) return jsonResponse(200, detail);
    if (url === managerPath("/api/v1/storage/disks")) return jsonResponse(200, disks);
    throw new Error(`unexpected fetch ${url}`);
  });
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
  // naslo-8rqx: this file's legs exercise the ADMIN tab planes (storage/
  // sharing/users/…), so the session's role fact is ADMIN. The
  // role-trimming describe overrides per test; reset clears the
  // authorization fact between every leg.
  sessionStore.getState().reset();
  sessionStore.getState().setRole("ADMIN");
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
  sessionStore.getState().reset();
  languageStore.getState().setLocale("en");
  themeStore.getState().setTheme("light");
  for (const node of [...document.body.children]) node.remove();
});

describe("settings shell", () => {
  it("renders the Desktop & Preferences panel by default and switches to the sessions view", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/account/sessions") return jsonResponse(200, { sessions: [] });
      // Both sources absent in this shell test (naslo-o4wv shape): the
      // protection tab stays reachable and its blocks answer honestly —
      // pinned by the dedicated no-source test below.
      if (url === "/api/v1/protection/versions/sources") {
        return jsonResponse(200, {
          sources: [
            { source: "snapshot", available: false, reason: "SNAPSHOT_ENGINE_NOT_WIRED" },
            { source: "backup", available: false, reason: "NO_BACKUP_TASKS" },
          ],
        });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    const root = renderSettingsApp(recordFixture());
    document.body.append(root);

    expect(root.getAttribute("data-testid")).toBe("app-settings-w1");
    const desktopTab = root.querySelector<HTMLButtonElement>('[data-testid="settings-tab-desktop"]');
    const securityTab = root.querySelector<HTMLButtonElement>('[data-testid="settings-tab-security"]');
    const protectionTab = root.querySelector<HTMLButtonElement>('[data-testid="settings-tab-protection"]');
    expect(desktopTab?.textContent).toBe(en["settings.nav.desktop"]);
    expect(securityTab?.textContent).toBe(en["settings.nav.security"]);
    expect(protectionTab?.textContent).toBe(en["settings.nav.protection"]);
    // 统一设置宿主 (naslo-occ4i): the storage tab is ALWAYS present for
    // an admin — without the manager chunk's contribution it mounts the
    // Core roots face; the other management tabs are contributions and
    // absent until that chunk registers them (pinned in
    // managerSettingsTabs.test.ts).
    expect(root.querySelector('[data-testid="settings-tab-storage"]')).not.toBeNull();
    expect(root.querySelector('[data-testid="settings-tab-sharing"]')).toBeNull();
    expect(root.querySelector('[data-testid="settings-tab-network"]')).toBeNull();
    await until(
      () => root.querySelector('[data-testid="settings-preferences"]') !== null,
      "desktop preference panel",
    );

    (root.querySelector('[data-testid="settings-tab-security"]') as HTMLButtonElement).click();
    await until(
      () => root.querySelector('[data-testid="account-sessions-list"]') !== null,
      "sessions list",
    );
    await until(
      () => root.querySelector('[data-testid="account-sessions-empty"]') !== null,
      "sessions empty note",
    );
  });

  // The shared Network management view leg moved with its tab to the
  // manager settings host (Phase 3 split):
  // apps/managerApp/managerSettingsApp.test.ts.

  it("opens the protection view when an available source exists — with-source machines unchanged (naslo-o4wv)", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/protection/versions/sources") {
        return jsonResponse(200, {
          sources: [
            { source: "snapshot", available: false, reason: "SNAPSHOT_ENGINE_NOT_WIRED" },
            { source: "backup", available: true },
          ],
        });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    const root = renderSettingsApp(recordFixture());
    document.body.append(root);

    // 来源应答照常;保护标签在(恒显,naslo-o4wv)并打开视图。
    await until(() => root.querySelector('[data-testid="settings-tab-desktop"]') !== null, "base tabs");
    await until(() => root.querySelector('[data-testid="settings-tab-protection"]') !== null, "protection tab");
    (root.querySelector('[data-testid="settings-tab-protection"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="protection-sources"]') !== null, "protection view");
  });

  // naslo-o4wv: the shell no longer hides the whole protection tab on a
  // no-source machine — the tab is the §8.1 Data Protection family home,
  // and the external discovery face is valuable exactly there (rclone
  // configs/cron scripts with no registered NASlo source). The sources
  // block answers in place with its honest absence words (§6.3: no
  // invented history — absence rendered, entry not hidden).
  it("keeps the protection tab reachable with the discovery face on a no-source machine (naslo-o4wv)", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/protection/versions/sources") {
        return jsonResponse(200, {
          sources: [
            { source: "snapshot", available: false, reason: "SNAPSHOT_ENGINE_NOT_WIRED" },
            { source: "backup", available: false, reason: "NO_BACKUP_HISTORY" },
          ],
        });
      }
      if (url === "/api/v1/protection/overview") {
        return jsonResponse(200, {
          scope: "global",
          snapshot: { partition: "snapshot", available: false, reason: "SNAPSHOT_ENGINE_NOT_WIRED" },
          backup: { status: { partition: "backup", available: false, reason: "NO_BACKUP_HISTORY" }, tasks: [] },
          sync: { status: { partition: "sync", available: false, reason: "SYNC_SURFACE_NOT_WIRED" }, jobs: [] },
          versionHistory: {
            status: { partition: "versionHistory", available: false },
            sources: [
              { source: "snapshot", available: false, reason: "SNAPSHOT_ENGINE_NOT_WIRED" },
              { source: "backup", available: false, reason: "NO_BACKUP_HISTORY" },
            ],
          },
        });
      }
      if (url === "/api/v1/protection/external/discoveries") {
        return jsonResponse(409, {
          error: {
            code: "EXTERNAL_UNSUPPORTED",
            message: "external backup discovery is not available: no channels are wired",
            details: { reason: "EXTERNAL_DISCOVERY_NOT_WIRED" },
          },
        });
      }
      if (url === managerPath("/api/v1/storage/spaces")) return jsonResponse(200, { spaces: [] });
      if (url === managerPath("/api/v1/storage/disks")) return jsonResponse(200, { scan: null, disks: [] });
      throw new Error(`unexpected fetch ${url}`);
    });
    const root = renderSettingsApp(recordFixture());
    document.body.append(root);
    await until(() => root.querySelector('[data-testid="settings-preferences"]') !== null, "base tabs");
    // 无来源机器: the tab is present without any available source…
    const tab = root.querySelector<HTMLButtonElement>('[data-testid="settings-tab-protection"]');
    expect(tab).not.toBeNull();
    (tab as HTMLButtonElement).click();
    // …the discovery face mounts and its auto-scan renders the typed 409's
    // own words verbatim — honest absence, not an error box, not silence.
    await until(
      () => root.querySelector('[data-testid="protection-discovery-unwired"]') !== null,
      "discovery unwired box",
    );
    expect(root.querySelector('[data-testid="protection-discovery-unwired-code"]')?.textContent).toBe(
      "EXTERNAL_UNSUPPORTED",
    );
    expect(root.querySelector('[data-testid="protection-discovery-unwired-reason"]')?.textContent).toBe(
      "EXTERNAL_DISCOVERY_NOT_WIRED",
    );
    // The sources block answers in place: absent badge + reason word
    // verbatim (no invented availability).
    await until(() => root.querySelector('[data-testid="protection-source-backup"]') !== null, "sources banner");
    expect(root.querySelector('[data-testid="protection-source-backup-reason"]')?.textContent).toBe(
      "NO_BACKUP_HISTORY",
    );
  });

  // naslo-o4wv: a failed sources read can no longer hide the tab (the
  // discovery face must survive it); fail-closed now means the sources
  // BLOCK renders the typed refusal verbatim instead of inventing rows.
  it("renders the sources refusal inside the reachable protection view when the read fails (fail-closed)", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/protection/versions/sources") {
        return jsonResponse(500, { error: { code: "INTERNAL", message: "boom" } });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    const root = renderSettingsApp(recordFixture());
    document.body.append(root);
    await until(() => root.querySelector('[data-testid="settings-preferences"]') !== null, "base tabs");
    const tab = root.querySelector<HTMLButtonElement>('[data-testid="settings-tab-protection"]');
    expect(tab).not.toBeNull();
    (tab as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="protection-sources-error"]') !== null, "sources refusal");
    expect(root.querySelector('[data-testid="protection-sources-error"]')?.textContent).toContain(
      "Refused: INTERNAL — boom",
    );
  });
});

describe("admin-only tab visibility by role (naslo-8rqx)", () => {
  // The management-plane admin tabs (users/sharing/network/protocols/
  // apps/services/logs + their gate evidence) are manager-chunk
  // contributions over this host (统一设置宿主, naslo-occ4i) — each
  // carries adminOnly and the backend g.admin gates stay the authority.
  // This host's own admin-only set is the notification rules tab and the
  // storage/integrations tabs; storage is pinned in its own describe
  // below (its membership spans the deployment axes), integrations in
  // the describe after it.
  const ADMIN_ONLY: Array<[string, string]> = [
    ["notifications", "rules.go: rule add/remove g.admin (deployment-level config)"],
  ];
  const EVERYONE = ["desktop", "security", "protection"] as const;

  /** No fetch is expected: the non-admin default panel (Desktop &
   * Preferences) is fully local. */
  function noFetches(): void {
    fetchMock.mockImplementation(() => {
      throw new Error("unexpected fetch");
    });
  }

  function setRole(role: string): void {
    sessionStore.getState().reset();
    sessionStore.getState().setRole(role);
  }

  it("renders every tab for the ADMIN role (full set unchanged)", async () => {
    noFetches();
    setRole("ADMIN");
    const root = renderSettingsApp(recordFixture());
    document.body.append(root);
    await until(() => root.querySelector('[data-testid="settings-tab-security"]') !== null, "tabs");
    for (const [tab] of ADMIN_ONLY) {
      expect(
        root.querySelector(`[data-testid="settings-tab-${tab}"]`),
        `${tab} must stay for admin`,
      ).not.toBeNull();
    }
    for (const tab of EVERYONE) {
      expect(root.querySelector(`[data-testid="settings-tab-${tab}"]`)).not.toBeNull();
    }
  });

  it("trims the admin-only tabs for a USER role and defaults to a visible tab", async () => {
    noFetches();
    setRole("USER");
    const root = renderSettingsApp(recordFixture());
    document.body.append(root);

    for (const [tab] of ADMIN_ONLY) {
      expect(
        root.querySelector(`[data-testid="settings-tab-${tab}"]`),
        `${tab} must not be visible to a user`,
      ).toBeNull();
    }
    for (const tab of EVERYONE) {
      expect(root.querySelector(`[data-testid="settings-tab-${tab}"]`)).not.toBeNull();
    }
    // The non-admin default is the first visible tab: Desktop &
    // Preferences (the former admin default "storage" is a manager-side
    // tab since the Phase 3 split).
    await until(
      () => root.querySelector('[data-testid="settings-preferences"]') !== null,
      "desktop preference panel",
    );
    // Mobile nav groups shrink with the set: general/accounts/system
    // remain (indices 0-2); a fourth group button must not exist.
    expect(root.querySelector('[data-testid="settings-mobile-group-0"]')).not.toBeNull();
    expect(root.querySelector('[data-testid="settings-mobile-group-2"]')).not.toBeNull();
    expect(root.querySelector('[data-testid="settings-mobile-group-3"]')).toBeNull();
  });

  it("fails closed on an unknown role (absent fact = non-admin view)", async () => {
    noFetches();
    setRole(""); // server never projected the role (older binary)
    const root = renderSettingsApp(recordFixture());
    document.body.append(root);
    for (const [tab] of ADMIN_ONLY) {
      expect(root.querySelector(`[data-testid="settings-tab-${tab}"]`)).toBeNull();
    }
    expect(root.querySelector('[data-testid="settings-tab-security"]')).not.toBeNull();
  });
});

/* 统一设置宿主 (naslo-occ4i): the storage tab is the ONE storage entry in
 * every deployment shape — ADMIN-only (the roots family is admin-gated
 * server-side, roots.go Authorize; the manager storage plane is g.admin)
 * and ALWAYS present for an admin. Its FACE follows loaded code, not a
 * capability guess: without the manager chunk's contribution it mounts
 * the Core /api/v1/roots* face (this file); the contribution replaces it
 * by registration (pinned in managerSettingsTabs.test.ts). The old
 * naslo-e5td gate (render ONLY when no manager is installed) is retired
 * together with the second host it guarded against duplicating. */
describe("storage tab membership and face fallback (naslo-occ4i)", () => {
  /** Sets the manager module row (null = the fail-closed absent shape the
   * store folds to when the capabilities face cannot be read). */
  function setManagerAxes(axes: Partial<CapabilityModule> | null): void {
    capabilitiesStore.setState({
      modules: axes === null
        ? {}
        : {
          manager: {
            id: "manager",
            installed: false,
            enabled: false,
            available: false,
            permitted: false,
            ...axes,
          },
        },
      loaded: true,
    });
  }

  afterEach(() => {
    capabilitiesStore.getState().reset();
  });

  function noFetches(): void {
    fetchMock.mockImplementation(() => {
      throw new Error("unexpected fetch");
    });
  }

  it("shows the storage tab on a Core-only deployment and mounts the Core roots view", async () => {
    // Core-only: the assembly injects the manager row with installed=false
    // (internal/contentcore/wiring.go managerFact) — a positively proven
    // Core-only shape.
    setManagerAxes({});
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/roots") return jsonResponse(200, { roots: [] });
      throw new Error(`unexpected fetch ${url}`);
    });
    const root = renderSettingsApp(recordFixture());
    document.body.append(root);

    const tab = root.querySelector<HTMLButtonElement>('[data-testid="settings-tab-storage"]');
    expect(tab, "the Core-only deployment must have a storage entry").not.toBeNull();
    expect(tab?.textContent).toBe(en["settings.nav.storage"]);
    (tab as HTMLButtonElement).click();
    await until(
      () => root.querySelector('[data-testid="core-storage-header"]') !== null,
      "core storage view",
    );
    await until(
      () => root.querySelector('[data-testid="core-storage-empty"]') !== null,
      "core storage empty note",
    );
  });

  it("keeps the storage tab (Core face) when the manager is installed but its chunk has not contributed yet", async () => {
    // Core+Manager, chunk not loaded in this unit graph: the tab stays
    // usable through the Core face instead of going dark — the manager
    // face arrives by registration (managerSettingsTabs.test.ts), never
    // by guessing the axes here.
    setManagerAxes({ installed: true, enabled: true, available: true, permitted: true });
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/roots") return jsonResponse(200, { roots: [] });
      throw new Error(`unexpected fetch ${url}`);
    });
    const root = renderSettingsApp(recordFixture());
    document.body.append(root);
    await until(() => root.querySelector('[data-testid="settings-tab-storage"]') !== null, "storage tab");
    (root.querySelector('[data-testid="settings-tab-storage"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="core-storage-header"]') !== null, "core face");
  });

  it("keeps the storage tab even when the capability row is unread (the Core face needs no manager axes)", async () => {
    setManagerAxes(null);
    noFetches();
    const root = renderSettingsApp(recordFixture());
    document.body.append(root);
    await until(() => root.querySelector('[data-testid="settings-tab-security"]') !== null, "tabs");
    expect(root.querySelector('[data-testid="settings-tab-storage"]')).not.toBeNull();
  });

  it("keeps the storage tab admin-only (a USER never sees it, Core-only included)", async () => {
    setManagerAxes({});
    noFetches();
    sessionStore.getState().reset();
    sessionStore.getState().setRole("USER");
    const root = renderSettingsApp(recordFixture());
    document.body.append(root);
    await until(() => root.querySelector('[data-testid="settings-tab-security"]') !== null, "tabs");
    // The whole /api/v1/roots family is admin-gated server-side (roots.go
    // Authorize); the role trim is the visibility leg of §11.1.
    expect(root.querySelector('[data-testid="settings-tab-storage"]')).toBeNull();
  });
});

/* naslo-kdisy: the Core-only official-integrations tab's deployment gate.
 * Connecting a user-run Jellyfin/Immich instance is a CORE capability (both
 * connect routes are mounted by contentd, admin-gated), but the only UI
 * entry lived in the pre-unification manager settings host's Apps tab —
 * pruned together with the whole host on a Core-only deployment. The tab
 * therefore keeps the retired storage-tab boundary's fail-closed shape
 * (naslo-e5td's direction, now guarding a tab that stays inside this
 * host): render ONLY on a positively proven Core-only shape, hide when a
 * manager is installed (the manager contribution's Apps tab owns the
 * entry), fail closed on an unread row, admin-only. */
describe("core-only integrations tab membership by deployment axes (naslo-kdisy)", () => {
  function setManagerAxes(axes: Partial<CapabilityModule> | null): void {
    capabilitiesStore.setState({
      modules: axes === null
        ? {}
        : {
          manager: {
            id: "manager",
            installed: false,
            enabled: false,
            available: false,
            permitted: false,
            ...axes,
          },
        },
      loaded: true,
    });
  }

  afterEach(() => {
    capabilitiesStore.getState().reset();
    resetOfficialConnectSectionForTest();
  });

  it("shows the integrations tab on a Core-only deployment and mounts the connect forms", async () => {
    setManagerAxes({});
    const root = renderSettingsApp(recordFixture());
    document.body.append(root);

    const tab = root.querySelector<HTMLButtonElement>('[data-testid="settings-tab-integrations"]');
    expect(tab, "a Core-only deployment must offer the connect path").not.toBeNull();
    expect(tab?.textContent).toBe(en["settings.nav.integrations"]);
    (tab as HTMLButtonElement).click();
    await until(
      () => root.querySelector('[data-testid="settings-integrations"]') !== null,
      "integrations view",
    );
    // The SHARED connect section (officialConnectSection) is what renders —
    // same testids the manager host mounts, one wire contract.
    await until(
      () => root.querySelector('[data-testid="apps-official-connect"]') !== null,
      "connect section",
    );
    // naslo-ffnxs follow-up:表单开在弹窗——行内断言开窗按钮(同一共享
    // section 的 testid 契约不变)。
    expect(root.querySelector('[data-testid="apps-official-connect-jellyfin-open"]')).not.toBeNull();
    expect(root.querySelector('[data-testid="apps-official-connect-immich-open"]')).not.toBeNull();
  });

  it("hides the integrations tab when the manager is installed (no duplicate entry)", async () => {
    setManagerAxes({ installed: true, enabled: true, available: true, permitted: true });
    const root = renderSettingsApp(recordFixture());
    document.body.append(root);
    await until(() => root.querySelector('[data-testid="settings-tab-security"]') !== null, "tabs");
    expect(root.querySelector('[data-testid="settings-tab-integrations"]')).toBeNull();
  });

  it("fails closed on an unread/absent capability row (tab hidden)", async () => {
    setManagerAxes(null);
    const root = renderSettingsApp(recordFixture());
    document.body.append(root);
    await until(() => root.querySelector('[data-testid="settings-tab-security"]') !== null, "tabs");
    expect(root.querySelector('[data-testid="settings-tab-integrations"]')).toBeNull();
  });

  it("keeps the integrations tab admin-only (a USER never sees it, Core-only included)", async () => {
    setManagerAxes({});
    sessionStore.getState().reset();
    sessionStore.getState().setRole("USER");
    const root = renderSettingsApp(recordFixture());
    document.body.append(root);
    await until(() => root.querySelector('[data-testid="settings-tab-security"]') !== null, "tabs");
    expect(root.querySelector('[data-testid="settings-tab-integrations"]')).toBeNull();
  });
});

describe("storage view", () => {
  it("localizes known status labels, retains their wire values, and badges drifted rows", async () => {
    routeStorage([SPACE_CLEAN, SPACE_DRIFT], null, { scan: null, disks: [] });
    const root = document.createElement("div");
    renderStorageView(root);
    document.body.append(root);

    await until(() => root.querySelectorAll('[data-testid="storage-space-row"]').length === 2, "rows");
    const rows = [...root.querySelectorAll<HTMLTableRowElement>('[data-testid="storage-space-row"]')];
    const cells = rows.map((r) => [...r.children].map((c) => c.textContent?.trim()));
    expect(cells[0]).toEqual(["archive", "External space", "Available"]);
    expect(cells[1]).toEqual([`${"vault"} ${en["storage.spaces.driftBadge"]}`, "Managed", "Available"]);
    expect(rows[0]?.children[1]?.getAttribute("data-management")).toBe("External");
    expect(rows[0]?.children[1]?.getAttribute("aria-label")).toBe(
      `${en["storage.spaces.col.management"]}: ${en["storage.status.management.external"]}`,
    );
    expect(rows[0]?.querySelectorAll(".settings-space-chip")).toHaveLength(2);
    expect(rows[0]?.querySelector('[data-testid="storage-drift-badge-spc-clean"]')).toBeNull();
    expect(rows[1]?.querySelector('[data-testid="storage-drift-badge-spc-drift"]')).not.toBeNull();
  });

  it("renders the drift three-column panel and accepts B with the read entityVersion", async () => {
    const drifted = { ...SPACE_DRIFT, binding: null };
    const clean = { ...SPACE_DRIFT, confirmedRevision: 3, drift: false, entityVersion: 4, binding: null };
    routeStorage([SPACE_DRIFT], drifted, { scan: null, disks: [] });
    let baselinePosts = 0;
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === managerPath("/api/v1/storage/spaces/spc-drift/baseline")) {
        baselinePosts += 1;
        if ((init?.headers as Record<string, string>)?.[IF_MATCH_HEADER_NAME] !== "3") {
          return jsonResponse(409, { error: { code: "RESOURCE_VERSION_CONFLICT", message: "x" } });
        }
        return jsonResponse(200, { uid: "spc-drift" });
      }
      if (url === managerPath("/api/v1/storage/spaces")) return jsonResponse(200, { spaces: [SPACE_DRIFT] });
      if (url === managerPath("/api/v1/storage/disks")) return jsonResponse(200, { scan: null, disks: [] });
      // After the accepted write the space is clean (server fact).
      return jsonResponse(200, baselinePosts > 0 ? clean : drifted);
    });

    const root = document.createElement("div");
    renderStorageView(root);
    document.body.append(root);
    await until(() => root.querySelectorAll('[data-testid="storage-space-row"]').length === 1, "rows");
    (root.querySelector('[data-testid="storage-space-row"]') as HTMLTableRowElement).click();

    await until(() => root.querySelector('[data-testid="storage-drift-panel"]') !== null, "drift panel");
    expect(
      root.querySelector('[data-testid="storage-drift-col-original"]')?.textContent,
    ).toContain(en["storage.drift.col.original"]);
    expect(root.querySelector('[data-testid="storage-drift-value-original"]')?.textContent).toBe("0");
    expect(root.querySelector('[data-testid="storage-drift-value-current"]')?.textContent).toBe("3");

    (root.querySelector('[data-testid="storage-baseline-accept"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="storage-drift-panel"]') === null, "panel gone");
    const post = callsTo(managerPath("/api/v1/storage/spaces/spc-drift/baseline"))[0];
    expect(post, "baseline POST happened").toBeTruthy();
    expect((post?.init.headers as Record<string, string>)[IF_MATCH_HEADER_NAME]).toBe("3");
    expect(bodyOf(post as FetchCall)).toBeUndefined(); // no request body on this endpoint
  });

  it("renders a stale baseline refusal verbatim and re-reads B without resubmitting", async () => {
    const drifted = { ...SPACE_DRIFT, binding: null };
    const moved = { ...SPACE_DRIFT, confirmedRevision: 3, drift: false, entityVersion: 4, binding: null };
    routeStorage([SPACE_DRIFT], drifted, { scan: null, disks: [] });
    let posts = 0;
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === managerPath("/api/v1/storage/spaces/spc-drift/baseline")) {
        posts += 1;
        return jsonResponse(409, {
          error: {
            code: "RESOURCE_VERSION_CONFLICT",
            message: "storage: space moved elsewhere",
            details: { expected: "3", current: "4" },
          },
        });
      }
      if (url === managerPath("/api/v1/storage/spaces")) return jsonResponse(200, { spaces: [SPACE_DRIFT] });
      if (url === managerPath("/api/v1/storage/disks")) return jsonResponse(200, { scan: null, disks: [] });
      return jsonResponse(200, posts > 0 ? moved : drifted);
    });

    const root = document.createElement("div");
    renderStorageView(root);
    document.body.append(root);
    await until(() => root.querySelectorAll('[data-testid="storage-space-row"]').length === 1, "rows");
    (root.querySelector('[data-testid="storage-space-row"]') as HTMLTableRowElement).click();
    await until(() => root.querySelector('[data-testid="storage-baseline-accept"]') !== null, "accept");
    (root.querySelector('[data-testid="storage-baseline-accept"]') as HTMLButtonElement).click();

    // The refusal renders VERBATIM; the detail re-reads B (clean) and the
    // panel resolves honestly — exactly one submit, no blind retry.
    const err = await (async () => {
      await until(() => root.querySelector('[data-testid="storage-drift-error"]') !== null, "refusal");
      return root.querySelector('[data-testid="storage-drift-error"]')?.textContent;
    })();
    expect(err).toBe("Refused: RESOURCE_VERSION_CONFLICT — storage: space moved elsewhere");
    await until(() => root.querySelector('[data-testid="storage-drift-panel"]') === null, "panel gone");
    expect(callsTo(managerPath("/api/v1/storage/spaces/spc-drift/baseline")).length).toBe(1);
  });

  it("renders disks with scan banner, judgement/reasons verbatim and the scope note", async () => {
    const scan = {
      scanId: "hwobs-1",
      bootId: "boot-1",
      coverage: "PARTIAL",
      fresh: false,
      startedAt: "2026-10-06T00:00:00Z",
      collectedAt: "2026-10-06T00:00:01Z",
      committedAt: "2026-10-06T00:00:02Z",
      sourceErrs: ["lsblk: exit 32"],
    };
    const disk = {
      majorMinor: "8:0",
      name: "sda",
      deviceType: "disk",
      sizeBytes: 500107862016,
      judgement: "FOREIGN_POOL_MEMBER",
      reasons: ["FSTYPE_ZFS_MEMBER"],
    };
    routeStorage([], null, { scan, disks: [disk] });
    const root = document.createElement("div");
    renderStorageView(root);
    document.body.append(root);

    await until(() => root.querySelector('[data-testid="storage-disks-list"]') !== null, "disks table");
    expect(root.querySelector('[data-testid="storage-scan-coverage"]')?.textContent)
      .toBe(en["storage.disks.scan.status.partial"]);
    expect(root.querySelector('[data-testid="storage-scan-fresh"]')?.textContent).toBe(en["storage.disks.scan.stale"]);
    const scanDetails = root.querySelector<HTMLDetailsElement>('[data-testid="storage-scan-errs-fold"]');
    expect(scanDetails?.open).toBe(false);
    expect(scanDetails?.textContent).toContain("PARTIAL");
    expect(scanDetails?.textContent).toContain("scanId");
    scanDetails?.querySelector("summary")?.click();
    expect(scanDetails?.open).toBe(true);
    expect(root.querySelector('[data-testid="storage-scan-errs"]')?.textContent).toContain("lsblk: exit 32");
    const row = root.querySelector('[data-testid="storage-disk-row"]');
    expect(row?.querySelector(".settings-device-title")?.textContent).toBe("sda");
    expect(row?.textContent).toContain(formatSize(500107862016));
    expect(row?.textContent).toContain("FOREIGN_POOL_MEMBER");
    expect(row?.textContent).toContain("FSTYPE_ZFS_MEMBER");
    expect(row?.querySelector("details")?.open).toBe(false);
    expect(row?.querySelector("details summary")?.textContent).toBe(en["storage.disks.details"]);
    expect(root.querySelector('[data-testid="storage-disks-list"] .settings-group-row th')?.textContent)
      .toBe(en["storage.disks.group.whole"]);
    expect(root.querySelector('[data-testid="storage-disk-status"]')?.textContent)
      .toBe(en["storage.disks.status.unverified"]);
    expect(root.querySelector('[data-testid="storage-disks-scope"]')?.textContent).toBe(
      en["storage.disks.scan.explanation.hint"],
    );
    const scanExplanation = root.querySelector<HTMLDetailsElement>('[data-testid="storage-disks-scan-explanation"]');
    expect(scanExplanation?.open).toBe(false);
    expect(scanExplanation?.querySelector("summary")?.textContent)
      .toBe(en["storage.disks.scan.explanation.title"]);
    expect(scanExplanation?.querySelector('[data-testid="storage-disks-group-scope"]')?.textContent)
      .toBe(en["storage.disks.group.scope"]);
    expect(scanExplanation?.querySelector('[data-testid="storage-disks-detail-scope"]')?.textContent)
      .toBe(en["storage.disks.scope"]);
  });
});

describe("sharing view", () => {
  it("imports an existing directory: POST body exact, success opens the detail", async () => {
    // naslo-rmmf (GAP-02): the import write lands on the Core face —
    // POST /api/v1/roots/<spaceUid>/folders, with the space in the PATH and
    // no spaceUid field in the body (the old manager-plane body carried it).
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === "/api/v1/roots/spc-drift/folders" && method === "POST") {
        return jsonResponse(201, FOLDER);
      }
      if (url === managerPath("/api/v1/sharing/folders") && method === "GET") {
        return jsonResponse(200, { folders: [FOLDER] });
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-1")) return jsonResponse(200, FOLDER);
      if (url === managerPath("/api/v1/sharing/folders/shf-1/bindings")) {
        return jsonResponse(200, { folderUid: "shf-1", bindings: [] });
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-1/conflicts")) {
        return jsonResponse(200, { folderUid: "shf-1", warnings: [] });
      }
      if (url === managerPath("/api/v1/storage/spaces")) return jsonResponse(200, { spaces: [SPACE_DRIFT] });
      throw new Error(`unexpected fetch ${url} ${method}`);
    });

    const root = document.createElement("div");
    renderSharingView(root);
    document.body.append(root);
    await until(() => root.querySelectorAll('[data-testid="sharing-folder-row"]').length === 1, "rows");
    (root.querySelector('[data-testid="sharing-import-open"]') as HTMLButtonElement).click();

    await until(() => root.querySelector('[data-testid="sharing-import-form"]') !== null, "form");
    // The submit stays disabled until the space options have loaded; the
    // wait's last render replaces the form node, so re-query everything
    // afterwards.
    await until(
      () =>
        (root.querySelector('[data-testid="sharing-import-submit"]') as HTMLButtonElement)
          ?.disabled === false,
      "space options",
    );
    const space = root.querySelector<HTMLSelectElement>('[data-testid="sharing-import-space"]');
    // Re-query the inputs too: the wait's last render replaced the form.
    const name2 = root.querySelector<HTMLInputElement>('[data-testid="sharing-import-name"]');
    const path2 = root.querySelector<HTMLInputElement>('[data-testid="sharing-import-path"]');
    name2!.value = "library";
    name2!.dispatchEvent(new Event("input"));
    expect(space!.options.length).toBe(1);
    expect(space!.options[0]?.value).toBe("spc-drift");
    space!.value = "spc-drift";
    path2!.value = "library";
    (root.querySelector('[data-testid="sharing-import-submit"]') as HTMLButtonElement).click();

    await until(() => root.querySelector('[data-testid="sharing-folder-detail"], [data-testid="sharing-folder-name"]') !== null, "detail");
    const post = callsTo("/api/v1/roots/spc-drift/folders").find((c) => c.init.method === "POST");
    // The two hidden dimensions ride their own booleans (naslo-e55,
    // qna/02 B10); both default to false on this unchecked form.
    expect(bodyOf(post as FetchCall)).toEqual({
      name: "library",
      path: "library",
      readOnly: false,
      protocolHidden: false,
      uiHidden: false,
    });
    expect(root.querySelector('[data-testid="sharing-folder-name"]')?.textContent).toBe("library");
  });

  it("renders a typed admission refusal verbatim in the import form", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === "/api/v1/roots/spc-drift/folders" && method === "POST") {
        return jsonResponse(409, {
          error: { code: "ALREADY_EXISTS", message: "shared folder \"library\" already exists" },
        });
      }
      if (url === managerPath("/api/v1/sharing/folders") && method === "GET") return jsonResponse(200, { folders: [] });
      if (url === managerPath("/api/v1/storage/spaces")) return jsonResponse(200, { spaces: [SPACE_DRIFT] });
      throw new Error(`unexpected fetch ${url} ${method}`);
    });

    const root = document.createElement("div");
    renderSharingView(root);
    document.body.append(root);
    await until(() => root.querySelector('[data-testid="sharing-import-open"]') !== null, "import button");
    (root.querySelector('[data-testid="sharing-import-open"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="sharing-import-form"]') !== null, "form");
    // The submit stays disabled until the space options have loaded.
    await until(
      () =>
        (root.querySelector('[data-testid="sharing-import-submit"]') as HTMLButtonElement)
          ?.disabled === false,
      "space options",
    );
    (root.querySelector<HTMLInputElement>('[data-testid="sharing-import-name"]') as HTMLInputElement).value = "library";
    (root.querySelector<HTMLInputElement>('[data-testid="sharing-import-path"]') as HTMLInputElement).value = "library";
    (root.querySelector('[data-testid="sharing-import-submit"]') as HTMLButtonElement).click();

    await until(() => root.querySelector('[data-testid="sharing-import-error"]') !== null, "refusal");
    expect(root.querySelector('[data-testid="sharing-import-error"]')?.textContent).toBe(
      'Refused: ALREADY_EXISTS — shared folder "library" already exists',
    );
  });

  it("lists bindings, renders conflicts verbatim, and attaches a protocol", async () => {
    const binding = {
      uid: "shb-1",
      folderUid: "shf-1",
      protocol: "SMB",
      shareName: "library",
      accessSemantics: "NATIVE",
      status: "Enabled",
      entityVersion: 1,
      createdAt: "2026-10-06T00:00:00Z",
      updatedAt: "2026-10-06T00:00:00Z",
    };
    const warning = {
      folderUid: "shf-1",
      protocolA: "SMB",
      protocolB: "NFS",
      kind: "PERMISSION_SEMANTICS_MISMATCH",
      detail: "SMB binding declares NATIVE permission semantics, NFS binding declares POSIX_PORTABLE; the folder's protocols are not unified (architecture.md §5.2)",
    };
    let attached = false;
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === managerPath("/api/v1/sharing/folders") && method === "GET") return jsonResponse(200, { folders: [FOLDER] });
      if (url === managerPath("/api/v1/sharing/folders/shf-1/bindings") && method === "POST") {
        attached = true;
        return jsonResponse(201, { binding, warnings: [warning] });
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-1")) return jsonResponse(200, FOLDER);
      if (url === managerPath("/api/v1/sharing/folders/shf-1/bindings")) {
        return jsonResponse(200, { folderUid: "shf-1", bindings: attached ? [binding] : [] });
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-1/conflicts")) {
        return jsonResponse(200, { folderUid: "shf-1", warnings: attached ? [warning] : [] });
      }
      // naslo-mu545: the binding form's protocol SELECT lists the protocol
      // tokens of the registered file-sharing backends (this mock serves
      // one SMB backend → one SMB option).
      if (url === managerPath("/api/v1/sharing/instances")) {
        return jsonResponse(200, { instances: [{
          instanceUid: "pin-smb000000000000000001", provider: "smb",
          creation: "NASCreated", identityState: "Confirmed",
          creationMarker: "/var/lib/naslo/sharing/smb.json",
          createdAt: "2026-10-06T00:00:00Z", updatedAt: "2026-10-06T00:00:00Z",
        }] });
      }
      throw new Error(`unexpected fetch ${url} ${method}`);
    });

    const root = document.createElement("div");
    renderSharingView(root);
    document.body.append(root);
    await until(() => root.querySelectorAll('[data-testid="sharing-folder-row"]').length === 1, "rows");
    (root.querySelector('[data-testid="sharing-folder-row"]') as HTMLTableRowElement).click();

    await until(() => root.querySelector('[data-testid="sharing-bindings-empty"]') !== null, "bindings empty");
    expect(root.querySelector('[data-testid="sharing-conflicts-empty"]')?.textContent).toBe(
      en["sharing.detail.conflicts.empty"],
    );

    // naslo-mu545: the protocol SELECT's option text/value is the bare
    // protocol token; semantics default POSIX_PORTABLE folded under advanced.
    await until(() => (root.querySelector('[data-testid="sharing-binding-protocol"]') as HTMLSelectElement | null)?.options.length === 1, "protocol option");
    const protocolSelect = root.querySelector<HTMLSelectElement>('[data-testid="sharing-binding-protocol"]')!;
    expect([...protocolSelect.options].map((o) => o.textContent)).toEqual(["SMB"]);
    protocolSelect.value = "SMB";
    (root.querySelector<HTMLInputElement>('[data-testid="sharing-binding-sharename"]')!).value = "library";
    (root.querySelector('[data-testid="sharing-binding-advanced"]') as HTMLDetailsElement).open = true;
    (root.querySelector<HTMLSelectElement>('[data-testid="sharing-binding-semantics"]')!).value = "NATIVE";
    (root.querySelector('[data-testid="sharing-binding-submit"]') as HTMLButtonElement).click();

    await until(() => root.querySelectorAll('[data-testid="sharing-binding-row"]').length === 1, "binding row");
    const post = callsTo(managerPath("/api/v1/sharing/folders/shf-1/bindings")).find((c) => c.init.method === "POST");
    expect(bodyOf(post as FetchCall)).toEqual({ protocol: "SMB", shareName: "library", accessSemantics: "NATIVE" });
    expect(root.querySelector('[data-testid="sharing-binding-status"]')?.textContent).toBe("Enabled");
    await until(() => root.querySelector('[data-testid="sharing-conflicts-list"]') !== null, "conflicts");
    expect(root.querySelector('[data-testid="sharing-conflict-item"]')?.textContent).toContain(warning.detail);
  });

  it("stops sharing via If-Match delete; a stale submit renders the three-column conflict panel", async () => {
    const active = { ...FOLDER };
    const tombstone = { ...FOLDER, status: "Deleted", entityVersion: 2 };
    let deleted = false;
    // naslo-rmmf (GAP-02): the delete lands on the Core face
    // DELETE /api/v1/roots/<spaceUid>/folders/<folderUid>, still gated by
    // If-Match: the read entityVersion (raw path — no manager rewrite).
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === managerPath("/api/v1/sharing/folders") && method === "GET") {
        return jsonResponse(200, { folders: deleted ? [] : [FOLDER] });
      }
      if (url === "/api/v1/roots/spc-drift/folders/shf-1" && method === "DELETE") {
        if ((init?.headers as Record<string, string>)[IF_MATCH_HEADER_NAME] === "1") {
          deleted = true;
          return jsonResponse(200, { uid: "shf-1" });
        }
        return jsonResponse(409, {
          error: {
            code: "RESOURCE_VERSION_CONFLICT",
            message: "sharing: folder moved elsewhere",
            details: { expected: "1", current: "2" },
          },
        });
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-1")) {
        return jsonResponse(200, deleted ? tombstone : active);
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-1/bindings")) {
        return jsonResponse(200, { folderUid: "shf-1", bindings: [] });
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-1/conflicts")) {
        return jsonResponse(200, { folderUid: "shf-1", warnings: [] });
      }
      throw new Error(`unexpected fetch ${url} ${method}`);
    });

    const root = document.createElement("div");
    renderSharingView(root);
    document.body.append(root);
    await until(() => root.querySelectorAll('[data-testid="sharing-folder-row"]').length === 1, "rows");
    (root.querySelector('[data-testid="sharing-folder-row"]') as HTMLTableRowElement).click();
    await until(() => root.querySelector('[data-testid="sharing-folder-delete"]') !== null, "delete button");
    (root.querySelector('[data-testid="sharing-folder-delete"]') as HTMLButtonElement).click();

    // Normal-tier confirm dialog → Confirm.
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => root.querySelectorAll('[data-testid="sharing-folder-row"]').length === 0, "back to list");
    const del = callsTo("/api/v1/roots/spc-drift/folders/shf-1").find((c) => c.init.method === "DELETE");
    expect((del?.init.headers as Record<string, string>)[IF_MATCH_HEADER_NAME]).toBe("1");
  });

  it("renders the stale-delete three-column panel with the server's current answer", async () => {
    const active = { ...FOLDER };
    let conflicted = false;
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === managerPath("/api/v1/sharing/folders") && method === "GET") return jsonResponse(200, { folders: [FOLDER] });
      if (url === "/api/v1/roots/spc-drift/folders/shf-1" && method === "DELETE") {
        // Another actor already stopped the share (version moved to 2);
        // every read after the refusal answers the tombstone.
        conflicted = true;
        return jsonResponse(409, {
          error: {
            code: "RESOURCE_VERSION_CONFLICT",
            message: "sharing: folder moved elsewhere",
            details: { expected: "1", current: "2" },
          },
        });
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-1")) {
        return jsonResponse(200, conflicted ? { ...FOLDER, status: "Deleted", entityVersion: 2 } : active);
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-1/bindings")) {
        return jsonResponse(200, { folderUid: "shf-1", bindings: [] });
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-1/conflicts")) {
        return jsonResponse(200, { folderUid: "shf-1", warnings: [] });
      }
      throw new Error(`unexpected fetch ${url} ${method}`);
    });

    const root = document.createElement("div");
    renderSharingView(root);
    document.body.append(root);
    await until(() => root.querySelectorAll('[data-testid="sharing-folder-row"]').length === 1, "rows");
    (root.querySelector('[data-testid="sharing-folder-row"]') as HTMLTableRowElement).click();
    await until(() => root.querySelector('[data-testid="sharing-folder-delete"]') !== null, "delete button");
    (root.querySelector('[data-testid="sharing-folder-delete"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();

    await until(() => root.querySelector('[data-testid="sharing-conflict-panel"]') !== null, "conflict panel");
    expect(root.querySelector('[data-testid="sharing-conflict-error"]')?.textContent).toBe(
      "Refused: RESOURCE_VERSION_CONFLICT — sharing: folder moved elsewhere",
    );
    expect(root.querySelector('[data-testid="sharing-conflict-col-original"]')?.textContent).toContain("1");
    expect(root.querySelector('[data-testid="sharing-conflict-col-current"]')?.textContent).toContain("Deleted");
    expect(root.querySelector('[data-testid="sharing-conflict-resolved"]')?.textContent).toBe(
      en["sharing.conflict.resolvedByOther"],
    );
    // Exactly one delete attempt — no blind retry.
    expect(callsTo("/api/v1/roots/spc-drift/folders/shf-1").filter((c) => c.init.method === "DELETE").length).toBe(1);
  });
});

describe("sessions view (security tab, naslo-hm4.3)", () => {
  // Two api.AccountSession rows exactly as the server projects them:
  // oldest-first, one of them the requesting session (current: true).
  const OTHER = {
    id: "9f8e7d6c5b4a",
    current: false,
    issuedAt: "2026-10-05T08:00:00Z",
    idleExpiresAt: "2026-10-06T11:30:00Z",
    absoluteExpiresAt: "2026-10-06T16:00:00Z",
  };
  const CURRENT = {
    id: "a1b2c3d4e5f6",
    current: true,
    issuedAt: "2026-10-06T08:00:00Z",
    idleExpiresAt: "2026-10-06T12:00:00Z",
    absoluteExpiresAt: "2026-10-06T20:00:00Z",
  };

  /** Routes the sessions-plane GETs/DELETE; `revoke` decides the DELETE
   * answer (a Response), `list` the GET body. */
  function routeSessions(
    list: () => unknown[],
    revoke?: (id: string) => Response,
  ): void {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === "/api/v1/account/sessions" && method === "GET") {
        return jsonResponse(200, { sessions: list() });
      }
      if (url.startsWith("/api/v1/account/sessions/") && method === "DELETE" && revoke !== undefined) {
        return revoke(url.slice("/api/v1/account/sessions/".length));
      }
      throw new Error(`unexpected fetch ${url} ${method}`);
    });
  }

  it("lists sessions verbatim, badges only the current row, and states the scope", async () => {
    routeSessions(() => [OTHER, CURRENT]);
    const root = document.createElement("div");
    renderSessionsView(root);
    document.body.append(root);

    await until(() => root.querySelectorAll('[data-testid="account-session-row"]').length === 2, "rows");
    const rows = [...root.querySelectorAll<HTMLTableRowElement>('[data-testid="account-session-row"]')];
    expect(rows[0]?.getAttribute("data-session-id")).toBe("9f8e7d6c5b4a");
    // naslo-9o28c: the raw session id folds into a collapsed inline
    // details — the value stays verbatim one click away, the readable
    // cells keep their timestamps verbatim.
    const idFolds = rows.map((r) => r.querySelector<HTMLDetailsElement>('[data-testid="account-session-id-fold"]'));
    expect(idFolds[0]?.open).toBe(false);
    expect(idFolds[0]?.querySelector('[data-testid="account-session-id"]')?.textContent).toBe("9f8e7d6c5b4a");
    expect(idFolds[1]?.querySelector('[data-testid="account-session-id"]')?.textContent).toBe("a1b2c3d4e5f6");
    const cells = rows.map((r) => [...r.children].slice(1).map((c) => c.textContent?.trim()));
    expect(cells[0]).toEqual([
      "",
      "2026-10-05T08:00:00Z",
      "2026-10-06T11:30:00Z",
      "2026-10-06T16:00:00Z",
      en["sessions.revoke"],
    ]);
    expect(cells[1]).toEqual([
      en["sessions.currentBadge"],
      "2026-10-06T08:00:00Z",
      "2026-10-06T12:00:00Z",
      "2026-10-06T20:00:00Z",
      en["sessions.revoke"],
    ]);
    expect(rows[0]?.querySelector('[data-testid="account-session-current"]')).toBeNull();
    expect(rows[1]?.querySelector('[data-testid="account-session-current"]')).not.toBeNull();
    expect(root.querySelector('[data-testid="account-sessions-scope"]')?.textContent).toBe(
      en["sessions.scope"],
    );
  });

  it("renders an honest empty list", async () => {
    routeSessions(() => []);
    const root = document.createElement("div");
    renderSessionsView(root);
    document.body.append(root);

    await until(() => root.querySelector('[data-testid="account-sessions-empty"]') !== null, "empty note");
    expect(root.querySelector('[data-testid="account-sessions-empty"]')?.textContent).toBe(
      en["sessions.empty"],
    );
  });

  it("revokes a session after the normal-tier confirm; the row leaves on the reload", async () => {
    // Durable fake: the closure flag IS the server's session state.
    let dropped = false;
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === "/api/v1/account/sessions" && method === "GET") {
        return jsonResponse(200, { sessions: dropped ? [CURRENT] : [OTHER, CURRENT] });
      }
      if (url === "/api/v1/account/sessions/9f8e7d6c5b4a" && method === "DELETE") {
        dropped = true;
        return new Response(null, { status: 204 });
      }
      throw new Error(`unexpected fetch ${url} ${method}`);
    });

    const root = document.createElement("div");
    renderSessionsView(root);
    document.body.append(root);
    await until(() => root.querySelectorAll('[data-testid="account-session-row"]').length === 2, "rows");
    const row = root.querySelector<HTMLTableRowElement>('[data-testid="account-session-row"]');
    (row?.querySelector('[data-testid="account-session-revoke"]') as HTMLButtonElement).click();

    // Normal-tier confirm dialog → Confirm.
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();

    await until(() => root.querySelectorAll('[data-testid="account-session-row"]').length === 1, "reload");
    const del = callsTo("/api/v1/account/sessions/9f8e7d6c5b4a").find((c) => c.init.method === "DELETE");
    expect(del, "revoke DELETE happened").toBeTruthy();
    expect((del?.init.headers as Record<string, string>)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    // The surviving row is the current one, still badged.
    const remaining = root.querySelector('[data-testid="account-session-row"]');
    expect(remaining?.getAttribute("data-session-id")).toBe("a1b2c3d4e5f6");
    expect(remaining?.querySelector('[data-testid="account-session-current"]')).not.toBeNull();
  });

  it("renders a refused revoke verbatim (NOT_FOUND) and never resubmits", async () => {
    routeSessions(() => [OTHER, CURRENT], () =>
      jsonResponse(404, { error: { code: "NOT_FOUND", message: "account: no such session" } }));

    const root = document.createElement("div");
    renderSessionsView(root);
    document.body.append(root);
    await until(() => root.querySelectorAll('[data-testid="account-session-row"]').length === 2, "rows");
    (root.querySelector<HTMLTableRowElement>('[data-testid="account-session-row"]')
      ?.querySelector('[data-testid="account-session-revoke"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();

    await until(() => root.querySelector('[data-testid="account-sessions-revoke-error"]') !== null, "refusal");
    expect(root.querySelector('[data-testid="account-sessions-revoke-error"]')?.textContent).toBe(
      "Refused: NOT_FOUND — account: no such session",
    );
    // Exactly one submit, list re-read refreshed; both rows still listed.
    expect(callsTo("/api/v1/account/sessions/9f8e7d6c5b4a").filter((c) => c.init.method === "DELETE").length).toBe(1);
    expect(root.querySelectorAll('[data-testid="account-session-row"]').length).toBe(2);
  });

  it("renders an ambiguous-prefix refusal verbatim (SCHEMA_INVALID — never revoked on a guess)", async () => {
    routeSessions(() => [OTHER, CURRENT], () =>
      jsonResponse(422, {
        error: {
          code: "SCHEMA_INVALID",
          message: "auth: session id prefix matches multiple sessions; refuse to guess",
        },
      }));

    const root = document.createElement("div");
    renderSessionsView(root);
    document.body.append(root);
    await until(() => root.querySelectorAll('[data-testid="account-session-row"]').length === 2, "rows");
    (root.querySelector<HTMLTableRowElement>('[data-testid="account-session-row"]')
      ?.querySelector('[data-testid="account-session-revoke"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();

    await until(() => root.querySelector('[data-testid="account-sessions-revoke-error"]') !== null, "refusal");
    expect(root.querySelector('[data-testid="account-sessions-revoke-error"]')?.textContent).toBe(
      "Refused: SCHEMA_INVALID — auth: session id prefix matches multiple sessions; refuse to guess",
    );
  });

  it("revoking the CURRENT session ends in a 401 on the re-read and fires the 401 event (logout)", async () => {
    let revoked = false;
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === "/api/v1/account/sessions" && method === "GET") {
        if (revoked) {
          return jsonResponse(401, {
            error: { code: "UNAUTHORIZED", message: "account: session required" },
          });
        }
        return jsonResponse(200, { sessions: [CURRENT] });
      }
      if (url === "/api/v1/account/sessions/a1b2c3d4e5f6" && method === "DELETE") {
        revoked = true;
        return new Response(null, { status: 204 });
      }
      throw new Error(`unexpected fetch ${url} ${method}`);
    });

    const saw401: number[] = [];
    const unsub = on401((status) => saw401.push(status));
    const root = document.createElement("div");
    renderSessionsView(root);
    document.body.append(root);
    await until(() => root.querySelectorAll('[data-testid="account-session-row"]').length === 1, "rows");
    (root.querySelector('[data-testid="account-session-revoke"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();

    // The 204 stands; the list re-read answers 401 — that refusal renders
    // verbatim and the router-level 401 event carries the logout.
    await until(() => root.querySelector('[data-testid="account-sessions-error"]') !== null, "list refusal");
    expect(root.querySelector('[data-testid="account-sessions-error"]')?.textContent).toBe(
      "Refused: UNAUTHORIZED — account: session required",
    );
    expect(saw401).toEqual([401]);
    unsub();
  });
});

describe("appearance switches in Desktop & Preferences", () => {
  // Language and theme stay reachable after sign-in through the shared
  // store-backed selectors, without occupying every Settings toolbar.
  function shellFetches(): void {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === managerPath("/api/v1/storage/spaces")) return jsonResponse(200, { spaces: [] });
      if (url === managerPath("/api/v1/storage/disks")) return jsonResponse(200, { scan: null, disks: [] });
      if (url === "/api/v1/protection/versions/sources") {
        return jsonResponse(200, { sources: [] });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
  }

  function choose(root: HTMLElement, testid: string, value: string): void {
    const select = root.querySelector<HTMLSelectElement>(`[data-testid="${testid}"]`);
    if (select === null) throw new Error(`missing [data-testid="${testid}"]`);
    select.value = value;
    select.dispatchEvent(new Event("change"));
  }

  it("renders both selectors in the preference panel and applies the chosen theme + locale", async () => {
    shellFetches();
    const root = renderSettingsApp(recordFixture());
    document.body.append(root);
    await until(() => root.querySelector('[data-testid="settings-tab-desktop"]') !== null, "desktop tab");
    (root.querySelector('[data-testid="settings-tab-desktop"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="settings-preferences"]') !== null, "preference panel");

    const langSelector = root.querySelector<HTMLSelectElement>('[data-testid="language-selector"]');
    const themeSelector = root.querySelector<HTMLSelectElement>('[data-testid="theme-selector"]');
    expect(langSelector).toBeInstanceOf(HTMLSelectElement);
    expect(themeSelector).toBeInstanceOf(HTMLSelectElement);
    // The selectors SHOW the current values (naslo-56j/8bzj contract).
    expect(langSelector?.value).toBe(languageStore.getState().locale);
    expect(themeSelector?.value).toBe(themeStore.getState().theme);
    // Copy and aria-label come from the shared catalog keys (login parity).
    expect(themeSelector?.getAttribute("aria-label")).toBe(en["theme.toggleLabel"]);
    expect(langSelector?.getAttribute("aria-label")).toBe(en["language.toggleLabel"]);
    // Endonym options are the same literals in both catalogs.
    expect(langSelector?.selectedOptions[0]?.textContent).toBe(en["language.option.en"]);

    // Theme: the chosen state applies <html data-theme> through the same
    // store the login page uses, and persistence is the store's
    // localStorage key.
    themeStore.getState().setTheme("light");
    expect(document.documentElement.dataset["theme"]).toBe("light");
    choose(root, "theme-selector", "dark");
    expect(document.documentElement.dataset["theme"]).toBe("dark");
    expect(localStorage.getItem("naslo.theme")).toBe("dark");
    // Re-query after the re-render the locale/other subscriptions caused.
    choose(root, "theme-selector", "light");
    expect(document.documentElement.dataset["theme"]).toBe("light");
    expect(localStorage.getItem("naslo.theme")).toBe("light");

    // Language: the chosen locale applies, catalog copy follows on a
    // re-render, and the choice persists via the store's own key.
    choose(root, "language-selector", "zh");
    expect(languageStore.getState().locale).toBe("zh");
    expect(localStorage.getItem("naslo.locale")).toBe("zh");
    await until(
      () => root.querySelector('[data-testid="settings-tab-desktop"]')?.textContent === translate("zh", "settings.nav.desktop"),
      "zh tab copy",
    );
    expect(root.querySelector<HTMLSelectElement>('[data-testid="language-selector"]')?.getAttribute("aria-label")).toBe(
      translate("zh", "language.toggleLabel"),
    );
    choose(root, "language-selector", "en");
    expect(languageStore.getState().locale).toBe("en");
  });

  it("renders the preference-sync drift notice only while the sync store is stale (naslo-d2up)", async () => {
    shellFetches();
    prefsSyncStore.setState({ stale: true });
    try {
      const root = renderSettingsApp(recordFixture());
      document.body.append(root);
      await until(() => root.querySelector('[data-testid="settings-tab-desktop"]') !== null, "desktop tab");
      (root.querySelector('[data-testid="settings-tab-desktop"]') as HTMLButtonElement).click();
      await until(() => root.querySelector('[data-testid="settings-preferences"]') !== null, "preference panel");

      const notice = root.querySelector('[data-testid="settings-preferences-unsynced"]') as HTMLElement;
      expect(notice).toBeInstanceOf(HTMLElement);
      expect(notice.hidden).toBe(false);
      expect(notice.textContent).toBe(en["settings.preferences.unsynced"]);
      expect(notice.getAttribute("role")).toBe("status");

      // The store subscription stands the notice down (and back up)
      // LIVE — no re-render of the panel is needed.
      prefsSyncStore.setState({ stale: false });
      expect(notice.hidden).toBe(true);
      prefsSyncStore.setState({ stale: true });
      expect(notice.hidden).toBe(false);
    } finally {
      // Leave no stale flag behind for other legs in this file.
      prefsSyncStore.setState({ stale: false });
    }
  });

  it("mounts wallpaper controls in Desktop & Preferences", async () => {
    shellFetches();
    const root = renderSettingsApp(recordFixture());
    document.body.append(root);
    await until(() => root.querySelector('[data-testid="settings-tab-desktop"]') !== null, "desktop tab");

    const desktopTab = root.querySelector<HTMLButtonElement>('[data-testid="settings-tab-desktop"]');
    expect(desktopTab?.textContent).toBe(en["settings.nav.desktop"]);
    await until(() => root.querySelector('[data-testid="wallpaper-settings"]') !== null, "wallpaper settings");

    (root.querySelector('[data-testid="wallpaper-preset-lagoon"]') as HTMLButtonElement).click();
    expect(wallpaperStore.getState().selection).toEqual({ kind: "official", id: "lagoon" });
  });

  it("mobile category navigation returns to the selected category and restores focus", async () => {
    shellFetches();
    const root = renderSettingsApp(recordFixture());
    document.body.append(root);
    await until(() => root.querySelector('[data-testid="settings-mobile-back-categories"]') !== null, "mobile panel");

    (root.querySelector('[data-testid="settings-mobile-back-categories"]') as HTMLButtonElement).click();
    const mobileLevel = () => root.querySelector<HTMLElement>(".settings-layout")?.dataset["mobileLevel"];
    expect(mobileLevel()).toBe("categories");
    expect(document.activeElement).toBe(root.querySelector('[data-testid="settings-mobile-tab-desktop"]'));

    (root.querySelector('[data-testid="settings-mobile-back-groups"]') as HTMLButtonElement).click();
    expect(mobileLevel()).toBe("groups");
    expect(document.activeElement).toBe(root.querySelector('[data-testid="settings-mobile-group-0"]'));

    // Unified group order (naslo-occ4i): general(0), storage(1, the
    // always-present admin entry), accounts(2, security).
    (root.querySelector('[data-testid="settings-mobile-group-2"]') as HTMLButtonElement).click();
    expect(mobileLevel()).toBe("categories");
    (root.querySelector('[data-testid="settings-mobile-tab-security"]') as HTMLButtonElement).click();
    expect(mobileLevel()).toBe("panel");
    expect(document.activeElement).toBe(root.querySelector('[data-testid="settings-mobile-back-categories"]'));
  });
});

describe("settings shortcut master switch (naslo-53j.5)", () => {
  /** Minimal mount routing (mirror of the appearance block's stub; the
   * default Desktop & Preferences panel is fully local, so these routes
   * are a defensive net only). */
  function mountFetches(): void {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === managerPath("/api/v1/storage/spaces")) return jsonResponse(200, { spaces: [] });
      if (url === managerPath("/api/v1/storage/disks")) return jsonResponse(200, { scan: null, disks: [] });
      if (url === "/api/v1/protection/versions/sources") return jsonResponse(200, { sources: [] });
      throw new Error(`unexpected fetch ${url}`);
    });
  }

  beforeEach(() => {
    localStorage.clear();
    shortcutsEnabledStore.getState().setEnabled(true);
  });

  afterEach(() => {
    localStorage.removeItem(SHORTCUTS_ENABLED_STORAGE_KEY);
    shortcutsEnabledStore.getState().setEnabled(true);
  });

  it("renders the labeled checkbox (catalog copy) and toggles the store with immediate, persisted effect", async () => {
    mountFetches();
    const root = renderSettingsApp(recordFixture());
    document.body.append(root);
    await until(() => root.querySelector('[data-testid="settings-tab-desktop"]') !== null, "desktop tab");
    (root.querySelector('[data-testid="settings-tab-desktop"]') as HTMLButtonElement).click();
    await until(
      () => root.querySelector('[data-testid="settings-shortcuts-disable-all"]') !== null,
      "shortcuts toggle",
    );

    const box = () =>
      root.querySelector<HTMLInputElement>('[data-testid="settings-shortcuts-disable-all"]');
    expect(box()?.checked).toBe(false); // default: shortcuts enabled
    expect(root.querySelector('[data-testid="settings-shortcuts-toggle"]')?.textContent).toBe(
      en["settings.shortcuts.disableAll"],
    );

    // Check = disable ALL shortcuts. The store flips, the choice persists,
    // and the effect is immediate on a fresh registration (no remount).
    const fired: string[] = [];
    const unregisterProbe = registerShortcut({
      id: "test.probe",
      bindings: [{ key: "F9" }],
      handler: () => {
        fired.push("fired");
      },
    });
    box()?.click();
    expect(shortcutsEnabledStore.getState().enabled).toBe(false);
    expect(localStorage.getItem(SHORTCUTS_ENABLED_STORAGE_KEY)).toBe("false");
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "F9", cancelable: true }));
    expect(fired).toHaveLength(0);

    // Uncheck = back on, same immediacy.
    box()?.click();
    expect(shortcutsEnabledStore.getState().enabled).toBe(true);
    expect(localStorage.getItem(SHORTCUTS_ENABLED_STORAGE_KEY)).toBe("true");
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "F9", cancelable: true }));
    expect(fired).toEqual(["fired"]);
    unregisterProbe();
  });
});

// --- naslo-mn89: the Protocols and Native services tab-hosting leg moved
// with its tabs to the manager settings host (Phase 3 split):
// apps/managerApp/managerSettingsApp.test.ts.

