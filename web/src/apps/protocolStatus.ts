/*
 * 协议状态语义(naslo-gn1de)。
 *
 * 证据轴的 wire 词(outcome:Valid / Match / Drift / Invalid / Served /
 * NotServed / Reachable / Unreachable / Unknown / StructUnknown …)是取证,
 * 不是产品文案。本模块把 (outcome × 后端 detail 线索) 归到一个四态
 * tone + 一个 2–4 字短结论 + 一句完整结论:
 *
 *   ok            正常   绿 ✓
 *   unconfigured  未配置 灰 ○
 *   pending       待确认 黄 ◐
 *   error         异常   红 ✕
 *
 * 短结论服务 2×2 状态格(视觉),完整结论进 title / 折叠区;后端英文原文
 * 与哈希仍只走 `technical`(取证不丢)。
 *
 * 铁律与 protocolDiagnosis 一致:**任何未知组合都不得回退成英文原文**,
 * 回退到「待确认」+ 中性结论。
 */
import { t, type CatalogKey } from "../i18n.ts";
import { diagnosisCopy } from "./protocolDiagnosis.ts";
import type { StatusTone } from "./protocolsApp/protocolCard.ts";

/** 一条证据轴的状态摘要。 */
export interface AxisStatus {
  tone: StatusTone;
  /** 2–4 字短结论(2×2 状态格)。 */
  short: string;
  /** 一句完整结论(状态格 title / 折叠区)。 */
  shown: string;
  /** 取证原文 + 哈希对(只进技术详情折叠区)。 */
  technical: string[];
}

/** 短结论 key:与 diagnosisCopy 的完整结论分开取词,保证格内不出现长句。 */
const SHORT_BY_OUTCOME: Readonly<Record<string, CatalogKey>> = {
  Match: "protocols.short.match",
  Drift: "protocols.short.drift",
  Valid: "protocols.short.valid",
  Invalid: "protocols.short.invalid",
  Served: "protocols.short.served",
  NotServed: "protocols.short.unavailable",
  Reachable: "protocols.short.reachable",
  Unreachable: "protocols.short.unavailable",
};

/** 原文线索 → 短结论(先匹配更具体的;顺序即优先级)。 */
const SHORT_BY_CUE: ReadonlyArray<{ cue: string; key: CatalogKey }> = [
  { cue: "never been rendered", key: "protocols.short.notCreated" },
  { cue: "first landing", key: "protocols.short.notCreated" },
  { cue: "no structural evidence", key: "protocols.short.notCreated" },
  { cue: "file bytes are empty", key: "protocols.short.empty" },
  { cue: "nothing was read back", key: "protocols.short.empty" },
  { cue: "rewritten outside", key: "protocols.short.changedOutside" },
  { cue: "outside NAS", key: "protocols.short.changedOutside" },
];

/** outcome → tone。StructUnknown/Unknown 与不在表内的词都是「待确认」:
 * 未知不是失败,未知就是未知。 */
const TONE_BY_OUTCOME: Readonly<Record<string, StatusTone>> = {
  Match: "ok",
  Valid: "ok",
  Served: "ok",
  Reachable: "ok",
  Drift: "error",
  Invalid: "error",
  NotServed: "error",
  Unreachable: "error",
  Unknown: "pending",
};

/** 生成一条轴的状态摘要。`digests` 只进 technical。 */
export function axisStatus(
  outcome: string,
  detail: string | undefined,
  digests?: { expected?: string | undefined; observed?: string | undefined },
): AxisStatus {
  const copy = diagnosisCopy(outcome, detail, digests);
  const haystack = (detail ?? "").toLowerCase();
  const cue = SHORT_BY_CUE.find((c) => haystack.includes(c.cue));
  let short: string | undefined;
  let tone = TONE_BY_OUTCOME[outcome] ?? "pending";
  if (cue !== undefined) {
    short = t(cue.key);
    // 原文线索比 outcome 词更具体,它决定 tone:
    //  - 尚未生成 / 空文件 = 首次落地前的诚实状态 → 灰「未配置」;
    //  - 被外部修改 = 真异常 → 红;
    //  - 其余线索按 outcome 表。
    if (cue.key === "protocols.short.changedOutside") {
      tone = "error";
    } else if (
      cue.key === "protocols.short.notCreated" ||
      cue.key === "protocols.short.empty"
    ) {
      tone = "unconfigured";
    }
  } else if (outcome === "StructUnknown") {
    short = t("protocols.short.notCreated");
    tone = "unconfigured";
  } else if (outcome === "Unknown") {
    short = t("protocols.short.unknown");
  } else {
    const key = SHORT_BY_OUTCOME[outcome];
    short = key === undefined ? t("protocols.short.unknown") : t(key);
    if (key === undefined) tone = "pending";
  }
  return { tone, short, shown: copy.shown, technical: copy.technical };
}

/** 端口占用轴的短语义(不是 outcome 词):occupied=true 是事实,不是失败。 */
export function occupancyStatus(occupied: boolean): AxisStatus {
  return {
    tone: occupied ? "pending" : "ok",
    short: t(occupied ? "protocols.short.portsTaken" : "protocols.short.portsFree"),
    shown: t(occupied ? "protocols.diagnosis.portsTaken" : "protocols.diagnosis.portsFree"),
    technical: [],
  };
}
