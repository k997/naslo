/*
 * Files 归档链路 Playwright 真后端 e2e(naslo-unoi;naslo-ndr9(a) 的
 * 浏览器层剩余腿)。
 *
 * 被测对象是 web UI 的归档全链在真后端 + 真浏览器下的行为——单元层
 * (filesApp.test.ts)把 fetch 全部 mock,naslo-twfx 后「选择 → 创建 →
 * HEAD 轮询 → requestRaw GET + 流式/受顶落盘」的字节腿在浏览器层由本
 * spec 钉住;API 层 e2e(internal/api/files_archive_e2e_test.go,04fb147)
 * 钉的是 HTTP 契约本身。两条腿互补,这里钉浏览器层:
 *
 *   1. 下载腿:行内勾选 → 创建归档(zip/download 默认值)→ 前端 HEAD
 *      轮询真实发生 → 归档 GET 骑同源 fetch(client 边界)取回字节 →
 *      saveArchiveBytes 流式写进保存桩的「文件」(picker 桩见
 *      stubArchiveSavePicker 头注释:原生保存对话框驱动不了,headless
 *      Chromium 里立即 AbortError;桩只换 picker,字节流与提交门全真):
 *        - 文件名词形 archive-{uid}.zip(picker 收到的 suggestedName,
 *          与服务端 Content-Disposition 同一事实);
 *        - cookie 同源:字节 GET 不带任何显式凭据,成功交付字节本身证明
 *          它骑了同源会话 cookie;负例对照——无 cookie 的直连 GET 对同
 *          一 URL 吃 401 "files: session required";
 *        - 字节真实:保存桩收到的全量 zip 解出唯一成员,与服务端源文件
 *          逐字节相等;close 恰一次且未 abort(没留半截文件);ETag 等
 *          于全量字节的 sha256(不可变下载面);
 *        - Range 面:带会话 cookie 的 Range GET 答 206 + Content-Range,
 *          分段字节与全量拼回一致。
 *   1b. 拒绝腿(naslo-twfx,route 拦截):HEAD 答 succeeded 后拦截归档
 *      GET——typed 409 envelope 腿断言逐字就地拒绝 + 重试动词在场、无
 *      download-started、保存桩 sink 空且 writable 从未打开(错误体绝
 *      不落成 .zip);401 腿断言全局会话死事件把桌面拆到 login(与 tus
 *      通道同一裁决)。
 *   2. 取消腿(确定性停靠,非时序竞态):e2e 故障注入 archive_stall 把
 *      域 handler 停在成员授权上(全链唯一带 ctx deadline 的授权调用,
 *      见 cmd/nasd-e2e/faults.go 文件头)——行已 running、生成未开始,
 *      前端 HEAD 轮询真实观察到 running;点取消 → POST
 *      /api/v1/operations/{id}/cancel → handler 协作退出 → UI 呈现
 *      cancelled 逐字文案、控件复位、无错误框;已取消的归档对 GET 给
 *      typed 409 DEPENDENCY_BLOCKED(取消 ≠ 下载授权);同一窗口随后
 *      再建一条归档真实走完——取消后面板诚实可用。
 *
 * interrupted→recover 腿不在浏览器层覆盖:触发真中断需要停止后端
 * runner(operation.Runner.Stop 在飞行中),浏览器面没有这个动词,
 * 低成本路径不存在;该语义已由 API 层 e2e(04fb147)全链钉死。
 *
 * 预算纪律(naslo-j95q):本机 load 高时传输层饥饿的挂起类断言一律给
 * 30-60s 预算,断言语义本身不放宽;retries=0 不变。
 */
import { createHash } from "node:crypto";
import { writeFileSync } from "node:fs";
import { join } from "node:path";
import { inflateRawSync } from "node:zlib";
import {
  expect,
  request as playwrightRequest,
  test,
  type Page,
} from "@playwright/test";
import { desktopInstance } from "./instances.ts";

