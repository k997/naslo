/*
 * Manager-module absence legs (naslo-rpjx Phase 3, single-build ruling) —
 * the Core-only deployment acceptance over the SAME dist the combined
 * deployment serves (this project's harness runs with -no-manager: the
 * capabilities face reports no manager row and the /api/v1/manager
 * namespace is not mounted — the prefix answers the route-level typed
 * 404).
 *
 * Pinned here, browser-level:
 *   1. the desktop renders with NO manager launcher entries (network)
 *      and no manager-status chip — admin included; the unified Settings
 *      host (naslo-occ4i) carries NO management tabs here either;
 *   2. the manager lazy chunk is never fetched (no register-*.js
 *      response, no /api/v1/manager/ request) and its canary global
 *      never appears — Core-only executes zero manager module code;
 *   3. the content faces keep working (Dashboard opens; its
 *      management-plane storage/network glance blocks are absent);
 *   4. the manager API prefix answers the typed 404 envelope — absent,
 *      not 401/403 (route-level absence, routeprobe's Go-side pin
 *      mirrored at the wire);
 *   5. the Core-only storage journey (naslo-rmmf): the native
 *      /api/v1/roots* face registers an existing directory, creates a
 *      shared folder and grants a user over the wire — the Core-only
 *      deployment form's first-storage path;
 *   6. the Core-only storage journey FROM THE WEB (naslo-e5td; unified
 *      host naslo-occ4i): the Settings app's Storage tab — ALWAYS present
 *      for an admin now, mounting the Core roots face here because the
 *      manager chunk never contributes — drives the same register →
 *      folder → grant chain through the UI, each step asserted on the
 *      wire.
 *
 * The admin/combined-deployment legs live in apps.spec.ts /
 * storage-sharing.spec.ts / fbsv-hover-timeline.spec.ts over the
 * desktop instance (this file's project pins ONLY the absence side).
 */
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { expect, test, type APIRequestContext } from "@playwright/test";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "../src/api/client.ts";

/** Settle budget was removed (naslo-iph9t): negative assertions now anchor
 * on deterministic behavior boundaries (the launcher walk + the visible
 * content entries from the same capabilities read) instead of a fixed
 * wall-clock wait that neither proves the trigger surface was walked nor
 * bounds late-fetch regression shapes. */

/** Every response URL this worker's pages saw (beforeEach attaches the
 * listener before navigation; per-worker isolation keeps legs clean). */
const managerPlaneResponses: string[] = [];

test.beforeEach(async ({ page }) => {
  managerPlaneResponses.length = 0;
  page.on("response", (res) => {
    managerPlaneResponses.push(res.url());
  });
  await page.goto("/");
  await expect(page.getByTestId("desktop")).toBeVisible();
});

test("naslo-rpjx core-only ①: no manager launcher entries, no status chip", async ({ page }) => {
  // naslo-iph9t:负断言锚在确定性行为边界之后——launcher 条目(含缺席
  // 的管理条目)与 files 条目渲染自同一次 capabilities 读、同一渲染批;
  // files 可见即该批已落,管理条目若被回归渲染此刻必已在场。裸 2s
  // sleep 既不充分(迟到形态恒绿)也不必要。
  await page.getByTestId("launcher-button").click();
  await expect(page.getByTestId("launcher-app-files")).toBeVisible();
  await expect(page.locator('[data-testid="launcher-app-network"]')).toHaveCount(0);
  // The top-bar failure chip is an admin fact about an INSTALLED manager —
  // on a deployment without one it stays mounted-but-empty (its notice
  // never renders). Assert the NOTICE is absent, not the hidden shell.
  await expect(page.locator('[data-testid="manager-status-notice"]')).toHaveCount(0);
});

test("naslo-rpjx core-only ②: the manager chunk never loads, the canary stays absent", async ({ page }) => {
  // naslo-iph9t:先走过会触发拉取的产品路径——开 launcher 并等到内容
  // 条目渲染(正向就绪信号);管理懒 chunk 的任何 import() 会在同一
  // 渲染批内发起并进入响应日志,之后零流量负断言才有「已走过全部触
  // 发面」的证明力(修前:零用户动作+固定 2s sleep,>2s 或需触发的
  // 回归形态恒绿)。
  await page.getByTestId("launcher-button").click();
  await expect(page.getByTestId("launcher-app-files")).toBeVisible();
  const chunkFetches = managerPlaneResponses.filter((u) => /register-[^/]*\.js/.test(u));
  expect(chunkFetches, "no manager register chunk may be fetched on a core-only deployment").toEqual([]);
  const apiFetches = managerPlaneResponses.filter((u) => u.includes("/api/v1/manager"));
  expect(apiFetches, "no manager-plane API call may happen on a core-only deployment").toEqual([]);
  const canary = await page.evaluate(
    () => (window as { __NASLO_MANAGER_MODULE__?: string }).__NASLO_MANAGER_MODULE__,
  );
  expect(canary).toBeUndefined();
});

