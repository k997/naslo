/*
 * Ordinary-user browser leg (naslo-ousq): a second session that is NOT
 * the admin, driven through the real password-login chain into the real
 * desktop.
 *
 * Why this needed the harness change: the e2e harness never mounted the
 * identity accounts face, so no second user — and therefore no second
 * session shape — could exist (password-login.spec.ts's scope ruling:
 * the successful-login → desktop chain was explicitly left unpinned for
 * lack of a second principal). cmd/nasd-e2e now mounts the production
 * identity admin face (assembly adapters, zero test back doors — see
 * identity_leg_test.go for the Go-side vertical slice), and this spec
 * rides it:
 *
 *   1. the admin (its own request context over the storageState session)
 *      creates a USER through the wire (reauth ticket → create →
 *      establish credential), then that user signs in THROUGH THE UI —
 *      the successful password-login → desktop full chain
 *      password-login.spec.ts deferred;
 *   2. the desktop shows no management entry: the manager lazy chunk is
 *      never fetched (the loader's role gate answers "skipped" before any
 *      import — no register chunk, no manager-plane traffic, canary
 *      absent), launcher admin entries are absent, the manager notice
 *      never renders;
 *   3. management routes answer typed refusals for this session
 *      (identity accounts 403 PERMISSION_DENIED verbatim; the manager
 *      prefix's route-absence 404), while the capabilities face projects
 *      permitted=false — the server side of the adminOnly axis;
 *   4. content faces work (Files window lists, Dashboard opens) — the
 *      refusal is the management plane's, not the session's.
 *
 * The unit pins this makes browser-level: shell/managerUI.ts role gate
 * (ordinary users never import the chunk) + apps/registry.ts adminOnly
 * axis + capabilities permitted projection.
 */
import { readFileSync } from "node:fs";
import { expect, test, type APIRequestContext, type Page } from "@playwright/test";
import { request as playwrightRequest } from "@playwright/test";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "../src/api/client.ts";
import { desktopInstance } from "./instances.ts";
import { E2E_PASSWORD } from "./global-setup.ts";

// 本文件的 page 是无会话上下文:登录链是用例自己的腿,不搭 globalSetup
// 管理员会话的便车。管理员的 wire 动作(造第二用户)由用例自建的请求
// 上下文显式携带 storageState(state.json),与项目缺省解耦。
test.use({ storageState: { cookies: [], origins: [] } });

const SETTLE_MS = 2_000;

/** The admin request context: the project storageState session over the
 * desktop harness (baseURL 与 playwright.config.ts 的 use.baseURL 同值;
 * 实例事实经 instances.ts 单一来源,隔离运行随环境变量走)。 */
async function adminApi(): Promise<APIRequestContext> {
  return playwrightRequest.newContext({
    baseURL: `https://${desktopInstance.addr}`,
    ignoreHTTPSErrors: true,
    storageState: `${desktopInstance.data}/state.json`,
  });
}

/** The admin session's CSRF echo value (storageState jar; a request
 * context carries cookies but never does the double-submit half-ring on
 * its own — global-setup 同构). */
function adminCsrf(): string {
  const state = JSON.parse(readFileSync(`${desktopInstance.data}/state.json`, "utf8")) as {
    cookies?: Array<{ name: string; value: string }>;
  };
  const csrf = state.cookies?.find((c) => c.name === CSRF_COOKIE_NAME)?.value;
  if (csrf === undefined || csrf === "") {
    throw new Error(`normal-user.spec: no ${CSRF_COOKIE_NAME} cookie in ${desktopInstance.data}/state.json`);
  }
  return decodeURIComponent(csrf);
}

/** issueReauthTicket mints one sensitive-management ticket (naslo-zhop)
 * for the admin session: intent must canonically equal the mutation body
 * the ticket is spent on. */
async function issueReauthTicket(
  admin: APIRequestContext,
  operation: string,
  target: string,
  intent: unknown,
): Promise<string> {
  const res = await admin.post("/api/v1/account/reauth", {
    headers: { [CSRF_HEADER_NAME]: adminCsrf() },
    data: { operation, target, intent, password: E2E_PASSWORD },
  });
  expect(res.status(), `reauth ${operation} → ${await res.text()}`).toBe(200);
  const { ticket } = (await res.json()) as { ticket: string };
  expect(ticket).toMatch(/^[0-9a-f]{64}$/);
  return ticket;
}

/** createNormalUser drives the production identity admin face: create a
 * LOCAL USER (role granted at create) and establish its local password.
 * Names are run-unique so reused harness instances never trip
 * ALREADY_EXISTS. Returns the loginName the UI signs in with. */
async function createNormalUser(): Promise<string> {
  const admin = await adminApi();
  try {
    const name = `e2e-user-${Date.now()}`;
    const createBody = { type: "USER", name, role: "USER" };
    const create = await admin.post("/api/v1/identity/accounts", {
      headers: {
        [CSRF_HEADER_NAME]: adminCsrf(),
        "X-Naslo-Reauth": await issueReauthTicket(admin, "identity.account.create", name, createBody),
      },
      data: createBody,
    });
    expect(create.status(), `create user → ${await create.text()}`).toBe(200);
    const { uid } = (await create.json()) as { uid: string };
    expect(uid).toMatch(/^usr-/);

    const credBody = { password: E2E_PASSWORD };
    const cred = await admin.post(`/api/v1/identity/accounts/${encodeURIComponent(uid)}/credential`, {
      headers: {
        [CSRF_HEADER_NAME]: adminCsrf(),
        "X-Naslo-Reauth": await issueReauthTicket(admin, "identity.account.credential_reset", uid, credBody),
      },
      data: credBody,
    });
    expect(cred.status(), `establish credential → ${await cred.text()}`).toBe(200);
    return name;
  } finally {
    await admin.dispose();
  }
}

