/*
 * 账户安全自助全 UI 旅程(naslo-k1f1,专用实例:改密/TOTP 会改凭据并
 * 全灭会话,不与共享 admin 会话串味——与 passkey 同款分流)。断言绑定
 * data-testid,文案读 i18n 目录;wire 形状由 api/totp.test.ts 与后端
 * api 测试钉死,这里钉的是用户旅程:
 *
 *   1. 安全 tab 呈现三节(改密/TOTP/Passkey)+ 会话表;TOTP 未启用
 *      时给"开始绑定",不虚构状态。
 *   2. 自助改密:提交 → 服务端全灭会话 → 拆到登录页 → 新口令可登录
 *      → 原路改回。
 *   3. TOTP:API 绑定(setup + reauth 票 + enable)→ 登录页出现第二
 *      段 → 验证码过门进桌面 → 安全 tab 显示已启用 → 解除(reauth
 *      对话框)→ 拆到登录页 → 仅口令可登录。
 *
 * 用例间有状态依赖(改密/绑定改的是同一主体),整文件 serial;每条
 * 用例的失败会把实例留在中间态——独立实例的 rm -rf 数据目录在下次
 * run 恢复干净。
 */
import { createHmac } from "node:crypto";
import { expect, test, type Page } from "@playwright/test";
import { E2E_PASSWORD } from "./global-setup.ts";
import { securityInstance } from "./instances.ts";

const PASSWORD_CHANGED = "e2e-rotated-password-42";

