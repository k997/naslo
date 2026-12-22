/*
 * Storage & Sharing admin e2e (naslo-53j.4 acceptance legs, real backend
 * cmd/nasd-e2e):
 *
 *   1. 导入已有目录→开 SMB 全链可在 UI 完成 — Settings → Shared Folders →
 *      import an existing directory (POST /api/v1/roots/{uid}/folders —
 *      naslo-rmmf/GAP-02: the Core fact face is the authoritative write;
 *      the manager plane refuses folder writes with a typed UNSUPPORTED
 *      in production, so the harness now mounts the real Core face) →
 *      attach an SMB binding (POST .../bindings → Enabled, manager
 *      observation/ledger plane) → permission-semantics conflicts query
 *      answers [] then carries the typed warning when a second protocol
 *      disagrees. The UI chain is cross-checked over the wire (盘面双证):
 *      the folder the UI made is read back verbatim through the Core
 *      listing (and seen by the manager observation plane), the bindings
 *      through the manager plane.
 *
 *   2. 外部修改后冲突三栏呈现 — the seeded vault space (Managed,
 *      confirmed=0 vs observed=3: the harness seed is the canned stand-in
 *      for "an external modification was recorded by the observation
 *      plane") renders the §4.3 three columns 原状态(基线)/当前实际/本次修改.
 *      Another actor accepts the baseline FIRST (direct API POST carrying
 *      the UI's read version as If-Match) — the UI's own accept is refused
 *      409 RESOURCE_VERSION_CONFLICT, renders the server's answer verbatim,
 *      re-reads B (drift resolved; "accept B" is baseline-only, so nothing
 *      is replayed) and never blind-retries. The External archive space
 *      never shows a drift panel (§4.2).
 *
 * State contract: the legs drive the SEEDED spaces and import a folder
 * with a run-unique name, deterministic against a FRESH harness (the
 * webServer default removes .e2e-data on start). A long-lived reused
 * harness whose vault baseline was already accepted changes leg 2's
 * premise — restart the harness process for this spec.
 */
import { expect, test, type APIRequestContext, type Locator, type Page } from "@playwright/test";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "../src/api/client.ts";
// naslo-rpjx Phase 3: storage/sharing are manager-plane tabs now — the
// spec opens the manager-settings app (runtime-registered over the
// manager bridge; see e2e/managerUI.ts).
import { openSettingsAdmin } from "./managerUI.ts";

/** CSRF echo for direct API calls (same shape as files-acceptance). */
async function csrfEcho(req: APIRequestContext): Promise<Record<string, string>> {
  const state = await req.storageState();
  const csrf = state.cookies.find((c) => c.name === CSRF_COOKIE_NAME)?.value;
  if (csrf === undefined) {
    throw new Error(`storage-sharing: no ${CSRF_COOKIE_NAME} cookie in storageState`);
  }
  return { [CSRF_HEADER_NAME]: csrf };
}

/** Opens the unified Settings host (统一设置宿主, naslo-occ4i: the
 * storage/sharing tabs are manager-chunk contributions there; the helper
 * waits for their registration) and returns its window locator. */
async function openSettings(page: Page): Promise<Locator> {
  await page.goto("/");
  return openSettingsAdmin(page);
}

const RUN = Date.now().toString(36);

