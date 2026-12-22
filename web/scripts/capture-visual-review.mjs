#!/usr/bin/env node
/**
 * Rebuilds the current macOS sample screenshots against a fresh, isolated
 * nasd-e2e instance and removes obsolete PNGs from that sample directory.
 * Run from web/: npm run visual-review:capture
 *
 * File fixtures and permission failures use the real isolated harness.
 * dashboard-synthetic-* screenshots additionally intercept only Dashboard
 * read endpoints in Playwright so the healthy, data-rich visual state can be
 * reviewed without presenting synthetic readings as device observations.
 */
import { spawn } from "node:child_process";
import { once } from "node:events";
import { mkdir, mkdtemp, readFile, readdir, rm, stat, writeFile } from "node:fs/promises";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { chromium, request } from "playwright";

const webDir = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const repoDir = resolve(webDir, "..");
const outputDir = join(webDir, "visual-review", "macos-samples");
const viewportMatrix = [
  { name: "1440x900", width: 1440, height: 900 },
  { name: "768x1024", width: 768, height: 1024 },
  { name: "390x844", width: 390, height: 844 },
  { name: "1024x768", width: 1024, height: 768 },
  { name: "320x844", width: 320, height: 844 },
];
const themes = ["light", "dark"];
const apps = ["dashboard", "files", "settings"];

// Visual-review-only API fixture. This is deliberately scoped to one browser
// page and the Dashboard read faces; it never enters app runtime code, build
// output, harness state, or a real NAS API. The setup/spaces/disks values are
// coherent with one another so the dashboard's full-data layout can be judged.
const dashboardSyntheticResponses = new Map([
  ["/api/v1/setup", {
    bootstrap: "ESTABLISHED",
    adminUid: "visual-review-admin",
    adminName: "review",
    nasName: { source: "SET", value: "NASlo 家庭 NAS" },
    timezone: { source: "SET", value: "Asia/Shanghai" },
    network: { source: "SET", mode: "DHCP" },
    storage: { source: "SET", deviceId: "8:0" },
    storageSpace: { source: "SKIPPED" },
    completed: true,
    completedAt: "2026-10-15T08:00:00Z",
    updatedAt: "2026-10-15T08:00:00Z",
  }],
  ["/api/v1/status", {
    collectedAt: "2026-10-15T09:30:00Z",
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
      collectedAt: `2026-10-15T${time}Z`,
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
        createdAt: "2026-10-01T08:00:00Z", updatedAt: "2026-10-15T08:00:00Z",
      },
      {
        uid: "spc-archive", name: "照片归档", management: "External", availability: "Available",
        confirmedRevision: 1, observedRevision: 1, entityVersion: 2, drift: false,
        createdAt: "2026-10-02T08:00:00Z", updatedAt: "2026-10-15T08:00:00Z",
      },
    ],
  }],
  ["/api/v1/storage/disks", {
    scan: {
      scanId: "visual-review-scan", bootId: "visual-review-boot", coverage: "COMPLETE", fresh: true,
      startedAt: "2026-10-15T09:29:00Z", collectedAt: "2026-10-15T09:29:01Z", committedAt: "2026-10-15T09:29:02Z",
    },
    disks: [
      { majorMinor: "8:0", name: "sda", deviceType: "disk", sizeBytes: 4398046511104, judgement: "IN_USE", reasons: ["mounted"] },
      { majorMinor: "8:16", name: "sdb", deviceType: "disk", sizeBytes: 4398046511104, judgement: "IN_USE", reasons: ["mounted"] },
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
      observedAt: "2026-10-15T09:30:00Z",
      haveLinkDetail: false,
      haveNetworkd: false,
    },
  }],
  ["/api/v1/operations", {
    operations: [
      {
        uid: "op-backup-running", kind: "protection.backup.run", target: "照片归档/",
        state: "running", danger: "NORMAL", confirm: "NOT_REQUIRED", progressDone: 68, progressTotal: 100,
        createdAt: "2026-10-15T09:20:00Z", startedAt: "2026-10-15T09:20:05Z", updatedAt: "2026-10-15T09:29:00Z",
      },
      {
        uid: "op-snapshot-done", kind: "protection.snapshot.create", target: "家庭资料/",
        state: "succeeded", danger: "NORMAL", confirm: "NOT_REQUIRED", progressDone: 1, progressTotal: 1,
        createdAt: "2026-10-15T08:50:00Z", startedAt: "2026-10-15T08:50:01Z", finishedAt: "2026-10-15T08:50:20Z",
        updatedAt: "2026-10-15T08:50:20Z",
      },
    ],
    complete: true,
  }],
  ["/api/v1/notifications", {
    notifications: [{
      uid: "ntf-backup-complete", kind: "ALERT", title: "备份已完成", body: "照片归档已更新。",
      severity: "INFO", state: "SENT", attempts: 1, occurrences: 1,
      createdAt: "2026-10-15T08:50:20Z", updatedAt: "2026-10-15T08:50:20Z",
    }],
    complete: true,
  }],
]);
const dashboardSyntheticInsufficientHistory = {
  samples: [
    {
      collectedAt: "2026-10-15T09:29:45Z",
      cpuPercent: 18.1,
      mem: { totalBytes: 34359738368, availableBytes: 21474836480, usedBytes: 12884901888 },
    },
    {
      collectedAt: "2026-10-15T09:30:00Z",
      cpuPercent: 18.4,
      mem: { totalBytes: 34359738368, availableBytes: 21474836480, usedBytes: 12884901888 },
    },
  ],
};
const screenshotNames = new Set();
const capturedNames = new Set();