test.describe.serial("account security self-service (naslo-k1f1)", () => {

  test("the security tab presents the three self-service faces honestly", async ({ page }) => {
    await openSecurityTab(page);
    // Password section.
    await expect(page.getByTestId("security-password-current")).toBeVisible();
    await expect(page.getByTestId("security-password-new")).toBeVisible();
    await expect(page.getByTestId("security-password-confirm")).toBeVisible();
    await expect(page.getByTestId("security-password-submit")).toBeVisible();
    // TOTP: the status read answers inactive → the setup offer, never an
    // invented "enabled" state.
    await expect(page.getByTestId("security-totp-status")).toHaveText("Not enabled");
    await expect(page.getByTestId("security-totp-setup")).toBeEnabled();
    // Passkeys: the register entry renders (this Chromium supports
    // WebAuthn); the list reads its honest empty state.
    await expect(page.getByTestId("security-passkey-register")).toBeEnabled();
    await expect(page.getByTestId("security-passkeys-empty")).toBeVisible();
    // The sign-in sessions face stays the closing subsection.
    await expect(page.getByTestId("account-sessions-list")).toBeVisible();
  });

  test("an own-password change signs this session out; the new password signs back in", async ({ page }) => {
    test.setTimeout(60_000);
    await openSecurityTab(page);
    await page.getByTestId("security-password-current").fill(E2E_PASSWORD);
    await page.getByTestId("security-password-new").fill(PASSWORD_CHANGED);
    await page.getByTestId("security-password-confirm").fill(PASSWORD_CHANGED);
    await page.getByTestId("security-password-submit").click();

    // Every session died server-side (account_password.go semantics):
    // the router lands the login page, not a still-signed-in desktop.
    await expect(page.getByTestId("login-page")).toBeVisible();

    // The OLD password is dead; the NEW one signs in.
    await page.getByTestId("login-name-input").fill("admin");
    await page.getByTestId("login-password-input").fill(E2E_PASSWORD);
    await page.getByTestId("login-submit").click();
    await expect(page.getByTestId("login-error")).toBeVisible();

    await page.getByTestId("login-password-input").fill(PASSWORD_CHANGED);
    await page.getByTestId("login-submit").click();
    await expect(page.getByTestId("desktop")).toBeVisible();

    // Restore the original password through the SAME UI face (原路改回).
    const settings = await openAppViaLauncher(page, "settings");
    await settings.getByTestId("settings-tab-security").click();
    await settings.getByTestId("security-password-current").fill(PASSWORD_CHANGED);
    await settings.getByTestId("security-password-new").fill(E2E_PASSWORD);
    await settings.getByTestId("security-password-confirm").fill(E2E_PASSWORD);
    await settings.getByTestId("security-password-submit").click();
    await expect(page.getByTestId("login-page")).toBeVisible();
    await page.getByTestId("login-name-input").fill("admin");
    await page.getByTestId("login-password-input").fill(E2E_PASSWORD);
    await page.getByTestId("login-submit").click();
    await expect(page.getByTestId("desktop")).toBeVisible();

    // Each test gets a context built from the state FILE: persist the
    // live session so the next test does not inherit the killed one.
    await page.context().storageState({ path: `${securityInstance.data}/state.json` });
  });

  test("TOTP: the login page grows a code stage; the security tab removes the factor through reauth", async ({ page }) => {
    test.setTimeout(180_000);
    await openDesktop(page);

    // — API leg: bind the factor (setup needs no ticket, enable does). —
    // The TOTP code is computed NODE-side (the browser context has no
    // access to this module's helpers) and passed into the enable leg.
    const enroll = await page.evaluate(async (password) => {
      const csrf = document.cookie
        .split("; ")
        .find((c) => c.startsWith("naslo_csrf="))
        ?.split("=")[1] ?? "";
      const jsonHeaders: Record<string, string> = { "Content-Type": "application/json", "X-CSRF-Token": csrf };
      const setupState = (await (await fetch("/api/v1/setup", { credentials: "include" })).json()) as {
        adminUid?: string;
      };
      if (setupState.adminUid === undefined || setupState.adminUid === "") {
        throw new Error(`setup state has no adminUid: ${JSON.stringify(setupState)}`);
      }
      const issue = await fetch("/api/v1/account/reauth", {
        method: "POST", credentials: "include", headers: jsonHeaders,
        body: JSON.stringify({ operation: "account.totp.enable", target: setupState.adminUid, intent: {}, password }),
      });
      if (!issue.ok) throw new Error(`reauth issue → ${issue.status} ${await issue.text()}`);
      const { ticket } = (await issue.json()) as { ticket: string };
      const setup = await fetch("/api/v1/account/totp/setup", {
        method: "POST", credentials: "include", headers: jsonHeaders,
      });
      if (!setup.ok) throw new Error(`totp setup → ${setup.status} ${await setup.text()}`);
      const { secret } = (await setup.json()) as { secret: string };
      return { secret, ticket };
    }, E2E_PASSWORD);
    const enableRes = await page.evaluate(async ({ ticket, code }) => {
      const csrf = document.cookie
        .split("; ")
        .find((c) => c.startsWith("naslo_csrf="))
        ?.split("=")[1] ?? "";
      const res = await fetch("/api/v1/account/totp/enable", {
        method: "POST", credentials: "include",
        headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf, "X-Naslo-Reauth": ticket },
        body: JSON.stringify({ code }),
      });
      if (!res.ok) throw new Error(`totp enable → ${res.status} ${await res.text()}`);
      return res.status;
    }, { ticket: enroll.ticket, code: totpCode(enroll.secret) });
    expect(enableRes).toBe(200);

    // Enable revoked every session: the desktop tears down to login.
    await page.goto("/");
    await expect(page.getByTestId("login-page")).toBeVisible();

    // — Stage one: the password leg answers the fixed factor-required —
    // — envelope; the page opens the code stage instead of a refusal.  —
    await page.getByTestId("login-name-input").fill("admin");
    await page.getByTestId("login-password-input").fill(E2E_PASSWORD);
    await page.getByTestId("login-submit").click();
    await expect(page.getByTestId("login-totp-input")).toBeVisible();
    await expect(page.getByTestId("login-error")).toBeHidden();

    // — Stage two: a fresh code crosses the login gate. —
    const loginStep = Math.floor(Date.now() / 30_000);
    await page.getByTestId("login-totp-input").fill(nextTotpCode(enroll.secret));
    await page.getByTestId("login-submit").click();
    await expect(page.getByTestId("desktop")).toBeVisible();

    // — UI removal through the reauth ceremony. —
    // The domain's replay gate forbids consuming the SAME 30s step twice
    // (VerifyTOTP: candidate > lastUsedStep). The login consumed
    // `loginStep`; the disable journey consumes TWO more codes (the
    // reauth issue leg's second factor + the disable body's code) — wait
    // for a fresh window, then spend codes at S and S+1 in order.
    // The login consumed step loginStep+1 (nextTotpCode) — that step is
    // the replay watermark. The disable journey's ISSUE code needs a step
    // STRICTLY past it (now ≥ loginStep+2), which can be a full window
    // roll away; then the issue spends S and the body spends S+1 — both
    // within the ±1 verification window of their request steps.
    const watermark = loginStep + 1;
    await expect.poll(async () => Math.floor(Date.now() / 30_000), {
      message: "TOTP window rolls past the login's consumed watermark",
      timeout: 75_000,
      intervals: [1_000],
    }).toBeGreaterThan(watermark);

    const settings = await openAppViaLauncher(page, "settings");
    await settings.getByTestId("settings-tab-security").click();
    await expect(settings.getByTestId("security-totp-status")).toHaveText("Enabled");
    await expect(settings.getByTestId("security-totp-disable")).toBeVisible();
    // Body code = S+1 (consumed AFTER the issue leg's S).
    await settings.getByTestId("security-totp-code").fill(nextTotpCode(enroll.secret));
    await settings.getByTestId("security-totp-disable").click();

    // requestSensitive pops the in-page reauth dialog (password leg).
    await expect(page.getByTestId("prompt-overlay")).toBeVisible();
    await page.getByTestId("prompt-input").fill(E2E_PASSWORD);
    await page.getByTestId("prompt-ok").click();
    // The active TOTP factor makes the issue leg demand the second
    // factor: the helper re-prompts with the factor label. Pin the SECOND
    // dialog by its label (the first overlay lingers briefly while
    // closing — the overlay testid alone races); THAT code is consumed
    // first (step S), the body code above rides at S+1.
    await expect(page.getByTestId("prompt-label")).toHaveText("Second-factor code");
    await page.getByTestId("prompt-input").fill(totpCode(enroll.secret));
    await page.getByTestId("prompt-ok").click();

    // Disable revoked every session again: login page, password-only now.
    await expect(page.getByTestId("login-page")).toBeVisible();
    await page.getByTestId("login-name-input").fill("admin");
    await page.getByTestId("login-password-input").fill(E2E_PASSWORD);
    await page.getByTestId("login-submit").click();
    await expect(page.getByTestId("desktop")).toBeVisible();

    // The factor is gone (fresh page context read).
    const status = await page.evaluate(async () => {
      const res = await fetch("/api/v1/account/totp/status", { credentials: "include" });
      return (await res.json()) as { active: boolean };
    });
    expect(status.active).toBe(false);
  });
});

