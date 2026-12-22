/*
 * Desktop shell DOM tests (issue naslo-53j.2). Following the 53j.1 test
 * contract: assertions bind data-testid, and every expected string is
 * read from the i18n catalog — never a hardcoded literal. Covers the
 * Launcher (list + open), the Taskbar (running list + focus + minimize/
 * restore), window control buttons driving the WM state machine, the
 * clean-desktop default, and global search (discover + open only).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderDesktopPage, type DesktopPageHandles } from "./desktop.ts";
import { windowManager } from "../wm/windowManager.ts";
import { transferStore, rehydrateTransfers, type TransferState } from "../apps/filesApp/transferStore.ts";
import { destroyTransferPanel, setTransferPanelHost } from "../apps/filesApp/transferPanel.ts";
import { MIN_SIZE } from "../wm/types.ts";
import { languageStore, translate } from "../i18n.ts";
import { searchGlobal, registerResource, clearResources } from "../search/globalSearch.ts";
import {
  syncSharedFolderResources,
  resetSharedFolderResources,
} from "../search/sharedFolderSearch.ts";
import { SEARCH_QUERY_PATH } from "../api/search.ts";
import { SHARING_FOLDERS_PATH } from "../api/sharingAdmin.ts";
import { managerPath } from "../api/managerPlane.ts";
import { resetApps, registerApp, listVisibleApps } from "../apps/registry.ts";
import { resetBuiltInRegistrationFlag, ensureBuiltInAppsRegistered } from "../apps/builtins.ts";
import { OPEN_APPS_STORAGE_KEY } from "../wm/persistence.ts";
import { registerIconPack, resetIconPacksForTests } from "../ui/icons/index.ts";
import { registerThemes, themeStore } from "../theme.ts";
import { SHORTCUTS_ENABLED_STORAGE_KEY, shortcutsEnabledStore } from "../shortcuts/shortcuts.ts";
import { resetWallpaperForTests, selectOfficialWallpaper } from "../wallpaper.ts";
import { sessionStore } from "../store/session.ts";
import { capabilitiesStore } from "../store/capabilities.ts";

let handles: DesktopPageHandles | null = null;
let container: HTMLElement;

// The indexed-file leg (naslo-rvj) rides fetch; tests that exercise it stub
// the two routes they need. Everything routes elsewhere answers 404 — a
// stubbed-but-unrouted call is a test bug, not silence.
const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

/** Deterministic default: both global-search legs answer EMPTY (no folders,
 * no hits) — a test pins only what it stubs beyond this. */
/** The combined-deployment manager axes (the shared-folder search sync
 * reads them; naslo-rpjx Phase 3). Tests pinning the absence side flip
 * the row off explicitly. */
function setManagerAxesForDesktop(usable: boolean): void {
  capabilitiesStore.setState({
    modules: usable
      ? { manager: { id: "manager", installed: true, enabled: true, available: true, permitted: true } }
      : {},
    loaded: true,
  });
}

function stubEmptySearchLegs(): void {
  fetchMock.mockImplementation(async (url) => {
    if (url === managerPath(SHARING_FOLDERS_PATH)) return jsonResponse(200, { folders: [] });
    if (url === SEARCH_QUERY_PATH) {
      return jsonResponse(200, { hits: [], deniedCount: 0, candidatesExamined: 0, limited: false });
    }
    return jsonResponse(404, { error: { code: "NOT_FOUND", message: `desktop.test: no route for ${String(url)}` } });
  });
}

/** Macro-task flush: lets the mounted sync and the indexed answer land. */
function flush(): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, 0));
}

beforeEach(() => {
  // naslo-qom4: these suites pin the FULL shell enumeration (incl. the
  // admin-only Network entry) — the server-projected role fact is ADMIN.
  // The fail-closed prune (absent role → non-admin set) is pinned in its
  // own test below.
  sessionStore.getState().setRole("ADMIN");
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  stubEmptySearchLegs();
  resetApps();
  resetBuiltInRegistrationFlag();
  ensureBuiltInAppsRegistered();
  capabilitiesStore.getState().reset();
  setManagerAxesForDesktop(true);
  clearResources();
  resetSharedFolderResources();
  languageStore.getState().setLocale("en");
  windowManager.getState().closeAll();
  // closeAll persists the emptied open-set — clear AFTER it, so the mount
  // below judges "fresh session" by a genuinely absent key (qna/07 §A1).
  localStorage.clear();
  resetWallpaperForTests();
  document.body.innerHTML = '<div id="app"></div>';
  container = document.createElement("div");
  document.body.append(container);
  handles = renderDesktopPage(container);
});

afterEach(() => {
  handles?.destroy();
  handles = null;
  resetWallpaperForTests();
  vi.unstubAllGlobals();
  resetSharedFolderResources();
  document.body.innerHTML = "";
});

function byTestId(testid: string): HTMLElement {
  const node = document.querySelector<HTMLElement>(`[data-testid="${testid}"]`);
  if (node === null) throw new Error(`missing [data-testid="${testid}"]`);
  return node;
}

function openWindow(appId: string, resourceKey?: string): string {
  const id = windowManager.getState().open(appId, resourceKey === undefined ? {} : { resourceKey });
  if (id === null) throw new Error(`app ${appId} is not registered`);
  return id;
}

function windowIds(appId: string): string[] {
  return windowManager.getState().windows.filter((w) => w.appId === appId).map((w) => w.id);
}

/** Drains the Zag machines' queueMicrotask-settled state (naslo-3zgw):
 * machine-initiated DOM updates (aria-expanded via spreadProps) land one
 * microtask after the interaction. */
async function flushMachines(): Promise<void> {
  await Promise.resolve();
  await Promise.resolve();
}

/** Awaits the rAF-coalesced geometry light path (naslo-vb3e): move/resize
 * echoes apply their style writes on the next animation frame. */
async function nextFrame(): Promise<void> {
  await new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));
}

