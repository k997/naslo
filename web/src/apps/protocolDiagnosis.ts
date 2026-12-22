/*
 * 协议诊断的人话化(naslo-lv9gv)。
 *
 * 后端 observer 的 `detail` / `diagnosis` 是**取证原文**(英文,写给
 * 开发与诊断用,如 "the managed file has never been rendered (first
 * landing); no structural evidence exists yet")。它们不是产品文案:
 * 直接上屏会让用户在中文界面里读到整句英文,并看到 SHA256。
 *
 * 本模块做**归类**:按 (outcome 词 × 原文特征子串) 归到一组用户语言
 * 结论;原文与哈希另行交给「技术详情」折叠区保留(取证不丢)。
 *
 * 铁律:**任何未知组合都不得回退成英文原文**——回退到中性用户语言
 * (如「状态未知」)。这是本模块存在的理由:宁可说得笼统,也不要把
 * 内部诊断当产品文案。
 */
import { t, type CatalogKey } from "../i18n.ts";

/** 一条证据轴的用户语言结论 + 可选的取证原文(进折叠区)。 */
export interface DiagnosisCopy {
  /** 用户可见的结论(已本地化)。 */
  shown: string;
  /** 取证原文行(英文 detail / diagnosis / 哈希对)——只进折叠区。 */
  technical: string[];
}

/** 原文特征子串 → 用户语言结论。顺序有意义:先匹配更具体的。 */
const DETAIL_CUES: ReadonlyArray<{ cue: string; key: CatalogKey }> = [
  { cue: "never been rendered", key: "protocols.diagnosis.notCreated" },
  { cue: "first landing", key: "protocols.diagnosis.notCreated" },
  { cue: "file bytes are empty", key: "protocols.diagnosis.empty" },
  { cue: "nothing was read back", key: "protocols.diagnosis.empty" },
  { cue: "no structural evidence", key: "protocols.diagnosis.notCreated" },
  { cue: "rewritten outside", key: "protocols.diagnosis.changedOutside" },
  { cue: "outside NAS", key: "protocols.diagnosis.changedOutside" },
  { cue: "not available", key: "protocols.diagnosis.unavailable" },
];

/** outcome 词 → 中性结论(没有更具体的原文线索时使用)。 */
const OUTCOME_FALLBACK: Readonly<Record<string, CatalogKey>> = {
  Match: "protocols.diagnosis.matches",
  Drift: "protocols.diagnosis.changedOutside",
  Valid: "protocols.diagnosis.ok",
  Invalid: "protocols.diagnosis.invalid",
  Served: "protocols.diagnosis.ok",
  NotServed: "protocols.diagnosis.unavailable",
  Reachable: "protocols.diagnosis.ok",
  Unreachable: "protocols.diagnosis.unavailable",
};

/** 生成一条轴的用户可见结论 + 取证行。
 *
 * `detail` / `diagnosis` 是后端原文(可为空);`digests` 是 expected/
 * observed 的哈希对(可为空)。两者都只进 `technical`,不进 `shown`。 */
export function diagnosisCopy(
  outcome: string,
  detail: string | undefined,
  digests?: { expected?: string | undefined; observed?: string | undefined },
): DiagnosisCopy {
  const technical: string[] = [];
  if (detail !== undefined && detail.trim() !== "") technical.push(detail.trim());
  if (digests?.expected !== undefined) technical.push(`expected=${digests.expected}`);
  if (digests?.observed !== undefined) technical.push(`observed=${digests.observed}`);

  // 1) 原文线索优先(更具体)。
  const haystack = (detail ?? "").toLowerCase();
  for (const { cue, key } of DETAIL_CUES) {
    if (haystack.includes(cue)) return { shown: t(key), technical };
  }

  // 2) outcome 词兜底。
  const fallback = OUTCOME_FALLBACK[outcome];
  if (fallback !== undefined) return { shown: t(fallback), technical };

  // 3) 未知组合:中性用户语言,绝不回退英文原文。
  return { shown: t("protocols.diagnosis.unknown"), technical };
}

/** 「未知」态的统一说法:后端给了 Unknown 但没有任何可归类的线索时,
 * 不要拼接英文 detail,直接给用户语言(带取证折叠)。 */
export function unknownOutcomeCopy(detail: string | undefined): DiagnosisCopy {
  const technical = detail !== undefined && detail.trim() !== "" ? [detail.trim()] : [];
  return { shown: t("protocols.diagnosis.unknown"), technical };
}
