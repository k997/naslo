/*
 * Files App 验收 e2e(naslo-53j.3 验收标准,真后端 cmd/nasd-e2e):
 *
 *   1. 上传中断不伪报 —— 中途停止传输,面板如实呈现"已停止"+服务端已
 *      回执 frontier,绝不出现"已完成";续传后真实提交,文件经
 *      files.changed(SSE)刷新出现在列表里。
 *   2. 撤权后 403 如实呈现 —— 故障注入 gateway 的 typed
 *      PERMISSION_DENIED,就地错误框逐字呈现服务端答案。
 *   3. 无权限不泄漏资源名 —— 上一条的等式断言即证明:呈现文本与
 *      服务端 message 逐字相等,不含任何资源名。
 *   4. (附加)COMMIT_UNCERTAIN 一等呈现 —— 走 domain 的 SyncDir 真实缝
 *      注入发布窗口:面板呈现"结果不明"+提示+逐字服务端答案,绝不渲染
 *      为成功;文件同时真实可见(效果已发生)。
 *   5. (naslo-f10)CSRF 门负例 —— 带会话 cookie 的 unsafe 直连调用,
 *      双提交三种失败形状给同一个 typed 403;正例对照回显一致放行。
 *   6. (naslo-e5cw)小文件下载 committed 腿 —— runner 的流式直写分支
 *      (showSaveFilePicker):原生保存对话框 Playwright 驱动不了,picker
 *      本身桩成收集分片的 fake writable,其余全部真实(真后端 files/read
 *      字节流、真实 runner 循环、真实面板状态机);终态后逐字节比对。
 *
 * 确定性手段:上传中断用 Playwright route 把第 2 块起的 chunk 请求
 * 挂起(offset=0 的第 1 块放行)——进度走到 48%(=第 1 块 8 MiB 已被
 * 服务端回执)后点击停止,无竞态。
 *
 * 与 files-pagination 的同场隔离(naslo-fbsv 尾项实测钉出):pagination
 * 的 105 个 page-e2e-* 种子按设计常驻根目录(naslo-ooq0:幂等复用残留,
 * 无清理),字节字典序排在 big.bin 之后的本 spec 目标文件之前,同场时
 * 目标不在首页(默认 limit 100)。因此本 spec 对「目标可见」的断言一律
 * 不依赖首页:wire 面全量 cursor 翻页(listAllNames),UI 面沿列表滚动
 * 续页直到目标行渲染(revealRow)。断言语义不减弱,仅隔离加固。
 *
 * 7. (naslo-4gmm)tus 通道 401 即拆页 —— 上传面一切请求被 route 层答
 *    401,真浏览器里 tus-js-client 的 XHR 401 触发 client.ts 的同一全局
 *    401 事件,路由立即拆桌面落 login(与 zy54 logout 204 同一机制;
 *    「等下一个 30s status 轮询才拆」的旧语义被此腿逐字否决)。隔离注:
 *    401 是 route 层伪造,共享 storageState 会话在服务端始终有效——无
 *    吊销即无账本互杀,不走 zy54 的自建自毁配方;拆页是纯客户端行为,
 *    router 的 on401 不做服务端二次探测(router.ts on401 → mount login)。
 */
import { mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import {
  expect,
  request as playwrightRequest,
  test,
  type APIRequestContext,
  type Page,
} from "@playwright/test";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "../src/api/client.ts";
import { desktopInstance } from "./instances.ts";

// Files harness 注册的 Storage 根(files-pagination 同款;oivm.2 后 wire
// 面不再收未注册的 "main",roots 枚举见 GET /api/v1/files/roots)。
const ROOT_ID = "spc-e2e";

const CHUNK = 8 << 20; // 与 api/upload.ts MAX_UPLOAD_CHUNK_BYTES 同值

// 会话 cookie 名(internal/api/setup.go SessionCookieName;client.ts 不导出)。
const SESSION_COOKIE_NAME = "naslo_session";

/** CSRF 回显头(naslo-f10):storageState 里的 naslo_csrf——APIRequestContext
 * 自动携带 cookie jar,但不自动做 double-submit,直连 API 的 unsafe 调用
 * 必须手动回显(与 web/src/api/client.ts buildRequest 同构)。 */
async function csrfEcho(req: APIRequestContext): Promise<Record<string, string>> {
  const state = await req.storageState();
  const csrf = state.cookies.find((c) => c.name === CSRF_COOKIE_NAME)?.value;
  if (csrf === undefined) {
    throw new Error(`files-acceptance: no ${CSRF_COOKIE_NAME} cookie in storageState`);
  }
  return { [CSRF_HEADER_NAME]: csrf };
}

/** goto 根页,带瞬态重试(naslo-j95q 诊断):同机多票集成测试滚动建删
 * docker 容器,netlink link/address 事件风暴(实测 60s 1480 行、docker
 * events 62 条/20s)触发 Chromium socket pool flush,新建连接(含 goto 的
 * 第一个请求)被取消报 ERR_NETWORK_CHANGED;其立即重试还会撞上 Chromium
 * 切换 chrome-error 页的次生竞态("interrupted by another navigation")。
 * 两类都是「可能自愈」的瞬态(lessons 原则 6:重试区分瞬态与确定性)——
 * 仅对这两类各按递进退避重试并大声留痕;断言失败绝不重试,page-level
 * retries=0 纪律不破。 */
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
        `files-acceptance: goto attempt ${attempt} hit transient (${msg.split("\n")[0]?.slice(0, 100)}); retrying`,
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
}

async function openTransferPanel(page: Page): Promise<void> {
  await page.getByTestId("transfer-panel-toggle").click();
  await expect(page.getByTestId("transfer-panel")).toBeVisible();
}

/** 翻完整目录的 wire 证据(limit 500 + cursor 逐页)。首页(默认 100
 * 条)在 files-pagination 的 105 个常驻种子同场时装不下目标条目
 * (naslo-ooq0 的种子按设计复用残留、不清理;secret/uncertain 按字节
 * 字典序排在 page-e2e-* 之后)——「服务端真实可见」必须枚举到底,
 * 不能只看首页。 */
async function listAllNames(req: APIRequestContext): Promise<Set<string>> {
  const names = new Set<string>();
  let cursor = "";
  for (;;) {
    const res = await req.post("/api/v1/files/list", {
      data: { rootId: ROOT_ID, path: "", limit: 500, ...(cursor === "" ? {} : { cursor }) },
      headers: await csrfEcho(req),
    });
    if (!res.ok()) {
      throw new Error(`files-acceptance: POST /api/v1/files/list → ${String(res.status())} ${await res.text()}`);
    }
    const page = (await res.json()) as { entries: Array<{ name: string }>; nextCursor?: string; complete?: boolean };
    for (const e of page.entries) names.add(e.name);
    if (page.complete || page.nextCursor === undefined || page.nextCursor === "") return names;
    cursor = page.nextCursor;
  }
}

/** 让目标行真实渲染进 Files 列表:沿列表向后滚动触发 cursor 续页
 * (filesApp onWindowChange → 续页追加,pagination spec 钉的同一机制),
 * 直到目标行进入渲染窗口。列表按字节字典序、服务端分页有限——循环
 * 有界,目标永不出现则是真红。 */
async function revealRow(page: Page, name: string): Promise<void> {
  const list = page.locator('[data-testid^="files-list-"]').first();
  await expect(list).toBeVisible();
  await expect
    .poll(
      async () => {
        if ((await page.locator(".files-row", { hasText: name }).count()) > 0) return true;
        await list.evaluate((el) => {
          el.scrollTop = el.scrollHeight;
        });
        return false;
      },
      { message: `目标行 ${name} 经 cursor 续页渲染进列表`, timeout: 30_000 },
    )
    .toBe(true);
  await expect(page.locator(".files-row", { hasText: name }).first()).toBeVisible();
}

