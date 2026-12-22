#!/usr/bin/env node
/**
 * UX 审查专用截图脚本(docs 级审查,naslo-9o28c)。
 *
 * 与 capture-ui-review.mjs 同族:真 nasd-e2e harness + 真 Chromium。区别:
 *  1. 覆盖面更全:settings 全部 13 个分类 tab、manager Network 独立应用、
 *     三个 shell 面板(任务/通知/传输)、用户菜单、Launcher、登录页;
 *  2. 对 harness 未挂载的生产只读面(status/history/network/host/build/
 *     operations/notifications/identity/通知规则)用 Playwright route 注入
 *     与 capture-visual-review.mjs 同源的罐头数据,让信息密度类问题可见
 *     (harness 只挂 setup/files/sharing/storage/identity/manager 罐头面);
 *  3. 输出目录由 UX_AUDIT_OUT 指定(before/after 两轮共用同一 manifest),
 *     落在 web/test-results/(gitignored)。
 *
 * 用法:
 *   UX_AUDIT_OUT=before node scripts/capture-ux-audit.mjs
 *   UX_AUDIT_OUT=after  node scripts/capture-ux-audit.mjs
 */
import { spawn } from "node:child_process";
import { once } from "node:events";
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { chromium, request } from "playwright";

const webDir = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const repoDir = resolve(webDir, "..");
const phase = process.env["UX_AUDIT_OUT"];
if (phase !== "before" && phase !== "after") {
  throw new Error("UX_AUDIT_OUT must be 'before' or 'after'.");
}
const outputDir = join(webDir, "test-results", "ux-audit", phase);
const viewportMatrix = [
  { name: "1440x900", width: 1440, height: 900 },
  { name: "390x844", width: 390, height: 844 },
];
const themes = ["light", "dark"];

/** settings 的 13 个分类(manager chunk 贡献的 8 个 + core 的 5 个)。
 * manager tab 需等懒 chunk 注册完,点击前先等 testid 出现。 */
const SETTINGS_TABS = [
  "desktop", "notifications", "security", "protection",
  "storage", "sharing", "users", "protocols",
  "network", "overview", "logs", "services", "apps",
];

const screenshotNames = new Set();
const capturedNames = new Set();

function themedName(base, theme) {
  return `${base}${theme === "dark" ? "-dark" : ""}.png`;
}
for (const theme of themes) {
  for (const viewport of viewportMatrix) {
    screenshotNames.add(themedName(`desktop-${viewport.name}`, theme));
  }
  {
    for (const app of ["dashboard", "files", "photos", "network"]) {
      screenshotNames.add(themedName(`${app}-1440x900`, theme));
    }
    for (const tab of SETTINGS_TABS) {
      screenshotNames.add(themedName(`settings-${tab}-1440x900`, theme));
    }
    screenshotNames.add(themedName("settings-floating-storage-1440x900", theme));
    screenshotNames.add(themedName("launcher-1440x900", theme));
    for (const panel of ["taskcenter", "notifcenter", "transfers", "usermenu"]) {
      screenshotNames.add(themedName(`panel-${panel}-1440x900`, theme));
    }
    screenshotNames.add(themedName("login-1440x900", theme));
    screenshotNames.add(themedName("files-390x844", theme));
    screenshotNames.add(themedName("settings-390x844", theme));
  }
}

