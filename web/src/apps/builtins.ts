/*
 * Built-in CORE apps (issues naslo-53j.2/53j.3; naslo-rpjx Phase 3
 * split/content-core): Dashboard (singleton) and Files (multi, real
 * component in apps/filesApp/). Settings (singleton) is the ONE settings
 * host (统一设置宿主, naslo-occ4i): content-plane tabs statically, the
 * management-plane tabs contributed at runtime by the manager lazy chunk
 * (apps/managerApp/managerSettingsTabs.ts). Media (singleton,
 * apps/mediaApp/) and Photos (singleton, apps/photosApp/).
 *
 * The Network app left this registry in Phase 3: it is a management-plane
 * app, registered at runtime by the manager lazy chunk
 * (apps/managerApp/register.ts) — nothing in the core entry's static
 * graph imports networkApp anymore, so its code stays in the lazy chunk
 * (pinned by npm run verify:manager-lazy and the Go embed tests).
 *
 * Copy contract (53j.1): every label binds a catalog key via data-i18n;
 * data-driven text (a Files resource key, e.g. a folder path) is product
 * data, not UI copy, and renders verbatim.
 */
import { type CatalogKey } from "../i18n.ts";
import { registerApp, type AppDescriptor } from "./registry.ts";
import { renderFilesApp } from "./filesApp/filesApp.ts";
import { renderMediaApp } from "./mediaApp/mediaApp.ts";
import { renderPhotosApp } from "./photosApp/photosApp.ts";
import { renderSettingsApp } from "./settingsApp/settingsApp.ts";
import { renderDashboardApp } from "./dashboardApp/dashboardApp.ts";
import { renderDupefindApp } from "./dupefindApp/dupefindApp.ts";

export const dashboardApp: AppDescriptor = {
  id: "dashboard",
  titleKey: "app.dashboard.title",
  icon: "▦",
  policy: "singleton",
  // A compact centered overview leaves visible desktop and Dock breathing
  // room at 1440×900; the window remains resizable and maximize stays available.
  defaultGeometry: { x: 176, y: 64, w: 1040, h: 640 },
  // Real Dashboard body (naslo-9fl, qna/07 §A1): an ordinary closable
  // singleton window — read-only system glance blocks, verbs live in the
  // owning apps (the component jumps there via the wm's open()).
  // Auto-open on a fresh session is the SHELL's hook (pages/desktop.ts,
  // shell stream) — deliberately not here.
  component: renderDashboardApp,
};

export const filesApp: AppDescriptor = {
  id: "files",
  titleKey: "app.files.title",
  icon: "🗀",
  policy: "multi",
  // Real Files App body (naslo-53j.3): directory browsing, transfers, SSE
  // relisting. Files keeps the widest sample window for the path toolbar
  // and preview while staying within the floating-window proportions.
  defaultGeometry: { x: 156, y: 64, w: 1080, h: 640 },
  component: renderFilesApp,
};

/** Settings (naslo-53j.4; unified host naslo-occ4i): the ONE settings
 * surface — desktop appearance, notifications (admin tab),
 * security/sessions, Data Protection (backup/sync/external repos)
 * statically; the management-plane tabs join at runtime via the manager
 * chunk's contributions (settingsApp/settingsContributions.ts).
 * Singleton. */
export const settingsApp: AppDescriptor = {
  id: "settings",
  titleKey: "app.settings.title",
  icon: "⚙",
  policy: "singleton",
  // Two-pane Settings keeps enough width for readable tables while using a
  // narrower default than Files; everything stays free to resize/maximize.
  defaultGeometry: { x: 196, y: 64, w: 1000, h: 640 },
  component: renderSettingsApp,
};

/** Media (naslo-6xx.6.1): the影音 surface (home/browse/detail/search/
 * player/admin over /api/media). Singleton: one Media surface per
 * session. */
export const mediaApp: AppDescriptor = {
  id: "media",
  titleKey: "app.media.title",
  icon: "▷",
  policy: "singleton",
  // Poster grids and the player read better wider than the wm default.
  defaultGeometry: { w: 880, h: 600 },
  component: renderMediaApp,
};

/** Photos (naslo-6xx.5.1.1): the §6.13 photo surface (timeline/viewer/
 * uploads/favorites/trash + phase-2 views over /api/photos). Singleton:
 * one Photos surface per session. */
export const photosApp: AppDescriptor = {
  id: "photos",
  titleKey: "app.photos.title",
  icon: "▣",
  policy: "singleton",
  // The toolbar (nine view tabs + upload verbs) and the timeline grid
  // want the wider reading width; the tab row wraps at the tab|action
  // boundary when the window is narrow.
  defaultGeometry: { w: 880, h: 600 },
  component: renderPhotosApp,
};

/** Dupefind (naslo-z5cpk): the duplicate-file scan report tool (§6.2's
 * optional-tool shape over /api/v1/files/dupefind). NOT adminOnly: the
 * launcher entry is enumerable for every role (roleSeesApp default) —
 * the data authorization is per-subject on the API faces (the roots face
 * projects the session's own RW-covered spaces; the ticket-A philosophy:
 * honest presentation + per-subject data faces). It hangs on NO manager
 * module axis: the scan report has nothing to do with the manager plane.
 * Singleton: one report workbench per session. First version ships ZERO
 * cleanup verbs — report only (the naslo-zplfk ④ verdict). */
export const dupefindApp: AppDescriptor = {
  id: "dupefind",
  titleKey: "app.dupefind.title",
  icon: "⧉",
  policy: "singleton",
  // The report workbench (space picker → trigger → progress → groups)
  // reads like the other data tables; the default stays within the
  // floating-window proportions.
  defaultGeometry: { x: 176, y: 84, w: 960, h: 620 },
  component: renderDupefindApp,
};

/** i18n keys this module depends on (compile-time guard, mirrors the
 * login.test.ts catalog-key discipline). The Dashboard app's own keys are
 * guarded in apps/dashboardApp (merged catalog section, naslo-7m82 ⑤);
 * the Files app's keys are guarded in apps/filesApp/filesApp.test.ts,
 * the Media app's in apps/mediaApp/mediaApp.test.ts; the Network app's
 * key moved with the app to apps/managerApp (manager lazy chunk,
 * MANAGER_APP_COPY_KEYS). */
export const BUILT_IN_COPY_KEYS: readonly CatalogKey[] = [
  "app.dashboard.title",
  "app.files.title",
  "app.settings.title",
  "app.files.pathLabel",
  "app.media.title",
  "app.photos.title",
  "app.dupefind.title",
];

let registered = false;

/** Idempotent: registers the built-in apps once per module instance. */
export function ensureBuiltInAppsRegistered(): void {
  if (registered) return;
  registerApp(dashboardApp);
  registerApp(filesApp);
  registerApp(settingsApp);
  registerApp(mediaApp);
  registerApp(photosApp);
  registerApp(dupefindApp);
  registered = true;
}

/** Test helper: clears the built-in flag so resetApps() + re-registration
 * cycles work (the registry itself is reset via apps/registry.resetApps). */
export function resetBuiltInRegistrationFlag(): void {
  registered = false;
}
