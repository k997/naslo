#!/usr/bin/env node
/**
 * Android(Flutter)UI 审查截图脚本(docs/ui-review)。
 *
 * 真模拟器 + 真 APK + 真后端:App 经 adb reverse 走回环明文 HTTP 访问
 * 宿主上的 nasd-e2e harness(经 web/scripts/mobile-api-proxy.mjs 反代到
 * 自签 HTTPS)——产品 cookie jar 的回环明文豁免(secureCookieSendable:
 * 127.* / localhost)让 Secure 会话 cookie 能在回环明文连接上传递,无需
 * 给产品代码加任何测试后门。
 *
 * 用法:
 *   UI_REVIEW_OUT=before node mobile/tools/capture-ui-review.mjs
 *   UI_REVIEW_OUT=after  node mobile/tools/capture-ui-review.mjs
 *
 * 前置:harness(127.0.0.1:7458)+ 反代(8099)在跑;模拟器已 boot。
 */
import { execFileSync } from "node:child_process";
import { mkdir, rm, writeFile } from "node:fs/promises";
import { readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const repoDir = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const phase = process.env["UI_REVIEW_OUT"];
if (phase !== "before" && phase !== "after") {
  throw new Error("UI_REVIEW_OUT must be 'before' or 'after'.");
}
const outputDir = resolve(repoDir, "docs/ui-review/screenshots/android", phase);
const device = process.env["ANDROID_SERIAL"] ?? "emulator-5554";
const appId = "dev.naslo.naslo_mobile";
const nasUrl = "http://127.0.0.1:8099";
const loginName = "admin";
const password = "Mobile-Passw0rd!";

function adb(args, { binary = false } = {}) {
  return execFileSync("adb", ["-s", device, ...args], binary ? {} : { encoding: "utf8" });
}

const delay = (ms) => new Promise((r) => setTimeout(r, ms));

/** Dump the UI tree and return [{text, desc, cls, cx, cy, x1, y1, x2, y2}].
 * UiTestAutomationBridge 偶发返回 null root node(窗口切换/可及性桥忙),
 * 重试到拿到真树为止。 */
function dumpUi() {
  let xml = "";
  for (let attempt = 0; attempt < 12; attempt += 1) {
    try {
      // 先删旧文件:dump 失败(null root node)时 /sdcard/ui.xml 会保留上
      // 一次的旧内容,pull 下来就是过期树——等待逻辑会拿着旧屏幕的文字
      // 误判继续(实测:App 还在 splash,脚本已在新屏幕上点击)。
      adb(["shell", "rm", "-f", "/sdcard/ui.xml"]);
      adb(["shell", "uiautomator", "dump", "/sdcard/ui.xml"]);
      execFileSync("adb", ["-s", device, "pull", "/sdcard/ui.xml", "/tmp/ui-review-ui.xml"], { stdio: "ignore" });
      xml = readFileSync("/tmp/ui-review-ui.xml", "utf8");
      if (xml.includes("<node ")) break;
      xml = "";
    } catch {
      xml = "";
    }
    execFileSync("sleep", ["1"]);
  }
  if (!xml.includes("<node ")) throw new Error("uiautomator dump kept returning a null root node");
  const nodes = [];
  for (const node of xml.match(/<node [^>]*>/g) ?? []) {
    const attr = (name) => {
      const m = node.match(new RegExp(`${name}="([^"]*)"`));
      return m === null ? "" : m[1];
    };
    const bounds = attr("bounds").match(/^\[(\d+),(\d+)\]\[(\d+),(\d+)\]$/);
    if (bounds === null) continue;
    const [x1, y1, x2, y2] = bounds.slice(1).map(Number);
    nodes.push({
      text: attr("text"),
      hint: attr("hint"),
      desc: attr("content-desc"),
      cls: attr("class").split(".").pop(),
      cx: Math.round((x1 + x2) / 2),
      cy: Math.round((y1 + y2) / 2),
      x1, y1, x2, y2,
    });
  }
  return nodes;
}

function find(nodes, predicate, what) {
  const hit = nodes.find(predicate);
  if (hit === undefined) throw new Error(`UI element not found: ${what}`);
  return hit;
}

function byText(text) {
  return (n) => n.text === text || n.desc === text;
}

function byHint(hint) {
  return (n) => n.cls === "EditText" && (n.text.includes(hint) || n.desc.includes(hint) || n.hint.includes(hint));
}

function tap(node) {
  adb(["shell", "input", "tap", String(node.cx), String(node.cy)]);
}

function type(text) {
  // 单引号包裹:zsh 会对 "!" 做历史展开,密码里的感叹号会被吃掉。
  execFileSync("adb", ["-s", device, "shell", "input", "text", `'${text}'`], { encoding: "utf8" });
}

// 底部导航的 tab 索引(与 app_shell 的常量一致)。
const NAV_TABS = ["文件", "照片", "影音", "我的"];

/** Tap a bottom-navigation tab by index:Flutter 的语义节点在
 * uiautomator dump 里偶发缺失(标签文本带播报后缀/动画中),文本匹配
 * 不可靠——改为按屏宽几何定位(N 个 tab 均分,第 i 个中心在
 * width/N*(2i+1)),y 取屏高底部 7% 处。 */
async function tester_shellTapNav(label) {
  const index = NAV_TABS.indexOf(label);
  if (index === -1) throw new Error(`unknown nav tab: ${label}`);
  // 优先语义匹配(dump 里 M3 目的地带播报后缀,前缀匹配);失败回退
  // 几何定位(N 个 tab 均分宽,第 i 个中心 x = W/N*(2i+1),y 取屏高 93%)。
  for (let attempt = 0; attempt < 8; attempt += 1) {
    const nodes = dumpUi().filter(
      (n) => n.text.startsWith(label) && n.cy > 1900,
    );
    if (nodes.length > 0) {
      tap(nodes.pop());
      await delay(1200);
      return;
    }
    await delay(1000);
  }
  const size = adb(["shell", "wm", "size"]).trim();
  const m = size.match(/(\d+)x(\d+)/);
  const [, w, h] = m.map(Number);
  const x = Math.round((w * (2 * index + 1)) / (2 * NAV_TABS.length));
  const y = Math.round(h * 0.93);
  adb(["shell", "input", "tap", String(x), String(y)]);
  await delay(1200);
}

/** Press back up to [tries] times until [text] is on screen (modal sheets
 * and pushed routes each eat one back; fixed sleeps swallow presses). */
async function backUntil(text, tries = 4) {
  for (let i = 0; i < tries; i += 1) {
    const nodes = dumpUi();
    if (nodes.some((n) => n.text.includes(text) || n.desc.includes(text))) return;
    adb(["shell", "input", "keyevent", "4"]); // KEYCODE_BACK(111 是 ESC:能关 sheet 但弹不出路由)
    await delay(1200);
  }
  throw new Error(`backUntil: never reached ${text}`);
}

async function screenshot(name) {
  await delay(600);
  const out = join(outputDir, `${name}.png`);
  const data = execFileSync("adb", ["-s", device, "exec-out", "screencap", "-p"], { maxBuffer: 64 * 1024 * 1024 });
  await writeFile(out, data);
  console.log(`  📷 ${name}.png`);
}

/** Fill an EditText identified by its hint/label; re-dumps before each tap so
 * the keyboard-shifted layout is always measured fresh. */
async function fillField(hint, text) {
  const field = find(dumpUi(), byHint(hint), `field ${hint}`);
  tap(field);
  await delay(400);
  type(text);
  await delay(400);
}

async function waitForText(text, timeoutMs = 30000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    const nodes = dumpUi();
    // 包含匹配:列表行的 text 常带第二行(如 "名字\n大小"),全等会永远等不到。
    if (nodes.some((n) => n.text.includes(text) || n.desc.includes(text))) return;
    await delay(700);
  }
  throw new Error(`Timed out waiting for UI text: ${text}`);
}

