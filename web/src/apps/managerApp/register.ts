/*
 * Manager-module registration entry (naslo-rpjx Phase 3, single-build
 * ruling) — the lazy-chunk boundary of the management plane. The shell's
 * loader (shell/managerUI.ts ensureManagerUI) reaches this module ONLY
 * through a build-time dynamic import of this exact path, after
 * GET /api/v1/capabilities reported the manager module installed &&
 * permitted && available for the session's ADMIN role. Ordinary users and
 * manager-less deployments never fetch this chunk (Vite emits it — and
 * everything only it imports — as separate lazy chunks of the ONE dist).
 *
 * The canary import is first ON PURPOSE: the literal it pins must be
 * reachable in the built lazy chunk even if a future edit breaks
 * registration (see canary.ts for the verification consumers).
 */
import "./canary.ts";
import { MANAGER_APPS } from "./managerApps.ts";
import { MANAGER_SETTINGS_TABS } from "./managerSettingsTabs.ts";
import { registerApp } from "../registry.ts";
import { registerSettingsContributions } from "../settingsApp/settingsContributions.ts";
import { windowManager } from "../../wm/windowManager.ts";
import { takeRestoreDroppedApps } from "../../wm/persistence.ts";

for (const app of MANAGER_APPS) {
  registerApp(app);
}

// The management tabs join the ONE Settings host (统一设置宿主,
// naslo-occ4i) — the host's shell re-renders on this registration; the
// storage contribution replaces the Core roots face by replace-by-id.
registerSettingsContributions(MANAGER_SETTINGS_TABS);

/** Replays the F5-restore entries the registry did not know at restore
 * time (manager-module apps register only after this chunk loads — see
 * wm/persistence.ts restoreDropped). Policy dedup in open() makes this a
 * no-op for apps already open; unknown ids stay inert.
 *
 * The "manager-settings" alias migrates windows persisted under the
 * retired pre-unification host (naslo-occ4i): they reopen as the unified
 * Settings host on its storage tab (the old host's admin default). On a
 * deployment where the chunk never loads this replay never runs, so a
 * stale entry there is simply dropped (clean desktop) — the app it
 * named genuinely does not exist in that shape. Extracted (not inline)
 * so register.test.ts can pin the exact statements against fresh state. */
export function replayDroppedApps(): void {
  for (const entry of takeRestoreDroppedApps()) {
    if (entry.app === "manager-settings") {
      windowManager.getState().open("settings", {
        resourceKey: entry.resourceKey !== "" ? entry.resourceKey : "storage",
      });
      continue;
    }
    windowManager.getState().open(entry.app, { resourceKey: entry.resourceKey });
  }
}

replayDroppedApps();

export {};
