/*
 * Desktop shell REAL-browser hit-testing and window geometry legs
 * (bd naslo-u0ja / naslo-739g / naslo-flpu).
 *
 * Why these live in e2e and not in the jsdom suite: jsdom does no layout
 * and no hit testing — elementFromPoint is unimplemented and .click()
 * dispatches straight at the target node, so pointer interception by a
 * stacking sibling and CSS geometry bugs are invisible there
 * (pages/desktop.test.ts clicks pass while the real desktop is dead).
 * All three bugs are exactly of that kind, so the regression pin is a
 * real hit test / bounding-box pin per leg. Evidence screenshots land in
 * test-results/ (gitignored) and are cited in the bd tickets.
 */
import { expect, test, type Locator, type Page } from "@playwright/test";

const SHOT_DIR = "test-results";

/** Established-session entry: storageState holds the e2e session cookie. */
async function openDesktop(page: Page): Promise<void> {
  await page.goto("/");
  await expect(page.getByTestId("desktop")).toBeVisible();
}

/** Launcher 直开一个 app 窗口,等 180ms window-in 开窗动画落定(fbsv
 * openApp 同款 rest 态契约:动画中段量盒/命中会漂移)。返回最新开出的
 * 窗口(repeated opens take .last():windows are appended, never
 * re-parented)。 */
async function openAppViaLauncher(page: Page, appId: string): Promise<Locator> {
  await page.getByTestId("launcher-button").click();
  await page.getByTestId(`launcher-app-${appId}`).click();
  const win = page.locator(`.window[data-app-id="${appId}"]`).last();
  await expect(win).toBeVisible();
  await expect
    .poll(async () => win.evaluate((el) => `${getComputedStyle(el).transform}/${getComputedStyle(el).opacity}`), {
      message: "window-in 开窗动画落定",
      timeout: 5_000,
    })
    .toBe("none/1");
  return win;
}

test("naslo-u0ja: double-clicking a desktop icon opens the app (window layer must not intercept)", async ({ page }) => {
  await openDesktop(page);
  // The default Dashboard window sits at x=80 (cascadeGeometry(0)); the
  // Settings icon sits in grid column 1 (center x ≈ 62px) — no real
  // window covers it. Before the fix the transparent full-surface window
  // layer is the hit target and the click never reaches the icon
  // (Playwright retries until the hit-target check fails).
  // naslo-s5747 (桌面图标对齐 macOS 惯例):单击只选中不开窗,双击才打开
  // ——首击仍钉同一命中面(点得到图标),双击证明两次点击都落在图标上。
  await page.getByTestId("desktop-icon-settings").click();
  await expect(page.getByTestId("desktop-icon-settings")).toHaveAttribute("data-selected", "true");
  await expect(page.locator('.window[data-app-id="settings"]')).toHaveCount(0);
  await page.getByTestId("desktop-icon-settings").dblclick();
  await expect(page.locator('.window[data-app-id="settings"]')).toBeVisible();
});

