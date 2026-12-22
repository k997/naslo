/*
 * naslo-fbsv e2e 尾项两条腿(真后端 cmd/nasd-e2e,吃 go:embed 的
 * internal/web/dist —— 跑本 spec 前必须 `cd web && npm run build` 刷新
 * 产物:fbsv 的 hover 规则不在旧 dist CSS 里,旧资产必假红)。
 *
 * 腿一 hover 反馈(fbsv ①):network.css 原来没有任何控件 hover 规则;
 * 该窗口的按钮脸上是 .settings-action,其 hover 规则住在 settings.css,
 * Network 窗口单独打开(不经 Settings)时那个文件不在加载面里——悬停
 * 无任何视觉反馈。修法:network.css 镜像同款规则(同 tokens,无新词表)。
 * jsdom 不跑真实 selector 匹配/hit-testing,所以这是 e2e 腿:
 *   - Network 实例(必须覆盖,正是修的腿):launcher 直开,悬停
 *     network-refresh 与 network-mode-basic,borderColor/backgroundColor
 *     前后必须变化;并钉住镜像规则本体在文档 CSS 里(机制锚)。
 *   - Settings 实例(既有行为防回归):tab(background+color)与
 *     shortcuts 总开关(border+background);内嵌 Network 面的
 *     .settings-action(border+background)随 naslo-rpjx Phase 3 拆分
 *     归位 manager-settings 窗口(单独一腿,经 manager bundle 加载)。
 * 产物形态注:当前 vite 构建把全部表面 CSS 合进一个 bundle(CSS 未按
 * app 拆分),单看 Network 窗口的 hover 今天即使没有镜像规则也可能借
 * 全局 bundle 通过——所以腿一同时钉「hover 契约」与「镜像规则在产物
 * 里」两件事:哪天 CSS 拆分落地,hover 契约对单独打开的 Network 窗口
 * 依然长牙;镜像规则被删则规则锚先红。
 *
 * 腿二 时间线宽度扫描(fbsv ②):columnsFor 原来的 floor(width/cell)
 * 算术对每个宽度 w∈[cell·c,(cell+gap)·c+pad−gap) 多算一列,行内容
 * (c·cell+(c−1)·gap+pad)溢出容器,出现横向滚动条。修法:算术计入
 * 行 padding(8px)与列 gap(4px)。腿在真浏览器里对 Photos 窗口做
 * 多次 resize(拖真实 window-resize 手柄走 wm.resize/clampGeometry
 * 全链),逐宽度点断言 .photos-timeline 的 scrollWidth<=clientWidth。
 *
 * 数据面注:/api/photos 在 cmd/nasd-e2e 尚未挂载(photos.spec.ts 的门
 * 仍自跳过;挂载随 Immich 适配器票落地),真后端种照片今天不可行。本
 * 腿钉的是前端布局算术(columnsFor × photos.css 行 padding/gap),故在
 * 浏览器 wire 边界用 page.route 供两个时间线读面的罐头 JSON——网格
 * 布局、resize 观测、CSS 全是真实前端代码在真浏览器里跑;数据真实性
 * 由门后的集成腿负责,不在此重复。
 *
 * 等待纪律:每次 resize 后用 expect.poll 等「布局收敛」(容器宽到位且
 * 首行 cell 数 == columnsFor(clientWidth))——resize→ResizeObserver→
 * 重排是异步管线;收敛后才是硬断言(scrollWidth<=clientWidth 不进
 * poll:旧算术会「收敛地」溢出,进 poll 等于掩盖)。无 sleep。
 *
 * 重排触发(naslo-hb4q,如实记录):宽度-only resize 被 ui/virtual.ts
 * fire() 的 window-identical 去重吞掉(可见行集不变→不重画),列数到
 * 下次重画才更新——本 spec 实测发现的产品缺口,修复裁决见该票。腿内
 * resize 后滚动一行再滚回,走产品自带的确定性重画路径(可见行集变化→
 * paint→columns() 重算)让布局落地;这不是掩盖:断言本体照旧在收敛后
 * 硬断言,旧算术在任一溢出带内点仍必红(它「收敛地」溢出)。
 */
