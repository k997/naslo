/*
 * Settings App body — the ONE settings host (统一设置宿主, naslo-occ4i;
 * chrome from the naslo-rpjx Phase 3 split, storage entry from
 * naslo-e5td/naslo-rmmf). The content-plane tabs render statically here;
 * the management-plane tabs (storage/sharing/protocols/users/services/
 * apps/logs/overview/network) are CONTRIBUTED at runtime by the manager
 * lazy chunk (apps/managerApp/managerSettingsTabs.ts over
 * settingsContributions.ts) and appear the moment that chunk is actually
 * loaded — never from a capability guess. On a Core-only deployment, or
 * before the chunk lands, or after an unavailable/failed load, the host
 * renders without them and the storage tab falls back to the Core
 * /api/v1/roots* face (coreStorageView.ts) — Core serves that face in
 * EVERY deployment shape, so the storage entry never goes dark.
 *
 * Per-tab planes and backend gate evidence:
 *   - Desktop &     → local appearance/prefs + theme.ts/languageStore
 *     Preferences     (renderers/shortcuts/wallpaper) — self-service
 *   - Notifications → api/notificationRules.ts (internal/api/rules.go —
 *     subscription rules CRUD; deployment-level product config per the
 *     naslo-pkod adjudication) — ADMIN-only tab (the verb face is g.admin)
 *   - Security      → api/accountSessions.ts (internal/api/
 *     account_sessions.go — self-service session view/revoke, NOT an
 *     admin plane, naslo-hm4.3)
 *   - Data          → protectionView.ts (backup/sync/external repos,
 *     Protection       api/versions.ts + protection.go — content plane by
 *                     adjudication; the tab is unconditional since
 *                     naslo-o4wv, blocks gate themselves)
 *   - Storage       → the union entry. Face = the manager chunk's
 *                     contribution (api/storage.ts + storageSpaces.ts +
 *                     storageTopology.ts) when that chunk is loaded, the
 *                     Core roots face (api/roots.ts — register/list
 *                     directory resources, per-root shared folders,
 *                     per-root grants) otherwise. ADMIN-only either way:
 *                     the whole roots family is admin-gated
 *                     (internal/api/roots.go Authorize: "roots: directory
 *                     registration requires the admin role", session →
 *                     role → shape — the order is the semantics;
 *                     api/roots.ts pins the same) and the storage plane
 *                     is g.admin.
 *   - Integrations  → integrationsView.ts + officialConnectSection
 *     (naslo-kdisy)   (api/officialconnect.go:119-120, both connect
 *                     routes admin behind the session gate) — visible
 *                     only on a positively proven Core-only shape; on a
 *                     Core+Manager deployment the manager Apps tab owns
 *                     the entry (a duplicate here is a defect).
 *
 * Authorization decides visibility (naslo-8rqx, §11.1 授权先决定可见集
 * 合): every tab whose owning API plane's verb face is behind the
 * backend's admin role gate renders ONLY for the ADMIN role. NOT admin
 * (stay for everyone): desktop (local appearance/prefs only), security
 * (account_sessions.go:113-114 — self-service), protection (§8.1's
 * unconditional entry). The role FACT comes from the server
 * (sessionStore.role); it trims presentation only — the backend gates
 * stay the authority. Absent/unknown role fails closed (non-admin view).
 * Contributions carry their own adminOnly evidence (all management
 * planes are g.admin).
 *
 * Header appearance switches (§11.1 reachability): language and
 * light/dark selectors live in the header row of the Desktop &
 * Preferences tab — the login page must not be the only switch point.
 * Since naslo-56j/naslo-8bzj both toolbars use the shared dropdown
 * selectors (ui/selectors.ts) over themeStore/languageStore.
 *
 * UIP discipline: server refusals render in place verbatim
 * (formatRefusal); product data renders verbatim — the catalog carries
 * UI copy only.
 */
