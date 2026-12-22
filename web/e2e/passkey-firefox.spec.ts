/*
 * Passkey 全链 e2e — Firefox 腿(naslo-m8go):第二家真实浏览器引擎
 * (playwright-firefox 155)对真后端(nasd-e2e harness)驱动与
 * passkey.spec.ts(passkey-chromium 项目)同语义的三条腿:
 *
 *   1. 注册腿(管理面):setup → 真实 navigator.credentials.create() →
 *      enable;enable 是凭据变更(代次+1),随后的授权调用按 401 拒绝
 *      ——写后必观察。
 *   2. 断言腿(登录面,真 UI):登出态 /login 点 login-passkey-button →
 *      页面自己的 passkeyLogin(options → credentials.get → verify)→
 *      会话建立 → router 进 desktop。
 *   3. 设备丢失恢复面:passkey 登录后经管理面 remove;同一
 *      authenticator(凭据仍在其中,窃取场景)再走登录 UI → 服务端
 *      单一公开答案 401,页面逐字呈现,不放行。
 *
 * 虚拟 authenticator 路线(诊断结论,naslo-m8go,与 passkey-chromium
 * 的 CDP 腿不同源,故独立成 spec):
 *   - CDP WebAuthn domain(page.context().newCDPSession)是 Chromium
 *     专属,Firefox 无等价物——passkey.spec.ts 的
 *     enableVirtualAuthenticator 在 Firefox 上不可用。
 *   - Marionette/GeckoDriver 侧的 W3C WebAuthn automation(Bug 1846574,
 *     Firefox 118 落地)上游自认不可靠:geckodriver CHANGES.md
 *     「Known problems」(0.34.0/0.35.0/0.36.0 三版连续在册)逐字:
 *     "Virtual Authenticator endpoints are currently unreliable. Since
 *     their introduction in geckodriver 0.34.0, several Virtual
 *     Authenticator endpoints have been reported as not working or
 *     behaving unexpectedly, and users are recommended to avoid the use
 *     of these commands until the known issues have been resolved."
 *     ——与原票 7/8 卡点同形:AddVirtualAuthenticator 返回 OK,内容进程
 *     的 create() 永不落定(工件 passkey-firefox-marionette.py,Xvfb
 *     headed 对照已证伪手势门假设)。
 *   - 本腿走 playwright 1.61+ 的 browserContext.credentials:驱动层
 *     虚拟 authenticator,install() 后拦覆页面全部
 *     navigator.credentials.create()/get(),不经浏览器内置 WebAuthn
 *     栈——官方 release notes 1.61:「works in all browsers」。本机
 *     @playwright/test 1.63.0 已含该 API(types.d.ts Credentials 接口,
 *     Added in v1.61)。
 *
 * 实例/断言纪律与 passkey.spec.ts 相同:passkey 专用 harness 实例
 * (https://localhost:7432,RPID=localhost 由 harness 从 -addr 导出;
 * storageState 是 localhost 形状的会话);绑 data-testid;信封断言
 * 服务端逐字 wire 事实;retries=0,不用重试掩盖。
 *
 * 实例独占(naslo-o878):本腿自 o878 起独占第三实例
 * https://localhost:7433(数据目录 .e2e-data-passkey-ff,storageState
 * .e2e-data-passkey-ff/state-localhost.json,RPID 仍为 localhost——
 * 由 -addr localhost:7433 导出)。原因:enable/remove 是凭据变更(该
 * 用户全部会话全灭),与 passkey-chromium 共用 7432 实例同一账本时,
 * 合跑中后注册的一条其 storageState 会话必被先注册的一条杀灭(setup
 * 逐字 401 auth: invalid session,合跑 3/3 红隔离恒绿);每腿自备
 * 实例互不污染,裁决详见 playwright.config.ts 文件头。
 */
import { expect, test, type Page } from "@playwright/test";
import { E2E_PASSWORD } from "./global-setup.ts";

const LOCALHOST = "https://localhost:7433";

/** 页面上下文的取票步(naslo-zhop,passkey.spec.ts 同形):读向导完成态
 * 的 adminUid 作自助凭据票目标,当前口令换五分钟单次票。 */
async function issueReauthTicketInPage(
  page: Page,
  operation: string,
  intent: unknown,
  password: string,
): Promise<string> {
  return page.evaluate(async ({ operation, intent, password }) => {
    const setupState = (await (await fetch("/api/v1/setup", { credentials: "include" })).json()) as {
      adminUid?: string;
    };
    if (setupState.adminUid === undefined || setupState.adminUid === "") {
      throw new Error(`setup state has no adminUid: ${JSON.stringify(setupState)}`);
    }
    const csrf = document.cookie
      .split(";")
      .map((c) => c.trim())
      .find((c) => c.startsWith("naslo_csrf="))
      ?.slice("naslo_csrf=".length);
    if (csrf === undefined) throw new Error("no naslo_csrf cookie in page context");
    const res = await fetch("/api/v1/account/reauth", {
      method: "POST",
      credentials: "include",
      headers: { "Content-Type": "application/json", "X-CSRF-Token": decodeURIComponent(csrf) },
      body: JSON.stringify({ operation, target: setupState.adminUid, intent, password }),
    });
    if (!res.ok) throw new Error(`reauth ${operation} → ${res.status} ${await res.text()}`);
    const ticket = ((await res.json()) as { ticket: string }).ticket;
    if (!/^[0-9a-f]{64}$/.test(ticket)) throw new Error(`reauth ticket shape wrong: ${ticket}`);
    return ticket;
  }, { operation, intent, password });
}