async function main() {
  await mkdir(outputDir, { recursive: true });
  console.log(`Resetting ${appId} (deterministic start)…`);
  // 装上当前构建的 APK(截图必须是当前代码的真实运行)。
  const apk = resolve(repoDir, "mobile/build/app/outputs/flutter-apk/app-debug.apk");
  execFileSync("adb", ["-s", device, "install", "-r", apk], { stdio: "inherit" });
  adb(["shell", "pm", "clear", appId]);
  adb(["reverse", "tcp:8099", "tcp:8099"]);
  adb(["shell", "monkey", "-p", appId, "-c", "android.intent.category.LAUNCHER", "1"]);
  // 冷启动(pm clear 后)在本机负载下可能触发一次瞬态 ANR 对话框,且
  // Flutter splash 到列表屏要数秒到数十秒;轮询等列表屏文字出现。
  await waitForText("添加 NAS", 90000);
  await delay(800);

  await screenshot("01-list-empty");
  tap(find(dumpUi(), byText("添加 NAS"), "Add NAS FAB"));
  await delay(1200);
  await screenshot("02-add-nas-sheet");
  await fillField("名称", "home-nas");
  await fillField("地址", nasUrl);
  await screenshot("03-add-nas-filled");
  tap(find(dumpUi(), byText("确认"), "Confirm"));
  await delay(2500);
  await screenshot("04-list-with-nas");

  // --- login ---------------------------------------------------------------
  tap(find(dumpUi(), (n) => (n.text + n.desc).includes("127.0.0.1:8099"), "NAS entry"));
  await delay(2500);
  await screenshot("05-login");
  await fillField("登录名", loginName);
  await fillField("密码", password);
  await screenshot("06-login-filled");
  tap(find(dumpUi(), byText("登录"), "Sign in"));
  // 壳落在文件 tab(底部导航默认),双根时内联选择器先行。
  await waitForText("选择存储位置", 20000);
  await delay(1200);
  await screenshot("07-home");

  // --- files(壳默认落点:文件 tab,挂载即解析)--------------------------
  // 双根 → 内联选择器(不再是 modal sheet,而是 tab 内容的一部分)。
  await waitForText("选择存储位置", 15000);
  await delay(900);
  await screenshot("08-files");
  const picker = dumpUi().filter((n) => (n.text === "spc-e2e" || n.desc === "spc-e2e")).pop();
  if (picker === undefined) throw new Error("root picker entry not found");
  tap(picker);
  await waitForText("backup-notes.txt", 15000);
  await delay(800);
  await screenshot("08b-files-root-picked");

  // --- file detail sheet ---------------------------------------------------
  await waitForText("backup-notes.txt", 15000);
  const row = find(dumpUi(), (n) => (n.text + n.desc).includes("backup-notes.txt"), "file row");
  tap(row);
  await delay(2000);
  await screenshot("09-file-detail");

  // --- photos(底部导航切照片 tab)--------------------------------------
  // 先点 Sheet 外的 modal barrier 关掉详情(不能按返回:back 会弹壳)。
  adb(["shell", "input", "tap", "540", "300"]);
  await delay(1000);
  await tester_shellTapNav("照片");
  await delay(2000); // 等 tab 切换 + 照片屏渲染
  await screenshot("10-photos");

  // --- task center / notifications / sessions ------------------------------
  // 管理入口收进「我的」tab:先切到我的,再逐个进入+截图+back 回我的。
  await tester_shellTapNav("我的");
  await waitForText("管理 NAS", 15000);
  for (const [label, name] of [["任务中心", "11-task-center"], ["通知", "12-notifications"], ["会话管理", "13-sessions"]]) {
    if (label === "会话管理") {
      // 会话管理在列表底部:先滚动到可视区。
      adb(["shell", "input", "swipe", "540", "1900", "540", "800", "400"]);
      await delay(1200);
    }
    await waitForText(label, 10000);
    tap(find(dumpUi(), (n) => n.text === label || n.desc === label, label));
    await delay(2500);
    await screenshot(name);
    if (label !== "会话管理") {
      // 非最后一个:back 回「我的」tab(管理屏推根 Navigator,back pop 回 shell)。
      adb(["shell", "input", "keyevent", "4"]);
      await delay(1500);
    }
  }

  // --- mine tab(概览卡)------------------------------------------------
  // 会话管理是最后一个入口,截屏时还停在会话屏:back 回「我的」。
  adb(["shell", "input", "keyevent", "4"]);
  await delay(1200);
  await screenshot("14-home-status");

  console.log(`Captured screenshots into ${outputDir}`);
}

main().catch((error) => {
  console.error(`Mobile capture failed: ${String(error)}`);
  process.exitCode = 1;
});

