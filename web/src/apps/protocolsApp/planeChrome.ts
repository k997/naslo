/*
 * 协议观察面板的共享外壳(naslo-no43o)。三个 plane 的观察区结构相同:
 * 一个纵向事实栈,承载「可用性」以及每条证据轴(标签 + 值)。此前三个
 * plane 都把容器写成 `.settings-field`(单行 flex),内部每轴又用
 * `.settings-field`,嵌套 flex 让各轴横向挤成条状、文字竖排(用户实机
 * 截图)。这里把容器与行各自只有一个职责:
 *
 *  - `.settings-factlist` 是块级纵向栈(不是单行 flex);
 *  - `.settings-factrow` 是「标签 + 值」一行:baseline 对齐、可换行,
 *    值至少保留 240px 再换列,绝不被压成逐字竖排;
 *  - `.settings-tableflow` 让证据表/账号表在窄容器下横向滚动,而不是
 *    撑破面板(表格自身语义不变)。
 *
 * 三个 plane 共用同一套节点构造,避免同构漂移。
 */
import { el } from "../../ui/dom.ts";
import { t } from "../../i18n.ts";

/** 观察面板容器:纵向事实栈。`title` 已本地化;`titleKey` 用于语言切换
 * 后重新应用文案。 */
export function factPanel(plane: string, title: string, titleKey: string): HTMLElement {
  const panel = el("div", { class: "settings-factlist", "data-testid": `${plane}-observation` });
  panel.append(el("h5", { "data-i18n": titleKey }, title));
  return panel;
}

/** 一条证据行:标签 + 值。`shown` 是已本地化的词(可含服务器 detail);
 * `word` 原样落在 data-word 上。options.valueTestid 缺省为
 * `${testid}-word`;options.labelKey 让标签带 data-i18n(语言切换后
 * 可重新应用);options.attrs 追加行级事实(data-present/data-running 等)。 */
export function factRow(
  testid: string,
  label: string,
  shown: string,
  word: string,
  options: {
    valueTestid?: string;
    labelKey?: string;
    attrs?: Record<string, string>;
    /** 取证折叠区(naslo-lv9gv):后端诊断原文与校验哈希只能待在这里,
     * 默认收起。常规视图只显示 `shown`(用户语言)。 */
    technical?: readonly string[];
  } = {},
): HTMLElement {
  const row = el("div", {
    class: "settings-factrow",
    "data-testid": testid,
    "data-word": word,
    ...(options.attrs ?? {}),
  });
  row.append(el("span", {
    class: "settings-fieldlabel settings-mono",
    ...(options.labelKey === undefined ? {} : { "data-i18n": options.labelKey }),
  }, label));
  const value = el("span", {
    class: "settings-value settings-mono",
    "data-testid": options.valueTestid ?? `${testid}-word`,
    "data-word": word,
  }, shown);
  row.append(value);
  if (options.technical !== undefined && options.technical.length > 0) {
    // 取证不丢:原文与哈希留在收起的技术详情里,不进常规视图。
    const fold = el("details", {
      class: "settings-advanced settings-factrow-technical",
      "data-testid": `${testid}-technical`,
    });
    fold.append(el("summary", { "data-i18n": "protocols.technicalDetails" },
      t("protocols.technicalDetails")));
    for (const line of options.technical) {
      fold.append(el("div", { class: "settings-mono settings-technical-line" }, line));
    }
    row.append(fold);
  }
  return row;
}

/** 表格滚动容器:保持 `.settings-table` 自身的卡片行语义,只在窄容器
 * 下提供横向滚动,避免表格撑破面板。 */
export function tableFlow(table: HTMLElement): HTMLElement {
  const wrap = el("div", { class: "settings-tableflow" });
  wrap.append(table);
  return wrap;
}