// Files harness 注册的 Storage 根(files-acceptance 同词;GET /api/v1/files/roots)。
const ROOT_ID = "spc-e2e";

/** goto 根页,带瞬态重试(files-acceptance 同机制:docker 容器滚动建删的
 * netlink 事件风暴会让 Chromium 报 ERR_NETWORK_CHANGED / 次生导航竞态,
 * 两类都是「可能自愈」的瞬态;断言失败绝不重试)。 */
const GOTO_TRANSIENT = ["ERR_NETWORK_CHANGED", "interrupted by another navigation"];

async function gotoRoot(page: Page): Promise<void> {
  for (let attempt = 1; ; attempt++) {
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

/** 打开 Files App(multi 实例):Launcher → Files → 等 App 根节点。 */
async function openFilesApp(page: Page): Promise<void> {
  await gotoRoot(page);
  await expect(page.getByTestId("desktop")).toBeVisible();
  await page.getByTestId("launcher-button").click();
  await page.getByTestId("launcher-app-files").click();
  await expect(page.locator('[data-testid^="app-files-"]').first()).toBeVisible();
}

/** 让目标行真实渲染进 Files 列表(files-acceptance 同款:沿列表滚动触发
 * cursor 续页直到目标行进入渲染窗口;本 spec 的独立数据目录条目很少,
 * 这里只是同语义的防御)。 */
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
      { message: `目标行 ${name} 渲染进列表`, timeout: 30_000 },
    )
    .toBe(true);
  await expect(page.locator(".files-row", { hasText: name }).first()).toBeVisible();
}

/** 勾选目标行的归档选择框(行内第一列的 checkbox)。 */
async function selectForArchive(page: Page, name: string): Promise<void> {
  const row = page.locator(".files-row", { hasText: name }).first();
  const box = row.locator('input[data-archive-select="true"]');
  await expect(box).toBeEnabled();
  await box.check();
}

/** 打开归档配置对话框(naslo-o2t5 的 8d2fa50:format/mode/save-path 与
 * create/cancel 从常驻工具条挪进模态 <dialog>,工具条只剩 configure 入口;
 * createArchive 也只在 dialog open 时响应)。已开则是 no-op——运行中对话
 * 悬停不关闭,取消腿的第二次 create 走同一入口。 */
async function openArchiveDialog(page: Page): Promise<void> {
  const dialog = page.locator("dialog.files-archive-dialog");
  if (await dialog.isVisible()) return;
  await page.getByTestId(/^files-archive-configure-/).click();
  await expect(dialog).toBeVisible();
}

interface ArchiveSubmissionWire {
  uid: string;
  operationId: string;
  state: string;
}

/** 解析一段 zip 字节的唯一成员(EOCD → 中央目录 → 本地头偏移;方法 8 用
 * raw inflate,方法 0 直读)。域侧经 archive/zip 写出,本地头可能带数据
 * 描述符(尺寸置零),成员尺寸以中央目录为准——不猜、按结构读。 */
function zipSingleMember(zip: Buffer): { name: string; data: Buffer } {
  const eocdSig = Buffer.from([0x50, 0x4b, 0x05, 0x06]);
  const eocd = zip.lastIndexOf(eocdSig);
  expect(eocd, "zip EOCD signature present").toBeGreaterThan(0);
  const entryCount = zip.readUInt16LE(eocd + 10);
  const cdSize = zip.readUInt32LE(eocd + 12);
  const cdOffset = zip.readUInt32LE(eocd + 16);
  expect(entryCount, "exactly one archive member").toBe(1);
  expect(cdOffset + cdSize, "central directory inside the buffer").toBeLessThanOrEqual(eocd);

  const centSig = Buffer.from([0x50, 0x4b, 0x01, 0x02]);
  expect(zip.subarray(cdOffset, cdOffset + 4).equals(centSig), "central directory signature").toBe(true);
  const method = zip.readUInt16LE(cdOffset + 10);
  const compSize = zip.readUInt32LE(cdOffset + 20);
  const nameLen = zip.readUInt16LE(cdOffset + 28);
  const extraLen = zip.readUInt16LE(cdOffset + 30);
  const name = zip.subarray(cdOffset + 46, cdOffset + 46 + nameLen).toString("utf8");

  const localOffset = zip.readUInt32LE(cdOffset + 42);
  const localSig = Buffer.from([0x50, 0x4b, 0x03, 0x04]);
  expect(zip.subarray(localOffset, localOffset + 4).equals(localSig), "local header signature").toBe(true);
  const localNameLen = zip.readUInt16LE(localOffset + 26);
  const localExtraLen = zip.readUInt16LE(localOffset + 28);
  const dataStart = localOffset + 30 + localNameLen + localExtraLen;
  const payload = zip.subarray(dataStart, dataStart + compSize);
  const data = method === 0 ? Buffer.from(payload) : inflateRawSync(payload);
  return { name, data: Buffer.from(data) };
}

