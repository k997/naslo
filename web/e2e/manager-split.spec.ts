/*
 * Two-process browser leg (naslo-ousq): the REAL cmd/contentd
 * (-manager-url + service token) proxying to the REAL cmd/nas-manager —
 * the deployment form the managerproxy Go pins (internal/contentcore/
 * managerproxy_test.go) model with fakes, driven here over the actual
 * wire by the same dist the combined deployment serves.
 *
 * The manager proxy is NOT a harness artifact: this project's webServer
 * (manager-split-supervisor.sh) starts both production binaries, and
 * every face below is what a real deployment answers:
 *
 *   1. the manager lazy chunk loads and registers (canary + register-*.js
 *      fetch + launcher entries) — lazy-load and same-origin proxy on the
 *      two-process form;
 *   2. a REAL management read crosses the proxy (the standalone Network
 *      app renders the manager's own link observation);
 *   3. the storage coordination channel works end to end at browser level
 *      (naslo-8rsl/ca0d: the mounted spaces and topology faces serve the
 *      real — empty — projections through the proxy);
 *   4. the full storage/sharing product journey (naslo-rmmf, GAP-02
 *      acceptance) completes on the REAL two-process form: register an
 *      existing directory → create a shared folder → grant a user → open
 *      SMB, driven from the Web UI and cross-verified over the wire.
 *      Every write rides the authoritative Core /api/v1/roots* face (the
 *      Manager plane refuses folder writes with a typed UNSUPPORTED in
 *      production and never mounts its grants routes); the SMB binding
 *      rides the Manager protocol plane (real ledger + real render legs);
 *   5. killing the Manager process (pid file the supervisor publishes):
 *      the proxy answers the typed 503 SERVER_BUSY envelope, the Core
 *      content plane keeps serving, and the desktop's next mount folds
 *      the manager axis to the "unavailable" notice with the entries
 *      gone — the split-process failure contract, browser-level.
 *
 * Host dependency: the Network read executes the manager's real
 * observation channel (iproute2 on the host); a host without `ip`
 * answers a typed refusal and this leg fails honestly instead of
 * passing vacuously.
 *
 * Ordering: the manager-death test MUST stay last — it stops the shared
 * nas-manager for the whole project run (one worker per file, serial in
 * declaration order). Every earlier leg therefore runs against a live
 * two-process form.
 */
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { expect, test, type Page } from "@playwright/test";
import { managerSplitContentInstance, managerSplitManagerInstance } from "./instances.ts";
import { openManagerApp, openSettingsAdmin } from "./managerUI.ts";
import { E2E_PASSWORD } from "./global-setup.ts";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "../src/api/client.ts";

/** The supervisor publishes the nas-manager pid for the spec's stop leg
 * (script header: a missing pid file means the two-process form never
 * came up — fail loudly, never skip). */
const MANAGER_PID_FILE = join(
  dirname(managerSplitContentInstance.data),
  "nas-manager.pid",
);

/** Settle budget so a regression that DID fetch the manager chunk has a
 * window to show up in the response log (manager-core-only.spec.ts 同
 * 款;this file asserts the POSITIVE side of the same seam). */
const SETTLE_MS = 2_000;

/** Verbatim wire words (single sources: internal/contentcore/
 * managerproxy.go + internal/managercore/wiring.go). */
const MANAGER_UNREACHABLE_MESSAGE =
  "manager: the NAS manager is unreachable (it may be stopped; core content services are unaffected)";

/** Every response URL this worker's pages saw (beforeEach attaches the
 * listener before navigation; per-worker isolation keeps legs clean). */
const seenResponses: string[] = [];

test.beforeEach(async ({ page }) => {
  seenResponses.length = 0;
  page.on("response", (res) => {
    seenResponses.push(res.url());
  });
});

/** In-page GET with the browser's own cookie jar (the Secure-cookie
 * facts over the plain-loopback origin live in the browser, not in the
 * Node-side request fixture — this is also exactly the transport the
 * UI itself uses). Returns status + the typed envelope if one came. */
