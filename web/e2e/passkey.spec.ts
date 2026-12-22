/*
 * Passkey 全链 e2e(naslo-bnw):真实浏览器引擎(Chromium,CDP WebAuthn
 * virtual authenticator——本机无物理安全键,用平台的软件 authenticator 在
 * 真引擎上跑注册/断言)对真后端(nasd-e2e harness)驱动三条腿:
 *
 *   1. 注册腿(管理面):页面上下文里 POST setup → 真实
 *      navigator.credentials.create() → POST enable;enable 是凭据变更
 *      (代次+1),随后的授权调用按 401 重新登录——写后必观察。
 *      naslo-zhop:setup/remove 需一次性重新认证票——页面上下文先经
 *      GET /api/v1/setup 读 adminUid,再用当前口令向
 *      /api/v1/account/reauth 取票(目标=会话主体自己的 uid)。
 *   2. 断言腿(登录面,真 UI):登出态 /login 点 login-passkey-button →
 *      页面自己的 passkeyLogin(options → credentials.get → verify)→
 *      会话建立 → router 进 desktop。
 *   3. 设备丢失恢复面:passkey 登录后经管理面 remove(不需要丢失设备
 *      在场或证明,但要新鲜凭据证明——naslo-zhop);同一 authenticator
 *      (窃取场景)再走登录 UI → 服务端单一公开答案 401,页面逐字呈现,
 *      不放行。
 *
 * 实例裁决:passkey 用例跑在专用 harness 实例上(playwright.config.ts
 * 双实例裁决:绑定/移除是凭据变更、会话全灭,不与 desktop 用例共享账本),
 * 固定走 https://localhost:7432;RP ID 必须是可注册域(go-webauthn 拒绝
 * IP 字面量),RPID=localhost 与 origins 由 harness 从 -addr 导出;会话
 * cookie 已由 global-setup 以 localhost 宿主落盘(项目 storageState)。
 *
 * 断言纪律:绑 data-testid;信封断言服务端逐字 wire 事实;retries=0,不
 * 用重试掩盖。
 */
import { expect, test, type Page } from "@playwright/test";
import { E2E_PASSWORD } from "./global-setup.ts";

const LOCALHOST = "https://localhost:7432";

/** 页面上下文的取票步(naslo-zhop):读向导完成态的 adminUid 作自助
 * 凭据票目标,当前口令换五分钟单次票。票与变更动词同一 cookie 语境。 */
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

/** Enables the CDP virtual authenticator on the page: an internal-transport
 * CTAP2 authenticator with resident keys and user verification always
 * present (the platform passkey shape). */
async function enableVirtualAuthenticator(page: Page): Promise<void> {
  const client = await page.context().newCDPSession(page);
  await client.send("WebAuthn.enable");
  await client.send("WebAuthn.addVirtualAuthenticator", {
    options: {
      protocol: "ctap2" as const,
      transport: "internal" as const,
      hasResidentKey: true,
      hasUserVerification: true,
      isUserVerified: true,
      automaticPresenceSimulation: true,
    },
  });
}

/** The in-page half of the WebAuthn wire: base64url bridging + the
 * registration flow (setup → credentials.create → enable) executed in the
 * page's origin/cookie context. Kept here (not imported from src/api) so
 * the spec drives REAL browser APIs in the page — the src/api/passkey.ts
 * shapes these same steps are unit-pinned in passkey.test.ts. */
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
  await enableVirtualAuthenticator(page);

  await page.goto(`${LOCALHOST}/login`);
  await expect(page.getByTestId("login-page")).toBeVisible();
  // 已建立会话(global-setup 镜像):密码表单是主路径(passkey 是加法
  // 登录方法),passkey 段在 PublicKeyCredential 在场时可见。
  await expect(page.getByTestId("login-form")).toBeVisible();
  await expect(page.getByTestId("login-passkey-section")).toBeVisible();
  await expect(page.getByTestId("login-passkey-button")).toBeVisible();

  // 1) 注册腿(管理面,页面上下文真 credentials.create)。setup 要票
  //    (naslo-zhop):先在页面语境取 account.passkey.setup 票。
  const setupTicket = await issueReauthTicketInPage(
    page, "account.passkey.setup", {}, E2E_PASSWORD,
  );
  const result = await registerPasskeyInPage(page, "e2e virtual key", setupTicket);
  expect(result.enabled).toBe(true);

  // 写后必观察:enable 是凭据变更(代次+1)——既有会话全灭,下一次授权
  // 调用按 401 拒绝(逐字 wire 事实,反枚举信封)。
  const after = await page.evaluate(async () => {
    const res = await fetch("/api/v1/account/passkeys", { credentials: "include" });
    return { status: res.status, body: (await res.json()) as { error?: { code: string; message: string } } };
  });
  expect(after.status).toBe(401);
  expect(after.body.error?.code).toBe("UNAUTHORIZED");

  // 2) 断言腿(真 UI):登出态 /login → passkey 按钮 → 会话建立。
  await page.goto(`${LOCALHOST}/login`);
  await expect(page.getByTestId("login-form")).toBeVisible();
  await page.getByTestId("login-passkey-button").click();
  // 成功路径与密码登录同一契约:session store 记录成功,router 探测
  // /api/v1/setup 读 completed → desktop。
  await expect(page.getByTestId("desktop")).toBeVisible({ timeout: 15_000 });

  // 3) 设备丢失恢复面:passkey 登录后在管理面移除(不需要设备在场,但
  //    要新鲜凭据证明——naslo-zhop:remove 票绑定 {"id"} 意图);同一
  //    authenticator(被窃场景)再走登录 UI → 服务端 401,页面逐字
  //    呈现单一公开答案。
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

  // 移除是凭据变更:会话再次全灭;回到 /login 用同一枚(仍在 authenticator
  // 里的)凭据断言 → 服务端拒绝,公开答案与口令错误逐字同形。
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