// ---- 罐头数据(harness 未挂载的生产只读面;与 capture-visual-review 同源)
// 注意:/api/v1/setup 绝不注入——boot probe 从这个面读 role 事实,罐头没有
// role 字段会把 manager chunk 的角色门打掉(实测:network 应用/tab 消失)。
const stubResponses = new Map([
  ["/api/v1/status", {
    collectedAt: "2026-11-13T09:30:00Z",
    cpuPercent: 18.4,
    mem: { totalBytes: 34359738368, availableBytes: 21474836480, usedBytes: 12884901888 },
    temps: [{ name: "cpu-thermal", type: "x86_pkg_temp", celsius: 42.2 }],
    disks: [
      { device: "/dev/sda", temperatureCelsius: 34, healthPassed: true, detail: "SMART self-assessment passed" },
      { device: "/dev/sdb", temperatureCelsius: 32, healthPassed: true, detail: "SMART self-assessment passed" },
    ],
    ups: { condition: "ONLINE", onBattery: false, upsName: "UPS" },
    notes: [],
  }],
  ["/api/v1/status/history", {
    samples: [
      ["09:15:00", 14, 11.5], ["09:16:00", 17, 12], ["09:17:00", 22, 12.5],
      ["09:18:00", 19, 13], ["09:19:00", 16, 12.7], ["09:20:00", 24, 13.4],
      ["09:21:00", 28, 14], ["09:22:00", 20, 13.7], ["09:23:00", 18, 13.2],
      ["09:24:00", 23, 14.1], ["09:25:00", 15, 13.6], ["09:26:00", 18.4, 12],
    ].map(([time, cpu, usedGiB]) => ({
      collectedAt: `2026-11-13T${time}Z`,
      cpuPercent: cpu,
      mem: {
        totalBytes: 34359738368,
        availableBytes: 34359738368 - usedGiB * 1073741824,
        usedBytes: usedGiB * 1073741824,
      },
    })),
  }],
  ["/api/v1/storage/spaces", {
    spaces: [
      {
        uid: "spc-family", name: "家庭资料", management: "Managed", availability: "Available",
        confirmedRevision: 4, observedRevision: 4, entityVersion: 8, drift: false,
        createdAt: "2026-11-01T08:00:00Z", updatedAt: "2026-11-13T08:00:00Z",
      },
      {
        uid: "spc-archive", name: "照片归档", management: "External", availability: "Available",
        confirmedRevision: 1, observedRevision: 1, entityVersion: 2, drift: false,
        createdAt: "2026-11-02T08:00:00Z", updatedAt: "2026-11-13T08:00:00Z",
      },
    ],
  }],
  ["/api/v1/storage/disks", {
    scan: {
      scanId: "ux-audit-scan", bootId: "ux-audit-boot", coverage: "COMPLETE", fresh: true,
      startedAt: "2026-11-13T09:29:00Z", collectedAt: "2026-11-13T09:29:01Z", committedAt: "2026-11-13T09:29:02Z",
    },
    disks: [
      { majorMinor: "8:0", name: "sda", deviceType: "disk", sizeBytes: 4398046511104, judgement: "IN_USE", reasons: ["mounted"] },
      { majorMinor: "8:16", name: "sdb", deviceType: "disk", sizeBytes: 2199023255552, judgement: "IN_USE", reasons: ["mounted"] },
    ],
  }],
  ["/api/v1/storage/topology", {
    spaces: [],
    aggregate: {
      backendFsCount: 2,
      groups: [
        { fsUuid: "fs-family", spaceUids: ["spc-family"], bytesTotal: 4398046511104, observed: true },
        { fsUuid: "fs-archive", spaceUids: ["spc-archive"], bytesTotal: 2199023255552, observed: true },
      ],
      totalBytes: 6597069766656,
      unobservedFs: 0,
      unboundSpaces: 0,
    },
  }],
  ["/api/v1/network", {
    observation: {
      links: [
        { index: 2, name: "eth0", flags: ["UP", "BROADCAST", "RUNNING"], state: "UP", mtu: 1500,
          addresses: [{ family: "inet", cidr: "192.168.1.50/24", scope: "global", dynamic: true }] },
      ],
      routes: [{ default: true, via: "192.168.1.1", dev: "eth0", metric: 100 }],
      coverage: "COMPLETE",
      observedAt: "2026-11-13T09:30:00Z",
      haveLinkDetail: false,
      haveNetworkd: false,
    },
  }],
  ["/api/v1/host", { hostname: "naslo-home" }],
  ["/api/v1/build", { version: "0.9.0-dev", goVersion: "go1.27.4", goos: "linux", goarch: "amd64" }],
  ["/api/v1/operations", {
    operations: [
      {
        uid: "op-backup-running", kind: "protection.backup.run", target: "照片归档/",
        state: "running", danger: "NORMAL", confirm: "NOT_REQUIRED", progressDone: 68, progressTotal: 100,
        createdAt: "2026-11-13T09:20:00Z", startedAt: "2026-11-13T09:20:05Z", updatedAt: "2026-11-13T09:29:00Z",
      },
      {
        uid: "op-snapshot-done", kind: "protection.snapshot.create", target: "家庭资料/",
        state: "succeeded", danger: "NORMAL", confirm: "NOT_REQUIRED", progressDone: 1, progressTotal: 1,
        createdAt: "2026-11-13T08:50:00Z", startedAt: "2026-11-13T08:50:01Z", finishedAt: "2026-11-13T08:50:20Z",
        updatedAt: "2026-11-13T08:50:20Z",
      },
      {
        uid: "op-sync-failed", kind: "protection.sync.run", target: "家庭资料 → 外置备份盘",
        state: "failed", danger: "NORMAL", confirm: "NOT_REQUIRED", progressDone: 12, progressTotal: 40,
        createdAt: "2026-11-13T07:40:00Z", startedAt: "2026-11-13T07:40:02Z", finishedAt: "2026-11-13T07:41:10Z",
        updatedAt: "2026-11-13T07:41:10Z",
        error: { code: "ENDPOINT_UNAVAILABLE", message: "目标端点当前不可达(挂载点已断开)" },
      },
    ],
    complete: true,
  }],
  ["/api/v1/notifications", {
    notifications: [
      {
        uid: "ntf-backup-complete", kind: "ALERT", title: "备份已完成", body: "照片归档已更新。",
        severity: "INFO", state: "SENT", attempts: 1, occurrences: 1,
        createdAt: "2026-11-13T08:50:20Z", updatedAt: "2026-11-13T08:50:20Z",
      },
      {
        uid: "ntf-sync-failed", kind: "ALERT", title: "同步任务失败", body: "家庭资料 → 外置备份盘:目标端点当前不可达。",
        severity: "ERROR", state: "SENT", attempts: 3, occurrences: 2,
        createdAt: "2026-11-13T07:41:11Z", updatedAt: "2026-11-13T08:41:11Z",
      },
    ],
    complete: true,
  }],
  ["/api/v1/identity/accounts", {
    accounts: [
      { uid: "usr-admin", source: "LOCAL", type: "USER", name: "admin", state: "ACTIVE", role: "ADMIN",
        createdAt: "2026-11-01T08:00:00Z", credentialEstablished: true, smbSupplied: true, unixName: "admin", unixUid: 1000, unixGid: 1000 },
      { uid: "usr-1", source: "LOCAL", type: "USER", name: "kong", state: "ACTIVE", role: "USER",
        createdAt: "2026-11-02T10:00:00Z", credentialEstablished: true, smbSupplied: false, unixName: "kong", unixUid: 1001, unixGid: 1001 },
      { uid: "usr-2", source: "LINUX_LOCAL", type: "USER", name: "media", state: "ACTIVE",
        createdAt: "2026-11-03T10:00:00Z", credentialEstablished: false, smbSupplied: false, unixName: "media", unixUid: 1002, unixGid: 1002 },
    ],
  }],
  ["/api/v1/identity/groups", {
    groups: [
      { uid: "grp-1", name: "family", state: "ACTIVE", createdAt: "2026-11-02T10:00:00Z" },
    ],
  }],
  ["/api/v1/notification-rules", {
    rules: [
      { uid: "nr-1", name: "失败告警到管理员", recipient: "admin", channel: "webhook",
        selector: { severities: ["ERROR"] }, createdAt: "2026-11-02T10:00:00Z", updatedAt: "2026-11-02T10:00:00Z" },
    ],
  }],
  ["/api/v1/notification-channels", { channels: ["webhook", "smtp"] }],
  ["/api/v1/apps", {
    apps: [
      { uid: "app-jellyfin", name: "jellyfin", kind: "OFFICIAL", status: "RUNNING",
        createdAt: "2026-11-05T08:00:00Z", updatedAt: "2026-11-13T08:00:00Z" },
      { uid: "app-homeassistant", name: "homeassistant", kind: "EXTERNAL", status: "STOPPED",
        createdAt: "2026-11-06T08:00:00Z", updatedAt: "2026-11-12T08:00:00Z" },
    ],
  }],
]);

