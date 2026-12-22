/*
 * Refresh (F5) restore model for the window manager (issue naslo-53j.2,
 * architecture.md §11.1: "刷新可恢复当前打开的 App,不强制恢复全部几何").
 *
 * localStorage holds ONLY the open-app list — [{app, resourceKey?}] in
 * the window manager's current array order — never geometry, never window status. A new
 * session (clean desktop) starts from empty storage; after F5 every
 * recorded app re-opens at its DEFAULT geometry. Malformed entries and
 * unknown app ids are dropped on load (the registry is the authority).
 *
 * The store factory wires this in: createWindowManager({restore:true})
 * seeds windows from storage, then every state change re-serializes.
 */
import type { WindowRecord } from "./types.ts";
import type { OpenOptions } from "./windowManager.ts";

export const OPEN_APPS_STORAGE_KEY = "naslo.wm.openApps";

/** Serialized form of one open window: app id + optional resource key. */
export interface OpenAppEntry {
  app: string;
  resourceKey?: string;
}

export interface NormalizedEntry {
  app: string;
  resourceKey: string;
}

export function serializeOpenApps(windows: readonly WindowRecord[]): string {
  const entries: OpenAppEntry[] = windows.map((w) =>
    w.resourceKey === "" ? { app: w.appId } : { app: w.appId, resourceKey: w.resourceKey },
  );
  return JSON.stringify(entries);
}

/** Parses stored JSON into validated entries; anything malformed is
 * dropped, never guessed (a corrupt list means "clean desktop", not a
 * crash). */
export function parseOpenApps(raw: string | null): NormalizedEntry[] {
  if (raw === null || raw === "") return [];
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return [];
  }
  if (!Array.isArray(parsed)) return [];
  const out: NormalizedEntry[] = [];
  for (const item of parsed) {
    if (item === null || typeof item !== "object") continue;
    const app = (item as { app?: unknown }).app;
    if (typeof app !== "string" || app === "") continue;
    const resourceKey = (item as { resourceKey?: unknown }).resourceKey;
    out.push({ app, resourceKey: typeof resourceKey === "string" ? resourceKey : "" });
  }
  return out;
}

export type OpenFn = (appId: string, options?: OpenOptions) => string | null;

/** Entries the F5 restore could NOT open because their app was not in
 * the registry at restore time (naslo-rpjx: manager-module apps register
 * only after their lazy chunk loads). The snapshot is taken at store
 * creation — the first persist write re-serializes the CURRENT open set,
 * erasing them from storage — so the manager chunk's register.ts replays
 * them from here once registration lands. */
let restoreDropped: NormalizedEntry[] = [];

/** The restore-time snapshot of entries the registry did not know yet.
 * Read-only copy; cleared by takeRestoreDroppedApps. */
export function restoreDroppedApps(): readonly NormalizedEntry[] {
  return [...restoreDropped];
}

/** Consumes the snapshot (the replay is once per registration). */
export function takeRestoreDroppedApps(): NormalizedEntry[] {
  const out = restoreDropped;
  restoreDropped = [];
  return out;
}

/** Test helper: clears the snapshot (isolated cycles). */
export function resetRestoreDroppedApps(): void {
  restoreDropped = [];
}

/** Clears the recorded open-app list (naslo-y6lj ①): the shell's teardown
 * path (mid-session 401 → login) calls this after closing the windows, so
 * the NEXT mount judges itself a fresh session (§11.1: 真正的新登录会话不
 * 恢复旧 Workspace — the fresh-login Dashboard default applies again)
 * instead of a returning session with a recorded empty desktop. Storage
 * failures stay silent — persistence is a courtesy, never a blocker. */
export function clearOpenAppsPersistence(): void {
  try {
    localStorage.removeItem(OPEN_APPS_STORAGE_KEY);
  } catch {
    // storage unavailable: nothing recorded, nothing to clear.
  }
}

/** Reads the stored list and opens each recorded app (default geometry).
 * Returns the persist function to subscribe to store changes; calling it
 * writes the CURRENT open set back, normalizing away entries the registry
 * no longer knows. */
export function attachOpenAppsPersistence(
  getWindows: () => readonly WindowRecord[],
  open: OpenFn,
): () => void {
  let raw: string | null = null;
  try {
    raw = localStorage.getItem(OPEN_APPS_STORAGE_KEY);
  } catch {
    // storage unavailable: this session is a clean desktop.
  }
  for (const entry of parseOpenApps(raw)) {
    if (open(entry.app, { resourceKey: entry.resourceKey, allowDuplicate: true }) === null) {
      // Not a corrupt entry — an app the registry does not know YET
      // (manager-module apps register after their chunk loads). Keep it
      // for the registration replay (restoreDroppedApps above); the
      // registry stays the authority (never-opened garbage stays inert).
      restoreDropped.push(entry);
    }
  }
  return () => {
    try {
      localStorage.setItem(OPEN_APPS_STORAGE_KEY, serializeOpenApps(getWindows()));
    } catch {
      // persistence is a courtesy, never a blocker (mirrors i18n/theme).
    }
  };
}
