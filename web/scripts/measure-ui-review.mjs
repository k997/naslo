#!/usr/bin/env node
/**
 * UI 审查几何测量脚本(docs/ui-review):真 harness + 真 Chromium,量关键
 * 元素的 bounding box 与溢出事实,输出 JSON 供布局审查与回归比对。
 *
 * 用法: node scripts/measure-ui-review.mjs [--viewports 320x844,390x844,768x1024,1440x900]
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
  await new Promise((resolveClose, rejectClose) => {
    server.close((error) => (error ? rejectClose(error) : resolveClose()));
  });
  if (address === null || typeof address === "string") throw new Error("Could not reserve a local TCP port.");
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
      // retry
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

const viewportArg = process.argv.find((arg) => arg.startsWith("--viewports="));
const viewportMatrix = (viewportArg ? viewportArg.slice("--viewports=".length).split(",") : ["320x844", "390x844", "768x1024", "1440x900"])
  .map((name) => {
    const [width, height] = name.split("x").map(Number);
    return { name, width, height };
  });
const apps = ["dashboard", "files", "settings", "photos", "manager-settings"];
const appClass = {
  dashboard: ".dashboard",
  files: ".files-app",
  settings: ".settings-root",
  photos: ".photos-app",
  "manager-settings": ".settings-root",
};

async function measureApp(page, appId) {
  return page.evaluate(({ appId, appClass }) => {
    const rect = (selector) => {
      const node = document.querySelector(selector);
      if (node === null) return null;
      const box = node.getBoundingClientRect();
      return { x: Math.round(box.x), y: Math.round(box.y), w: Math.round(box.width), h: Math.round(box.height) };
    };
    const overflow = (selector) => {
      const node = document.querySelector(selector);
      if (node === null) return null;
      return {
        scrollW: node.scrollWidth,
        clientW: node.clientWidth,
        scrollH: node.scrollHeight,
        clientH: node.clientHeight,
        overflowsX: node.scrollWidth > node.clientWidth + 1,
      };
    };
    const windowNode = document.querySelector(`.window[data-app-id="${appId}"]:last-of-type`) ?? document.querySelector(`.window[data-app-id="${appId}"]`);
    const windowStyle = windowNode === null ? null : {
      inlineWidth: windowNode.style.width, inlineLeft: windowNode.style.left,
      status: windowNode.getAttribute("data-status"),
    };
    return {
      appRect: rect(appClass[appId]),
      windowRect: rect(`.window[data-app-id="${appId}"]`),
      windowStyle,
      pageOverflow: {
        scrollW: document.documentElement.scrollWidth,
        clientW: document.documentElement.clientWidth,
      },
      appOverflow: overflow(appClass[appId]),
    };
  }, { appId, appClass });
}

async function main() {
  const tempDir = await mkdtemp(join(tmpdir(), "naslo-ui-measure-"));
  const dataDir = join(tempDir, "harness-data");
  const infoPath = join(tempDir, "harness.json");
  const statePath = join(tempDir, "state.json");
  const binaryPath = join(tempDir, "nasd-e2e");
  let server;
  let api;
  let browser;
  let stderrText = "";
  const report = {};
  try {
    await prepareFixtures(dataDir);
    await run("go", ["build", "-o", binaryPath, "./cmd/nasd-e2e"], repoDir);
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
    const context = await browser.newContext({ baseURL, ignoreHTTPSErrors: true, storageState: statePath });
    await context.addInitScript(() => {
      localStorage.setItem("naslo.theme", "light");
      localStorage.setItem("naslo.locale", "zh");
      localStorage.removeItem("naslo.wm.openApps");
    });
    try {
      for (const viewport of viewportMatrix) {
        report[viewport.name] = {};
        const page = await context.newPage();
        await page.setViewportSize({ width: viewport.width, height: viewport.height });
        await page.goto("/");
        await page.waitForSelector('[data-testid="desktop"]');
        await page.waitForSelector(".dashboard");
        await delay(500);
        for (const appId of apps) {
          if (appId !== "dashboard") {
            await page.getByTestId("launcher-button").click();
            await page.getByTestId(`launcher-app-${appId}`).click();
          }
          await page.waitForSelector(`.window[data-app-id="${appId}"] ${appClass[appId]}`, { timeout: 15_000 });
          if (viewport.width >= 900) {
            const maximizeButton = page.locator(`.window[data-app-id="${appId}"]`).last().locator('[data-testid^="window-maximize-"]');
            if (await maximizeButton.isVisible()) {
              const status = await page.locator(`.window[data-app-id="${appId}"]`).last().getAttribute("data-status");
              if (status !== "maximized") {
                await maximizeButton.click();
                await page.waitForFunction((app) => {
                  const target = document.querySelector(`.window[data-app-id="${app}"]:last-of-type`);
                  return target?.getAttribute("data-status") === "maximized";
                }, appId);
              }
            }
          }
          await delay(400);
          report[viewport.name][appId] = await measureApp(page, appId);
        }
        await page.close();
      }
    } finally {
      await context.close();
    }
    console.log(JSON.stringify(report, null, 1));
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
            await Promise.race([exited, delay(20_000).then(() => false)]);
          }
        } finally {
          await rm(tempDir, { recursive: true, force: true });
        }
      }
    }
  }
}

main().catch((error) => {
  console.error(`UI measure failed: ${String(error)}`);
  process.exitCode = 1;
});
