/*
 * 全局会话建立(naslo-53j.3 集成阶段;naslo-bnw 扩展为多实例;o878 增至三实例):bootstrap
 * token 是一次性凭据,且后端没有密码重登录端点——每个用例各自走 UI
 * bootstrap 会互相竞争 token。因此 globalSetup 用 API 恰好消费一次每个
 * harness 实例的 token,把向导走到 completed,再把会话 cookie 落成
 * storageState,全部用例以已建立状态启动。
 *
 * 多实例(playwright.config.ts 多 webServer):
 *   - desktop 实例(127.0.0.1:7431,.e2e-data)→ .e2e-data/state.json
 *     (cookie 宿主 127.0.0.1);
 *   - passkey 实例(localhost:7432,.e2e-data-passkey)→
 *     .e2e-data-passkey/state-localhost.json(cookie 宿主 localhost——
 *     WebAuthn 的 RP ID 必须是可注册域,go-webauthn 与浏览器都拒绝 IP
 *     字面量,passkey 腿固定走 localhost 形状)。bootstrap 上下文的
 *     baseURL 就用 localhost:7432,cookie 直接落在正确宿主上,无需镜像。
 *
 * 第三实例(naslo-o878,playwright.config.ts 第三 webServer):
 *   - passkey-firefox 实例(localhost:7433,.e2e-data-passkey-ff)→
 *     .e2e-data-passkey-ff/state-localhost.json。与 passkey 实例同形状
 *     (cookie 宿主 localhost):两条 passkey 腿的 enable/remove 都是凭据
 *     变更(该用户全部会话全灭),共用一实例一账本时合跑必互杀
 *     storageState 会话——每腿自备实例与独立落盘会话。
 *
 * 第五实例(naslo-ousq,两进程腿):真 cmd/contentd(+真 cmd/nas-manager,
 * manager-split-supervisor.sh 拉起)→ .e2e-data-manager-split/content/
 * state.json。首装凭据走 contentd 的 principals.json(auth store 带外通
 * 道,HarnessInfo 形状之外);向导存储步 skip(contentd 不走存储导入面);
 * 到达 origin 是 http://localhost:<port>——明文 loopback 是 contentd 的
 * 监听门,cookie 宿主必须取 Chromium 对明文 origin 的 Secure 豁免所认
 * 的 localhost 形状(见 SPLIT_CONTENT_INFO 注)。
 *
 * 复用语义(与 playwright.config.ts webServer 注释一致;各实例独立判定):
 *   - 全新启动:webServer 命令已 rm -rf 各自数据目录 → state 文件与
 *     setup.json 都不存在 → 走 bootstrap + 向导全步,落 state 文件。
 *   - 复用运行中的 harness:两个文件都在 → 直接返回(会话 12h 绝对
 *     有效期,开发场景足够)。
 *   - setup.json 在而 state 文件不在(手工删除):无法再建立会话
 *     (token 已消费、无密码登录),typed 报错并指明恢复命令。
 *
 * 断言纪律:每一步都检查 HTTP 状态,失败时带上响应体逐字报错——
 * 不猜原因、不静默吞掉(lessons: 无证据不归因)。
 */
import { existsSync, readFileSync } from "node:fs";
import { basename, dirname } from "node:path";
import { request, type FullConfig } from "@playwright/test";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "../src/api/client.ts";
import { coreOnlyInstance, desktopInstance, managerSplitContentInstance, passkeyFirefoxInstance, passkeyInstance, securityInstance } from "./instances.ts";