import { t } from "../../i18n.ts";
import { themeStore, applyTheme } from "../../theme.ts";
import { renderLocaleSelector, renderThemeSelector } from "../../ui/selectors.ts";
import { shortcutsEnabledStore } from "../../shortcuts/shortcuts.ts";
import { prefsSyncStore } from "../../store/prefs.ts";
import { sessionStore } from "../../store/session.ts";
import { capabilitiesStore } from "../../store/capabilities.ts";
import { windowManager } from "../../wm/windowManager.ts";
import type { WindowRecord } from "../../wm/types.ts";
import { el } from "../../ui/dom.ts";
import { renderSessionsView } from "./sessionsView.ts";
import { renderSecurityView } from "./securityView.ts";
import { renderProtectionView } from "./protectionView.ts";
import { renderNotificationsView } from "./notificationsView.ts";
import { renderDesktopAppearanceView } from "./desktopAppearanceView.ts";
import { renderCoreStorageView } from "./coreStorageView.ts";
import { renderIntegrationsView } from "./integrationsView.ts";
import { settingsContribution, settingsContributions } from "./settingsContributions.ts";
import {
  renderSettingsShell,
  type SettingsShellGroup,
  type SettingsShellTab,
} from "./settingsShell.ts";

/** The core-owned tab ids: the content-plane vocabulary plus the storage
 * union entry (its face flips to the manager contribution when that
 * chunk is live) and the Core-only integrations entry. */
export type CoreSettingsTab =
  | "desktop"
  | "notifications"
  | "security"
  | "protection"
  | "storage"
  | "integrations";

const CORE_TAB_DEFS: Record<CoreSettingsTab, SettingsShellTab> = {
  desktop: { id: "desktop", titleKey: "settings.nav.desktop", icon: "monitor" },
  notifications: { id: "notifications", titleKey: "settings.nav.notifications", icon: "bell" },
  security: { id: "security", titleKey: "settings.nav.security", icon: "shield" },
  // naslo-9o28c: protection carried the same glyph as security — the
  // archive/library word is the closest existing functional icon for the
  // data-protection family.
  protection: { id: "protection", titleKey: "settings.nav.protection", icon: "library" },
  storage: { id: "storage", titleKey: "settings.nav.storage", icon: "hard-drive" },
  integrations: { id: "integrations", titleKey: "settings.nav.integrations", icon: "layers" },
};

/** Admin-only CORE tabs (naslo-8rqx): membership follows the BACKEND's
 * admin role gate on each tab's owning API plane — never UI intuition.
 * Evidence: notifications — POST/DELETE /notification-rules g.admin
 * (rules.go:134-135; deployment-level product config per the naslo-pkod
 * adjudication in rules.go's header); storage — the roots family is
 * admin-gated (internal/api/roots.go Authorize) and the manager storage
 * plane is g.admin; integrations — both connect routes are admin behind
 * the session gate (internal/api/officialconnect.go:119-120
 * `g.admin(principalAdmin(...))`).
 * NOT admin (stay for everyone): desktop (local appearance/prefs only),
 * security (account_sessions.go:113-114 — self-service session face),
 * protection (§8.1's one Data Protection entry is deliberately
 * unconditional since naslo-o4wv; its blocks gate themselves in place).
 * Manager-contributed tabs ride their contribution's adminOnly flag
 * (all management planes are g.admin). */
const CORE_ADMIN_TABS: ReadonlySet<CoreSettingsTab> = new Set([
  "notifications",
  "storage",
  "integrations",
]);

/** The role word the server projects for the NAS admin (auth.ts
 * LoginResponse.role / setup.ts SetupState.role vocabulary). */
const ROLE_ADMIN = "ADMIN";

/** The static tab order, grouped the way System Settings organizes
 * categories (naslo-l0be): every tab stays in exactly one group; group
 * labels are presentation-only captions rendered only for multi-entry
 * groups. The group slots name the FULL unified vocabulary — management
 * ids materialize when the manager chunk contributes them and drop out
 * (with emptied groups) whenever it has not. */
const SETTINGS_TAB_GROUPS: ReadonlyArray<{
  labelKey: SettingsShellGroup["labelKey"];
  tabs: ReadonlyArray<CoreSettingsTab | string>;
}> = [
  { labelKey: "settings.group.general", tabs: ["desktop", "notifications"] },
  { labelKey: "settings.group.storage", tabs: ["storage", "sharing", "protocols"] },
  { labelKey: "settings.group.network", tabs: ["network"] },
  { labelKey: "settings.group.accounts", tabs: ["security", "users"] },
  { labelKey: "settings.group.system", tabs: ["protection", "overview", "logs", "apps", "services"] },
  { labelKey: "settings.group.integrations", tabs: ["integrations"] },
];