test("naslo-739g: a maximized settings window fits the window layer and keeps its scroll container in view", async ({ page }) => {
  test.setTimeout(60_000);
  await openDesktop(page);
  await page.getByTestId("launcher-button").click();
  await page.getByTestId("launcher-app-settings").click();
  const settings = page.locator('.window[data-app-id="settings"]');
  await expect(settings).toBeVisible();

  await settings.locator('[data-testid^="window-maximize-"]').click();
  await expect(settings).toHaveAttribute("data-status", "maximized");

  const layerBox = await page.getByTestId("window-layer").boundingBox();
  const winBox = await settings.boundingBox();
  const bodyEl = settings.locator('[data-testid^="window-body-"]');
  const bodyBox = await bodyEl.boundingBox();
  await page.screenshot({ path: `${SHOT_DIR}/naslo-739g-maximized.png`, fullPage: false });

  expect(layerBox, "the window layer must have a box").not.toBeNull();
  expect(winBox, "the maximized window must have a box").not.toBeNull();
  expect(bodyBox, "the window body must have a box").not.toBeNull();

  // Root cause pin, layer-relative in ONE evaluate: the rects of two
  // elements in the same coordinate space cancel any page scroll, and
  // maximize stores DESKTOP_AREA (1920x1080) which the DOM once applied
  // verbatim as px inside a viewport-sized overflow:hidden layer — the
  // window's far side (with the body scrollbar) left the visible area
  // and its content became unreachable (the "dead wheel" symptom).
  const geo = await page.evaluate(() => {
    const layer = document.querySelector('[data-testid="window-layer"]');
    const win = document.querySelector('.window[data-app-id="settings"]');
    const body = win?.querySelector('[data-testid^="window-body-"]');
    if (!(layer instanceof HTMLElement) || !(win instanceof HTMLElement) || !(body instanceof HTMLElement)) {
      return null;
    }
    const lr = layer.getBoundingClientRect();
    const wr = win.getBoundingClientRect();
    const br = body.getBoundingClientRect();
    const ws = getComputedStyle(win);
    return {
      topDelta: wr.top - lr.top,
      leftDelta: wr.left - lr.left,
      rightDelta: lr.right - wr.right,
      bottomDelta: lr.bottom - wr.bottom,
      widthDelta: lr.width - wr.width,
      heightDelta: lr.height - wr.height,
      bodyBottomDelta: lr.bottom - br.bottom,
      bodyOverflowY: getComputedStyle(body).overflowY,
      // Mechanism pins from the flake hunt: a replaying window-in
      // transform (render() once re-appended window nodes on every store
      // echo) and a broken offset chain were the only two things ever
      // observed displacing a laid-out-correct window.
      winTransform: ws.transform,
      winPosition: ws.position,
      winOffsetParent: win.offsetParent ? `${win.offsetParent.tagName}.${win.offsetParent.className}` : null,
      // The shell page itself never scrolls (the #app/desktop-page fit fix).
      scrollY: window.scrollY,
    };
  });
  expect(geo, "geometry probe resolved").not.toBeNull();
  // On any violation, dump the layout snapshot for the failure report.
  const geoOk =
    geo!.widthDelta >= -2 &&
    geo!.heightDelta >= -2 &&
    geo!.widthDelta <= 0.5 &&
    geo!.heightDelta <= 0.5 &&
    geo!.leftDelta >= -0.5 &&
    geo!.topDelta >= -0.5 &&
    geo!.rightDelta >= -0.5 &&
    geo!.bottomDelta >= -0.5 &&
    geo!.bodyBottomDelta >= -0.5;
  if (!geoOk) {
    await page.screenshot({ path: `${SHOT_DIR}/naslo-739g-violation.png`, fullPage: false });
    console.log("naslo-739g VIOLATION:", JSON.stringify(geo, null, 1));
  }
  expect.soft(geo!.scrollY, "the shell page never scrolls").toBe(0);
  expect.soft(geo!.winTransform, "no transform on the laid-out window").toBe("none");
  expect.soft(geo!.winPosition, "window is absolutely positioned").toBe("absolute");
  expect.soft(geo!.winOffsetParent, "window offsets against the window layer").toBe("MAIN.desktop-windows");
  expect.soft(geo!.widthDelta, "maximized fills the layer width (layer - window)").toBeGreaterThanOrEqual(-2);
  expect.soft(geo!.heightDelta, "maximized fills the layer height (layer - window)").toBeGreaterThanOrEqual(-2);
  expect.soft(geo!.widthDelta, "maximized width fits the layer (layer - window)").toBeLessThanOrEqual(0.5);
  expect.soft(geo!.heightDelta, "maximized height fits the layer (layer - window)").toBeLessThanOrEqual(0.5);
  expect.soft(geo!.leftDelta, "maximized left edge inside the layer (window - layer)").toBeGreaterThanOrEqual(-0.5);
  expect.soft(geo!.topDelta, "maximized top edge inside the layer (window - layer)").toBeGreaterThanOrEqual(-0.5);
  expect.soft(geo!.rightDelta, "maximized right edge inside the layer (layer - window)").toBeGreaterThanOrEqual(-0.5);
  expect.soft(geo!.bottomDelta, "maximized bottom edge inside the layer (layer - window)").toBeGreaterThanOrEqual(-0.5);
  // The scroll container itself stays fully inside the visible layer.
  expect.soft(geo!.bodyBottomDelta, "window body bottom stays visible (layer - body)").toBeGreaterThanOrEqual(-0.5);
  // The scroll mechanism is the body's overflow:auto.
  expect.soft(geo!.bodyOverflowY, "window body scrolls").toBe("auto");

  // Wheel over the window content: whenever the content actually
  // overflows the body, the wheel MUST move the scroll position (the
  // geometry assertions above already make the overflow case reachable;
  // this leg exercises the real input path).
  const scroller = settings.locator(".settings-root");
  const scrollState = await scroller.evaluate((el: HTMLElement) => ({
    scrollable: el.scrollHeight > el.clientHeight,
    before: el.scrollTop,
  }));
  if (scrollState.scrollable) {
    await scroller.hover();
    await page.mouse.wheel(0, 240);
    // The wheel goes through Chromium's async input pipeline — the scroll
    // offset lands a frame or two after the dispatch. expect.poll is the
    // deterministic wait here (an immediate read raced it once: the first
    // post-fix run observed scrollTop still 0, a rerun passed).
    await expect
      .poll(() => scroller.evaluate((el: HTMLElement) => el.scrollTop), {
        message: "wheel scrolls the settings content",
        timeout: 5_000,
      })
      .toBeGreaterThan(scrollState.before);
  }

  // Unmaximize returns to a window that still fits the layer.
  await settings.locator('[data-testid^="window-maximize-"]').click();
  await expect(settings).toHaveAttribute("data-status", "normal");
  const restoredBox = await settings.boundingBox();
  expect.soft(restoredBox!.height, "unmaximize keeps the window inside the layer").toBeLessThanOrEqual(layerBox!.height + 0.5);
});

