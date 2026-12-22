/*
 * The "open the NAS administration surface" navigation helper
 * (naslo-kdisy; destination deep-link under 统一设置宿主 naslo-occ4i).
 *
 * Media and Photos both answer a management-shaped failure (integration not
 * registered, backend unavailable) with a recovery entry that must take the
 * operator to the tab that actually owns the recovery action. Since the
 * settings-host unification there is ONE Settings app for every
 * deployment; the relevant tab is a DEPLOYMENT fact read from the same
 * capability snapshot every other visibility decision uses
 * (store/capabilities.ts): a positively-installed manager means the
 * official-integrations connect forms live in the manager-contributed
 * Apps tab; anything else (Core-only, or an unread/absent row) they live
 * in the host's own Integrations tab. The shell honors a deep-link
 * resourceKey only when the named tab is in the visible set — a not-yet-
 * contributed Apps tab (chunk still loading) falls back to the first
 * visible tab honestly, never a dead panel.
 *
 * This is presentation only: the backend admin gates stay the authority.
 */
import { capabilitiesStore } from "../store/capabilities.ts";
import { windowManager } from "../wm/windowManager.ts";

/** The unified Settings app id (apps/builtins.ts). */
const SETTINGS_APP = "settings";

/** Opens the administration surface appropriate to this deployment. */
export function openAdminSurface(): void {
  const manager = capabilitiesStore.getState().modules["manager"];
  windowManager.getState().open(SETTINGS_APP, {
    resourceKey: manager?.installed === true ? "apps" : "integrations",
  });
}