/** 等待归档创建的 POST 应答并读取其 wire JSON(uid/operationId 的真实
 * 浏览器层证据,不 mock)。 */
async function waitForSubmission(page: Page): Promise<ArchiveSubmissionWire> {
  const res = await page.waitForResponse(
    (r) => r.url().includes("/api/v1/files/archive-create") && r.request().method() === "POST",
    { timeout: 60_000 },
  );
  expect(res.status(), "archive-create answers 202").toBe(202);
  return (await res.json()) as ArchiveSubmissionWire;
}

/** naslo-twfx 归档字节腿的保存面桩(files-acceptance 下载腿同款惯例):
 * showSaveFilePicker 的原生保存对话框 Playwright 驱动不了——headless
 * Chromium 里该 API 存在但立即 AbortError(等价用户取消),归档字节腿会
 * 诚实落「cancelled」而永不交付。桩只替换 picker 本身:fake writable 把
 * suggestedName、每个 write 分片与 close/abort 计数收进
 * window.__archiveSaveLeg;其余全真(真后端归档 GET 字节流、真实
 * saveArchiveBytes 流式循环、received-vs-Content-Length 提交门)。 */
async function stubArchiveSavePicker(page: Page): Promise<void> {
  await page.addInitScript(() => {
    const w = window as unknown as {
      __archiveSaveLeg: { chunks: Uint8Array[]; suggestedName: string; closed: number; aborted: boolean };
      showSaveFilePicker?: unknown;
    };
    w.__archiveSaveLeg = { chunks: [], suggestedName: "", closed: 0, aborted: false };
    w.showSaveFilePicker = async (options: { suggestedName: string }) => {
      w.__archiveSaveLeg.suggestedName = options.suggestedName;
      return {
        createWritable: async () => ({
          write: async (chunk: Uint8Array) => {
            w.__archiveSaveLeg.chunks.push(chunk);
          },
          close: async () => {
            w.__archiveSaveLeg.closed += 1;
          },
          abort: async () => {
            w.__archiveSaveLeg.aborted = true;
          },
        }),
      };
    };
  });
}

/** 读回保存桩的事实:拼接后的全量字节 + 文件名词形 + close/abort 计数。 */
async function archiveSaveLeg(page: Page): Promise<{ bytes: Buffer; suggestedName: string; closed: number; aborted: boolean; writes: number }> {
  const r = await page.evaluate(() => {
    const w = window as unknown as { __archiveSaveLeg: { chunks: Uint8Array[]; suggestedName: string; closed: number; aborted: boolean } };
    const total = w.__archiveSaveLeg.chunks.reduce((n, c) => n + c.length, 0);
    const out = new Uint8Array(total);
    let off = 0;
    for (const c of w.__archiveSaveLeg.chunks) {
      out.set(c, off);
      off += c.length;
    }
    return {
      bytes: Array.from(out),
      suggestedName: w.__archiveSaveLeg.suggestedName,
      closed: w.__archiveSaveLeg.closed,
      aborted: w.__archiveSaveLeg.aborted,
      writes: w.__archiveSaveLeg.chunks.length,
    };
  });
  return { ...r, bytes: Buffer.from(r.bytes) };
}