function themedName(base, theme) {
  return `${base}${theme === "dark" ? "-dark" : ""}.png`;
}

for (const app of apps) {
  for (const viewport of viewportMatrix) {
    for (const theme of themes) screenshotNames.add(themedName(`${app}-${viewport.name}`, theme));
  }
}
for (const theme of themes) {
  for (const size of ["1440x900", "1024x768", "768x1024", "390x844", "320x844"]) {
    screenshotNames.add(themedName(`dashboard-synthetic-${size}`, theme));
  }
  for (const size of ["1440x900", "390x844"]) {
    screenshotNames.add(themedName(`dashboard-synthetic-history-insufficient-${size}`, theme));
  }
  for (const size of ["1440x900", "768x1024", "390x844"]) {
    screenshotNames.add(themedName(`dashboard-synthetic-history-${size}`, theme));
  }
}
screenshotNames.add("dashboard-synthetic-floating-1440x900.png");
for (const theme of themes) {
  for (const size of ["1440x900", "390x844"]) {
    screenshotNames.add(themedName(`files-error-${size}`, theme));
    screenshotNames.add(themedName(`files-error-details-${size}`, theme));
  }
  screenshotNames.add(themedName("files-error-recovered-390x844", theme));
  for (const state of ["selected", "multiselected", "archive-sheet"]) {
    screenshotNames.add(themedName(`files-${state}-390x844`, theme));
  }
  for (const state of ["categories", "groups"]) {
    screenshotNames.add(themedName(`settings-${state}-390x844`, theme));
  }
  for (const size of ["1440x900", "768x1024", "390x844"]) {
    screenshotNames.add(themedName(`settings-disk-detail-${size}`, theme));
  }
  screenshotNames.add(themedName("settings-init-blocked-1440x900", theme));
}
screenshotNames.add("icon-set-1440x900.png");
screenshotNames.add("dock-detail-1440x900.png");

for (const app of apps) screenshotNames.add(`${app}-floating-1440x900.png`);