async function typedGet(
  page: Page,
  path: string,
): Promise<{ status: number; code?: string | undefined; message?: string | undefined }> {
  return page.evaluate(async (p) => {
    const res = await fetch(p, { credentials: "include" });
    let code: string | undefined;
    let message: string | undefined;
    try {
      const body = (await res.json()) as { error?: { code?: string; message?: string } };
      code = body.error?.code;
      message = body.error?.message;
    } catch {
      // non-JSON answer: the status alone is the fact
    }
    return { status: res.status, code, message };
  }, path);
}

/** In-page wire call with the browser's own cookie jar (same transport
 * the UI uses; the double-submit echo reads the app-shell-readable
 * naslo_csrf cookie — Chromium exempts Secure cookies on the localhost
 * plaintext origin, config.ts splitContentOrigin 注). Returns the status
 * plus the decoded body (typed envelope included) for cross-checks. */
async function wire(
  page: Page,
  method: string,
  path: string,
  body?: unknown,
  ifMatch?: string,
  extraHeaders?: Record<string, string>,
): Promise<{ status: number; json: unknown; text: string }> {
  return page.evaluate(
    async ({ method, path, body, ifMatch, extraHeaders, cookieName, headerName }) => {
      const csrf =
        document.cookie
          .split("; ")
          .find((c) => c.startsWith(`${cookieName}=`))
          ?.split("=")[1] ?? "";
      const headers: Record<string, string> = {
        "Content-Type": "application/json",
        [headerName]: csrf,
        ...(ifMatch !== undefined ? { "If-Match": ifMatch } : {}),
        ...(extraHeaders ?? {}),
      };
      const res = await fetch(path, {
        method,
        credentials: "include",
        headers,
        ...(body !== undefined ? { body: JSON.stringify(body) } : {}),
      });
      const text = await res.text();
      let json: unknown;
      try {
        json = text === "" ? undefined : (JSON.parse(text) as unknown);
      } catch {
        json = undefined;
      }
      return { status: res.status, json, text };
    },
    { method, path, body, ifMatch, extraHeaders, cookieName: CSRF_COOKIE_NAME, headerName: CSRF_HEADER_NAME },
  );
}

test("two-process ①: the manager chunk loads and registers over the real proxy", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByTestId("desktop")).toBeVisible();

  // The management tabs appear only after capability read → chunk import
  // → registration into the unified Settings host (managerUI helper owns
  // that wait).
  const settings = await openSettingsAdmin(page);
  await expect(settings).toBeVisible();

  await page.waitForTimeout(SETTLE_MS);
  const chunkFetches = seenResponses.filter((u) => /register-[^/]*\.js/.test(u));
  expect(chunkFetches.length, "the manager register chunk must be fetched on the two-process form").toBeGreaterThan(0);
  const canary = await page.evaluate(
    () => (window as { __NASLO_MANAGER_MODULE__?: string }).__NASLO_MANAGER_MODULE__,
  );
  expect(canary).toBe("naslo-manager-module");
  // The proxy saw real traffic: the settings host's manager-plane reads.
  expect(seenResponses.some((u) => u.includes("/api/v1/manager/"))).toBe(true);
});

test("two-process ②: a real management read crosses the same-origin proxy (Network app)", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByTestId("desktop")).toBeVisible();

  const network = await openManagerApp(page, "network");
  await expect(network).toBeVisible();

  // The manager's own link observation, proxied same-origin: at least the
  // loopback link is present on any host with iproute2 (host dependency,
  // file header). Per-source gaps (firewall ruleset reads ride the
  // nas-helper socket, absent on a plain dev host) render their own
  // honest source-errors block — a host fact, not this leg's assertion.
  await expect(network.getByTestId("network-observation")).toBeVisible();
  await expect(network.getByTestId("network-observed-at")).toBeVisible();
  await expect(network.getByTestId("network-links")).toBeVisible();
  expect(await network.getByTestId("network-link-row").count()).toBeGreaterThan(0);
});

