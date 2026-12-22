/*
 * Window manager state machine tests (issue naslo-53j.2 acceptance:
 * "窗口操作 e2e:open→move→resize→minimize→restore→maximize→close 逐断言"
 * plus WindowPolicy semantics). The store is the whole contract, so every
 * assertion runs on state — no DOM required (the DOM binding is covered
 * in pages/desktop.test.ts).
 */
import { beforeEach, describe, expect, it } from "vitest";
import { createWindowManager, type WindowManagerStore } from "./windowManager.ts";
import { OPEN_APPS_STORAGE_KEY, serializeOpenApps } from "./persistence.ts";
import { DESKTOP_AREA, MIN_SIZE } from "./types.ts";
import type { WindowPolicy, WindowRecord } from "./types.ts";
import { registerApp, resetApps, listApps, getApp } from "../apps/registry.ts";
import { ensureBuiltInAppsRegistered, resetBuiltInRegistrationFlag } from "../apps/builtins.ts";
import type { AppDescriptor } from "../apps/registry.ts";

function stubApp(id: string, policy: WindowPolicy): AppDescriptor {
  return {
    id,
    titleKey: "app.dashboard.title",
    icon: "◆",
    policy,
    component: (record: WindowRecord) => {
      const node = document.createElement("div");
      node.dataset["testid"] = `stub-${record.id}`;
      return node;
    },
  };
}

function findWindow(store: WindowManagerStore, id: string): WindowRecord {
  const found = store.getState().windows.find((w) => w.id === id);
  if (found === undefined) throw new Error(`window ${id} not found`);
  return found;
}

function opened(store: WindowManagerStore, appId: string): WindowRecord[] {
  return store.getState().windows.filter((w) => w.appId === appId);
}

function openId(store: WindowManagerStore, appId: string, resourceKey?: string): string {
  const id = store.getState().open(appId, resourceKey === undefined ? {} : { resourceKey });
  if (id === null) throw new Error(`app ${appId} is not registered`);
  return id;
}

beforeEach(() => {
  resetApps();
  resetBuiltInRegistrationFlag();
  ensureBuiltInAppsRegistered();
});