test("import an existing directory and open SMB entirely from the UI, cross-checked over the API", async ({ page, request }) => {
  const settings = await openSettings(page);
  // The unified host lands on Desktop & Preferences (naslo-occ4i); the
  // storage journeys click into the storage tab explicitly (the helper
  // guarantees the manager face is registered by then).
  await settings.getByTestId("settings-tab-storage").click();

  // The seeded spaces are honest list facts: vault shows drift, archive never does.
  // o2t5 状态词汇边缘本地化:徽标词面 = storage.spaces.driftBadge(全词,
  // 不再是缩略 "Drift";settingsApp 单测同源钉同一词面)。
  const vaultRow = settings.locator('[data-testid="storage-space-row"]', { hasText: "vault" });
  await expect(vaultRow).toBeVisible();
  await expect(vaultRow.locator(".settings-badge-drift")).toHaveText("Configuration drift");
  const archiveRow = settings.locator('[data-testid="storage-space-row"]', { hasText: "archive" });
  await expect(archiveRow).toBeVisible();
  await expect(archiveRow.locator(".settings-badge-drift")).toHaveCount(0);

  // Import an existing directory as a Shared Folder — entirely in the UI.
  await settings.getByTestId("settings-tab-sharing").click();
  await settings.getByTestId("sharing-import-open").click();
  const folderName = `library-${RUN}`;
  await settings.getByTestId("sharing-import-name").fill(folderName);
  // The submit unlocks once the space options have loaded.
  await expect(settings.getByTestId("sharing-import-submit")).toBeEnabled();
  await settings.getByTestId("sharing-import-space").selectOption({ label: "vault (Managed)" });
  await settings.getByTestId("sharing-import-path").fill(folderName);
  await settings.getByTestId("sharing-import-submit").click();

  // Create answered 201: the detail renders the folder's facts verbatim.
  await expect(settings.getByTestId("sharing-folder-name")).toHaveText(folderName);
  await expect(settings.getByTestId("sharing-conflicts-empty")).toBeVisible();

  // 开 SMB: attach the binding in the UI. naslo-8rwsk uid internalization:
  // the protocol is a SELECT over the registered instances (visible
  // labels only — the wire token resolves internally), and the permission
  // semantics fold under the advanced disclosure.
  await settings.getByTestId("sharing-binding-protocol").selectOption({ label: "SMB" });
  await settings.getByTestId("sharing-binding-sharename").fill(folderName);
  await settings.locator('[data-testid="sharing-binding-advanced"] > summary').click();
  await settings.getByTestId("sharing-binding-semantics").selectOption("NATIVE");
  await settings.getByTestId("sharing-binding-submit").click();
  const smbRow = settings.locator('[data-testid="sharing-binding-row"]', { hasText: "SMB" });
  await expect(smbRow).toBeVisible();
  await expect(smbRow.getByTestId("sharing-binding-status")).toHaveText("Enabled");

  // 权限语义冲突告警: a second protocol with a different semantics raises
  // the typed warning — it never blocks the write (§5.2 不强行统一).
  await settings.getByTestId("sharing-binding-protocol").selectOption({ label: "NFS" });
  await settings.getByTestId("sharing-binding-sharename").fill(folderName);
  await settings.locator('[data-testid="sharing-binding-advanced"] > summary').click();
  await settings.getByTestId("sharing-binding-semantics").selectOption("POSIX_PORTABLE");
  await settings.getByTestId("sharing-binding-submit").click();
  await expect(settings.getByTestId("sharing-conflicts-list")).toBeVisible();
  await expect(settings.getByTestId("sharing-conflict-item").first()).toContainText(
    "PERMISSION_SEMANTICS_MISMATCH",
  );

  // 双证: the UI-made chain is real on the wire — folder Active, the SMB
  // binding Enabled, the conflict warning re-derived server-side.
  // naslo-rmmf (GAP-02): the UI import now writes the Core fact face
  // (POST /api/v1/roots/{uid}/folders — the manager plane refuses folder
  // writes in production), so the wire cross-check resolves the folder
  // uid off the CORE listing first, then rides the manager plane for the
  // binding/conflict observation legs (the manager reads Core facts).
  const spacesRes = await request.get("/api/v1/manager/storage/spaces");
  expect(spacesRes.status()).toBe(200);
  const spaceList = (await spacesRes.json()) as {
    spaces: Array<{ uid: string; name: string }>;
  };
  const vaultUid = spaceList.spaces.find((sp) => sp.name === "vault")?.uid ?? "";
  expect(vaultUid).toMatch(/^spc-/);
  const coreFoldersRes = await request.get(`/api/v1/roots/${vaultUid}/folders`);
  expect(coreFoldersRes.status()).toBe(200);
  const coreFolderList = (await coreFoldersRes.json()) as {
    folders: Array<{ uid: string; name: string; path: string; rootUid: string }>;
  };
  const made = coreFolderList.folders.find((f) => f.name === folderName);
  expect(made, "imported folder is on the Core fact face").toBeTruthy();
  expect(made?.path).toBe(folderName);
  expect(made?.rootUid).toBe(vaultUid);
  // The manager observation plane sees the same Core-written fact
  // (single-process harness: one DB; the listing shape is unchanged).
  const foldersRes = await request.get("/api/v1/manager/sharing/folders");
  expect(foldersRes.status()).toBe(200);
  const folderList = (await foldersRes.json()) as {
    folders: Array<{ uid: string; name: string; path: string; status: string; spaceUid: string }>;
  };
  const seen = folderList.folders.find((f) => f.name === folderName);
  expect(seen, "imported folder is on the wire").toBeTruthy();
  expect(seen?.status).toBe("Active");
  expect(seen?.path).toBe(folderName);
  expect(seen?.spaceUid).toMatch(/^spc-/);
  expect(seen?.uid).toBe(made?.uid);

  const bindingsRes = await request.get(`/api/v1/manager/sharing/folders/${made?.uid}/bindings`);
  expect(bindingsRes.status()).toBe(200);
  const bindingList = (await bindingsRes.json()) as {
    bindings: Array<{ protocol: string; shareName: string; accessSemantics: string; status: string }>;
  };
  const smb = bindingList.bindings.find((b) => b.protocol === "SMB");
  expect(smb, "SMB binding is on the wire").toBeTruthy();
  expect(smb?.shareName).toBe(folderName);
  expect(smb?.accessSemantics).toBe("NATIVE");
  expect(smb?.status).toBe("Enabled");

  const conflictsRes = await request.get(`/api/v1/manager/sharing/folders/${made?.uid}/conflicts`);
  expect(conflictsRes.status()).toBe(200);
  const conflictList = (await conflictsRes.json()) as {
    warnings: Array<{ kind: string; protocolA: string; protocolB: string }>;
  };
  expect(conflictList.warnings).toHaveLength(1);
  expect(conflictList.warnings[0]?.kind).toBe("PERMISSION_SEMANTICS_MISMATCH");
  expect(conflictList.warnings[0]?.protocolA).toBe("SMB");
  expect(conflictList.warnings[0]?.protocolB).toBe("NFS");
});

