/*
 * files-sse-relist.spec.ts — SSE 重列全链与 410 RESCAN 游标失效真浏览器钉测
 * (naslo-imqf ②;真后端 cmd/nasd-e2e)。
 *
 * 隔离纪律:两个用例的全部夹具都在 0-imqf/ 之下的各自子目录里
 * (sse-e2e/ 与 rescan-e2e/),共享根目录只多一个目录行——整仓 e2e 多 worker 并行跑,
 * 根列表是别人的断言面(文件按字节字典序分页),根级夹具会把页界推得
 * 满场跑(实测把 files-acceptance 的续页断言挤红)。
 *
 * ①SSE relist(files.changed → SWR 保行 → 原子替换):窗口外的 API 上传
 *   在总线上发布 files.changed(naslo-53j.3 发布器,真实组合根),Files
 *   窗口的订阅(filesApp.ts subscribeFilesChanged)自动 head 重列:
 *     - 重列在途时旧行保持渲染(SWR,naslo-7rxz:清行会把 sizer 清零、
 *       scrollTop 被浏览器钳到 0);
 *     - 新页落地是原子替换(新文件可见,不是拼接进旧集合);
 *     - scrollTop 在重列前后不变。
 *   与 files-acceptance 的「本窗口自己的传输完成 → SSE 自动重列」相对,
 *   这里钉的是窗口外事实源 → SSE → 重列的全链。
 *
 * ②410 RESCAN(游标代际绑定,NX-0388):续页 cursor 绑定签发时的目录
 *   身份(rootId+path+dev/ino,internal/api/files_token.go)——目录被中途
 *   替换后重放旧 cursor 一律 410 RESCAN_REQUIRED;客户端唯一正确处理是
 *   丢弃本地页、从 head 重列,绝不跨代拼接。注入方式:route 拦截第一个
 *   带 cursor 的续页请求,handler 里同步替换 harness 视根里的目录
 *   incarnation(rm+mkdir+marker,files-acceptance 直写 .e2e-data/data 的
 *   既有先例),再放行——服务端核验 dev/ino 失配,确定性 410。种子用
 *   直接落盘(不经上传面):上传面会向总线发布 105 条 files.changed,
 *   纯噪声;被测的是 cursor 代际,不是发布面。
 *
 * 证据纪律:wire(UI 发出的请求体/响应码)与 UI(行渲染)双腿,零 sleep
 * 硬等;每条断言先证明能红(能红证据见提交信息)。
 */
import { mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { expect, test, type APIRequestContext, type Page } from "@playwright/test";
import { FILE_ROW_HEIGHT_PX } from "../src/apps/filesApp/virtualList.ts";
import { desktopInstance } from "./instances.ts";
import { filesListScroller, scrollListAndStick } from "./filesScroller";
import { tusUploadSeed } from "./tus.ts";

const ROOT_ID = "spc-e2e";
const LIST_PATH = "/api/v1/files/list";

/** 经真实 tus 面上传一个小文件并发布(旧私有上传面已随 naslo-gwd3 退役,
 * 助手见 e2e/tus.ts);终块发布的 files.changed 正是被测的发布面。 */
async function uploadSeed(req: APIRequestContext, path: string): Promise<void> {
  await tusUploadSeed(
    req,
    { rootId: ROOT_ID, path, body: Buffer.from(`naslo-imqf sse seed: ${path}\n`) },
    "files-sse-relist",
  );
}

/** goto 根页,带瞬态重试(naslo-j95q,files-acceptance gotoRoot 同形)。 */
const GOTO_TRANSIENT = ["ERR_NETWORK_CHANGED", "interrupted by another navigation"];

async function gotoRoot(page: Page): Promise<void> {
  for (let attempt = 1; ; attempt++) {
    try {
      await page.goto("/");
      return;
    } catch (e) {
      const msg = String(e);
      if (attempt >= 3 || !GOTO_TRANSIENT.some((t) => msg.includes(t))) throw e;
      console.warn(`files-sse-relist: goto attempt ${attempt} hit transient; retrying`);
      await page.waitForTimeout(250 * attempt);
    }
  }
}

async function openFilesApp(page: Page): Promise<void> {
  await gotoRoot(page);
  await expect(page.getByTestId("desktop")).toBeVisible();
  await page.getByTestId("launcher-button").click();
  await page.getByTestId("launcher-app-files").click();
  await expect(page.locator('[data-testid^="app-files-"]').first()).toBeVisible();
}

interface ListBody {
  rootId: string;
  path?: string;
  cursor?: string;
}

/** 收集 files/list 请求体(wire 证据:head 无 cursor / 续页带 cursor)。 */
function watchListBodies(page: Page): ListBody[] {
  const bodies: ListBody[] = [];
  page.on("request", (r) => {
    if (r.method() === "POST" && r.url().endsWith(LIST_PATH)) {
      bodies.push(JSON.parse(r.postData() ?? "{}") as ListBody);
    }
  });
  return bodies;
}

/** 进入子目录(点目录行 → navigateTo)并等该目录的 head 列表落地。 */
async function enterDir(page: Page, dir: string, bodies: ListBody[]): Promise<void> {
  await page.locator(".files-row", { hasText: "0-imqf" }).first().click();
  await page.locator(".files-row", { hasText: dir }).first().waitFor();
  await page.locator(".files-row", { hasText: dir }).first().click();
  await expect
    .poll(() => bodies.filter((b) => b.path === `0-imqf/${dir}` && (b.cursor ?? "") === "").length, { timeout: 15_000 })
    .toBeGreaterThanOrEqual(1);
}

test("files.changed from outside the window relists with SWR rows kept and atomic replacement", async ({ request, page }) => {
  // 夹具全部在 sse-e2e/ 子目录(隔离纪律见文件头):24 行基线直接落盘
  // (不经上传面——上传会发布 24 条 files.changed 纯噪声,且与并行
  // worker 争 sqlite 写);窗口外 newcomer 走真实上传面,终块发布的
  // files.changed 正是被测链的起点。
  const dir = "sse-e2e";
  const dirAbs = join(desktopInstance.data, "data/0-imqf/sse-e2e");
  rmSync(dirAbs, { recursive: true, force: true });
  mkdirSync(dirAbs, { recursive: true });
  const stamp = Date.now();
  // 24 行基线:scrollTop 断言需要一个真实可滚动的列表(3 行滚不动,
  // scrollHeight/3 被浏览器钳到 0)。
  const initial = Array.from({ length: 24 }, (_, i) => `sse-${String(i).padStart(2, "0")}-${stamp}.txt`);
  for (const name of initial) {
    writeFileSync(`${dirAbs}/${name}`, `baseline ${name}\n`);
  }

  const bodies = watchListBodies(page);
  await openFilesApp(page);
  await enterDir(page, dir, bodies);
  const list = filesListScroller(page);
  await expect(list).toBeVisible();
  await expect(page.locator(".files-row", { hasText: initial[0] }).first()).toBeVisible();

  // 滚到列表中部:重列前后 scrollTop 必须原样(naslo-7rxz 的回归面)。
  // 手势内重试(naslo-6tbiy):同 minimize-restore 的钳回竞态,每次迭
  // 代重做滚动直到钉住。
  // 滚到列表中部:重列前后 scrollTop 必须原样(naslo-7rxz 的回归面)。
  // 手势经共享面(naslo-6tbiy):定位到容器本体 + 钳回竞态手势内重试。
  await scrollListAndStick(page, "third");
  const scrollTopBefore = await filesListScroller(page).evaluate((el) => el.scrollTop);
  expect(scrollTopBefore).toBeGreaterThan(0);

  // 拖慢下一次 head 重列的响应(800ms 在途窗口):SSE 到达后重列在途,
  // 旧行必须保持渲染。自完成的慢 handler;处置竞态在收尾——见下方
  // unrouteAll({behavior:"wait"}) 注释(naslo-sd2w:裸 unroute 会把在途
  // 请求强制放行,handler 醒来再 continue 即红)。
  await page.route(LIST_PATH, async (route) => {
    await page.waitForTimeout(800);
    await route.continue();
  });

  // 窗口外事实源:API 上传 newcomer → 服务端发布 files.changed → 窗口
  // 自动重列。
  const newcomer = `sse-new-${stamp}.txt`;
  await uploadSeed(request, `0-imqf/${dir}/${newcomer}`);

  // wire 证据:重列 head 请求发出(该目录、无 cursor)——初始列头之外
  // 至少一次。
  const headBodies = (): number => bodies.filter((b) => b.path === `0-imqf/${dir}` && (b.cursor ?? "") === "").length;
  const headsBefore = headBodies();
  await expect.poll(headBodies, { timeout: 15_000 }).toBeGreaterThan(headsBefore);

  // SWR 保行:重列在途(响应未归),旧行照常可见、scrollTop 未动。
  await expect(page.locator(".files-row", { hasText: initial[0] }).first()).toBeVisible();
  expect(await list.evaluate((el) => el.scrollTop)).toBe(scrollTopBefore);
  expect(bodies.at(-1)?.cursor ?? "").toBe("");

  // 原子替换:重列完成后新文件渲染;旧行仍在(同目录新页含全部既有条目);
  // scrollTop 存活(行集合只增不改序)。数据面先钉:sizer 精确 = 25 行
  // (拼接会是 49,清行归零;诊断证据:重列 200 响应 25 entries 全量原子
  // 落地,newcomer 按字典序排末位——o2t5 行高/窗口几何后默认滚动位挂不
  // 进虚拟窗口,行级断言先滚进窗口(revealRow 惯例),断言语义不减弱)。
  const sizer = list.locator(".files-list-sizer");
  await expect
    .poll(() => sizer.evaluate((el) => el.style.height), { timeout: 15_000 })
    .toBe(`${String((initial.length + 1) * FILE_ROW_HEIGHT_PX)}px`);
  expect(await list.evaluate((el) => el.scrollTop)).toBe(scrollTopBefore);
  await expect
    .poll(
      async () => {
        if ((await page.locator(".files-row", { hasText: newcomer }).count()) > 0) return true;
        await list.evaluate((el) => {
          el.scrollTop = el.scrollHeight;
        });
        return false;
      },
      { message: "newcomer 行挂进虚拟窗口(滚动 reveal)", timeout: 15_000 },
    )
    .toBe(true);
  await expect(page.locator(".files-row", { hasText: newcomer }).first()).toBeVisible();
  // 滚回顶:旧集合仍在(replacement 保留旧行,不是清了重画)。
  await list.evaluate((el) => {
    el.scrollTop = 0;
  });
  await expect(page.locator(".files-row", { hasText: initial[0] }).first()).toBeVisible();
  expect(await list.evaluate((el) => el.scrollTop)).toBe(0);
  // 确定性复现「重列在途时收尾」(naslo-sd2w):第二个窗口外上传在全部
  // 断言之后、unroute 之前发布 files.changed → 第二次 head 重列请求撞上
  // 仍挂着的 800ms 慢 handler——测试此刻返回,handler 还在等。全量并行
  // 轮里其它 spec 的上传就是这样的窗口外事实源(修前红:Playwright 判
  // "page.waitForTimeout: Test ended." while running route callback)。
  const lateHeads = headBodies();
  await uploadSeed(request, `0-imqf/${dir}/sse-late-${stamp}.txt`);
  await expect.poll(headBodies, { timeout: 15_000 }).toBeGreaterThan(lateHeads);
  // unrouteAll({behavior:"wait"}):等在途 handler 完整走完 800ms 睡眠与
  // continue 才拆路由——Playwright 1.63 唯一不吞错、不强制放行在途请求的
  // 收尾词形(裸 unroute/removeHandler 立即强制放行,handler 醒来再
  // continue 判 "Route is already handled!";不拆直接返回则判
  // "Test ended" 红)。写后必观察,不是 ignoreErrors 掩盖。
  await page.unrouteAll({ behavior: "wait" });
});

test("a cursor the server cannot honor answers 410 RESCAN and the window relists from the head", async ({ page, request }) => {
  // 前提闸(naslo-6tbiy):本腿的被测行为依赖「目录替换可观察」——cursor
  // 代际绑定 (dev, ino, btime),不报 STATX_BTIME 的文件系统上 rm+mkdir
  // 的同号复用让换入代际不可见(注:dev+ino 相同才走到 btime 比较),
  // 410 不发。harness 启动探测数据目录能力,不可观察即诚实缺席 skip。
  const harnessInfo = JSON.parse(readFileSync(`${desktopInstance.data}/harness.json`, "utf8")) as {
    btimeAvailable?: boolean;
  };
  if (harnessInfo.btimeAvailable === false) {
    test.skip(true, "replacement observability (statx btime) unavailable on this fs — the injected same-name replacement is invisible to the cursor incarnation binding; typed skip (naslo-6tbiy)");
  }
  const dir = "rescan-e2e";
  const dirAbs = join(desktopInstance.data, "data/0-imqf/rescan-e2e");

  // 105 个条目直接落盘(> 服务端默认页大小 100;不经上传面的理由见
  // 文件头)。
  rmSync(dirAbs, { recursive: true, force: true });
  mkdirSync(dirAbs, { recursive: true });
  const stamp = Date.now();
  for (let i = 0; i < 105; i++) {
    writeFileSync(`${dirAbs}/scan-${stamp}-${String(i).padStart(3, "0")}.txt`, `rescan seed ${i}\n`);
  }

  const bodies = watchListBodies(page);
  const statuses: Array<{ cursor: string; path: string; status: number }> = [];
  let failedReqs = 0;
  page.on("requestfailed", (r) => {
    if (r.url().endsWith(LIST_PATH)) {
      failedReqs++;
      console.warn("LIST REQ FAILED:", r.failure()?.errorText);
    }
  });
  page.on("response", async (r) => {
    if (r.request().method() === "POST" && r.url().endsWith(LIST_PATH)) {
      const body = JSON.parse(r.request().postData() ?? "{}") as ListBody;
      statuses.push({ cursor: body.cursor ?? "", path: body.path ?? "", status: r.status() });
    }
  });

  await openFilesApp(page);
  await enterDir(page, dir, bodies);
  const firstName = `scan-${stamp}-000.txt`;
  await expect(page.locator(".files-row", { hasText: firstName }).first()).toBeVisible();

  // 拦截续页请求:handler 同步替换目录 incarnation(rm+mkdir+marker),
  // 再放行——cursor 绑定的 dev/ino 已失配,服务端必须 410 RESCAN_REQUIRED。
  await page.route(LIST_PATH, async (route) => {
    const body = JSON.parse(route.request().postData() ?? "{}") as ListBody;
    if (body.path === `0-imqf/${dir}` && (body.cursor ?? "") !== "") {
      rmSync(dirAbs, { recursive: true });
      mkdirSync(dirAbs, { recursive: true });
      writeFileSync(`${dirAbs}/reborn-marker.txt`, "the directory was replaced mid-walk\n");
    }
    await route.continue();
  });

  // 滚到已加载尾部 → 续页(带旧 cursor)→ 410 → 客户端 head 重列。
  // 首页刚渲染完的第一次贴底滚动存在竞态(window-at-tail 触发器尚未
  // 布防时 scroll 不发续页),按真实用户行为持续贴底滚动,直到续页落地。
  try {
    await expect
    .poll(async () => {
      await filesListScroller(page).evaluate((el) => {
        el.scrollTop = el.scrollHeight;
      });
      await page.waitForTimeout(150);
      return statuses.find((s) => s.cursor !== "")?.status;
    }, { timeout: 45_000 })
    .toBe(410);
  } catch (e) {
    // 失败现场带 runner 侧实测:三通道 btime(mask/值)——裁决「身份
    // 比较为何判同」的观察底料(naslo-6tbiy)。
    const probes = await request.get(
      `/e2e/debug-dir-btime?path=0-imqf/${encodeURIComponent(dir)}`,
    );
    throw new Error(
      `cursor requests never answered 410 (statuses=${JSON.stringify(statuses.map((x) => x.status))}); ` +
        `dir btime probes: ${JSON.stringify(await probes.json())}`,
      { cause: e },
    );
  }
  // 收尾同款(naslo-sd2w):410 落地后客户端的 head 重列请求同样过本路由,
  // 拆除必须等在途 handler 走完(裸 unroute 强制放行在途请求,handler 再
  // continue 即 "Route is already handled!" 红)。
  await page.unrouteAll({ behavior: "wait" });

  // wire 证据:410 之后立即有一次 head 重列(cursor "")。
  await expect
    .poll(() => {
      const i = statuses.findIndex((s) => s.cursor !== "" && s.status === 410);
      const after = i >= 0 ? statuses.slice(i + 1) : [];
      return after.some((s) => s.cursor === "" && s.path === `0-imqf/${dir}`)
        ? "ok"
        : `statuses=${JSON.stringify(statuses)} failedReq=${failedReqs}`;
    }, { timeout: 15_000 })
    .toBe("ok");

  // UI 证据:新代际的事实原样渲染(marker),旧代际的行没有被拼接保留。
  await expect(page.locator(".files-row", { hasText: "reborn-marker.txt" }).first()).toBeVisible({ timeout: 15_000 });
  await expect(page.locator(".files-row", { hasText: firstName })).toHaveCount(0);
});