test("upload interrupted at the frontier is never faked as success; resume publishes for real", async ({ page }) => {
  // 目标名每轮唯一(naslo-dtoe 连跑可重复性):常驻策略(naslo-ooq0)下
  // 同名目标会让第二轮的 commit 腿吃 TARGET_OCCUPIED(目标已占用)——
  // 那是另一条腿的语义,与本用例的「中断/续传」无关。名字唯一化让每轮
  // 真实走到同一条被测路径。
  const target = `big-${Date.now()}.bin`;
  await openFilesApp(page);

  // 确定性闸门:tus 第 1 块(offset=0)放行,其后所有 PATCH 挂起。
  const deferred: Array<{ abort: () => void }> = [];
  await page.route("**/api/v1/uploads/*", (route) => {
    if (route.request().method() !== "PATCH") {
      void route.fallback();
      return;
    }
    const off = Number(route.request().headers()["upload-offset"] ?? "0");
    if (off === 0) {
      void route.fallback();
      return;
    }
    deferred.push(route);
  });

  await page.setInputFiles('[data-testid^="files-upload-input-"]', {
    name: target,
    mimeType: "application/octet-stream",
    // 17 MiB 总量 = 2×8 MiB + 1 MiB,三块(Playwright 的 setInputFiles
    // buffer 上限 50 MB,别用 17×CHUNK——那是 136 MiB)。
    buffer: Buffer.alloc(2 * CHUNK + (1 << 20)),
  });

  await openTransferPanel(page);
  const item = page.locator('[data-testid^="transfer-item-"]').first();
  // 30s 预算(naslo-j95q):CPU 饥饿下面板/会话创建的 CDP 往返实测 13s+。
  await expect(item).toBeVisible({ timeout: 30_000 });
  await expect(item).toHaveAttribute("data-state", "active", { timeout: 30_000 });

  // 第 1 块已回执:进度 = round(8 MiB / 17 MiB × 100) = 47;第 2 块被闸门挂起。
  // 90s 预算(naslo-j95q):CPU 饥饿高峰下(同机多票测试+宿主超售,
  // load 50-70/12 核)第 1 块的切片/SHA-256/fetch/服务端校验全链实测有
  // 60s+ 长尾(10 轮验收 r4:aria-valuenow 停 0 满 60s,fetch 未 reject、
  // 无错误——纯慢非错);30s 原预算把传输中的会话误判为死。
  const progress = item.locator('[data-testid^="transfer-progress-"]');
  await expect(progress).toHaveAttribute("aria-valuenow", "47", { timeout: 90_000 });
  // Prove the wire gate actually held a request; progress alone can pass
  // by coincidence while an ungated upload is racing to completion.
  await expect.poll(() => deferred.length).toBeGreaterThan(0);

  // 中途停止:诚实呈现"已停止 + 服务端已回执的 48%",绝非"已完成"。
  await item.getByTestId(/^files-transfer-cancel-/).click();
  await expect(item).toHaveAttribute("data-state", "aborted");
  await expect(progress).toHaveAttribute("aria-valuenow", "47");
  await expect(item.locator('[data-testid^="transfer-state-"]')).toHaveText("Stopped");
  for (const d of deferred) d.abort();
  await page.unrouteAll({ behavior: "ignoreErrors" });

  // 停止≠发布:根目录里没有这个文件(会话在服务端仍 ACTIVE)。
  await expect(page.locator(".files-row", { hasText: target })).toHaveCount(0);

  // 续传:服务端 frontier 是唯一权威——从 8 MiB 继续,补齐并提交。
  await item.getByTestId(/^files-transfer-resume-/).click();
  await expect(item).toHaveAttribute("data-state", "committed", { timeout: 60_000 });
  await expect(progress).toHaveAttribute("aria-valuenow", "100");

  // commit 成功发布 files.changed → Files 窗口经 SSE 自动重列,文件出现。
  await expect(page.locator(".files-row", { hasText: target }).first()).toBeVisible({
    timeout: 15_000,
  });
});