import { expect, test, type Locator, type Page } from "@playwright/test";
import { columnsFor, TIMELINE_ROW_GAP_PX, TIMELINE_ROW_PAD_PX } from "../src/apps/photosApp/timelineGrid.ts";
// naslo-rpjx Phase 3:Network(独立 app 与 settings network tab)是
// manager 面——经 manager bridge 运行时注册后才有 launcher 入口。
import { openManagerApp, openSettingsAdmin } from "./managerUI.ts";

/** 方格边长(px)。与 apps/photosApp/photosApp.ts 的 PHOTOS_CELL_PX 一致;
 * 不直接 import 该模块——其依赖链带 CSS,playwright 的 node 侧转换不收。 */
const CELL_PX = 160;

/** 悬停前后的计算样式快照(getComputedStyle 不同步 transition,断言走
 * expect.poll 等 :hover 规则生效;任何中间过渡帧≠初值即已「有反馈」)。 */
interface StyleProbe {
  borderColor: string;
  backgroundColor: string;
  color: string;
}

async function styleProbe(locator: Locator): Promise<StyleProbe> {
  return locator.evaluate((el) => {
    const s = getComputedStyle(el);
    return { borderColor: s.borderColor, backgroundColor: s.backgroundColor, color: s.color };
  });
}

function changedKeys(before: StyleProbe, after: StyleProbe): string[] {
  const changed: string[] = [];
  if (before.borderColor !== after.borderColor) changed.push("borderColor");
  if (before.backgroundColor !== after.backgroundColor) changed.push("backgroundColor");
  if (before.color !== after.color) changed.push("color");
  return changed;
}

/** Established-session entry:storageState holds the e2e session cookie. */
async function openDesktop(page: Page): Promise<void> {
  await page.goto("/");
  await expect(page.getByTestId("desktop")).toBeVisible();
}

/** Launcher 直开一个 app,返回该 app 的窗口元素。窗口带 180ms 的
 * window-in 开窗动画(scale 0.97→1 + 淡入);几何测量/拖拽/悬停都必须
 * 等动画终态(transform none / opacity 1,rest 态契约与 desktop-shell
 * naslo-739g 同款)——实测在动画中段量窗口,盒与命中双双漂移。 */
async function openApp(page: Page, appId: string): Promise<Locator> {
  await page.getByTestId("launcher-button").click();
  await page.getByTestId(`launcher-app-${appId}`).click();
  const win = page.locator(`.window[data-app-id="${appId}"]`);
  await expect(win).toBeVisible();
  await expect
    .poll(async () => win.evaluate((el) => `${getComputedStyle(el).transform}/${getComputedStyle(el).opacity}`), {
      message: "window-in 开窗动画落定",
      timeout: 5_000,
    })
    .toBe("none/1");
  return win;
}

/** 悬停前把指针停到视口左上角空白(壳层背景,无任何控件 hover 规则;
 * 实机取证 (0,0) 命中无类名 DIV),并等目标的 :hover 确实退出。
 * naslo-2l5m 取证:openApp 点击 launcher 项后指针停在原落点,窗口
 * cascade 开窗恰好把 settings-tab-network 垫在该点下——before 基线拍
 * 到的已是 :hover 终态(bg/color 与规则值逐字相同),hover() 无新增
 * 变化,下面这组 diff 断言恒红。实机同时验证 .settings-tab:hover 规则
 * 命中且生效(产品语义无缺陷),故修探针基线,不改断言轴与强度。 */
async function parkPointerAway(locator: Locator): Promise<void> {
  await locator.page().mouse.move(0, 0);
  await expect
    .poll(async () => locator.evaluate((el) => el.matches(":hover")), {
      message: "停针后目标 :hover 退出(基线必须取在未悬停态)",
      timeout: 5_000,
    })
    .toBe(false);
}

