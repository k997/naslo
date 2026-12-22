/* naslo-kppb / naslo-efpt: real signed-cursor listings and browser layout.
 * Fixture files are local harness inputs, observed through the real API.
 * Files has one column and fixed-height rows (FILE_ROW_HEIGHT_PX, imported
 * from the CSS-free geometry module so the gate self-syncs with the app —
 * naslo-nnn0), unlike the Photos grid.
 */
import { mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { expect, test, type Locator, type Page } from "@playwright/test";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "../src/api/client.ts";
import { FILE_ROW_HEIGHT_PX } from "../src/apps/filesApp/virtualList.ts";
import { desktopInstance } from "./instances.ts";

const DIR = "0-virtual-stress";
const COUNT = 2105;
const name = (i: number): string => `stress-${String(i).padStart(4, "0")}.txt`;

/* naslo-hwmz: this spec shares the desktop instance with every other
 * files spec, and the suite legitimately commits writes at the shared
 * data ROOT (files-acceptance's big-*.bin upload leg among them). Every
 * root-level commit publishes files.changed{path:""}; the Files window
 * browsing this spec's directory accepts it through the
 * changedDirAffects subtree rule ("/" prefixes every display path) and
 * load(true) atomically replaces the loaded pages with the head page —
 * the sizer collapses, scrollTop clamps to the head-page bottom, the
 * tail-reach trigger re-chains a few pages, and the window pins mid-list
 * (last row stress-0107: scrollTop+viewportHeight = 100*48 fixes
 * visibleEnd=99, +8 overscan; viewport-independent). Both historical
 * full-suite red forms — the round-trip last-row pin and the mid-loop
 * sizer stall — are this one reset at different phases (deterministic
 * repro: second page commits one root upload mid-run; evidence in bd
 * naslo-hwmz). The relist is correct product behavior (files-sse-relist
 * pins it); the defect is fixture cross-talk. Isolate it at the events
 * channel: abort the SSE route so no frame ever reaches this page.
 * Abort (network error) keeps EventSource in auto-retry CONNECTING — it
 * never reaches CLOSED, so the onStreamDead relist leg (naslo-z1mu)
 * cannot fire either. Pagination is cursor-fetch based, not SSE driven;
 * this spec asserts pagination and geometry only. */
test.beforeEach(async ({ page }) => {
  await page.route("**/api/v1/events", (route) => route.abort());
});

test.beforeAll(async ({ request }) => {
  const dir = join(desktopInstance.data, "data", DIR);
  mkdirSync(dir, { recursive: true });
  for (let i = 0; i < COUNT; i++) writeFileSync(join(dir, name(i)), "stress fixture\n");
  const csrf = (await request.storageState()).cookies.find((c) => c.name === CSRF_COOKIE_NAME)?.value;
  if (csrf === undefined) throw new Error("missing CSRF cookie");
  const observed: string[] = [];
  let cursor = "";
  do {
    const response = await request.post("/api/v1/files/list", {
      headers: { [CSRF_HEADER_NAME]: csrf },
      data: { rootId: "spc-e2e", path: DIR, limit: 500, ...(cursor ? { cursor } : {}) },
    });
    expect(response.ok(), await response.text()).toBe(true);
    const body = await response.json() as { entries: Array<{ name: string }>; nextCursor?: string; complete: boolean };
    observed.push(...body.entries.map((e) => e.name));
    cursor = body.complete ? "" : (body.nextCursor ?? "");
  } while (cursor);
  expect(observed).toEqual(Array.from({ length: COUNT }, (_, i) => name(i)));
});

async function openFiles(page: Page): Promise<{ win: Locator; list: Locator }> {
  await page.goto("/");
  await expect(page.getByTestId("desktop")).toBeVisible();
  await page.getByTestId("launcher-button").click();
  await page.getByTestId("launcher-app-files").click();
  const win = page.locator('.window[data-app-id="files"]');
  await expect(win).toBeVisible();
  await expect.poll(() => win.evaluate((el) => getComputedStyle(el).transform)).toBe("none");
  await win.locator(".files-row", { hasText: DIR }).click();
  const list = win.locator(".files-list");
  await expect(list.locator(".files-entry-name").first()).toHaveText(name(0));
  return { win, list };
}

async function bounded(list: Locator): Promise<void> {
  const geometry = await list.evaluate((el) => ({
    count: el.querySelectorAll(".files-row").length,
    height: el.clientHeight,
    width: el.clientWidth,
    scrollWidth: el.scrollWidth,
    rows: Array.from(el.querySelectorAll(".files-row"), (r) => r.getBoundingClientRect().height),
  }));
  expect(geometry.count).toBeGreaterThan(0);
  expect(geometry.count).toBeLessThanOrEqual(Math.ceil(geometry.height / FILE_ROW_HEIGHT_PX) + 18);
  expect(geometry.rows.every((h) => h === FILE_ROW_HEIGHT_PX)).toBe(true);
  expect(geometry.scrollWidth).toBeLessThanOrEqual(geometry.width);
}

test("naslo-efpt: 2105 entries paginate once per cursor and survive round trips", async ({ page }) => {
  const cursors: string[] = [];
  page.on("request", (req) => {
    if (req.method() !== "POST" || !req.url().endsWith("/api/v1/files/list")) return;
    const body = req.postDataJSON() as { path?: string; cursor?: string };
    if (body.path === DIR) cursors.push(body.cursor ?? "");
  });
  const { list } = await openFiles(page);
  for (let loaded = 100; loaded < COUNT; loaded += 100) {
    await list.evaluate((el) => { el.scrollTop = el.scrollHeight; });
    const next = Math.min(loaded + 100, COUNT);
    await expect.poll(() => list.locator(".files-list-sizer").evaluate((el) => el.style.height)).toBe(`${next * FILE_ROW_HEIGHT_PX}px`);
    await bounded(list);
  }
  for (let round = 0; round < 3; round++) {
    await list.evaluate((el) => { el.scrollTop = el.scrollHeight; });
    await expect(list.locator(".files-entry-name").last()).toHaveText(name(COUNT - 1));
    await bounded(list);
    await list.evaluate((el) => { el.scrollTop = 0; });
    await expect(list.locator(".files-entry-name").first()).toHaveText(name(0));
    await bounded(list);
  }
  expect(cursors).toHaveLength(Math.ceil(COUNT / 100));
  expect(new Set(cursors).size).toBe(cursors.length);
});

test("naslo-kppb: dragging Files repaints each width once without overflow", async ({ page }) => {
  await page.setViewportSize({ width: 1600, height: 1100 });
  const { win, list } = await openFiles(page);
  await list.evaluate((el) => {
    const sizer = el.querySelector(".files-list-sizer");
    if (!sizer) throw new Error("missing list sizer");
    const probe = el as HTMLElement & { paints: number; observer: MutationObserver };
    probe.paints = 0;
    probe.observer = new MutationObserver((records) => { probe.paints += records.filter((r) => r.type === "childList").length; });
    probe.observer.observe(sizer, { childList: true });
  });
  const paints = (): Promise<number> => list.evaluate((el) => (el as HTMLElement & { paints: number }).paints);
  for (const target of [600, 780, 920, 660]) {
    const previous = await paints();
    const width = await list.evaluate((el) => el.clientWidth);
    const handle = await win.locator('[data-testid^="window-resize-"]').boundingBox();
    if (!handle) throw new Error("Files resize handle has no box");
    await page.mouse.move(handle.x + handle.width / 2, handle.y + handle.height / 2);
    await page.mouse.down();
    await page.mouse.move(handle.x + handle.width / 2 + target - width, handle.y + handle.height / 2);
    await page.mouse.up();
    await expect.poll(() => list.evaluate((el) => el.clientWidth)).toBe(target);
    await expect.poll(paints).toBe(previous + 1);
    await bounded(list);
    await list.evaluate(() => new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))));
    expect(await paints()).toBe(previous + 1);
  }
  await list.evaluate((el) => (el as HTMLElement & { observer: MutationObserver }).observer.disconnect());
});