test("naslo-4gmm: a 401 on the tus upload channel tears the desktop down to login at once", async ({ page }) => {
  await openFilesApp(page);

  // 闸:tus 通道一切请求(创建 POST + 资源 PATCH/HEAD)一律答 401。
  // 与中断腿的挂起闸同配方,只是应答换成一票否决的 401。
  await page.route("**/api/v1/uploads/*", (route) =>
    route.fulfill({
      status: 401,
      contentType: "text/plain",
      body: "UNAUTHORIZED: account: session required",
    }),
  );

  // naslo-qz46:会话死亡的确定性信号是「401 应答码到达页面」——upload.ts
  // 的 onAfterResponse 在同一响应上同步 raise401Event,路由随即拆页。先把
  // 等待锚在该响应事件上再投喂文件:setInputFiles 的 CDP 往返 + tus 客户
  // 端启动 + 创建 POST 出线的全部长尾(naslo-j95q 实测 13-38s 调度延迟)
  // 都在信号之前,不占断言窗;断言窗只剩纯客户端的拆页传播。route.fulfill
  // 的应答照发 response 事件(实测钉死);HEAD 穿透被闸拦下同样答 401,
  // status===401 恰好唯一刻划通道上的被否决请求。
  // 上传发起以 wire 证据钉住、手势内重试(naslo-6tbiy):setInputFiles
  // 的 CDP 往返 + tus 客户端启动撞上窗口重渲染时,change 落在游离 input
  // 上——通道零请求,401 永不到来。每次迭代重做手势直到 wire 上出现
  // 401;route 闸保证每个手势的通道请求都答 401,重试不改变被测行为。
  let unauthorizedSeen = false;
  let unauthorizedStatus = 0;
  page.on("response", (r) => {
    if (r.url().includes("/api/v1/uploads/") && r.status() === 401) {
      unauthorizedSeen = true;
      unauthorizedStatus = r.status();
    }
  });
  const fileForUpload = {
    name: `tus401-${Date.now()}.bin`,
    mimeType: "application/octet-stream",
    buffer: Buffer.alloc(64),
  };
  await expect
    .poll(async () => {
      if (!unauthorizedSeen) {
        await page.setInputFiles('[data-testid^="files-upload-input-"]', fileForUpload);
        await page.waitForTimeout(300);
      }
      return unauthorizedSeen;
    }, { timeout: 30_000 })
    .toBe(true);

  // tus 通道 401 → raise401Event → 路由拆桌面落 login:不是行内失败后
  // 干等下一个 30s 轮询。行内 typed 拒绝也仍在(单测 upload.test.ts
  // naslo-4gmm 腿已钉),但拆页不必等它——事件在 onAfterResponse 同步
  // 触发。桌面节点被整体拆除(zy54 同款断言)。
  expect(unauthorizedStatus, "the upload-channel request was answered 401 on the wire").toBe(401);
  await expect(page.getByTestId("login-page")).toBeVisible({ timeout: 15_000 });
  await expect(page.getByTestId("desktop")).toHaveCount(0);
});