function run(command, args, cwd) {
  return new Promise((resolveRun, rejectRun) => {
    const child = spawn(command, args, { cwd, stdio: "inherit" });
    child.once("error", rejectRun);
    child.once("exit", (code, signal) => {
      if (code === 0) resolveRun();
      else rejectRun(new Error(`${command} ${args.join(" ")} exited with ${code ?? signal}`));
    });
  });
}

async function reservePort() {
  const server = createServer();
  await new Promise((resolveListen, rejectListen) => {
    server.once("error", rejectListen);
    server.listen(0, "127.0.0.1", resolveListen);
  });
  const address = server.address();
  if (address === null || typeof address === "string") throw new Error("Could not reserve a local TCP port.");
  await new Promise((resolveClose, rejectClose) => {
    server.close((error) => (error ? rejectClose(error) : resolveClose()));
  });
  return address.port;
}

function delay(ms) {
  return new Promise((resolveDelay) => setTimeout(resolveDelay, ms));
}

async function waitForHarness(child, stderr, api, infoPath) {
  const deadline = Date.now() + 30_000;
  while (Date.now() < deadline) {
    if (child.exitCode !== null) throw new Error(`nasd-e2e exited before ready:\n${stderr()}`);
    try {
      const [response, infoText] = await Promise.all([api.get("/healthz"), readFile(infoPath, "utf8")]);
      if (response.ok()) return JSON.parse(infoText);
    } catch {
      // Listener and machine-readable startup facts appear together after assembly.
    }
    await delay(200);
  }
  throw new Error(`Timed out waiting for nasd-e2e:\n${stderr()}`);
}

