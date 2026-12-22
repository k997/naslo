/*
 * naslo-zr9e e2e(真浏览器 + 真后端 cmd/nasd-e2e):最小化期间发生重列
 * (files.changed → SWR relist 的 render/configure 在隐藏态读 scrollTop=0
 * 重播种虚拟列表)后,还原窗口必须把行重画在真实滚动偏移的视口内。
 *
 * 机制链(实测钉死,探针证据见提交信息):
 *   desktop.ts syncWindowEl 最小化置 entry.root.hidden(base.css
 *   [hidden]{display:none!important})→ 滚动盒销毁:隐藏态 scrollTop
 *   读 0、RO 上报 0×0、行被清空(range=null);
 *   还原时 Chromium 在 RO 回调前恢复真实 scrollTop——但隐藏期间任何
 *   configure()(files.changed 重列落地 / locale / caps 都会 render)以
 *   隐藏态读到的 0 为 initialOffset 重播种,缓存 scrollOffset=0;
 *   还原后 core 按缓存 0 重画行(列表顶部),而视口在浏览器恢复的旧
 *   偏移处 → 视口内无行(空白),滚动 1px 才恢复。
 *
 * 断言用 getBoundingClientRect 相交(Playwright 的 toBeVisible 不看滚动
 * 裁剪:画在顶部的行也有非空盒——必须钉「在列表视口内」)。
 *
 * 种子:基线磁盘直写(csrf-negative/sse-relist writeFileSync 先例,不发布
 * files.changed);最小化期间的触发走真实上传面(终块发布后
 * files.changed 正是被测链,sse-relist 同款)。80 文件 = 2240px sizer >
 * ~500px 视口;滚到中部 1200px。80/81 < 100(默认页大小)→ 单页
 * complete,无续页噪声。
 */
import { mkdirSync, rmSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import {
  expect,
  test,
  type APIRequestContext,
  type Page,
} from "@playwright/test";
import { desktopInstance } from "./instances.ts";
import { filesListScroller, scrollListAndStick } from "./filesScroller";
import { tusUploadSeed } from "./tus.ts";

const ROOT_ID = "spc-e2e";
const LIST_PATH = "/api/v1/files/list";
// 独立目录(0-imqf 下,与 pagination/sse-relist 的目录隔离;根列表不增项)。
const DIR = "0-imqf/minscroll-e2e";
const DIR_ON_DISK = join(desktopInstance.data, "data", DIR);
const SEED_COUNT = 80;
/** 零填充 3 位:字节字典序下数值序 == 字典序。 */
function seedName(i: number): string {
  return `min-e2e-${String(i).padStart(3, "0")}.txt`;
}

/** 经真实 tus 面上传一个小文件并发布(旧私有上传面已随 naslo-gwd3 退役,
 * 助手见 e2e/tus.ts);终块发布的 files.changed 正是隐藏窗口重列的
 * 触发,sse-relist 同款)。 */
async function uploadNewcomer(req: APIRequestContext, path: string): Promise<void> {
  await tusUploadSeed(
    req,
    { rootId: ROOT_ID, path, body: Buffer.from(`naslo-zr9e minimize seed: ${path}\n`) },
    "files-minimize-restore",
  );
}

/** goto 根页,带瞬态重试(naslo-j95q,files-sse-relist gotoRoot 同形)。 */
const GOTO_TRANSIENT = ["ERR_NETWORK_CHANGED", "interrupted by another navigation"];

async function gotoRoot(page: Page): Promise<void> {
  for (let attempt = 1; ; attempt++) {
    try {
      await page.goto("/");
      return;
    } catch (e) {
      const msg = String(e);
      if (attempt >= 3 || !GOTO_TRANSIENT.some((t) => msg.includes(t))) throw e;
      console.warn(`files-minimize-restore: goto attempt ${attempt} hit transient; retrying`);
      await page.waitForTimeout(250 * attempt);
    }
  }
}

/** 「至少一行 .files-row 与列表盒相交」——真视口可见性,非 Playwright
 * 的 display 意义可见。 */
async function rowsInView(page: Page): Promise<boolean> {
  return await page.evaluate(() => {
    const el = document.querySelector<HTMLElement>('[data-testid^="files-list-"]:not([data-testid^="files-list-header"]):not([data-testid^="files-list-refusal"])');
    if (el === null) return false;
    const lr = el.getBoundingClientRect();
    for (const r of el.querySelectorAll(".files-row")) {
      const rr = (r as HTMLElement).getBoundingClientRect();
      if (rr.bottom > lr.top + 1 && rr.top < lr.bottom - 1) return true;
    }
    return false;
  });
}

test("restoring a minimized Files window after a hidden relist repaints rows in view (naslo-zr9e)", async ({ page, request }) => {
  // 幂等基线(磁盘直写,无 files.changed 噪声)。
  rmSync(DIR_ON_DISK, { recursive: true, force: true });
  mkdirSync(DIR_ON_DISK, { recursive: true });
  for (let i = 0; i < SEED_COUNT; i++) {
    writeFileSync(join(DIR_ON_DISK, seedName(i)), `naslo-zr9e seed ${seedName(i)}\n`);
  }

  // wire 证据:该目录的 head(无 cursor)list 请求计数。
  const heads: number[] = [];
  page.on("request", (r) => {
    if (r.method() === "POST" && r.url().endsWith(LIST_PATH)) {
      const body = JSON.parse(r.postData() ?? "{}") as { path?: string; cursor?: string };
      if (body.path === DIR && (body.cursor ?? "") === "") heads.push(1);
    }
  });

  await gotoRoot(page);
  await expect(page.getByTestId("desktop")).toBeVisible();
  await page.getByTestId("launcher-button").click();
  await page.getByTestId("launcher-app-files").click();
  const filesWin = page.locator('.window[data-app-id="files"]');
  await expect(filesWin).toBeVisible();
  await page.locator(".files-row", { hasText: "0-imqf" }).first().click();
  await page.locator(".files-row", { hasText: "minscroll-e2e" }).first().click();
  const list = filesListScroller(filesWin);
  await expect(list).toBeVisible();
  await expect(page.locator(".files-row", { hasText: seedName(0) }).first()).toBeVisible();
  await expect.poll(() => heads.length).toBeGreaterThanOrEqual(1);

  // 真实原生滚动到中部:scrollTop>0,且该处行在视口内。手势经共享面
  // (naslo-6tbiy):滚动写入必须落在容器本体,钳回竞态由 scrollAndStick
  // 的手势内重试吸收。
  await scrollListAndStick(filesWin, 1200);
  await expect.poll(() => rowsInView(page)).toBe(true);

  // 最小化(display:none 销毁滚动盒)。
  await filesWin.locator('[data-testid^="window-minimize-"]').click();
  await expect(filesWin).toBeHidden();

  // 隐藏期间的重列:真实上传面 → files.changed → SSE → load(true) 落地
  // 时 render/configure 在隐藏态以 scrollTop=0 重播种(wire 证据:该目录
  // 第二个 head 请求)。
  const newcomer = `zz-new-${Date.now()}.txt`;
  await uploadNewcomer(request, `${DIR}/${newcomer}`);
  await expect.poll(() => heads.length, { timeout: 15_000 }).toBeGreaterThanOrEqual(2);

  // dock 召回还原。
  await page.getByTestId("dock-item-files").click();
  await expect(filesWin).toBeVisible();

  // 核心断言:还原后 .files-row 在列表视口内可见(RO 滚动盒回归边沿
  // 一帧内以真实 scrollTop 重播种重画)。
  await expect.poll(() => rowsInView(page), { timeout: 10_000 }).toBe(true);
});