test("revoked access answers 403 verbatim and leaks no resource names", async ({ request, page }) => {
  // 真实文件落进本用例自己的落点目录(每轮唯一,naslo-2euo/e03b745 同款
  // 夹具隔离)——后端逐 fd 列举。落点不放视根:根目录是全家 spec 公共
  // contention 点,round5 实测 dir=视根时 6 workers 下他例的根列举仍会
  // 盗走 once shot(自身 reload 拿 200、行重渲染,error-context 在档);
  // dir 收窄到自己的目录后,once 只被自己目录的读取消费(naslo-lme7)。
  const dirName = `revoke-e2e-${Date.now()}`;
  mkdirSync(join(desktopInstance.data, "data", dirName), { recursive: true });
  writeFileSync(join(desktopInstance.data, "data", dirName, "secret-notes.txt"), "top secret contents\n");

  await openFilesApp(page);
  await revealRow(page, dirName);
  await page.locator(".files-row", { hasText: dirName }).first().click();
  await revealRow(page, "secret-notes.txt");

  // 注入"撤权":gateway 对本目录的下一次调用 typed PERMISSION_DENIED
  // (once 消费即失效)。dir 作用域(naslo-lme7,与 upload_commit_uncertain
  // 的 2euo 形状同源——「只咬本用例自己的落点」):无作用域时 6 workers
  // 共享的 harness 里任意 files gateway 调用都会吞掉全局 once shot,自身
  // reload 反而拿不到拒绝(round-full3:error box 13× resolved 但 hidden/空)。
  const armed = await request.post("/e2e/faults", {
    data: {
      kind: "files_permission_denied",
      once: true,
      dir: join(desktopInstance.data, "data", dirName),
    },
  });
  expect(armed.status()).toBe(200);

  await page.locator('[data-testid^="files-reload-"]').click();
  const errorBox = page.locator('[data-testid^="files-error-"]').first();
  await expect(errorBox).toBeVisible();
  // Lead with account guidance; keep the server answer in the closed
  // technical disclosure and remove rows from the prior authorization.
  const lead = errorBox.locator(".naslo-refusal-message");
  await expect(lead).toHaveText("Your account does not have permission for this action.");
  await expect(lead).not.toContainText("PERMISSION_DENIED");
  const details = errorBox.locator(".naslo-refusal-details");
  await expect(details).not.toHaveAttribute("open", "");
  await expect(page.locator(".files-row")).toHaveCount(0);
  await expect(page.locator('[data-testid^="files-upload-"]').first()).toBeDisabled();
  await expect(errorBox).not.toContainText("secret-notes");
  await details.locator("summary").click();
  await expect(details).toContainText("PERMISSION_DENIED");
  await expect(details).toContainText("files: access to this root was revoked");
  await expect(details).not.toContainText("secret-notes");
});

test("revocation is scoped to the armed directory: an unrelated listing never spends the once shot", async ({ request, page }) => {
  // 本用例自己的落点目录(每轮唯一,隔离同上):进目录、等行渲染完成之后
  // 才 arm——作用域内的读取(目录列举)在 arm 前已全部完成,arm 与自身
  // reload 之间不再有本页的落域内调用,也不给他例任何落域内调用(目录名
  // 唯一,无人列它)。
  const dirName = `revoke-scope-e2e-${Date.now()}`;
  mkdirSync(join(desktopInstance.data, "data", dirName), { recursive: true });
  writeFileSync(join(desktopInstance.data, "data", dirName, "scope-probe.txt"), "scope probe\n");

  await openFilesApp(page);
  await revealRow(page, dirName);
  await page.locator(".files-row", { hasText: dirName }).first().click();
  await revealRow(page, "scope-probe.txt");

  // 注入"撤权"(once),dir 收窄到本用例自己的落点(naslo-lme7,2euo 形状
  // 同源)。round5 实证:dir=视根不够——视根是全家 spec 公共 contention
  // 点,6 workers 下他例的根列举照样盗走 once shot。
  const armed = await request.post("/e2e/faults", {
    data: {
      kind: "files_permission_denied",
      once: true,
      dir: join(desktopInstance.data, "data", dirName),
    },
  });
  expect(armed.status()).toBe(200);

  // 因果有序的无关 gateway 调用:视根列举(round5 里真实盗走 shot 的正是
  // 这类调用)先于自身 reload 抵达 gateway——不靠时序竞速。dir 作用域后
  // 它必须直通:不得 403(作用域外不被咬),也不得消费 once(修前全局
  // 消费时,它要么自己吃 403、要么把 shot 盗走让自身 reload 拿 200——
  // round1/round2 红档两半各钉其一,存 test-artifacts/lme7-evidence/)。
  const unrelated = await request.post("/api/v1/files/list", {
    data: { rootId: ROOT_ID, path: "", limit: 10 },
    headers: await csrfEcho(request),
  });
  expect(unrelated.status()).not.toBe(403);

  await page.locator('[data-testid^="files-reload-"]').click();
  const errorBox = page.locator('[data-testid^="files-error-"]').first();
  await expect(errorBox).toBeVisible();
  await expect(page.locator(".files-row")).toHaveCount(0);
});