/** The in-page half of the WebAuthn wire: base64url bridging + the
 * registration flow (setup → credentials.create → enable) executed in the
 * page's origin/cookie context. Wire-identical to passkey.spec.ts's
 * registerPasskeyInPage — the browser engine is the variable under test,
 * not the flow. */
async function registerPasskeyInPage(
  page: Page,
  label: string,
  setupTicket: string,
): Promise<{ enabled: boolean }> {
  return page.evaluate(async ({ label, setupTicket }: { label: string; setupTicket: string }) => {
    const b64urlToBytes = (v: string): Uint8Array => {
      const norm = v.replace(/-/g, "+").replace(/_/g, "/");
      const bin = atob(norm + "=".repeat((4 - (norm.length % 4)) % 4));
      const out = new Uint8Array(bin.length);
      for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
      return out;
    };
    const bytesToB64url = (bytes: Uint8Array): string =>
      btoa(String.fromCharCode(...bytes)).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
    const csrf = document.cookie
      .split(";")
      .map((c) => c.trim())
      .find((c) => c.startsWith("naslo_csrf="))
      ?.slice("naslo_csrf=".length);
    if (csrf === undefined) throw new Error("no naslo_csrf cookie in page context");
    const headers = { "Content-Type": "application/json", "X-CSRF-Token": decodeURIComponent(csrf) };

    // naslo-zhop:绑定开始要求一次性重新认证票(account.passkey.setup,
    // 目标=会话主体 uid、意图 {})。
    const setupRes = await fetch("/api/v1/account/passkey/setup", {
      method: "POST",
      headers: { ...headers, "X-Naslo-Reauth": setupTicket },
    });
    if (!setupRes.ok) throw new Error(`setup → ${setupRes.status} ${await setupRes.text()}`);
    const options = (await setupRes.json()) as { publicKey: Record<string, unknown> };

    // Decode only the spec's BufferSource members (challenge/user.id/
    // descriptors) — the server's options are otherwise verbatim.
    const pk = { ...options.publicKey } as Record<string, unknown>;
    pk["challenge"] = b64urlToBytes(pk["challenge"] as string);
    const user = { ...(pk["user"] as Record<string, unknown>) };
    user["id"] = b64urlToBytes(user["id"] as string);
    pk["user"] = user;
    const createOptions = {
      publicKey: pk as unknown as PublicKeyCredentialCreationOptions,
    };
    const credential = (await navigator.credentials.create(createOptions)) as PublicKeyCredential;
    const response = credential.response as AuthenticatorAttestationResponse;
    const credentialJSON = {
      id: credential.id,
      rawId: bytesToB64url(new Uint8Array(credential.rawId)),
      type: credential.type,
      response: {
        clientDataJSON: bytesToB64url(new Uint8Array(response.clientDataJSON)),
        attestationObject: bytesToB64url(new Uint8Array(response.attestationObject)),
        transports: response.getTransports(),
      },
      clientExtensionResults: {},
    };
    const enableRes = await fetch("/api/v1/account/passkey/enable", {
      method: "POST",
      headers,
      body: JSON.stringify({ label, credential: credentialJSON }),
    });
    if (!enableRes.ok) throw new Error(`enable → ${enableRes.status} ${await enableRes.text()}`);
    return (await enableRes.json()) as { enabled: boolean };
  }, { label, setupTicket });
}

