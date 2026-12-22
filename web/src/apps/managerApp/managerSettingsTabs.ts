/*
 * The management-plane settings tab contributions (统一设置宿主,
 * naslo-occ4i): the nine admin tabs that the manager lazy chunk adds to
 * the ONE Settings host at runtime. View SOURCES are unchanged — the
 * files still live where they always did (settingsApp/*, protocolsApp/*,
 * networkApp/*); this module only mounts them as contributions, and the
 * whole subtree is reachable ONLY through the manager lazy chunk
 * (nothing in the core entry's static graph imports it — pinned by the
 * canary reachability scan in scripts/verify-manager-lazy.mjs and
 * internal/web/embed_test.go).
 *
 * The "storage" contribution REPLACES the core host's Core-roots face by
 * plain registration (replace-by-id in settingsContributions.ts): the
 * full storage plane takes over the moment the chunk is live, and the
 * Core face stays the honest fallback whenever it is not.
 *
 * Authorization: every tab is admin-only (adminOnly on each
 * contribution — the §11.1 visibility leg; the host trims by role) and
 * every owning API plane keeps its backend g.admin gate (the authority;
 * per-tab evidence from the pre-split settingsApp.ts, preserved):
 *   - storage    → api/storage.ts + storageSpaces.ts + storageTopology.ts
 *   - sharing    → api/sharingAdmin.ts (internal/api/sharing.go)
 *   - protocols  → apps/protocolsApp/protocolsView.ts (sharing_gerbera.go /
 *     sharing_ftpsftp.go / s3gateway.go)
 *   - users      → api/identityAdmin.ts (internal/api/identity_admin.go)
 *   - services   → api/services.ts (internal/api/nativesvc.go)
 *   - apps       → api/apps.ts + integratedApps.ts (apps.go + catalog.go)
 *   - logs       → api/systemLogs.ts (internal/api/logs.go)
 *   - overview   → api/status.ts + setup.ts (status.go / setup.go)
 *   - network    → apps/networkApp (internal/api/network.go; the tab is
 *     the SAME view the standalone Network App mounts — the dual-entry
 *     shape is preserved, both entries live in the manager module)
 */
import type { SettingsTabContribution } from "../settingsApp/settingsContributions.ts";
import { renderStorageView } from "../settingsApp/storageView.ts";
import { renderSharingView } from "../settingsApp/sharingView.ts";
import { renderProtocolsView } from "../protocolsApp/protocolsView.ts";
import { renderUsersView } from "../settingsApp/usersView.ts";
import { renderNativeServicesView } from "../settingsApp/nativeServicesView.ts";
import { renderAppsView } from "../settingsApp/appsView.ts";
import { renderLogsView } from "../settingsApp/logsView.ts";
import { renderOverviewView } from "../settingsApp/overviewView.ts";
import { mountNetworkView } from "../networkApp/networkApp.ts";

export const MANAGER_SETTINGS_TABS: readonly SettingsTabContribution[] = [
  { id: "storage", titleKey: "settings.nav.storage", icon: "hard-drive", adminOnly: true, render: renderStorageView },
  { id: "sharing", titleKey: "settings.nav.sharing", icon: "share", adminOnly: true, render: renderSharingView },
  // naslo-9o28c: protocols carried the same glyph as integrations —
  // settings-2 reads as "protocol configuration" and frees layers.
  { id: "protocols", titleKey: "settings.nav.protocols", icon: "settings-2", adminOnly: true, render: renderProtocolsView },
  { id: "users", titleKey: "settings.nav.users", icon: "users", adminOnly: true, render: renderUsersView },
  { id: "services", titleKey: "settings.nav.services", icon: "server", adminOnly: true, render: renderNativeServicesView },
  { id: "apps", titleKey: "settings.nav.apps", icon: "layout-grid", adminOnly: true, render: renderAppsView },
  { id: "logs", titleKey: "settings.nav.logs", icon: "file", adminOnly: true, render: renderLogsView },
  { id: "overview", titleKey: "settings.nav.overview", icon: "activity", adminOnly: true, render: renderOverviewView },
  { id: "network", titleKey: "settings.nav.network", icon: "network", adminOnly: true, render: mountNetworkView },
];
