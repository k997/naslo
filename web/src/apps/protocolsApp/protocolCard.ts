/*
 * 协议卡外壳(naslo-gn1de)。
 *
 * 用户指令(2026-11-13):按协议管理 provider;实例与 uid 由系统内部管理;
 * 每个协议下可切换 provider,但具体实例不对用户展示。能用视觉解决的就不
 * 用说明文字。
 *
 * 本模块提供协议页唯一的结构外壳:
 *
 *   卡头   协议名 | provider 选择(单后端也可见,禁用) | 状态徽标
 *   状态格 2×2:图标 + 短标签 + 短结论(颜色不是唯一信息载体)
 *   折叠区 配置详情 / 服务账号——长说明、表单、账号表、回执默认收起
 *
 * 状态徽标与状态格共用同一套四态语义:
 *   ok            绿  ✓ 正常
 *   unconfigured  灰  ○ 未配置
 *   pending       黄  ◐ 待确认
 *   error         红  ✕ 异常
 *
 * 图标是本模块内的状态字形(16 网格、stroke=currentColor),与功能图标
 * (Lucide, ui/icons)分开:状态字形承载的是四态区分,不是动作。四个形状
 * 两两不同,色盲用户仅凭形状即可区分;每个徽标另带 aria-label + title,
 * 颜色永远不是唯一信息通道。
 */
import { t, type CatalogKey } from "../../i18n.ts";
import { el } from "../../ui/dom.ts";

/** 四态语义。 */
export type StatusTone = "ok" | "unconfigured" | "pending" | "error";

/** 一个状态格:一条证据轴的视觉摘要。`detail` 是完整结论(进 title 与
 * 折叠区),`short` 是格内的短结论,`wire` 只落 data-word。 */
export interface StatusCell {
  testid: string;
  labelKey: CatalogKey;
  /** 已本地化的短标签。 */
  label: string;
  /** 已本地化的短结论(2–4 字)。 */
  short: string;
  /** 完整结论(一句话),只进 title。 */
  detail: string;
  tone: StatusTone;
  /** wire 词,原样落 data-word(取证)。 */
  wire: string;
}

const TONE_STATUS_KEY: Record<StatusTone, CatalogKey> = {
  ok: "protocols.status.ok",
  unconfigured: "protocols.status.unconfigured",
  pending: "protocols.status.pending",
  error: "protocols.status.error",
};

const SVG_NS = "http://www.w3.org/2000/svg";

/** 状态字形:四个形状两两不同(对勾 / 空心圆 / 半圆 / 叉号)。 */
function statusGlyph(tone: StatusTone): SVGSVGElement {
  const svg = document.createElementNS(SVG_NS, "svg");
  svg.setAttribute("viewBox", "0 0 16 16");
  svg.setAttribute("width", "14");
  svg.setAttribute("height", "14");
  svg.setAttribute("fill", "none");
  svg.setAttribute("stroke", "currentColor");
  svg.setAttribute("stroke-width", "1.75");
  svg.setAttribute("stroke-linecap", "round");
  svg.setAttribute("stroke-linejoin", "round");
  svg.setAttribute("aria-hidden", "true");
  svg.setAttribute("focusable", "false");
  svg.setAttribute("data-tone", tone);
  switch (tone) {
    case "ok":
      svg.innerHTML = '<path d="M3 8.5 6.5 12 13 4.5"/>';
      break;
    case "unconfigured":
      svg.innerHTML = '<circle cx="8" cy="8" r="5.5"/>';
      break;
    case "pending":
      svg.innerHTML = '<circle cx="8" cy="8" r="5.5"/><path d="M8 2.5a5.5 5.5 0 0 1 0 11Z" fill="currentColor" stroke="none"/>';
      break;
    case "error":
      svg.innerHTML = '<circle cx="8" cy="8" r="5.5"/><path d="m5.8 5.8 4.4 4.4"/><path d="m10.2 5.8-4.4 4.4"/>';
      break;
  }
  return svg;
}

/** 状态徽标:图标 + 短词,`aria-label` 与 `title` 都是「状态:正常」这类
 * 完整说法。`data-tone` 驱动配色,形状与文字独立给出同一信息。 */
