/*
 * Settings tab contributions (统一设置宿主, naslo-occ4i): the runtime seam
 * over which the manager lazy chunk adds the management-plane tabs to the
 * ONE Settings host. The core host (settingsApp.ts) statically owns the
 * content tabs; this module carries ONLY the contributed vocabulary —
 * nothing here imports a view, so the core entry's static graph stays free
 * of manager code (pinned by the canary reachability scan in
 * scripts/verify-manager-lazy.mjs and internal/web/embed_test.go).
 *
 * Replace-by-id semantics: the manager chunk registers once per session
 * (register.ts, after the capability-driven dynamic import); a "storage"
 * contribution REPLACES the core host's Core-roots face with the full
 * storage plane the moment that chunk is actually live — the face flip is
 * driven by real loaded code, never by a capability guess. The settings
 * shell subscribes and re-renders once per register call; on a Core-only
 * deployment (or before the chunk lands, or after a failed load) no
 * registration happens and the host renders the Core face.
 *
 * Presentation only: every contribution's owning API plane keeps its
 * backend gate (role evidence rides on each contribution as adminOnly).
 */
import type { CatalogKey } from "../../i18n.ts";
import type { FunctionalIconName } from "../../ui/icons/index.ts";

/** One manager-contributed settings tab (nav def + body renderer). */
export interface SettingsTabContribution {
  readonly id: string;
  readonly titleKey: CatalogKey;
  readonly icon: FunctionalIconName;
  /** The tab renders only for the server-projected ADMIN role (the
   * visibility leg of §11.1; the backend gate stays the authority). */
  readonly adminOnly?: boolean;
  readonly render: (root: HTMLElement) => void;
}

const contributions = new Map<string, SettingsTabContribution>();
const listeners = new Set<() => void>();

/** Registers (or replaces, by id) a batch of contributions and notifies
 * the shell once per call. */
export function registerSettingsContributions(tabs: readonly SettingsTabContribution[]): void {
  for (const tab of tabs) contributions.set(tab.id, tab);
  for (const fn of [...listeners]) fn();
}

/** The live contribution for one tab id, or null when the owning chunk
 * has not registered it (the tab is then absent from the nav). */
export function settingsContribution(id: string): SettingsTabContribution | null {
  return contributions.get(id) ?? null;
}

/** Snapshot of the registered contributions (registration order). */
export function settingsContributions(): readonly SettingsTabContribution[] {
  return [...contributions.values()];
}

/** Subscribes to registration changes (the shell re-renders its nav and
 * panel). Returns the unsubscribe function. */
export function subscribeSettingsContributions(fn: () => void): () => void {
  listeners.add(fn);
  return () => {
    listeners.delete(fn);
  };
}

/** Test isolation helper (mirrors registry.ts resetApps). */
export function resetSettingsContributions(): void {
  contributions.clear();
  for (const fn of [...listeners]) fn();
}