test("two-process ③: mounted storage faces serve the real ledger and topology through the full chain", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByTestId("desktop")).toBeVisible();

  const settings = await openSettingsAdmin(page);
  await settings.getByTestId("settings-tab-storage").click();

  // naslo-8rsl mounted the Manager's storage faces: the spaces read crosses
  // the whole chain (browser → contentd same-origin proxy → manager face →
  // CoreClient service-token gate → Core ledger) and renders the REAL
  // (empty) ledger in place — a table, not a refusal, not fake data. This
  // is the browser-level proof that the split-process storage coordination
  // channel works end to end.
  await expect(settings.getByTestId("storage-spaces-list")).toBeVisible();
  await expect(settings.getByTestId("storage-spaces-empty")).toContainText("No storage spaces.");

  // naslo-ca0d mounted the topology face too (orchestration seam: domain
  // chain in Core, host legs via the manager): the aggregate renders the
  // real empty projection through the same chain — both storage read faces
  // are live on the two-process form. The still-absent management verbs
  // (plan/create-disk/destroy family) are typed-refused per verb, not
  // pinned here (face_storage_test pins their shapes).
  await expect(settings.getByTestId("storage-topology-summary")).toBeVisible();
  await expect(settings.getByTestId("storage-topology-fscount")).toHaveText("0");

  // The overview tab (core faces status/build/host + proxied services)
  // renders the wizard identity this instance was bootstrapped with —
  // the combined surface works on the two-process form.
  await settings.getByTestId("settings-tab-overview").click();
  await expect(settings.getByTestId("overview-identity-name")).toHaveText("e2e-nas");
  await expect(settings.getByTestId("overview-identity-hostname")).toBeVisible();
});