describe("desktop shell structure", () => {
  it("a fresh session renders the shell with the default Dashboard open (qna/07 §A1)", () => {
    expect(byTestId("desktop")).toBeInstanceOf(HTMLElement);
    // The fresh-login default: exactly one Dashboard window, focused.
    const ids = windowIds("dashboard");
    expect(ids).toHaveLength(1);
    expect(byTestId(`window-${ids[0]}`).getAttribute("data-focused")).toBe("true");
    expect(byTestId("window-layer").children).toHaveLength(1);
    expect(byTestId("launcher-button")).toBeInstanceOf(HTMLButtonElement);
    // The shell's logout entry (naslo-zy54) mounts with the desktop: a
    // quiet top-bar account menu whose behavior is pinned in
    // shell/userMenu.test.ts.
    expect(byTestId("usermenu-button")).toBeInstanceOf(HTMLButtonElement);
    // Dock (spec §2): launcher trigger + pinned apps ∪ running apps, one
    // item PER APP. Fresh session: dashboard runs; files+settings pinned.
    expect(dockItemIds()).toEqual(["files", "settings", "dashboard"]);
    expect(byTestId("dock-item-dashboard").dataset["running"]).toBe("true");
    expect(byTestId("launcher-menu").hidden).toBe(true);
    expect(byTestId("global-search-results").hidden).toBe(true);
  });

  it("renders the desktop icon grid with one original icon entry per app (spec §2)", () => {
    const grid = byTestId("desktop-icons");
    const entries = grid.querySelectorAll<HTMLElement>(".desktop-icon");
    // The five CORE apps (network is a manager-bundle app since Phase 3 —
    // not registered in the core-only desktop mount).
    expect(entries.length).toBeGreaterThanOrEqual(5);
    // Two-column grid (spec §2): the computed style pins the column count.
    expect(grid.querySelectorAll(".desktop-icon svg")).toHaveLength(entries.length);
    // naslo-s5747:双击才打开(单击只选中,见下方专测)。
    byTestId("desktop-icon-files").dispatchEvent(new MouseEvent("dblclick", { bubbles: true }));
    expect(windowIds("files")).toHaveLength(1);
  });

  it("a single click only selects a desktop icon; the blank desktop clears it (naslo-s5747, macOS convention)", () => {
    const files = byTestId("desktop-icon-files");
    const settings = byTestId("desktop-icon-settings");
    // 单击 = 只置选中,不开窗(旧单击即开的行为移到双击)。
    files.click();
    expect(files.getAttribute("data-selected")).toBe("true");
    expect(windowIds("files")).toHaveLength(0);
    // 同排互斥:点另一个清前一个。
    settings.click();
    expect(settings.getAttribute("data-selected")).toBe("true");
    expect(files.hasAttribute("data-selected")).toBe(false);
    // 图标 Tab 可达,Enter 打开(与 dock 同语义;preventDefault 掉按钮
    // 的合成 click,Enter 不再只是重新选中)。
    expect(files.getAttribute("tabindex")).toBe("0");
    settings.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true }));
    expect(windowIds("settings")).toHaveLength(1);
    // 双击打开(此处 files 已运行过?没有——上一步只选中过它)。
    files.dispatchEvent(new MouseEvent("dblclick", { bubbles: true }));
    expect(windowIds("files")).toHaveLength(1);
    // 桌面空白按下清所有选中(jsdom 的 .click() 不发 mousedown,按真实
    // 手势派发)。
    byTestId("desktop").dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
    expect(document.querySelector('.desktop-icon[data-selected="true"]')).toBeNull();
    // 图标自身的按下不清选中(命中 .desktop-icon 的 mousedown 被豁免)。
    files.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
    files.click();
    expect(files.getAttribute("data-selected")).toBe("true");
  });

  it("a theme carrying an icon pack re-mounts every baked icon instance (§J quick swap)", () => {
    registerIconPack({
      id: "packy",
      icons: {
        files: {
          plate: { from: "#000000", to: "#222222" },
          body: () => '<rect data-pk="packy" x="6" y="6" width="52" height="52"/>',
        },
      },
    });
    registerThemes([{ id: "packy", base: "light", labelKey: "theme.option.light", iconPack: "packy" }]);
    themeStore.getState().setTheme("packy");
    // All three baked surfaces re-render with the pack's artwork...
    expect(document.querySelector('[data-testid="desktop-icons"] [data-pk="packy"]')).not.toBeNull();
    expect(document.querySelector('[data-testid="dock"] [data-pk="packy"]')).not.toBeNull();
    expect(document.querySelector('[data-testid="launcher-menu"] [data-pk="packy"]')).not.toBeNull();
    // ...and switching back restores the built-in suite everywhere.
    themeStore.getState().setTheme("light");
    expect(document.querySelector("[data-pk]")).toBeNull();
    resetIconPacksForTests();
  });

  it("binds search chrome to catalog copy (testid contract)", () => {
    expect(byTestId("global-search-input").getAttribute("placeholder")).toBe(
      translate("en", "search.placeholder"),
    );
    expect(byTestId("launcher-button").getAttribute("aria-label")).toBe(translate("en", "launcher.button"));
    expect(byTestId("dock").getAttribute("aria-label")).toBe(translate("en", "taskbar.label"));
  });
});

/** The dock's app entries in DOM order (one per app — grouped, never one
 * per window). */
function dockItemIds(): string[] {
  return [...document.querySelectorAll<HTMLElement>(".dock .dock-item")].map(
    (n) => n.dataset["appId"] ?? "",
  );
}

describe("launcher", () => {
  it("lists registered apps and opens the clicked app, closing the menu", async () => {
    byTestId("launcher-button").click();
    await flushMachines(); // the machine settles the trigger's aria state
    expect(byTestId("launcher-menu").hidden).toBe(false);
    expect(byTestId("launcher-button").getAttribute("aria-expanded")).toBe("true");
    // Registered apps appear with localized catalog titles.
    expect(
      byTestId("launcher-app-files").querySelector('[data-i18n="app.files.title"]')?.textContent,
    ).toBe(translate("en", "app.files.title"));

    byTestId("launcher-app-dashboard").click();
    expect(byTestId("launcher-menu").hidden).toBe(true);
    const ids = windowIds("dashboard");
    expect(ids).toHaveLength(1);
    const win = byTestId(`window-${ids[0]}`);
    expect(win.dataset["status"]).toBe("normal");
    expect(win.getAttribute("data-focused")).toBe("true");
  });

  it("opens a manager-module app registered by the lazy chunk (naslo-rpjx)", () => {
    // The Phase 3 split: management apps arrive ONLY through the manager
    // lazy chunk with the capability axes holding. This leg simulates
    // the chunk's registration (register.ts — the real chunk stays out
    // of the core entry's static graph).
    capabilitiesStore.setState({
      modules: {
        manager: { id: "manager", installed: true, enabled: true, available: true, permitted: true },
      },
      loaded: true,
    });
    registerApp({
      id: "network",
      titleKey: "app.network.title",
      icon: "⌁",
      policy: "singleton",
      adminOnly: true,
      module: "manager",
      component: (record) => {
        const box = document.createElement("div");
        box.setAttribute("data-testid", `app-network-${record.id}`);
        return box;
      },
    });
    byTestId("launcher-button").click();
    const entry = byTestId("launcher-app-network");
    expect(entry.querySelector('[data-i18n="app.network.title"]')?.textContent)
      .toBe(translate("en", "app.network.title"));
    entry.click();
    const ids = windowIds("network");
    expect(ids).toHaveLength(1);
    expect(byTestId(`app-network-${ids[0]}`)).toBeInstanceOf(HTMLElement);
    expect(byTestId(`window-title-${ids[0]}`).textContent).toBe(translate("en", "app.network.title"));
  });
});

describe("Files multi-open / Settings singleton (policy through the DOM)", () => {
  it("two Files opens produce two windows, grouped into ONE dock item", () => {
    byTestId("launcher-button").click();
    byTestId("launcher-app-files").click();
    byTestId("launcher-app-files").click();
    expect(windowIds("files")).toHaveLength(2);
    const ids = windowIds("files");
    expect(byTestId(`window-${ids[0]}`).dataset["appId"]).toBe("files");
    expect(byTestId(`window-${ids[1]}`).dataset["appId"]).toBe("files");
    // Spec §2 grouping: two windows of one app = one dock entry.
    expect(dockItemIds()).toEqual(["files", "settings", "dashboard"]);
  });

  it("two Settings opens keep one window, focused", () => {
    byTestId("launcher-button").click();
    byTestId("launcher-app-settings").click();
    byTestId("launcher-app-settings").click();
    const ids = windowIds("settings");
    expect(ids).toHaveLength(1);
    expect(byTestId(`window-${ids[0]}`).getAttribute("data-focused")).toBe("true");
  });
});

describe("dock focus, minimize and restore (qna/07 §C semantics)", () => {
  it("clicking a dock entry focuses the app's most recent window; minimize hides it; dock restores it", () => {
    const d = openWindow("dashboard");
    const f = openWindow("files");
    expect(byTestId(`window-${f}`).getAttribute("data-focused")).toBe("true");

    byTestId("dock-item-dashboard").click();
    expect(byTestId(`window-${d}`).getAttribute("data-focused")).toBe("true");
    expect(byTestId(`window-${f}`).getAttribute("data-focused")).toBe("false");

    byTestId(`window-minimize-${d}`).click();
    expect(byTestId(`window-${d}`).dataset["status"]).toBe("minimized");
    expect(byTestId(`window-${d}`).hidden).toBe(true);
    // Focus fell to the topmost visible survivor.
    expect(byTestId(`window-${f}`).getAttribute("data-focused")).toBe("true");

    byTestId("dock-item-dashboard").click();
    expect(byTestId(`window-${d}`).dataset["status"]).toBe("normal");
    expect(byTestId(`window-${d}`).hidden).toBe(false);
    expect(byTestId(`window-${d}`).getAttribute("data-focused")).toBe("true");
  });

  it("a non-running pinned dock entry opens the app on click", () => {
    expect(byTestId("dock-item-settings").dataset["running"]).toBe("false");
    byTestId("dock-item-settings").click();
    expect(windowIds("settings")).toHaveLength(1);
  });

  it("dock items carry app id, running and focus facts for stable assertions", () => {
    const s = openWindow("settings");
    const item = byTestId("dock-item-settings");
    expect(item.dataset["appId"]).toBe("settings");
    expect(item.dataset["running"]).toBe("true");
    expect(item.dataset["focusedApp"]).toBe("true");
    expect(item.dataset["allMinimized"]).toBe("false");
    expect(item.getAttribute("aria-pressed")).toBe("true");
    void s;
  });

  it("an app with every window minimized shows the muted dot state", () => {
    const d = openWindow("dashboard");
    byTestId(`window-minimize-${d}`).click();
    expect(byTestId("dock-item-dashboard").dataset["allMinimized"]).toBe("true");
  });
});