test("register a passkey on the management face, then sign in with it through the login UI", async ({ page }) => {
  // Firefox 腿的虚拟 authenticator:驱动层拦覆(非 CDP)。须在页面首次
  // 触碰 navigator.credentials 之前安装(类文档原话:until install() is
  // called, no interception is in place)。
  await page.context().credentials.install();

  await page.goto(`${LOCALHOST}/login`);
  await expect(page.getByTestId("login-page")).toBeVisible();
  // 已建立会话(global-setup 镜像):密码表单是主路径(passkey 是加法
  // 登录方法),passkey 段在 PublicKeyCredential 在场时可见。
  await expect(page.getByTestId("login-form")).toBeVisible();
  await expect(page.getByTestId("login-passkey-section")).toBeVisible();
  await expect(page.getByTestId("login-passkey-button")).toBeVisible();

  // 1) 注册腿(管理面,页面上下文真 credentials.create——Firefox 的真
  //    WebAuthn API,由驱动层虚拟 authenticator 应答)。setup 要票
  //    (naslo-zhop):先在页面语境取 account.passkey.setup 票。
  const setupTicket = await issueReauthTicketInPage(
    page, "account.passkey.setup", {}, E2E_PASSWORD,
  );
  const result = await registerPasskeyInPage(page, "e2e firefox virtual key", setupTicket);
  expect(result.enabled).toBe(true);

  // 写后必观察( authenticator 侧):页面自注册的凭据此刻必须在虚拟
  // authenticator 在册,且该 RP 下恰好一枚。
  const held = await page.context().credentials.get({ rpId: "localhost" });
  expect(held).toHaveLength(1);

  // 写后必观察(服务端侧):enable 是凭据变更(代次+1)——既有会话
  // 全灭,下一次授权调用按 401 拒绝(逐字 wire 事实,反枚举信封)。
  const after = await page.evaluate(async () => {
    const res = await fetch("/api/v1/account/passkeys", { credentials: "include" });
    return { status: res.status, body: (await res.json()) as { error?: { code: string; message: string } } };
  });
  expect(after.status).toBe(401);
  expect(after.body.error?.code).toBe("UNAUTHORIZED");

  // 2) 断言腿(真 UI):登出态 /login → passkey 按钮 → 页面
  //    navigator.credentials.get() 被同一虚拟 authenticator 应答 → 会话
  //    建立。成功路径与密码登录同一契约:router 探测 /api/v1/setup 读
  //    completed → desktop。
  await page.goto(`${LOCALHOST}/login`);
  await expect(page.getByTestId("login-form")).toBeVisible();
  await page.getByTestId("login-passkey-button").click();
  await expect(page.getByTestId("desktop")).toBeVisible({ timeout: 15_000 });

  // 3) 设备丢失恢复面:passkey 登录后在管理面移除(不需要设备在场,但
  //    要新鲜凭据证明——naslo-zhop:remove 票绑定 {"id"} 意图);同一
  //    authenticator(凭据仍在其中——先观察在册,再钉窃取语义)再走
  //    登录 UI → 服务端 401,页面逐字呈现单一公开答案。
  const removal = await page.evaluate(async () => {
    const listRes = await fetch("/api/v1/account/passkeys", { credentials: "include" });
    if (!listRes.ok) throw new Error(`list → ${listRes.status} ${await listRes.text()}`);
    const list = (await listRes.json()) as { passkeys: Array<{ id: string; label: string }> };
    if (list.passkeys.length !== 1) throw new Error(`want 1 passkey, got ${list.passkeys.length}`);
    return { id: list.passkeys[0].id };
  });
  const removeTicket = await issueReauthTicketInPage(
    page, "account.passkey.remove", { id: removal.id }, E2E_PASSWORD,
  );
  const removedRes = await page.evaluate(async ({ id, removeTicket }: { id: string; removeTicket: string }) => {
    const csrf = document.cookie
      .split(";")
      .map((c) => c.trim())
      .find((c) => c.startsWith("naslo_csrf="))
      ?.slice("naslo_csrf=".length);
    if (csrf === undefined) throw new Error("no naslo_csrf cookie in page context");
    const removeRes = await fetch("/api/v1/account/passkey/remove", {
      method: "POST",
      credentials: "include",
      headers: {
        "Content-Type": "application/json",
        "X-CSRF-Token": decodeURIComponent(csrf),
        "X-Naslo-Reauth": removeTicket,
      },
      body: JSON.stringify({ id }),
    });
    if (!removeRes.ok) throw new Error(`remove → ${removeRes.status} ${await removeRes.text()}`);
    return (await removeRes.json()) as { removed: boolean };
  }, { id: removal.id, removeTicket });
  expect(removedRes.removed).toBe(true);

  // 窃取场景前提观察:被移除的凭据仍在(敌手手里的)同一 authenticator
  // 中——服务端拒绝不是 authenticator 空手,是单一公开答案。
  const stolen = await page.context().credentials.get({ rpId: "localhost" });
  expect(stolen).toHaveLength(1);

  // 移除是凭据变更:会话再次全灭;回到 /login 用同一枚凭据断言 →
  // 服务端拒绝,公开答案与口令错误逐字同形。
  await page.goto(`${LOCALHOST}/login`);
  await expect(page.getByTestId("login-form")).toBeVisible();
  await page.getByTestId("login-passkey-button").click();
  const refusal = page.getByTestId("login-passkey-error");
  await expect(refusal).toBeVisible();
  await expect(refusal).toContainText("UNAUTHORIZED");
  await expect(refusal).toContainText("login: invalid credentials");
  // 页面未崩:密码表单仍在、passkey 按钮可重试。
  await expect(page.getByTestId("login-form")).toBeVisible();
});