test("commit uncertainty is presented first-class: never success, effect visible", async ({ request, page }) => {
  // 走 domain 的 SyncDir 真实缝(发布窗口:rename 已发生、durable 未证)。
  // dir 作用域(naslo-2euo):粘性 once:false 只咬本用例自己的落点(视根
  // 根目录);无作用域时它会咬住 harness 内全部 commit,6 workers 下并行
  // 的 files-pagination 105 连发种入与 files-sse-relist 种入两轮全套逐字
  // 吃到注入的 FSYNC_FAILED(COMMIT_UNCERTAIN 503),结构性误伤在案。
  const armed = await request.post("/e2e/faults", {
    data: {
      kind: "upload_commit_uncertain",
      once: false,
      dir: join(desktopInstance.data, "data"),
    },
  });
  expect(armed.status()).toBe(200);
  try {
    await openFilesApp(page);
    // 目标名每轮唯一(naslo-dtoe 连跑可重复性,理由同 test 1):常驻策略
    // 下同名会让第二轮的提交腿吃 TARGET_OCCUPIED(failed),走不到被测的
    // UNCERTAIN 腿。
    const target = `uncertain-${Date.now()}.bin`;
    // 上传发起以 wire 证据钉住、手势内重试(naslo-6tbiy):filesApp 在
    // SSE/relist 时整窗重渲染,setInputFiles 与重渲染相撞则 change 派发
    // 到已被替换的游离 input 上——上传根本不发起(服务端零 uploads POST
    // 足迹,runner 四轮与本地串行同形复现)。每次迭代重做手势,直到
    // 服务端面看到会话创建 POST;sticky 注入下任一次成功的上传都会走进
    // 被测的 UNCERTAIN 腿,重试不改变被测行为。
    let uploadPosts = 0;
    page.on("request", (r) => {
      // 会话创建的 URL 带尾斜杠(/api/v1/uploads/,trace 实证)——用正则
      // 钉词形,漏匹配会让重试循环不停手连发会话。
      if (r.method() === "POST" && /\/api\/v1\/uploads\/?$/.test(r.url())) uploadPosts++;
    });
    const fileForUpload = {
      name: target,
      mimeType: "application/octet-stream",
      buffer: Buffer.alloc(1024),
    };
    await expect
      .poll(async () => {
        if (uploadPosts === 0) {
          await page.setInputFiles('[data-testid^="files-upload-input-"]', fileForUpload);
          await page.waitForTimeout(300);
        }
        return uploadPosts;
      }, { timeout: 30_000 })
      .toBeGreaterThan(0);

    // 回归栅栏(naslo-dtoe,恢复——naslo-rcavk 复核确认 toast 一直在:
    // markUploadUncertain patch 面板与 notify 同发,此前红是上传发起竞态
    // 使 UNCERTAIN 根本未发生,非呈现漂移):UNCERTAIN 经 notify 通道以
    // 永不自动消失的 error toast 呈现(慢机预算 60s,naslo-6tbiy);
    // 面板行随后钉住持久事实面(data-state + 逐字 COMMIT_UNCERTAIN)。
    await expect(page.getByTestId("notify-item")).toBeVisible({ timeout: 60_000 });
    await openTransferPanel(page);
    const item = page.locator('[data-testid^="transfer-item-"]', { hasText: target }).first();
    await expect(item).toHaveAttribute("data-state", "uncertain", { timeout: 45_000 });
    // 一等呈现:结果不明 + 服务端逐字答案(会话态 COMMIT_UNCERTAIN +
    // 注入的 fsync 原因);绝不渲染为"已完成"。
    await expect(item.locator('[data-testid^="transfer-state-"]')).toHaveText("Uncertain");
    await expect(item.locator('[data-testid^="transfer-error-"]')).toContainText(
      "COMMIT_UNCERTAIN",
    );

    // 效果已发生:发布窗口的文件在服务端真实可见(真后端证据;
    // 全量 cursor 翻页——首页在同场 105 个常驻种子下装不下它)。
    const names = await listAllNames(request);
    expect(names).toContain(target);

    // SSE(files.changed 在 UNCERTAIN 腿同样发布)驱动列表刷新;
    // 目标行在首页之外时沿列表翻页让它真实渲染。
    await revealRow(page, target);

    // 终态行可移除(stop=stop、dismiss=dismiss 是两个不同操作)。
    await item.getByTestId(/^files-transfer-dismiss-/).click();
    await expect(item).toHaveCount(0);
  } finally {
    // 只清本用例的 kind(naslo-6tbiy):workers 并行下故障库是共享面,
    // 全清会拆掉并行用例的粘性注入。
    await request.delete("/e2e/faults?kind=upload_commit_uncertain");
  }
});

