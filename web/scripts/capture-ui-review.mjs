#!/usr/bin/env node
/**
 * UI/UX 布局审查专用截图脚本(docs/ui-review)。
 *
 * 与 scripts/capture-visual-review.mjs 同族:真 nasd-e2e harness(HTTPS 内存
 * 自签证书、真 sqlite/auth/files、NASLO_E2E_PHOTOS=1 罐头照片面、-faults),
 * 真 Chromium。区别:manifest 只覆盖布局审查涉及的页面(desktop shell /
 * dashboard / files / settings / photos × 1440×900 + 390×844 × light/dark),
 * 输出目录由 UI_REVIEW_OUT 指定(before/after 两轮共用同一 manifest,保证
 * 前后对比在同一视口、同一数据状态下拍摄)。
 *
 * 用法:
 *   UI_REVIEW_OUT=before node scripts/capture-ui-review.mjs
 *   UI_REVIEW_OUT=after  node scripts/capture-ui-review.mjs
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
const phase = process.env["UI_REVIEW_OUT"];
if (phase !== "before" && phase !== "after") {
  throw new Error("UI_REVIEW_OUT must be 'before' or 'after'.");
}
const outputDir = resolve(repoDir, "docs/ui-review/screenshots/web", phase);
const viewportMatrix = [
  { name: "1440x900", width: 1440, height: 900 },
  { name: "390x844", width: 390, height: 844 },
];
const themes = ["light", "dark"];
// 审查范围内的已实现应用(以 registry 为准;media 需真 Jellyfin 容器,不在
// 无容器环境截图范围内)。manager-settings 是管理面设置宿主(Phase 3 split
// 后 storage/sharing/users 等 tab 的归属,默认落 storage)。
const apps = ["dashboard", "files", "settings", "photos", "manager-settings"];

const screenshotNames = new Set();
const capturedNames = new Set();

function themedName(base, theme) {
  return `${base}${theme === "dark" ? "-dark" : ""}.png`;
}
for (const theme of themes) {
  for (const viewport of viewportMatrix) screenshotNames.add(themedName(`desktop-${viewport.name}`, theme));
  for (const app of apps) {
    for (const viewport of viewportMatrix) screenshotNames.add(themedName(`${app}-${viewport.name}`, theme));
  }
}

// 宽屏上的窄窗口(容器查询回归用例):视口保持 1440×900,把浮动窗口拖到
// 触发各档紧凑布局的宽度。修改前这些形态拿不到任何适配——视口查询对
// 可缩放窗口永不生效(files 520px 窗口在 1600px 视口下工具栏整块裁掉
// 「回收站」,已实测)。
// 970px:旧代码容器断点 920(+32px 内衬 = 952 窗口宽)给双列,新代码按
// 规范 960(+32 = 992 窗口宽)给单列——这一张同时是断点修正的证据。
const narrowWindowMatrix = [
  { app: "dashboard", width: 970, height: 620 },
  { app: "files", width: 560, height: 620 },
  { app: "settings", width: 600, height: 620 },
  { app: "photos", width: 480, height: 620 },
];
for (const theme of themes) {
  for (const entry of narrowWindowMatrix) {
    screenshotNames.add(themedName(`${entry.app}-narrowwindow-1440x900`, theme));
  }
}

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
    data: { token: info.bootstrapToken, password: "ui-review-e2e-password" },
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
  const files = new Map([
    ["backup-notes.txt", "备份计划：每周检查 NAS 数据副本。\n"],
    ["device-list.csv", "名称,状态\nNAS,运行中\n\"相册\",可用\n"],
    ["nas-guide.md", "# NAS 使用指南\n\n此文件属于本地视觉审查夹具。\n"],
    ["recent-upload.txt", "最近上传的文件示例。\n"],
    ["文档/README.txt", "测试目录中的说明文件。\n"],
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
  // 等窗口开启动画(180ms)结束再测量/截图:动画中的窗口是缩放投影,
  // 测量与拖拽点都会落空(实测 drag 静默失效)。只等窗口上的动画——
  // 加载 spinner 之类的是无限动画,getAnimations 全量等会撞上 2s 兜底。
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
  // ERR_NETWORK_CHANGED 在本机(模拟器/并行负载下)是瞬态错误,重试一次。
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
  const appClass = { dashboard: ".dashboard", files: ".files-app", settings: ".settings-root", photos: ".photos-app", "manager-settings": ".settings-root" }[appId];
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

/** Drag the window's resize handle until the window measures targetW×targetH.
 * Waits for the window open animation to finish first — measuring mid-
 * animation reads the scaled projection, and the drag point then misses
 * the handle entirely (observed: drag silently no-ops). Two-phase drag
 * (nudge, then full delta) plus a verify-retry loop keeps the final size
 * exact. */