export function statusBadge(testid: string, tone: StatusTone): HTMLElement {
  const word = t(TONE_STATUS_KEY[tone]);
  const label = t("protocols.status.aria").replace("{status}", word);
  const badge = el("span", {
    class: "protocol-status-badge",
    "data-testid": testid,
    "data-tone": tone,
    "data-word": tone,
    role: "status",
    "aria-label": label,
    title: label,
  });
  badge.append(statusGlyph(tone), el("span", { class: "protocol-status-badge-word" }, word));
  return badge;
}

/** 由各格四态合成整卡徽标:任一异常 → 异常;否则任一待确认 → 待确认;
 * 全部未配置 → 未配置;否则正常。空列表(尚未观察)= 待确认。 */
export function combineTones(tones: readonly StatusTone[]): StatusTone {
  if (tones.length === 0) return "pending";
  if (tones.includes("error")) return "error";
  if (tones.includes("pending")) return "pending";
  if (tones.every((tone) => tone === "unconfigured")) return "unconfigured";
  return "ok";
}

/** 状态格 2×2:每格 = 图标 + 短标签 + 短结论。窄窗口退化为单列(CSS
 * 容器查询)。 */
export function statusGrid(plane: string, cells: readonly StatusCell[]): HTMLElement {
  const grid = el("div", {
    class: "protocol-status-grid",
    "data-testid": `${plane}-status-grid`,
  });
  for (const cell of cells) {
    const label = `${cell.label}:${cell.short}`;
    const node = el("div", {
      class: "protocol-status-cell",
      "data-testid": cell.testid,
      "data-tone": cell.tone,
      "data-word": cell.wire,
      title: cell.detail,
      "aria-label": label,
    });
    node.append(
      statusGlyph(cell.tone),
      el("span", { class: "protocol-status-cell-label", "data-i18n": cell.labelKey }, cell.label),
      el("span", { class: "protocol-status-cell-short" }, cell.short),
    );
    grid.append(node);
  }
  return grid;
}

/** 卡容器:每个协议一张。所有卡头/状态格/折叠区都挂在它下面。 */
export function protocolCard(plane: string): HTMLElement {
  return el("section", {
    class: "protocol-card",
    "data-testid": `${plane}-plane`,
    "data-card": "protocol",
  });
}

/** 卡头:协议名 + provider 槽 + 状态徽标槽。调用方把选择器/徽标塞进槽位,
 * 这样卡头在加载中(尚无 observation)也能先立起来。 */
export function protocolCardHead(
  plane: string,
  titleKey: CatalogKey,
  titleText: string,
): { head: HTMLElement; providerSlot: HTMLElement; badgeSlot: HTMLElement } {
  const head = el("header", { class: "protocol-card-head" });
  head.append(el("h4", {
    class: "protocol-card-title",
    "data-testid": `${plane}-title`,
    "data-i18n": titleKey,
  }, titleText));
  const providerSlot = el("div", {
    class: "protocol-card-provider",
    "data-testid": `${plane}-provider-slot`,
  });
  const badgeSlot = el("div", { class: "protocol-card-badge" });
  head.append(providerSlot, badgeSlot);
  return { head, providerSlot, badgeSlot };
}

/** 一个可折叠区。`open` 由调用方从上一轮 DOM 快照恢复——重渲染不会把
 * 用户刚展开的区收起来。 */
export function cardFold(
  plane: string,
  name: string,
  summaryKey: CatalogKey,
  open: boolean,
): HTMLDetailsElement {
  const fold = el("details", {
    class: "protocol-card-fold",
    "data-testid": `${plane}-fold-${name}`,
    "data-fold": name,
  });
  if (open) fold.setAttribute("open", "");
  fold.append(el("summary", { "data-i18n": summaryKey }, t(summaryKey)));
  return fold;
}

/** 读取当前 DOM 中已展开的折叠区(重渲染前调用,按 data-fold 记名)。 */
export function captureOpenFolds(root: HTMLElement): Set<string> {
  const open = new Set<string>();
  for (const fold of root.querySelectorAll<HTMLDetailsElement>("details[data-fold][open]")) {
    const name = fold.getAttribute("data-fold");
    if (name !== null) open.add(name);
  }
  return open;
}