const DESKTOP_INFO = `${desktopInstance.data}/harness.json`;
const DESKTOP_STATE = `${desktopInstance.data}/state.json`;
const PASSKEY_INFO = `${passkeyInstance.data}/harness.json`;
// passkey 实例的会话落在 localhost 宿主(cookie 与 RP 同宿主)。
const PASSKEY_COOKIE_HOST = "localhost";
// passkey-firefox 专用实例(naslo-o878 第三实例):与 passkey 实例同
// 形状,独立数据目录与独立落盘会话。
const PASSKEY_FF_INFO = `${passkeyFirefoxInstance.data}/harness.json`;
// core-only 实例(naslo-rpjx Phase 3,-no-manager):127.0.0.1 形状与 desktop
// 实例同款;会话落各自数据目录。
const CORE_ONLY_INFO = `${coreOnlyInstance.data}/harness.json`;
// 安全自助实例(naslo-k1f1):127.0.0.1 形状与 desktop 实例同款;改密/
// TOTP 旅程在其上自备会话,不与共享 admin 会话串味。
const SECURITY_INFO = `${securityInstance.data}/harness.json`;
// 两进程实例(naslo-ousq):真 cmd/contentd(明文 loopback)。首装凭据不
// 在 harness.json——contentd 把 bootstrap token 写进 auth store 自己的
// principals.json(auth.PrincipalsFileName,cmd/contentd 启动日志的带外
// 通道);到达 origin 是 http://localhost:<port>:contentd 只绑裸 loopback
// IP(ValidatePlainListenAddr),而 Chromium 对明文 origin 的 Secure
// cookie 豁免只认 localhost 形状(127.0.0.1 数字形状实测拒存——本文件
// 的 baseURL 决定 cookie 落宿,必须与之同形状)。
const SPLIT_CONTENT_INFO = `${managerSplitContentInstance.data}/principals.json`;
const SPLIT_STATE = `${managerSplitContentInstance.data}/state.json`;
function splitListening(): string {
  const port = managerSplitContentInstance.addr.split(":").pop();
  if (port === undefined || port === "") {
    throw new Error(`global-setup: split content addr ${managerSplitContentInstance.addr} has no port`);
  }
  return `http://localhost:${port}`;
}
// 满足服务端密码策略(auth: ≥12 runes)的 e2e 密码。导出供自建会话的
// 用例复用(如 logout.spec.ts 的 UI 登录前置)——单一出处,不复制字面量。
export const E2E_PASSWORD = "e2e-smoke-password";

interface HarnessInfo {
  listening: string;
  bootstrapToken: string;
  dataDir: string;
  rootId: string;
}

async function postStep(
  ctx: Awaited<ReturnType<typeof request.newContext>>,
  path: string,
  data: unknown,
  headers: Record<string, string> = {},
): Promise<void> {
  const res = await ctx.post(path, { data, headers });
  if (!res.ok()) {
    throw new Error(`global-setup: POST ${path} → ${String(res.status())} ${await res.text()}`);
  }
}

export default async function globalSetup(_config: FullConfig): Promise<void> {
  await establishSession(DESKTOP_INFO, DESKTOP_STATE, null);
  await establishSession(PASSKEY_INFO, `${passkeyInstance.data}/state-localhost.json`, PASSKEY_COOKIE_HOST);
  await establishSession(PASSKEY_FF_INFO, `${passkeyFirefoxInstance.data}/state-localhost.json`, PASSKEY_COOKIE_HOST);
  await establishSession(CORE_ONLY_INFO, `${coreOnlyInstance.data}/state.json`, null, undefined, { coreOnly: true });
  await establishSession(SECURITY_INFO, `${securityInstance.data}/state.json`, null);
  // 两进程实例(naslo-ousq):token 从 principals.json 领取;向导存储步
  // 走 skip(contentd 的 Core 语义不走存储导入面——发现答 501,api/setup
  // .go 的既有可跳过形态;目录资源在 root registry 手动登记,不属于向导)。
  await establishSession(SPLIT_CONTENT_INFO, SPLIT_STATE, null, {
    listening: splitListening(),
    token: splitBootstrapToken(SPLIT_CONTENT_INFO),
    storage: "skip",
  });
}

/** 两进程实例的启动事实来源差异:HarnessInfo 形状之外,允许调用方显式
 * 提供 token 与到达 origin,并把向导存储步切成 skip。 */
interface SessionSource {
  listening: string;
  token: string;
  storage: "device" | "skip";
}

/** establishSession 为一个 harness 实例建立会话并落 storageState。
 * cookieHost 为 null 时用 info.listening 原样作 baseURL(127.0.0.1 形状);
 * 给定 "localhost" 时把 listening 的宿主替换为 localhost(passkey 实例的
 * RP 形状)。source 非空时(harness.json 之外的启动事实形态)以它为准。 */