test("drift three-column presents the external change; a lost race renders the refusal and B without retry", async ({ page, request }) => {
  const settings = await openSettings(page);
  // 统一宿主默认落桌面偏好 (naslo-occ4i) — 显式进存储标签。
  await settings.getByTestId("settings-tab-storage").click();

  // vault detail: the seeded external change — baseline 0, observed 3.
  await settings.locator('[data-testid="storage-space-row"]', { hasText: "vault" }).click();
  await expect(settings.getByTestId("storage-drift-panel")).toBeVisible();
  await expect(settings.getByTestId("storage-drift-col-original")).toContainText("Original (baseline)");
  await expect(settings.getByTestId("storage-drift-value-original")).toHaveText("0");
  await expect(settings.getByTestId("storage-drift-value-current")).toHaveText("3");
  await expect(settings.getByTestId("storage-drift-col-change")).toContainText("Accept current as baseline");
  // §4.3 scope line: accepting only updates the baseline — never replays.
  await expect(settings.getByTestId("storage-drift-col-change")).toContainText(
    "Accepting only updates the baseline",
  );

  // The UI has now READ the space at its seeded entityVersion. Another
  // actor accepts the baseline FIRST: §4.3 accept-B only moves the
  // baseline (confirmed=observed) and advances the version.
  const spacesRes = await request.get("/api/v1/manager/storage/spaces");
  expect(spacesRes.status()).toBe(200);
  const vault = ((await spacesRes.json()) as {
    spaces: Array<{ uid: string; name: string; drift: boolean; confirmedRevision: number; observedRevision: number; entityVersion: number }>;
  }).spaces.find((s) => s.name === "vault");
  expect(vault, "seeded vault is on the wire").toBeTruthy();
  expect(vault?.drift).toBe(true);
  expect(vault?.confirmedRevision).toBe(0);
  expect(vault?.observedRevision).toBe(3);
  const uid = vault?.uid as string;
  const entityVersion = vault?.entityVersion as number;
  const external = await request.post(`/api/v1/manager/storage/spaces/${uid}/baseline`, {
    headers: { ...await csrfEcho(request), "If-Match": String(entityVersion) },
  });
  expect(external.status()).toBe(200);

  // The UI's own accept still carries the STALE read version → typed 409.
  // classifyVersionConflict's message is a server constant: expected=N,
  // current=N+1 — o2t5 拒绝面下引导位是 errmap 映射词面,服务端答案逐字
  // 保留在折叠披露与 .naslo-refusal-raw(csrf-negative 同构;filesApp
  // 单测同款三段钉法:lead 词面 + details 关闭 + code/message 逐字)。
  await settings.getByTestId("storage-baseline-accept").click();
  await expect(settings.getByTestId("storage-drift-error-message")).toBeVisible();
  await expect(settings.getByTestId("storage-drift-error-message")).toHaveText(
    "This item changed while you were working on it; your submission was based on an older version and was not applied.",
  );
  const driftDetails = settings.getByTestId("storage-drift-error-details");
  await driftDetails.locator("summary").click();
  await expect(driftDetails).toContainText("RESOURCE_VERSION_CONFLICT");
  await expect(driftDetails).toContainText(
    `storage space ${uid} changed under the caller: ` +
    `expected entity_version ${entityVersion}, current ${entityVersion + 1}`,
  );
  await expect(settings.getByTestId("storage-drift-error")).toHaveText(
    `Refused: RESOURCE_VERSION_CONFLICT — storage space ${uid} changed under the caller: ` +
    `expected entity_version ${entityVersion}, current ${entityVersion + 1}`,
  );

  // The re-read brings B in: drift resolved (B already contains the
  // acceptance), the three-column dissolves honestly — nothing is
  // replayed, nothing is retried. 在案拒绝不因重读成功被抹掉(loadDetail
  // 不清 submitRefusal):可见信号是新拒绝面的引导词面。
  await expect(settings.getByTestId("storage-drift-panel")).toHaveCount(0);
  await expect(settings.getByTestId("storage-drift-error-message")).toBeVisible();
  const after = await request.get(`/api/v1/manager/storage/spaces/${uid}`);
  expect(after.status()).toBe(200);
  const detail = (await after.json()) as { confirmedRevision: number; observedRevision: number; drift: boolean };
  expect(detail.confirmedRevision).toBe(3);
  expect(detail.observedRevision).toBe(3);
  expect(detail.drift).toBe(false);

  // External archive: no drift, no accept control — §4.2 honesty.
  await settings.getByTestId("storage-detail-back").click();
  await settings.locator('[data-testid="storage-space-row"]', { hasText: "archive" }).click();
  await expect(settings.getByTestId("storage-space-name")).toHaveText("archive");
  await expect(settings.getByTestId("storage-drift-panel")).toHaveCount(0);
  await expect(settings.getByTestId("storage-baseline-accept")).toHaveCount(0);
});
