/*
 * Window manager state machine (issue naslo-53j.2, architecture.md §11.1).
 * A zustand vanilla store (framework-agnostic, same discipline as the
 * 53j.1 skeleton) owning:
 *
 *  - windows:   WindowRecord[] — geometry as a pure numeric model,
 *               status ∈ normal | minimized | maximized, z stacking.
 *  - focus:     exactly one window is focused at any moment (monotonic);
 *               focusing raises the window to the top of the stack. move/
 *               resize also raise the touched window (naslo-20g0) without
 *               stealing focus.
 *  - policy:    open() consults the app registry's WindowPolicy
 *               (singleton / multi / per-resource — see wm/types.ts).
 *
 * Every mutation is a named action, so the acceptance sequence
 * open → move → resize → minimize → restore → maximize → unmaximize →
 * close is asserted on store state alone, without a DOM. The DOM layer
 * (pages/desktop.ts) renders from this store and calls these actions.
 *
 * Persistence: the default export restores the open-app list from
 * localStorage (F5 restores apps, never geometry); a new session opens
 * on a clean desktop. Tests create isolated stores via the factory with
 * persistence/restore switched off.
 */
import { createStore } from "zustand/vanilla";
import type { StoreApi } from "zustand/vanilla";
import { getApp } from "../apps/registry.ts";
import { attachOpenAppsPersistence, OPEN_APPS_STORAGE_KEY } from "./persistence.ts";
import {
  DESKTOP_AREA,
  cascadeGeometry,
  clampGeometry,
  findWindowByPolicy,
  topmostVisible,
  type WindowRecord,
} from "./types.ts";

export interface OpenOptions {
  /** Resource key for per-resource apps ("" = app-level window). */
  resourceKey?: string;
  /** Explicit geometry (numeric model); omitted → default cascade. */
  x?: number;
  y?: number;
  w?: number;
  h?: number;
  /** Internal: the F5 restore path replays recorded entries verbatim. */
  allowDuplicate?: boolean;
}

export interface WindowManagerState {
  readonly windows: readonly WindowRecord[];
  readonly focusedWindowId: string | null;
  /** Opens per policy. Returns the window id (new or the policy hit),
   * or null when the app id is not registered. */
  open(appId: string, options?: OpenOptions): string | null;
  close(windowId: string): void;
  focus(windowId: string): void;
  minimize(windowId: string): void;
  /** Minimized (or maximized) → normal, focused. Geometry is preserved. */
  restore(windowId: string): void;
  maximize(windowId: string): void;
  unmaximize(windowId: string): void;
  move(windowId: string, x: number, y: number): void;
  resize(windowId: string, w: number, h: number): void;
  /** Test/session helper: closes every window, clears focus. */
  closeAll(): void;
}

export interface WindowManagerOptions {
  /** Seed the store from the persisted open-app list (F5 restore). */
  restore?: boolean;
  /** Subscribe the persist hook (writes the open-app list on changes). */
  persist?: boolean;
}

export type WindowManagerStore = StoreApi<WindowManagerState>;

/** The stacking counter's ceiling (naslo-y2ho4). Windows paint from an
 * inline z-index inside the window tier; the shell's floating chrome (dock
 * menus, task center, notification panels) sits at `--naslo-z-panel: 5000`
 * (styles/tokens.css). An unbounded counter would eventually paint windows
 * over that chrome after ~5000 raise events in one session, so the counter
 * rotates the whole tier before it reaches the panel floor.
 *
 * Rotation contract: every live window is renumbered 1..n in its current
 * relative z order (the observable stacking is preserved bit-for-bit, the
 * array order is untouched so persistence is unchanged), then the raised
 * window takes n+1. The value only ever reaches the practical window count,
 * which is far below the panel tier; the invariant is "the cap must exceed
 * the number of open windows", i.e. no session opens ~5000 windows. */
export const Z_WINDOW_CAP = 4900;

