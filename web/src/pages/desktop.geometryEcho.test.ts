/*
 * Drag/resize geometry-echo light path (bd naslo-vb3e).
 *
 * Every mousemove of a window drag/resize is a wm store echo. The full
 * render is O(all window DOM) per echo: dock wholesale rebuild
 * (resetDock's replaceChildren), a windowLayer.getBoundingClientRect per
 * window, and an applyI18n walk over every [data-i18n] node of every
 * window. The fix routes geometry-only echoes through a light path that
 * syncs ONLY the geometry styles, coalesced one rAF per frame; structural
 * echoes (focus/open/close/minimize/raise-crossing) keep the full render.
 *
 * These pins are jsdom-visible structure counts: dock.replaceChildren
 * calls and [data-i18n] walks (querySelectorAll on the window root —
 * applyI18n's only probe) must stay at ZERO across a move echo, while the
 * geometry itself lands with the frame. The real-browser leg (drag a
 * window, count dock rebuilds) lives in e2e/desktop-shell.spec.ts.
 */
import { describe, expect, it, vi } from "vitest";
import { renderDesktopPage } from "./desktop.ts";
import { windowManager } from "../wm/windowManager.ts";

/** Resolves after the pending animation frame(s) applied (vitest's jsdom
 * runs pretendToBeVisual, so rAF is real and ~16ms timer-backed). */
async function nextFrame(): Promise<void> {
  await new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));
}

function openWindow(appId: string): string {
  const id = windowManager.getState().open(appId);
  if (id === null) throw new Error(`app ${appId} is not registered`);
  return id;
}

function winEl(id: string): HTMLElement {
  const el = document.querySelector<HTMLElement>(`[data-testid="window-${id}"]`);
  if (el === null) throw new Error(`missing window-${id}`);
  return el;
}

describe("drag/resize geometry echo stays light (naslo-vb3e)", () => {
  it("a move echo rebuilds no dock, walks no i18n subtree, and lands with the frame", async () => {
    document.body.replaceChildren();
    const page = renderDesktopPage(document.body);
    try {
      const id = openWindow("files");
      const win = winEl(id);
      const dock = document.querySelector<HTMLElement>('[data-testid="dock"]');
      if (dock === null) throw new Error("missing dock");
      const dockRebuilds = vi.spyOn(dock, "replaceChildren");
      const i18nWalks = vi.spyOn(win, "querySelectorAll");

      windowManager.getState().move(id, 300, 220);
      // rAF 合帧: the write is deferred to the frame — mid-gesture echoes
      // coalesce instead of thrashing layout per mousemove.
      expect(win.style.left, "geometry write is deferred to the frame").not.toBe("300px");
      expect(dockRebuilds, "a geometry echo must not rebuild the dock").not.toHaveBeenCalled();
      expect(i18nWalks, "a geometry echo must not re-run applyI18n subtrees").not.toHaveBeenCalled();

      await nextFrame();
      expect(win.style.left).toBe("300px");
      expect(win.style.top).toBe("220px");
      expect(dockRebuilds).not.toHaveBeenCalled();
      expect(i18nWalks).not.toHaveBeenCalled();
    } finally {
      page.destroy();
    }
  });

  it("many moves in one frame coalesce — the newest geometry applies once", async () => {
    document.body.replaceChildren();
    const page = renderDesktopPage(document.body);
    try {
      const id = openWindow("files");
      const win = winEl(id);
      windowManager.getState().move(id, 300, 220);
      windowManager.getState().move(id, 340, 240);
      windowManager.getState().move(id, 380, 260);
      await nextFrame();
      // Newest wins; intermediate positions never need a write of their own.
      expect(win.style.left).toBe("380px");
      expect(win.style.top).toBe("260px");
    } finally {
      page.destroy();
    }
  });

  it("a resize echo takes the same light path (size styles, nothing else)", async () => {
    document.body.replaceChildren();
    const page = renderDesktopPage(document.body);
    try {
      const id = openWindow("files");
      const win = winEl(id);
      const dock = document.querySelector<HTMLElement>('[data-testid="dock"]');
      if (dock === null) throw new Error("missing dock");
      const dockRebuilds = vi.spyOn(dock, "replaceChildren");
      windowManager.getState().resize(id, 900, 600);
      expect(dockRebuilds, "a resize echo must not rebuild the dock").not.toHaveBeenCalled();
      await nextFrame();
      expect(win.style.width).toBe("900px");
      expect(win.style.height).toBe("600px");
    } finally {
      page.destroy();
    }
  });

  it("a raise-crossing move still full-renders once; following moves stay light", async () => {
    document.body.replaceChildren();
    const page = renderDesktopPage(document.body);
    try {
      // The fresh-session Dashboard sits UNDER the Files window. Moving the
      // covered Dashboard raises it across the Files window — a z-order
      // change the dock/stacking projection must see (one full render),
      // after which the gesture's further moves are pure geometry.
      const dashboard = windowManager
        .getState()
        .windows.find((w) => w.appId === "dashboard");
      if (dashboard === undefined) throw new Error("fresh session has no dashboard");
      const files = openWindow("files");
      const dock = document.querySelector<HTMLElement>('[data-testid="dock"]');
      if (dock === null) throw new Error("missing dock");
      const dockRebuilds = vi.spyOn(dock, "replaceChildren");

      windowManager.getState().move(dashboard.id, 120, 90);
      await nextFrame();
      expect(dockRebuilds.mock.calls.length, "the crossing raise re-renders once").toBe(1);
      const raised = windowManager.getState().windows.find((w) => w.id === dashboard.id);
      expect(raised).toBeDefined();
      expect(winEl(dashboard.id).style.zIndex).toBe(String(raised!.z));

      windowManager.getState().move(dashboard.id, 150, 110);
      await nextFrame();
      expect(dockRebuilds.mock.calls.length, "further moves of the same gesture stay light").toBe(1);
      expect(winEl(dashboard.id).style.left).toBe("150px");
      void files;
    } finally {
      page.destroy();
    }
  });

  it("structural echoes keep the full render (the fallback is intact)", async () => {
    document.body.replaceChildren();
    const page = renderDesktopPage(document.body);
    try {
      const id = openWindow("files");
      const win = winEl(id);
      const dock = document.querySelector<HTMLElement>('[data-testid="dock"]');
      if (dock === null) throw new Error("missing dock");
      const dockRebuilds = vi.spyOn(dock, "replaceChildren");

      windowManager.getState().minimize(id);
      expect(win.hidden, "minimize still projects through the full render").toBe(true);
      expect(dockRebuilds.mock.calls.length, "minimize rebuilds the dock (running dots)").toBe(1);

      windowManager.getState().restore(id);
      expect(win.hidden).toBe(false);
      expect(dockRebuilds.mock.calls.length).toBe(2);
    } finally {
      page.destroy();
    }
  });
});
