/*
 * Files 文档面往返钉测(naslo-ajyh/naslo-kid8,真后端 cmd/nasd-e2e):
 *
 *   打开(行双击)→ 文档面(CodeMirror)→ 编辑 → 保存(条件覆盖写)
 *   → wire 读回复核服务端字节 → 外部落盘改写 → 二次保存撞真实
 *   RESOURCE_VERSION_CONFLICT → 覆盖保存(重观察后按新版本重提)
 *   → wire 读回复核 → 关闭重开,编辑器内容 = 服务端事实。
 *
 * 钉死的机制(不发明):
 *   - 保存走 POST /api/v1/files/update(objectToken=ifMatch,域内替换前
 *     重证,naslo-98xy)——外部改写后旧 token 必落 409,覆盖保存=对新鲜
 *     观察重提,这是「以本次修改覆盖」的产品语义本身;
 *   - 存储视根是真实目录(desktopInstance.data/data,files-thumb-replace
 *     的外部 unlink 同款),磁盘直写即外部客户端写入;
 *   - PDF 面是 pdf.js canvas(files-doc-pdf-page)+ 搜索走 getTextContent
 *     索引(naslo-kid8):种入含唯一 token 的单页 PDF,搜索命中数
 *     「{i} / {n}」数字词形与 locale 无关。
 *
 * 证据链(wire + UI 双腿,无 sleep 硬等):保存后立即经 API read 复核
 * 服务端字节(写后必观察,UI 状态不是证据);冲突面板出现前先观察到
 * 磁盘写入已完成。
 */
import { mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { expect, test, type APIRequestContext, type Page } from "@playwright/test";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "../src/api/client.ts";
import { desktopInstance } from "./instances.ts";
import { tusUploadSeed } from "./tus.ts";

const ROOT_ID = "spc-e2e";
const DOC_DIR = "0-kid8/doc-e2e";
const DOC_DIR_ON_DISK = join(desktopInstance.data, "data", DOC_DIR);

/** 每轮唯一名(naslo-dtoe 连跑可重复性;NOREPLACE 上传复用即拒绝)。 */
const unique = `${Date.now()}`;
const MD_NAME = `doc-edit-e2e-${unique}.md`;
const PDF_NAME = `doc-pdf-e2e-${unique}.pdf`;
const MD_PATH = `${DOC_DIR}/${MD_NAME}`;
const PDF_PATH = `${DOC_DIR}/${PDF_NAME}`;
const MD_DISK = join(DOC_DIR_ON_DISK, MD_NAME);

/* --- 最小单页 PDF(含可检索文本;正确 xref,pdf.js 不走恢复模式)------ */
function buildPdf(lines: string[]): Buffer {
  const enc = (s: string): string => s.replace(/([()\\])/g, "\\$1");
  const content = `BT /F1 12 Tf 40 700 Td ${
    lines.map((l, i) => `${i > 0 ? "0 -16 Td " : ""}(${enc(l)}) Tj`).join(" ")
  } ET`;
  const objects: Array<string | undefined> = [];
  objects[1] = "<< /Type /Catalog /Pages 2 0 R >>";
  objects[2] = "<< /Type /Pages /Kids [3 0 R] /Count 1 >>";
  objects[3] = "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>";
  objects[4] = "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>";
  objects[5] = `<< /Length ${Buffer.byteLength(content)} >>\nstream\n${content}\nendstream`;
  let out = "%PDF-1.4\n";
  const offsets: number[] = [];
  for (let i = 1; i <= 5; i += 1) {
    offsets[i] = Buffer.byteLength(out, "latin1");
    out += `${i} 0 obj\n${objects[i]}\nendobj\n`;
  }
  const xrefAt = Buffer.byteLength(out, "latin1");
  out += "xref\n0 6\n0000000000 65535 f \n";
  for (let i = 1; i <= 5; i += 1) out += `${String(offsets[i]).padStart(10, "0")} 00000 n \n`;
  out += `trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n${xrefAt}\n%%EOF`;
  return Buffer.from(out, "latin1");
}

const PDF_TOKEN = `searchtoken-${unique}`;

async function csrfEcho(req: APIRequestContext): Promise<Record<string, string>> {
  const state = await req.storageState();
  const csrf = state.cookies.find((c) => c.name === CSRF_COOKIE_NAME)?.value;
  if (csrf === undefined) {
    throw new Error(`files-doc-edit: no ${CSRF_COOKIE_NAME} cookie in storageState`);
  }
  return { [CSRF_HEADER_NAME]: csrf };
}

/** POST /files/read 全量读回(unsafe + CSRF 回显)——保存后的 wire 证据。 */
async function readViaApi(req: APIRequestContext, path: string): Promise<string> {
  const res = await req.post("/api/v1/files/read", {
    data: { rootId: ROOT_ID, path },
    headers: await csrfEcho(req),
  });
  if (!res.ok()) {
    throw new Error(`files-doc-edit: read ${path} → ${String(res.status())} ${await res.text()}`);
  }
  return await res.text();
}

/** goto 根页,带瞬态重试(files-pagination 同款,naslo-2euo/j95q 钉死)。 */
const GOTO_TRANSIENT = ["ERR_NETWORK_CHANGED", "interrupted by another navigation"];

async function gotoRoot(page: Page): Promise<void> {
  for (let attempt = 1; ; attempt += 1) {
    try {
      await page.goto("/");
      return;
    } catch (e) {
      const msg = String(e);
      if (attempt >= 3 || !GOTO_TRANSIENT.some((s) => msg.includes(s))) throw e;
      await page.waitForTimeout(250 * attempt);
    }
  }
}

async function openFilesApp(page: Page): Promise<void> {
  await page.getByTestId("launcher-button").click();
  await page.getByTestId("launcher-app-files").click();
  await expect(page.locator('[data-testid^="app-files-"]').first()).toBeVisible();
}

async function navigateToDocDir(page: Page): Promise<void> {
  await page.locator(".files-row", { hasText: "0-kid8" }).first().click();
  await page.locator(".files-row", { hasText: "doc-e2e" }).first().click();
}

/** 种入与确证都在测试体内(测试级 request 携带 storageState 会话;
 * beforeAll 的 request 不带——files-pagination 同款惯例)。NOREPLACE 上传
 * 名每轮唯一,直传即可。写后必观察:wire 读回确证,上传 ACK 不是证据。 */
async function seedMd(request: APIRequestContext): Promise<void> {
  mkdirSync(DOC_DIR_ON_DISK, { recursive: true });
  await tusUploadSeed(request, {
    rootId: ROOT_ID,
    path: MD_PATH,
    body: Buffer.from(`original naslo doc edit seed ${unique}\n`),
  }, "files-doc-edit");
  const md = await readViaApi(request, MD_PATH);
  if (!md.includes(unique)) throw new Error(`files-doc-edit: md seed not readable: ${md.slice(0, 80)}`);
}

async function seedPdf(request: APIRequestContext): Promise<void> {
  mkdirSync(DOC_DIR_ON_DISK, { recursive: true });
  await tusUploadSeed(request, {
    rootId: ROOT_ID,
    path: PDF_PATH,
    body: buildPdf([`naslo e2e pdf probe`, `token ${PDF_TOKEN} embedded once`]),
  }, "files-doc-edit");
  const pdf = await readViaApi(request, PDF_PATH);
  if (!pdf.startsWith("%PDF")) throw new Error(`files-doc-edit: pdf seed not readable`);
}

test("text document: edit → save → wire verify → external conflict → overwrite → reopen", async ({ page, request }) => {
  await seedMd(request);
  await gotoRoot(page);
  await openFilesApp(page);
  await navigateToDocDir(page);

  // 打开:文件行双击 → 文档面。.md 默认落在预览模式(markdown 渲染——
  // 快照里种子内容是渲染后的段落),先点模式切换进编辑。
  const row = page.locator(".files-row", { hasText: MD_NAME }).first();
  await expect(row).toBeVisible();
  await row.dblclick();
  const mdBody = page.locator('[data-testid^="files-doc-markdown-"]');
  await expect(mdBody).toContainText(`original naslo doc edit seed ${unique}`);
  await page.locator('[data-testid^="files-doc-mode-"]').click();
  const editor = page.locator(".files-doc-editor .cm-content");
  await expect(editor).toBeVisible();
  await expect(editor).toContainText(`original naslo doc edit seed ${unique}`);

  // 编辑 + 保存:脏徽标亮起 → 保存 → 脏徽标熄灭(保存态),随后 wire
  // 读回复核服务端字节(写后必观察:UI 状态不是证据)。
  await editor.click();
  await page.keyboard.press("ControlOrMeta+a");
  const firstEdit = `first edited roundtrip ${unique}`;
  await page.keyboard.type(firstEdit);
  const save = page.locator('[data-testid^="files-doc-save-"]');
  await save.click();
  await expect(page.locator('[data-testid^="files-doc-dirty-"]')).toBeHidden();
  await expect.poll(async () => await readViaApi(request, MD_PATH), { timeout: 30_000 })
    .toContain(firstEdit);

  // 外部写(SMB/CLI 等价形态:磁盘直写)→ 二次保存必须撞真实 409,
  // 冲突面板出现;覆盖保存=重观察后按新版本重提。
  const externalText = `external writer landed ${unique}\n`;
  writeFileSync(MD_DISK, externalText);
  await editor.click();
  await page.keyboard.press("ControlOrMeta+a");
  const secondEdit = `overwrite after conflict ${unique}`;
  await page.keyboard.type(secondEdit);
  await save.click();
  // 面板用类选择器(前缀 testid 连面板带三个按钮会撞 strict mode)。
  const conflict = page.locator("section.files-doc .files-doc-conflict");
  await expect(conflict).toBeVisible();
  await page.locator('[data-testid^="files-doc-conflict-overwrite-"]').click();
  await expect(page.locator('[data-testid^="files-doc-dirty-"]')).toBeHidden();
  await expect(conflict).toBeHidden();
  await expect.poll(async () => await readViaApi(request, MD_PATH), { timeout: 30_000 })
    .toContain(secondEdit);

  // 关闭重开:编辑器内容 = 服务端事实(不是本地残留的缓冲)。重开仍是
  // .md 默认预览模式,先切编辑。
  await page.locator('[data-testid^="files-doc-back-"]').click();
  await expect(page.locator("section.files-doc")).toHaveCount(0);
  await row.dblclick();
  await expect(page.locator('[data-testid^="files-doc-markdown-"]')).toContainText(secondEdit, { timeout: 15_000 });
  await page.locator('[data-testid^="files-doc-mode-"]').click();
  await expect(page.locator(".files-doc-editor .cm-content")).toContainText(secondEdit, { timeout: 15_000 });
});

test("pdf document: canvas renders and search counts the seeded token", async ({ page, request }) => {
  await seedPdf(request);
  await gotoRoot(page);
  await openFilesApp(page);
  await navigateToDocDir(page);
  const row = page.locator(".files-row", { hasText: PDF_NAME }).first();
  await expect(row).toBeVisible();
  await row.dblclick();
  // DOM 级取证:canvas 在不在、属性是什么、视口里有什么。
  let pdfDom = "";
  await expect.poll(async () => {
    pdfDom = await page.evaluate(() => {
      const byAttr = document.querySelector('[data-testid^="files-doc-pdf-page-"]');
      const canvases = Array.from(document.querySelectorAll("canvas")).map((c) => c.outerHTML.slice(0, 140));
      const viewport = document.querySelector(".files-doc-pdf");
      return JSON.stringify({
        byAttr: byAttr !== null ? byAttr.tagName : null,
        canvasCount: canvases.length,
        canvases,
        viewportHtmlLen: viewport !== null ? viewport.innerHTML.length : -1,
      });
    });
    console.log("PDFDOM", pdfDom.slice(0, 420));
    return (JSON.parse(pdfDom) as { byAttr: string | null }).byAttr !== null;
  }, { timeout: 30_000 }).toBe(true);

  const search = page.locator('[data-testid^="files-doc-pdf-search-"]');
  await search.fill(PDF_TOKEN);
  // 「{i} / {n}」数字词形与 locale 无关;唯一 token 恰一处命中。
  await expect(page.locator('[data-testid^="files-doc-pdf-matches-"]')).toHaveText(/1\s*\/\s*1/u);
  // 无匹配词形如实呈现(locale 相关——按 testid 断言元素,不猜文案)。
  await search.fill("no-such-token-anywhere");
  await expect(page.locator('[data-testid^="files-doc-pdf-matches-"]')).not.toHaveText(/\/ /u);
  await expect(page.locator('[data-testid^="files-doc-pdf-matches-"]')).not.toBeEmpty();
});