test("small file download streams to disk and lands committed with byte-exact content", async ({ page }) => {
  // naslo-e5cw 下载腿:被测对象是 runner 的流式直写分支。showSaveFilePicker
  // 的原生保存对话框 Playwright 驱动不了,所以只有 picker 本身是桩(返回
  // 一个把每个 write 分片收进 window.__downloadLegSink 的 fake writable);
  // 其余全部真实:真后端 files/read 字节流、真实 runner 循环与面板状态机。
  // 断言三层:终态 committed + 进度 100、close 恰一次且未 abort(没留
  // 半截文件)、写进"文件"的字节与服务端文件逐字节相等。
  const target = "download-leg.txt";
  const contents = Buffer.from(Array.from({ length: 256 }, (_, i) => (i * 31 + 7) & 0xff));
  writeFileSync(join(desktopInstance.data, "data", target), contents);

  await page.addInitScript(() => {
    const w = window as unknown as {
      __downloadLegSink: Uint8Array[];
      __downloadLegClosed: number;
      __downloadLegAborted: boolean;
      showSaveFilePicker?: unknown;
    };
    w.__downloadLegSink = [];
    w.__downloadLegClosed = 0;
    w.__downloadLegAborted = false;
    w.showSaveFilePicker = async () => ({
      createWritable: async () => ({
        write: async (chunk: unknown) => {
          w.__downloadLegSink.push(chunk as Uint8Array);
        },
        close: async () => {
          w.__downloadLegClosed += 1;
        },
        abort: async () => {
          w.__downloadLegAborted = true;
        },
      }),
    });
  });

  await openFilesApp(page);
  await revealRow(page, target);
  const row = page.locator(".files-row", { hasText: target }).first();
  // 行内操作按钮 hover 才进入可点状态(files.css:opacity 0 + pointer-events none)。
  await row.hover();
  await row.locator('[data-testid^="files-entry-download-"]').click();

  await openTransferPanel(page);
  const item = page.locator('[data-testid^="transfer-item-"]').first();
  await expect(item).toBeVisible({ timeout: 30_000 });
  await expect(item).toHaveAttribute("data-state", "committed", { timeout: 60_000 });
  await expect(item.locator('[data-testid^="transfer-progress-"]')).toHaveAttribute(
    "aria-valuenow",
    "100",
  );

  const written = await page.evaluate(() => {
    const w = window as unknown as {
      __downloadLegSink: Uint8Array[];
      __downloadLegClosed: number;
      __downloadLegAborted: boolean;
    };
    const total = w.__downloadLegSink.reduce((n, c) => n + c.length, 0);
    const out = new Uint8Array(total);
    let off = 0;
    for (const c of w.__downloadLegSink) {
      out.set(c, off);
      off += c.length;
    }
    return { bytes: Array.from(out), closed: w.__downloadLegClosed, aborted: w.__downloadLegAborted };
  });
  expect(written.closed).toBe(1);
  expect(written.aborted).toBe(false);
  expect(Buffer.from(written.bytes).equals(contents)).toBe(true);
});

