/*
 * Manager-UI e2e helpers (naslo-rpjx Phase 3, split/content-core;
 * 统一设置宿主 naslo-occ4i).
 *
 * The standalone Network app is still registered at RUNTIME by the
 * manager chunk, which the shell dynamically imports after
 * GET /api/v1/capabilities reports the manager module usable by the
 * admin session — a spec that drives it must WAIT for the launcher entry
 * to appear (openManagerApp does exactly that).
 *
 * The management SETTINGS tabs joined the ONE core Settings host as
 * runtime contributions (统一设置宿主, naslo-occ4i): the settings window
 * itself needs no chunk wait to open, but its management tabs (and the
 * manager storage face) only exist once the chunk has registered. A spec
 * that drives those surfaces opens the settings app and then waits for a
 * manager-only tab to be ATTACHED inside the window before clicking
 * (openSettingsAdmin below). Ordinary content surfaces (files/settings
 * core tabs/media/photos) need no such wait.
 */
import { expect, type Locator, type Page } from "@playwright/test";

/** Budget for the capability read + manager chunk import + registration
 * (same-origin static assets; the bound only catches a stuck load — the
 * product's own load budget is 60s, this wait must not preempt it). */
const MANAGER_REGISTRATION_TIMEOUT_MS = 70_000;

/** The window-in settle contract shared by every launcher-opened window
 * (fbsv openApp): the open animation must be done before interactions. */
export async function expectWindowSettled(win: Locator): Promise<void> {
  await expect
    .poll(async () => win.evaluate((el) => `${getComputedStyle(el).transform}/${getComputedStyle(el).opacity}`), {
      message: "window-in 开窗动画落定",
      timeout: 5_000,
    })
    .toBe("none/1");
}

/** Opens one manager-module app from the launcher, waiting for its
 * runtime registration first. Returns the window element (settled: the
 * window-in animation is done, fbsv openApp contract). */
export async function openManagerApp(page: Page, appId: string): Promise<Locator> {
  await expect(page.getByTestId("desktop")).toBeVisible();
  const entry = page.getByTestId(`launcher-app-${appId}`);
  // The launcher menu is a popover: the entry is ATTACHED as soon as the
  // manager chunk registers it (the registration fact this wait pins) —
  // visibility only follows the menu opening below.
  await expect(entry, "manager app must register after the capability-driven chunk load").toBeAttached({
    timeout: MANAGER_REGISTRATION_TIMEOUT_MS,
  });
  await page.getByTestId("launcher-button").click();
  await expect(entry).toBeVisible();
  await entry.click();
  const win = page.locator(`.window[data-app-id="${appId}"]`);
  await expect(win).toBeVisible();
  await expectWindowSettled(win);
  return win;
}

/** Opens the unified Settings host as the admin, waiting for the manager
 * chunk's registration (a manager-only tab attached inside the window)
 * before returning — callers may click ANY management tab afterwards,
 * and the storage tab is guaranteed to show the manager face. */
export async function openSettingsAdmin(page: Page): Promise<Locator> {
  await expect(page.getByTestId("desktop")).toBeVisible();
  await page.getByTestId("launcher-button").click();
  const entry = page.getByTestId("launcher-app-settings");
  await expect(entry).toBeVisible();
  await entry.click();
  const win = page.locator('.window[data-app-id="settings"]');
  await expect(win).toBeVisible();
  // The registration fact this wait pins: the manager chunk loaded and
  // contributed its tabs (overview exists ONLY via the chunk).
  await expect(
    win.getByTestId("settings-tab-overview"),
    "management tabs must register after the capability-driven chunk load",
  ).toBeAttached({ timeout: MANAGER_REGISTRATION_TIMEOUT_MS });
  await expectWindowSettled(win);
  return win;
}
