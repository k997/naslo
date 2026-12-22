/*
 * Manager app descriptors (naslo-rpjx Phase 3, single-build ruling): the
 * apps the MANAGEMENT plane contributes to the shell registry. They are
 * registered by this module's sibling register.ts, which the shell loads
 * ONLY through a build-time dynamic import (apps/managerApp/register.ts —
 * Vite emits it as a lazy chunk of the ONE dist; nothing in the core
 * entry's static graph imports anything under apps/managerApp/, pinned by
 * the canary reachability scan in internal/web/embed_test.go and
 * web/scripts/verify-manager-lazy.mjs).
 *
 *   - network: the standalone advanced-network app (naslo-5i6j,
 *     adminOnly since naslo-qom4). Unchanged host view
 *     (networkApp.renderNetworkApp); single module graph — the view
 *     subscribes the shared i18n/windowManager singletons directly.
 *
 * The former manager-settings HOST app is retired (统一设置宿主,
 * naslo-occ4i): its nine management tabs now join the ONE core Settings
 * host as runtime contributions (managerSettingsTabs.ts over
 * settingsApp/settingsContributions.ts) — same lazy chunk, same gates,
 * one settings surface.
 *
 * Copy contract: titleKey binds a catalog key of the shared catalog.
 */
import type { AppDescriptor } from "../registry.ts";
import { renderNetworkApp } from "../networkApp/networkApp.ts";

/** Network (naslo-5i6j): the same host observation/configuration view is
 * reachable directly from Launcher and from the Settings host's network
 * tab. Singleton; the whole surface's verbs are admin-gated on the API
 * side (internal/api/network.go) — the entry itself is pruned for
 * non-admins (§11.1 visibility leg) and for deployments without a usable
 * manager module (the registry's module axis, naslo-rpjx). */
export const managerNetworkApp: AppDescriptor = {
  id: "network",
  titleKey: "app.network.title",
  icon: "⌁",
  policy: "singleton",
  defaultGeometry: { w: 880, h: 600 },
  adminOnly: true,
  module: "manager",
  component: renderNetworkApp,
};

/** i18n keys this module depends on (compile-time guard, mirrors
 * builtins.ts BUILT_IN_COPY_KEYS). */
export const MANAGER_APP_COPY_KEYS: readonly ["app.network.title"] = [
  "app.network.title",
];

/** The registration set register.ts hands to the registry. */
export const MANAGER_APPS: readonly AppDescriptor[] = [managerNetworkApp];