if (screenshotNames.size !== 84) {
  throw new Error(`Screenshot manifest contains ${screenshotNames.size} entries; expected 84.`);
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
  await new Promise((resolveClose, rejectClose) => server.close((error) => (error ? rejectClose(error) : resolveClose())));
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
    data: { token: info.bootstrapToken, password: "visual-review-e2e-password" },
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

async function saveDock(page) {
  const name = "dock-detail-1440x900.png";
  if (!screenshotNames.has(name) || capturedNames.has(name)) throw new Error(`Unexpected or duplicate screenshot target: ${name}`);
  const dock = page.getByTestId("dock");
  await waitVisible(dock, "Dock");
  await stabilize(page);
  await dock.screenshot({ path: join(outputDir, name), animations: "disabled" });
  capturedNames.add(name);
}

async function openDesktop(page) {
  await page.goto("/");
  await waitVisible(page.getByTestId("desktop"), "desktop shell");
  await waitVisible(page.locator(".dashboard").first(), "default Dashboard");
}

async function openApp(page, appId, viewport, { maximizeWindow = viewport.width >= 900 } = {}) {
  if (appId === "dashboard") {
    await waitVisible(page.locator('[data-testid^="app-dashboard-"]').first(), "Dashboard");
  } else {
    await page.getByTestId("launcher-button").click();
    await page.getByTestId(`launcher-app-${appId}`).click();
  }
  const window = page.locator(`.window[data-app-id="${appId}"]`).last();
  const appClass = { dashboard: ".dashboard", files: ".files-app", settings: ".settings-root" }[appId];
  if (appClass === undefined) throw new Error(`No screenshot root selector for ${appId}.`);
  const app = window.locator(appClass);
  await waitVisible(app, `${appId} app`);
  const maximizeButton = window.locator('[data-testid^="window-maximize-"]');
  if (maximizeWindow && await maximizeButton.isVisible() && await window.getAttribute("data-status") !== "maximized") {
    await maximizeButton.click();
    await window.waitFor({ state: "visible" });
    await page.waitForFunction((app) => {
      const target = document.querySelector(`.window[data-app-id="${app}"]`);
      return target?.getAttribute("data-status") === "maximized";
    }, appId);
  }
  await stabilize(page);
  return { app, window };
}

async function captureFloatingWindows(context) {
  const viewport = { width: 1440, height: 900 };
  const floatingSize = {
    dashboard: { width: 1040, height: 640 },
    files: { width: 1080, height: 640 },
    settings: { width: 1000, height: 640 },
  };
  for (const appId of apps) {
    const page = await newPage(context, viewport);
    try {
      if (appId !== "dashboard") {
        const initialDashboard = page.locator('.window[data-app-id="dashboard"]').last();
        const closeDashboard = initialDashboard.locator('[data-testid^="window-close-"]');
        await waitVisible(closeDashboard, "initial Dashboard window close control");
        await closeDashboard.click();
        await initialDashboard.waitFor({ state: "detached" });
      }
      const { app, window } = await openApp(page, appId, viewport, { maximizeWindow: false });
      if (await window.getAttribute("data-status") === "maximized") {
        throw new Error(`${appId} did not open in its default floating window state.`);
      }
      if (appId === "files") await waitVisible(app.locator(".files-row").first(), "seeded file row");
      if (appId === "settings") await waitVisible(app.getByTestId("storage-spaces-list"), "storage spaces");
      if (appId === "dashboard") {
        await page.waitForFunction(() =>
          document.querySelector('[data-testid="dashboard-nas-name"]')?.textContent?.trim() === "e2e-nas",
        );
      }
      await window.evaluate(async (element) => {
        await Promise.all(element.getAnimations().map((animation) => animation.finished.catch(() => undefined)));
      });
      const [frame, layer, dock] = await Promise.all([
        window.boundingBox(),
        page.getByTestId("window-layer").boundingBox(),
        page.getByTestId("dock").boundingBox(),
      ]);
      if (frame === null || layer === null || dock === null) {
        throw new Error(`${appId} floating geometry could not be measured.`);
      }
      const expected = floatingSize[appId];
      if (Math.abs(frame.width - expected.width) > 1 || Math.abs(frame.height - expected.height) > 1) {
        throw new Error(`${appId} floating size ${frame.width}×${frame.height} differs from ${expected.width}×${expected.height}.`);
      }
      if (Math.abs(frame.x + frame.width / 2 - (layer.x + layer.width / 2)) > 2) {
        throw new Error(`${appId} floating window is not centered in the desktop layer.`);
      }
      const dockGap = dock.y - (frame.y + frame.height);
      if (dockGap < 24 || dockGap > 40) {
        throw new Error(`${appId} floating window leaves ${dockGap}px above Dock; expected 24–40px.`);
      }
      await savePage(page, `${appId}-floating-1440x900.png`);
    } finally {
      await page.close();
    }
  }
}

async function newPage(context, viewport) {
  const page = await context.newPage();
  await page.setViewportSize({ width: viewport.width, height: viewport.height });
  await openDesktop(page);
  return page;
}

async function captureCoreMatrix(context, theme) {
  for (const viewport of viewportMatrix) {
    for (const appId of apps) {
      const page = await newPage(context, viewport);
      try {
        const { app } = await openApp(page, appId, viewport);
        if (appId === "files") {
          try {
            await waitVisible(app.locator(".files-row").first(), "seeded file row");
          } catch (error) {
            console.error("Files screen text at timeout:", (await app.innerText()).slice(0, 2_000));
            console.error("Files test IDs at timeout:", await app.locator("[data-testid]").evaluateAll((nodes) =>
              nodes.map((node) => node.getAttribute("data-testid"))));
            throw error;
          }
        }
        if (appId === "dashboard") {
          await page.waitForFunction(() =>
            document.querySelector('[data-testid="dashboard-nas-name"]')?.textContent?.trim() === "e2e-nas" &&
            document.querySelectorAll('[data-testid="dashboard-storage-space-row"]').length >= 2,
          );
        }
        if (appId === "settings") {
          await waitVisible(app.getByTestId("storage-spaces-list"), "storage spaces");
          await page.waitForFunction(() => document.querySelectorAll('[data-testid="storage-space-row"]').length >= 2);
        }
        await savePage(page, themedName(`${appId}-${viewport.name}`, theme));
      } finally {
        await page.close();
      }
    }
  }
}

async function captureSyntheticDashboard(
  context,
  theme,
  viewport,
  size,
  { floating = false, insufficientHistory = false, historyFocus = false } = {},
) {
  const page = await context.newPage();
  const returnedFaces = new Set();
  await page.setViewportSize({ width: viewport.width, height: viewport.height });
  await page.route("**/api/v1/**", async (route) => {
    const request = route.request();
    const pathname = new URL(request.url()).pathname;
    const body = request.method() === "GET"
      ? pathname === "/api/v1/status/history" && insufficientHistory
        ? dashboardSyntheticInsufficientHistory
        : dashboardSyntheticResponses.get(pathname)
      : undefined;
    if (body === undefined) {
      await route.continue();
      return;
    }
    returnedFaces.add(pathname);
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify(body),
    });
  });

  try {
    await openDesktop(page);
    const { app, window } = await openApp(page, "dashboard", viewport, {
      maximizeWindow: !floating && viewport.width >= 900,
    });
    await Promise.all([
      waitVisible(app.getByTestId("dashboard-metric-cpu"), "synthetic CPU reading"),
      waitVisible(app.getByTestId("dashboard-metric-mem"), "synthetic memory reading"),
      waitVisible(app.getByTestId("dashboard-storage-capacity-total"), "synthetic storage capacity"),
      waitVisible(app.getByTestId("dashboard-op-row").first(), "synthetic task state"),
      waitVisible(app.getByTestId("dashboard-alert-row"), "synthetic notification"),
    ]);
    await page.waitForFunction(
      (expectHistory) => document.querySelector('[data-testid="dashboard-health-badge"]')?.getAttribute("data-tone") === "ok" &&
        document.querySelector('[data-testid="dashboard-storage-group-name"]')?.textContent === "家庭资料" &&
        (expectHistory
          ? document.querySelector('[data-testid="dashboard-history-cpu-chart"] polyline')?.getAttribute("points") !== ""
          : document.querySelector('[data-testid="dashboard-history-insufficient"]') !== null &&
            document.querySelector('[data-testid="dashboard-history-cpu-chart"]') === null),
      !insufficientHistory,
    );
    const missingFaces = [...dashboardSyntheticResponses.keys()].filter((path) => !returnedFaces.has(path));
    if (missingFaces.length > 0) {
      throw new Error(`Synthetic Dashboard fixture was not used for read faces: ${missingFaces.join(", ")}`);
    }
    if (floating && await window.getAttribute("data-status") === "maximized") {
      throw new Error("Synthetic Dashboard floating capture unexpectedly maximized its window.");
    }
    const appBounds = await app.boundingBox();
    if (!insufficientHistory && size === "390x844") {
      for (const testId of ["dashboard-cpu-value", "dashboard-mem-value"]) {
        const bounds = await app.getByTestId(testId).boundingBox();
        if (appBounds === null || bounds === null || bounds.y < appBounds.y || bounds.y + bounds.height > appBounds.y + appBounds.height) {
          throw new Error(`Synthetic Dashboard ${testId} is below the first visible content area at ${size}.`);
        }
      }
    }
    if (!insufficientHistory && size === "390x844") {
      const dockBounds = await page.getByTestId("dock").boundingBox();
      const critical = [
        app.getByTestId("dashboard-health-badge"),
        app.getByTestId("dashboard-storage-space-row").first(),
        app.getByTestId("dashboard-storage-space-row").last(),
        app.getByTestId("dashboard-storage-capacity-total"),
        app.getByTestId("dashboard-cpu-value"),
        app.getByTestId("dashboard-mem-value"),
      ];
      if (dockBounds === null) throw new Error("Could not measure the mobile Dock.");
      for (const item of critical) {
        const bounds = await item.boundingBox();
        if (bounds === null || bounds.y + bounds.height > dockBounds.y - 8) {
          throw new Error("Synthetic Dashboard critical content is hidden by the mobile Dock at " + size + ".");
        }
      }
    }
    if (!insufficientHistory) {
      const cpuCard = await app.getByTestId("dashboard-metric-cpu").boundingBox();
      const memCard = await app.getByTestId("dashboard-metric-mem").boundingBox();
      if (cpuCard === null || memCard === null || Math.abs(cpuCard.y - memCard.y) > 1 || Math.abs(cpuCard.height - memCard.height) > 1) {
        throw new Error(`CPU and memory cards are misaligned at ${size}.`);
      }
    }
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth);
    if (overflow) throw new Error(`Synthetic Dashboard at ${size} has horizontal page overflow.`);
    if (insufficientHistory || historyFocus) {
      await app.getByTestId("dashboard-history").scrollIntoViewIfNeeded();
      if (insufficientHistory) {
        await waitVisible(app.getByTestId("dashboard-history-insufficient"), "insufficient synthetic history state");
        if (await app.getByTestId("dashboard-history-cpu-chart").count() !== 0) {
          throw new Error("Insufficient synthetic history unexpectedly rendered a chart.");
        }
      } else {
        for (const testId of ["dashboard-history-cpu-chart", "dashboard-history-mem-chart"]) {
          const chart = app.getByTestId(testId);
          await waitVisible(chart, `synthetic ${testId}`);
          const points = await chart.locator("polyline").getAttribute("points");
          if (points === null || points.trim().split(/\s+/).length < 5) {
            throw new Error(`Synthetic history chart ${testId} does not have enough visible data points.`);
          }
        }
      }
    }
    const target = floating
      ? "dashboard-synthetic-floating-1440x900.png"
      : themedName(
        insufficientHistory
          ? `dashboard-synthetic-history-insufficient-${size}`
          : historyFocus
            ? `dashboard-synthetic-history-${size}`
            : `dashboard-synthetic-${size}`,
        theme,
      );
    await savePage(page, target);
  } finally {
    await page.close();
  }
}