async function requireOk(response, action) {
  if (!response.ok()) throw new Error(`${action} returned ${response.status()}: ${await response.text()}`);
}

async function establishSession(api, info, statePath) {
  const bootstrap = await api.post("/api/v1/setup/bootstrap", {
    data: { token: info.bootstrapToken, password: "ux-audit-e2e-password" },
  });
  await requireOk(bootstrap, "bootstrap");
  const state = await api.storageState();
  const csrf = state.cookies.find((cookie) => cookie.name === "naslo_csrf")?.value;
  if (csrf === undefined) throw new Error("Bootstrap did not issue the naslo_csrf cookie.");
  const headers = { "X-CSRF-Token": csrf };

  const postStep = async (path, data) => {
    const response = await api.post(path, { data, headers });
    await requireOk(response, `POST ${path}`);
  };
  await postStep("/api/v1/setup/nas", { name: "e2e-nas" });
  await postStep("/api/v1/setup/timezone", { timezone: "UTC" });
  await postStep("/api/v1/setup/network", { skip: true });
  const storage = await api.get("/api/v1/setup/storage");
  await requireOk(storage, "storage discovery");
  const { devices } = await storage.json();
  if (!Array.isArray(devices) || devices.length === 0) throw new Error("Harness returned no setup storage device.");
  await postStep("/api/v1/setup/storage", { device: devices[0].id });
  await postStep("/api/v1/setup/complete", {});
  await api.storageState({ path: statePath });
}

async function prepareFixtures(dataDir) {
  const root = join(dataDir, "data");
  await mkdir(join(root, "文档"), { recursive: true, mode: 0o700 });
  await mkdir(join(root, "照片备份"), { recursive: true, mode: 0o700 });
  const files = new Map([
    ["backup-notes.txt", "备份计划：每周检查 NAS 数据副本。\n"],
    ["device-list.csv", "名称,状态\nNAS,运行中\n\"相册\",可用\n"],
    ["nas-guide.md", "# NAS 使用指南\n\n此文件属于本地视觉审查夹具。\n"],
    ["recent-upload.txt", "最近上传的文件示例。\n"],
    ["family-budget.xlsx", "预算表占位内容。\n"],
    ["trip-photo.jpg", "照片占位。\n"],
    ["文档/README.txt", "测试目录中的说明文件。\n"],
    ["文档/work-plan.txt", "工作计划占位。\n"],
    ["照片备份/2026-01.jpg", "照片占位。\n"],
    ["照片备份/2026-02.jpg", "照片占位。\n"],
  ]);
  for (const [name, contents] of files) await writeFile(join(root, name), contents, { mode: 0o600 });
}

async function waitVisible(locator, what) {
  try {
    await locator.waitFor({ state: "visible", timeout: 30_000 });
  } catch (error) {
    throw new Error(`Expected ${what} to become visible: ${String(error)}`);
  }
}