test("archive selection creates, HEAD-polls, and the browser's anchor GET delivers the immutable download", async ({
  page,
  request,
}) => {
  // 目标名每轮唯一(naslo-dtoe 连跑可重复性纪律;归档下载不占目标名,
  // 但列表断言不受上一轮残留干扰)。
  const target = `archive-leg-${Date.now()}.txt`;
  const contents = Buffer.from(Array.from({ length: 196_608 }, (_, i) => (i * 13 + 5) & 0xff));
  writeFileSync(join(desktopInstance.data, "data", target), contents);

  // 保存面桩(naslo-twfx,见 stubArchiveSavePicker 头注释)。
  await stubArchiveSavePicker(page);
  await openFilesApp(page);
  await revealRow(page, target);
  await selectForArchive(page, target);

  // 勾选后归档工具条出现;打开配置对话框(zip + download 是 UI 默认值,
  // 显式钉住——被测腿的词形不留给默认值漂移;o2t5 后这些控件在对话框里)。
  const toolbar = page.getByTestId(/^files-archive-toolbar-/);
  await expect(toolbar).toBeVisible();
  await openArchiveDialog(page);
  await expect(page.getByTestId(/^files-archive-format-/)).toHaveValue("zip");
  await expect(page.getByTestId(/^files-archive-mode-/)).toHaveValue("download");
  const create = page.getByTestId(/^files-archive-create-/);
  await expect(create).toBeEnabled();

  // wire 证据采集:提交应答 JSON、HEAD 轮询与字节 GET(浏览器层真实发生
  // 的 HEAD/GET /api/v1/files/archives/{uid}——naslo-twfx 后字节腿骑同源
  // fetch 过 client 边界,不再有浏览器原生导航 GET)。
  const headPolls: string[] = [];
  const byteGets: string[] = [];
  page.on("request", (req) => {
    const m = req.url().match(/\/api\/v1\/files\/archives\/([^/?]+)$/);
    if (m === null) return;
    if (req.method() === "HEAD") headPolls.push(m[1] ?? "");
    else if (req.method() === "GET") byteGets.push(m[1] ?? "");
  });
  const submissionPromise = waitForSubmission(page);
  await create.click();

  const submission = await submissionPromise;
  expect(submission.state, "submission state").toBe("queued");
  expect(submission.uid).not.toBe("");
  expect(submission.operationId).not.toBe("");


  // 终态文案逐字(launchArchiveDownload 之后)。naslo-ndr9.c(ddeb20f)后
  // 进度/终态拆两行:终态/错误入 polite live 行(files-archive-live-*),
  // 进度行退居 wrapper(files-archive-status-*)下无 testid 的 summary 行。
  await expect(page.getByTestId(/^files-archive-live-/)).toHaveText(
    "Archive download started.",
    { timeout: 60_000 },
  );

  // 保存流交付(naslo-twfx):字节 GET 真实骑了 client 边界,流式写进
  // 保存桩的「文件」,close 恰一次且未 abort(没留半截文件);文件名词形
  // archive-{uid}.zip 与服务端 Content-Disposition 同一事实。
  const leg = await archiveSaveLeg(page);
  expect(leg.suggestedName).toBe(`archive-${submission.uid}.zip`);
  expect(leg.closed).toBe(1);
  expect(leg.aborted).toBe(false);

  // HEAD 轮询与字节 GET 都真实发生(至少一次,且全部打在同一 uid 上)。
  expect(headPolls.length, "browser-layer HEAD polls").toBeGreaterThan(0);
  expect(byteGets.length, "browser-layer byte GET through the client boundary").toBeGreaterThan(0);
  for (const polled of headPolls) expect(polled).toBe(submission.uid);
  for (const got of byteGets) expect(got).toBe(submission.uid);

  // 字节真实:保存桩收到的全量 zip 解出唯一成员,与服务端源文件逐字节相等。
  const zipBytes = leg.bytes;
  const member = zipSingleMember(zipBytes);
  expect(member.name).toBe(target);
  expect(member.data.equals(contents), "zip member byte-exact with the source file").toBe(true);

  // 不可变下载面(request 上下文骑同一 storageState 会话 cookie):
  // HEAD 终态头 + ETag=全量摘要 + Accept-Ranges;Range 分段 206 且字节
  // 与全量拼回一致。
  const head = await request.head(`/api/v1/files/archives/${submission.uid}`);
  expect(head.status()).toBe(200);
  expect(head.headers()["x-archive-state"]).toBe("succeeded");
  expect(head.headers()["accept-ranges"]).toBe("bytes");
  const etag = head.headers()["etag"] ?? "";
  expect(etag).toBe(`"${createHash("sha256").update(zipBytes).digest("hex")}"`);

  const range = await request.get(`/api/v1/files/archives/${submission.uid}`, {
    headers: { Range: "bytes=1-" },
  });
  expect(range.status()).toBe(206);
  expect(range.headers()["content-range"]).toBe(`bytes 1-${String(zipBytes.length - 1)}/${String(zipBytes.length)}`);
  expect(Buffer.from(await range.body()).equals(zipBytes.subarray(1)), "range bytes match the full body").toBe(true);

  // cookie 同源负例对照:无会话 cookie 的直连 GET 对同一 URL 吃 401
  // 逐字拒绝——浏览器下载 GET 的成功只能来自同源会话 cookie。注意
  // use.storageState 对测试内新建的 request 上下文同样生效(实测诊断:
  // 不显式覆写时 newContext 带着 naslo_session cookie 对归档 GET 答
  // 200),必须显式给空 storageState 才是真正的无凭据直连。
  const noCookie = await playwrightRequest.newContext({
    baseURL: `https://${desktopInstance.addr}`,
    ignoreHTTPSErrors: true,
    storageState: { cookies: [], origins: [] },
  });
  try {
    const refused = await noCookie.get(`/api/v1/files/archives/${submission.uid}`);
    expect(refused.status()).toBe(401);
    const body = (await refused.json()) as { error: { code: string; message: string } };
    expect(body.error.code).toBe("UNAUTHORIZED");
    expect(body.error.message).toBe("files: session required");
  } finally {
    await noCookie.dispose();
  }
});