/* --- click-to-focus / click-to-raise (naslo-20g0, §11.1 focus + z-order) --- */

describe("window click focus and raise (naslo-20g0)", () => {
  /** Windows project the store's z into the inline z-index (syncWindowEl);
   * the number is the observable stacking order. */
  function zOf(id: string): number {
    const raw = byTestId(`window-${id}`).style.zIndex;
    const n = Number(raw);
    if (Number.isNaN(n) || raw === "") throw new Error(`window ${id} carries no inline z-index`);
    return n;
  }

  it("mousedown on a covered window's blank body focuses it and raises it to the top", () => {
    const d = windowIds("dashboard")[0] as string; // fresh-session auto-open
    const f = openWindow("files"); // opens above dashboard, focused
    expect(zOf(f)).toBeGreaterThan(zOf(d));
    expect(byTestId(`window-${d}`).getAttribute("data-focused")).toBe("false");

    // The dashboard window is fully covered; a press on its blank body
    // must focus AND raise it (jsdom click() fires no mousedown — the
    // gesture is dispatched directly).
    byTestId(`window-body-${d}`).dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
    expect(byTestId(`window-${d}`).getAttribute("data-focused")).toBe("true");
    expect(byTestId(`window-${f}`).getAttribute("data-focused")).toBe("false");
    expect(zOf(d)).toBeGreaterThan(zOf(f));
  });

  it("drag start on the titlebar of a covered window focuses it (the drag handler keeps moving it)", () => {
    const d = windowIds("dashboard")[0] as string;
    const f = openWindow("files");
    expect(byTestId(`window-${d}`).getAttribute("data-focused")).toBe("false");

    byTestId(`window-title-${d}`).dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
    expect(byTestId(`window-${d}`).getAttribute("data-focused")).toBe("true");
    expect(zOf(d)).toBeGreaterThan(zOf(f));
  });

  it("pressing a window control button also focuses the window first (macOS press semantics)", () => {
    const d = windowIds("dashboard")[0] as string;
    openWindow("files");
    byTestId(`window-minimize-${d}`).dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
    // Focus landed on mousedown; the button's own click action runs after.
    expect(byTestId(`window-${d}`).getAttribute("data-focused")).toBe("true");
  });
});

/* --- z-tier cap (naslo-y2ho4): inline z never reaches the panel floor ------ */

describe("window z-tier cap (naslo-y2ho4)", () => {
  /** Mirror of styles/tokens.css `--naslo-z-panel` — dock menus, the task
   * center and the notification panels all sit at this tier. */
  const PANEL_TIER = 5000;

  function inlineZ(id: string): number {
    const raw = byTestId(`window-${id}`).style.zIndex;
    const n = Number(raw);
    if (Number.isNaN(n)) throw new Error(`window ${id} carries no numeric inline z-index`);
    return n;
  }

  it("the rendered inline z-index of every window stays below the panel tier across a long session", async () => {
    const dashboard = windowIds("dashboard")[0] as string;
    const files = openWindow("files");
    // Cross the old unbounded threshold through move events: each move is
    // a raise-on-touch z bump (naslo-20g0), so 5100 of them recreate the
    // reported defect. They coalesce on the geometry light path (one DOM
    // write per frame), which keeps this pin fast while still exercising
    // the REAL store→DOM projection this ticket is about.
    for (let i = 0; i < 5100; i += 1) {
      windowManager.getState().move(files, 100 + (i % 200), 80 + (i % 100));
    }
    await nextFrame();
    // The rotation renumbered the tier without reordering these two.
    expect(inlineZ(dashboard)).toBeLessThan(PANEL_TIER);
    expect(inlineZ(files)).toBeLessThan(PANEL_TIER);
    expect(inlineZ(files)).toBeGreaterThan(inlineZ(dashboard));

    // A structural raise across the rotation boundary still lands below
    // the tier in the DOM (full-render path).
    windowManager.getState().focus(dashboard);
    expect(inlineZ(dashboard)).toBeLessThan(PANEL_TIER);
    expect(inlineZ(files)).toBeLessThan(PANEL_TIER);
    expect(inlineZ(dashboard)).toBeGreaterThan(inlineZ(files));

    // Opening a fresh window after >5000 events is capped too.
    const settings = openWindow("settings");
    expect(inlineZ(settings)).toBeLessThan(PANEL_TIER);
    expect(inlineZ(settings)).toBeGreaterThan(inlineZ(dashboard));
  });
});

/* --- dock window-instance secondary entry (naslo-20g0, §11.1 次级入口) ------ */

describe("dock window-instance secondary entry (naslo-20g0)", () => {
  it("a single-window app has no secondary trigger; a multi-window app does", () => {
    expect(document.querySelector('[data-testid="dock-windows-dashboard"]')).toBeNull();
    const f1 = openWindow("files");
    expect(document.querySelector('[data-testid="dock-windows-files"]')).toBeNull();
    const f2 = openWindow("files");
    expect(f1).not.toBe(f2);
    const trigger = byTestId("dock-windows-files");
    expect(trigger).toBeInstanceOf(HTMLButtonElement);
    expect(trigger.getAttribute("aria-expanded")).toBe("false");
  });

  it("the trigger lists the app's window instances (topmost first) and selecting one raises it", () => {
    const f1 = openWindow("files");
    const f2 = openWindow("files"); // topmost, focused
    byTestId("dock-windows-files").click();
    const menu = byTestId("dock-window-menu-files");
    const entries = [...menu.querySelectorAll<HTMLButtonElement>("button")];
    expect(entries).toHaveLength(2);
    // Every entry is a real button (tab-reachable, Enter/Space activates).
    for (const e of entries) expect(e).toBeInstanceOf(HTMLButtonElement);
    // Topmost instance first; anonymous instances are numbered by that order.
    expect(entries[0]?.dataset["windowId"]).toBe(f2);
    expect(entries[0]?.textContent).toBe(`${translate("en", "app.files.title")} 1`);
    expect(entries[1]?.dataset["windowId"]).toBe(f1);
    expect(entries[1]?.textContent).toBe(`${translate("en", "app.files.title")} 2`);

    // Selecting the covered instance raises and focuses it; the menu closes.
    byTestId(`dock-window-entry-files-${f1}`).click();
    expect(byTestId(`window-${f1}`).getAttribute("data-focused")).toBe("true");
    expect(document.querySelector('[data-testid="dock-window-menu-files"]')).toBeNull();
  });

  it("an instance with a resource key lists the key verbatim as its label", () => {
    openWindow("files", "main:vault/docs");
    openWindow("files", "main:team-photos");
    byTestId("dock-windows-files").click();
    const ids = windowIds("files");
    expect(byTestId(`dock-window-entry-files-${ids[0]}`).textContent).toBe("main:vault/docs");
    expect(byTestId(`dock-window-entry-files-${ids[1]}`).textContent).toBe("main:team-photos");
  });

  it("selecting a minimized instance restores it", () => {
    openWindow("files");
    const f2 = openWindow("files");
    byTestId(`window-minimize-${f2}`).click();
    byTestId("dock-windows-files").click();
    byTestId(`dock-window-entry-files-${f2}`).click();
    expect(byTestId(`window-${f2}`).dataset["status"]).toBe("normal");
    expect(byTestId(`window-${f2}`).getAttribute("data-focused")).toBe("true");
  });

  it("aria-expanded tracks the open menu; Escape closes it (keyboard exit)", () => {
    openWindow("files");
    openWindow("files");
    byTestId("dock-windows-files").click();
    expect(byTestId("dock-windows-files").getAttribute("aria-expanded")).toBe("true");
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", cancelable: true }));
    expect(byTestId("dock-windows-files").getAttribute("aria-expanded")).toBe("false");
    expect(document.querySelector('[data-testid="dock-window-menu-files"]')).toBeNull();
  });

  it("an outside mousedown collapses the menu WITHOUT rebuilding the dock (naslo-xgg4)", () => {
    openWindow("files");
    openWindow("files");
    byTestId("dock-windows-files").click();
    expect(byTestId("dock-window-menu-files")).toBeInstanceOf(HTMLElement);

    // The real gesture the e2e pins: menu open, press ANOTHER dock entry.
    // jsdom's .click() fires no mousedown, so the press is dispatched by
    // hand here. The collapse must be a narrow projection (remove the menu
    // node + flip the trigger's aria): a wholesale syncDock() rebuild swaps
    // the pressed button for a fresh node mid-press and the real browser
    // drops the same press's click — two presses to open anything.
    const settingsItem = byTestId("dock-item-settings");
    const filesItem = byTestId("dock-item-files");
    settingsItem.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));

    expect(document.querySelector('[data-testid="dock-window-menu-files"]')).toBeNull();
    expect(byTestId("dock-windows-files").getAttribute("aria-expanded")).toBe("false");
    // The pressed node (and its dock neighbors) survive the collapse
    // verbatim — same references, still in the document.
    expect(byTestId("dock-item-settings")).toBe(settingsItem);
    expect(byTestId("dock-item-files")).toBe(filesItem);
    expect(settingsItem.isConnected).toBe(true);
    // The collapsed trigger's aria updates in place too.
    expect(byTestId("dock-windows-files").getAttribute("aria-expanded")).toBe("false");
  });
});