async function stabilize(page) {
  await page.evaluate(() => document.fonts.ready);
  await page.evaluate(async () => {
    const windowAnimations = [...document.querySelectorAll(".window")]
      .flatMap((element) => element.getAnimations());
    await Promise.race([
      Promise.all(windowAnimations.map((animation) => animation.finished.catch(() => undefined))),
      new Promise((resolve) => setTimeout(resolve, 2000)),
    ]);
  });
  await page.evaluate(() => new Promise((resolveFrame) => requestAnimationFrame(() => requestAnimationFrame(resolveFrame))));
}

async function savePage(page, name) {
  if (!screenshotNames.has(name) || capturedNames.has(name)) {
    throw new Error(`Unexpected or duplicate screenshot target: ${name}`);
  }
  await stabilize(page);
  await page.screenshot({
    path: join(outputDir, name),
    animations: "disabled",
    caret: "hide",
    fullPage: false,
  });
  capturedNames.add(name);
}

async function openDesktop(page) {
  for (let attempt = 0; ; attempt += 1) {
    try {
      await page.goto("/");
      break;
    } catch (error) {
      if (attempt >= 2) throw error;
      await page.waitForTimeout(1000);
    }
  }
  await waitVisible(page.getByTestId("desktop"), "desktop shell");
  await waitVisible(page.locator(".dashboard").first(), "default Dashboard");
}

async function openApp(page, appId, viewport, { maximizeWindow = viewport.width >= 900 } = {}) {
  if (appId !== "dashboard") {
    await page.getByTestId("launcher-button").click();
    await page.getByTestId(`launcher-app-${appId}`).click();
  } else {
    await waitVisible(page.locator('[data-testid^="app-dashboard-"]').first(), "Dashboard");
  }
  const window = page.locator(`.window[data-app-id="${appId}"]`).last();
  const appClass = { dashboard: ".dashboard", files: ".files-app", settings: ".settings-root", photos: ".photos-app", network: ".network-app" }[appId];
  if (appClass === undefined) throw new Error(`No screenshot root selector for ${appId}.`);
  const app = window.locator(appClass);
  await waitVisible(app, `${appId} app`);
  const maximizeButton = window.locator('[data-testid^="window-maximize-"]');
  if (maximizeWindow && await maximizeButton.isVisible() && await window.getAttribute("data-status") !== "maximized") {
    await maximizeButton.click();
    await page.waitForFunction((app) => {
      const target = document.querySelector(`.window[data-app-id="${app}"]`);
      return target?.getAttribute("data-status") === "maximized";
    }, appId);
  }
  await stabilize(page);
  return { app, window };
}

async function newPage(context, viewport) {
  const page = await context.newPage();
  await page.setViewportSize({ width: viewport.width, height: viewport.height });
  await openDesktop(page);
  return page;
}

/** settings panel 内容停稳(panel innerText 两次采样一致)。懒视图与
 * 依赖 fetch 的 tab 用这个通用等待,个别关键 tab 再叠加具体 testid。 */
async function settlePanel(page, timeout = 8000) {
  const deadline = Date.now() + timeout;
  let last = "";
  while (Date.now() < deadline) {
    const text = await page.evaluate(() =>
      document.querySelector('[data-testid="settings-panel-content"]')?.textContent ?? "",
    );
    if (text !== "" && text === last) return;
    last = text;
    await page.waitForTimeout(350);
  }
}

async function openSettingsAtTab(page, tabId, viewport, { maximize = viewport.width >= 900 } = {}) {
  const { app } = await openApp(page, "settings", viewport, { maximizeWindow: maximize });
  await waitVisible(app.getByTestId("settings-panel"), "settings panel");
  const tab = app.getByTestId(`settings-tab-${tabId}`);
  await tab.waitFor({ state: "visible", timeout: 20_000 }).catch(() => {
    throw new Error(`settings tab ${tabId} never appeared (manager chunk load or gate issue).`);
  });
  if (tabId !== "desktop") {
    await tab.click();
    await settlePanel(page);
  }
  await stabilize(page);
  return app;
}

async function captureSettingsMatrix(context, theme, viewport, name, maximize) {
  // 一次开窗,逐 tab 点击截图:settings 是 singleton,逐个重开反而更慢。
  const page = await newPage(context, viewport);
  try {
    await openSettingsAtTab(page, SETTINGS_TABS[0], viewport, { maximize });
    for (const tabId of SETTINGS_TABS) {
      if (tabId !== "desktop") {
        await page.getByTestId(`settings-tab-${tabId}`).click();
        await settlePanel(page);
        await stabilize(page);
      }
      await savePage(page, themedName(`settings-${tabId}-${name}`, theme));
    }
  } finally {
    await page.close();
  }
}