async function captureFileSelection(context, theme) {
  const viewport = { width: 390, height: 844 };
  const page = await newPage(context, viewport);
  try {
    await openApp(page, "files", viewport);
    await waitVisible(page.locator(".files-row").first(), "seeded file row");
    const rootId = (await page.locator(".files-app").last().getAttribute("data-testid"))?.slice("app-files-".length);
    if (rootId === undefined) throw new Error("Could not read Files window id.");
    await page.getByTestId(`files-archive-select-${rootId}-0`).check();
    await waitVisible(page.getByTestId(`files-selection-count-${rootId}`), "single selection count");
    await savePage(page, themedName("files-selected-390x844", theme));
    await page.getByTestId(`files-archive-select-${rootId}-1`).check();
    await savePage(page, themedName("files-multiselected-390x844", theme));
    await page.getByTestId(`files-archive-configure-${rootId}`).click();
    await waitVisible(page.getByTestId(`files-archive-dialog-${rootId}`), "archive sheet");
    await savePage(page, themedName("files-archive-sheet-390x844", theme));
  } finally {
    await page.close();
  }
}

async function captureFileError(context, baseURL, theme, viewport, size) {
  const page = await newPage(context, viewport);
  try {
    await openApp(page, "files", viewport);
    await waitVisible(page.locator(".files-row").first(), "seeded file row before permission injection");
    const armed = await context.request.post(`${baseURL}/e2e/faults`, {
      data: { kind: "files_permission_denied", once: true },
    });
    await requireOk(armed, "arm files_permission_denied fault");
    const filesWindow = page.locator(".files-app").last();
    const rootId = (await filesWindow.getAttribute("data-testid"))?.slice("app-files-".length);
    if (rootId === undefined) throw new Error("Could not read Files window id for error capture.");
    await page.getByTestId(`files-reload-${rootId}`).click();
    const error = page.getByTestId(`files-error-${rootId}`);
    await waitVisible(error, "permission refusal");
    await savePage(page, themedName(`files-error-${size}`, theme));
    await error.locator(".naslo-refusal-details summary").click();
    await savePage(page, themedName(`files-error-details-${size}`, theme));
    if (size === "390x844") {
      await error.locator('[data-testid$="-retry"]').click();
      await waitVisible(page.locator(".files-row").first(), "recovered file row");
      await error.waitFor({ state: "hidden" });
      await savePage(page, themedName("files-error-recovered-390x844", theme));
    }
  } finally {
    await page.close();
  }
}

