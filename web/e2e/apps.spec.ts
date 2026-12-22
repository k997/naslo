/*
 * Apps management e2e leg (naslo-4kl, real backend cmd/nasd-e2e).
 *
 * Scope honesty (the harness contract, cmd/nasd-e2e/appswiring.go header):
 * the harness mounts the apps LIFECYCLE subtree only under
 * NASLO_E2E_APPS=1 (docker required); the catalog faces (list/sources/
 * install) are not part of the harness, and there is no HTTP route that
 * mints an app. The full product chain — install → start → logs →
 * upgrade → stop → uninstall → delete-data over the REAL engine — is
 * pinned by the Go harness leg (cmd/nasd-e2e/apps_leg_test.go, real
 * docker), and the UI write loops by the component tests
 * (settingsApp/appsView.test.ts over the pinned api client). THIS spec
 * pins what only the wired-up UI + real backend can show:
 *
 *   1. the Apps tab exists and consumes the list face; where the list
 *      face is absent (harness), the view renders the transport refusal
 *      in place and invents NO rows (缺席语义维持诚实 — the absence is
 *      presented, never faked);
 *   2. a lifecycle-face probe discriminates the two harness worlds;
 *      the mounted world additionally re-proves over the wire that the
 *      lifecycle route answers typed.
 *
 * Discriminator history: originally the absent world answered Go's
 * default plain-text 404, so "typed NOT_FOUND envelope" meant "mounted"
 * and the plain-text shape collapsed client-side to the stable INTERNAL
 * refusal. naslo-698z (internal/assembly/mux.go handleAPIV1NotFound,
 * wire literal pinned in mux_test.go apiV1NotFoundBody) replaced that
 * plain-text 404 with the honest typed fallback envelope
 * {"error":{"code":"NOT_FOUND","message":"naslo: no route is mounted
 * under /api/v1"}} — so BOTH worlds now answer typed NOT_FOUND on the
 * probe path (absent: the namespace fallback; mounted: the GET
 * /api/v1/apps/{uid} handler's own refusal for an unknown uid — the apps
 * faces live under the /api/v1/manager/* namespace since naslo-mht4, so
 * the probe path carries the manager prefix). The
 * discriminator is now the fallback's verbatim MESSAGE, and the
 * honest-absence refusal the view must render is the typed NOT_FOUND
 * verbatim (client renders `Refused: ${code} — ${message}`,
 * web/src/ui/refusal.ts) — this file's earlier INTERNAL expectation and
 * envelope-only discriminator predate naslo-698z and were updated to the
 * product's current wire shape, not to make a red suite green: the
 * typed-route-absence envelope IS the adjudicated honest absence
 * (6d23fc1).
 *
 * State contract: self-gating on the face probe; runs green in both
 * harness modes (default and NASLO_E2E_APPS=1).
 */
import { expect, test, type APIRequestContext, type Locator, type Page } from "@playwright/test";
// naslo-rpjx Phase 3: the apps tab is a manager-plane tab — the spec
// opens the manager-settings app (runtime-registered over the manager
// bridge; see e2e/managerUI.ts).
import { openSettingsAdmin } from "./managerUI.ts";

/** o2t5 拒绝面断言(csrf-negative/storage-sharing 同构):列表拒绝经共享
 * errorBox() 渲染——引导位是 errmap.NOT_FOUND 的账号词面(settings-root
 * 下 .naslo-refusal-raw display:none,可见词面不再是原始信封);服务端
 * 答案逐字保留:折叠披露里有 code+message,原始信封字节仍钉在 raw 条
 * (textContent 逐字,不重写)。 */
async function assertAppsListRefusal(settings: Locator): Promise<void> {
  const lead = settings.getByTestId("apps-list-error-message");
  await expect(lead).toBeVisible();
  await expect(lead).toHaveText("The item does not exist or has been removed.");
  const details = settings.getByTestId("apps-list-error-details");
  await details.locator("summary").click();
  await expect(details).toContainText("NOT_FOUND");
  await expect(details).toContainText(API_V1_FALLBACK_MESSAGE);
  await expect(settings.getByTestId("apps-list-error")).toHaveText(
    `Refused: NOT_FOUND — ${API_V1_FALLBACK_MESSAGE}`,
  );
}

/** Opens the unified Settings host (统一设置宿主, naslo-occ4i: the apps
 * tab is a manager-chunk contribution there; see e2e/managerUI.ts) and
 * returns its window locator. */
async function openSettings(page: Page): Promise<Locator> {
  await page.goto("/");
  return openSettingsAdmin(page);
}

/** The /api/v1 route-absence fallback envelope's verbatim message — the
 * wire literal pinned by internal/assembly/mux_test.go
 * (apiV1NotFoundBody, naslo-698z). The manager namespace's own fallback
 * reuses the same envelope (assembly.APIV1NotFound), so this literal
 * discriminates route-absence inside /api/v1/manager/* too. */
const API_V1_FALLBACK_MESSAGE = "naslo: no route is mounted under /api/v1";

async function jsonEnvelope(res: Response): Promise<{ code?: string; message?: string } | null> {
  try {
    const body = (await res.json()) as { error?: { code?: string; message?: string } };
    return body.error ? { code: body.error.code, message: body.error.message } : null;
  } catch {
    return null;
  }
}

test("the apps leg presents the absent list face honestly and the mounted lifecycle face typed", async ({ page, request }) => {
  // 0. Face probe (the two harness worlds): the fallback's verbatim
  //    message means the unmounted-world route-absence envelope; any
  //    other typed NOT_FOUND (the mounted lifecycle handler's own
  //    refusal for an unknown uid) means the apps mode is on.
  const probe = await request.get("/api/v1/manager/apps/e2e-probe-absent");
  const envelope = await jsonEnvelope(probe);
  const appsMode =
    probe.status() === 404 &&
    envelope?.code === "NOT_FOUND" &&
    envelope.message !== API_V1_FALLBACK_MESSAGE;

  const settings = await openSettings(page);
  await settings.getByTestId("settings-tab-apps").click();

  if (!appsMode) {
    // The lifecycle subtree is ABSENT: the list face (catalog plane, not
    // mounted in the harness at all) answers the route-absence fallback —
    // the view renders that typed envelope verbatim and invents NO rows.
    // 缺席语义维持诚实(naslo-698z 后缺席是 typed NOT_FOUND,不再是
    // 客户端折叠出的 INTERNAL)。
    await assertAppsListRefusal(settings);
    await expect(settings.getByTestId("app-row")).toHaveCount(0);
    test.skip(true, "apps lifecycle face not mounted (NASLO_E2E_APPS!=1): the honest-absence arm is asserted above");
    return;
  }

  // The lifecycle subtree IS mounted (the probe hit the handler's own
  // typed refusal, re-proved over the wire below): a wired capability
  // answers typed, never a masquerade. The list face stays absent in this
  // harness — the view presents that absence in place instead of faking
  // data, with the same verbatim fallback envelope.
  expect(envelope?.code).toBe("NOT_FOUND");
  await assertAppsListRefusal(settings);
  await expect(settings.getByTestId("app-row")).toHaveCount(0);

  const reProbe = await request.get("/api/v1/manager/apps/e2e-probe-absent");
  expect(reProbe.status()).toBe(404);
  const reEnvelope = await jsonEnvelope(reProbe);
  expect(reEnvelope?.code).toBe("NOT_FOUND");
});