/* ——— helpers ——————————————————————————————————————————————— */

async function openDesktop(page: Page): Promise<void> {
  await page.goto("/");
  await expect(page.getByTestId("desktop")).toBeVisible();
}

/** Launcher 直开一个 app 窗口,等开窗动画落定(desktop-shell.spec 同款
 * rest 态契约;本文件自持一份以保持 spec 自足)。 */
async function openAppViaLauncher(page: Page, appId: string): Promise<ReturnType<Page["locator"]>> {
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

async function openSecurityTab(page: Page): Promise<ReturnType<Page["locator"]>> {
  await openDesktop(page);
  const settings = await openAppViaLauncher(page, "settings");
  await settings.getByTestId("settings-tab-security").click();
  await expect(settings.getByTestId("security-password-submit")).toBeVisible();
  return settings;
}

/** RFC 6238 TOTP(SHA-1, 6 digits, 30s)——与域 VerifyTOTP 的窗口参数
 * 同源(totp.go 常量);e2e 只在"当下"取码,±step 窗口吸收边界穿越。 */
function totpCodeAtStep(secretB32: string, step: number): string {
  const ALPHABET = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";
  let bits = 0;
  let value = 0;
  const bytes: number[] = [];
  for (const ch of secretB32.replace(/=+$/, "").toUpperCase()) {
    const idx = ALPHABET.indexOf(ch);
    if (idx < 0) throw new Error(`bad base32 char: ${ch}`);
    value = (value << 5) | idx;
    bits += 5;
    if (bits >= 8) {
      bytes.push((value >>> (bits - 8)) & 0xff);
      bits -= 8;
    }
  }
  const counter = step;
  const msg = Buffer.alloc(8);
  msg.writeUInt32BE(Math.floor(counter / 2 ** 32), 0);
  msg.writeUInt32BE(counter >>> 0, 4);
  const digest = createHmac("sha1", Buffer.from(bytes)).update(msg).digest();
  const off = digest[digest.length - 1]! & 0xf;
  const bin =
    ((digest[off]! & 0x7f) << 24) |
    (digest[off + 1]! << 16) |
    (digest[off + 2]! << 8) |
    digest[off + 3]!;
  return String(bin % 1_000_000).padStart(6, "0");
}

/** 当下窗口的码(首个消费腿:enable)。 */
function totpCode(secretB32: string): string {
  return totpCodeAtStep(secretB32, Math.floor(Date.now() / 30_000));
}

/** 下一个窗口的码:同一 30s 窗口内的第二次消费会被域的重放门拒绝
 * (VerifyTOTP 的 candidate > lastUsedStep),后续消费腿一律取下一
 * 步——±1 验证窗口内合法,水印严格前进。 */
function nextTotpCode(secretB32: string): string {
  return totpCodeAtStep(secretB32, Math.floor(Date.now() / 30_000) + 1);
}

// 实例引用保活(端口/目录事实单一来源;lint 不未用)。
void securityInstance;
