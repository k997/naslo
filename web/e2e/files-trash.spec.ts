/*
 * 回收站全 UI 旅程(naslo-5ms8):删除入站 → 回收站面板列出 → 恢复回
 * 原位 → 二次入站 → 两段清空(admin,strong confirm 逐字重 typing)。
 * wire 形状由 api/trash.test.ts 与后端 api 测试钉死,这里钉用户旅程;
 * 断言绑 data-testid,文案读 i18n 目录。
 *
 * 前置(API 腿,页面上下文):建共享文件夹 docs(admin 面)+ 启用其
 * 回收站策略(anchor 覆盖 docs)+ create 一个文件。用例间状态依赖
 * serial;desktop 实例的种子按设计复用残留(与 files-acceptance 同
 * 纪律),本 spec 只依赖自己建的路径词。
 */
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { expect, test, type Page } from "@playwright/test";
import { desktopInstance } from "./instances.ts";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "../src/api/client.ts";

// The trash policy anchors a folder to a SPACE; the canned manager plane
// only knows the harness's seeded spaces (vault). Files and the folder
// face must address the SAME space, so the spec resolves vault's uid off
// the files roots face at runtime (setup leg, below).
let ROOT_ID = "";

const FOLDER_NAME = "docs-trash-e2e";
const FOLDER_PATH = "docs-trash-e2e";
const FILE_NAME = "trash-e2e.txt";
const FILE_REL = `${FOLDER_PATH}/${FILE_NAME}`;