describe("window lifecycle state machine", () => {
  it("runs open → move → resize → minimize → restore → maximize → unmaximize → close with per-step assertions", () => {
    const store = createWindowManager();
    const id = openId(store, "dashboard");

    // open: one window, focused, normal, and at the app's preferred
    // centered floating geometry.
    expect(store.getState().windows).toHaveLength(1);
    expect(store.getState().focusedWindowId).toBe(id);
    let win = findWindow(store, id);
    expect(win.appId).toBe("dashboard");
    expect(win.status).toBe("normal");
    expect(win.geometry).toEqual({ x: 176, y: 64, w: 1040, h: 640 });
    expect(win.restoreGeometry).toBeNull();

    // move: x/y change, size untouched (the app's preferred size).
    store.getState().move(id, 120, 60);
    win = findWindow(store, id);
    expect(win.geometry).toEqual({ x: 120, y: 60, w: 1040, h: 640 });

    // resize: w/h change, position untouched.
    store.getState().resize(id, 800, 600);
    win = findWindow(store, id);
    expect(win.geometry).toEqual({ x: 120, y: 60, w: 800, h: 600 });

    // minimize: status flips, focus released (no window focused).
    store.getState().minimize(id);
    win = findWindow(store, id);
    expect(win.status).toBe("minimized");
    expect(store.getState().focusedWindowId).toBeNull();

    // restore: back to normal, re-focused, geometry preserved.
    store.getState().restore(id);
    win = findWindow(store, id);
    expect(win.status).toBe("normal");
    expect(store.getState().focusedWindowId).toBe(id);
    expect(win.geometry).toEqual({ x: 120, y: 60, w: 800, h: 600 });

    // maximize: full desktop area, previous geometry parked in restoreGeometry.
    store.getState().maximize(id);
    win = findWindow(store, id);
    expect(win.status).toBe("maximized");
    expect(win.geometry).toEqual({ ...DESKTOP_AREA });
    expect(win.restoreGeometry).toEqual({ x: 120, y: 60, w: 800, h: 600 });

    // unmaximize: exact geometry return.
    store.getState().unmaximize(id);
    win = findWindow(store, id);
    expect(win.status).toBe("normal");
    expect(win.geometry).toEqual({ x: 120, y: 60, w: 800, h: 600 });
    expect(win.restoreGeometry).toBeNull();

    // close: window gone, focus cleared.
    store.getState().close(id);
    expect(store.getState().windows).toHaveLength(0);
    expect(store.getState().focusedWindowId).toBeNull();
  });

  it("uses distinct floating sizes for Dashboard, Files, and Settings", () => {
    const expected = {
      dashboard: { x: 176, y: 64, w: 1040, h: 640 },
      files: { x: 156, y: 64, w: 1080, h: 640 },
      settings: { x: 196, y: 64, w: 1000, h: 640 },
    } as const;

    for (const [appId, geometry] of Object.entries(expected)) {
      const store = createWindowManager();
      const id = store.getState().open(appId);
      expect(id).not.toBeNull();
      expect(store.getState().windows[0]?.geometry).toEqual(geometry);
    }
  });

  it("clamps move and resize into the numeric desktop model", () => {
    const store = createWindowManager();
    const id = openId(store, "dashboard");
    store.getState().move(id, -500, -999);
    expect(findWindow(store, id).geometry.x).toBe(0);
    expect(findWindow(store, id).geometry.y).toBe(0);
    store.getState().resize(id, 1, 1);
    expect(findWindow(store, id).geometry.w).toBe(MIN_SIZE.w);
    expect(findWindow(store, id).geometry.h).toBe(MIN_SIZE.h);
    store.getState().resize(id, 99999, 99999);
    expect(findWindow(store, id).geometry.w).toBe(DESKTOP_AREA.w);
    expect(findWindow(store, id).geometry.h).toBe(DESKTOP_AREA.h);
  });

  it("keeps focus monotonic: exactly one window is focused at any moment", () => {
    const store = createWindowManager();
    const a = openId(store, "dashboard");
    const b = openId(store, "files");
    expect(store.getState().focusedWindowId).toBe(b);
    store.getState().focus(a);
    expect(store.getState().focusedWindowId).toBe(a);
    // Focusing a closed window is a no-op, not a focus steal.
    store.getState().close(b);
    store.getState().focus(b);
    expect(store.getState().focusedWindowId).toBe(a);
  });

  it("hands focus to the topmost visible window on close/minimize", () => {
    const store = createWindowManager();
    const f1 = openId(store, "files");
    const f2 = openId(store, "files");
    expect(store.getState().focusedWindowId).toBe(f2);
    store.getState().close(f2);
    expect(store.getState().focusedWindowId).toBe(f1);
    store.getState().minimize(f1);
    expect(store.getState().focusedWindowId).toBeNull();
  });

  it("stacks by z: focus raises to the top of the stack", () => {
    const store = createWindowManager();
    const a = openId(store, "dashboard");
    const b = openId(store, "files");
    const c = openId(store, "settings");
    // Open order assigns strictly increasing z (c above b above a).
    const zOf = (id: string): number => findWindow(store, id).z;
    expect(zOf(a)).toBeLessThan(zOf(b));
    expect(zOf(b)).toBeLessThan(zOf(c));
    // Focusing a raises it above c.
    store.getState().focus(a);
    expect(findWindow(store, a).z > findWindow(store, c).z).toBe(true);
  });

  it("move and resize raise the touched window to the top of the stack (naslo-20g0)", () => {
    const store = createWindowManager();
    const a = openId(store, "dashboard");
    const b = openId(store, "files");
    const c = openId(store, "settings");
    const zOf = (id: string): number => findWindow(store, id).z;
    expect(zOf(a)).toBeLessThan(zOf(c));
    // Dragging (move) a covered window raises it above the stack without
    // stealing focus — the shell's mousedown binding owns focus.
    store.getState().move(a, 10, 10);
    expect(zOf(a)).toBeGreaterThan(zOf(c));
    expect(store.getState().focusedWindowId).toBe(c);
    // Resizing raises too: b (below the raised a) comes back above it.
    expect(zOf(b)).toBeLessThan(zOf(a));
    store.getState().resize(b, 900, 600);
    expect(zOf(b)).toBeGreaterThan(zOf(a));
    // A move of an unknown window is a no-op, not a phantom raise.
    const aZ = zOf(a);
    store.getState().move("w404", 0, 0);
    expect(zOf(a)).toBe(aZ);
  });
});