test("a running archive cancels on request, presents cancelled verbatim, and the face stays usable", async ({
  page,
  request,
}) => {
  const target = `archive-cancel-${Date.now()}.txt`;
  writeFileSync(join(desktopInstance.data, "data", target), Buffer.alloc(4096, 0x41));

  // 确定性停靠:archive_stall 使域 handler 停在成员授权——行已 running、
  // 生成未开始;停靠只能被 operation ctx 取消(浏览器面的取消动词)解除。
  const armed = await request.post("/e2e/faults", { data: { kind: "archive_stall", once: true } });
  expect(armed.status()).toBe(200);
  try {
    // 保存面桩(naslo-twfx,见 stubArchiveSavePicker 头注释):第二条
    // 归档的交付断言走保存桩,不再依赖浏览器原生下载事件。
    await stubArchiveSavePicker(page);
    await openFilesApp(page);
    await revealRow(page, target);
    await selectForArchive(page, target);

    const submissionPromise = waitForSubmission(page);
    const cancelPost = page.waitForResponse(
      (r) => r.request().method() === "POST" && /\/api\/v1\/operations\/[^/]+\/cancel$/.test(r.url()),
      { timeout: 60_000 },
    );
    await openArchiveDialog(page);
    await page.getByTestId(/^files-archive-create-/).click();
    const submission = await submissionPromise;

    // 前端 HEAD 轮询真实观察到 running(停靠保证该状态持续到取消)。
    // naslo-ndr9.c(ddeb20f):running 是进度态,在 wrapper 下的 summary 行。
    await expect(
      page.getByTestId(/^files-archive-status-/).locator(".files-archive-status-summary"),
    ).toContainText("Archive running", { timeout: 60_000 });
    const cancelButton = page.getByTestId(/^files-archive-cancel-/);
    await expect(cancelButton).toBeVisible();

    await cancelButton.click();
    const cancelRes = await cancelPost;
    expect(cancelRes.status(), "operations cancel answers 200").toBe(200);

    // 终态逐字:cancelled 文案、取消按钮退场、创建按钮复位、无错误框。
    await expect(page.getByTestId(/^files-archive-live-/)).toHaveText(
      "Archive operation cancelled.",
      { timeout: 60_000 },
    );
    await expect(cancelButton).toBeHidden();
    // 取消结算到重建使能之间有台账结算腿(慢机 5s 默认不够,naslo-6tbiy)。
    await expect(page.getByTestId(/^files-archive-create-/)).toBeEnabled({ timeout: 15_000 });
    await expect(page.locator('[data-testid^="files-archive-error-"]')).toHaveCount(0);

    // 取消的归档不可下载:GET typed 409 DEPENDENCY_BLOCKED,服务端答案
    // 逐字(取消 ≠ 下载授权,绝不把 cancelled 当 succeeded)。
    const refused = await request.get(`/api/v1/files/archives/${submission.uid}`);
    expect(refused.status()).toBe(409);
    const body = (await refused.json()) as { error: { code: string; message: string } };
    expect(body.error.code).toBe("DEPENDENCY_BLOCKED");
    expect(body.error.message).toBe("files: archive operation ended in cancelled");

    // 取消后面板诚实可用:同一窗口、同一选择再建一条归档(fault 已被
    // 首次停靠消费)真实走完并再次交付(naslo-twfx:字节 GET + 保存桩,
    // 文件名词形与 close 恰一次)。
    const secondSubmission = waitForSubmission(page);
    await openArchiveDialog(page);
    await page.getByTestId(/^files-archive-create-/).click();
    const again = await secondSubmission;
    await expect(page.getByTestId(/^files-archive-live-/)).toHaveText(
      "Archive download started.",
      { timeout: 60_000 },
    );
    const leg = await archiveSaveLeg(page);
    expect(leg.suggestedName).toBe(`archive-${again.uid}.zip`);
    expect(leg.closed).toBe(1);
    expect(leg.aborted).toBe(false);
  } finally {
    // 只清本用例的 kind(naslo-6tbiy,同 acceptance 的共享面论证)。
    await request.delete("/e2e/faults?kind=archive_stall");
  }
});