test("naslo-flpu: launcher menu icons are size-constrained and row-aligned with their titles", async ({ page }) => {
  await openDesktop(page);
  await page.getByTestId("launcher-button").click();
  await expect(page.getByTestId("launcher-menu")).toBeVisible();
  // naslo-oz20: the menu opens with `animation: launcher-in` (translateY
  // 4px → 0 over 120ms). The geometry reads below are SEPARATE CDP
  // roundtrips; under full-suite load their latency can straddle the
  // animation, and the container's own translate then differs between
  // the reads — the icon/title centers diverged by up to the full 4px
  // range (historical red 3.96px; deterministic repro slows the
  // animation and splits the reads across it, evidence in bd naslo-oz20).
  // Settle to the rest state before ANY geometry read — the same
  // openAppViaLauncher window-in contract (fbsv: 动画中段量盒会漂移).
  const menu = page.getByTestId("launcher-menu");
  await expect
    .poll(async () => menu.evaluate((el) => `${getComputedStyle(el).transform}/${getComputedStyle(el).opacity}`), {
      message: "launcher-in 开菜单动画落定",
      timeout: 10_000,
    })
    .toBe("none/1");

  const item = page.getByTestId("launcher-app-files");
  const iconWrap = item.locator(".launcher-app-icon");
  const title = item.locator(".launcher-app-title");
  const itemBox = await item.boundingBox();
  const wrapBox = await iconWrap.boundingBox();
  const svgBox = await iconWrap.locator("svg").boundingBox();
  const titleBox = await title.boundingBox();
  await page.screenshot({ path: `${SHOT_DIR}/naslo-flpu-launcher.png`, fullPage: false });

  expect(itemBox, "launcher row has a box").not.toBeNull();
  expect(wrapBox, "icon wrap has a box").not.toBeNull();
  expect(svgBox, "icon svg has a box").not.toBeNull();
  expect(titleBox, "title has a box").not.toBeNull();

  // Root cause pin: .launcher-app-icon budgets 1.5em for the icon, but
  // appIcon() injects a 64px-attr SVG with no size constraint in this
  // context — it renders at its intrinsic size and overflows the row.
  expect.soft(svgBox!.width, "svg fits the icon wrap width").toBeLessThanOrEqual(wrapBox!.width + 0.5);
  expect.soft(svgBox!.height, "svg fits the icon wrap height").toBeLessThanOrEqual(wrapBox!.height + 0.5);
  expect.soft(wrapBox!.height, "icon wrap fits the row height").toBeLessThanOrEqual(itemBox!.height + 0.5);
  // macOS-launcher row shape: small icon and title on one baseline row,
  // vertically centered together.
  const wrapCenter = wrapBox!.y + wrapBox!.height / 2;
  const titleCenter = titleBox!.y + titleBox!.height / 2;
  expect.soft(Math.abs(wrapCenter - titleCenter), "icon and title share the row center").toBeLessThanOrEqual(2);
});

/* naslo-xgg4: the dock window-instance menu's outside-press collapse must
 * not rebuild the dock. The press target has to survive the mousedown for
 * the SAME press's click to land on it — browser click dispatch needs the
 * press and release targets to share an in-DOM chain, and a node swapped
 * out by resetDock's replaceChildren mid-press never sees its click (the
 * same mechanism naslo-739g pinned for the maximize icon). jsdom's .click()
 * fires no mousedown, so the DOM suite is structurally blind to this path —
 * this is real-input coverage, and the first e2e the dock-window-menu has
 * ever had. */
test("naslo-xgg4: pressing another dock entry with the window menu open opens it on the same click", async ({ page }) => {
  await openDesktop(page);
  // Two Files windows put the app in the multi-window form: the dock gains
  // the expand trigger + instance menu (naslo-20g0).
  await openAppViaLauncher(page, "files");
  await openAppViaLauncher(page, "files");
  await expect(page.locator('.window[data-app-id="files"]')).toHaveCount(2);

  await page.getByTestId("dock-windows-files").click();
  await expect(page.getByTestId("dock-window-menu-files")).toBeVisible();

  // ONE real press+release on another dock entry. mousedown collapses the
  // menu first; if that collapse rebuilds the dock wholesale, the pressed
  // settings button is swapped for a fresh node and the click never reaches
  // it — the first press only closed the menu and the user must press
  // twice. The menu is position:absolute, so collapsing it moves nothing:
  // the press target is geometrically stable either way.
  await page.getByTestId("dock-item-settings").click();
  await expect(page.locator('.window[data-app-id="settings"]')).toBeVisible();
});