/* --- 401 teardown clears the wm session (naslo-y6lj ①) --------------------- */

describe("401 teardown clears the wm session (naslo-y6lj)", () => {
  /** Per-instance EventSource double: each Files window holds exactly one
   * SSE subscription, the desktop's sharing stream one per mount. A source
   * left unclosed across a teardown is a live subscription on detached DOM
   * — the accumulation this ticket forbids. */
  class CountingSource {
    static instances: CountingSource[] = [];
    closed = false;
    constructor() {
      CountingSource.instances.push(this);
    }
    addEventListener(): void {}
    close(): void {
      this.closed = true;
    }
  }

  it("destroy closes every wm window (components torn down); two 401 cycles do not accumulate", () => {
    vi.stubGlobal("EventSource", CountingSource);
    CountingSource.instances = [];
    // Cycle 1: desktop + one Files window (one window SSE subscription).
    openWindow("files");
    expect(windowIds("files")).toHaveLength(1);

    handles?.destroy(); // the on401 → teardownCurrent path
    handles = null;
    // The store itself is drained: the next mount cannot re-render the old
    // windows as SECOND component instances while the first set lingers.
    expect(windowManager.getState().windows).toHaveLength(0);
    // Every subscription the session created is closed, not left live.
    expect(CountingSource.instances.length).toBeGreaterThan(0);
    for (const s of CountingSource.instances) expect(s.closed).toBe(true);

    // Cycle 2: re-login mounts a fresh desktop — a NEW session per §11.1
    // (真正的新登录会话不恢复旧 Workspace): no resurrected Files window,
    // the fresh-login Dashboard default applies again.
    handles = renderDesktopPage(container);
    expect(windowIds("files")).toHaveLength(0);
    expect(windowIds("dashboard")).toHaveLength(1);

    // The desktop's sharing stream and the Files window share one endpoint
    // connection. Opening Files adds a subscriber, not another EventSource.
    const before = CountingSource.instances.length;
    const sessionSource = CountingSource.instances[before - 1];
    expect(sessionSource?.closed).toBe(false);
    openWindow("files");
    expect(CountingSource.instances).toHaveLength(before);
    expect(sessionSource?.closed).toBe(false);

    handles?.destroy();
    handles = null;
    for (const s of CountingSource.instances) expect(s.closed).toBe(true);
    vi.unstubAllGlobals();
  });
});

describe("global transfer panel lifecycle (naslo-lisk)", () => {
  it("desktop destroy tears down the panel's store subscriptions, not just the host pointer", () => {
    // The Files window owns the document's SSE subscription; the panel owns
    // transferStore/languageStore subscriptions + the Zag popover machine.
    class FakeSource {
      closed = false;
      addEventListener(): void {}
      close(): void {
        this.closed = true;
      }
    }
    vi.stubGlobal("EventSource", FakeSource);
    // Test seam (验收要求): wrap transferStore.subscribe and count NET live
    // subscriptions — every wrapped unsubscribe decrements. transferStore is
    // subscribed by the panel only (grep-pinned), so the count IS the
    // panel's subscription liveness.
    let netSubs = 0;
    const realSubscribe = transferStore.subscribe.bind(transferStore);
    const spy = vi
      .spyOn(transferStore, "subscribe")
      .mockImplementation((listener: (state: TransferState, prev: TransferState) => void) => {
        netSubs += 1;
        const unsub = realSubscribe(listener);
        return () => {
          netSubs -= 1;
          unsub();
        };
      });
    try {
      // naslo-kd0t: the SHELL mounts the panel at mount (no Files render
      // needed). Destroy the beforeEach instance and remount under the spy
      // so the panel's own subscribe passes through it.
      handles?.destroy();
      handles = null;
      expect(netSubs).toBe(0);
      handles = renderDesktopPage(container);
      expect(document.querySelector('[data-testid="transfer-panel-root"]')).not.toBeNull();
      expect(netSubs).toBeGreaterThan(0);

      handles?.destroy();
      handles = null;
      // The desktop root.remove() takes the panel DOM with it either way —
      // the leak is INVISIBLE in the DOM: the subscriptions (and the Zag
      // machine) would stay live on detached nodes until the next shell
      // mount. Symmetric with taskCenter/notificationCenter: destroy, not
      // just setTransferPanelHost(null).
      expect(document.querySelector('[data-testid="transfer-panel-root"]')).toBeNull();
      expect(netSubs).toBe(0);
    } finally {
      spy.mockRestore();
      // Safety net so a red run leaves no live panel behind for the next
      // test (idempotent when the fix already tore it down).
      destroyTransferPanel();
      setTransferPanelHost(null);
      vi.unstubAllGlobals();
    }
  });
});