test("two-process ④: the full register → folder → grant → SMB journey over the Core write face (naslo-rmmf)", async ({ page }) => {
  test.setTimeout(300_000);
  await page.goto("/");
  await expect(page.getByTestId("desktop")).toBeVisible();

  const run = Date.now().toString(36);
  const hostDir = mkdtempSync(join(tmpdir(), "naslo-split-"));
  const spaceName = `journey-${run}`;
  const folderName = `docs-${run}`;
  let rootUid = "";
  let folderUid = "";
  let bindingUid = "";
  let grantSubject = "";
  let folderVersion = 0;

  const cleanup = async (): Promise<void> => {
    // Reverse the chain in the faces' precheck order (a manager binding
    // row blocks folder delete; a grant row blocks deregister). Best
    // effort with facts logged — the harness data dir is per-run.
    if (bindingUid !== "") {
      // Read-then-delete: the ledger row's version is the If-Match
      // baseline (the create's own version is not replayed from memory).
      const list = await wire(page, "GET", `/api/v1/manager/sharing/folders/${folderUid}/bindings`);
      const rows = (list.json as { bindings: Array<{ uid: string; entityVersion: number }> }).bindings;
      const row = rows.find((b) => b.uid === bindingUid);
      const del = await wire(
        page,
        "DELETE",
        `/api/v1/manager/sharing/folders/${folderUid}/bindings/${bindingUid}`,
        undefined,
        String(row?.entityVersion ?? 1),
      );
      console.log(`JOURNEY-CLEANUP binding ${bindingUid} → ${del.status} ${del.text.slice(0, 160)}`);
    }
    if (folderUid !== "" && folderVersion > 0) {
      const del = await wire(page, "DELETE", `/api/v1/roots/${rootUid}/folders/${folderUid}`, undefined, String(folderVersion));
      console.log(`JOURNEY-CLEANUP folder ${folderUid} → ${del.status} ${del.text.slice(0, 200)}`);
    }
    if (grantSubject !== "" && folderUid !== "") {
      // naslo-0fohz: the journey's grant is a FOLDER override — cleared on
      // the folder face (the folder delete below also drops the rows
      // server-side; this leg keeps the explicit wire evidence).
      const del = await wire(page, "DELETE", `/api/v1/roots/${rootUid}/folders/${folderUid}/grants/${grantSubject}`);
      console.log(`JOURNEY-CLEANUP folder grant ${grantSubject} → ${del.status}`);
    }
    if (rootUid !== "") {
      const del = await wire(page, "DELETE", `/api/v1/roots/${rootUid}`);
      console.log(`JOURNEY-CLEANUP root ${rootUid} → ${del.status} ${del.text.slice(0, 200)}`);
    }
    rmSync(hostDir, { recursive: true, force: true });
  };

  try {
    // — ① register an existing host directory, from the Web UI. —
    // naslo-q0k1t 存储单一入口:登记是创建面里「使用已有目录」目标的
    // 表单,不再是第二个入口按钮。
    const settings = await openSettingsAdmin(page);
    await settings.getByTestId("settings-tab-storage").click();
    await settings.getByTestId("storage-spaces-create").click();
    await settings.getByTestId("storage-create-goal").selectOption("EXISTING_DIRECTORY");
    await settings.getByTestId("storage-create-name").fill(spaceName);
    await settings.getByTestId("storage-create-path").fill(hostDir);
    await settings.getByTestId("storage-create-register").click();
    await expect(settings.getByTestId("storage-space-row", { hasText: spaceName })).toBeVisible();

    // Wire cross-check (Core fact face): the registered root is on
    // /api/v1/roots with the observed directory identity.
    const roots = await wire(page, "GET", "/api/v1/roots");
    expect(roots.status).toBe(200);
    const root = ((roots.json as { roots: Array<{ uid: string; name: string; path: string; provider: string }> }).roots)
      .find((r) => r.name === spaceName);
    expect(root, "the UI-registered root is on the Core face").toBeTruthy();
    expect(root?.path).toBe(hostDir);
    expect(root?.provider).toBe("fslocal");
    rootUid = root?.uid ?? "";
    expect(rootUid).toMatch(/^spc-/);
    // The manager observation plane sees the same Core-coordinated fact.
    const mgrSpaces = await wire(page, "GET", "/api/v1/manager/storage/spaces");
    expect(mgrSpaces.status).toBe(200);
    const mgrSeen = ((mgrSpaces.json as { spaces: Array<{ uid: string }> }).spaces).some((sp) => sp.uid === rootUid);
    expect(mgrSeen, "the manager plane serves the Core-coordinated space").toBe(true);

    // ③½ 建授权主体,先于打开 sharing 详情(naslo-6tbiy):选择器目录
    // 首拉挂在详情打开的自动加载上(naslo-g30og),先建人再开详情。
    // The subject is a real principal created through the production
    // identity admin face (reauth ticket → create, the same wire path the
    // grant leg drives).
    const reauth = await wire(page, "POST", "/api/v1/account/reauth", {
      operation: "identity.account.create",
      target: `journey-user-${run}`,
      intent: { type: "USER", name: `journey-user-${run}`, role: "USER" },
      password: E2E_PASSWORD,
    });
    expect(reauth.status, `reauth → ${reauth.text.slice(0, 200)}`).toBe(200);
    const ticket = (reauth.json as { ticket: string }).ticket;
    const created = await wire(
      page,
      "POST",
      "/api/v1/identity/accounts",
      { type: "USER", name: `journey-user-${run}`, role: "USER" },
      undefined,
      { "X-Naslo-Reauth": ticket },
    );
    expect(created.status, `create user → ${created.text.slice(0, 200)}`).toBe(200);
    grantSubject = (created.json as { uid: string }).uid;
    expect(grantSubject).toMatch(/^usr-/);


    // — ② create the shared folder, from the Web UI (the Core fact
    // face is the authoritative write; the manager plane refuses it in
    // production with a typed UNSUPPORTED that points here). —
    await settings.getByTestId("settings-tab-sharing").click();
    await settings.getByTestId("sharing-import-open").click();
    await expect(settings.getByTestId("sharing-import-submit")).toBeEnabled();
    await settings.getByTestId("sharing-import-name").fill(folderName);
    await settings.getByTestId("sharing-import-space").selectOption({ label: `${spaceName} (Managed)` });
    await settings.getByTestId("sharing-import-path").fill(folderName);
    await settings.getByTestId("sharing-import-submit").click();
    await expect(settings.getByTestId("sharing-folder-name")).toHaveText(folderName);

    const folders = await wire(page, "GET", `/api/v1/roots/${rootUid}/folders`);
    expect(folders.status).toBe(200);
    const folder = ((folders.json as { folders: Array<{ uid: string; path: string; entityVersion: number }> }).folders)
      .find((f) => f.path === folderName);
    expect(folder, "the UI-created folder is on the Core fact face").toBeTruthy();
    folderUid = folder?.uid ?? "";
    folderVersion = folder?.entityVersion ?? 0;
    expect(folderUid).toMatch(/^shf-/);
    // The manager observation plane reads the same Core-written fact.
    const mgrFolders = await wire(page, "GET", "/api/v1/manager/sharing/folders");
    expect(mgrFolders.status).toBe(200);
    const mgrFolder = ((mgrFolders.json as { folders: Array<{ uid: string; status: string }> }).folders)
      .find((f) => f.uid === folderUid);
    expect(mgrFolder?.status, "the manager plane serves the Core folder fact").toBe("Active");

    // The sharing detail's ACCESS MATRIX (naslo-0fohz folder grants over
    // the Core face): lazy load → pick the subject (naslo-0jxys uid
    // internalization — by name; the uid stays on data-subject, the
    // default access RW) → set → the matrix row renders, and the wire
    // cross-check reads the FOLDER grants face.
    // 详情打开即自动加载授权(naslo-g30og,同 core-only 旅程的对齐,
    // naslo-6tbiy):直接等空态落地,动词位由 sharingView 单测钉。
    await expect(settings.getByTestId("sharing-grants-empty")).toBeVisible({ timeout: 30_000 });
    const pickerRow = settings.locator('[data-testid^="sharing-grant-principal-row-"]', {
      hasText: "journey-user-",
    });
    await pickerRow.locator("input").check();
    await settings.getByTestId("sharing-grant-submit").click();
    const matrixRow = settings.getByTestId("sharing-access-row", { hasText: "journey-user-" });
    await expect(matrixRow).toBeVisible();
    expect(await matrixRow.getAttribute("data-subject")).toBe(grantSubject);
    expect(await matrixRow.getAttribute("data-effective")).toBe("RW");
    const folderGrants = await wire(page, "GET", `/api/v1/roots/${rootUid}/folders/${folderUid}/grants`);
    expect(folderGrants.status).toBe(200);
    const folderGrantRows = (folderGrants.json as { grants: Array<{ subject: string; access: string }> }).grants;
    expect(folderGrantRows.map((g) => g.subject)).toContain(grantSubject);
    expect(folderGrantRows.find((g) => g.subject === grantSubject)?.access).toBe("RW");

    // — ④ open SMB, from the Web UI (the Manager protocol plane: real
    // ledger insert + real render legs). The create answers 201 when the
    // host's render legs converge; a host without a converging SMB face
    // answers a typed envelope — the ledger row lands either way (the
    // render failure never rolls the fact back), so the row is the pin. —
    // naslo-8rwsk uid internalization: protocol SELECT over registered
    // instances; semantics folded under the advanced disclosure.
    await settings.getByTestId("sharing-binding-protocol").selectOption({ label: "SMB" });
    await settings.getByTestId("sharing-binding-sharename").fill(folderName);
    await settings.locator('[data-testid="sharing-binding-advanced"] > summary').click();
    await settings.getByTestId("sharing-binding-semantics").selectOption("NATIVE");
    await settings.getByTestId("sharing-binding-submit").click();
    // Wait for the create to settle on EITHER outcome before the wire
    // read: the ledger insert lands before the render legs converge (a
    // host whose SMB face does not converge answers a typed envelope
    // AFTER the row lands — the fact never rolls back), so the UI shows
    // the row or the refusal once the request completes.
    await expect(
      settings
        .getByTestId("sharing-binding-row")
        .or(settings.getByTestId("sharing-binding-error-message"))
        .first(),
    ).toBeVisible({ timeout: 60_000 });
    const bindings = await wire(page, "GET", `/api/v1/manager/sharing/folders/${folderUid}/bindings`);
    expect(bindings.status).toBe(200);
    const bindingList = (bindings.json as { bindings: Array<{ uid: string; protocol: string; shareName: string; status: string }> }).bindings;
    const smb = bindingList.find((b) => b.protocol === "SMB");
    expect(smb, "the SMB binding landed on the real manager ledger").toBeTruthy();
    expect(smb?.shareName).toBe(folderName);
    bindingUid = smb?.uid ?? "";
    expect(bindingUid).toMatch(/^shb-/);
    console.log(`JOURNEY smb binding ${bindingUid} status=${smb?.status ?? "?"}`);
    // The UI's own bindings list was read when the detail opened (before
    // the create) and the failed-create path does not re-read it — the
    // wire read above is the ledger pin; the refusal the UI rendered is
    // the typed render-leg outcome (host fact, logged by the wait).

    // — ⑤ update the folder over the Core face (PUT + If-Match, the verb
    // the manager refusal points at): read-only flips, version advances. —
    const updated = await wire(
      page,
      "PUT",
      `/api/v1/roots/${rootUid}/folders/${folderUid}`,
      { name: folderName, path: folderName, readOnly: true, protocolHidden: false, uiHidden: false },
      String(folderVersion),
    );
    expect(updated.status, `folder update → ${updated.text.slice(0, 200)}`).toBe(200);
    const updatedView = updated.json as { readOnly: boolean; entityVersion: number };
    expect(updatedView.readOnly).toBe(true);
    expect(updatedView.entityVersion).toBe(folderVersion + 1);
    folderVersion = updatedView.entityVersion;
  } finally {
    await cleanup();
  }
});