test("naslo-rpjx core-only ③: content faces work — Dashboard is the content home without the management glance blocks", async ({ page }) => {
  await page.getByTestId("launcher-button").click();
  await page.getByTestId("launcher-app-dashboard").click();
  const win = page.locator('.window[data-app-id="dashboard"]');
  await expect(win).toBeVisible();
  // The §5 storage/network glance blocks are management-plane data —
  // absent without a usable manager module (dashboard gating leg).
  await expect(win.locator('[data-testid="dashboard-storage"]')).toHaveCount(0);
  await expect(win.locator('[data-testid="dashboard-network"]')).toHaveCount(0);
  // The content rail stays.
  await expect(win.locator('[data-testid="dashboard-shortcuts"]')).toBeVisible();
});

test("naslo-rpjx core-only ④: the manager API prefix answers the typed 404 envelope", async ({ request }) => {
  const res = await request.get("/api/v1/manager/network");
  expect(res.status()).toBe(404);
  const body = (await res.json()) as { error?: { code?: string } };
  expect(body.error?.code).toBe("NOT_FOUND");
});

/** naslo-7unim: the wizard state document on a Core-only deployment names
 * exactly the steps this deployment cannot honour (arch §13「网络、存储池、
 * 协议共享及其他高权限设置仅在启用 Manager 时出现」). naslo-w7pju 部署
 * 矩阵:timezone/network 回归为 manager 条件步——core-only 裁剪它们。
 * naslo-q0k1t 存储单一入口:storageSpace 不再裁剪(入口在一切形态在场,
 * 形状由 managerPlane 投影表达)。
 *
 * storage is NOT asserted here: this harness injects a canned storage
 * prober (cmd/nasd-e2e/harness.go), so discovery IS wired in this process
 * and the step is legitimately available. The production contentd
 * assembly injects no prober, and the Go-side pin
 * (setup_test.go TestStateProjectsUnavailableSteps) covers that shape. */
test("naslo-7unim core-only ④b: the wizard state names the unavailable steps (timezone/network manager-conditional, naslo-w7pju)", async ({ request }) => {
  const res = await request.get("/api/v1/setup");
  expect(res.status(), await res.text()).toBe(200);
  const state = (await res.json()) as { unavailableSteps?: string[]; completed: boolean };
  expect(state.completed).toBe(true); // global-setup ran the wizard to completion
  expect(state.unavailableSteps).toEqual(["timezone", "network", "users"]);
  expect((state as { managerPlane?: boolean }).managerPlane).toBe(false);
});

/** csrfEcho reads the app-shell-readable naslo_csrf cookie out of the
 * fixture's jar (storage-sharing.spec.ts 同款;the double-submit half the
 * Go CSRFMiddleware requires on unsafe methods). */
async function csrfEcho(req: APIRequestContext): Promise<Record<string, string>> {
  const state = await req.storageState();
  const csrf = state.cookies.find((c) => c.name === CSRF_COOKIE_NAME)?.value;
  if (csrf === undefined) {
    throw new Error(`core-only journey: no ${CSRF_COOKIE_NAME} cookie in storageState`);
  }
  return { [CSRF_HEADER_NAME]: csrf };
}