async function captureShellSurfaces(context, theme, baseURL) {
  const viewport = { width: 1440, height: 900 };
  // Launcher 展开
  {
    const page = await newPage(context, viewport);
    try {
      await page.getByTestId("launcher-button").click();
      await waitVisible(page.getByTestId("launcher-menu"), "launcher menu");
      await stabilize(page);
      await savePage(page, themedName("launcher-1440x900", theme));
    } finally {
      await page.close();
    }
  }
  // 四个 shell 面(互斥开,逐个拍)
  const panels = [
    { id: "taskcenter", button: "taskcenter-button", panel: "taskcenter-panel" },
    { id: "notifcenter", button: "notifcenter-button", panel: "notifcenter-panel" },
    { id: "transfers", button: "transfer-panel-toggle", panel: "transfer-panel-root" },
    { id: "usermenu", button: "usermenu-button", panel: "usermenu-panel" },
  ];
  for (const panel of panels) {
    const page = await newPage(context, viewport);
    try {
      await page.getByTestId(panel.button).click();
      await waitVisible(page.getByTestId(panel.panel), `${panel.id} panel`);
      await stabilize(page);
      await savePage(page, themedName(`panel-${panel.id}-1440x900`, theme));
    } finally {
      await page.close();
    }
  }
  // 登录页(未带会话的独立 context)
  const loginContext = await context.browser().newContext({
    baseURL,
    ignoreHTTPSErrors: true,
  });
  try {
    await loginContext.addInitScript((selectedTheme) => {
      localStorage.setItem("naslo.theme", selectedTheme);
      localStorage.setItem("naslo.locale", "zh");
    }, theme);
    const page = await loginContext.newPage();
    await page.setViewportSize({ width: viewport.width, height: viewport.height });
    await page.goto("/");
    await page.getByTestId("login-form").waitFor({ state: "visible", timeout: 15_000 });
    await stabilize(page);
    await savePage(page, themedName("login-1440x900", theme));
  } finally {
    await loginContext.close();
  }
}

async function captureMobileMatrix(context, theme) {
  const viewport = { width: 390, height: 844 };
  const page = await newPage(context, viewport);
  try {
    await savePage(page, themedName("desktop-390x844", theme));
  } finally {
    await page.close();
  }
  for (const appId of ["files", "settings"]) {
    const appPage = await newPage(context, viewport);
    try {
      const { app } = await openApp(appPage, appId, viewport, { maximizeWindow: false });
      if (appId === "files") await waitVisible(app.locator(".files-row").first(), "seeded file row");
      await savePage(appPage, themedName(`${appId}-390x844`, theme));
    } finally {
      await appPage.close();
    }
  }
}