async function establishSession(
  infoPath: string,
  statePath: string,
  cookieHost: string | null,
  source?: SessionSource,
  opts: { coreOnly?: boolean } = {},
): Promise<void> {
  const info: HarnessInfo =
    source === undefined
      ? JSON.parse(readFileSync(infoPath, "utf8"))
      : { listening: source.listening, bootstrapToken: source.token, dataDir: "", rootId: "" };
  if (!/^[0-9a-f]{64}$/.test(info.bootstrapToken)) {
    throw new Error(`global-setup: ${infoPath} bootstrapToken shape wrong: ${info.bootstrapToken}`);
  }
  const setupState = `${dirname(infoPath)}/state/setup.json`;
  if (existsSync(statePath) && existsSync(setupState)) {
    return; // 复用运行中的 harness:会话与向导状态均已建立。
  }
  if (existsSync(setupState)) {
    throw new Error(
      `global-setup: ${infoPath}: the wizard state exists but no session capture was found ` +
        "and the bootstrap token is one-time — remove the instance's .e2e-data* directory and rerun.",
    );
  }
  const listening =
    cookieHost === null ? info.listening : info.listening.replace(/\/\/[^/:]+/, `//${cookieHost}`);
  const ctx = await request.newContext({ baseURL: listening, ignoreHTTPSErrors: true });
  const boot = await ctx.post("/api/v1/setup/bootstrap", {
    data: { token: info.bootstrapToken, password: E2E_PASSWORD },
  });
  if (!boot.ok()) {
    throw new Error(`global-setup: bootstrap (${listening}) → ${String(boot.status())} ${await boot.text()}`);
  }

  // CSRF 回显半环(naslo-f10):APIRequestContext 自动携带 cookie jar,
  // 但不自动做 double-submit——bootstrap 签发的 naslo_csrf 必须在后续
  // unsafe 步骤手动回显进 X-CSRF-Token(与 web/src/api/client.ts 的
  // buildRequest 同构;GET 无需回显)。jar 经 storageState() 读出。
  const state = await ctx.storageState();
  const csrf = state.cookies.find((c) => c.name === CSRF_COOKIE_NAME)?.value;
  if (csrf === undefined) {
    throw new Error(`global-setup: bootstrap answered without a ${CSRF_COOKIE_NAME} cookie`);
  }
  const echo = { [CSRF_HEADER_NAME]: csrf };

  // 向导步(存储步:罐头设备取表内第一个,不硬编码 id;skip 形态见
  // SessionSource.storage 注)。
  await postStep(ctx, "/api/v1/setup/nas", { name: "e2e-nas" }, echo);
  // naslo-w7pju 部署矩阵:时区/网络是 manager 条件步——manager 形态实例
  // 作答(skip);core-only 实例不问不答(裁剪,完成门豁免)。
  if (!opts.coreOnly) {
    await postStep(ctx, "/api/v1/setup/timezone", { skip: true }, echo);
    await postStep(ctx, "/api/v1/setup/network", { skip: true }, echo);
  }
  if (source?.storage === "skip") {
    await postStep(ctx, "/api/v1/setup/storage", { skip: true }, echo);
  } else {
    const storageRes = await ctx.get("/api/v1/setup/storage");
    if (!storageRes.ok()) {
      throw new Error(
        `global-setup: storage discovery → ${String(storageRes.status())} ${await storageRes.text()}`,
      );
    }
    const devices = (await storageRes.json()) as { devices: Array<{ id: string }> };
    const first = devices.devices[0];
    if (first === undefined) {
      throw new Error(`global-setup: harness storage discovery returned no devices (${basename(infoPath)})`);
    }
    await postStep(ctx, "/api/v1/setup/storage", { device: first.id }, echo);
  }
  await postStep(ctx, "/api/v1/setup/complete", {}, echo);

  await ctx.storageState({ path: statePath });
}

/** splitBootstrapToken 从 contentd 的 principals.json 领取首装凭据
 * (auth store 的带外通道;64 hex 形状回底,与 harness.json 同纪律)。 */
function splitBootstrapToken(path: string): string {
  const pf = JSON.parse(readFileSync(path, "utf8")) as { principals?: Array<{ token?: string }> };
  const token = pf.principals?.[0]?.token ?? "";
  if (!/^[0-9a-f]{64}$/.test(token)) {
    throw new Error(`global-setup: ${path} bootstrap token shape wrong (empty or not 64 hex)`);
  }
  return token;
}