/** Drives one archive to HEAD-succeeded while the byte GET is intercepted
 * with the given refusal (naslo-twfx): every other archive call (POST
 * create, HEAD observations) passes through to the real backend, so the
 * refusal lands exactly where the old bare <a download> leg used to hand
 * the error body to the browser as a fake zip. Returns a LIVE count
 * getter — the byte GET happens after the submission answer, so a
 * snapshot taken at return time would always read 0. */
async function refuseArchiveGet(
  page: Page,
  target: string,
  refusal: { status: number; body: string },
): Promise<() => number> {
  // 保存面桩(naslo-twfx):拒绝腿的正向防线——若拒绝路径错误地把错误体
  // 当字节交付,桩的 sink 会留下证据(bytes 非空/close 计数)。
  await stubArchiveSavePicker(page);
  await openFilesApp(page);
  await revealRow(page, target);
  await selectForArchive(page, target);
  await openArchiveDialog(page);
  let refused = 0;
  await page.route("**/api/v1/files/archives/*", async (route) => {
    if (route.request().method() === "GET") {
      refused += 1;
      await route.fulfill({
        status: refusal.status,
        contentType: "application/json",
        body: refusal.body,
      });
      return;
    }
    await route.continue();
  });
  const submissionPromise = waitForSubmission(page);
  await page.getByTestId(/^files-archive-create-/).click();
  await submissionPromise;
  return () => refused;
}

