/*
 * Desktop shell page (issue naslo-53j.2, architecture.md §11.1): the
 * multi-window App 壳 — window layer (drag/resize controls, stacking),
 * Launcher (start menu over the app registry), Taskbar (running windows,
 * focus, minimize/restore) and global search (discovery + open only).
 *
 * Architecture follows the 53j.1 skeleton discipline:
 *  - All window truth lives in the wm store (src/wm/windowManager.ts);
 *    this file only renders store state into DOM and dispatches actions.
 *  - Every interactive/stable node carries a data-testid; tests bind
 *    testids only, and expected copy is read from the i18n catalog.
 *  - DOM nodes for open windows are reused across renders (keyed by
 *    window id) so a drag gesture is not destroyed by the store echo of
 *    its own move/resize; window add/close churns nodes, geometry only
 *    syncs styles.
 *  - A new session renders a clean desktop: the store starts empty on
 *    empty storage; F5 restore re-opens apps at default geometry
 *    (src/wm/persistence.ts).
 *  - Global search (naslo-rvj) runs BOTH §11.1 legs through one menu: the
 *    local index (apps + registered resources — the Shared Folders register
 *    through search/sharedFolderSearch, synced at mount and kept fresh by
 *    the sharing change stream, naslo-rc2 ②) and the indexed files (POST
 *    /api/v1/search/query per input, sequenced). The indexed section
 *    carries the honest source label; server counts
 *    (deniedCount/limited/unmapped) surface verbatim, never swallowed.
 */
import { t, translate, applyI18n, languageStore, type CatalogKey } from "../i18n.ts";
import { getApp, listVisibleApps, subscribeRegistry } from "../apps/registry.ts";
import { sessionStore } from "../store/session.ts";
import { capabilitiesStore } from "../store/capabilities.ts";
import { flushPrefs } from "../store/prefs.ts";
import { ensureBuiltInAppsRegistered } from "../apps/builtins.ts";
import {
  ensureManagerUI,
  mountManagerStatus,
  type ManagerStatusHandle,
} from "../shell/managerUI.ts";
import { windowManager, type WindowManagerState } from "../wm/windowManager.ts";
import { MIN_SIZE, type WindowRecord } from "../wm/types.ts";
import { searchGlobal } from "../search/globalSearch.ts";
import {
  syncSharedFolderResources,
  resetSharedFolderResources,
  activeFolderSnapshot,
  subscribeSharingFolderChanges,
} from "../search/sharedFolderSearch.ts";
import { searchIndexedFiles, type IndexedFileSearchOutcome } from "../search/indexedFileSearch.ts";
// The generic ApiError decoders live on api/files.ts since naslo-3gf — one
// decoder, no per-surface copies (they read the wire envelope, nothing
// files-specific).
import { fileErrorCode, fileErrorMessage } from "../api/files.ts";
import { formatRefusal } from "../ui/refusal.ts";
import { registerShortcut, SHORTCUT_LAYERS } from "../shortcuts/shortcuts.ts";
import { installShortcutSheet } from "../shortcuts/shortcutSheet.ts";
import { OPEN_APPS_STORAGE_KEY, clearOpenAppsPersistence } from "../wm/persistence.ts";
import { el } from "../ui/dom.ts";
// Icon system (spec §4, bd naslo-tksl): original app icons per app id +
// the Lucide functional set for window controls. App icons and functional
// icons are separate families by design.
import { appIcon, functionalIcon, type FunctionalIconName } from "../ui/icons/index.ts";
import { themeDescriptor, themeStore, applyTheme } from "../theme.ts";
import "../styles/desktop.css";
// Shell-level task center (naslo-v7e) and notification center (naslo-2mq):
// the two global surface entries this file owns — one mount line each,
// all behavior lives in the components (src/shell/*).
import { mountTaskCenter } from "../shell/taskCenter.ts";
import { mountNotificationCenter } from "../shell/notificationCenter.ts";
// Account/user menu (naslo-zy54): the desktop's logout entry over POST
// /api/v1/logout — the shell's third one-line global surface mount; all
// behavior lives in the component (src/shell/userMenu.ts).
import { mountUserMenu } from "../shell/userMenu.ts";
// Transfer entry host (naslo-ipv9): the transfer toggle joins the task bar
// (top bar) next to the two entries above; registration is one line — all
// behavior lives in the component (src/apps/filesApp/transferPanel.ts).
// naslo-lisk: the shell also owns the panel's TEARDOWN — the host pointer
// alone does not drop the panel's store subscriptions / Zag machine.
import { setTransferPanelHost, destroyTransferPanel, ensureTransferPanelMounted } from "../apps/filesApp/transferPanel.ts";
import { clearTransferPersistence } from "../apps/filesApp/transferStore.ts";
import { loadWallpaper, wallpaperStore, type WallpaperState } from "../wallpaper.ts";
// Launcher popup mechanics (naslo-3zgw): the open/close state machine is a
// @zag-js/popover instance — it owns the trigger's expanded-state aria,
// Escape and outside-interaction dismissal; the DOM (classes, data-testids,
// CSS positioning) is unchanged.
import * as popover from "@zag-js/popover";
import { normalizeProps, VanillaMachine, spreadProps } from "@zag-js/vanilla";

export interface DesktopPageHandles {
  root: HTMLElement;
  destroy: () => void;
}

/** The DOM pieces of one open window, kept keyed by window id. */
interface WindowElements {
  root: HTMLElement;
  title: HTMLElement;
  minimize: HTMLElement;
  maximize: HTMLElement;
  close: HTMLElement;
}

