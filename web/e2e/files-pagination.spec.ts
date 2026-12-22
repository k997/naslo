/*
 * Files 滚动到底 cursor 分页全链钉测(naslo-ooq0,真后端 cmd/nasd-e2e):
 *
 *   Files 列表滚动到已加载尾部 → 虚拟列表 onWindowChange
 *   (web/src/apps/filesApp/filesApp.ts:357-365)→ 带 cursor 的续页拉取 →
 *   下一页条目追加渲染。
 *
 * 钉死的服务端事实(不发明):
 *   - 列表按名字字节字典序排序,cursor 是排他 after
 *     (internal/domain/files/datapath.go ListDir:sort.Strings +
 *     sort.SearchStrings);
 *   - limit 默认 100、上限 500(internal/api/files.go defaultListLimit /
 *     MaxListLimit;web/src/api/files.ts 头注释同源)——105 个种子 >
 *     100,首页必留续页;
 *   - 上传是 NOREPLACE:目标已存在则发布拒绝
 *     (internal/domain/files/upload_service.go "never overwrites")——
 *     种入必须幂等:先 list 已存在集合,缺的才上传,已存在视为已种入。
 *
 * 钉死的客户端事实:
 *   - 滚动容器是 .files-list(filesApp.ts listEl;files.css overflow-y:
 *     auto),虚拟列表 sizer 承载全量行高,programmatic scrollTop 在真实
 *     浏览器触发原生 scroll → virtual-core 重算窗口 → paint →
 *     onWindowChange(virtualList.ts / ui/virtual.ts);
 *   - 组件挂载时恰好一次初始 load(true)(filesApp.ts "Initial paint +
 *     first page");SSE 重列只在 files.changed/resync 到达时发生,而种入
 *     全部完成于 Files 窗口打开之前——事件没有订阅者,打开后没有残留
 *     事件,初始请求数因此确定为 1(新订阅只收 hello,不发 resync,
 *     internal/events/sse.go)。
 *
 * 证据链(wire + UI 双腿,无 sleep 硬等):
 *   1. API 幂等种入 105 条(名字零填充保证字典序=数值序),写后重新翻页
 *      list 复核服务端实际可见(写后必观察,上传 ACK 不是证据);
 *   2. 打开 Files → 首页态:首条种子可见、末条种子不在 DOM、list 请求
 *      恰 1 个且不带 cursor;
 *   3. locator.evaluate 设 scrollTop 到已加载尾部(真实原生滚动);
 *   4. wire 证据:出现带非空 cursor 的续页请求(expect.poll);
 *   5. 再贴一次新底(续页把 sizer 拉高)→ UI 证据:末条种子(page-e2e-104)
 *      追加渲染可见。
 */
import { mkdirSync } from "node:fs";
import { join } from "node:path";
import {
  expect,
  test,
  type APIRequestContext,
  type Page,
} from "@playwright/test";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "../src/api/client.ts";
import { desktopInstance } from "./instances.ts";
import { filesListScroller, scrollListAndStick } from "./filesScroller";
import { tusUploadSeed } from "./tus.ts";

// Files 打开的默认位置:rootId "spc-e2e" 在 "/"(filesApp.ts first covered Storage
// + parseResourceKey;wire path "" = 根,harness 视根 .e2e-data/data)。页界夹具
// 放进独立目录,避免与并行 E2E 的根目录列表争抢默认 100 条首页。
const ROOT_ID = "spc-e2e";
const LIST_PATH = "/api/v1/files/list";
const PAGE_DIR = "0-imqf/page-e2e";
const PAGE_DIR_ON_DISK = join(desktopInstance.data, "data", PAGE_DIR);
// > 服务端默认页大小 100(internal/api/files.go defaultListLimit)。
const SEED_COUNT = 105;
/** 零填充 3 位:sort.Strings 字节字典序下数值序 == 字典序。 */
function seedName(i: number): string {
  return `page-e2e-${String(i).padStart(3, "0")}.txt`;
}

interface ListWirePage {
  entries: Array<{ name: string }>;
  nextCursor?: string;
  complete: boolean;
}