/* naslo-vb3e: every mousemove of a window drag/resize is a wm store echo;
 * the full render is O(all window DOM) per echo — dock wholesale rebuild,
 * getBoundingClientRect per window, applyI18n over every window subtree.
 * The fix routes geometry-only echoes through a light path (geometry
 * styles only, one rAF per frame). The counter follows the photos.spec.ts
 * __sizerPaints technique: wrap Element.prototype.replaceChildren and
 * count calls whose receiver is the dock — resetDock is the ONLY dock
 * rebuild site, so the count IS the full-render count for the dock. */
test("naslo-vb3e: dragging a window rebuilds the dock zero times across the moves", async ({ page }) => {
  // Count dock replaceChildren calls from the very first document load.
  await page.addInitScript(() => {
    const orig = Element.prototype.replaceChildren;
    const w = window as typeof window & { __dockRebuilds?: number };
    w.__dockRebuilds = 0;
    Element.prototype.replaceChildren = function (...args: Parameters<typeof orig>) {
      if ((this as Element).matches?.('[data-testid="dock"]')) {
        w.__dockRebuilds = (w.__dockRebuilds ?? 0) + 1;
      }
      return orig.apply(this, args);
    };
  });
  const dockRebuilds = (): Promise<number> =>
    page.evaluate(() => (window as typeof window & { __dockRebuilds?: number }).__dockRebuilds ?? 0);

  await openDesktop(page);
  const settings = await openAppViaLauncher(page, "settings");
  await expect(settings).toBeVisible();

  // Drag by the titlebar (the move gesture). The press itself focuses the
  // window — an echo that may legitimately full-render; the baseline is
  // taken AFTER the press so the pinned window is the MOVES' cost alone.
  const bar = settings.locator(".window-titlebar");
  const barBox = await bar.boundingBox();
  expect(barBox, "titlebar has a box").not.toBeNull();
  const startX = barBox!.x + barBox!.width / 2;
  const startY = barBox!.y + barBox!.height / 2;
  await page.mouse.move(startX, startY);
  await page.mouse.down();
  const before = await dockRebuilds();

  for (let i = 1; i <= 10; i++) {
    await page.mouse.move(startX + i * 14, startY + i * 8);
  }
  await page.mouse.up();

  const after = await dockRebuilds();
  expect(after - before, "10 move echoes rebuild the dock zero times").toBe(0);

  // The drag itself must have happened (and the rAF-coalesced light path
  // must land): the window ends where the last move put it.
  const finalBox = await settings.boundingBox();
  expect(finalBox, "dragged window has a box").not.toBeNull();
  expect(finalBox!.x, "the drag moved the window").toBeGreaterThan(barBox!.x);
});

/* naslo-ktrf: the resize handle must not start a native text selection.
 * The titlebar has user-select:none (its drag never selects); the resize
 * handle did not — dragging it boxed-select the window's text (the
 * selection anchors at the press and extends across whatever text the
 * drag crosses; jsdom has no selection engine, so this is a real-browser
 * pin). */
test("naslo-ktrf: dragging the resize handle leaves the selection collapsed", async ({ page }) => {
  await openDesktop(page);
  const settings = await openAppViaLauncher(page, "settings");
  await expect(settings).toBeVisible();

  const handle = settings.locator('[data-testid^="window-resize-"]');
  const handleBox = await handle.boundingBox();
  expect(handleBox, "resize handle has a box (viewport wide enough)").not.toBeNull();
  const startWidth = (await settings.boundingBox())!.width;

  // Press the handle and drag up-left across the window's body text, then
  // release — the exact gesture that resized windows while boxing text.
  const hx = handleBox!.x + handleBox!.width / 2;
  const hy = handleBox!.y + handleBox!.height / 2;
  await page.mouse.move(hx, hy);
  await page.mouse.down();
  for (let i = 1; i <= 10; i++) {
    await page.mouse.move(hx - i * 6, hy - i * 6);
  }
  await page.mouse.up();

  // The gesture really resized the window (the light path lands with the
  // frame — poll), so the selection pin cannot pass vacuously.
  await expect
    .poll(async () => (await settings.boundingBox())!.width, {
      message: "the drag resized the window",
      timeout: 5_000,
    })
    .toBeLessThan(startWidth);

  // The pin: no native selection survives the resize drag.
  const collapsed = await page.evaluate(() => window.getSelection()?.isCollapsed);
  expect(collapsed, "no text selection after a resize drag").toBe(true);
});