/** naslo-kdisy: the official-integrations tab's deployment gate.
 * Connecting a user-run Jellyfin/Immich instance is a CORE capability —
 * both routes are mounted by contentd (contentcore/wiring.go:1449 over
 * api/officialconnect.go:119-120) and docs/integrated-apps/README.md §4.1
 * path (a) needs no Docker/Manager. On a Core+Manager deployment the
 * manager Apps tab (a contribution) owns the connect entry — a second one
 * here would be a duplicate.
 *
 * Fail-closed direction unchanged from naslo-e5td/kdisy: the tab renders
 * ONLY when the deployment POSITIVELY reports no installed manager; an
 * unread or absent manager row leaves the deployment shape unknown and
 * nothing is lost by waiting (the manager chunk is gated by the same
 * row). The axis decides PRESENTATION only; the backend's admin gate on
 * the connect routes stays the authority (CORE_ADMIN_TABS above is the
 * visibility leg of §11.1). */
function integrationsTabVisible(): boolean {
  const manager = capabilitiesStore.getState().modules["manager"];
  return manager !== undefined && manager.installed === false;
}

/** The tab groups THIS principal may see (naslo-8rqx): admin gets the
 * full set; any other role value — USER, or ""/absent (unknown fact,
 * older binary) — fails closed to the non-admin set. Core defs and live
 * contributions merge by id (a contribution REPLACES the same-id core
 * def — the storage face flip); management ids without a contribution
 * are simply absent. Empty groups drop out entirely (a caption without
 * entries is not a navigation group). */
function visibleTabGroups(): ReadonlyArray<SettingsShellGroup> {
  const role = sessionStore.getState().role;
  const admin = role === ROLE_ADMIN;
  const defs = new Map<string, SettingsShellTab>();
  const adminOnly = new Set<string>();
  for (const [id, def] of Object.entries(CORE_TAB_DEFS)) {
    defs.set(id, def);
    if (CORE_ADMIN_TABS.has(id as CoreSettingsTab)) adminOnly.add(id);
  }
  for (const contribution of settingsContributions()) {
    defs.set(contribution.id, { id: contribution.id, titleKey: contribution.titleKey, icon: contribution.icon });
    if (contribution.adminOnly === true) adminOnly.add(contribution.id);
    else adminOnly.delete(contribution.id);
  }
  const visible: SettingsShellGroup[] = [];
  for (const group of SETTINGS_TAB_GROUPS) {
    const tabs: SettingsShellTab[] = [];
    for (const id of group.tabs) {
      const def = defs.get(id);
      if (def === undefined) continue; // not contributed (yet) by the manager chunk
      if (!admin && adminOnly.has(id)) continue; // role trim (§11.1 visibility leg)
      if (id === "integrations" && !integrationsTabVisible()) continue;
      tabs.push(def);
    }
    if (tabs.length > 0) visible.push({ labelKey: group.labelKey, tabs });
  }
  return visible;
}

/** The default tab (naslo-9o28c): an ADMIN lands on the system overview
 * — the admin's first question is "how is the system" — but only when
 * the overview tab is actually in the visible set (before the manager
 * chunk contributes it, the first visible tab stays the answer). Every
 * other role keeps the first visible tab (desktop). */
function defaultTab(groups: ReadonlyArray<SettingsShellGroup>): string {
  const role = sessionStore.getState().role;
  if (role === ROLE_ADMIN && groups.some((g) => g.tabs.some((tab) => tab.id === "overview"))) {
    return "overview";
  }
  return groups[0]?.tabs[0]?.id ?? "security";
}

/** Renders one Settings window body: category navigation + active view.
 * The component owns its listeners and cleans them up when the window
 * record leaves the window manager (filesApp pattern). The window's
 * resourceKey deep-links the start tab (shell honors it only when the
 * tab is in the visible set — dashboard/adminSurface use it to land on
 * the storage/apps/integrations faces directly). */