/** CSRF 回显头(naslo-f10):storageState 里的 naslo_csrf——
 * APIRequestContext 自动携带 cookie jar,但不自动做 double-submit,unsafe
 * 直连调用必须手动回显(与 web/src/api/client.ts buildRequest 同构)。 */
async function csrfEcho(req: APIRequestContext): Promise<Record<string, string>> {
  const state = await req.storageState();
  const csrf = state.cookies.find((c) => c.name === CSRF_COOKIE_NAME)?.value;
  if (csrf === undefined) {
    throw new Error(`files-pagination: no ${CSRF_COOKIE_NAME} cookie in storageState`);
  }
  return { [CSRF_HEADER_NAME]: csrf };
}

/** list 一页(POST = unsafe,需 CSRF 回显);失败带响应体逐字报错
 * (lessons: 无证据不归因)。limit 500 = 服务端单页上限。 */
async function listPage(req: APIRequestContext, cursor: string): Promise<ListWirePage> {
  const res = await req.post(LIST_PATH, {
    data: { rootId: ROOT_ID, path: PAGE_DIR, limit: 500, ...(cursor === "" ? {} : { cursor }) },
    headers: await csrfEcho(req),
  });
  if (!res.ok()) {
    throw new Error(`files-pagination: POST ${LIST_PATH} → ${String(res.status())} ${await res.text()}`);
  }
  return (await res.json()) as ListWirePage;
}

/** 翻完整个目录:cursor 逐字回传(files.ts 契约),complete 或无 nextCursor 即止。 */
async function listAllNames(req: APIRequestContext): Promise<Set<string>> {
  const names = new Set<string>();
  let cursor = "";
  for (;;) {
    const page = await listPage(req, cursor);
    for (const e of page.entries) names.add(e.name);
    if (page.complete || page.nextCursor === undefined || page.nextCursor === "") return names;
    cursor = page.nextCursor;
  }
}

/** 上传一个小文件并发布:经真实 tus 面(OPTIONS 发现 → POST 创建携带
 * 声明长度与 rootId/path/整文件 SHA-256 元数据 → PATCH 追加,终块同一
 * 请求内校验并发布;助手见 e2e/tus.ts,wire 形态与 web/src/api/upload.ts
 * 及 internal/api/upload_tus.go 逐字段对齐——旧私有 create/chunk/commit
 * 面已随 naslo-gwd3 退役)。 */
async function uploadSeed(req: APIRequestContext, name: string): Promise<void> {
  await tusUploadSeed(
    req,
    {
      rootId: ROOT_ID,
      path: `${PAGE_DIR}/${name}`,
      body: Buffer.from(`naslo-ooq0 pagination seed: ${name}\n`),
    },
    "files-pagination",
  );
}

/** 幂等种入 105 个种子,写后重新读取服务端实际状态复核(写后必观察)。 */
async function seedEntries(req: APIRequestContext): Promise<void> {
  mkdirSync(PAGE_DIR_ON_DISK, { recursive: true });
  const existing = await listAllNames(req);
  for (let i = 0; i < SEED_COUNT; i++) {
    const name = seedName(i);
    if (existing.has(name)) continue; // NOREPLACE:复用 harness 的残留即已种入
    await uploadSeed(req, name);
  }
  const after = await listAllNames(req);
  const absent: string[] = [];
  for (let i = 0; i < SEED_COUNT; i++) {
    if (!after.has(seedName(i))) absent.push(seedName(i));
  }
  if (absent.length > 0) {
    throw new Error(`files-pagination: seeds missing on the server after upload: ${absent.join(", ")}`);
  }
}

