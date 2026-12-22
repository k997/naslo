/*
 * csrf-negative.spec.ts — CSRF 浏览器端负例(naslo-imqf ③):缺回显头 /
 * 伪造 token → 403 typed 拒绝,浏览器 UI 如实呈现、不发明原因、事后可恢复。
 *
 * 隔离纪律:基线行在自己的子目录里(csrf-e2e/,直接落盘)——整仓 e2e
 * 多 worker 并行跑,根列表是别人的断言面,根级夹具会挤动别人的页界。
 *
 * 服务端契约(internal/api/csrf.go):unsafe 方法 + 非空会话 cookie 必须回
 * 显 naslo_csrf——缺 cookie/缺头/头 cookie 不一致,三种失败同一个答案:
 * typed PERMISSION_DENIED("api: CSRF validation failed",无 details、不回
 * 显值)。正例(double-submit 回显)由 password-login/storage-sharing 等
 * 既有 spec 覆盖;本文件钉负例的浏览器全链:客户端正常发出的请求被
 * route 层剥头/换头(模拟攻击者剥离或伪造回显),服务端 403,UI 落
 * files 错误框的 o2t5 富拒绝面(引导账号指引词面,服务端答案逐字保留
 * 在折叠披露与 .naslo-refusal-raw;与 files-acceptance 的 403 腿同构),
 * 清除注入后重列恢复——诚实拒绝不是不可恢复。种子路径走
 * instances.ts 契约(desktopInstance.data;.e2e-data 硬编码是 fg66 同款
 * 病,覆写运行时种子会落错树)。
 */
import { mkdirSync, rmSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { expect, test, type Page } from "@playwright/test";
import { CSRF_HEADER_NAME } from "../src/api/client.ts";
import { desktopInstance } from "./instances.ts";

const LIST_PATH = "/api/v1/files/list";
const DIR = "0-imqf/csrf-e2e";
const VERBATIM_403 = "Refused: PERMISSION_DENIED — api: CSRF validation failed";
/** o2t5 拒绝面的引导词(errmap.PERMISSION_DENIED.message;settingsApp/filesApp
 * 单测同源钉同一词面)。 */
const PERMISSION_DENIED_LEAD = "Your account does not have permission for this action.";

/** goto 根页,带瞬态重试(naslo-j95q,files-acceptance gotoRoot 同形)。 */
const GOTO_TRANSIENT = ["ERR_NETWORK_CHANGED", "interrupted by another navigation"];

async function openFilesInDir(page: Page): Promise<void> {
  for (let attempt = 1; ; attempt++) {
    try {
      await page.goto("/");
      break;
    } catch (e) {
      const msg = String(e);
      if (attempt >= 3 || !GOTO_TRANSIENT.some((t) => msg.includes(t))) throw e;
      console.warn(`csrf-negative: goto attempt ${attempt} hit transient; retrying`);
      await page.waitForTimeout(250 * attempt);
    }
  }
  await expect(page.getByTestId("desktop")).toBeVisible();
  await page.getByTestId("launcher-button").click();
  await page.getByTestId("launcher-app-files").click();
  await expect(page.locator('[data-testid^="app-files-"]').first()).toBeVisible();
  await page.locator(".files-row", { hasText: "0-imqf" }).first().click();
  await page.locator(".files-row", { hasText: "csrf-e2e" }).first().waitFor();
  await page.locator(".files-row", { hasText: "csrf-e2e" }).first().click();
  await expect(page.locator(".files-row", { hasText: "csrf-note.txt" }).first()).toBeVisible();
}

/** 注入回显半环破坏并触发一次 listing:mode=missing 剥掉回显头,
 * mode=forged 把头换成与 cookie 不一致的值。返回服务端的响应状态。 */
async function refuseOnce(page: Page, mode: "missing" | "forged"): Promise<number> {
  const statuses: number[] = [];
  await page.route(LIST_PATH, async (route) => {
    const headers = { ...route.request().headers() };
    if (mode === "missing") {
      delete headers[CSRF_HEADER_NAME.toLowerCase()];
    } else {
      headers[CSRF_HEADER_NAME.toLowerCase()] = "forged-not-the-cookie-value";
    }
    await route.continue({ headers });
  });
  page.on("response", (r) => {
    if (r.request().method() === "POST" && r.url().endsWith(LIST_PATH)) statuses.push(r.status());
  });
  // reload 按钮触发一次显式重列(load(true),autoPageBlocked 重置)。
  await page.locator('[data-testid^="files-reload-"]').first().click();
  await expect
    .poll(() => statuses.length, { timeout: 15_000 })
    .toBeGreaterThanOrEqual(1);
  await page.unroute(LIST_PATH);
  return statuses[0];
}

async function assertVerbatimRefusal(page: Page): Promise<void> {
  const errorBox = page.locator('[data-testid^="files-error-"]').first();
  await expect(errorBox).toBeVisible();
  // o2t5 拒绝面(files-acceptance:273 先例同构):引导位是账号指引词面,
  // 不裸露 wire 代码;服务端答案逐字保留在折叠的技术披露里,原始信封
  // 字节仍在 .naslo-refusal-raw(display:none,字节不重写)。
  const lead = errorBox.locator(".naslo-refusal-message");
  await expect(lead).toHaveText(PERMISSION_DENIED_LEAD);
  await expect(lead).not.toContainText("PERMISSION_DENIED");
  const details = errorBox.locator(".naslo-refusal-details");
  await expect(details).not.toHaveAttribute("open", "");
  await details.locator("summary").click();
  await expect(details).toContainText("PERMISSION_DENIED");
  await expect(details).toContainText("api: CSRF validation failed");
  await expect(errorBox.locator(".naslo-refusal-raw")).toHaveText(VERBATIM_403);
}

test("a listing whose CSRF echo header is missing answers 403 and the UI shows the verbatim refusal", async ({ page }) => {
  rmSync(join(desktopInstance.data, "data", DIR), { recursive: true, force: true });
  mkdirSync(join(desktopInstance.data, "data", DIR), { recursive: true });
  writeFileSync(join(desktopInstance.data, "data", DIR, "csrf-note.txt"), "baseline row for the refusal legs\n");

  await openFilesInDir(page);

  const status = await refuseOnce(page, "missing");
  expect(status, "missing echo header must be refused with 403").toBe(403);
  await assertVerbatimRefusal(page);

  // 清除注入后显式重列:诚实拒绝不是死锁,正常回显的请求照常工作。
  await page.locator('[data-testid^="files-reload-"]').first().click();
  await expect(page.locator('[data-testid^="files-error-"]').first()).toBeHidden();
  await expect(page.locator(".files-row", { hasText: "csrf-note.txt" }).first()).toBeVisible();
});

test("a forged CSRF token (header inconsistent with the cookie) answers 403 verbatim", async ({ page }) => {
  rmSync(join(desktopInstance.data, "data", DIR), { recursive: true, force: true });
  mkdirSync(join(desktopInstance.data, "data", DIR), { recursive: true });
  writeFileSync(join(desktopInstance.data, "data", DIR, "csrf-note.txt"), "baseline row for the refusal legs\n");

  await openFilesInDir(page);

  const status = await refuseOnce(page, "forged");
  expect(status, "forged echo value must be refused with 403").toBe(403);
  await assertVerbatimRefusal(page);

  await page.locator('[data-testid^="files-reload-"]').first().click();
  await expect(page.locator('[data-testid^="files-error-"]').first()).toBeHidden();
  await expect(page.locator(".files-row", { hasText: "csrf-note.txt" }).first()).toBeVisible();
});