async function captureSettingsNavigation(context, theme) {
  const viewport = { width: 390, height: 844 };
  const page = await newPage(context, viewport);
  try {
    await openApp(page, "settings", viewport);
    await page.getByTestId("settings-mobile-back-categories").click();
    const nav = page.getByTestId("settings-mobile-nav");
    await page.waitForFunction(() => document.querySelector('[data-testid="settings-mobile-nav"]')?.getAttribute("data-level") === "categories");
    await savePage(page, themedName("settings-categories-390x844", theme));
    await page.getByTestId("settings-mobile-back-groups").click();
    await page.waitForFunction(() => document.querySelector('[data-testid="settings-mobile-nav"]')?.getAttribute("data-level") === "groups");
    await savePage(page, themedName("settings-groups-390x844", theme));
    await waitVisible(nav, "Settings mobile navigation");
  } finally {
    await page.close();
  }
}

async function captureDiskDetail(context, theme, viewport, size) {
  const page = await newPage(context, viewport);
  try {
    await openApp(page, "settings", viewport);
    const details = page.locator('[data-testid^="storage-disk-details-"]').first();
    await waitVisible(details, "disk details disclosure");
    await details.scrollIntoViewIfNeeded();
    await details.locator("summary").click();
    await page.waitForFunction((testId) => document.querySelector(`[data-testid="${testId}"]`)?.hasAttribute("open") === true,
      await details.getAttribute("data-testid"));
    await details.locator(".settings-device-details-body").scrollIntoViewIfNeeded();
    await savePage(page, themedName(`settings-disk-detail-${size}`, theme));
  } finally {
    await page.close();
  }
}