/*
 * CSRF double-submit 门(naslo-f10 验收,服务端 internal/api/csrf.go):
 * 带会话 cookie 的 unsafe 调用,双提交三种失败形状——(a) 不发头
 * (b) 头与 cookie 值不一致 (c) 只发头无 cookie——必须给同一个 typed
 * 拒绝:403 + 信封 code PERMISSION_DENIED + message 逐字
 * "api: CSRF validation failed",不区分失败种类、不回显任何一侧的值。
 * 正例对照:双 cookie + 一致回显 → 200(浏览器客户端由 client.ts 自动
 * 完成,上面三条 Files 验收即其回归;这里是直连 API 的手回显路径)。
 */
test("CSRF gate refuses session-cookie unsafe calls that fail double-submit with one typed answer", async ({ request }) => {
  const state = await request.storageState();
  const session = state.cookies.find((c) => c.name === SESSION_COOKIE_NAME)?.value;
  const csrf = state.cookies.find((c) => c.name === CSRF_COOKIE_NAME)?.value;
  if (session === undefined || csrf === undefined) {
    throw new Error("csrf gate spec: storageState is missing the session/CSRF cookie pair");
  }

  // 负例走干净的新 context:手工 Cookie 头精确控制形状(不带 storageState,
  // 不让 fixture 的 cookie jar 画蛇添足)。
  const legs = [
    { name: "header missing", cookie: `${SESSION_COOKIE_NAME}=${session}`, echo: undefined },
    {
      name: "header mismatches cookie",
      cookie: `${SESSION_COOKIE_NAME}=${session}; ${CSRF_COOKIE_NAME}=${csrf}`,
      echo: "0".repeat(64),
    },
    { name: "header without cookie", cookie: `${SESSION_COOKIE_NAME}=${session}`, echo: csrf },
  ] as const;
  for (const leg of legs) {
    const ctx = await playwrightRequest.newContext({
      // 与 playwright.config.ts 的 use.baseURL 同值(harness HTTPS 监听;
      // 实例事实经 e2e/instances.ts 单一来源,隔离运行随环境变量走)。
      baseURL: `https://${desktopInstance.addr}`,
      ignoreHTTPSErrors: true,
      extraHTTPHeaders: {
        Cookie: leg.cookie,
        ...(leg.echo === undefined ? {} : { [CSRF_HEADER_NAME]: leg.echo }),
      },
    });
    try {
      const res = await ctx.post("/api/v1/files/list", { data: { rootId: ROOT_ID, path: "" } });
      expect(res.status(), `${leg.name}: status`).toBe(403);
      const body = (await res.json()) as { error: { code: string; message: string } };
      expect(body.error.code, `${leg.name}: code`).toBe("PERMISSION_DENIED");
      expect(body.error.message, `${leg.name}: message`).toBe("api: CSRF validation failed");
    } finally {
      await ctx.dispose();
    }
  }

  // 正例对照:双 cookie(fixture jar 自动携带)+ 一致回显 → 200。
  const ok = await request.post("/api/v1/files/list", {
    data: { rootId: ROOT_ID, path: "" },
    headers: await csrfEcho(request),
  });
  expect(ok.status()).toBe(200);
});