/** 悬停并断言指定轴的计算样式全部变化(:hover 规则生效,含 100ms
 * transition 的中间帧不计)。返回实际变化轴集合。 */
async function hoverChanged(locator: Locator, axes: (keyof StyleProbe)[], message: string): Promise<string[]> {
  await parkPointerAway(locator);
  const before = await styleProbe(locator);
  await locator.hover();
  let changed: string[] = [];
  await expect
    .poll(
      async () => {
        changed = changedKeys(before, await styleProbe(locator));
        return axes.every((axis) => changed.includes(axis));
      },
      { message, timeout: 5_000 },
    )
    .toBe(true);
  return changed;
}

test("naslo-fbsv ①: core Settings 窗口主控件悬停有视觉反馈(tab/总开关)", async ({ page }) => {
  await openDesktop(page);
  const settings = await openApp(page, "settings");

  // ①a tab(非激活态,默认激活页是 desktop——Phase 3 拆分后内容面
  // 默认页):hover 背景+前景变化。
  const tab = settings.getByTestId("settings-tab-security");
  await expect(tab).toBeVisible();
  await hoverChanged(tab, ["backgroundColor", "color"], "settings-tab 悬停出现视觉反馈(背景+前景)");

  // ①b 快捷键总开关:hover border+背景变化。o2t5 把它从头排常驻位挪进
  // Desktop & Preferences 类目(默认激活页),断言轴与强度不变。
  await settings.getByTestId("settings-tab-desktop").click();
  const toggle = settings.getByTestId("settings-shortcuts-toggle");
  await expect(toggle).toBeVisible();
  const toggleChanged = await hoverChanged(
    toggle,
    ["borderColor", "backgroundColor"],
    "settings-shortcuts-toggle 悬停出现视觉反馈(border+背景)",
  );
  expect.soft(toggleChanged, "总开关 hover 覆盖 borderColor 与 backgroundColor").toEqual(
    expect.arrayContaining(["borderColor", "backgroundColor"]),
  );
});

test("naslo-fbsv ①: manager settings 内嵌 Network 面悬停有视觉反馈(Phase 3 归位)", async ({ page }) => {
  await openDesktop(page);
  // ①c 内嵌 Network 面(原 core Settings 的 network tab,naslo-rpjx 拆分
  // 后随管理面归位 manager-settings):.settings-action 的 hover 走
  // settings.css 既有规则——border+背景都变。CSS 由 manager bundle 自带。
  const manager = await openSettingsAdmin(page);
  await manager.getByTestId("settings-tab-network").click();
  const refresh = manager.getByTestId("network-refresh");
  await expect(refresh).toBeEnabled();
  const refreshChanged = await hoverChanged(
    refresh,
    ["borderColor", "backgroundColor"],
    "manager settings 内嵌 Network 面 .settings-action 悬停出现视觉反馈",
  );
  expect.soft(refreshChanged, ".settings-action hover 覆盖 borderColor 与 backgroundColor").toEqual(
    expect.arrayContaining(["borderColor", "backgroundColor"]),
  );
});