async function captureInitBlocked(context, theme) {
  const viewport = { width: 1440, height: 900 };
  const page = await newPage(context, viewport);
  try {
    await openApp(page, "settings", viewport);
    const trigger = page.getByTestId("storage-init-open");
    await waitVisible(trigger, "disk initialization entry");
    await trigger.scrollIntoViewIfNeeded();
    await trigger.click();
    const blocked = page.getByTestId("storage-init-empty");
    await waitVisible(blocked, "fail-closed disk initialization explanation");
    await blocked.scrollIntoViewIfNeeded();
    await savePage(page, themedName("settings-init-blocked-1440x900", theme));
  } finally {
    await page.close();
  }
}

async function cleanExpiredPNGs() {
  let removed = 0;
  for (const entry of await readdir(outputDir, { withFileTypes: true })) {
    if (!entry.isFile() || !entry.name.toLowerCase().endsWith(".png") || screenshotNames.has(entry.name)) continue;
    await rm(join(outputDir, entry.name));
    removed += 1;
  }
  return removed;
}

async function main() {
  await mkdir(outputDir, { recursive: true });
  console.log("Building the web bundle…");
  await run("npm", ["run", "build"], webDir);

  const tempDir = await mkdtemp(join(tmpdir(), "naslo-visual-review-"));
  const dataDir = join(tempDir, "harness-data");
  const infoPath = join(tempDir, "harness.json");
  const statePath = join(tempDir, "state.json");
  const binaryPath = join(tempDir, "nasd-e2e");
  let server;
  let api;
  let browser;
  let stderrText = "";
  try {
    await prepareFixtures(dataDir);
    console.log("Building the isolated E2E harness…");
    await run("go", ["build", "-o", binaryPath, "./cmd/nasd-e2e"], repoDir);

    const port = await reservePort();
    const baseURL = `https://127.0.0.1:${port}`;
    server = spawn(binaryPath, [
      "-addr", `127.0.0.1:${port}`,
      "-data-dir", dataDir,
      "-faults",
      "-info-file", infoPath,
    ], { cwd: repoDir, stdio: ["ignore", "ignore", "pipe"] });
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
        await captureCoreMatrix(context, theme);
        for (const [size, viewport] of [
          ["1440x900", { width: 1440, height: 900 }],
          ["1024x768", { width: 1024, height: 768 }],
          ["768x1024", { width: 768, height: 1024 }],
          ["390x844", { width: 390, height: 844 }],
          ["320x844", { width: 320, height: 844 }],
        ]) {
          await captureSyntheticDashboard(context, theme, viewport, size);
        }
        for (const [size, viewport] of [
          ["1440x900", { width: 1440, height: 900 }],
          ["768x1024", { width: 768, height: 1024 }],
          ["390x844", { width: 390, height: 844 }],
        ]) {
          await captureSyntheticDashboard(context, theme, viewport, size, { historyFocus: true });
        }
        for (const [size, viewport] of [
          ["1440x900", { width: 1440, height: 900 }],
          ["390x844", { width: 390, height: 844 }],
        ]) {
          await captureSyntheticDashboard(context, theme, viewport, size, { insufficientHistory: true });
        }
        if (theme === "light") {
          await captureSyntheticDashboard(
            context,
            theme,
            { width: 1440, height: 900 },
            "1440x900",
            { floating: true },
          );
        }
        if (theme === "light") await captureFloatingWindows(context);
        await captureFileSelection(context, theme);
        await captureFileError(context, baseURL, theme, { width: 1440, height: 900 }, "1440x900");
        await captureFileError(context, baseURL, theme, { width: 390, height: 844 }, "390x844");
        await captureSettingsNavigation(context, theme);
        await captureDiskDetail(context, theme, { width: 1440, height: 900 }, "1440x900");
        await captureDiskDetail(context, theme, { width: 768, height: 1024 }, "768x1024");
        await captureDiskDetail(context, theme, { width: 390, height: 844 }, "390x844");
        await captureInitBlocked(context, theme);
        if (theme === "light") {
          const page = await newPage(context, { width: 1440, height: 900 });
          try {
            await saveDock(page);
            // Keep the running Dashboard marker in the Dock detail, then
            // close its default window so the icon-set frame shows every
            // desktop icon unobstructed.
            const dashboardWindow = page.locator('.window[data-app-id="dashboard"]').first();
            await dashboardWindow.locator('[data-testid^="window-close-"]').click();
            await page.waitForFunction(() =>
              document.querySelector('.window[data-app-id="dashboard"]') === null,
            );
            await page.mouse.move(1200, 620);
            await savePage(page, "icon-set-1440x900.png");
          } finally {
            await page.close();
          }
        }
      } finally {
        await context.close();
      }
    }

    const absent = [...screenshotNames].filter((name) => !capturedNames.has(name));
    if (absent.length > 0) throw new Error(`Capture skipped ${absent.length} targets: ${absent.join(", ")}`);
    const invalid = [];
    for (const name of screenshotNames) {
      const path = join(outputDir, name);
      try {
        const info = await stat(path);
        if (!info.isFile() || info.size === 0) invalid.push(name);
      } catch {
        invalid.push(name);
      }
    }
    if (invalid.length > 0) throw new Error(`Capture incomplete (${invalid.length}/${screenshotNames.size} invalid): ${invalid.join(", ")}`);
    const removed = await cleanExpiredPNGs();
    console.log(`Captured ${capturedNames.size} screenshots (${screenshotNames.size} current files); removed ${removed} expired PNGs.`);
    console.log(`Review directory: ${outputDir}`);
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
  console.error(`Visual review capture failed: ${String(error)}`);
  process.exitCode = 1;
});