export function renderDesktopPage(container: HTMLElement): DesktopPageHandles {
  ensureBuiltInAppsRegistered();

  const root = el("section", {
    class: "desktop-page",
    "data-testid": "desktop",
    "data-i18n-aria": "desktop.title",
  });

  function syncWallpaper(state: WallpaperState): void {
    if (state.selection.kind === "official") {
      root.dataset["wallpaper"] = state.selection.id;
      root.style.removeProperty("background-image");
      return;
    }
    if (state.customUrl !== null) {
      root.dataset["wallpaper"] = "custom";
      // The URL is a browser-created blob URL over a validated raster Blob;
      // user text never enters the CSS declaration.
      root.style.backgroundImage = `url("${state.customUrl}")`;
    } else {
      // Honest fallback while a saved image is absent/unreadable.
      root.dataset["wallpaper"] = "aurora";
      root.style.removeProperty("background-image");
    }
  }
  syncWallpaper(wallpaperStore.getState());
  const unsubWallpaper = wallpaperStore.subscribe(syncWallpaper);
  void loadWallpaper();

  // --- top bar: global search + global surface entries -------------------
  // (spec §2: the launcher trigger lives in the Dock; the top bar carries
  // only search and the status entries — it stays deliberately slim.)
  const searchInput = el("input", {
    type: "search",
    class: "global-search-input",
    "data-testid": "global-search-input",
    "data-i18n-placeholder": "search.placeholder",
    "data-i18n-aria": "search.label",
    autocomplete: "off",
  });
  const searchResults = el("ul", {
    class: "global-search-results",
    "data-testid": "global-search-results",
    "data-i18n-aria": "search.label",
    hidden: "true",
  });
  const searchBox = el("div", { class: "global-search", "data-testid": "global-search" });
  searchBox.append(searchInput, searchResults);
  const topBar = el("header", { class: "desktop-topbar" });
  topBar.append(searchBox);

  // --- launcher menu: one entry per registered app ----------------------
  const launcherMenu = el("nav", {
    class: "launcher-menu",
    "data-testid": "launcher-menu",
    "data-i18n-aria": "launcher.title",
    hidden: "true",
  });
  launcherMenu.id = "naslo-launcher-content";
  const launcherTitle = el("h2", { class: "launcher-title", "data-i18n": "launcher.title" }, t("launcher.title"));
  const launcherItems = el("div", { class: "launcher-items" });
  launcherMenu.append(launcherTitle, launcherItems);

  /** Rebuilds the launcher entries (icon-pack switches re-run this, §J). */
  function rebuildLauncherItems(): void {
    launcherItems.replaceChildren();
    for (const app of listVisibleApps(sessionStore.getState().role)) {
      const item = el("button", {
        type: "button",
        class: "launcher-app",
        "data-testid": `launcher-app-${app.id}`,
        "data-app-id": app.id,
      });
      const iconWrap = el("span", { class: "launcher-app-icon", "aria-hidden": "true" });
      iconWrap.append(appIcon(app.id));
      item.append(
        iconWrap,
        el("span", { class: "launcher-app-title", "data-i18n": app.titleKey }, t(app.titleKey)),
      );
      item.addEventListener("click", () => {
        windowManager.getState().open(app.id);
        setLauncherOpen(false);
      });
      launcherItems.append(item);
    }
  }
  rebuildLauncherItems();

  // --- desktop icon grid + window layer + dock ---------------------------
  // (spec §2: desktop icons on the left in a two-column grid, windows
  // floating, the Dock at the bottom carrying Launcher + Pinned + Running.)
  const desktopIcons = el("div", {
    class: "desktop-icons",
    "data-testid": "desktop-icons",
  });

  /** naslo-s5747: the selected icon, held at mount scope so the selection
   * survives the grid's wholesale rebuilds (capability echoes / registry
   * notifications / icon-pack swaps re-run rebuildDesktopIcons and replace
   * every node — a DOM-only marker would be silently dropped, e2e-proven:
   * the mount-time capability read landed between click and assert). */
  let selectedIconAppId: string | null = null;

  /** Drops every icon's selection marker (naslo-s5747). */
  function clearIconSelection(): void {
    selectedIconAppId = null;
    for (const node of desktopIcons.querySelectorAll<HTMLElement>(".desktop-icon[data-selected]")) {
      node.removeAttribute("data-selected");
    }
  }

  /** Rebuilds the grid entries (icon artwork is baked into DOM at build
   * time, so an icon-pack switch re-runs this — qna/07 §J). */
  function rebuildDesktopIcons(): void {
    desktopIcons.replaceChildren();
    for (const app of listVisibleApps(sessionStore.getState().role)) {
      const iconBtn = el("button", {
        type: "button",
        class: "desktop-icon",
        "data-testid": `desktop-icon-${app.id}`,
        "data-app-id": app.id,
        tabindex: "0",
      });
      iconBtn.append(appIcon(app.id));
      iconBtn.append(
        el("span", { class: "desktop-icon-title", "data-i18n": app.titleKey }, t(app.titleKey)),
      );
      // naslo-s5747 (桌面图标对齐 macOS 惯例):单击只置选中——同排互斥,
      // 点另一个清前一个;双击才是打开,且与 dock 的 summonApp 同语义
      // (已运行 → 召唤最近窗口,未运行 → 打开),不再是单击即开。
      iconBtn.addEventListener("click", () => {
        clearIconSelection();
        selectedIconAppId = app.id;
        iconBtn.dataset["selected"] = "true";
      });
      iconBtn.addEventListener("dblclick", () => summonApp(app.id));
      // Enter 打开(图标 Tab 可达):preventDefault 掉按钮的合成 click,
      // 否则 Enter 只会重新选中自己。
      iconBtn.addEventListener("keydown", (event: KeyboardEvent) => {
        if (event.key !== "Enter") return;
        event.preventDefault();
        summonApp(app.id);
      });
      if (app.id === selectedIconAppId) iconBtn.dataset["selected"] = "true";
      desktopIcons.append(iconBtn);
    }
  }
  rebuildDesktopIcons();

  // naslo-s5747:按下桌面空白处(或任何非图标表面——窗口、dock、顶栏)
  // 清空图标选中,macOS 的手势词汇。launcher/dock/search 自身的处理器
  // 不受影响:这里只丢弃选中态。监听挂在 root 上,随 root.remove() 一并
  // 消亡,无需显式卸载。
  root.addEventListener("mousedown", (event: MouseEvent) => {
    if (event.target instanceof Element && event.target.closest(".desktop-icon") !== null) return;
    clearIconSelection();
  });

  const windowLayer = el("main", { class: "desktop-windows", "data-testid": "window-layer" });
  const dock = el("nav", {
    class: "dock",
    "data-testid": "dock",
    "data-i18n-aria": "taskbar.label",
  });

  // Dock launcher trigger (same semantics as the old top-bar button; the
  // App Center mosaic reads as the app-grid entry — original artwork).
  const launcherButton = el("button", {
    type: "button",
    class: "dock-launcher",
    "data-testid": "launcher-button",
    "data-i18n-aria": "launcher.button",
  });
  launcherButton.id = "naslo-launcher-trigger";
  launcherButton.append(appIcon("appcenter"));
  const dockDivider = el("div", { class: "dock-divider", "aria-hidden": "true" });
  dock.append(launcherButton, dockDivider);

  // The desktop icon grid sits UNDER the windows: a positioned sibling
  // painted before the window layer (window elements carry z-index and
  // always rise above it).
  root.append(topBar, launcherMenu, desktopIcons, windowLayer, dock);
  container.append(root);

  // Global surface entries (minimal hooks — the components own all
  // behavior and cleanup): task center (naslo-v7e) + notification
  // center (naslo-2mq) buttons live on the top bar's right side; their
  // panels mount into the positioned desktop root.
  const taskCenter = mountTaskCenter(topBar, root);
  const notificationCenter = mountNotificationCenter(topBar, root);
  // The account menu joins the same task bar (naslo-zy54): the logout
  // entry that ends this session through the backend's own face.
  const userMenu = mountUserMenu(topBar, root);
  // The transfer panel's toggle entry mounts into this task bar too
  // (naslo-ipv9). The SHELL mounts it here (naslo-kd0t): wm persistence
  // only re-opens the apps that were open at F5, so a session restored
  // without a Files window would otherwise never render the panel — the
  // rehydrated UNCERTAIN upload rows (transferStore rehydrates at module
  // load) would stay invisible and unadjudicable for the whole session.
  // Idempotent: a later Files window render's own call is a no-op.
  setTransferPanelHost(topBar);
  ensureTransferPanelMounted();
  // Manager status chip + load trigger (naslo-rpjx): the chip renders
  // ONLY the failure phases (manager installed but unreachable / chunk
  // load failed) — an admin-facing fact, never a content-face element.
  const managerStatus: ManagerStatusHandle = mountManagerStatus(topBar);
  void ensureManagerUI();

  // Menu-bar clock (naslo-g30og): the macOS status-cluster convention —
  // the time is ambient information; reading it must not cost a Dashboard
  // round-trip. Locale-aware format, 30s tick, rebuilt on locale switch.
  const clock = el("time", { class: "topbar-clock", "data-testid": "topbar-clock" });
  let clockFormatter: Intl.DateTimeFormat | null = null;
  let clockTimer: ReturnType<typeof setInterval> | null = null;
  function tickClock(): void {
    if (clockFormatter === null) return;
    clock.textContent = clockFormatter.format(new Date());
    clock.setAttribute("datetime", new Date().toISOString());
  }
  function rebuildClockFormatter(): void {
    const localeTag = languageStore.getState().locale === "zh" ? "zh-CN" : "en-US";
    clockFormatter = new Intl.DateTimeFormat(localeTag, {
      month: "short",
      day: "numeric",
      hour: "2-digit",
      minute: "2-digit",
      hour12: false,
    });
    tickClock();
  }
  rebuildClockFormatter();
  clockTimer = setInterval(tickClock, 30_000);
  topBar.append(clock);

  // Dashboard auto-open (qna/07 §A1, architecture.md §11.1): a fresh login
  // lands on a clean desktop with one Dashboard window open by default. A
  // returning session is judged by the wm persistence key, not by the open
  // set: F5 restores whatever was recorded — an empty recorded list means
  // the user closed everything, and that choice outranks the default.
  // Dashboard stays a closable singleton; a restored or user-opened
  // Dashboard is never duplicated (singleton policy in the store).
  let returningSession = false;
  try {
    returningSession = (localStorage.getItem(OPEN_APPS_STORAGE_KEY) ?? "") !== "";
  } catch {
    returningSession = false; // no storage = clean desktop, same as persistence
  }
  if (!returningSession && windowManager.getState().windows.length === 0) {
    windowManager.getState().open("dashboard");
  }

  const windowEls = new Map<string, WindowElements>();
  let launcherOpen = false;
  // Dock 次级窗口实例菜单（naslo-20g0, §11.1「次级入口列出该 App 的窗口
  // 实例」）：同一时刻至多展开一个 App 的实例列表；dock 每次 store 回声
  // 都整体重建，展开态由这个变量跨渲染持有、由 renderDock 投影。
  let windowMenuAppId: string | null = null;

  function setLauncherOpen(open: boolean): void {
    launcherOpen = open;
    launcherMenu.hidden = !open;
    // The machine carries the same truth (its interact-outside/Escape
    // bookkeeping and the trigger's aria state follow on the next tick).
    launcherApi.setOpen(open);
  }

  // --- launcher popover machine (naslo-3zgw) -----------------------------
  // The button's expanded-state aria is machine-generated (spreadProps); the
  // machine also owns Escape and outside-interaction dismissal. Hidden
  // stays written synchronously here so programmatic closes (opening an
  // app from the menu or search) take effect without a tick.
  const launcherMachine = new VanillaMachine(popover.machine, {
    id: "naslo-launcher",
    ids: { trigger: "naslo-launcher-trigger", content: "naslo-launcher-content" },
  });
  let launcherApi: ReturnType<typeof popover.connect>;
  const applyLauncher = (): void => {
    launcherApi = popover.connect(launcherMachine.service, normalizeProps);
    spreadProps(launcherButton, launcherApi.getTriggerProps());
    spreadProps(launcherMenu, launcherApi.getContentProps());
  };
  applyLauncher();
  launcherMachine.start();
  launcherMachine.subscribe(() => {
    applyLauncher();
    if (launcherApi.open !== launcherOpen) {
      launcherOpen = launcherApi.open;
      launcherMenu.hidden = !launcherOpen;
    }
  });

  function attachDrag(handle: HTMLElement, windowId: string, mode: "move" | "resize"): void {
    handle.addEventListener("mousedown", (event: MouseEvent) => {
      // The compact viewport uses a fitted window so titlebar controls stay
      // reachable; moving/resizing that fitted frame would be misleading.
      if (window.innerWidth <= 840) return;
      // Drag starts on the chrome, never on the window control buttons.
      if (mode === "move" && event.target instanceof HTMLElement && event.target.closest("button") !== null) {
        return;
      }
      const current = windowManager.getState().windows.find((w) => w.id === windowId);
      if (current === undefined) return;
      const origin = { ...current.geometry };
      const startX = event.clientX;
      const startY = event.clientY;
      const onMove = (ev: MouseEvent): void => {
        const actions = windowManager.getState();
        const dx = ev.clientX - startX;
        const dy = ev.clientY - startY;
        if (mode === "move") actions.move(windowId, origin.x + dx, origin.y + dy);
        else actions.resize(windowId, origin.w + dx, origin.h + dy);
      };
      const onUp = (): void => {
        document.removeEventListener("mousemove", onMove);
        document.removeEventListener("mouseup", onUp);
      };
      document.addEventListener("mousemove", onMove);
      document.addEventListener("mouseup", onUp);
    });
  }

  function createWindowEl(record: WindowRecord): WindowElements {
    const descriptor = getApp(record.appId);
    const winEl = el("article", { class: "window", "data-testid": `window-${record.id}` });
    winEl.dataset["appId"] = record.appId;

    const titlebar = el("header", { class: "window-titlebar" });
    const title = el("span", { class: "window-title", "data-testid": `window-title-${record.id}` });
    if (descriptor !== undefined) title.setAttribute("data-i18n", descriptor.titleKey);
    // Traffic-light dots. Form comes from the naslo-62rx design board
    // (three round dots at the titlebar's LEFT edge), with the title
    // centered. Semantics follow TRUE macOS (2026-10-10 user ruling,
    // naslo-7vsj): leftmost red = close / middle yellow = minimize /
    // rightmost green = maximize — the macOS-trained slots, so muscle
    // memory cannot misfire onto the wrong dot; the visual form is
    // unchanged. (fnOS, the product reference, has no colored lights
    // at all.) Dot styling lives entirely in CSS (.traffic-light-*);
    // the glyphs stay for the hover-reveal affordance.
    const minimize = el("button", {
      type: "button",
      class: "window-control traffic-light traffic-min",
      "data-testid": `window-minimize-${record.id}`,
      "data-i18n-aria": "window.minimize",
    });
    const maximize = el("button", {
      type: "button",
      class: "window-control traffic-light traffic-max",
      "data-testid": `window-maximize-${record.id}`,
      "data-i18n-aria": "window.maximize",
    });
    const closeBtn = el("button", {
      type: "button",
      class: "window-control traffic-light traffic-close",
      "data-testid": `window-close-${record.id}`,
      "data-i18n-aria": "window.close",
    });
    minimize.append(functionalIcon("minimize", { size: 14 }));
    maximize.append(functionalIcon("maximize", { size: 14 }));
    closeBtn.append(functionalIcon("close", { size: 14 }));
    minimize.addEventListener("click", () => windowManager.getState().minimize(record.id));
    // The maximize toggle (button click AND the titlebar dblclick below
    // share this one branch so both stay the same semantics, naslo-9o28c).
    const toggleMaximize = (): void => {
      const actions = windowManager.getState();
      const w = actions.windows.find((x) => x.id === record.id);
      if (w?.status === "maximized") actions.unmaximize(record.id);
      else actions.maximize(record.id);
    };
    maximize.addEventListener("click", toggleMaximize);
    closeBtn.addEventListener("click", () => windowManager.getState().close(record.id));
    // naslo-9o28c (双击标题栏最大化): a dblclick on the titlebar's blank
    // area toggles maximize/unmaximize — the macOS-trained shortcut, same
    // branch as the maximize button. Presses on a control never count
    // (closest("button"), the drag handler's same exclusion), and the
    // compact fitted layout (≤840px) ignores it exactly like drag/resize:
    // that frame is always full-size, so toggling the model would be
    // misleading. dblclick fires after two full click cycles, so it does
    // not race the drag gesture (a real drag moves the pointer between
    // the clicks and never yields a second click on the same spot).
    titlebar.addEventListener("dblclick", (event: MouseEvent) => {
      if (window.innerWidth <= 840) return;
      if (event.target instanceof HTMLElement && event.target.closest("button") !== null) return;
      toggleMaximize();
    });
    // macOS slot order: close leftmost, minimize middle, maximize right.
    titlebar.append(closeBtn, minimize, maximize, title);

    const body = el("div", { class: "window-body", "data-testid": `window-body-${record.id}` });
    body.append(descriptor !== undefined ? descriptor.component(record) : el("p", {}, record.appId));

    const resizeHandle = el("div", {
      class: "window-resize",
      "data-testid": `window-resize-${record.id}`,
      "aria-hidden": "true",
    });

    winEl.append(titlebar, body, resizeHandle);
    attachDrag(titlebar, record.id, "move");
    attachDrag(resizeHandle, record.id, "resize");
    // Click-to-focus/raise (naslo-20g0, §11.1 focus + z-order): ANY press
    // inside the window — titlebar drag start, blank body, controls —
    // focuses it first; the store raises z with the focus (and again on
    // the move/resize the drag then issues). A fully covered window is
    // reachable again without minimizing what covers it. The window
    // control buttons keep their click actions; focus lands on the press
    // before them, exactly the macOS-trained order.
    winEl.addEventListener("mousedown", () => {
      windowManager.getState().focus(record.id);
    });
    return { root: winEl, title, minimize, maximize, close: closeBtn };
  }

  /** Fit-to-layer projection clamp (naslo-fccl): default open sizes may
   * exceed the working area on small viewports (e.g. a 680-tall settings
   * window on a 720p screen). A window painting past .desktop-windows'
   * overflow:clip is not just visually cut — clipped regions are skipped
   * by hit testing, so buttons there answer clicks with the desktop
   * behind them. The numeric model keeps the recorded geometry (move/
   * resize math and F5 restore stay model-owned); the DOM projects the
   * fitted size, the same division of labor as the maximized fill rule
   * (base.css [data-status="maximized"]) and the ≤840px fitted rule.
   * jsdom lays out nothing (zero box) — project verbatim there.
   *
   * naslo-8jlw: the fitted SIZE alone did not bound the ORIGIN — the
   * model clamps x/y against the logical DESKTOP_AREA (1920×1080), so on
   * a smaller layer a right/down drag painted the whole window past the
   * layer's edge, where overflow:clip swallows it and dock summon (focus
   * only) cannot bring it back. The projection keeps the reachability
   * floor: at least a MIN-sized window (the full titlebar) stays inside
   * the live layer. Same division of labor as the size fit above — the
   * model keeps its recorded geometry; the DOM projects the fitted one.
   *
   * Extracted (naslo-vb3e): the geometry light path shares this exact
   * math with the full render — one seam, no drift between the paths. */
  function projectGeometry(w: WindowRecord, layerBox: DOMRect): { x: number; y: number; w: number; h: number } {
    const fitted = layerBox.width > 0 && layerBox.height > 0;
    const maxW = layerBox.width - w.geometry.x;
    const maxH = layerBox.height - w.geometry.y;
    const fitW = fitted ? Math.max(Math.min(w.geometry.w, maxW), MIN_SIZE.w) : w.geometry.w;
    const fitH = fitted ? Math.max(Math.min(w.geometry.h, maxH), MIN_SIZE.h) : w.geometry.h;
    const maxLeft = Math.max(0, layerBox.width - MIN_SIZE.w);
    const maxTop = Math.max(0, layerBox.height - MIN_SIZE.h);
    const fitX = fitted ? Math.min(Math.max(w.geometry.x, 0), maxLeft) : w.geometry.x;
    const fitY = fitted ? Math.min(Math.max(w.geometry.y, 0), maxTop) : w.geometry.y;
    return { x: fitX, y: fitY, w: fitW, h: fitH };
  }

  /** The style writes a geometry echo touches — position, size, stacking —
   * and nothing else (naslo-vb3e light path). */
  function syncWindowGeometry(entry: WindowElements, w: WindowRecord, layerBox: DOMRect): void {
    const fit = projectGeometry(w, layerBox);
    entry.root.style.left = `${String(fit.x)}px`;
    entry.root.style.top = `${String(fit.y)}px`;
    entry.root.style.width = `${String(fit.w)}px`;
    entry.root.style.height = `${String(fit.h)}px`;
    entry.root.style.zIndex = String(w.z);
  }

  function syncWindowEl(entry: WindowElements, w: WindowRecord, focused: boolean, layerBox: DOMRect): void {
    syncWindowGeometry(entry, w, layerBox);
    entry.root.dataset["status"] = w.status;
    entry.root.dataset["resourceKey"] = w.resourceKey;
    entry.root.setAttribute("data-focused", String(focused));
    entry.root.hidden = w.status === "minimized";

    const locale = languageStore.getState().locale;
    const descriptor = getApp(w.appId);
    if (descriptor !== undefined) {
      entry.title.textContent = translate(locale, descriptor.titleKey);
    }
    entry.maximize.setAttribute("data-i18n-aria", w.status === "maximized" ? "window.unmaximize" : "window.maximize");
    // 图标只在状态实际变化时替换:sync 在每次 store 回声都跑（20g0 起
    // 窗口内任意 mousedown→focus 就是一次回声），无条件 replaceChildren
    // 会在按下与抬起之间换掉图标节点——真实浏览器据此丢掉整个 click
    // （739g e2e 实证:最大化点击落在 down/up 之间被同步吞掉）。
    const wantIcon = w.status === "maximized" ? "restore" : "maximize";
    if (entry.maximize.dataset["icon"] !== wantIcon) {
      setControlIcon(entry.maximize, wantIcon);
      entry.maximize.dataset["icon"] = wantIcon;
    }
    // Fill the remaining aria-label slots from the catalog (53j.1 binding).
    applyI18n(entry.root, locale);
  }

  /** One window-control glyph swap (maximize ⇄ restore); icons carry no
   * text — the aria-label from the catalog is the accessible name. */
  function setControlIcon(button: HTMLElement, name: FunctionalIconName): void {
    button.replaceChildren(functionalIcon(name, { size: 14 }));
  }

  /** Dock 常驻入口（spec §2 Pinned Apps；用户自定义固定不是本批面）。 */
  const PINNED_APP_IDS: readonly string[] = ["files", "settings"];

  /** 一个窗口实例的召唤语义（naslo-20g0 次级入口的选中动作，与 Dock 主
   * 点击同源）：最小化 → 恢复聚焦，否则聚焦抬顶。 */
  function summonWindow(windowId: string): void {
    const actions = windowManager.getState();
    const w = actions.windows.find((x) => x.id === windowId);
    if (w === undefined) return;
    if (w.status === "minimized") actions.restore(windowId);
    else actions.focus(windowId);
  }

  /** Dock 的一个 app 入口语义（原 Taskbar 业务语义不变，qna/07 §C）：
   * 运行中 → 主点击恢复/聚焦该 app 最近窗口；未运行 → 打开。
   * 多窗口形态的次级入口（实例列表）见 renderDock/dock-window-menu。 */
  function summonApp(appId: string): void {
    const actions = windowManager.getState();
    const windows = actions.windows
      .filter((w) => w.appId === appId)
      .sort((a, b) => a.z - b.z);
    if (windows.length === 0) {
      actions.open(appId);
      return;
    }
    const mostRecent = windows[windows.length - 1];
    if (mostRecent === undefined) return;
    summonWindow(mostRecent.id);
  }

  /** 次级窗口实例菜单的一个条目（naslo-20g0, §11.1）。带 resourceKey 的
   * 窗口以 key 原文区分（产品数据，verbatim）；匿名实例按展示序编号。
   * 条目是真实 button（Tab 可达，Enter/Space 激活），选中即召唤。 */
  function buildWindowMenu(appId: string, title: string, windows: readonly WindowRecord[]): HTMLElement {
    const menu = el("div", {
      class: "dock-window-menu",
      "data-testid": `dock-window-menu-${appId}`,
      "aria-label": title,
    });
    // 展示序：z 顶在先（与主点击"最近窗口"的方向一致）。
    const ordered = [...windows].sort((a, b) => b.z - a.z);
    ordered.forEach((w, index) => {
      const label = w.resourceKey !== "" ? w.resourceKey : `${title} ${String(index + 1)}`;
      const entry = el("button", {
        type: "button",
        class: "dock-window-entry",
        "data-testid": `dock-window-entry-${appId}-${w.id}`,
      }, label);
      entry.dataset["windowId"] = w.id;
      entry.dataset["minimized"] = String(w.status === "minimized");
      entry.addEventListener("click", () => {
        windowMenuAppId = null;
        summonWindow(w.id); // store 回声重渲染 dock，菜单随展开态收起
      });
      menu.append(entry);
    });
    return menu;
  }

  function renderDock(sorted: readonly WindowRecord[], focusedId: string | null): void {
    const locale = languageStore.getState().locale;
    // Group running windows by app (spec §2: 同一 App 多窗口按 App 分组);
    // insertion order follows the z-sorted window list (first appearance).
    const byApp = new Map<string, WindowRecord[]>();
    for (const w of sorted) {
      const list = byApp.get(w.appId);
      if (list === undefined) byApp.set(w.appId, [w]);
      else list.push(w);
    }
    const pinned = PINNED_APP_IDS.filter((id) => getApp(id) !== undefined);
    const extra = [...byApp.keys()].filter((id) => !pinned.includes(id));
    for (const appId of [...pinned, ...extra]) {
      const descriptor = getApp(appId);
      const title = descriptor !== undefined ? translate(locale, descriptor.titleKey) : appId;
      const windows = byApp.get(appId) ?? [];
      const running = windows.length > 0;
      const focused = running && windows.some((w) => w.id === focusedId);
      const item = el("button", {
        type: "button",
        class: "dock-item",
        "data-testid": `dock-item-${appId}`,
        "aria-label": title,
        "aria-pressed": String(focused),
      });
      item.dataset["appId"] = appId;
      item.dataset["running"] = String(running);
      item.dataset["focusedApp"] = String(focused);
      item.dataset["allMinimized"] = String(running && windows.every((w) => w.status === "minimized"));
      item.append(appIcon(appId));
      item.addEventListener("click", () => summonApp(appId));
      // 多窗口形态的次级入口（naslo-20g0, §11.1「次级入口列出该 App 的
      // 窗口实例」）：≥2 个实例时，入口旁出现独立的展开钮 + 实例列表，
      // 主点击语义不变。单例/单窗口 App 永远到不了这个形态。
      if (windows.length < 2) {
        dock.append(item);
        continue;
      }
      const trigger = el("button", {
        type: "button",
        class: "dock-windows",
        "data-testid": `dock-windows-${appId}`,
        "aria-label": `${title} — ${translate(locale, "dock.windows.aria")}`,
        "aria-expanded": String(windowMenuAppId === appId),
        "aria-haspopup": "true",
      });
      trigger.append(functionalIcon("layers", { size: 14 }));
      trigger.addEventListener("click", () => {
        windowMenuAppId = windowMenuAppId === appId ? null : appId;
        syncDock(); // 无 store 变化，展开态自渲染
      });
      const group = el("div", { class: "dock-app-group" });
      group.append(item, trigger);
      if (windowMenuAppId === appId) group.append(buildWindowMenu(appId, title, windows));
      dock.append(group);
    }
  }

  function resetDock(): void {
    dock.replaceChildren(launcherButton, dockDivider);
  }

  /** 收起实例菜单的窄投影（naslo-xgg4）：只摘掉菜单节点并把展开钮的
   * aria-expanded 翻回 false，不整体重建 dock。菜单展开时按下 dock 其他
   * 入口，mousedown 收起若走 syncDock() 全量重建，按下的目标按钮被
   * replaceChildren 换成新节点、原节点脱离 DOM——浏览器 click 派发要求
   * 按下与抬起命中同一节点链（739g 最大化图标同机制），click 落不到
   * 新节点上，第一次点击只收起菜单。菜单是 position:absolute（不占
   * dock 行内布局），摘除不移动任何入口：原节点原地存活，同一次按下
   * 的 click 照常落在它上——一次点击既收菜单又打开目标。 */
  function collapseWindowMenu(): void {
    if (windowMenuAppId === null) return;
    const appId = windowMenuAppId;
    windowMenuAppId = null;
    dock.querySelector(`[data-testid="dock-window-menu-${appId}"]`)?.remove();
    dock
      .querySelector(`[data-testid="dock-windows-${appId}"]`)
      ?.setAttribute("aria-expanded", "false");
  }

  /** Dock 重投影（naslo-20g0）：render() 的 store 回声与展开态切换共用
   * 同一条路径，避免两处各自拼装 dock 状态。 */
  function syncDock(): void {
    const state = windowManager.getState();
    const sorted = [...state.windows].sort((a, b) => a.z - b.z);
    resetDock();
    renderDock(sorted, state.focusedWindowId);
  }

  /* --- global search: both §11.1 legs through one menu (naslo-rvj) ------- */
  // Leg 1 (local, synchronous): apps + registered resources. The Shared
  // Folder resources live in search/sharedFolderSearch.ts and are synced at
  // mount (see the mount block at the bottom) — the first production
  // callers of the 53j.2 registerResource mechanism.
  // Leg 2 (indexed files, asynchronous): one /api/v1/search/query in flight
  // per input, guarded by a sequence number — a stale answer never replaces
  // a newer menu state (filesApp loadSeq discipline). The menu renders the
  // leg's honest counts (denied / limited / unmapped) and renders a refusal
  // in place verbatim — never a fabricated "no results".
  let indexedSeq = 0;
  let indexedAbort: AbortController | null = null;
  let indexedMenu: {
    query: string;
    outcome: IndexedFileSearchOutcome | null;
    refused: { code: string; message: string } | null;
  } | null = null;
  // naslo-9o28c (搜索下拉收尾): Escape/outside-click dismissed the menu
  // UNTIL the next input — without this latch, any async indexed answer or
  // folder re-sync re-running renderSearchResults would pop the menu back
  // open right after the user dismissed it. The next input event clears
  // it (typing re-opens, the spotlight vocabulary).
  let searchDismissed = false;
  // naslo-g30og (Spotlight 键盘契约): the active row for ArrowUp/Down/Enter.
  // Index over the RESULT buttons (sections/supplements render no button);
  // typing resets to the first row, Enter opens the active one.
  let searchActive = 0;

  function applySearchActive(): void {
    const buttons = [...searchResults.querySelectorAll<HTMLButtonElement>("button")];
    if (buttons.length === 0) return;
    if (searchActive >= buttons.length) searchActive = 0;
    for (const [i, btn] of buttons.entries()) {
      const on = i === searchActive;
      btn.classList.toggle("global-search-active", on);
      btn.setAttribute("aria-selected", on ? "true" : "false");
    }
    // jsdom has no scrollIntoView; browsers do — guard rather than stub.
    buttons[searchActive]?.scrollIntoView?.({ block: "nearest" });
  }

  /** Catalog line with the {n} slot filled by the SERVER's count (login's
   * {seconds} precedent: the value is never client-guessed). */
  function catalogCountLine(key: CatalogKey, n: number): string {
    return translate(currentLocale(), key).replace("{n}", String(n));
  }

  function currentLocale(): "en" | "zh" {
    return languageStore.getState().locale;
  }

  function renderSearchResults(query: string): void {
    const loc = currentLocale();
    const items: HTMLElement[] = [];
    for (const r of searchGlobal(query, loc)) {
      const li = el("li", { class: "global-search-item" });
      const openLabel = translate(loc, "search.open");
      const button = el("button", {
        type: "button",
        class: "global-search-open",
        "data-testid": r.kind === "app" ? `search-result-app-${r.appId}` : `search-result-resource-${r.resourceKey}`,
        "data-app-id": r.appId,
      });
      button.dataset["kind"] = r.kind;
      button.dataset["resourceKey"] = r.resourceKey ?? "";
      button.textContent = r.kind === "app" ? r.label : `${r.label} — ${openLabel}`;
      // Global search semantics: a result ONLY opens its target window.
      button.addEventListener("click", () => {
        const actions = windowManager.getState();
        if (r.kind === "app") actions.open(r.appId);
        else actions.open(r.appId, { resourceKey: r.resourceKey ?? "" });
        setLauncherOpen(false);
      });
      li.append(button);
      items.push(li);
    }

    // Indexed-file leg: rendered ONLY while it still answers the input's
    // current query (the seq guard drops stale answers before they land in
    // indexedMenu — this query check additionally pins the menu state to
    // the box contents).
    const trimmed = query.trim();
    const indexed = indexedMenu !== null && indexedMenu.query === trimmed ? indexedMenu : null;
    if (indexed !== null) {
      if (indexed.refused !== null) {
        // The server's answer, verbatim, in place (UIP): the indexed leg
        // refusing is evidence, not silence.
        const li = el("li", { class: "global-search-item global-search-indexed-refusal" });
        li.append(el("span", {
          class: "global-search-refusal",
          "data-testid": "global-search-indexed-refusal",
          role: "alert",
        }, formatRefusal(indexed.refused.code, indexed.refused.message)));
        items.push(li);
      }
      if (indexed.outcome !== null) {
        if (indexed.outcome.results.length > 0) {
          // The honest SOURCE label: these hits come from the content index
          // (an async derived surface — they may lag the files).
          const section = el("li", { class: "global-search-section", "aria-hidden": "true" });
          section.append(el("span", {
            class: "global-search-section-label",
            "data-testid": "global-search-indexed-header",
            "data-i18n": "search.indexed.section",
          }, translate(loc, "search.indexed.section")));
          items.push(section);
        }
        for (const r of indexed.outcome.results) {
          const li = el("li", { class: "global-search-item" });
          const button = el("button", {
            type: "button",
            class: "global-search-open global-search-indexed",
            "data-testid": `search-result-indexed-${r.id}`,
            "data-app-id": r.appId,
            title: r.snippet,
          });
          button.dataset["kind"] = "indexed";
          button.dataset["resourceKey"] = r.resourceKey;
          button.append(
            el("span", { class: "global-search-indexed-name" }, r.label),
            el("span", { class: "global-search-indexed-snippet" }, r.snippet),
          );
          button.addEventListener("click", () => {
            const actions = windowManager.getState();
            actions.open(r.appId, { resourceKey: r.resourceKey });
            setLauncherOpen(false);
          });
          li.append(button);
          items.push(li);
        }
        // The server's own counts, verbatim — each surfaced only when it
        // carries a fact (a zero count renders nothing, not a congratulation).
        const supplement = (testid: string, text: string, i18nKey?: string): void => {
          const li = el("li", { class: "global-search-supplement" });
          const span = el("span", { class: "global-search-supplement-line", "data-testid": testid }, text);
          if (i18nKey !== undefined) span.setAttribute("data-i18n", i18nKey);
          li.append(span);
          items.push(li);
        };
        if (indexed.outcome.deniedCount > 0) {
          supplement(
            "global-search-indexed-denied",
            catalogCountLine("search.indexed.denied", indexed.outcome.deniedCount),
          );
        }
        if (indexed.outcome.unmappedCount > 0) {
          supplement(
            "global-search-indexed-unmapped",
            catalogCountLine("search.indexed.unmapped", indexed.outcome.unmappedCount),
          );
        }
        if (indexed.outcome.limited) {
          supplement("global-search-indexed-limited", translate(loc, "search.indexed.limited"), "search.indexed.limited");
        }
      }
    }
    // naslo-g30og (显式空态): when both legs settled with NOTHING for a
    // non-empty query, the menu states "no results" instead of vanishing —
    // silence is indistinguishable from "search is broken". While the
    // indexed leg is still in flight the menu stays hidden (no premature
    // "no results" that the answer would immediately overwrite).
    const indexedSettledEmpty = indexed !== null && indexed.refused === null
      && indexed.outcome !== null && indexed.outcome.results.length === 0;
    if (trimmed !== "" && items.length === 0 && indexedSettledEmpty && !searchDismissed) {
      const li = el("li", { class: "global-search-item global-search-no-results" });
      li.append(el("span", {
        class: "global-search-no-results-line",
        "data-testid": "global-search-no-results",
        "data-i18n": "search.noResults",
      }, translate(loc, "search.noResults")));
      items.push(li);
    }
    searchResults.replaceChildren(...items);
    searchResults.hidden = trimmed === "" || searchDismissed
      || (items.length === 0);
    applySearchActive();
  }

  /** Fires the indexed-file leg for one input value. An empty query clears
   * the leg state locally (no network call); anything else races exactly
   * one query — the newest input wins, earlier answers are dropped by the
   * sequence guard and their requests aborted. */
  function runIndexedSearch(raw: string): void {
    const query = raw.trim();
    indexedSeq += 1;
    indexedAbort?.abort();
    indexedAbort = null;
    if (query === "") {
      indexedMenu = null;
      return;
    }
    const seq = indexedSeq;
    const ac = new AbortController();
    indexedAbort = ac;
    void (async () => {
      try {
        const outcome = await searchIndexedFiles(query, {
          folders: activeFolderSnapshot(),
          signal: ac.signal,
        });
        if (seq !== indexedSeq) return;
        indexedMenu = { query, outcome, refused: null };
      } catch (err: unknown) {
        if (seq !== indexedSeq) return;
        if (err instanceof DOMException && err.name === "AbortError") return;
        // Honest refusal line — the server's answer verbatim (UIP); a
        // transport failure reports as the client-side INTERNAL convention
        // (formatRefusal's documented shape).
        indexedMenu = {
          query,
          outcome: null,
          refused: { code: fileErrorCode(err), message: fileErrorMessage(err) },
        };
      }
      renderSearchResults(searchInput.value);
    })();
  }

  /* --- geometry-echo light path (naslo-vb3e) ------------------------------
   * Every mousemove of a drag/resize is a wm store echo; the full render
   * costs O(all window DOM) per echo (dock wholesale rebuild + a layer
   * rect read + applyI18n walks per window). Geometry-ONLY echoes — same
   * windows, same statuses, same focus, same z-derived app order — project
   * through syncWindowGeometry alone, coalesced to one rAF per frame with
   * the newest state winning. Structural echoes keep the full render. */
  let pendingGeometryEcho: WindowManagerState | null = null;
  let geometryEchoRaf: number | null = null;

  function cancelPendingGeometryEcho(): void {
    pendingGeometryEcho = null;
    if (geometryEchoRaf !== null) {
      if (typeof cancelAnimationFrame === "function") cancelAnimationFrame(geometryEchoRaf);
      geometryEchoRaf = null;
    }
  }

  function applyGeometryEcho(): void {
    geometryEchoRaf = null;
    const state = pendingGeometryEcho;
    pendingGeometryEcho = null;
    if (state === null) return;
    // One rect read per FRAME, ahead of the writes — not one per window
    // per mousemove (the old read-after-write thrash).
    const layerBox = windowLayer.getBoundingClientRect();
    for (const w of state.windows) {
      const entry = windowEls.get(w.id);
      if (entry === undefined) {
        // Structural drift the classifier could not see — the honest
        // fallback is the full render, never a silently stale window.
        render();
        return;
      }
      syncWindowGeometry(entry, w, layerBox);
    }
  }

  function scheduleGeometryEcho(state: WindowManagerState): void {
    pendingGeometryEcho = state; // newest wins; the frame applies it
    if (geometryEchoRaf !== null) return;
    if (typeof requestAnimationFrame !== "function") {
      applyGeometryEcho(); // no frame scheduler in this host: apply now
      return;
    }
    geometryEchoRaf = requestAnimationFrame(applyGeometryEcho);
  }

  /** True when the two states differ ONLY in window geometry (positions,
   * sizes, raw z values): membership, status, focus and the z-DERIVED app
   * order are all unchanged — nothing the dock or the window chrome
   * renders can move, so the light path suffices. */
  function isGeometryOnlyEcho(prev: WindowManagerState, state: WindowManagerState): boolean {
    // The instance menu numbers/orders windows by live z (topmost first):
    // while it is open, z changes are visible — keep the full render.
    if (windowMenuAppId !== null) return false;
    if (state.focusedWindowId !== prev.focusedWindowId) return false;
    if (state.windows.length !== prev.windows.length) return false;
    for (let i = 0; i < state.windows.length; i += 1) {
      const a = prev.windows[i];
      const b = state.windows[i];
      if (a === undefined || b === undefined || a.id !== b.id || a.status !== b.status) return false;
    }
    return zAppSequence(prev.windows) === zAppSequence(state.windows);
  }

  /** The app sequence in z order — the only z fact the dock projects
   * (grouping by first appearance in z-sorted order). Raw z bumps that
   * preserve the order (every move of an already-topmost window) rebuild
   * nothing. */
  function zAppSequence(windows: readonly WindowRecord[]): string {
    return [...windows]
      .sort((a, b) => a.z - b.z)
      .map((w) => w.appId)
      .join(",");
  }

  function render(): void {
    // A full render supersedes any pending geometry frame — its projection
    // already includes the newest state.
    cancelPendingGeometryEcho();
    const state = windowManager.getState();
    const sorted = [...state.windows].sort((a, b) => a.z - b.z);
    const layerBox = windowLayer.getBoundingClientRect();
    const seen = new Set<string>();
    for (const w of sorted) {
      seen.add(w.id);
      let entry = windowEls.get(w.id);
      if (entry === undefined) {
        entry = createWindowEl(w);
        windowEls.set(w.id, entry);
        // First and only mount of this window node (see the stacking note
        // at the bottom of render(): no re-parenting on later echoes).
        windowLayer.append(entry.root);
      }
      syncWindowEl(entry, w, state.focusedWindowId === w.id, layerBox);
    }
    for (const [id, entry] of [...windowEls]) {
      if (!seen.has(id)) {
        entry.root.remove();
        windowEls.delete(id);
      }
    }
    // Stacking is owned by the inline z-index (syncWindowGeometry), NOT by
    // DOM order — so windows are appended ONCE at creation and never
    // re-parented. Re-appending a node (even to the same parent) detaches
    // and re-inserts it, which RESTARTS the window-in animation on every
    // store echo: every drag step / focus change visibly pulsed the
    // window (naslo-739g flake hunt: transform mid-animation measured on
    // a maximized window). Redundant re-append also raced the geometry
    // the e2e pins.
    syncDock();
  }

  // One input = both legs: the local index renders synchronously, the
  // indexed-file leg races one query (runIndexedSearch re-renders when its
  // answer lands). Typing also clears the Escape/outside dismissal (the
  // dropdown follows the box again).
  searchInput.addEventListener("input", () => {
    searchDismissed = false;
    searchActive = 0; // typing restarts the keyboard selection at the top
    renderSearchResults(searchInput.value);
    runIndexedSearch(searchInput.value);
  });

  // naslo-9o28c (搜索下拉收尾): Escape closes the open dropdown. A plain
  // input keydown rather than the shortcut registry — the menu is only
  // ever open while the search input holds focus, and the registry's
  // allowInInput opt-in is documented as the confirm dialog's Escape
  // alone (shortcuts.ts contract); keeping this local honors that.
  // naslo-g30og: ArrowUp/Down/Enter are the Spotlight keyboard contract —
  // same listener, same "menu follows the box" scope.
  searchInput.addEventListener("keydown", (event: KeyboardEvent) => {
    if (event.key === "Escape") {
      if (searchResults.hidden) return;
      searchDismissed = true;
      searchResults.hidden = true;
      return;
    }
    if (searchResults.hidden) return;
    const buttons = [...searchResults.querySelectorAll<HTMLButtonElement>("button")];
    if (buttons.length === 0) return;
    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      event.preventDefault();
      const delta = event.key === "ArrowDown" ? 1 : -1;
      searchActive = (searchActive + delta + buttons.length) % buttons.length;
      applySearchActive();
      return;
    }
    if (event.key === "Enter") {
      // Enter opens the active row (typing reset it to the first).
      event.preventDefault();
      buttons[Math.min(searchActive, buttons.length - 1)]?.click();
    }
  });

  // naslo-9o28c (搜索下拉收尾): a press outside the search box closes the
  // dropdown — the same gesture vocabulary as the dock instance menu's
  // outside-collapse. A press inside (typing, picking a result) keeps it.
  const onDocMouseDownForSearch = (event: MouseEvent): void => {
    if (searchResults.hidden) return;
    const target = event.target;
    if (target instanceof Node && searchBox.contains(target)) return;
    searchDismissed = true;
    searchResults.hidden = true;
  };
  document.addEventListener("mousedown", onDocMouseDownForSearch);

  // Shared Folder resources sync once per desktop mount (naslo-rvj): the
  // list is the folder index's snapshot and the registration source. A
  // refusal here is an honest absence — the index simply carries no folder
  // resources (filesApp capability-report precedent); the next mount
  // re-syncs. No retry loop, no fabricated entries.
  void syncSharedFolderResources().catch(() => {
    // No folder list → no folder resources; the evidence stays with the
    // console-free silent absence by design (a mount-time fetch failure is
    // not a user action to toast about).
  });

  /** One sharing-change re-sync (naslo-rc2 ②): re-read the authorized
   * folder list (events are refresh hints, never facts — the payload is
   * never merged) and re-render the search menu so the local leg's folder
   * entries follow the register immediately. A failed re-sync keeps the
   * last snapshot (the mount rules apply verbatim). */
  function refreshFolderRegister(): void {
    syncSharedFolderResources()
      .then(() => renderSearchResults(searchInput.value))
      .catch(() => {
        // Same silence as the mount-time sync: a background refresh failure
        // is not a user action to toast about; the snapshot simply stays.
      });
  }

  // The sharing change stream (naslo-rc2 ②): the backend publishes
  // sharing.folder.created/updated/deleted/hidden_changed on /api/v1/events;
  // every hint and every resync (stream cut → re-read state) lands in the
  // same authorized re-sync above. The mount-time snapshot stays as the
  // fallback for environments without EventSource (honest no-op there).
  const unsubscribeSharingChanges = subscribeSharingFolderChanges({
    onChange: () => refreshFolderRegister(),
    onResync: () => refreshFolderRegister(),
    // naslo-m4vd8:a fatal stream close (CLOSED, no browser retry) must not
    // freeze the folder register until a full page reload — one refresh
    // re-reads the authorized register (the fact source across reconnects).
    onStreamDead: () => refreshFolderRegister(),
  });

  // The one desktop-global shortcut of the small unified set (naslo-53j.5,
  // qna/06 §Q51): Ctrl+K / ⌘K focuses the global search — a second entry
  // to an existing interaction, never a new feature. Registered at global
  // layer; the unified registry's master switch governs it. The launcher
  // keeps its button entry (click) — no keyboard monopoly anywhere.
  // 键位速查(naslo-btdnk):「?」开合的全局速查弹层,内容从注册表渲染
  // (anti-drift:速查表展示的键恒为实际生效的键)。幂等安装,与壳同寿。
  installShortcutSheet();

  const unregisterSearchFocus = registerShortcut({
    id: "desktop.search.focus",
    bindings: [
      { key: "k", ctrl: true },
      { key: "k", meta: true },
    ],
    layer: SHORTCUT_LAYERS.global,
    handler: () => {
      searchInput.focus();
    },
  });

  // Window-management keys (naslo-g30og): ⌘W/Ctrl+W closes and ⌘M/Ctrl+M
  // minimizes the FOCUSED window — the desktop-OS muscle memory. No window
  // focused (or none open) = honest no-op. Input focus stands down at the
  // registry's own gate (native editor keys stay native).
  const unregisterWindowClose = registerShortcut({
    id: "desktop.window.close",
    bindings: [
      { key: "w", ctrl: true },
      { key: "w", meta: true },
    ],
    layer: SHORTCUT_LAYERS.global,
    handler: () => {
      const id = windowManager.getState().focusedWindowId;
      if (id !== null) windowManager.getState().close(id);
    },
  });
  const unregisterWindowMinimize = registerShortcut({
    id: "desktop.window.minimize",
    bindings: [
      { key: "m", ctrl: true },
      { key: "m", meta: true },
    ],
    layer: SHORTCUT_LAYERS.global,
    handler: () => {
      const id = windowManager.getState().focusedWindowId;
      if (id !== null) windowManager.getState().minimize(id);
    },
  });

  // 次级实例菜单的外点收起（naslo-20g0）：菜单开着时，按下菜单与其展开
  // 钮之外 anywhere（含 dock 上其他入口）即收起——与 launcher 的
  // interact-outside 同一手势词汇。jsdom 的 .click() 不发 mousedown，
  // DOM 测试的编程点击不受其干扰。收起走窄投影（collapseWindowMenu，
  // naslo-xgg4）：不能在这里整体重建 dock，否则按下的 dock 入口被换
  // 节点、同一次 click 被吞（真实浏览器路径，e2e 钉）。
  const onDocMouseDownForMenu = (event: MouseEvent): void => {
    if (windowMenuAppId === null) return;
    const target = event.target;
    if (target instanceof Node) {
      const menu = dock.querySelector('[data-testid^="dock-window-menu-"]');
      const trigger = dock.querySelector(`[data-testid="dock-windows-${windowMenuAppId}"]`);
      if ((menu !== null && menu.contains(target)) || (trigger !== null && trigger.contains(target))) {
        return;
      }
    }
    collapseWindowMenu();
  };
  document.addEventListener("mousedown", onDocMouseDownForMenu);

  // Escape 收起实例菜单（统一快捷键注册，overlay 层，仅展开时激活——
  // files 预览窗格的 Escape 同款纪律；后注册者同层优先，窗格优先收起）。
  const unregisterDockMenuEscape = registerShortcut({
    id: "desktop.dock.windowmenu.escape",
    bindings: [{ key: "Escape" }],
    layer: SHORTCUT_LAYERS.overlay,
    active: () => windowMenuAppId !== null,
    handler: () => {
      collapseWindowMenu();
    },
  });

  const unsubWm = windowManager.subscribe((state, prev) => {
    // Geometry-only echoes (drag/resize moves) take the rAF-coalesced
    // light path; everything structural keeps the full render
    // (naslo-vb3e).
    if (isGeometryOnlyEcho(prev, state)) scheduleGeometryEcho(state);
    else render();
  });
  const unsubLanguage = languageStore.subscribe(() => {
    render();
    renderSearchResults(searchInput.value);
    rebuildClockFormatter();
    applyI18n(root, languageStore.getState().locale);
  });
  // Theme changes re-render this surface's theme-dependent chrome (the
  // settings page precedent: every theme-consuming mount applies the
  // theme itself — applyTheme is idempotent) and, when the theme carries
  // a DIFFERENT icon pack, re-mount every baked icon instance (§J quick
  // swap; the dock rebuilds inside render()).
  let mountedIconPack = themeDescriptor(themeStore.getState().theme)?.iconPack;
  const unsubTheme = themeStore.subscribe((state) => {
    applyTheme(state.theme);
    const pack = themeDescriptor(state.theme)?.iconPack;
    if (pack === mountedIconPack) return;
    mountedIconPack = pack;
    rebuildDesktopIcons();
    rebuildLauncherItems();
    render();
  });
  // Manager registrations / capability changes (naslo-rpjx): the manager
  // lazy chunk registers its apps some time after mount (capability read
  // + dynamic import); the registry notification rebuilds the launcher
  // and the desktop icon grid exactly like an icon-pack switch.
  // Capability flips re-run the enumerations too (the registry's module
  // axis reads the store live).
  const unsubRegistry = subscribeRegistry(() => {
    rebuildLauncherItems();
    rebuildDesktopIcons();
    render();
  });
  const unsubCapabilities = capabilitiesStore.subscribe(() => {
    rebuildLauncherItems();
    rebuildDesktopIcons();
  });

  // Initial paint.
  applyI18n(root);
  render();
  renderSearchResults("");

  return {
    root,
    destroy: () => {
      cancelPendingGeometryEcho(); // no frame may fire on a dead page
      launcherMachine.stop();
      unregisterSearchFocus();
      unregisterWindowClose();
      unregisterWindowMinimize();
      if (clockTimer !== null) clearInterval(clockTimer);
      unregisterDockMenuEscape();
      document.removeEventListener("mousedown", onDocMouseDownForMenu);
      document.removeEventListener("mousedown", onDocMouseDownForSearch);
      windowMenuAppId = null;
      unsubWm();
      unsubLanguage();
      unsubTheme();
      unsubRegistry();
      unsubCapabilities();
      unsubWallpaper();
      unsubscribeSharingChanges();
      taskCenter.destroy();
      notificationCenter.destroy();
      userMenu.destroy();
      managerStatus.destroy();
      // naslo-lisk: the panel is global across WINDOWS, not across SHELLS —
      // same contract as the two centers above. setTransferPanelHost(null)
      // only re-points the host; without destroyTransferPanel() the panel's
      // transferStore/languageStore subscriptions and its Zag popover
      // machine stay live on detached DOM (self-healing only when a later
      // Files render re-mounts). Records survive in transferStore; the next
      // Files render re-mounts the panel fresh.
      destroyTransferPanel();
      // This task bar stops hosting the transfer entry (naslo-ipv9); a
      // later Files render re-mounts the panel into the then-registered
      // host (document.body until a shell registers again).
      setTransferPanelHost(null);
      // The indexed leg's in-flight query dies with the page; the folder
      // resources it registered leave the index with it (they re-register
      // on the next mount's sync).
      indexedSeq += 1;
      indexedAbort?.abort();
      // 401 循环清收 (naslo-y6lj ①): the shell dies but the wm store is a
      // module singleton — windows left open would be re-rendered by the
      // next mount as SECOND component instances while the first set's
      // subscriptions (SSE, locale/wm, the virtualizer's observers) stay
      // live on detached DOM, one extra set per 401 cycle. Close every
      // window through the store's own close semantics so each running
      // component runs its teardown (filesApp/photosApp watch the store;
      // transfers keep running — transferRunner is independent).
      for (const w of [...windowManager.getState().windows]) {
        windowManager.getState().close(w.id);
      }
      // The close cascade re-recorded the emptied list; clear the key so
      // the post-re-login mount is a NEW session (§11.1: 真正的新登录会话
      // 不恢复旧 Workspace — clean desktop + Dashboard default, not a
      // "returning session" that recorded an empty desktop).
      clearOpenAppsPersistence();
      // Same teardown, same posture (naslo-sw06): the persisted transfer
      // metadata ({fileName, path, rootId} of the session's uploads) is
      // content-shaped residue — clear it with the open-apps list so a
      // shared browser's NEXT login never rehydrates the previous
      // user's records. In-memory rows stay (transfers outlive the shell
      // by design; the panel is already destroyed above).
      clearTransferPersistence();
      // naslo-j90qe: teardown 前把 armed 的防抖偏好保存立即发出——否则
      // 最后一次 theme/locale/shortcuts 变更只活在本机 localStorage,
      // 下次从其它设备登录被服务端旧值覆盖。无 pending 时零请求。
      flushPrefs();
      resetSharedFolderResources();
      windowEls.clear();
      root.remove();
    },
  };
}