describe("transfer panel mount at shell mount (naslo-kd0t)", () => {
  it("a session restored without a Files window still mounts the panel — the rehydrated UNCERTAIN row is adjudicable", () => {
    // F5 aftermath under test: the previous session left an UNCERTAIN upload
    // (persisted metadata) and a recorded open-set WITHOUT any files window
    // (Files was closed before the reload). The SHELL — not the first Files
    // render — must mount the panel, or the restored row stays invisible and
    // unadjudicable for the whole session.
    handles?.destroy();
    handles = null;
    localStorage.setItem("naslo.transferRecords.v1", JSON.stringify({
      v: 1,
      records: [{
        id: "tr-kd0t",
        kind: "upload",
        rootId: "spc-docs",
        path: "/docs/report.odt",
        fileName: "report.odt",
        totalSize: 2048,
        sent: 1024,
        state: "uncertain",
        uploadUid: "upl-kd0t",
        errorCode: "COMMIT_UNCERTAIN",
        errorMessage: "commit outcome unknown",
      }],
    }));
    // Returning session whose recorded set has no files window (dashboard
    // only) — the panel mount cannot ride a Files render.
    localStorage.setItem(OPEN_APPS_STORAGE_KEY, JSON.stringify([{ app: "dashboard" }]));
    // Module-load rehydration ran before this write; replay it for the F5.
    expect(rehydrateTransfers()).toBe(1);
    try {
      handles = renderDesktopPage(container);
      // No Files window exists in this session — the precondition the fix
      // addresses (previously the panel never mounted without one).
      expect(windowIds("files")).toHaveLength(0);
      // The toggle mounted with the shell, into the registered task bar…
      expect(byTestId("transfer-panel-toggle").closest(".desktop-topbar")).not.toBeNull();
      // …and the restored UNCERTAIN row renders with its adjudication verbs
      // — visible and settleable without opening any Files window.
      expect(byTestId("transfer-item-tr-kd0t").getAttribute("data-state")).toBe("uncertain");
      expect(byTestId("files-transfer-adjudicate-confirm-tr-kd0t")).toBeInstanceOf(HTMLButtonElement);
      expect(byTestId("files-transfer-adjudicate-abandon-tr-kd0t")).toBeInstanceOf(HTMLButtonElement);
    } finally {
      // Store hygiene for later suites in this file (localStorage is
      // cleared by beforeEach; the module singleton is not).
      transferStore.getState().remove("tr-kd0t");
    }
  });
});

describe("window projection reachability (naslo-8jlw)", () => {
  it("the fitted projection clamps left/top to the live layer — a drag past the edge cannot park the whole window outside", async () => {
    // A MIN-size Files window on a 1280×720 layer (the numeric model keeps
    // its logical 1920×1080 DESKTOP_AREA — the DOM projection is the
    // seam that must honor the ACTUAL work area, naslo-fccl precedent).
    const id = windowManager.getState().open("files", { x: 0, y: 0, w: MIN_SIZE.w, h: MIN_SIZE.h });
    if (id === null) throw new Error("files window not opened");
    const layer = byTestId("window-layer");
    vi.spyOn(layer, "getBoundingClientRect").mockReturnValue({
      width: 1280,
      height: 720,
      x: 0,
      y: 0,
      top: 0,
      left: 0,
      right: 1280,
      bottom: 720,
      toJSON: () => ({}),
    } as DOMRect);
    // Drag far past the right/bottom edge: the MODEL clamps against the
    // logical 1920×1080 → x=1680, y=920, both outside this layer. The old
    // projection painted left/top verbatim → the whole window sat past the
    // layer's edge (overflow:clip eats it; dock summon only focuses — no
    // way back but close).
    windowManager.getState().move(id, 1700, 1000);
    // The move is a geometry-only echo — its projection lands on the
    // rAF-coalesced light path (naslo-vb3e), so await the frame before
    // reading the projected styles.
    await nextFrame();
    const win = byTestId(`window-${id}`);
    const left = Number.parseFloat(win.style.left);
    const top = Number.parseFloat(win.style.top);
    const width = Number.parseFloat(win.style.width);
    // Reachability floor: at least a MIN-size window (the full titlebar
    // width) stays inside the live layer.
    expect(left + MIN_SIZE.w).toBeLessThanOrEqual(1280);
    expect(top + MIN_SIZE.h).toBeLessThanOrEqual(720);
    expect(width).toBe(MIN_SIZE.w);
  });
});

describe("window control buttons drive the state machine", () => {
  it("minimize/maximize/unmaximize/close through the DOM", () => {
    const id = openWindow("dashboard");
    const win = byTestId(`window-${id}`);

    byTestId(`window-maximize-${id}`).click();
    expect(win.dataset["status"]).toBe("maximized");
    // The maximize button flips to the restore-down label from the catalog.
    expect(byTestId(`window-maximize-${id}`).getAttribute("aria-label")).toBe(
      translate("en", "window.unmaximize"),
    );

    byTestId(`window-maximize-${id}`).click();
    expect(win.dataset["status"]).toBe("normal");

    byTestId(`window-close-${id}`).click();
    expect(document.querySelector(`[data-testid="window-${id}"]`)).toBeNull();
    expect(byTestId("window-layer").children).toHaveLength(0);
    expect(dockItemIds()).toEqual(["files", "settings"]); // pinned only, none running
  });

  it("window bodies render app components bound to testids", () => {
    // resourceKey is "rootId:path"; the key's path portion renders verbatim.
    const id = openWindow("files", "main:vault/docs");
    expect(byTestId(`app-files-${id}`)).toBeInstanceOf(HTMLElement);
    expect(byTestId(`app-files-path-${id}`).textContent).toBe("vault/docs");
  });

  it("keeps minimize, restore, maximize, and close usable at a narrow browser width", () => {
    const width = vi.spyOn(window, "innerWidth", "get").mockReturnValue(390);
    const id = openWindow("dashboard");
    const win = byTestId(`window-${id}`);

    byTestId(`window-maximize-${id}`).click();
    expect(win.dataset["status"]).toBe("maximized");
    byTestId(`window-maximize-${id}`).click();
    expect(win.dataset["status"]).toBe("normal");
    byTestId(`window-minimize-${id}`).click();
    expect(win.hidden).toBe(true);
    byTestId("dock-item-dashboard").click();
    expect(byTestId(`window-${id}`).hidden).toBe(false);
    byTestId(`window-close-${id}`).click();
    expect(document.querySelector(`[data-testid="window-${id}"]`)).toBeNull();
    width.mockRestore();
  });

  it("a titlebar dblclick on blank chrome toggles maximize/unmaximize; a dblclick on a control does not (naslo-9o28c)", () => {
    const id = openWindow("dashboard");
    const win = byTestId(`window-${id}`);
    const titlebar = win.querySelector<HTMLElement>(".window-titlebar");
    if (titlebar === null) throw new Error("missing .window-titlebar");

    // Blank titlebar area (the titlebar itself is the target): maximize.
    titlebar.dispatchEvent(new MouseEvent("dblclick", { bubbles: true }));
    expect(win.dataset["status"]).toBe("maximized");
    // Second dblclick: back to normal (same toggle branch as the button).
    titlebar.dispatchEvent(new MouseEvent("dblclick", { bubbles: true }));
    expect(win.dataset["status"]).toBe("normal");

    // A dblclick landing on a window control never toggles (the closest
    // ("button") exclusion — controls own their clicks, and only them).
    byTestId(`window-minimize-${id}`).dispatchEvent(new MouseEvent("dblclick", { bubbles: true }));
    expect(win.dataset["status"]).toBe("normal");
    expect(win.hidden).toBe(false); // no minimize fired either
  });
});

/** Traffic-light macOS semantics (naslo-7vsj). The 2026-10-10 ruling moved
 * the binding from by-position (min=red/max=yellow/close=green) to TRUE
 * macOS semantics: the LEFTMOST red dot closes, the MIDDLE yellow dot
 * minimizes, the RIGHTMOST green dot maximizes. Visual form is unchanged —
 * left red / middle yellow / right green — only the actions swap onto the
 * macOS-trained positions. These tests pin position → semantics, because
 * the identity-keyed testids above (window-minimize-*) keep passing no
 * matter which slot a button sits in. */