test("two-process ⑤: Manager down — typed 503 through the proxy, Core unaffected, next mount folds to unavailable", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByTestId("desktop")).toBeVisible();

  // Stop the real Manager process (supervisor-published pid). SIGTERM is
  // its own graceful-shutdown path; the proxy discovers the closed
  // connection on the next forwarded request.
  const pid = Number.parseInt(readFileSync(MANAGER_PID_FILE, "utf8").trim(), 10);
  expect(Number.isInteger(pid) && pid > 0, `manager pid file ${MANAGER_PID_FILE} shape`).toBe(true);
  process.kill(pid, "SIGTERM");

  // The proxied read answers the typed SERVER_BUSY envelope, verbatim.
  await expect
    .poll(async () => typedGet(page, "/api/v1/manager/network"), {
      message: "the proxy must answer typed SERVER_BUSY once the manager is down",
      timeout: 30_000,
    })
    .toEqual({ status: 503, code: "SERVER_BUSY", message: MANAGER_UNREACHABLE_MESSAGE });

  // The Core content plane is unaffected: login-plane reads and the
  // status face answer on the same session, same origin.
  expect((await typedGet(page, "/api/v1/status")).status).toBe(200);
  expect((await typedGet(page, "/api/v1/capabilities")).status).toBe(200);

  // The capabilities axis folds within the probe's short TTL cache
  // (managerProbeTTL, internal/contentcore/managerproxy.go — cached true
  // stays visible up to 3s after the stop): poll until the honest false.
  await expect
    .poll(
      async () => {
        const caps = await page.evaluate(async () => {
          const res = await fetch("/api/v1/capabilities", { credentials: "include" });
          const body = (await res.json()) as { modules?: Array<{ id: string; available?: boolean }> };
          return body.modules?.find((m) => m.id === "manager")?.available;
        });
        return caps;
      },
      { message: "manager available must fold to false after the probe TTL", timeout: 20_000 },
    )
    .toBe(false);

  // Next desktop mount: the capability axis folds — manager entries are
  // pruned and the top-bar notice renders the "unavailable" shape, while
  // the content home keeps working (split-process failure contract,
  // shell/managerUI.ts failure paths at browser level).
  await page.reload();
  await expect(page.getByTestId("desktop")).toBeVisible();
  await expect(page.getByTestId("manager-status-notice")).toBeVisible();
  await expect(page.locator('[data-testid="launcher-app-network"]')).toHaveCount(0);

  await page.getByTestId("launcher-button").click();
  await page.getByTestId("launcher-app-dashboard").click();
  const win = page.locator('.window[data-app-id="dashboard"]');
  await expect(win).toBeVisible();
  await expect(win.locator('[data-testid="dashboard-shortcuts"]')).toBeVisible();

  // The pid file name documents the instance group for the failure report.
  expect(managerSplitManagerInstance.addr).toMatch(/^127\.0\.0\.1:\d+$/);
});