test("naslo-fbsv ①: Network 窗口单独打开,.settings-action 悬停有视觉反馈(镜像规则腿)", async ({ page }) => {
  await openDesktop(page);
  // 关键前提:全程不开 Settings——本腿只覆盖 Network 实例。(Phase 3:
  // network 是 manager 面,openManagerApp 等运行时注册后再开。)
  const network = await openManagerApp(page, "network");

  // 机制锚:fbsv ① 的镜像规则本体随产物可用(.network-root
  // .settings-action:hover:not(:disabled))。
  const hasMirrorRule = await page.evaluate(() => {
    for (const sheet of Array.from(document.styleSheets)) {
      let rules: CSSRuleList;
      try {
        rules = sheet.cssRules;
      } catch {
        continue; // 跨域表不可读;本产物全部同源,此臂只是防御
      }
      for (const rule of Array.from(rules)) {
        if (rule instanceof CSSStyleRule) {
          const sel = rule.selectorText ?? "";
          if (sel.includes("network-root") && sel.includes("settings-action:hover")) return true;
        }
      }
    }
    return false;
  });
  expect(hasMirrorRule, "network.css 的 .settings-action hover 镜像规则在文档 CSS 里").toBe(true);

  // load() 落定后按钮才从 disabled 复活(render() 整树替换,之后无再
  // 渲染源;harness 未挂 /api/network,观测读取以 typed 拒绝快速落定,
  // 按钮照常渲染——悬停契约不依赖观测成功)。
  const refresh = network.getByTestId("network-refresh");
  await expect(refresh).toBeEnabled();
  const refreshChanged = await hoverChanged(
    refresh,
    ["borderColor", "backgroundColor"],
    "Network 窗口 .settings-action 悬停出现视觉反馈(fbsv ① 修复腿)",
  );
  expect.soft(refreshChanged, "hover 覆盖 borderColor 与 backgroundColor(镜像规则同款两轴)").toEqual(
    expect.arrayContaining(["borderColor", "backgroundColor"]),
  );

  // 主模式切换(同一条镜像规则管到的第二个常驻控件)。
  const mode = network.getByTestId("network-mode-advanced");
  await expect(mode).toBeVisible();
  await hoverChanged(mode, ["borderColor", "backgroundColor"], "Network 窗口模式切换按钮悬停出现视觉反馈");
});