test.describe.serial("files trash (naslo-5ms8)", () => {
  test("delete-into-trash, restore, and the two-phase purge", async ({ page }) => {
    test.setTimeout(240_000);
    page.on("response", async (res) => {
      if (res.status() >= 400 && res.url().includes("/manager/")) {
        console.log(`MGR404 ${res.request().method()} ${res.url()} → ${await res.text().catch(() => "")}`);
      }
    });
    await page.goto("/");
    await expect(page.getByTestId("desktop")).toBeVisible();

    // — API 前置:解析 vault 空间 + 文件夹 + 策略 + 文件(admin 会话)。—
    const setup = await page.evaluate(async ({ name, path }) => {
      const csrf = document.cookie
        .split("; ")
        .find((c) => c.startsWith("naslo_csrf="))
        ?.split("=")[1] ?? "";
      const H = { "Content-Type": "application/json", "X-CSRF-Token": csrf };
      const roots = (await (await fetch("/api/v1/files/roots", { credentials: "include" })).json()) as {
        roots: Array<{ id: string; name: string }>;
      };
      const rootId = roots.roots.find((r) => r.name === "vault")?.id ?? "";
      console.log("TRASH-SETUP roots:", JSON.stringify(roots.roots));
      if (rootId === "") throw new Error(`vault space not in files roots: ${JSON.stringify(roots)}`);
      // The folder's directory must exist first (folder import = 导入已
      // 有目录):files mkdir on the vault root (the write authorizer
      // covers both root ids, naslo-5ms8 harness).
      const mkdir = await fetch("/api/v1/files/mkdir", {
        method: "POST", credentials: "include", headers: H,
        body: JSON.stringify({ rootId, path }),
      });
      if (!mkdir.ok) throw new Error(`mkdir → ${mkdir.status} ${await mkdir.text()}`);
      // Folder creation rides the Core fact face (naslo-rmmf, GAP-02:
      // POST /api/v1/roots/{uid}/folders is the authoritative write — the
      // manager plane refuses folder writes with a typed UNSUPPORTED in
      // production). The vault root id from /api/v1/files/roots IS the
      // space uid the Core face addresses.
      const mk = await fetch(`/api/v1/roots/${rootId}/folders`, {
        method: "POST", credentials: "include", headers: H,
        body: JSON.stringify({
          name, path,
          readOnly: false, protocolHidden: false, uiHidden: false,
        }),
      });
      if (!mk.ok && mk.status !== 409) throw new Error(`folder create → ${mk.status} ${await mk.text()}`);
      // The folder uid resolves off the SAME Core listing (write-then-
      // observe: the list is the post-write fact, not the create echo).
      const folders = (await (await fetch(`/api/v1/roots/${rootId}/folders`, { credentials: "include" })).json()) as {
        folders: Array<{ uid: string; rootUid: string; path: string }>;
      };
      console.log("TRASH-SETUP folders:", JSON.stringify(folders.folders));
      const folder = folders.folders.find((f) => f.rootUid === rootId && f.path === path);
      if (folder === undefined) throw new Error(`folder ${path} missing after create: ${JSON.stringify(folders).slice(0, 300)}`);
      const policy = await fetch(`/api/v1/files/trash/policies/${folder.uid}`, {
        method: "PUT", credentials: "include", headers: H,
        body: JSON.stringify({ spaceUid: rootId, anchorRel: path }),
      });
      if (!policy.ok) throw new Error(`policy PUT → ${policy.status} ${await policy.text()}`);
      const create = await fetch("/api/v1/files/create", {
        method: "POST", credentials: "include", headers: H,
        body: JSON.stringify({ rootId, path: `${path}/trash-e2e.txt` }),
      });
      if (!create.ok) throw new Error(`file create → ${create.status} ${await create.text()}`);
      return { folderUid: folder.uid, rootId };
    }, { name: FOLDER_NAME, path: FOLDER_PATH });
    ROOT_ID = setup.rootId;

    // — UI:打开 Files,选 vault 根,进入文件夹。—
    await openFiles(page);
    await page.locator(".files-row", { hasText: FOLDER_NAME }).first().click();
    await expect(page.locator(".files-row", { hasText: FILE_NAME })).toBeVisible();
    await page.locator('input[data-testid^="files-archive-select-"]').first().check();
    // 35lga 票C:删除默认走回收站流——回收站入口就是删除动词本身
    // (显式「移入回收站」按钮已并入删除)。-w 前缀区分:永久删是
    // files-delete-forever-*,默认删除是 files-delete-<winId>。
    const submitBtn = page.locator('[data-testid^="files-delete-w"]');
    await expect(submitBtn).toBeEnabled({ timeout: 15_000 });
    await submitBtn.click();
    // 回收站流一次点击即完成(naslo-6tbiy 对齐现行为):归档写面结算即
    // archiveSelection.clear() 并 load(true),动作条随空选择禁用——旧流
    // 程的第二次 enabled+click 是清空选择语义之前的残留,按现行为删除。

    // 入站后重列:文件从目录里消失。
    await expect(page.locator(".files-row", { hasText: FILE_NAME })).toHaveCount(0);

    // — 回收站面板:条目在册。—
    await page.locator('[data-testid^="files-trash-open-"]').click();
    const dialog = page.locator('[data-testid^="files-trash-dialog-"]');
    await expect(dialog).toBeVisible();
    const row = dialog.locator('[data-testid^="files-trash-row-"]').first();
    await expect(row).toContainText(FILE_REL);

    // — 恢复:回原位,面板清空,目录重现。—
    await row.locator('[data-testid^="files-trash-restore-"]').click();
    // 清空态要等恢复动作 + 面板重枚举落地(慢机 5s 默认不够,naslo-6tbiy)。
    await expect(dialog.locator('[data-testid^="files-trash-empty-"]')).toBeVisible({ timeout: 15_000 });
    await dialog.locator('[data-testid^="files-trash-close-"]').click();
    await expect(page.locator(".files-row", { hasText: FILE_NAME })).toBeVisible();

    // — 二次入站 → 两段清空(strong confirm 逐字重 typing)。—
    await page.locator('input[data-testid^="files-archive-select-"]').first().check();
    await page.locator('[data-testid^="files-delete-w"]').click();
    await expect(page.locator(".files-row", { hasText: FILE_NAME })).toHaveCount(0);

    await page.locator('[data-testid^="files-trash-open-"]').click();
    await expect(dialog.locator('[data-testid^="files-trash-row-"]')).toContainText(FILE_REL);
    await dialog.locator('[data-testid^="files-trash-purge-"]').click();
    await expect(page.getByTestId("confirm-dialog")).toBeVisible();
    await page.getByTestId("confirm-input").fill("naslo");
    await page.getByTestId("confirm-ok").click();

    // 确认即派发:面板重读为空;文件不再回到目录。
    await expect(dialog.locator('[data-testid^="files-trash-empty-"]')).toBeVisible();
    await dialog.locator('[data-testid^="files-trash-close-"]').click();
    await expect(page.locator(".files-row", { hasText: FILE_NAME })).toHaveCount(0);

    void setup;
  });
});

/** 打开 Files App(multi 实例;files-acceptance 同款契约)。 */
async function openFiles(page: Page): Promise<void> {
  await page.goto("/");
  await expect(page.getByTestId("desktop")).toBeVisible();
  await page.getByTestId("launcher-button").click();
  await page.getByTestId("launcher-app-files").click();
  await expect(page.locator('[data-testid^="app-files-"]').first()).toBeVisible();
  // The window's default root is the first enumerated space — select the
  // seeded harness root explicitly (sidebar buttons carry data-root-id).
  await page.locator(`[data-root-id="${ROOT_ID}"]`).click();
  await expect(page.locator(`[data-root-id="${ROOT_ID}"]`)).toHaveAttribute("aria-current", "page");
}

void CSRF_COOKIE_NAME;
void CSRF_HEADER_NAME;