describe("traffic-light macOS semantics (naslo-7vsj)", () => {
  /** The three titlebar controls in DOM order — flex row, so DOM order IS
   * the visual left→right order. */
  function controls(id: string): [HTMLElement, HTMLElement, HTMLElement] {
    const nodes = [
      ...document.querySelectorAll<HTMLElement>(
        `[data-testid="window-${id}"] .window-titlebar > .window-control`,
      ),
    ];
    if (nodes.length !== 3) throw new Error(`expected 3 window controls, got ${nodes.length}`);
    return [nodes[0]!, nodes[1]!, nodes[2]!];
  }

  /** Inner markup of a control's hover-revealed glyph. */
  function glyph(button: HTMLElement): string {
    const svg = button.querySelector("svg");
    if (svg === null) throw new Error("window control carries no glyph svg");
    return svg.innerHTML;
  }

  it("left-to-right the dots are close, minimize, maximize (macOS slots, class + accessible name)", () => {
    const id = openWindow("dashboard");
    const [left, mid, right] = controls(id);
    expect(left.getAttribute("data-testid")).toBe(`window-close-${id}`);
    expect(left.classList.contains("traffic-close")).toBe(true);
    expect(left.getAttribute("aria-label")).toBe(translate("en", "window.close"));
    expect(mid.getAttribute("data-testid")).toBe(`window-minimize-${id}`);
    expect(mid.classList.contains("traffic-min")).toBe(true);
    expect(mid.getAttribute("aria-label")).toBe(translate("en", "window.minimize"));
    expect(right.getAttribute("data-testid")).toBe(`window-maximize-${id}`);
    expect(right.classList.contains("traffic-max")).toBe(true);
    expect(right.getAttribute("aria-label")).toBe(translate("en", "window.maximize"));
  });

  it("clicking the left dot closes, the middle dot minimizes, the right dot maximizes (spied, not really closed)", () => {
    const id = openWindow("dashboard");
    const state = windowManager.getState();
    const closeSpy = vi.spyOn(state, "close").mockImplementation(() => {});
    const minSpy = vi.spyOn(state, "minimize").mockImplementation(() => {});
    const maxSpy = vi.spyOn(state, "maximize").mockImplementation(() => {});
    const [left, mid, right] = controls(id);

    left.click();
    expect(closeSpy).toHaveBeenCalledTimes(1);
    expect(closeSpy).toHaveBeenCalledWith(id);
    mid.click();
    expect(minSpy).toHaveBeenCalledTimes(1);
    expect(minSpy).toHaveBeenCalledWith(id);
    right.click();
    expect(maxSpy).toHaveBeenCalledTimes(1);
    expect(maxSpy).toHaveBeenCalledWith(id);
    // The mocks swallowed the actions: the window survives on the store.
    expect(windowManager.getState().windows.some((w) => w.id === id)).toBe(true);
    closeSpy.mockRestore();
    minSpy.mockRestore();
    maxSpy.mockRestore();
  });

  it("hover glyphs follow the semantics (x on the left dot, minus on the middle, box on the right)", () => {
    const id = openWindow("dashboard");
    const [left, mid, right] = controls(id);
    // Distinctive inner markup from ui/icons/functionalIcons.ts GLYPHS
    // (innerHTML expands the source's self-closing paths).
    expect(glyph(left)).toContain('<path d="M18 6 6 18"></path>'); // close -> x
    expect(glyph(mid)).toContain('<path d="M5 12h14"></path>'); // minimize -> minus
    expect(glyph(right)).toContain("<rect"); // maximize -> square
  });
});

describe("desktop wallpaper preference", () => {
  it("applies the selected official wallpaper to the desktop surface", () => {
    const desktop = byTestId("desktop");
    expect(desktop.dataset["wallpaper"]).toBe("aurora");
    selectOfficialWallpaper("lagoon");
    expect(desktop.dataset["wallpaper"]).toBe("lagoon");
  });
});

describe("global search (discover + open only)", () => {
  it("typing filters the index; selecting a resource result opens its window", () => {
    // resourceKey must be the rooted "rootId:path" shape the Files window
    // parses (naslo-3gf removed the no-colon compat reading).
    registerResource({ id: "share-photos", label: "Team Photos", appId: "files", resourceKey: "main:team-photos" });
    const input = byTestId("global-search-input") as HTMLInputElement;
    input.value = "photos";
    input.dispatchEvent(new Event("input"));

    const results = byTestId("global-search-results");
    expect(results.hidden).toBe(false);
    const hit = byTestId("search-result-resource-main:team-photos");
    expect(hit.dataset["appId"]).toBe("files");
    expect(hit.dataset["kind"]).toBe("resource");

    hit.click();
    const ids = windowIds("files");
    expect(ids).toHaveLength(1);
    expect(byTestId(`window-${ids[0]}`).dataset["resourceKey"]).toBe("main:team-photos");
  });

  it("ArrowDown/ArrowUp walk the rows; Enter opens the ACTIVE one (Spotlight contract, naslo-g30og)", () => {
    const input = byTestId("global-search-input") as HTMLInputElement;
    input.value = "s";
    input.dispatchEvent(new Event("input"));
    const results = byTestId("global-search-results");
    const buttons = [...results.querySelectorAll("button")] as HTMLButtonElement[];
    expect(buttons.length).toBeGreaterThanOrEqual(2);
    // Typing resets the keyboard selection to the first row.
    expect(buttons[0]!.classList.contains("global-search-active")).toBe(true);
    expect(buttons[0]!.getAttribute("aria-selected")).toBe("true");

    input.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowDown" }));
    expect(buttons[0]!.classList.contains("global-search-active")).toBe(false);
    expect(buttons[1]!.classList.contains("global-search-active")).toBe(true);

    // ArrowUp walks back (wrap-around is the short-list contract).
    input.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowUp" }));
    expect(buttons[0]!.classList.contains("global-search-active")).toBe(true);

    input.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowDown" }));
    const appId = buttons[1]!.dataset["appId"] ?? "";
    const before = windowIds(appId).length;
    input.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter" }));
    expect(windowIds(appId).length).toBe(before + 1);
  });

  it("an app result opens the app; no match leaves the list hidden", async () => {
    const input = byTestId("global-search-input") as HTMLInputElement;
    input.value = "set";
    input.dispatchEvent(new Event("input"));
    byTestId("search-result-app-settings").click();
    expect(windowIds("settings")).toHaveLength(1);

    input.value = "zzz-no-match";
    input.dispatchEvent(new Event("input"));
    expect(byTestId("global-search-results").hidden).toBe(true);
    expect(byTestId("window-layer").children).toHaveLength(2); // default Dashboard + Settings
    // naslo-g30og: once BOTH legs settle empty the menu OPENS with the
    // explicit no-results line — silence is indistinguishable from broken.
    await flush();
    expect(byTestId("global-search-results").hidden).toBe(false);
    expect(byTestId("global-search-no-results").textContent).toBe(translate("en", "search.noResults"));
    expect(document.querySelector('[data-testid^="search-result-"]')).toBeNull();
  });

  it("a refused indexed leg renders the server's answer in place (no fake results)", async () => {
    const input = byTestId("global-search-input") as HTMLInputElement;
    fetchMock.mockImplementation(async (url) => {
      if (url === SEARCH_QUERY_PATH) {
        return jsonResponse(503, { error: { code: "SERVER_BUSY", message: "nasd: search busy" } });
      }
      return jsonResponse(200, { folders: [] });
    });
    input.value = "anything";
    input.dispatchEvent(new Event("input"));
    await flush();
    const results = byTestId("global-search-results");
    // The menu EXISTS to carry the refusal — evidence in place, not silence.
    expect(results.hidden).toBe(false);
    expect(byTestId("global-search-indexed-refusal").textContent).toBe(
      `${translate("en", "error.inPlace.prefix")} SERVER_BUSY — nasd: search busy`,
    );
    // And clearing the box clears the refusal (empty query, no network call).
    input.value = "";
    input.dispatchEvent(new Event("input"));
    expect(byTestId("global-search-results").hidden).toBe(true);
  });

  it("Escape collapses the open dropdown and it stays collapsed until the next input (naslo-9o28c)", async () => {
    const input = byTestId("global-search-input") as HTMLInputElement;
    input.value = "set";
    input.dispatchEvent(new Event("input"));
    expect(byTestId("global-search-results").hidden).toBe(false);

    input.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    expect(byTestId("global-search-results").hidden).toBe(true);

    // The dismissal latches: a late indexed answer / re-render must not
    // pop the menu back open (the stub answers empty, so render runs).
    await flush();
    expect(byTestId("global-search-results").hidden).toBe(true);

    // Typing re-opens it (the spotlight vocabulary).
    input.value = "files";
    input.dispatchEvent(new Event("input"));
    expect(byTestId("global-search-results").hidden).toBe(false);
  });

  it("a mousedown outside the search box collapses the dropdown (naslo-9o28c)", async () => {
    const input = byTestId("global-search-input") as HTMLInputElement;
    input.value = "set";
    input.dispatchEvent(new Event("input"));
    const results = byTestId("global-search-results");
    expect(results.hidden).toBe(false);

    // A press inside the search box (typing, picking a result) keeps it.
    input.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
    expect(results.hidden).toBe(false);

    // A press anywhere else collapses it — the dock menu's same gesture.
    document.body.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
    expect(results.hidden).toBe(true);

    // Typing re-opens.
    input.value = "files";
    input.dispatchEvent(new Event("input"));
    expect(results.hidden).toBe(false);
  });
});