export function createWindowManager(options: WindowManagerOptions = {}): WindowManagerStore {
  let idSeq = 0;
  let zSeq = 0;

  /** The whole-tier rotation, run before every raise once the counter has
   * reached the cap. Pure renumbering: statuses, geometry, focus and the
   * array order all stay as they are — only the z integers move, so the
   * rendered stacking (and the F5 open-app list) cannot change. */
  function rotateZ(windows: readonly WindowRecord[]): WindowRecord[] {
    const ranked = [...windows].sort((a, b) => a.z - b.z);
    const rank = new Map(ranked.map((w, index) => [w.id, index + 1] as const));
    zSeq = ranked.length;
    return windows.map((w) => ({ ...w, z: rank.get(w.id) ?? w.z }));
  }

  /** The next stacking value for one raise: rotate the tier first when the
   * counter is at the cap, then bump. Returns the (possibly renumbered)
   * window list the caller maps over. */
  function nextRaise(windows: readonly WindowRecord[]): { windows: WindowRecord[]; z: number } {
    const base = zSeq >= Z_WINDOW_CAP ? rotateZ(windows) : [...windows];
    return { windows: base, z: ++zSeq };
  }

  const store = createStore<WindowManagerState>((set, get) => ({
    windows: [],
    focusedWindowId: null,

    open(appId, openOptions = {}) {
      const descriptor = getApp(appId);
      if (descriptor === undefined) return null;
      const resourceKey = openOptions.resourceKey ?? "";
      const current = get();

      if (openOptions.allowDuplicate !== true) {
        const existing = findWindowByPolicy(current.windows, descriptor.policy, appId, resourceKey);
        if (existing !== undefined) {
          // Policy hit: never a second window — focus + raise, and bring
          // a minimized window back (open is how launcher/taskbar summon).
          const raised = nextRaise(current.windows);
          set(() => ({
            windows: raised.windows.map((w) =>
              w.id === existing.id
                ? { ...w, z: raised.z, status: w.status === "minimized" ? ("normal" as const) : w.status }
                : w,
            ),
            focusedWindowId: existing.id,
          }));
          return existing.id;
        }
      }

      const geometry =
        openOptions.x !== undefined &&
        openOptions.y !== undefined &&
        openOptions.w !== undefined &&
        openOptions.h !== undefined
          ? clampGeometry({ x: openOptions.x, y: openOptions.y, w: openOptions.w, h: openOptions.h })
          : cascadeGeometry(current.windows.length, descriptor.defaultGeometry);

      const raised = nextRaise(current.windows);
      const record: WindowRecord = {
        id: `w${String(++idSeq)}`,
        appId,
        resourceKey,
        status: "normal",
        geometry,
        restoreGeometry: null,
        z: raised.z,
      };
      set(() => ({ windows: [...raised.windows, record], focusedWindowId: record.id }));
      return record.id;
    },

    close(windowId) {
      set((s) => {
        const windows = s.windows.filter((w) => w.id !== windowId);
        return {
          windows,
          // Focus is monotonic: the closing window hands over to the
          // topmost visible survivor (or null when the desktop empties).
          focusedWindowId:
            s.focusedWindowId === windowId ? topmostVisible(windows) : s.focusedWindowId,
        };
      });
    },

    focus(windowId) {
      if (!get().windows.some((w) => w.id === windowId)) return;
      const raised = nextRaise(get().windows);
      set(() => ({
        windows: raised.windows.map((w) => (w.id === windowId ? { ...w, z: raised.z } : w)),
        focusedWindowId: windowId,
      }));
    },

    minimize(windowId) {
      set((s) => {
        const windows = s.windows.map((w) =>
          w.id === windowId ? { ...w, status: "minimized" as const } : w,
        );
        return {
          windows,
          // Focus is monotonic: a minimized window can be focused.
          focusedWindowId:
            s.focusedWindowId === windowId ? topmostVisible(windows) : s.focusedWindowId,
        };
      });
    },

    restore(windowId) {
      const raised = nextRaise(get().windows);
      set(() => ({
        windows: raised.windows.map((w) => {
          if (w.id !== windowId) return w;
          const geometry =
            w.status === "maximized" && w.restoreGeometry !== null ? w.restoreGeometry : w.geometry;
          return { ...w, status: "normal" as const, restoreGeometry: null, geometry, z: raised.z };
        }),
        focusedWindowId: windowId,
      }));
    },

    maximize(windowId) {
      const raised = nextRaise(get().windows);
      set(() => ({
        windows: raised.windows.map((w) => {
          if (w.id !== windowId || w.status === "maximized") return w;
          return {
            ...w,
            status: "maximized" as const,
            restoreGeometry: w.geometry,
            geometry: { ...DESKTOP_AREA },
            z: raised.z,
          };
        }),
        focusedWindowId: windowId,
      }));
    },

    unmaximize(windowId) {
      const raised = nextRaise(get().windows);
      set(() => ({
        windows: raised.windows.map((w) => {
          if (w.id !== windowId || w.status !== "maximized") return w;
          return {
            ...w,
            status: "normal" as const,
            geometry: w.restoreGeometry ?? cascadeGeometry(0),
            restoreGeometry: null,
            z: raised.z,
          };
        }),
        focusedWindowId: windowId,
      }));
    },

    move(windowId, x, y) {
      // Raise on touch (naslo-20g0): a moved window comes to the top of the
      // stack — the drag that starts on a covered window must not leave it
      // buried. Raising is a z bump only; focus stays with the shell's
      // click-to-focus binding (move never steals focus by itself).
      if (!get().windows.some((w) => w.id === windowId)) return;
      const raised = nextRaise(get().windows);
      set(() => ({
        windows: raised.windows.map((w) =>
          w.id === windowId
            ? { ...w, geometry: clampGeometry({ ...w.geometry, x, y }), z: raised.z }
            : w,
        ),
      }));
    },

    resize(windowId, w, h) {
      // Same raise-on-touch semantics as move (naslo-20g0).
      if (!get().windows.some((rec) => rec.id === windowId)) return;
      const raised = nextRaise(get().windows);
      set(() => ({
        windows: raised.windows.map((rec) =>
          rec.id === windowId
            ? { ...rec, geometry: clampGeometry({ ...rec.geometry, w, h }), z: raised.z }
            : rec,
        ),
      }));
    },

    closeAll() {
      set({ windows: [], focusedWindowId: null });
    },
  }));

  const attach = options.restore === true || options.persist === true;
  if (attach) {
    const persist = attachOpenAppsPersistence(
      () => store.getState().windows,
      (appId, openOptions) => store.getState().open(appId, openOptions),
    );
    // Normalize a stored list once at creation (drop unknown app ids) —
    // but ONLY when a list was actually recorded: writing "[]" for a
    // fresh session would fake the desktop's returning-session signal
    // (key PRESENCE means "the user recorded something", an empty list
    // is a real recorded empty desktop, an ABSENT key is a fresh login).
    try {
      if (localStorage.getItem(OPEN_APPS_STORAGE_KEY) !== null) persist();
    } catch {
      // storage unavailable: nothing recorded, nothing to normalize.
    }
    store.subscribe(persist);
  }

  return store;
}

/**
 * The application-wide window manager. Restore is on: a fresh page load
 * re-opens the recorded app set at default geometry (F5 model); an empty
 * storage (new session) is the clean desktop.
 */
export const windowManager: WindowManagerStore = createWindowManager({ restore: true, persist: true });
