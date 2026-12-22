/*
 * e2e 实例事实(监听地址/数据目录)的单一来源。
 *
 * 三份事实此前散落硬编码:playwright.config.ts 的 webServer/project、
 * e2e/global-setup.ts 的 harness.json/state 路径、files-acceptance.spec.ts
 * 直连上下文的 baseURL——worktree 或并行 checkout 因此无法自建独立 e2e
 * 环境(reuseExistingServer 会把新树复用到别树正在运行的 harness 上,
 * 其用例会写进那棵树的数据目录)。本模块把三处收敛为一处,并开放
 * 环境变量覆写:缺省值与原硬编码逐一相同,主树默认行为零变化;隔离
 * 运行(如 worktree 集成)按实例覆写端口与数据目录即可,例如:
 *
 *   NASLO_E2E_DESKTOP_ADDR=127.0.0.1:7441 NASLO_E2E_DESKTOP_DATA=.e2e-data-unoi \
 *   NASLO_E2E_PASSKEY_ADDR=localhost:7442 NASLO_E2E_PASSKEY_DATA=.e2e-data-passkey-unoi \
 *   NASLO_E2E_PASSKEY_FF_ADDR=localhost:7443 NASLO_E2E_PASSKEY_FF_DATA=.e2e-data-passkey-ff-unoi \
 *   npx playwright test --project=desktop-chromium e2e/<spec>
 *
 * (passkey 两实例随 webServer 数组无条件启动,隔离时也必须一并换端口,
 * 否则 global-setup 会对别树的实例消费一次性 bootstrap token。)
 */

export interface E2eInstance {
  /** 监听地址(host:port)。 */
  addr: string;
  /** 数据目录(webServer cwd 相对词形,与 -data-dir 同值)。 */
  data: string;
  /** 就绪探针 URL。 */
  url: string;
}

function instance(envPrefix: string, defaultAddr: string, defaultData: string, scheme = "https"): E2eInstance {
  const addr = process.env[`${envPrefix}_ADDR`] ?? defaultAddr;
  const data = process.env[`${envPrefix}_DATA`] ?? defaultData;
  return { addr, data, url: `${scheme}://${addr}/healthz` };
}

export const desktopInstance = instance("NASLO_E2E_DESKTOP", "127.0.0.1:7431", ".e2e-data");
export const passkeyInstance = instance("NASLO_E2E_PASSKEY", "localhost:7432", ".e2e-data-passkey");
export const passkeyFirefoxInstance = instance("NASLO_E2E_PASSKEY_FF", "localhost:7433", ".e2e-data-passkey-ff");
// core-only 实例(naslo-rpjx Phase 3,-no-manager):同一 dist、无 manager
// 模块轴——钉「无管理入口、不加载管理 chunk、管理前缀 404」的腿。
export const coreOnlyInstance = instance("NASLO_E2E_CORE_ONLY", "127.0.0.1:7434", ".e2e-data-core-only");
// 安全自助实例(naslo-k1f1):改密/TOTP 旅程会改凭据并全灭会话——独立
// 实例避免污染共享 admin 会话的其他用例(与 passkey 同款分流)。
export const securityInstance = instance("NASLO_E2E_SECURITY", "127.0.0.1:7437", ".e2e-data-security");

// 两进程实例组(naslo-ousq):真 cmd/contentd(-manager-url + 服务令牌)+
// 真 cmd/nas-manager,由同一个 webServer 命令(manager-split-supervisor.sh)
// 拉起。contentd 是浏览器到达的 origin:明文 loopback 是它自己的监听门
// (ValidatePlainListenAddr),会话 cookie 的 Secure 属性在 localhost/
// 127.0.0.1 这类可信 origin 上照常生效——浏览器的安全上下文豁免,不是
// 明文面语义的放松。manager 地址只被 Core 的同源代理消费,浏览器永不
// 直连;两份数据目录收在同一父目录下,webServer 的 rm -rf 一次清干净。
export const managerSplitContentInstance = instance("NASLO_E2E_SPLIT_CONTENT", "127.0.0.1:7435", ".e2e-data-manager-split/content", "http");
export const managerSplitManagerInstance = instance("NASLO_E2E_SPLIT_MANAGER", "127.0.0.1:7436", ".e2e-data-manager-split/manager", "http");
