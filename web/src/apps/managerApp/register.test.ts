/*
 * Manager-module registration entry (naslo-rpjx Phase 3, single-build
 * ruling; 统一设置宿主 naslo-occ4i): pins what the lazy chunk's
 * module-scope statements do when the shell imports it —
 *
 *   - every MANAGER_APPS descriptor registers with module:"manager"
 *     (the axis the registry prunes on) and a wired component
 *     (network → renderNetworkApp host; the manager-settings HOST app is
 *     retired — its nine tabs register as settings contributions instead);
 *   - the settings tab contributions land in the shared registry
 *     (settingsApp/settingsContributions.ts), storage replace-by-id;
 *   - the F5-restore replay: entries the registry did not know at
 *     restore time re-open once registration lands, with the retired
 *     "manager-settings" app id aliased onto the unified Settings host's
 *     storage tab (wm/persistence.ts restoreDropped snapshot);
 *   - the manager-module canary literal is exported (the artifact-level
 *     scan — internal/web/embed_test.go, scripts/verify-manager-lazy.mjs
 *     — pins the same literal over the built dist).
 *
 * register.ts runs its statements at module scope, once per vitest
 * worker; the suites below mirror those statements against the same
 * exports the chunk uses (MANAGER_APPS, MANAGER_SETTINGS_TABS,
 * registerApp, registerSettingsContributions, the replay function) so
 * every leg stays assertable in isolation.
 */
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import "./register.ts";
import { replayDroppedApps } from "./register.ts";
import { NASLO_MANAGER_MODULE_CANARY } from "./canary.ts";
import { MANAGER_APPS, MANAGER_APP_COPY_KEYS } from "./managerApps.ts";
import { MANAGER_SETTINGS_TABS } from "./managerSettingsTabs.ts";
import { getApp, listApps, registerApp, resetApps } from "../registry.ts";
import {
  registerSettingsContributions,
  resetSettingsContributions,
  settingsContributions,
} from "../settingsApp/settingsContributions.ts";
import { windowManager } from "../../wm/windowManager.ts";
import {
  attachOpenAppsPersistence,
  OPEN_APPS_STORAGE_KEY,
  resetRestoreDroppedApps,
  restoreDroppedApps,
} from "../../wm/persistence.ts";

describe("manager register.ts (lazy-chunk boundary)", () => {
  beforeEach(() => {
    resetApps();
    resetRestoreDroppedApps();
    resetSettingsContributions();
    windowManager.getState().closeAll();
  });
  afterEach(() => {
    resetApps();
    resetRestoreDroppedApps();
    resetSettingsContributions();
    windowManager.getState().closeAll();
  });

  it("descriptors carry the manager module axis, admin gate and wired components", () => {
    expect(MANAGER_APPS.length).toBeGreaterThan(0);
    for (const app of MANAGER_APPS) {
      expect(app.module).toBe("manager");
      expect(app.adminOnly).toBe(true);
      expect(typeof app.component).toBe("function");
    }
    for (const key of MANAGER_APP_COPY_KEYS) {
      expect(key.startsWith("app.")).toBe(true);
    }
  });

  it("registering MANAGER_APPS lands them in the registry, module axis on (the settings HOST app stays retired)", () => {
    for (const app of MANAGER_APPS) {
      registerApp(app);
      expect(getApp(app.id)?.module).toBe("manager");
    }
    const ids = listApps().map((a) => a.id);
    expect(ids).toContain("network");
    expect(ids).not.toContain("manager-settings");
  });

  it("every settings contribution is admin-only with a wired renderer, storage included", () => {
    expect(MANAGER_SETTINGS_TABS.map((tab) => tab.id)).toEqual([
      "storage",
      "sharing",
      "protocols",
      "users",
      "services",
      "apps",
      "logs",
      "overview",
      "network",
    ]);
    for (const tab of MANAGER_SETTINGS_TABS) {
      expect(tab.adminOnly, `${tab.id} must be admin-only`).toBe(true);
      expect(typeof tab.render, `${tab.id} must carry a renderer`).toBe("function");
    }
  });

  it("registering the contributions lands them in the shared registry (the chunk's module-scope statement)", () => {
    expect(settingsContributions()).toEqual([]); // fresh registry per leg
    registerSettingsContributions(MANAGER_SETTINGS_TABS);
    expect(settingsContributions().map((tab) => tab.id)).toEqual([
      "storage",
      "sharing",
      "protocols",
      "users",
      "services",
      "apps",
      "logs",
      "overview",
      "network",
    ]);
  });

  it("exports the artifact canary literal", () => {
    expect(NASLO_MANAGER_MODULE_CANARY).toBe("naslo-manager-module");
  });

  it("the F5-restore replay: registration-time dropout re-opens via the snapshot", () => {
    // A persisted open-apps entry recorded BEFORE the chunk registered
    // (the registry did not know the app at restore time). The settings
    // app is core-registered, so it exists even before the chunk loads.
    registerApp({
      id: "settings",
      titleKey: "app.settings.title",
      icon: "⚙",
      policy: "singleton",
      component: () => document.createElement("div"),
    });
    window.localStorage.setItem(OPEN_APPS_STORAGE_KEY, JSON.stringify([
      { app: "network", resourceKey: "" },
    ]));
    attachOpenAppsPersistence(
      () => windowManager.getState().windows,
      windowManager.getState().open,
    );
    // Restore ran with an EMPTY registry: the network entry was dropped
    // into the replay snapshot, nothing opened.
    expect(windowManager.getState().windows).toHaveLength(0);
    expect(restoreDroppedApps().map((e) => e.app)).toEqual(["network"]);

    // The chunk's replay statements: registration + snapshot open
    // (the exported function is the exact code register.ts runs at
    // module scope).
    for (const app of MANAGER_APPS) registerApp(app);
    registerSettingsContributions(MANAGER_SETTINGS_TABS);
    replayDroppedApps();
    expect(windowManager.getState().windows.map((w) => w.appId)).toContain("network");
  });

  it("the F5-restore replay aliases a persisted manager-settings window onto the unified Settings host's storage tab (naslo-occ4i)", () => {
    registerApp({
      id: "settings",
      titleKey: "app.settings.title",
      icon: "⚙",
      policy: "singleton",
      component: () => document.createElement("div"),
    });
    // A pre-unification persistence snapshot: the retired host app id,
    // no resourceKey (that host never used one).
    window.localStorage.setItem(OPEN_APPS_STORAGE_KEY, JSON.stringify([
      { app: "manager-settings", resourceKey: "" },
    ]));
    attachOpenAppsPersistence(
      () => windowManager.getState().windows,
      windowManager.getState().open,
    );
    expect(windowManager.getState().windows).toHaveLength(0);
    expect(restoreDroppedApps().map((e) => e.app)).toEqual(["manager-settings"]);

    // The replay (register.ts replayDroppedApps, the exact module-scope
    // code): the alias opens the unified host deep-linked on its storage
    // tab — never a second settings-shaped app id.
    registerApp(MANAGER_APPS[0]!);
    replayDroppedApps();
    const windows = windowManager.getState().windows;
    expect(windows.map((w) => w.appId)).toEqual(["settings"]);
    expect(windows[0]?.resourceKey).toBe("storage");
  });
});
