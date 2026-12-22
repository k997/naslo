/*
 * ui/adminSurface.ts pins (naslo-kdisy; deep-link destination under
 * 统一设置宿主 naslo-occ4i).
 *
 * The helper exists because Media and Photos both answer a management-shaped
 * failure with "open the admin surface", and the relevant TAB is a
 * DEPLOYMENT fact: since the settings-host unification there is ONE
 * Settings app in every deployment, and the official-integrations connect
 * forms live in the manager-contributed Apps tab on a Core+Manager
 * deployment and in the host's own Integrations tab on Core-only. The
 * pre-unification code hard-coded an app-id choice; the pre-GAP-16 code
 * hard-coded "settings" with no tab at all.
 *
 * These legs pin the deep-link resourceKey dispatch; the shell itself only
 * honors a resourceKey that names a VISIBLE tab (a not-yet-contributed
 * Apps tab falls back inside settingsShell — pinned there), so the
 * fail-closed direction survives: worst case the operator lands on the
 * settings host's first visible tab, never a dead panel. The capability
 * store is the same one every other visibility decision reads.
 */
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { capabilitiesStore } from "../store/capabilities.ts";
import { windowManager } from "../wm/windowManager.ts";
import { ensureBuiltInAppsRegistered } from "../apps/builtins.ts";
import { openAdminSurface } from "./adminSurface.ts";

/** Sets the manager module row (null = the fail-closed absent shape). */
function setManagerAxes(installed: boolean | null): void {
  capabilitiesStore.setState({
    modules: installed === null
      ? {}
      : {
        manager: {
          id: "manager",
          installed,
          enabled: installed,
          available: installed,
          permitted: installed,
        },
      },
    loaded: true,
  });
}

describe("openAdminSurface dispatch (naslo-kdisy, naslo-occ4i)", () => {
  beforeEach(() => {
    windowManager.getState().closeAll();
    ensureBuiltInAppsRegistered();
  });

  afterEach(() => {
    capabilitiesStore.getState().reset();
  });

  /** The single settings window's deep-link tab (empty when app-level). */
  function openedSettingsResourceKey(): string | null {
    const win = windowManager.getState().windows.find((w) => w.appId === "settings");
    return win === undefined ? null : win.resourceKey;
  }

  it("deep-links the manager-contributed Apps tab when a manager is installed", () => {
    setManagerAxes(true);
    openAdminSurface();
    // ONE host in every shape — the app-id choice collapsed into a
    // tab-key choice.
    expect(windowManager.getState().windows.map((w) => w.appId)).toEqual(["settings"]);
    expect(openedSettingsResourceKey()).toBe("apps");
  });

  it("deep-links the host's own Integrations tab on a proven Core-only deployment", () => {
    setManagerAxes(false);
    openAdminSurface();
    expect(windowManager.getState().windows.map((w) => w.appId)).toEqual(["settings"]);
    expect(openedSettingsResourceKey()).toBe("integrations");
  });

  it("fails closed to the Integrations tab when the capability row is unread", () => {
    // An unread/absent row means the deployment shape is unknown. The
    // Integrations tab exists in the host's core vocabulary (its own
    // gate decides visibility), so it is the honest fallback.
    setManagerAxes(null);
    openAdminSurface();
    expect(windowManager.getState().windows.map((w) => w.appId)).toEqual(["settings"]);
    expect(openedSettingsResourceKey()).toBe("integrations");
  });
});