describe("WindowPolicy registry semantics", () => {
  it("Files is multi: two opens create two windows", () => {
    const store = createWindowManager();
    const first = openId(store, "files");
    const second = openId(store, "files");
    expect(second).not.toBe(first);
    expect(opened(store, "files")).toHaveLength(2);
    expect(store.getState().focusedWindowId).toBe(second);
  });

  it("Settings is singleton: two opens yield one window, refocused", () => {
    const store = createWindowManager();
    const first = openId(store, "settings");
    openId(store, "files");
    const again = openId(store, "settings");
    expect(again).toBe(first);
    expect(opened(store, "settings")).toHaveLength(1);
    expect(store.getState().focusedWindowId).toBe(first);
    // A singleton ignores the resource key: still one window.
    const withResource = openId(store, "settings", "theme");
    expect(withResource).toBe(first);
    expect(opened(store, "settings")).toHaveLength(1);
  });

  it("singleton open of a minimized app restores and focuses it", () => {
    const store = createWindowManager();
    const id = openId(store, "settings");
    store.getState().minimize(id);
    expect(findWindow(store, id).status).toBe("minimized");
    const again = openId(store, "settings");
    expect(again).toBe(id);
    expect(findWindow(store, id).status).toBe("normal");
    expect(store.getState().focusedWindowId).toBe(id);
  });

  it("per-resource is idempotent per resource key and siblings across keys", () => {
    registerApp(stubApp("logs", "per-resource"));
    const store = createWindowManager();
    const c1a = openId(store, "logs", "container-1");
    const c1b = openId(store, "logs", "container-1");
    expect(c1b).toBe(c1a);
    expect(opened(store, "logs")).toHaveLength(1);
    const c2 = openId(store, "logs", "container-2");
    expect(c2).not.toBe(c1a);
    expect(opened(store, "logs")).toHaveLength(2);
    expect(findWindow(store, c1a).resourceKey).toBe("container-1");
    expect(findWindow(store, c2).resourceKey).toBe("container-2");
  });

  it("unknown app ids refuse to open", () => {
    const store = createWindowManager();
    expect(store.getState().open("no-such-app")).toBeNull();
    expect(store.getState().windows).toHaveLength(0);
  });

  it("built-ins register with the pinned policies", () => {
    const ids = listApps().map((a) => a.id);
    // Registration order is the builtins.ts registration sequence
    // (network left the core built-ins in the Phase 3 split — the
    // manager bundle registers it over the bridge, naslo-rpjx).
    expect(ids).toEqual(["dashboard", "files", "settings", "media", "photos", "dupefind"]);
    expect(getApp("dashboard")?.policy).toBe("singleton");
    expect(getApp("files")?.policy).toBe("multi");
    expect(getApp("settings")?.policy).toBe("singleton");
    expect(getApp("media")?.policy).toBe("singleton");
    expect(getApp("photos")?.policy).toBe("singleton");
  });
});

