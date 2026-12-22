/*
 * Playwright e2e(naslo-53j.3 B 流):真后端 = 预编译直启的 ../cmd/nasd-e2e
 * (HTTPS 内存自签证书、真 sqlite/auth/files/uploads/events、罐头存储
 * 设备、-faults 故障注入面)。
 *
 *   - ignoreHTTPSErrors:harness 用内存自签证书——会话 cookie 带 Secure,
 *     明文 http 浏览器会拒收,所以监听必须是 HTTPS。
 *   - webServer 每次全新启动时 rm -rf 数据目录:bootstrap token 是 15 分钟
 *     一次性凭据,旧数据目录里的 token 已消费/过期,必须重新铸造;
 *     reuseExistingServer 复用运行中的 harness 时命令不执行,数据目录与
 *     已建立状态保留(smoke.spec.ts 按此分流)。
 *   - retries = 0:失败输出逐字保留,不用重试掩盖 flaky(lessons 纪律)。
 *
 * 生命周期裁决(naslo-ngm6):弃 go run,收尾不再泄漏 jellyfin 容器
 * (o72y 战役 16/16 实证)。机制:playwright 未配 gracefulShutdown 时
 * teardown 对整个进程组发不可捕获的 SIGKILL,harness 的 Close 钩子
 * (docker rm -f)物理上无从执行。修法三层:① 命令先 go build 再 exec
 * 直启二进制——SIGTERM 直达 handler,不再隔 shell/go run 一层;② 全部
 * 实例都配 gracefulShutdown SIGTERM(收尾先发可捕获信号走优雅收尾,
 * 组级 SIGKILL 只留作超时急刹);③ harness 内 ppid 看门狗
 * (cmd/nasd-e2e/main.go watchParent)兜底信号丢失的孤儿场景。
 *
 * 双实例裁决(naslo-bnw):passkey 腿独占第二个 harness 实例(端口 7432、
 * 数据目录 .e2e-data-passkey)。原因:绑定/移除 passkey 是「凭据变更」
 * (凭据代次 +1,既有会话全灭)——若与 desktop 用例共享同一 admin 会话
 * 账本,passkey 用例会杀掉并行 worker 的全部其他用例会话(files/smoke
 * 已实证)。独立实例下两个账本互不污染。passkey 的 RP ID 必须是可注册
 * 域(go-webauthn 拒绝 IP 字面量),passkey 实例因此固定走
 * https://localhost:7432(-addr localhost 使 Go 同时绑两个 loopback;
 * RPID=localhost 与 origins 由 harness 从 -addr 导出)。
 *
 * 第三实例裁决(naslo-o878):passkey-firefox 腿独占第三个 harness 实例
 * (端口 7433、数据目录 .e2e-data-passkey-ff)。机制与 naslo-bnw 同构但
 * 发生在两条 passkey 腿之间:两腿曾共用 7432 实例的同一 admin 账本与同
 * 一 storageState 会话,而每条腿的 enable/remove 都是凭据变更(代次 +1,
 * 该用户全部会话全灭)——合跑时后注册的一条,其 storageState 会话必被
 * 先注册的一条杀灭,注册腿 setup 逐字 401(auth: invalid session),
 * 合跑 3/3 红而隔离恒绿。webServer 的 rm -rf 只清「跨 run」残留,隔离
 * 不了同一 run 内两项目间的账本互杀;每腿自备实例才是隔离边界。RPID
 * 仍由 -addr localhost:7433 导出 localhost 形状。
 *
 * 多项目裁决:desktop 项目跑既有全部用例(127.0.0.1:7431);passkey
 * 项目只匹配 passkey.spec.ts(storageState 是 localhost 形状的会话;
 * 虚拟 authenticator 依赖 CDP,Chromium-only)。passkey-firefox 项目
 * (naslo-m8go,第二家真实浏览器)只匹配 passkey-firefox.spec.ts:虚拟
 * authenticator 走驱动层 browserContext.credentials(1.61+,全浏览器,
 * 非 CDP),browserName 钉死 firefox——两条 passkey 腿各占独立实例与
 * storageState(naslo-o878 第三实例裁决),账本互不可见。
 *
 * 第五实例(naslo-ousq,两进程腿):真 cmd/contentd + 真 cmd/nas-manager
 * 由 manager-split-supervisor.sh 一并拉起(第四实例 core-only 是 harness
 * 内的 -no-manager 形态,这里起的是真双进程),manager-split 项目只匹配
 * manager-split.spec.ts。浏览器到达 origin 是 localhost 明文形状
 * (splitContentOrigin:contentd 只绑裸 loopback IP,Chromium 对明文
 * origin 的 Secure-cookie 豁免只认 localhost——127.0.0.1 数字形状实测
 * 拒存,naslo_session 会整个丢掉);Manager 进程的 pid 由 supervisor 落
 * 盘供用例定向 SIGTERM(钉「Manager 停 → typed 503、Core 不受影响」)。
 */