test("a typed refusal on the archive byte leg renders in place with a retry verb, never as a fake zip (naslo-twfx)", async ({
  page,
  request,
}) => {
  const target = `archive-refused-${Date.now()}.txt`;
  writeFileSync(join(desktopInstance.data, "data", target), Buffer.alloc(2048, 0x42));

  try {
    const refused = await refuseArchiveGet(page, target, {
      status: 409,
      body: JSON.stringify({
        error: { code: "DEPENDENCY_BLOCKED", message: "files: archive operation ended in cancelled" },
      }),
    });
    // The verbatim server answer in place (UIP), the retry verb in the
    // box, and no "download started" terminal anywhere.
    await expect(page.getByTestId(/^files-archive-error-w\d+$/)).toContainText(
      "DEPENDENCY_BLOCKED — files: archive operation ended in cancelled",
      { timeout: 60_000 },
    );
    await expect(page.getByTestId(/^files-archive-error-w\d+-retry$/)).toBeVisible();
    await expect(page.getByTestId(/^files-archive-live-/)).not.toHaveText("Archive download started.");
    expect(refused(), "the intercepted byte GET fired at least once").toBeGreaterThan(0);
    // Nothing was saved: the save stub's sink stayed empty and the
    // writable was never opened (the error body is not a zip).
    const leg = await archiveSaveLeg(page);
    expect(leg.bytes.length, "no error body reached the save flow").toBe(0);
    expect(leg.closed).toBe(0);
  } finally {
    await page.unrouteAll();
  }
});

test("a 401 on the archive byte leg raises the session-death event and lands on login (naslo-twfx)", async ({
  page,
}) => {
  const target = `archive-401-${Date.now()}.txt`;
  writeFileSync(join(desktopInstance.data, "data", target), Buffer.alloc(2048, 0x43));

  try {
    // naslo-qz46:会话死亡的确定性信号先于驱动锚定——字节 GET 只在 HEAD
    // 轮询观察到 succeeded 之后出线;若等 refuseArchiveGet 返回(仅提交
    // 应答落地)再挂等待,页面里的监视循环可能在 Node 侧恢复前就把 GET
    // 连同 401 事件一起消费掉。waitForResponse 挂在 page 对象上,跨
    // goto/openFilesApp 导航存活,先锚后驱动词序下事件不可能错过。
    // 墙钟窗(naslo-qz46)收窄为纯客户端拆页传播:归档生成 + HEAD 轮询
    // 到 succeeded + 字节 GET 出线的全部后端长尾都在信号之前,不占断言窗
    // (60s 预算同 waitForSubmission 的同窗词表)。
    const byteGet401 = page.waitForResponse(
      (r) => r.request().method() === "GET" && r.url().includes("/api/v1/files/archives/") && r.status() === 401,
      { timeout: 60_000 },
    );
    const refused = await refuseArchiveGet(page, target, {
      status: 401,
      body: JSON.stringify({
        error: { code: "UNAUTHORIZED", message: "files: session required" },
      }),
    });
    // The GET rode the client boundary: the 401 event tears the desktop
    // down to login (naslo-4gmm parity for the archive channel) — same
    // channel every other call uses, and the error body is never saved.
    const refusedRes = await byteGet401;
    expect(refusedRes.status(), "the archive byte GET was answered 401 on the wire").toBe(401);
    await expect(page.getByTestId("login-page")).toBeVisible({ timeout: 15_000 });
    expect(refused(), "the intercepted byte GET fired at least once").toBeGreaterThan(0);
    // Nothing was saved on the way down: the save stub's sink stayed empty.
    const leg = await archiveSaveLeg(page);
    expect(leg.bytes.length, "no error body reached the save flow").toBe(0);
    expect(leg.closed).toBe(0);
  } finally {
    await page.unrouteAll();
  }
});