describe("z-sequence cap and whole-tier rotation (naslo-y2ho4)", () => {
  /** The panel tier from styles/tokens.css (`--naslo-z-panel: 5000`):
   * a window's inline z-index must stay BELOW it or the window covers the
   * dock menus/panels (the naslo-9o28c defect this ticket closes). */
  const PANEL_TIER = 5000;

  function zValues(store: WindowManagerStore): number[] {
    return store.getState().windows.map((w) => w.z);
  }

  function zOf(store: WindowManagerStore, id: string): number {
    return findWindow(store, id).z;
  }

  /** The window ids ordered bottom→top, the only observable stacking. */
  function stacking(store: WindowManagerStore): string[] {
    return [...store.getState().windows].sort((a, b) => a.z - b.z).map((w) => w.id);
  }

  it("keeps every window's z below the 5000 panel tier across >5000 focus/move/resize events", () => {
    const store = createWindowManager();
    const a = openId(store, "dashboard");
    const b = openId(store, "files");
    const c = openId(store, "settings");
    // A deterministic long session: focus/open/move/resize interleaved,
    // far past the old unbounded zSeq (the defect threshold).
    for (let i = 0; i < 6000; i += 1) {
      switch (i % 4) {
        case 0:
          store.getState().focus(i % 8 === 0 ? a : b);
          break;
        case 1:
          store.getState().move(c, 10 + (i % 40), 20 + (i % 30));
          break;
        case 2:
          store.getState().resize(a, 700 + (i % 50), 500 + (i % 50));
          break;
        default:
          store.getState().restore(b);
          break;
      }
      for (const z of zValues(store)) {
        expect(z).toBeLessThan(PANEL_TIER);
        expect(z).toBeGreaterThan(0);
      }
    }
  });

  it("rotation preserves the relative stacking order of live windows", () => {
    const store = createWindowManager();
    const a = openId(store, "dashboard");
    const b = openId(store, "files");
    const c = openId(store, "settings");
    store.getState().focus(a); // stacking now: b < c < a
    const before = stacking(store);
    expect(before).toEqual([b, c, a]);

    // Cross the cap with a single focus: the rotation rewrites the layer.
    for (let i = 0; i < 5000 + 5; i += 1) store.getState().focus(a);
    expect(zValues(store).every((z) => z > 0 && z < PANEL_TIER)).toBe(true);
    expect(stacking(store)).toEqual(before);
    // The freshly focused window is still the top one, and focus is intact.
    expect(zOf(store, a)).toBeGreaterThan(zOf(store, c));
    expect(store.getState().focusedWindowId).toBe(a);
  });

  it("a rotation compacts the numbers instead of merely clamping (no z ties)", () => {
    const store = createWindowManager();
    const ids = [openId(store, "dashboard"), openId(store, "files"), openId(store, "settings")];
    const count = ids.length;
    // Compaction witness: a whole-tier rotation REWINDS the peak (rotate to
    // 1..n, then the raised window takes n+1), while unbounded growth and a
    // clamp-only fix both keep the peak monotonic. The peak must therefore
    // fall, and when it falls it must land exactly on n+1 (the compacted
    // range), never on an arbitrary clamp value.
    let previousPeak = 0;
    let rewinds = 0;
    for (let i = 0; i < 5000; i += 1) {
      store.getState().focus(ids[i % count] as string);
      const zs = zValues(store);
      expect(new Set(zs).size, "z values must stay unique (no stacking ties)").toBe(zs.length);
      const peak = Math.max(...zs);
      if (peak < previousPeak) {
        rewinds += 1;
        expect(peak, "a rotation compacts to 1..n then bumps to n+1").toBe(count + 1);
      }
      expect(peak).toBeLessThan(PANEL_TIER);
      previousPeak = peak;
    }
    expect(rewinds, "the 5000-event run must cross at least one rotation").toBeGreaterThanOrEqual(1);
  });

  it("minimized and maximized windows keep their relative order through a rotation", () => {
    const store = createWindowManager();
    const a = openId(store, "dashboard");
    const b = openId(store, "files");
    const c = openId(store, "settings");
    store.getState().maximize(c);
    store.getState().minimize(b);
    store.getState().focus(a);
    // Stacking now: c (maximized, untouched) < b (minimized) < a.
    const before = stacking(store);
    // Cross the cap by moving the CURRENT TOP window only: a raise of the
    // top window never reorders the stack, so the rotation itself is the
    // only thing that could disturb the order — and must not.
    for (let i = 0; i < 5000 + 5; i += 1) store.getState().move(a, 10 + (i % 20), 20);
    expect(stacking(store)).toEqual(before);
    expect(zValues(store).every((z) => z > 0 && z < PANEL_TIER)).toBe(true);
    expect(findWindow(store, c).status).toBe("maximized");
    expect(findWindow(store, b).status).toBe("minimized");
  });

  it("the F5 restore path still rebuilds a fresh, strictly increasing stack after a rotation", () => {
    // A session that crossed the cap persists the same open-app list (z is
    // never persisted); a rebuilt store re-opens it with 1..n and the last
    // recorded app on top — the F5 model is unchanged by the cap.
    const store = createWindowManager();
    const a = openId(store, "dashboard");
    openId(store, "files");
    openId(store, "settings");
    store.getState().focus(a);
    for (let i = 0; i < 5000 + 5; i += 1) store.getState().move(a, 10, 20);
    // Storage records the open set only, in window-array order.
    const raw = serializeOpenApps(store.getState().windows);
    localStorage.setItem(OPEN_APPS_STORAGE_KEY, raw);
    const restored = createWindowManager({ restore: true });
    const after = restored.getState().windows;
    expect(after.map((w) => w.appId)).toEqual(["dashboard", "files", "settings"]);
    expect(after.map((w) => w.z)).toEqual([1, 2, 3]);
    expect(restored.getState().focusedWindowId).toBe(after[2]?.id);
    localStorage.removeItem(OPEN_APPS_STORAGE_KEY);
  });
});

describe("persistence normalize-once (fresh-session signal)", () => {  // The desktop's auto-open judges "returning session" by KEY PRESENCE:
  // an absent key is a fresh login, a recorded "[]" is a real empty
  // desktop. Creation-time normalization must preserve that difference —
  // a fresh session must NOT get a written "[]" (the visual smoke run
  // caught the real browser flow auto-open dying exactly this way, a gap
  // unit tests masked by clearing storage after module import).
  it("a fresh session does not get an open-apps key written at creation", () => {
    localStorage.removeItem("naslo.wm.openApps");
    const store = createWindowManager({ restore: true, persist: true });
    expect(store.getState().windows).toHaveLength(0);
    expect(localStorage.getItem("naslo.wm.openApps")).toBeNull();
    localStorage.removeItem("naslo.wm.openApps");
  });

  it("a recorded list is still normalized (unknown ids dropped) and re-written", () => {
    localStorage.setItem(
      "naslo.wm.openApps",
      JSON.stringify([{ app: "files" }, { app: "no-such-app" }]),
    );
    const store = createWindowManager({ restore: true, persist: true });
    expect(store.getState().windows).toHaveLength(1);
    const raw = localStorage.getItem("naslo.wm.openApps");
    // serializeOpenApps drops the resourceKey field when it is "".
    expect(JSON.parse(raw ?? "[]")).toEqual([{ app: "files" }]);
    localStorage.removeItem("naslo.wm.openApps");
  });
});