test("naslo-rmmf core-only ⑤: the Core-only storage journey — register → folder → grant over the native roots face", async ({ request }) => {
  test.setTimeout(60_000);
  // The Core-only deployment form (arch §13「仅 Core 亦是完整有效部署
  // 形态」) now has a real first-storage path: contentd serves the
  // authoritative /api/v1/roots* face natively (the harness mounts the
  // same assembly surface production does, naslo-rmmf). This leg drives
  // that face over the wire — the API-level journey is pinned here; the
  // same chain driven from the Web (the core Settings' capability-gated
  // Storage tab) is leg ⑥ below (naslo-e5td).
  const hostDir = mkdtempSync(join(tmpdir(), "naslo-core-only-"));
  const run = Date.now().toString(36);
  const spaceName = `coreonly-${run}`;
  const folderName = `docs-${run}`;
  let rootUid = "";
  let folderVersion = 0;
  try {
    // ① register an existing host directory (write-before observation is
    // server-side: the directory exists, absolute, is a directory).
    const reg = await request.post("/api/v1/roots", {
      headers: await csrfEcho(request),
      data: { name: spaceName, path: hostDir },
    });
    expect(reg.status(), `register → ${await reg.text()}`).toBe(201);
    const root = (await reg.json()) as { uid: string; name: string; path: string; provider: string; status: string };
    expect(root.path).toBe(hostDir);
    expect(root.provider).toBe("fslocal");
    expect(root.status).toBe("Managed");
    rootUid = root.uid;
    expect(rootUid).toMatch(/^spc-/);
    // Cross-check: the listing carries the registered root (写后必观察).
    const roots = await request.get("/api/v1/roots");
    expect(roots.status()).toBe(200);
    const rootList = (await roots.json()) as { roots: Array<{ uid: string; name: string }> };
    expect(rootList.roots.some((r) => r.uid === rootUid && r.name === spaceName)).toBe(true);

    // ② create a shared folder under it (the Core fact face).
    const mk = await request.post(`/api/v1/roots/${rootUid}/folders`, {
      headers: await csrfEcho(request),
      data: { name: folderName, path: folderName, readOnly: false, protocolHidden: false, uiHidden: false },
    });
    expect(mk.status(), `folder create → ${await mk.text()}`).toBe(201);
    const folder = (await mk.json()) as { uid: string; path: string; entityVersion: number };
    expect(folder.path).toBe(folderName);
    folderVersion = folder.entityVersion;
    const folders = await request.get(`/api/v1/roots/${rootUid}/folders`);
    expect(folders.status()).toBe(200);
    const folderList = (await folders.json()) as { folders: Array<{ uid: string; path: string }> };
    expect(folderList.folders.some((f) => f.uid === folder.uid)).toBe(true);

    // ③ grant a user. The subject is a real principal created through the
    // production identity admin face (reauth ticket → create, the same
    // wire path normal-user.spec.ts drives).
    const reauth = await request.post("/api/v1/account/reauth", {
      headers: await csrfEcho(request),
      data: {
        operation: "identity.account.create",
        target: `coreonly-user-${run}`,
        intent: { type: "USER", name: `coreonly-user-${run}`, role: "USER" },
        password: "e2e-smoke-password",
      },
    });
    expect(reauth.status(), `reauth → ${await reauth.text()}`).toBe(200);
    const ticket = ((await reauth.json()) as { ticket: string }).ticket;
    const created = await request.post("/api/v1/identity/accounts", {
      headers: { ...(await csrfEcho(request)), "X-Naslo-Reauth": ticket },
      data: { type: "USER", name: `coreonly-user-${run}`, role: "USER" },
    });
    expect(created.status(), `create user → ${await created.text()}`).toBe(200);
    const subject = ((await created.json()) as { uid: string }).uid;
    expect(subject).toMatch(/^usr-/);

    const grant = await request.post(`/api/v1/roots/${rootUid}/grants`, {
      headers: await csrfEcho(request),
      data: { subject },
    });
    expect(grant.status(), `grant → ${await grant.text()}`).toBe(201);
    const grants = await request.get(`/api/v1/roots/${rootUid}/grants`);
    expect(grants.status()).toBe(200);
    const grantBody = (await grants.json()) as { grants: Array<{ subject: string }>; inherited: unknown[] };
    expect(grantBody.grants.map((g) => g.subject)).toContain(subject);
    expect(grantBody.inherited).toEqual([]);

    // The SMB leg is honestly absent on this deployment form: the manager
    // protocol plane is not mounted (route-level typed 404), so no
    // binding can be opened — absent, not a disguised failure.
    const mgrBindings = await request.get("/api/v1/manager/sharing/folders");
    expect(mgrBindings.status()).toBe(404);

    // Cleanup reverses the chain in precheck order (a grant row blocks
    // deregistration).
    const revoke = await request.delete(`/api/v1/roots/${rootUid}/grants/${subject}`, {
      headers: await csrfEcho(request),
    });
    expect(revoke.status()).toBe(204);
    const del = await request.delete(`/api/v1/roots/${rootUid}/folders/${folder.uid}`, {
      headers: { ...(await csrfEcho(request)), "If-Match": String(folderVersion) },
    });
    expect(del.status(), `folder delete → ${await del.text()}`).toBe(204);
    const dereg = await request.delete(`/api/v1/roots/${rootUid}`, { headers: await csrfEcho(request) });
    expect(dereg.status(), `deregister → ${await dereg.text()}`).toBe(204);
  } finally {
    rmSync(hostDir, { recursive: true, force: true });
  }
});