async function resizeWindowTo(page, appId, targetW, targetH) {
  const window = page.locator(`.window[data-app-id="${appId}"]`).last();
  await window.evaluate(async (element) => {
    await Promise.all(element.getAnimations().map((animation) => animation.finished.catch(() => undefined)));
  });
  for (let attempt = 0; attempt < 3; attempt += 1) {
    const handle = window.locator('[data-testid^="window-resize-"]');
    const box = await window.boundingBox();
    const handleBox = await handle.boundingBox();
    if (box === null || handleBox === null) throw new Error(`No resize geometry for ${appId}.`);
    if (Math.abs(box.width - targetW) <= 2 && Math.abs(box.height - targetH) <= 2) return;
    const dx = targetW - box.width;
    const dy = targetH - box.height;
    const hx = handleBox.x + handleBox.width / 2;
    const hy = handleBox.y + handleBox.height / 2;
    await page.mouse.move(hx, hy);
    await page.mouse.down();
    await page.mouse.move(hx + Math.sign(dx) * 24, hy + Math.sign(dy) * 24, { steps: 3 });
    await page.mouse.move(hx + dx, hy + dy, { steps: 6 });
    await page.mouse.up();
    await page.waitForTimeout(300);
  }
  const finalBox = await window.boundingBox();
  if (finalBox === null || Math.abs(finalBox.width - targetW) > 2 || Math.abs(finalBox.height - targetH) > 2) {
    throw new Error(`Could not resize ${appId} to ${targetW}×${targetH} (got ${finalBox?.width}×${finalBox?.height}).`);
  }
}

async function captureNarrowWindows(context, theme) {
  for (const entry of narrowWindowMatrix) {
    const page = await newPage(context, { width: 1440, height: 900 });
    try {
      const { app } = await openApp(page, entry.app, { width: 1440, height: 900 }, { maximizeWindow: false });
      await resizeWindowTo(page, entry.app, entry.width, entry.height);
      if (entry.app === "files") await waitVisible(app.locator(".files-row").first(), "seeded file row");
      if (entry.app === "photos") {
        await waitVisible(app.locator('[data-testid^="photos-timeline-"]'), "photos timeline");
        await page.waitForFunction(() => document.querySelectorAll('[data-testid^="photos-cell-"]').length > 0);
      }
      if (entry.app === "settings") await waitVisible(app.getByTestId("settings-panel"), "settings panel");
      if (entry.app === "manager-settings") await waitVisible(app.getByTestId("storage-spaces-list"), "storage spaces");
      await savePage(page, themedName(`${entry.app}-narrowwindow-1440x900`, theme));
    } finally {
      await page.close();
    }
  }
}

