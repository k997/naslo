/*
 * Window manager value types (issue naslo-53j.2). Pure data: geometry is
 * a numeric {x,y,w,h} model (the DOM layer maps it to CSS positioning),
 * window status is a closed state set, and WindowPolicy is the app-level
 * rule that decides when open() may create a new window.
 *
 * WindowPolicy semantics:
 *  - "singleton":    one window per app id, app-wide. A second open of
 *                    the same app focuses the existing window (and
 *                    un-minimizes it); no second window is ever created,
 *                    regardless of resourceKey. (Dashboard, Settings)
 *  - "multi":        every open() creates a new window; the app manages
 *                    as many windows as the user opens. (Files)
 *  - "per-resource": one window per (appId, resourceKey) pair — opening
 *                    the same resource key is idempotent (focus + raise),
 *                    opening a different key creates a sibling window.
 *                    (Future: Container Logs, Shares per folder.)
 */

export interface Geometry {
  x: number;
  y: number;
  w: number;
  h: number;
}

export type WindowStatus = "normal" | "minimized" | "maximized";

export type WindowPolicy = "singleton" | "multi" | "per-resource";

export interface WindowRecord {
  readonly id: string;
  readonly appId: string;
  /** "" is the app-level window (most apps never set one). For
   * per-resource apps it is the resource key the window is bound to. */
  readonly resourceKey: string;
  status: WindowStatus;
  /** Current geometry. While maximized it equals DESKTOP_AREA. */
  geometry: Geometry;
  /** Geometry to return to on unmaximize / restore-from-maximized. */
  restoreGeometry: Geometry | null;
  /** Stacking order; higher z is above. Assigned by the store. */
  z: number;
}

/** The logical desktop area windows live in (numeric model; the DOM
 * layer sizes the window layer to the viewport, tests pin this table). */
export const DESKTOP_AREA: Geometry = Object.freeze({ x: 0, y: 0, w: 1920, h: 1080 });

/** Default geometry for the first window of a session; later windows of
 * the same open batch cascade diagonally. Restored (F5) windows land on
 * this table — geometry is deliberately never persisted. */
export const DEFAULT_GEOMETRY: Geometry = Object.freeze({ x: 80, y: 64, w: 720, h: 480 });

export const CASCADE_STEP = 32;

export const MIN_SIZE: { w: number; h: number } = Object.freeze({ w: 240, h: 160 });

/** Default geometry for the first window of a session; later windows of
 * the same open batch cascade diagonally. App geometry overrides the
 * default origin and size; restored (F5) windows land on this table —
 * geometry is deliberately never persisted. */
export function cascadeGeometry(
  index: number,
  preferred?: { readonly x?: number; readonly y?: number; readonly w: number; readonly h: number },
): Geometry {
  const offset = index * CASCADE_STEP;
  return {
    x: (preferred?.x ?? DEFAULT_GEOMETRY.x) + offset,
    y: (preferred?.y ?? DEFAULT_GEOMETRY.y) + offset,
    w: preferred?.w ?? DEFAULT_GEOMETRY.w,
    h: preferred?.h ?? DEFAULT_GEOMETRY.h,
  };
}

/** Clamps a geometry into the desktop area: origin keeps the title bar
 * reachable, size respects MIN_SIZE and the area bounds. */
export function clampGeometry(g: Geometry): Geometry {
  const w = Math.min(Math.max(g.w, MIN_SIZE.w), DESKTOP_AREA.w);
  const h = Math.min(Math.max(g.h, MIN_SIZE.h), DESKTOP_AREA.h);
  const x = Math.min(Math.max(g.x, DESKTOP_AREA.x), DESKTOP_AREA.x + DESKTOP_AREA.w - w);
  const y = Math.min(Math.max(g.y, DESKTOP_AREA.y), DESKTOP_AREA.y + DESKTOP_AREA.h - h);
  return { x, y, w, h };
}

/** Policy lookup for open(): finds the window (if any) that the policy
 * says already represents this (appId, resourceKey) request. */
export function findWindowByPolicy(
  windows: readonly WindowRecord[],
  policy: WindowPolicy,
  appId: string,
  resourceKey: string,
): WindowRecord | undefined {
  switch (policy) {
    case "singleton":
      return windows.find((w) => w.appId === appId);
    case "per-resource":
      return windows.find((w) => w.appId === appId && w.resourceKey === resourceKey);
    case "multi":
      return undefined;
  }
}

/** The window that receives focus when the focused one goes away: the
 * visible window (non-minimized) with the highest z, or null. */
export function topmostVisible(windows: readonly WindowRecord[]): string | null {
  let best: WindowRecord | null = null;
  for (const w of windows) {
    if (w.status === "minimized") continue;
    if (best === null || w.z > best.z) best = w;
  }
  return best === null ? null : best.id;
}