/** Signs this session-less context in through the real login UI and waits
 * for the desktop the router mounts afterwards. */
async function uiLogin(page: Page, name: string): Promise<void> {
  await page.goto("/login");
  await expect(page.getByTestId("login-page")).toBeVisible();
  await page.getByTestId("login-name-input").fill(name);
  await page.getByTestId("login-password-input").fill(E2E_PASSWORD);
  await page.getByTestId("login-submit").click();
  // 成功登录的事实终点是桌面挂载(onAuthenticated → 路由探测 → desktop)。
  // login-success 框与路由导航竞速——导航先赢时它整个生命周期都不显形
  // (本 spec 首跑实证),钉它的可见性是把瞬态当契约;桌面到达即登录
  // 成功的持久事实。
  await expect(page.getByTestId("desktop")).toBeVisible({ timeout: 30_000 });
}

test("ordinary user ①: UI login lands on a desktop with no management entry and no manager chunk", async ({ page }) => {
  const name = await createNormalUser();
  const chunkFetches: string[] = [];
  const managerResponses: string[] = [];
  page.on("response", (res) => {
    if (/register-[^/]*\.js/.test(res.url())) chunkFetches.push(res.url());
    managerResponses.push(res.url());
  });

  await uiLogin(page, name);
  await page.waitForTimeout(SETTLE_MS);

  // Content entries enumerate; the management entries never exist (the
  // manager chunk is what registers them — skipped, never fetched; the
  // retired manager-settings launcher entry no longer exists at all,
  // naslo-occ4i).
  await page.getByTestId("launcher-button").click();
  await expect(page.getByTestId("launcher-app-files")).toBeVisible();
  await expect(page.getByTestId("launcher-app-dashboard")).toBeVisible();
  await expect(page.locator('[data-testid="launcher-app-network"]')).toHaveCount(0);
  // The manager notice renders only for unavailable/failed phases on an
  // admin session; an ordinary user's phase is "skipped" — nothing mounts.
  await expect(page.locator('[data-testid="manager-status-notice"]')).toHaveCount(0);

  // The observable role-gate outcome (managerUI.ts): the ROUTER's
  // capability refresh is role-agnostic (router.ts fires it on every path
  // into the desktop), but the loader's role gate answers "skipped"
  // before any import — no chunk fetch, no manager-plane traffic, the
  // canary global never appears.
  expect(chunkFetches, "the manager chunk must never be fetched for an ordinary user").toEqual([]);
  const managerPlane = managerResponses.filter((u) => u.includes("/api/v1/manager"));
  expect(managerPlane, "no manager-plane API traffic for an ordinary user").toEqual([]);
  const canary = await page.evaluate(
    () => (window as { __NASLO_MANAGER_MODULE__?: string }).__NASLO_MANAGER_MODULE__,
  );
  expect(canary).toBeUndefined();
});

test("ordinary user ②: management routes answer typed refusals; content faces work", async ({ page }) => {
  const name = await createNormalUser();
  await uiLogin(page, name);

  // page.request shares this session's cookie jar — the refusals below
  // are what THIS principal's session answers, not anonymous noise.
  const identity = await page.request.get("/api/v1/identity/accounts");
  expect(identity.status()).toBe(403);
  const identityBody = (await identity.json()) as { error?: { code?: string; message?: string } };
  expect(identityBody.error?.code).toBe("PERMISSION_DENIED");
  expect(identityBody.error?.message).toBe("identity: sensitive management requires the admin role");

  // The manager namespace mounts only the faces the harness carries
  // (naslo-mht4: no in-process alias folds the prefix back — the network
  // face is not mounted at all), so the honest answer is the
  // route-absence 404 — never a disguised HTML 200.
  const manager = await page.request.get("/api/v1/manager/network");
  expect(manager.status()).toBe(404);
  const managerBody = (await manager.json()) as { error?: { code?: string } };
  expect(managerBody.error?.code).toBe("NOT_FOUND");

  // Server side of the adminOnly axis: the capability list projects
  // permitted=false for this session's role.
  const caps = await page.request.get("/api/v1/capabilities");
  expect(caps.status()).toBe(200);
  const capsBody = (await caps.json()) as { modules?: Array<{ id: string; permitted?: boolean }> };
  expect(capsBody.modules?.find((m) => m.id === "manager")?.permitted).toBe(false);

  // Content faces: Files opens and lists its root; Dashboard opens with
  // its content rail — the session is a full content citizen.
  await page.getByTestId("launcher-button").click();
  await page.getByTestId("launcher-app-files").click();
  const filesWin = page.locator('.window[data-app-id="files"]');
  await expect(filesWin).toBeVisible();
  await expect(filesWin.locator('[data-testid^="files-list-"]').first()).toBeAttached();

  await page.getByTestId("launcher-button").click();
  await page.getByTestId("launcher-app-dashboard").click();
  const dashWin = page.locator('.window[data-app-id="dashboard"]');
  await expect(dashWin).toBeVisible();
  await expect(dashWin.locator('[data-testid="dashboard-shortcuts"]')).toBeVisible();
});