import { dirname } from "node:path";
import { defineConfig } from "@playwright/test";
import {
  coreOnlyInstance,
  securityInstance,
  desktopInstance,
  managerSplitContentInstance,
  managerSplitManagerInstance,
  passkeyFirefoxInstance,
  passkeyInstance,
} from "./e2e/instances.ts";

/** 两进程腿的浏览器到达 origin(naslo-ousq):contentd 的 -addr 是裸
 * loopback 绑定事实,浏览器必须走 localhost 形状——Chromium 只对
 * localhost 明文 origin 豁免 Secure cookie(127.0.0.1 数字形状实测拒存,
 * 见 e2e/global-setup.ts SPLIT_CONTENT_INFO 注)。 */
function splitContentOrigin(addr: string): string {
  const port = addr.split(":").pop();
  if (port === undefined || port === "") {
    throw new Error(`playwright.config: split content addr ${addr} has no port`);
  }
  return `http://localhost:${port}`;
}

/** 两进程实例组的父目录(content/manager 数据目录、build 产物与 pid
 * 文件的共同落点):webServer 全新启动时一次清空。 */
function splitParentDir(): string {
  return dirname(managerSplitContentInstance.data);
}

export default defineConfig({
  testDir: "./e2e",
  // globalSetup 在 webServer 就绪后运行:两个实例的一次性 bootstrap token
  // + 向导全步都走 API 各自完成一次,会话 cookie 分别落成 storageState
  // (细节见 e2e/global-setup.ts)。
  globalSetup: "./e2e/global-setup.ts",
  retries: 0,
  // naslo-j95q 裁决:test 预算 30s → 180s。默认 30s 在本机环境噪声下把
  // 「慢而能成」误判为死:同机多票集成测试滚动建删 docker 容器(load
  // 50-70/12 核、CPU steal 37-39%),Chromium CDP 往返(如 17MiB
  // setInputFiles、click actionability)实测调度延迟 13-38s 后全部自愈
  // 完成,上传第 1 块全链(切片/SHA-256/fetch/服务端校验)实测有 60s+
  // 长尾(fetch 未 reject、无错误——纯慢非错)——30s/120s 判死的都是
  // 传输层饥饿,不是产品行为。真断言失败仍快速红,只有挂起类才吃满
  // 预算;retries=0 纪律不变,不用重试掩盖 flaky。
  timeout: 180_000,
  projects: [
    {
      name: "desktop-chromium",
      // core-only 腿专属 -no-manager 实例(core-only-chromium 项目)与
      // 两进程腿专属真 contentd 实例(manager-split-chromium 项目),在
      // desktop 实例上按定义必红——从此项目排除(与 passkey 同款分流)。
      testIgnore: /passkey(-firefox)?\.spec\.ts|manager-core-only\.spec\.ts|manager-split\.spec\.ts|account-security\.spec\.ts/,
      use: {
        baseURL: `https://${desktopInstance.addr}`,
        ignoreHTTPSErrors: true,
        storageState: `${desktopInstance.data}/state.json`,
      },
    },
    {
      // core-only 实例(naslo-rpjx Phase 3,-no-manager):只跑
      // manager-core-only.spec.ts——同一 dist 在无 Manager 部署上的
      // 验收腿(无管理入口/不加载管理 chunk/管理前缀 404)。
      name: "core-only-chromium",
      testMatch: /manager-core-only\.spec\.ts/,
      use: {
        baseURL: `https://${coreOnlyInstance.addr}`,
        ignoreHTTPSErrors: true,
        storageState: `${coreOnlyInstance.data}/state.json`,
      },
    },
    {
      // 两进程实例(naslo-ousq):真 cmd/contentd + 真 cmd/nas-manager
      // (manager-split-supervisor.sh 拉起),只跑 manager-split.spec.ts
      // ——浏览器级钉「同源 /api/v1/manager/* 代理 + 懒加载 chunk 组合、
      // Manager 停 → typed 503、Core 不受影响、缺席管理 tab 的 typed 404
      // 形态」。baseURL 是 localhost 形状(contentd 只绑裸 loopback IP,
      // 而 Chromium 的明文 origin Secure-cookie 豁免只认 localhost——
      // global-setup 的 cookie 宿主同形状,见 e2e/global-setup.ts);明文
      // http 无证书噪声,不需要 ignoreHTTPSErrors。
      name: "manager-split-chromium",
      testMatch: /manager-split\.spec\.ts/,
      use: {
        baseURL: splitContentOrigin(managerSplitContentInstance.addr),
        storageState: `${managerSplitContentInstance.data}/state.json`,
      },
    },
    {
      name: "passkey-chromium",
      testMatch: /passkey\.spec\.ts/,
      use: {
        baseURL: `https://${passkeyInstance.addr}`,
        ignoreHTTPSErrors: true,
        storageState: `${passkeyInstance.data}/state-localhost.json`,
      },
    },
    {
      // 安全自助项目(naslo-k1f1):只跑 account-security.spec.ts——
      // 自助改密与 TOTP 两段登录/解除的全 UI 旅程,独立实例不串味。
      name: "security-chromium",
      testMatch: /account-security\.spec\.ts/,
      use: {
        baseURL: `https://${securityInstance.addr}`,
        ignoreHTTPSErrors: true,
        storageState: `${securityInstance.data}/state.json`,
      },
    },
    {
      // Firefox 第二家腿(naslo-m8go):驱动层虚拟 authenticator
      // (browserContext.credentials,playwright 1.61+,全浏览器支持;
      // 诊断与路线出处见 passkey-firefox.spec.ts 文件头)。browserName
      // 钉死 firefox;独立 passkey-firefox 实例与 storageState(localhost
      // 形状,naslo-o878 第三实例裁决见文件头)。
      name: "passkey-firefox",
      testMatch: /passkey-firefox\.spec\.ts/,
      use: {
        browserName: "firefox",
        baseURL: `https://${passkeyFirefoxInstance.addr}`,
        ignoreHTTPSErrors: true,
        storageState: `${passkeyFirefoxInstance.data}/state-localhost.json`,
      },
    },
  ],
  webServer: [
    {
      // 先 build 后 exec 直启(naslo-ngm6,机制见文件头生命周期裁决):
      // exec 使二进制顶替 shell 成为组内进程,收尾 SIGTERM 直达 handler
      // 的 signal.NotifyContext → 优雅收尾 → Close 钩子 docker rm -f。
      // 实例地址/数据目录可经环境变量覆写(e2e/instances.ts,缺省同原值)。
      command:
        `rm -rf ${desktopInstance.data} && mkdir -p ${desktopInstance.data} && go build -o ${desktopInstance.data}/nasd-e2e-bin ../cmd/nasd-e2e && exec ${desktopInstance.data}/nasd-e2e-bin -addr ${desktopInstance.addr} -data-dir ${desktopInstance.data} -faults -info-file ${desktopInstance.data}/harness.json`,
      // Photos 面(naslo-imqf):canned 后端的 /api/photos 挂载(轻量、
      // 零容器;NASLO_E2E_MEDIA 同词汇显式开启)——photos.spec.ts 的既有
      // gated skip 自此解除;真实 Immich 集成腿仍归生产装配的挂载票
      // (cmd/nasd/photos_wiring.go 的裁决不动)。
      env: { NASLO_E2E_PHOTOS: "1" },
      url: desktopInstance.url,
      // 就绪探针同样吃自签证书(Playwright 会明确提示这个字段)。
      ignoreHTTPSErrors: true,
      reuseExistingServer: !process.env.CI,
      // Media-mode startup includes a real Jellyfin container and an
      // explicitly bounded three-minute index observation before the HTTP
      // harness is ready. Keep the ordinary webServer budget unchanged.
      timeout: process.env["NASLO_E2E_MEDIA"] === "1" ? 6 * 60_000 : 60_000,
      // 收尾先对进程组发可捕获 SIGTERM(harness 优雅收尾 + Close 钩子;
      // go run 时代这里缺省是对全组 SIGKILL,Close 物理不可能执行)。
      // 预算:Shutdown ≤5s(SSE 排空)+ Close(root fd/sqlite/docker
      // rm -f)≈2s,20s 宽裕;超时才升级组级 SIGKILL 急刹。
      gracefulShutdown: { signal: "SIGTERM", timeout: 20_000 },
      shell: true,
    },
    {
      // passkey 专用实例(naslo-bnw,双实例裁决见文件头):独立数据目录;
      // 无 -faults(用例不注入故障)。URL 探针走 localhost(Go 对
      // localhost 同时绑 127.0.0.1/::1,两个形状都可达)。
      // Media E2E 只使用 desktop harness;避免把较慢的真实 Jellyfin
      // 供应链带入独立的 WebAuthn 凭据账本。
      command:
        `rm -rf ${passkeyInstance.data} && mkdir -p ${passkeyInstance.data} && go build -o ${passkeyInstance.data}/nasd-e2e-bin ../cmd/nasd-e2e && exec ${passkeyInstance.data}/nasd-e2e-bin -addr ${passkeyInstance.addr} -data-dir ${passkeyInstance.data} -info-file ${passkeyInstance.data}/harness.json`,
      url: passkeyInstance.url,
      ignoreHTTPSErrors: true,
      reuseExistingServer: !process.env.CI,
      env: { NASLO_E2E_MEDIA: "0" },
      timeout: 60_000,
      gracefulShutdown: { signal: "SIGTERM", timeout: 20_000 },
      shell: true,
    },
    {
      // passkey-firefox 专用实例(naslo-o878,第三实例裁决见文件头):
      // 独立数据目录;无 -faults(用例不注入故障);Media E2E 同样不用。
      command:
        `rm -rf ${passkeyFirefoxInstance.data} && mkdir -p ${passkeyFirefoxInstance.data} && go build -o ${passkeyFirefoxInstance.data}/nasd-e2e-bin ../cmd/nasd-e2e && exec ${passkeyFirefoxInstance.data}/nasd-e2e-bin -addr ${passkeyFirefoxInstance.addr} -data-dir ${passkeyFirefoxInstance.data} -info-file ${passkeyFirefoxInstance.data}/harness.json`,
      url: passkeyFirefoxInstance.url,
      ignoreHTTPSErrors: true,
      reuseExistingServer: !process.env.CI,
      env: { NASLO_E2E_MEDIA: "0" },
      timeout: 60_000,
      gracefulShutdown: { signal: "SIGTERM", timeout: 20_000 },
      shell: true,
    },
    {
      // core-only 实例(naslo-rpjx Phase 3 第四实例):-no-manager——
      // capabilities 不报 manager 行,/api/v1/manager 命名空间不挂载
      // (naslo-mht4:管理面前缀不再是进程内别名腿,不挂载即路由级缺席)。
      // 其余与 desktop 实例同款(含 -faults 供后续故障腿)。
      command:
        `rm -rf ${coreOnlyInstance.data} && mkdir -p ${coreOnlyInstance.data} && go build -o ${coreOnlyInstance.data}/nasd-e2e-bin ../cmd/nasd-e2e && exec ${coreOnlyInstance.data}/nasd-e2e-bin -addr ${coreOnlyInstance.addr} -data-dir ${coreOnlyInstance.data} -no-manager -info-file ${coreOnlyInstance.data}/harness.json`,
      url: coreOnlyInstance.url,
      ignoreHTTPSErrors: true,
      reuseExistingServer: !process.env.CI,
      env: { NASLO_E2E_MEDIA: "0" },
      timeout: 60_000,
      gracefulShutdown: { signal: "SIGTERM", timeout: 20_000 },
      shell: true,
    },
    {
      // 安全自助专用实例(naslo-k1f1):改密/TOTP 旅程改凭据并全灭会话,
      // 独立数据目录避免与共享 admin 会话串味;装配形状与 desktop 实例
      // 同款(TOTP 管理面生产同源挂载,naslo-hm4.2/k1f1)。
      command:
        `rm -rf ${securityInstance.data} && mkdir -p ${securityInstance.data} && go build -o ${securityInstance.data}/nasd-e2e-bin ../cmd/nasd-e2e && exec ${securityInstance.data}/nasd-e2e-bin -addr ${securityInstance.addr} -data-dir ${securityInstance.data} -info-file ${securityInstance.data}/harness.json`,
      url: securityInstance.url,
      ignoreHTTPSErrors: true,
      reuseExistingServer: !process.env.CI,
      env: { NASLO_E2E_MEDIA: "0" },
      timeout: 60_000,
      gracefulShutdown: { signal: "SIGTERM", timeout: 20_000 },
      shell: true,
    },
    {
      // 两进程实例(naslo-ousq 第五实例,真双进程):rm -rf 实例组父目录
      // (content/manager 两个数据目录与 build 产物、pid 文件同父)后由
      // supervisor 自建——它是两进程事实的唯一拉起点。就绪探针是
      // contentd 的 /healthz(明文 http):内嵌 Web 的 Dist 缺席是 contentd
      // 的装配错误(启动即拒),探针 200 = dist 在库且 SPA 挂载成功。
      // supervisor 收 SIGTERM 转发给两个子进程走各自优雅关停(脚本头注
      // 的生命周期契约);exec 使脚本顶替 shell 成为主进程,信号直达。
      command: `rm -rf ${splitParentDir()} && exec e2e/manager-split-supervisor.sh ${managerSplitContentInstance.addr} ${managerSplitContentInstance.data} ${managerSplitManagerInstance.addr} ${managerSplitManagerInstance.data}`,
      url: managerSplitContentInstance.url,
      reuseExistingServer: !process.env.CI,
      env: { NASLO_E2E_MEDIA: "0" },
      // 双 Go build 冷缓存可能各付首价;60s 预算同族宽裕。
      timeout: 90_000,
      gracefulShutdown: { signal: "SIGTERM", timeout: 30_000 },
      shell: true,
    },
  ],
});

