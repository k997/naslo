/*
 * App registry (issue naslo-53j.2, architecture.md §11.1): every desktop
 * app is one descriptor {id, titleKey, icon, policy, component}. The
 * window manager reads policy from here when open() decides whether a new
 * window may be created; the launcher and the global-search index read the
 * app list. Titles are i18n catalog keys (copy contract from 53j.1), and
 * icons are non-copy glyphs (no translation surface).
 */
import type { CatalogKey } from "../i18n.ts";
import { capabilitiesStore } from "../store/capabilities.ts";
import type { WindowRecord, WindowPolicy } from "../wm/types.ts";

export type { WindowPolicy } from "../wm/types.ts";

/** An app component renders the body of one window. It receives the full
 * window record (resourceKey matters for Files-style multi windows) and
 * returns its root element. Components are pure DOM factories; any store
 * subscription they need is their own business. */
export type AppComponent = (record: WindowRecord) => HTMLElement;

export interface AppDescriptor {
  readonly id: string;
  readonly titleKey: CatalogKey;
  readonly icon: string;
  readonly policy: WindowPolicy;
  readonly component: AppComponent;
  /** naslo-qom4: management-only surface (Network 高级网络管理); see
   * roleSeesApp — enumerated launch surfaces prune it for non-admins. */
  readonly adminOnly?: boolean;
  /** naslo-rpjx (Phase 3): apps contributed by the manager lazy chunk
   * (registered at runtime through apps/managerApp/register.ts, never
   * statically imported by the core entry). module === "manager" adds the
   * capability gate on top of the role gate — see moduleSeesApp. */
  readonly module?: "manager";
  /** Preferred open geometry for this app's windows. x/y are optional and
   * cascade from the shell defaults when omitted; w/h remain app-specific. */
  readonly defaultGeometry?: {
    readonly x?: number;
    readonly y?: number;
    readonly w: number;
    readonly h: number;
  };
}

const apps = new Map<string, AppDescriptor>();
const order: string[] = [];
const listeners = new Set<() => void>();

/** naslo-qom4: apps whose entire surface is NAS administration. The
 * launcher/desktop/search enumerations prune them fail-closed (anything
 * but the server-projected "ADMIN" role hides the entry); direct opening
 * still resolves via getApp, and the owning API planes keep their backend
 * admin gates — this is the visibility leg of §11.1, not the authority. */
function roleSeesApp(role: string, app: AppDescriptor): boolean {
  return app.adminOnly !== true || role === "ADMIN";
}

/** naslo-rpjx: the capability axis on top of the role axis. A manager-
 * module app is enumerable only when the deployment reports the manager
 * module installed && permitted && available (store/capabilities.ts,
 * fail-closed for an unread/absent row). The registry holds manager apps
 * only after their chunk registered them, so this gate mostly answers
 * the mid-session direction: manager stopped answering (available=false
 * on a later read) hides the entries that could no longer mount. The
 * later read exists since naslo-lgrh — the shell task center's poll tick
 * re-reads the face (see shell/taskCenter.ts); the desktop rebuilds its
 * enumerations on the store's subscribe seam. */
function moduleSeesApp(app: AppDescriptor): boolean {
  if (app.module !== "manager") return true;
  const m = capabilitiesStore.getState().modules["manager"];
  return m?.installed === true && m.permitted === true && m.available === true;
}

/** Registers (or replaces) one app descriptor. Built-ins self-register on
 * module load; the manager chunk registers manager-module apps at
 * runtime; tests register fixtures. Every registration notifies the
 * registry listeners (the desktop rebuilds its launcher/desktop icon
 * surfaces — the same re-render contract the shell stores carry). */
export function registerApp(app: AppDescriptor): void {
  if (!apps.has(app.id)) order.push(app.id);
  apps.set(app.id, app);
  for (const fn of [...listeners]) fn();
}

/** Subscribes to registration changes (naslo-rpjx): the desktop shell
 * re-enumerates the launcher/desktop icons when the set of registered
 * apps changes (the manager chunk registering after load). */
export function subscribeRegistry(fn: () => void): () => void {
  listeners.add(fn);
  return () => {
    listeners.delete(fn);
  };
}

export function getApp(id: string): AppDescriptor | undefined {
  return apps.get(id);
}

/** Registration order: the launcher and the search index iterate this. */
export function listApps(): readonly AppDescriptor[] {
  return order.map((id) => apps.get(id)).filter((a): a is AppDescriptor => a !== undefined);
}

/** naslo-qom4: listApps pruned to what the CURRENT server-projected role may
 * know about (fail-closed: absent/unknown role sees the non-admin set).
 * naslo-rpjx: manager-module apps additionally require the deployment's
 * manager capability axes (installed && permitted && available). */
export function listVisibleApps(role: string): readonly AppDescriptor[] {
  return listApps().filter((a) => roleSeesApp(role, a) && moduleSeesApp(a));
}

/** Test helper: drops all registrations (built-ins re-register via
 * ensureBuiltInAppsRegistered in apps/builtins.ts). */
export function resetApps(): void {
  apps.clear();
  order.length = 0;
  for (const fn of [...listeners]) fn();
}