describe("global search: indexed files leg (naslo-rvj)", () => {
  /** One indexed hit over one shared folder: hit {sf-1, docs/meet.txt} maps
   * to the containing directory "sp-1:vault/docs" via the synced folder row
   * (path "vault", canonical view-root-relative). */
  function stubFolderAndHits(): void {
    fetchMock.mockImplementation(async (url, init) => {
      if (url === managerPath(SHARING_FOLDERS_PATH)) {
        return jsonResponse(200, {
          folders: [
            {
              uid: "sf-1",
              name: "Team Docs",
              spaceUid: "sp-1",
              path: "vault",
              readOnly: false,
              protocolHidden: false,
              uiHidden: false,
              status: "Active",
              entityVersion: 1,
              createdAt: "2026-10-07T08:00:00Z",
              updatedAt: "2026-10-07T08:00:00Z",
            },
          ],
        });
      }
      if (url === SEARCH_QUERY_PATH) {
        void init;
        return jsonResponse(200, {
          hits: [{ folderUid: "sf-1", rel: "docs/meet.txt", snippet: "weekly [sync] notes" }],
          deniedCount: 0,
          candidatesExamined: 1,
          limited: false,
        });
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `desktop.test: no route for ${String(url)}` } });
    });
  }

  async function type(query: string): Promise<HTMLInputElement> {
    const input = byTestId("global-search-input") as HTMLInputElement;
    input.value = query;
    input.dispatchEvent(new Event("input"));
    await flush();
    return input;
  }

  it("renders indexed hits under the source header and opens the containing directory", async () => {
    stubFolderAndHits();
    await syncSharedFolderResources(); // the mount sync already ran on empty

    await type("sync");
    const results = byTestId("global-search-results");
    expect(results.hidden).toBe(false);
    // Honest source label, from the catalog.
    expect(byTestId("global-search-indexed-header").textContent).toBe(
      translate("en", "search.indexed.section"),
    );
    const hit = byTestId("search-result-indexed-indexed:sf-1:docs/meet.txt");
    expect(hit.dataset["kind"]).toBe("indexed");
    expect(hit.dataset["appId"]).toBe("files");
    // The open target is the hit's CONTAINING directory (Files opens dirs).
    expect(hit.dataset["resourceKey"]).toBe("sp-1:vault/docs");
    expect(hit.textContent).toContain("meet.txt");
    expect(hit.textContent).toContain("weekly [sync] notes"); // snippet verbatim

    hit.click();
    const ids = windowIds("files");
    expect(ids).toHaveLength(1);
    expect(byTestId(`window-${ids[0]}`).dataset["resourceKey"]).toBe("sp-1:vault/docs");
  });

  it("surfaces the server's own counts verbatim (denied / unmapped / limited)", async () => {
    fetchMock.mockImplementation(async (url) => {
      if (url === managerPath(SHARING_FOLDERS_PATH)) return jsonResponse(200, { folders: [] });
      if (url === SEARCH_QUERY_PATH) {
        return jsonResponse(200, {
          hits: [{ folderUid: "sf-gone", rel: "x.txt", snippet: "orphan" }],
          deniedCount: 2,
          candidatesExamined: 9,
          limited: true,
        });
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: "no route" } });
    });

    await type("x");
    expect(byTestId("global-search-indexed-denied").textContent).toBe(
      translate("en", "search.indexed.denied").replace("{n}", "2"),
    );
    // The unmapped hit (no folder row → no open target) is COUNTED, dropped:
    expect(byTestId("global-search-indexed-unmapped").textContent).toBe(
      translate("en", "search.indexed.unmapped").replace("{n}", "1"),
    );
    expect(document.querySelector('[data-testid^="search-result-indexed-"]')).toBeNull();
    expect(byTestId("global-search-indexed-limited").textContent).toBe(
      translate("en", "search.indexed.limited"),
    );
  });

  it("a stale indexed answer never replaces the newest menu (seq guard)", async () => {
    // Each query parks on its own gate; the test releases them out of order.
    const resolvers: ((res: Response) => void)[] = [];
    fetchMock.mockImplementation(async (url) => {
      if (url !== SEARCH_QUERY_PATH) return jsonResponse(200, { folders: [] });
      return new Promise<Response>((resolve) => {
        resolvers.push(resolve);
      });
    });

    const input = byTestId("global-search-input") as HTMLInputElement;
    input.value = "first";
    input.dispatchEvent(new Event("input"));
    input.value = "second";
    input.dispatchEvent(new Event("input")); // the first query is aborted, a second one starts
    expect(resolvers).toHaveLength(2);

    // Releasing the OLDER query's answer first must not touch the menu:
    // its request was aborted and its answer is stale by sequence.
    resolvers[0]?.(
      jsonResponse(200, {
        hits: [{ folderUid: "sf-old", rel: "old.txt", snippet: "stale" }],
        deniedCount: 0,
        candidatesExamined: 1,
        limited: false,
      }),
    );
    await flush();
    expect(byTestId("global-search-results").hidden).toBe(true); // second query still in flight

    resolvers[1]?.(jsonResponse(200, { hits: [], deniedCount: 0, candidatesExamined: 0, limited: false }));
    await flush();
    // naslo-g30og: the settled-empty answer renders the explicit no-results
    // line (the menu opens, no result rows).
    expect(byTestId("global-search-results").hidden).toBe(false);
    expect(byTestId("global-search-no-results")).not.toBeNull();
    expect(document.querySelector('[data-testid^="search-result-indexed-"]')).toBeNull();
  });
});

describe("i18n of the shell", () => {
  it("switching the locale re-labels window titles and launcher entries from the catalog", () => {
    const id = openWindow("dashboard");
    expect(byTestId(`window-title-${id}`).textContent).toBe(translate("en", "app.dashboard.title"));
    languageStore.getState().setLocale("zh");
    expect(byTestId(`window-title-${id}`).textContent).toBe(translate("zh", "app.dashboard.title"));
    expect(
      byTestId("launcher-app-dashboard").querySelector('[data-i18n="app.dashboard.title"]')?.textContent,
    ).toBe(translate("zh", "app.dashboard.title"));
  });
});

describe("global shortcut: search focus (naslo-53j.5)", () => {
  afterEach(() => {
    localStorage.removeItem(SHORTCUTS_ENABLED_STORAGE_KEY);
    shortcutsEnabledStore.getState().setEnabled(true);
  });

  function pressKey(init: KeyboardEventInit): boolean {
    const ev = new KeyboardEvent("keydown", { cancelable: true, ...init });
    document.dispatchEvent(ev);
    return ev.defaultPrevented;
  }

  it("Ctrl+K and ⌘K focus the global search input; a bare K does nothing", () => {
    const input = byTestId("global-search-input");
    expect(pressKey({ key: "k", ctrlKey: true })).toBe(true);
    expect(document.activeElement).toBe(input);

    (input as HTMLInputElement).blur();
    expect(pressKey({ key: "k", metaKey: true })).toBe(true);
    expect(document.activeElement).toBe(input);

    (input as HTMLInputElement).blur();
    expect(pressKey({ key: "k" })).toBe(false);
    expect(document.activeElement).not.toBe(input);
  });

  it("the master switch governs it immediately — off, then on, without remounting", () => {
    const input = byTestId("global-search-input");
    shortcutsEnabledStore.getState().setEnabled(false);
    expect(pressKey({ key: "k", ctrlKey: true })).toBe(false);
    expect(document.activeElement).not.toBe(input);

    shortcutsEnabledStore.getState().setEnabled(true);
    expect(pressKey({ key: "k", ctrlKey: true })).toBe(true);
    expect(document.activeElement).toBe(input);
  });

  it("typing inside the search input does not re-trigger the shortcut (editable stand-down)", () => {
    const input = byTestId("global-search-input");
    input.focus();
    const ev = new KeyboardEvent("keydown", { key: "k", ctrlKey: true, cancelable: true });
    input.dispatchEvent(ev);
    expect(ev.defaultPrevented).toBe(false);
  });

  it("destroy() unregisters the desktop binding", () => {
    handles?.destroy();
    handles = null;
    expect(pressKey({ key: "k", ctrlKey: true })).toBe(false);
  });
});