/** goto 根页,带瞬态重试(files-acceptance 的 gotoRoot 同款,naslo-2euo 收口
 * 补齐:j95q 清扫(6b41411)只覆盖了 files-acceptance,本 spec(更早的
 * ooq0)的裸 goto 一直是 files 族仅存的缺口,全套偶发
 * ERR_NETWORK_CHANGED 即落在此处。naslo-j95q 已钉死机制:同机集成测试
 * 容器建删的 netlink 事件风暴触发 Chromium socket pool flush,goto 首连
 * 被取消——可能自愈的瞬态,递进退避重试;断言失败绝不重试。本票在
 * j95q 同款受控扰动(docker 容器建删 ~2/s 持续 170s,CPU 挤占 load 24+/12
 * 核)下 5 轮未能隔离复现,瞬态窗(首连恰撞 flush)属宿主时序,按类级
 * 已钉机制与本族既有重试语义收口(裁决记录见票 naslo-2euo notes)。 */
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
        `files-pagination: goto attempt ${String(attempt)} hit transient (${msg.split("\n")[0]?.slice(0, 100)}); retrying`,
      );
      await page.waitForTimeout(250 * attempt);
    }
  }
}

/** 打开 Files App(multi 实例):Launcher → Files → 等 App 根节点。 */
async function openFilesApp(page: Page): Promise<void> {
  await gotoRoot(page);
  await expect(page.getByTestId("desktop")).toBeVisible();
  await page.getByTestId("launcher-button").click();
  await page.getByTestId("launcher-app-files").click();
  await expect(page.locator('[data-testid^="app-files-"]').first()).toBeVisible();
  await page.locator(".files-row", { hasText: "0-imqf" }).first().click();
  await page.locator(".files-row", { hasText: "page-e2e" }).first().waitFor();
  await page.locator(".files-row", { hasText: "page-e2e" }).first().click();
}

test("scrolling the Files list to the loaded tail pulls the next cursor page and appends it", async ({ page, request }) => {
  await seedEntries(request);

  // wire 证据收集:每次 files/list 请求体(cursor 字段有无)。
  const listBodies: Array<{ cursor?: string; path?: string }> = [];
  page.on("request", (r) => {
    if (r.method() === "POST" && r.url().endsWith(LIST_PATH)) {
      listBodies.push(JSON.parse(r.postData() ?? "{}") as { cursor?: string; path?: string });
    }
  });

  await openFilesApp(page);
  // 滚动面定位经共享面(naslo-6tbiy,filesScroller.ts):排序表头入树后
  // 裸前缀按 DOM 序先命中表头,scrollTop 写到表头是无效写,续页永不触发。
  const list = filesListScroller(page);
  await expect(list).toBeVisible();

  // 首页态:第一页已渲染(page-e2e-000 是种子里字典序最靠前者);末条
  // 种子未加载(排序在 100 条首页之外);初始加载恰好 1 个请求且无 cursor。
  await expect(page.locator(".files-row", { hasText: seedName(0) }).first()).toBeVisible();
  await expect(page.locator(".files-row", { hasText: seedName(SEED_COUNT - 1) })).toHaveCount(0);
  const pageDirBodies = listBodies.filter((body) => body.path === PAGE_DIR);
  expect(pageDirBodies, "the isolated directory's initial listing issues exactly one request").toHaveLength(1);
  expect(pageDirBodies[0]?.cursor ?? "", "the initial request carries no cursor").toBe("");

  // 真实滚动:滚到已加载尾部。原生 scroll 事件 → virtualList
  // onWindowChange → cursor 续页(filesApp.ts:357-365)。
  await list.evaluate((el) => {
    el.scrollTop = el.scrollHeight;
  });

  // wire 证据:续页请求带非空 cursor(服务端签名的 opaque 串逐字回传)。
  await expect
    .poll(
      () => listBodies.filter((b) => b.path === PAGE_DIR && (b.cursor ?? "") !== "").length,
      { timeout: 15_000 },
    )
    .toBeGreaterThanOrEqual(1);

  // 贴住追加后的新底:续页把 sizer 拉高,再滚一次保证末尾行进入渲染窗口。
  await list.evaluate((el) => {
    el.scrollTop = el.scrollHeight;
  });

  // UI 证据:末条种子(page-e2e-104)已追加渲染。
  await expect(page.locator(".files-row", { hasText: seedName(SEED_COUNT - 1) }).first()).toBeVisible();
});