async function captureMatrix(context, theme) {
  for (const viewport of viewportMatrix) {
    // Desktop shell(默认 Dashboard 窗口开启的原生桌面状态)。
    const shellPage = await newPage(context, viewport);
    try {
      await savePage(shellPage, themedName(`desktop-${viewport.name}`, theme));
    } finally {
      await shellPage.close();
    }
    for (const appId of apps) {
      const page = await newPage(context, viewport);
      try {
        const { app } = await openApp(page, appId, viewport);
        if (appId === "files") await waitVisible(app.locator(".files-row").first(), "seeded file row");
        if (appId === "dashboard") {
          await page.waitForFunction(() =>
            document.querySelector('[data-testid="dashboard-nas-name"]')?.textContent?.trim() === "e2e-nas",
          );
        }
        if (appId === "settings") {
          await waitVisible(app.getByTestId("settings-panel"), "settings panel");
        }
        if (appId === "manager-settings") {
          await waitVisible(app.getByTestId("storage-spaces-list"), "storage spaces");
        }
        if (appId === "photos") {
          await waitVisible(app.locator('[data-testid^="photos-timeline-"]'), "photos timeline");
          await page.waitForFunction(() => document.querySelectorAll('[data-testid^="photos-cell-"]').length > 0);
          // 确定性等待(naslo-n4tn 同款三段):占位格(无 data-asset-id)
          // → 桶资产落地重绘 → 缩略图解码完成。裸 waitForFunction 只查
          // 「img 进 DOM」,对桶往返+重绘+缩略加载管线是墙钟竞速,截图
          // 会落在灰色占位或 error 皮肤上——前后对比必须在同一稳定态。
          // 超时不致命:旧代码的 lazy+回收竞态让部分单元格永远停在中间
          // 态(正是本轮修复的问题),before 截图如实记录该状态。
          try {
            await page.waitForFunction(() => {
              const cells = [...document.querySelectorAll('[data-testid^="photos-cell-"]')];
              if (cells.length === 0) return false;
              return cells.every((cell) => {
                if (cell.hasAttribute("data-thumb-state")) return true; // 终态(失败皮肤也是终态)
                const assetId = cell.getAttribute("data-asset-id");
                if (assetId === null) return false; // 桶资产尚未落地
                const img = cell.querySelector("img");
                return img !== null && img.complete && img.naturalWidth > 0;
              });
            }, undefined, { timeout: 30_000 });
          } catch {
            const pending = await page.evaluate(() => {
              const cells = [...document.querySelectorAll('[data-testid^="photos-cell-"]')];
              const loading = cells.filter((c) => !c.hasAttribute("data-thumb-state") && c.querySelector("img") !== null && !c.querySelector("img").complete).length;
              const noAsset = cells.filter((c) => c.getAttribute("data-asset-id") === null).length;
              return { total: cells.length, loading, noAsset };
            });
            console.warn(`photos: cells still non-terminal after 30s: ${JSON.stringify(pending)}`);
          }
          const failedCells = await page.evaluate(() =>
            document.querySelectorAll('[data-testid^="photos-cell-"][data-thumb-state="failed"]').length,
          );
          if (failedCells > 0) console.warn(`photos: ${failedCells} visible cells failed their thumbnail`);
        }
        await savePage(page, themedName(`${appId}-${viewport.name}`, theme));
      } finally {
        await page.close();
      }
    }
  }
}

async function main() {
  await mkdir(outputDir, { recursive: true });
  console.log(`Building the web bundle (output: ${phase})…`);
  await run("npm", ["run", "build"], webDir);

  const tempDir = await mkdtemp(join(tmpdir(), "naslo-ui-review-"));
  const dataDir = join(tempDir, "harness-data");
  const infoPath = join(tempDir, "harness.json");
  const statePath = join(tempDir, "state.json");
  // 并行会话重构 Go 代码时,主树 go build 可能撞上半成品包冲突;此时可用
  // UI_REVIEW_HARNESS_BIN 指向外部预构建的 harness 二进制(脚本只负责
  // 起进程,不自己 build)。
  const prebuiltBinary = process.env["UI_REVIEW_HARNESS_BIN"];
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
      await context.addInitScript((selectedTheme) => {
        localStorage.setItem("naslo.theme", selectedTheme);
        localStorage.setItem("naslo.locale", "zh");
        localStorage.removeItem("naslo.wm.openApps");
      }, theme);
      try {
        if (process.env["UI_REVIEW_ONLY"] !== "narrow") await captureMatrix(context, theme);
        await captureNarrowWindows(context, theme);
      } finally {
        await context.close();
      }
    }

    const absent = [...screenshotNames].filter((name) => !capturedNames.has(name));
    if (absent.length > 0 && process.env["UI_REVIEW_ONLY"] !== "narrow") {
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
  console.error(`UI review capture failed: ${String(error)}`);
  process.exitCode = 1;
});
