/*
 * Files 缩略图内容身份 e2e(naslo-lh0b,真后端 cmd/nasd-e2e):
 *
 * 同名替换后缩略图必须换新。被钉机制:relist 拉到同 path、新 modTime 的
 * 条目时,缩略图缓存键含 modTime(naslo-lh0b),行重渲染必须发起一次新
 * 的 thumbnail 请求并把单元格换到新 blob——绝不再端出被替换文件缓存的
 * 旧图(photosApp 的 thumbhash URL 版本键是先例)。
 *
 * 「同名替换」的真实路径裁决:上传发布面是 RENAME_NOREPLACE,同名覆盖
 * 按设计拒绝(internal/domain/files/upload_service.go「NOREPLACE publish
 * never overwrites an incumbent」),产品的同名替换来自外部写入者。e2e
 * 用真实等价序列走全链:UI 真上传 gen-1(commit 真发 files.changed →
 * SSE 真重列)→ 外部 unlink(存储视根是真实目录,files-acceptance 的
 * writeFileSync 先例)→ UI 真再传同名不同图(NOREPLACE 此刻无在位者,
 * commit 真发 files.changed)→ SSE 重列拉到同 path 新 modTime 条目 →
 * 断言缩略图 src 换新且状态回 ok。files.changed → 重列 → 新 modTime →
 * 缩略图换新,与外部替换(SMB 侧写入)可观察的机制完全同一条。
 *
 * 会话语义见 e2e/global-setup.ts:以已建立管理员会话启动(storageState),
 * 打开 "/" 直接进桌面。
 */
import { mkdirSync, rmSync } from "node:fs";
import { join } from "node:path";
import { expect, test, type Page } from "@playwright/test";
import { desktopInstance } from "./instances.ts";

/** 1×1 truecolor PNG(红/蓝各一,内容不同——服务端 Thumbnail 真解出
 * 不同的图,不是同一字节的第二次 fetch)。 */
const PNG_RED = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGP4z8AAAAMBAQDJ/pLvAAAAAElFTkSuQmCC",
  "base64",
);
const PNG_BLUE = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGNgYPgPAAEDAQAIicLsAAAAAElFTkSuQmCC",
  "base64",
);
const THUMB_DIR = "0-imqf/thumb-replace-e2e";

/** goto 根页,带瞬态重试(files-acceptance 的 gotoRoot 同款;naslo-j95q
 * 诊断:同机集成测试的 netlink 事件风暴触发 Chromium socket pool flush,
 * goto 首连被取消报 ERR_NETWORK_CHANGED——可能自愈的瞬态,递进退避重试;
 * 断言失败绝不重试)。 */
const GOTO_TRANSIENT = ["ERR_NETWORK_CHANGED", "interrupted by another navigation"];

async function gotoRoot(page: Page): Promise<void> {
  for (let attempt = 1; ; attempt++) {
    try {
      await page.goto("/");
      return;
    } catch (e) {
      const msg = String(e);
      if (attempt >= 3 || !GOTO_TRANSIENT.some((s) => msg.includes(s))) throw e;
      console.warn(
        `files-thumb-replace: goto attempt ${String(attempt)} hit transient (${msg.split("\n")[0]?.slice(0, 100)}); retrying`,
      );
      await page.waitForTimeout(250 * attempt);
    }
  }
}

/** 打开 Files App(files-acceptance 同款):Launcher → Files → 等 App 根。 */
async function openFilesApp(page: Page): Promise<void> {
  await gotoRoot(page);
  await expect(page.getByTestId("desktop")).toBeVisible();
  await page.getByTestId("launcher-button").click();
  await page.getByTestId("launcher-app-files").click();
  await expect(page.locator('[data-testid^="app-files-"]').first()).toBeVisible();
  await page.locator(".files-row", { hasText: "0-imqf" }).first().click();
  await page.locator(".files-row", { hasText: "thumb-replace-e2e" }).first().waitFor();
  await page.locator(".files-row", { hasText: "thumb-replace-e2e" }).first().click();
}

test("same-name replacement swaps the thumbnail to the new file's blob (naslo-lh0b)", async ({ page }) => {
  // 目标名每轮唯一(naslo-dtoe 连跑可重复性,files-acceptance 同款)。
  const name = `thumb-replace-${String(Date.now())}.png`;
  const backingDir = join(desktopInstance.data, "data", THUMB_DIR);
  rmSync(backingDir, { recursive: true, force: true });
  mkdirSync(backingDir, { recursive: true });
  const backing = join(backingDir, name);

  await openFilesApp(page);

  // gen-1:UI 真上传红图 → commit 真发 files.changed → SSE 真重列出条目。
  await page.setInputFiles('[data-testid^="files-upload-input-"]', {
    name,
    mimeType: "image/png",
    buffer: PNG_RED,
  });
  const row = page.locator(".files-row", { hasText: name }).first();
  await expect(row).toBeVisible({ timeout: 30_000 });
  const cell = row.locator("[data-thumb-key]");
  await expect(cell).toHaveAttribute("data-thumb-state", "ok", { timeout: 30_000 });
  const firstSrc = await cell.locator("img").getAttribute("src");
  expect(firstSrc ?? "").toContain("blob:");

  // 外部同名替换的第一半:unlink 在位文件(存储视根真实目录;无事件,
  // 与 SMB 侧替换一致——应用此刻不知情,旧行与旧缩略图仍在屏上)。
  rmSync(backing);

  // gen-2:UI 真再传同名蓝图。NOREPLACE 此刻无在位者,commit 成功并
  // 真发 files.changed → SSE 重列拉到同 path、新 modTime 的新条目。
  await page.setInputFiles('[data-testid^="files-upload-input-"]', {
    name,
    mimeType: "image/png",
    buffer: PNG_BLUE,
  });

  // 缩略图必须换新:重列后行重渲染落在(modTime 版本化的)新键上,发起
  // 新的 thumbnail 请求并把单元格换到新 blob。轮询条件钉「settled ok 且
  // src 已换」——重渲染间隙 img 短缺(null ≠ firstSrc)不得误判为通过。
  await expect
    .poll(
      async () => {
        const c = page.locator(".files-row", { hasText: name }).first().locator("[data-thumb-key]");
        if ((await c.getAttribute("data-thumb-state")) !== "ok") return firstSrc ?? "";
        return (await c.locator("img").getAttribute("src")) ?? (firstSrc ?? "");
      },
      { message: "同名替换后的缩略图换到新 blob", timeout: 30_000 },
    )
    .not.toBe(firstSrc);
  // 终态如实:单元格回到 ok(新图真实生成并落地),不是失败态蒙混。
  await expect(cell).toHaveAttribute("data-thumb-state", "ok");
});
