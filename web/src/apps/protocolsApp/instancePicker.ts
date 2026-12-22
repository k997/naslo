/*
 * Protocol backend resolution (naslo-mu545, 2026-11-12 user ruling:
 * 实例内部化). An instance (pin- uid, creation marker, identity state,
 * ordinal) is the system's internal runtime carrier — it is NOT a product
 * concept and must never appear in any product surface. What the operator
 * may choose is the PROTOCOL and, when one protocol genuinely has several
 * backend products, the backend itself (Samba / SFTPGo / Gerbera …).
 *
 * This module therefore resolves the provider's registered backend rows
 * INTERNALLY: the uid stays inside this module and the planes' data
 * attributes / wire calls. What the operator sees is the backend PRODUCT
 * name (SFTPGo / Gerbera / VersityGW …), and a provider with exactly one
 * registered backend needs no choice at all — the plane observes it on
 * mount and names the product in its annotation.
 *
 * Source: naslo-mu545 (「用户裁决(2026-11-12 追加):实例是系统内部运行
 * 载体,不是产品概念」) and naslo-no43o (标题只写协议,产品名回到「后端」
 * 位置). Registration rows remain the honest source: external/unregistered
 * instances are never listed and nothing is discovered.
 */
import { t } from "../../i18n.ts";
import { el } from "../../ui/dom.ts";
import { isSurfaceAbsent } from "../../api/managerPlane.ts";
import { listSharingInstances } from "../../api/sharingAdmin.ts";

/** One resolved backend: the uid is INTERNAL (data attributes / wire
 * only), provider is the registry's category word (used only to resolve
 * the product name), and ordinal is the 1-based position kept for
 * internal ordering. */
export interface ProtocolBackend {
  uid: string;
  provider: string;
  ordinal: number;
}

/** One backend load: the provider's registered rows plus the capability
 * verdict. An unenveloped 404 means the sharing face is absent from this
 * deployment (the planes' capability empty state). Any OTHER refusal is
 * rethrown — a typed refusal must surface verbatim, never be dressed up
 * as a capability absence (诚实降级, never fail-open). */
export interface ProtocolBackendsLoad {
  backends: ProtocolBackend[];
  surfaceAbsent: boolean;
}

/** Loads the registered backends of one provider kind (the registry's
 * category word: "sftpgo" for the FTP/SFTP plane, "gerbera", "s3gateway").
 * The rows keep the registry's deterministic order; the uid never leaves
 * this module's callers' internal state. */
export async function loadProtocolBackends(provider: string): Promise<ProtocolBackendsLoad> {
  try {
    const res = await listSharingInstances();
    const backends = res.instances
      .filter((row) => row.provider === provider)
      .map((row, index) => ({ uid: row.instanceUid, provider: row.provider, ordinal: index + 1 }));
    return { backends, surfaceAbsent: false };
  } catch (e) {
    if (isSurfaceAbsent(e)) return { backends: [], surfaceAbsent: true };
    throw e;
  }
}

/** True only when the operator genuinely has a backend choice: more than
 * one registered backend for the provider. A single backend renders no
 * control at all. */
export function needsBackendChoice(backends: ProtocolBackend[]): boolean {
  return backends.length > 1;
}

/** provider 类别词 → 产品名(naslo-no43o)。产品名是事实,不是翻译文案:
 * 与 source 说明里的叫法一致(web/src/i18n.ts 的 protocols.*.source)。
 * 无映射时逐字回退 provider 词。 */
const PROVIDER_PRODUCTS: Record<string, string> = {
  sftpgo: "SFTPGo",
  gerbera: "Gerbera",
  smb: "Samba",
  nfs: "NFS",
  webdav: "WebDAV",
  s3gateway: "VersityGW",
};

/** provider 类别词 → 后端产品名:映射表命中用产品名,否则逐字回退
 * provider 词。uid/创建方式/身份状态永不参与(naslo-mu545)。供无
 * ProtocolBackend 上下文的产品面复用——如删除回执的实例处置行。 */
export function providerProduct(provider: string): string {
  return PROVIDER_PRODUCTS[provider] ?? provider;
}

/** 后端产品名(用户可见的唯一后端标签)。 */
export function backendProduct(b: ProtocolBackend): string {
  return providerProduct(b.provider);
}

/** 选项标签:产品名;重名时第 2 个起追加序号(「SFTPGo」「SFTPGo 2」),
 * 这样同名后端仍可区分,而唯一的产品不靠编号说话。 */
export function backendOptionLabels(backends: ProtocolBackend[]): string[] {
  const counts = new Map<string, number>();
  for (const b of backends) {
    const name = backendProduct(b);
    counts.set(name, (counts.get(name) ?? 0) + 1);
  }
  const seen = new Map<string, number>();
  return backends.map((b) => {
    const name = backendProduct(b);
    const n = (seen.get(name) ?? 0) + 1;
    seen.set(name, n);
    if ((counts.get(name) ?? 0) <= 1) return name;
    return n === 1 ? name : `${name} ${n}`;
  });
}

/** 协议页唯一的 provider 选择面(naslo-gn1de 用户指令:每个协议下可选
 * provider,具体实例不展示):
 * - 永远渲染选择器:选项文本 = provider 产品名(重名追加序号),value =
 *   内部 uid(只进 wire 与事件,永不上屏);
 * - 只有一个可选 provider 时禁用选择器,但产品名仍然可见,并给一句
 *   极小号提示「仅此一种后端」——不可选不等于不可见;
 * - 空列表 = 没有后端可命名,返回 null,不发明任何节点。
 * uid / 创建方式 / 身份状态不参与任何可见文本。 */
export function backendChoiceNode(
  plane: string,
  backends: ProtocolBackend[],
  selectedUid: string,
  onSelect: (uid: string) => void,
): HTMLElement | null {
  if (backends.length === 0) return null;
  const single = !needsBackendChoice(backends);
  const wrap = el("div", { class: "settings-backend-choice" });
  const note = single ? t("protocols.plane.singleBackend") : null;
  const select = el("select", {
    class: "settings-select protocol-provider-select",
    "data-testid": `${plane}-backend`,
    "data-single": String(single),
  });
  select.setAttribute("aria-label", t("protocols.plane.backendChoice"));
  if (single) {
    select.setAttribute("disabled", "");
    // 禁用控件收不到指针事件,title 仍留给读屏与键盘焦点前的光标;
    // 紧随其后的极小号提示是可见的同一句话。
    if (note !== null) select.setAttribute("title", note);
  }
  const labels = backendOptionLabels(backends);
  backends.forEach((b, i) => select.append(el("option", { value: b.uid }, labels[i] ?? backendProduct(b))));
  select.value = selectedUid === "" ? backends[0]!.uid : selectedUid;
  select.addEventListener("change", () => onSelect(select.value));
  wrap.append(select);
  if (note !== null) {
    wrap.append(el("span", {
      class: "protocol-provider-note",
      "data-testid": `${plane}-backend-note`,
      "data-i18n": "protocols.plane.singleBackend",
    }, note));
  }
  return wrap;
}