describe("dashboard auto-open (qna/07 §A1)", () => {
  /** Remounts the page over a controlled wm/storage state: the hook judges
   * "returning session" by the persistence KEY's presence, not by the open
   * set. */
  function remountWithStorage(storageValue: string | null): void {
    handles?.destroy();
    handles = null;
    windowManager.getState().closeAll();
    if (storageValue === null) localStorage.removeItem(OPEN_APPS_STORAGE_KEY);
    else localStorage.setItem(OPEN_APPS_STORAGE_KEY, storageValue);
    handles = renderDesktopPage(container);
  }

  it("a fresh login (no recorded list) opens Dashboard focused", () => {
    remountWithStorage(null);
    const ids = windowIds("dashboard");
    expect(ids).toHaveLength(1);
    expect(byTestId(`window-${ids[0]}`).getAttribute("data-focused")).toBe("true");
  });

  it("a returning session that recorded an EMPTY desktop is not resurrected", () => {
    // The user closed everything, then hit F5: the recorded empty list
    // outranks the fresh-login default.
    remountWithStorage("[]");
    expect(byTestId("window-layer").children).toHaveLength(0);
    localStorage.removeItem(OPEN_APPS_STORAGE_KEY);
  });
});

/* --- sharing change stream (naslo-rc2 ②) ---------------------------------- */

/** Minimal EventSource double installed for one test: records the URL and
 * listeners, replays frames on emit. */
class FakeEventSource {
  static last: FakeEventSource | null = null;
  closed = false;
  private listeners = new Map<string, ((ev: MessageEvent) => void)[]>();
  constructor(url: string) {
    void url;
    FakeEventSource.last = this;
  }
  addEventListener(type: string, cb: (ev: MessageEvent) => void): void {
    const arr = this.listeners.get(type) ?? [];
    arr.push(cb);
    this.listeners.set(type, arr);
  }
  close(): void {
    this.closed = true;
  }
  emit(type: string, data?: string): void {
    for (const cb of this.listeners.get(type) ?? []) cb({ data } as MessageEvent);
  }
}

describe("sharing change stream (naslo-rc2 ②)", () => {
  /** The full SharingFolderView row the re-sync answers with after the hint. */
  const LIVE_ROW = {
    uid: "sf-live",
    name: "Live Docs",
    spaceUid: "sp-1",
    path: "vault/live",
    readOnly: false,
    protocolHidden: false,
    uiHidden: false,
    status: "Active",
    entityVersion: 1,
    createdAt: "2026-10-07T08:00:00Z",
    updatedAt: "2026-10-07T08:00:00Z",
  };

  /** Remounts the page with the fake EventSource installed (the shared
   * beforeEach mounts before the stub exists — jsdom has none by default,
   * so that first mount honestly degrades to a no-op subscription). */
  function mountWithFakeSource(
    listResponses: unknown[],
  ): { calls: () => number; source: () => FakeEventSource } {
    handles?.destroy();
    handles = null;
    vi.stubGlobal("EventSource", FakeEventSource);
    FakeEventSource.last = null;
    let listCalls = 0;
    fetchMock.mockImplementation(async (url) => {
      if (url === managerPath(SHARING_FOLDERS_PATH)) {
        const body = listResponses[Math.min(listCalls, listResponses.length - 1)];
        listCalls += 1;
        return jsonResponse(200, body);
      }
      if (url === SEARCH_QUERY_PATH) {
        return jsonResponse(200, { hits: [], deniedCount: 0, candidatesExamined: 0, limited: false });
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: "desktop.test: no route" } });
    });
    handles = renderDesktopPage(container);
    return {
      calls: () => listCalls,
      source: () => {
        const es = FakeEventSource.last;
        if (es === null) throw new Error("no EventSource was constructed");
        return es;
      },
    };
  }

  it("a sharing.folder.created hint re-reads the authorized list and registers the folder live", async () => {
    const fx = mountWithFakeSource([{ folders: [] }, { folders: [LIVE_ROW] }]);
    await flush();
    expect(fx.calls()).toBe(1); // the mount-time snapshot
    expect(searchGlobal("live docs", "en")).toHaveLength(0);

    fx.source().emit("sharing.folder.created", JSON.stringify({ folderUid: "sf-live" }));
    await flush();
    expect(fx.calls()).toBe(2); // the hint triggered the re-read (payload never merged)
    expect(searchGlobal("live docs", "en").map((h) => h.resourceKey)).toEqual(["sp-1:vault/live"]);

    // The menu renders the resource entry from the refreshed register.
    const input = byTestId("global-search-input") as HTMLInputElement;
    input.value = "live docs";
    input.dispatchEvent(new Event("input"));
    expect(document.querySelector('[data-testid="search-result-resource-sp-1:vault/live"]')).not.toBeNull();
  });

  it("a resync (stream cut) answers with the same authorized re-read", async () => {
    const fx = mountWithFakeSource([{ folders: [] }]);
    await flush();
    expect(fx.calls()).toBe(1);
    fx.source().emit("resync");
    await flush();
    expect(fx.calls()).toBe(2);
  });

  it("destroy() closes the stream (no EventSource leak)", async () => {
    const fx = mountWithFakeSource([{ folders: [] }]);
    await flush();
    expect(fx.source().closed).toBe(false);
    handles?.destroy();
    handles = null;
    expect(fx.source().closed).toBe(true);
  });
});

describe("admin-only app visibility (naslo-qom4) + manager module axis (naslo-rpjx)", () => {
  /** A manager-module fixture (the real network descriptor lives in the
   * manager bundle, outside the core entry). */
  const managerFixture = {
    id: "manager-fixture",
    titleKey: "app.network.title" as const,
    icon: "⛃",
    policy: "singleton" as const,
    adminOnly: true,
    module: "manager" as const,
    component: () => document.createElement("div"),
  };

  it("prunes an adminOnly app for USER and an absent role (fail-closed), keeps it for ADMIN", () => {
    registerApp(managerFixture);
    // This leg pins the fail-closed ABSENCE default — flip the combined
    // deployment fixture off (the beforeEach default) for its duration.
    setManagerAxesForDesktop(false);
    for (const role of ["USER", ""]) {
      const ids = listVisibleApps(role).map((a) => a.id);
      expect(ids).not.toContain("manager-fixture");
      expect(ids).toContain("files");
    }
    // With the manager module absent (fail-closed default) even ADMIN
    // does not see it.
    expect(listVisibleApps("ADMIN").map((a) => a.id)).not.toContain("manager-fixture");
  });

  it("shows a manager-module app for ADMIN only when the axes hold", () => {
    registerApp(managerFixture);
    capabilitiesStore.setState({
      modules: {
        manager: { id: "manager", installed: true, enabled: true, available: true, permitted: true },
      },
      loaded: true,
    });
    expect(listVisibleApps("ADMIN").map((a) => a.id)).toContain("manager-fixture");
    expect(listVisibleApps("USER").map((a) => a.id)).not.toContain("manager-fixture");
  });
});