async function main() {
  await mkdir(outputDir, { recursive: true });
  console.log(`Building the web bundle (output: ${phase})…`);
  await run("npm", ["run", "build"], webDir);

  const tempDir = await mkdtemp(join(tmpdir(), "naslo-ux-audit-"));
  const dataDir = join(tempDir, "harness-data");
  const infoPath = join(tempDir, "harness.json");
  const statePath = join(tempDir, "state.json");
  const prebuiltBinary = process.env["UX_AUDIT_HARNESS_BIN"];
  const binaryPath = prebuiltBinary ?? join(tempDir, "nasd-e2e");
  let server;
  let api;
  let browser;
  let stderrText = "";
  try {
    await prepareFixtures(dataDir);
    if (prebuiltBinary === undefined) {
      console.log("Building the isolated E2E harness…");
      await run("go", ["build", "-o", binaryPath, "./cmd/nasd-e2e"], repoDir);
    } else {
      console.log(`Using prebuilt harness binary: ${prebuiltBinary}`);
    }

    const port = await reservePort();
    const baseURL = `https://127.0.0.1:${port}`;
    server = spawn(binaryPath, [
      "-addr", `127.0.0.1:${port}`,
      "-data-dir", dataDir,
      "-faults",
      "-info-file", infoPath,
    ], { cwd: repoDir, stdio: ["ignore", "ignore", "pipe"], env: { ...process.env, NASLO_E2E_PHOTOS: "1" } });
    server.stderr.setEncoding("utf8");
    server.stderr.on("data", (chunk) => { stderrText = (stderrText + chunk).slice(-16_000); });
    api = await request.newContext({ baseURL, ignoreHTTPSErrors: true });
    const info = await waitForHarness(server, () => stderrText, api, infoPath);
    await establishSession(api, info, statePath);

    browser = await chromium.launch({ headless: true });
    for (const theme of themes) {
      const context = await browser.newContext({
        baseURL,
        ignoreHTTPSErrors: true,
        storageState: statePath,
      });
      // 只读生产面的罐头注入:GET 命中 stub 表即罐头应答,其余全部放行到
      // 真 harness(setup/files/sharing/identity/manager 罐头面)。写路径
      // 永不拦截——审查截图不修改任何状态。
      await context.route("**/api/**", async (route) => {
        const req = route.request();
        const pathname = new URL(req.url()).pathname;
        if (req.method() === "GET" && stubResponses.has(pathname)) {
          await route.fulfill({
            status: 200,
            contentType: "application/json",
            body: JSON.stringify(stubResponses.get(pathname)),
          });
          return;
        }
        await route.continue();
      });
      await context.addInitScript((selectedTheme) => {
        localStorage.setItem("naslo.theme", selectedTheme);
        localStorage.setItem("naslo.locale", "zh");
        localStorage.removeItem("naslo.wm.openApps");
      }, theme);
      try {
        // 桌面默认态(Dashboard 浮窗)
        {
          const page = await newPage(context, { width: 1440, height: 900 });
          try {
            await savePage(page, themedName("desktop-1440x900", theme));
          } finally {
            await page.close();
          }
        }
        // 三个内容应用 + manager Network 应用(最大化)
        for (const appId of ["dashboard", "files", "photos", "network"]) {
          const page = await newPage(context, { width: 1440, height: 900 });
          try {
            const { app } = await openApp(page, appId, { width: 1440, height: 900 });
            if (appId === "files") await waitVisible(app.locator(".files-row").first(), "seeded file row");
            if (appId === "dashboard") {
              await page.waitForFunction(() =>
                document.querySelector('[data-testid="dashboard-nas-name"]')?.textContent?.trim().length > 0,
              );
            }
            await savePage(page, themedName(`${appId}-1440x900`, theme));
          } finally {
            await page.close();
          }
        }
        // settings 全部 13 个 tab(最大化)
        await captureSettingsMatrix(context, theme, { width: 1440, height: 900 }, "1440x900", true);
        // settings 默认浮窗形态(仅 storage)
        {
          const page = await newPage(context, { width: 1440, height: 900 });
          try {
            const { app } = await openApp(page, "settings", { width: 1440, height: 900 }, { maximizeWindow: false });
            await waitVisible(app.getByTestId("settings-panel"), "settings panel");
            const tab = app.getByTestId("settings-tab-storage");
            await tab.waitFor({ state: "visible", timeout: 20_000 });
            await tab.click();
            await settlePanel(page);
            await stabilize(page);
            await savePage(page, themedName("settings-floating-storage-1440x900", theme));
          } finally {
            await page.close();
          }
        }
        await captureShellSurfaces(context, theme, baseURL);
        await captureMobileMatrix(context, theme);
      } finally {
        await context.close();
      }
    }

    const absent = [...screenshotNames].filter((name) => !capturedNames.has(name));
    if (absent.length > 0) {
      throw new Error(`Capture skipped ${absent.length} targets: ${absent.join(", ")}`);
    }
    console.log(`Captured ${capturedNames.size} screenshots into ${outputDir}`);
  } finally {
    try {
      if (browser !== undefined) await browser.close();
    } finally {
      try {
        if (api !== undefined) await api.dispose();
      } finally {
        try {
          if (server !== undefined && server.exitCode === null) {
            const exited = once(server, "exit").then(() => true);
            server.kill("SIGTERM");
            const finished = await Promise.race([exited, delay(20_000).then(() => false)]);
            if (!finished) {
              const killed = once(server, "exit");
              server.kill("SIGKILL");
              await killed;
            }
          }
        } finally {
          await rm(tempDir, { recursive: true, force: true });
        }
      }
    }
  }
}

main().catch((error) => {
  console.error(`UX audit capture failed: ${String(error)}`);
  process.exitCode = 1;
});