export function renderSettingsApp(record: WindowRecord): HTMLElement {
  const winId = record.id;

  // Appearance switches (naslo-56j/naslo-8bzj): the shared dropdown
  // selectors are built once and moved into Desktop & Preferences on
  // each render. Their store subscriptions survive the move and teardown
  // still owns the single lifetime.
  const langSelector = renderLocaleSelector();
  const themeSelector = renderThemeSelector();

  // Preference sync honesty (naslo-d2up): the "saved on this device
  // only" notice is built ONCE, like the selectors — its subscription
  // follows the element across render() moves and teardown owns the
  // lifetime. The warning tone reuses the storageView warning shape.
  const prefsSyncNotice = (() => {
    const root = el("p", {
      class: "settings-error settings-warning",
      role: "status",
      "data-testid": "settings-preferences-unsynced",
      "data-i18n": "settings.preferences.unsynced",
    }, t("settings.preferences.unsynced"));
    const sync = (): void => {
      root.hidden = !prefsSyncStore.getState().stale;
    };
    const unsub = prefsSyncStore.subscribe(sync);
    sync();
    return { root, destroy: unsub };
  })();

  /** The preferences block the Desktop & Preferences tab embeds above
   * the appearance renderer's own rows (rebuilt per render, like the
   * old inline block; the long-lived selectors simply move in). */
  function preferencesBlock(): HTMLElement {
    const preferences = el("section", {
      class: "settings-preferences",
      "data-testid": "settings-preferences",
    });
    preferences.append(el("h3", {
      class: "settings-preferences-title",
      "data-i18n": "settings.preferences.title",
    }, t("settings.preferences.title")));
    const appearance = el("div", { class: "settings-appearance", "data-testid": "settings-appearance" });
    const languageRow = el("label", { class: "settings-preference-row" });
    languageRow.append(
      el("span", { class: "settings-preference-label", "data-i18n": "settings.preferences.language" },
        t("settings.preferences.language")),
      langSelector.root,
    );
    const themeRow = el("label", { class: "settings-preference-row" });
    themeRow.append(
      el("span", { class: "settings-preference-label", "data-i18n": "settings.preferences.theme" },
        t("settings.preferences.theme")),
      themeSelector.root,
    );
    appearance.append(languageRow, themeRow);
    // The shortcut master switch (naslo-53j.5, qna/06 §Q51 「允许用户全部
    // 关闭」): lives beside locale and theme as an infrequent personal
    // preference. Writing the store applies immediately — dispatch
    // consults the store at event time, no refresh — and persists via
    // the store's own localStorage key, like theme/locale.
    const shortcutsToggle = el("label", {
      class: "settings-preference-row settings-shortcuts-toggle",
      "data-testid": "settings-shortcuts-toggle",
    });
    const shortcutsBox = el("input", {
      type: "checkbox",
      "data-testid": "settings-shortcuts-disable-all",
    });
    shortcutsBox.checked = !shortcutsEnabledStore.getState().enabled;
    shortcutsBox.addEventListener("change", () => {
      shortcutsEnabledStore.getState().setEnabled(!shortcutsBox.checked);
    });
    shortcutsToggle.append(
      shortcutsBox,
      el("span", { "data-i18n": "settings.shortcuts.disableAll" }, t("settings.shortcuts.disableAll")),
    );
    appearance.append(shortcutsToggle);
    preferences.append(appearance);
    preferences.append(prefsSyncNotice.root);
    return preferences;
  }

  const box = renderSettingsShell({
    windowId: winId,
    rootTestId: `app-settings-${winId}`,
    appTitleKey: "app.settings.title",
    ...(record.resourceKey !== "" ? { initialTab: record.resourceKey } : {}),
    visibleGroups: visibleTabGroups,
    fallbackTab: defaultTab,
    renderTab: (tabId, panelContent) => {
      // A live contribution wins: the manager chunk's storage face
      // replaces the Core roots face by plain registration (no
      // capability guessing — the chunk IS the fact).
      const contributed = settingsContribution(tabId);
      if (contributed !== null) {
        contributed.render(panelContent);
        return;
      }
      if (tabId === "notifications") renderNotificationsView(panelContent);
      else if (tabId === "protection") renderProtectionView(panelContent);
      else if (tabId === "storage") renderCoreStorageView(panelContent); // Core face fallback
      else if (tabId === "integrations") renderIntegrationsView(panelContent);
      else if (tabId === "desktop") {
        renderDesktopAppearanceView(panelContent, preferencesBlock());
      } else if (tabId === "security") renderSecurityView(panelContent);
      else renderSessionsView(panelContent);
    },
    watchWindow: (cb) => {
      const unsubWm = windowManager.subscribe(() => {
        if (!windowManager.getState().windows.some((w) => w.id === winId)) cb();
      });
      return unsubWm;
    },
    onTeardown: teardown,
  });

  // Theme application mirrors the login page: the settings switch must
  // move <html data-theme> itself (the store is the only authority; no
  // system follow). main.ts holds a boot-time subscription too — this
  // one keeps the switch effective while the settings window is open
  // (component tests mount without main.ts).
  const unsubTheme = themeStore.subscribe((state) => {
    applyTheme(state.theme);
  });

  function teardown(): void {
    unsubTheme();
    langSelector.destroy();
    themeSelector.destroy();
    prefsSyncNotice.destroy();
  }

  return box;
}