/** naslo-e5td: the Core-only storage journey driven FROM THE WEB. The
 * core Settings app's Storage tab is capability-gated — it renders only
 * because this deployment reports no installed manager — and it hosts the
 * Core /api/v1/roots* face (register → folder → grant) that leg ⑤ drives
 * over the wire. The journey below does the same chain through the UI and
 * asserts every step on the wire (response recorder + the API cross-check),
 * so a UI-only regression (dead control, wrong body, missing re-read) fails
 * here instead of shipping. */
test("naslo-e5td core-only ⑥: the Web storage journey — Settings → Storage tab → register → folder → grant", async ({ page, request }) => {
  test.setTimeout(240_000);
  // Wire recorder: every /api/v1/roots* response this page's UI produced.
  const rootsResponses: { url: string; status: number; method: string }[] = [];
  page.on("response", (res) => {
    const url = res.url();
    if (url.includes("/api/v1/roots")) {
      rootsResponses.push({ url, status: res.status(), method: res.request().method() });
    }
  });

  const hostDir = mkdtempSync(join(tmpdir(), "naslo-core-only-web-"));
  const run = Date.now().toString(36);
  const spaceName = `coreonlyweb-${run}`;
  const folderName = `docs-${run}`;
  let rootUid = "";
  let folderUid = "";
  let folderVersion = 0;
  try {
    // ① open the unified Settings host and its Storage tab (always
    // present for an admin; on this deployment it mounts the Core roots
    // face — no manager chunk exists to contribute the full plane).
    await page.getByTestId("launcher-button").click();
    await page.getByTestId("launcher-app-settings").click();
    const settings = page.locator('.window[data-app-id="settings"]');
    await expect(settings).toBeVisible();
    await settings.getByTestId("settings-tab-storage").click();
    await expect(settings.getByTestId("core-storage-header")).toBeVisible();

    // ② register a host temp dir through the UI (the register form posts
    // {name, path} verbatim; the write-before observation is server-side).
    await settings.getByTestId("core-storage-register").click();
    await settings.getByTestId("core-storage-register-name").fill(spaceName);
    await settings.getByTestId("core-storage-register-path").fill(hostDir);
    await settings.getByTestId("core-storage-register-submit").click();
    const row = settings.locator('[data-testid="core-storage-row"]', { hasText: spaceName });
    await expect(row).toBeVisible();
    const reg = rootsResponses.find((r) => r.method === "POST" && r.url.endsWith("/api/v1/roots"));
    expect(reg, "the register POST happened").toBeTruthy();
    expect(reg!.status, `register → ${reg!.status}`).toBe(201);
    rootUid = (await row.getAttribute("data-root-uid")) as string;
    expect(rootUid).toMatch(/^spc-/);

    // ③½ 建授权主体,先于打开详情(naslo-6tbiy):授权选择器的目录首拉
    // 挂在详情打开的自动加载上(naslo-g30og),详情打开后才经 API 建的
    // 用户不会再进选择器——先建人,再开详情,首拉即含。
    // ④ grant a user. The subject is a real principal created through the
    // production identity admin face (reauth ticket → create, the same
    // wire path leg ⑤ drives), then granted through the UI.
    const reauth = await request.post("/api/v1/account/reauth", {
      headers: await csrfEcho(request),
      data: {
        operation: "identity.account.create",
        target: `coreonlyweb-user-${run}`,
        intent: { type: "USER", name: `coreonlyweb-user-${run}`, role: "USER" },
        password: "e2e-smoke-password",
      },
    });
    expect(reauth.status(), `reauth → ${await reauth.text()}`).toBe(200);
    const ticket = ((await reauth.json()) as { ticket: string }).ticket;
    const created = await request.post("/api/v1/identity/accounts", {
      headers: { ...(await csrfEcho(request)), "X-Naslo-Reauth": ticket },
      data: { type: "USER", name: `coreonlyweb-user-${run}`, role: "USER" },
    });
    expect(created.status(), `create user → ${await created.text()}`).toBe(200);
    const subject = ((await created.json()) as { uid: string }).uid;
    expect(subject).toMatch(/^usr-/);


    // ③ open the root and create a shared folder (the create carries the
    // product bits; all three default off on this form).
    await row.click();
    await expect(settings.getByTestId("core-storage-detail-name")).toHaveText(spaceName);
    await settings.getByTestId("core-storage-folder-create").click();
    await settings.getByTestId("core-storage-folder-create-name").fill(folderName);
    await settings.getByTestId("core-storage-folder-create-path").fill(folderName);
    await settings.getByTestId("core-storage-folder-create-submit").click();
    const folderRow = settings.locator('[data-testid="core-storage-folder-row"]', { hasText: folderName });
    await expect(folderRow).toBeVisible();
    const mk = rootsResponses.find((r) => r.method === "POST" && r.url.includes("/folders"));
    expect(mk, "the folder create POST happened").toBeTruthy();
    expect(mk!.status, `folder create → ${mk!.status}`).toBe(201);
    folderUid = (await folderRow.getAttribute("data-folder-uid")) as string;
    folderVersion = Number(await folderRow.getAttribute("data-entity-version"));

    // 详情打开即自动加载授权(naslo-g30og:动词只在不被拒时作为重试位
    // 渲染)——慢机上自动加载在途,直接等空态落地(naslo-6tbiy 对齐现
    // 行为;拒绝位动词由 coreStorageView 单测钉)。
    await expect(settings.getByTestId("core-storage-grants-empty")).toBeVisible({ timeout: 30_000 });
    // naslo-0jxys uid internalization: the subject is PICKED by name from
    // the principal picker (the uid stays on the row's data-subject).
    const userRow = settings.locator('[data-testid^="core-storage-grant-principal-row-"]', {
      hasText: `coreonlyweb-user-${run}`,
    });
    await userRow.locator("input").check();
    await settings.getByTestId("core-storage-grant-submit").click();
    await expect(
      settings.locator('[data-testid="core-storage-grant-row"]', { hasText: `coreonlyweb-user-${run}` }),
    ).toBeVisible();
    expect(
      await settings.locator('[data-testid="core-storage-grant-row"]', {
        hasText: `coreonlyweb-user-${run}`,
      }).getAttribute("data-subject"),
    ).toBe(subject);
    const grant = rootsResponses.find((r) => r.method === "POST" && r.url.includes("/grants"));
    expect(grant, "the grant POST happened").toBeTruthy();
    expect(grant!.status, `grant → ${grant!.status}`).toBe(201);

    // ⑤ the bindings section is the honest scope note — the Manager
    // protocol plane is absent on this deployment form (no dead control).
    await expect(settings.getByTestId("core-storage-bindings-scope")).toBeVisible();

    // ⑥ 双证: the UI-made chain is real on the wire — the registered root,
    // the shared folder and the grant row all answer over the API.
    const roots = await request.get("/api/v1/roots");
    expect(roots.status()).toBe(200);
    const rootList = (await roots.json()) as { roots: Array<{ uid: string; name: string }> };
    expect(rootList.roots.some((r) => r.uid === rootUid && r.name === spaceName)).toBe(true);
    const folders = await request.get(`/api/v1/roots/${rootUid}/folders`);
    expect(folders.status()).toBe(200);
    const folderList = (await folders.json()) as { folders: Array<{ uid: string; path: string }> };
    expect(folderList.folders.some((f) => f.uid === folderUid && f.path === folderName)).toBe(true);
    const grants = await request.get(`/api/v1/roots/${rootUid}/grants`);
    expect(grants.status()).toBe(200);
    const grantBody = (await grants.json()) as { grants: Array<{ subject: string }>; inherited: unknown[] };
    expect(grantBody.grants.map((g) => g.subject)).toContain(subject);
    expect(grantBody.inherited).toEqual([]);

    // Cleanup reverses the chain in precheck order (a grant row blocks
    // deregistration).
    const revoke = await request.delete(`/api/v1/roots/${rootUid}/grants/${subject}`, {
      headers: await csrfEcho(request),
    });
    expect(revoke.status()).toBe(204);
    const del = await request.delete(`/api/v1/roots/${rootUid}/folders/${folderUid}`, {
      headers: { ...(await csrfEcho(request)), "If-Match": String(folderVersion) },
    });
    expect(del.status(), `folder delete → ${await del.text()}`).toBe(204);
    const dereg = await request.delete(`/api/v1/roots/${rootUid}`, { headers: await csrfEcho(request) });
    expect(dereg.status(), `deregister → ${await dereg.text()}`).toBe(204);
  } finally {
    rmSync(hostDir, { recursive: true, force: true });
  }
});