test("naslo-fbsv ②: Photos 时间线逐宽度点无横向溢出(columnsFor 计入 pad+gap)", async ({ page }) => {
  // wire 边界罐头(理由见文件头数据面注):一个桶 96 张,足够在全部
  // 扫描宽度点铺满首行。
  const BUCKET = "2026-09";
  const COUNT = 96;
  await page.route("**/api/photos/timeline/bucket*", (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path.endsWith("/buckets")) {
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ buckets: [{ timeBucket: BUCKET, count: COUNT }] }),
      });
    }
    return route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ timeBucket: BUCKET, count: COUNT, assets: [] }),
    });
  });

  await openDesktop(page);
  const photos = await openApp(page, "photos");
  const timeline = photos.locator('[data-testid^="photos-timeline-"]');
  await expect(timeline).toBeVisible();
  await expect(timeline.locator(".photos-timeline-row").first()).toBeVisible();

  // 窗口层是视口内嵌层(实测 1280×720 视口下为 1232×550)且
  // overflow:clip,而 wm 几何模型是 1920×1080(naslo-739g 注释钉过
  // 「模型 px ≠ 视口层」)——cascade 默认落点下窗口底部连同 resize
  // 手柄会落在层外被裁掉(不可画、不可命中,实测 elementFromPoint 打
  // 穿到桌面背景)。先把窗口上移让底缘进层,之后的拖拽才作用于真手柄。
  const layerBox = await page.getByTestId("window-layer").boundingBox();
  const winBox = await photos.boundingBox();
  if (layerBox === null || winBox === null) throw new Error("窗口层或窗口无盒");
  const overshoot = winBox.y + winBox.height - (layerBox.y + layerBox.height);
  if (overshoot >= 0) {
    const titlebar = photos.locator(".window-titlebar");
    const tb = await titlebar.boundingBox();
    if (tb === null) throw new Error("标题栏无盒");
    // 抓标题中段(避开左端交通灯按钮:move 模式对 button 目标让路)。
    await page.mouse.move(tb.x + tb.width / 2, tb.y + tb.height / 2);
    await page.mouse.down();
    await page.mouse.move(tb.x + tb.width / 2, tb.y + tb.height / 2 - overshoot - 8);
    await page.mouse.up();
    await expect
      .poll(async () => {
        const box = await photos.boundingBox();
        const layer = await page.getByTestId("window-layer").boundingBox();
        if (box === null || layer === null) return false;
        return box.y + box.height <= layer.y + layer.height;
      }, { message: "窗口底缘移入窗口层(手柄脱离裁剪区)", timeout: 5_000 })
      .toBe(true);
  }

  const handle = photos.locator('[data-testid^="window-resize-"]');
  const colsFor = (clientWidth: number): number =>
    columnsFor(clientWidth, CELL_PX, TIMELINE_ROW_PAD_PX, TIMELINE_ROW_GAP_PX);

  // 扫描点:旧算术的溢出带 [cell·c,(cell+gap)·c+pad−gap) 对 c=3/4/5/6
  // 是 [480,500)/[640,660)/[800,824)/[960,988)(容器 clientWidth)。
  // 带的起/中/尾 + 带间中点都钉:旧代码在任一带内点必溢出(红),
  // 新算术在全点不溢出(绿)。
  const CONTAINER_TARGETS = [
    484, 492, 499, //
    636, 640, 648, 656, 659, //
    700, 760, //
    796, 800, 812, 823, //
    900, //
    956, 960, 972, 987, //
    1000,
  ];

  for (const target of CONTAINER_TARGETS) {
    // 适配定位:窗口宽 = 目标容器宽 + 当前 chrome(窗口与容器的差值
    // 含窗体 padding、应用框架、边框,逐点重测不靠常数)。
    const chrome = await photos.evaluate((win) => {
      const tl = win.querySelector('[data-testid^="photos-timeline-"]');
      return win.getBoundingClientRect().width - (tl instanceof HTMLElement ? tl.clientWidth : 0);
    });
    const winW = await photos.evaluate((win) => win.getBoundingClientRect().width);
    const dx = target + chrome - winW;
    const hb = await handle.boundingBox();
    if (hb === null) throw new Error("window-resize 手柄无盒(视口过窄被 media query 藏起?)");
    await page.mouse.move(hb.x + hb.width / 2, hb.y + hb.height / 2);
    await page.mouse.down();
    await page.mouse.move(hb.x + hb.width / 2 + dx, hb.y + hb.height / 2);
    await page.mouse.up();

    // 列数失效路径的确定性重画(naslo-hb4q,见文件头):滚动一行改变
    // 可见行集→paint→columns() 以当前容器宽重算;随后滚回,下一宽度点
    // 从同一滚动位置出发。
    await timeline.evaluate((el) => {
      el.scrollTop = Math.min(el.scrollTop + 160, el.scrollHeight);
    });

    // 收敛等待(不是断言本体):容器宽到位且首行 cell 数 ==
    // columnsFor(clientWidth)——resize→ResizeObserver→重排异步落地;
    // 谓词返回实时状态字,超时红时 Call Log 直接给出未收敛原因。
    await expect
      .poll(
        async () => {
          const s = await timeline.evaluate((el) => ({
            clientW: el.clientWidth,
            cells: el.querySelector(".photos-timeline-row")?.querySelectorAll(".photos-cell").length ?? 0,
          }));
          if (Math.abs(s.clientW - target) > 1) return `container=${String(s.clientW)} (target ${String(target)})`;
          if (s.cells !== colsFor(s.clientW) || s.cells < 1) {
            return `cells=${String(s.cells)} cols=${String(colsFor(s.clientW))} @clientW=${String(s.clientW)}`;
          }
          return "ok";
        },
        { message: `时间线布局在容器宽 ${target}px 收敛`, timeout: 5_000 },
      )
      .toBe("ok");

    // 断言本体(收敛后硬断言;不进 poll——旧算术会「收敛地」溢出)。
    const m = await timeline.evaluate((el) => ({
      clientW: el.clientWidth,
      scrollW: el.scrollWidth,
      cells: el.querySelector(".photos-timeline-row")?.querySelectorAll(".photos-cell").length ?? 0,
    }));
    expect(
      m.scrollW,
      `容器 ${m.clientW}px(${m.cells} 列)无横向溢出:scrollWidth ${m.scrollW} <= clientWidth ${m.clientW}`,
    ).toBeLessThanOrEqual(m.clientW);

    // 滚回顶部,下一宽度点从同一滚动位置出发。
    await timeline.evaluate((el) => {
      el.scrollTop = 0;
    });
  }
});
