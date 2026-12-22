/*
 * Official-integration EXISTING-instance connect section (naslo-l52m,
 * docs/integrated-apps/README.md §4.1 path a).
 *
 * §4.1 pins TWO product paths for the official integrations and this
 * section is the second one: (a) connect an instance the user already
 * runs — no Docker, no Manager, no re-initialization ("Core 可直接连接
 * 用户已安装的 Jellyfin/Immich,并验证实例身份、版本、普通用户映射及
 * API 契约"); (b) the Manager-orchestrated managed install (the cards
 * above, naslo-27se). Connecting never runs initialization writes on an
 * initialized or externally imported instance (§4.1 逐字).
 *
 * Shape (storageView 的纪律): one form per integration (baseUrl +
 * username + password) whose values live in this module's state, so a
 * list re-render restores what the operator typed instead of silently
 * dropping it; the derived notes and the typed refusal repaint in place
 * and are never rebuilt around a stale input.
 *
 * What is derived from the list vs. owned by the server:
 *   - the list is the apps ledger (Manager-side): an Active Official app
 *     with this integration's default name means a MANAGED install is
 *     registered, so the connect verb will be refused (exactly one
 *     instance per integration). That is a hint, not the fact — the
 *     server's typed refusal is authoritative and renders verbatim;
 *   - a connected EXTERNAL instance has no apps row at all, so the list
 *     cannot show it; the connected facts shown here come from this
 *     session's own 201 answer. After a reload the form is offered again
 *     and the server answers the already-registered refusal verbatim —
 *     honest, never a fabricated connected state.
 *
 * Credential discipline: the password rides the request body only. It is
 * cleared from view state as soon as the request settles, never logged,
 * never persisted, and never echoed — typed refusals render the server's
 * words verbatim (refuseOf/errorBox), and the server's envelopes carry
 * field names, never values.
 */
import { t } from "../../i18n.ts";
import type { AppListItem } from "../../api/apps.ts";
import {
  connectOfficialJellyfin,
  connectOfficialImmich,
  connectOfficialOnlyOffice,
  disconnectOfficialOnlyOffice,
  fetchOnlyOfficeStatus,
  type OfficialConnectInstance,
  type OfficeStatusResponse,
} from "../../api/officialConnect.ts";
import { el } from "../../ui/dom.ts";
import { errorBox, refuseOf, type Refusal } from "../../ui/refusal.ts";
import { notify } from "../../ui/notify.ts";
import { pageHeader } from "../../ui/pageHeader.ts";
import { closeOpenFormDialogs, openFormDialog } from "../../ui/formDialog.ts";

/** The two official integrations this section connects. */
export type ConnectKind = "jellyfin" | "immich";

/** One integration's connect form state (survives list re-renders). */
interface ConnectCardState {
  baseUrl: string;
  username: string;
  password: string;
  working: boolean;
  refusal: Refusal | null;
  /** This session's 201 answer (no apps row exists for an external
   * instance, so the list cannot derive it). */
  connected: OfficialConnectInstance | null;
}

function blankCard(): ConnectCardState {
  return { baseUrl: "", username: "", password: "", working: false, refusal: null, connected: null };
}

// One entry per integration; the settings app renders a single apps view,
// so a module-level record is the section's own state (the install cards
// above keep theirs in the view closure — this section is self-contained
// by design, naslo-l52m). `let` so the test reset can rebind fresh cards.
let cards: Record<ConnectKind, ConnectCardState> = {
  jellyfin: blankCard(),
  immich: blankCard(),
};

/** Renders the connect section for both integrations. `apps` is the apps
 * list state (the managed-install hint derives from it; the server owns
 * the registered-instance truth). */
export function renderOfficialConnectSection(apps: AppListItem[]): HTMLElement {
  const section = el("div", { class: "settings-subsection", "data-testid": "apps-official-connect" });
  section.append(pageHeader("apps.official.connect.title", { level: 4 }));
  section.append(el("p", {
    class: "settings-scope",
    "data-testid": "apps-official-connect-scope",
    "data-i18n": "apps.official.connect.scope",
  }, t("apps.official.connect.scope")));
  section.append(connectCard("jellyfin", apps));
  section.append(connectCard("immich", apps));
  section.append(officeCard());
  return section;
}

/** Clears the section's per-integration state (form values, refusal,
 * connected facts). The module state deliberately survives list
 * re-renders so an operator's typed values are never dropped; tests (and
 * any future view teardown) reset it explicitly — filesApp/preview.ts
 * resetPreviewCapabilitiesForTest 同款纪律。 */
export function resetOfficialConnectSectionForTest(): void {
  closeOpenFormDialogs();
  cards.jellyfin = blankCard();
  cards.immich = blankCard();
  officeState = blankOfficeCard();
}

function connectCard(kind: ConnectKind, apps: AppListItem[]): HTMLElement {
  const card = el("div", { class: "settings-connect-card",
    "data-testid": `apps-official-connect-${kind}-card` });
  // 独立 section(core-only 设置「集成」面):连接是该面上唯一的动作 →
  // 用主按钮形态;整合卡(apps 面)里它是次要动作(传 secondary)。
  card.append(
    el("h4", { class: "settings-connect-card-title",
      "data-i18n": `apps.official.${kind}.name` }, t(`apps.official.${kind}.name`)),
    connectCardBody(kind, apps),
  );
  return card;
}

/** connectCardBody 是连接卡的无标题体(naslo-<apps-merge> 整合卡复用):
 * 派生事实(连接成功注记/托管安装提示/未设置)+ 次要文字动作「连接已有
 * 实例」。表单与长说明都在弹窗里(成熟行式卡:一行事实、右侧操作)。 */
export function connectCardBody(
  kind: ConnectKind,
  apps: AppListItem[],
  opts: { secondary?: boolean } = {},
): HTMLElement {
  const state = cards[kind];
  const body = el("div", { class: "settings-connect-card-body" });

  // 在位更新(storageView 的纪律):派生注记就地改,不重建节点。
  const managedNote = el("p", {
    class: "settings-scan",
    "data-testid": `apps-official-connect-${kind}-managed`,
    "data-i18n": "apps.official.connect.managed",
  }, t("apps.official.connect.managed"));
  const connectedNote = el("p", {
    class: "settings-scan",
    "data-testid": `apps-official-connect-${kind}-connected`,
  });
  const paintDerived = (): void => {
    // 派生事实:同名 Active Official 在场 = 托管安装已登记(服务端的
    // exactly-one 策略所见;异族同名占用由服务端 typed 拒绝呈现)。
    const managed = apps.some((a) =>
      a.kind === "Official" && a.status === "Active" &&
      a.name === t(`apps.official.${kind}.defaultName`));
    managedNote.hidden = !managed;
    // 连接成功事实(本会话的 201 应答):逐字段呈现登记结果。
    if (state.connected === null) {
      connectedNote.hidden = true;
      connectedNote.replaceChildren();
      return;
    }
    connectedNote.hidden = false;
    connectedNote.textContent = t("apps.official.connect.connected")
      .replace("{baseUrl}", state.connected.baseUrl)
      .replace("{backendVersion}", state.connected.backendVersion)
      .replace("{supportedContract}", state.connected.supportedContract);
  };
  paintDerived();

  const opener = el("button", { type: "button",
    class: opts.secondary === true ? "settings-action settings-action-secondary"
      : "settings-action",
    "data-testid": `apps-official-connect-${kind}-open`,
    "data-i18n": "apps.official.connect.open" },
  t("apps.official.connect.open"));
  opener.addEventListener("click", () => {
    // 每次开窗新建输入件,值来自 state(操作者已敲的字不丢;口令在
    // settle 后已从 state 清除,重开即空——口令即弃的可见半边)。
    const baseUrlInput = el("input", {
      type: "text",
      "data-testid": `apps-official-connect-${kind}-baseUrl`,
      "aria-label": t(`apps.official.connect.${kind}.baseUrl`),
      value: state.baseUrl,
      autocomplete: "off",
      spellcheck: "false",
    });
    baseUrlInput.addEventListener("input", () => {
      state.baseUrl = baseUrlInput.value;
    });
    const usernameInput = el("input", {
      type: "text",
      "data-testid": `apps-official-connect-${kind}-username`,
      "aria-label": t(`apps.official.connect.${kind}.username`),
      value: state.username,
      autocomplete: "off",
      spellcheck: "false",
    });
    usernameInput.addEventListener("input", () => {
      state.username = usernameInput.value;
    });
    // type=password:口令只进请求体;提交后即从视图状态清除。
    const passwordInput = el("input", {
      type: "password",
      "data-testid": `apps-official-connect-${kind}-password`,
      "aria-label": t(`apps.official.connect.${kind}.password`),
      value: state.password,
      autocomplete: "new-password",
    });
    passwordInput.addEventListener("input", () => {
      state.password = passwordInput.value;
    });
    void openFormDialog({
      titleKey: `apps.official.connect.${kind}.submit`,
      noteKey: "apps.official.connect.scope",
      fields: [
        { labelKey: `apps.official.connect.${kind}.baseUrl`, input: baseUrlInput,
          testid: `apps-official-connect-${kind}-baseUrl` },
        { labelKey: `apps.official.connect.${kind}.username`, input: usernameInput,
          testid: `apps-official-connect-${kind}-username` },
        { labelKey: `apps.official.connect.${kind}.password`, input: passwordInput,
          testid: `apps-official-connect-${kind}-password` },
      ],
      submitTestid: `apps-official-connect-${kind}-submit`,
      submitKey: `apps.official.connect.${kind}.submit`,
      pendingKey: `apps.official.connect.${kind}.submitting`,
      // 输入值在提交时读取(控件此刻的事实,不是事件快照);形状门归
      // 服务端(必填三字段,域词汇逐字)。拒绝原词上抛 → 弹窗内逐字
      // 呈现、保持可改可重试;成功 → 口令即弃 + 行内注记就地刷新,
      // 弹窗收口。
      onSubmit: async () => {
        if (state.working) return;
        state.working = true;
        try {
          const res = kind === "jellyfin"
            ? await connectOfficialJellyfin({ baseUrl: baseUrlInput.value, username: usernameInput.value, password: passwordInput.value })
            : await connectOfficialImmich({ baseUrl: baseUrlInput.value, username: usernameInput.value, password: passwordInput.value });
          state.connected = res.instance;
          state.password = "";
          state.working = false;
          paintDerived();
          notify(t("apps.official.connect.done").replace("{baseUrl}", res.instance.baseUrl));
        } catch (e) {
          // Transport failures fold the same way (refuseOf: INTERNAL +
          // String(e)) — never a silent swallow; the dialog renders the
          // caller's refusal verbatim and stays open.
          state.working = false;
          state.password = "";
          throw refuseOf(e);
        }
      },
    });
  });

  body.append(connectedNote, managedNote, opener);
  return body;
}

/* --- ONLYOFFICE Document Server card (naslo-wsgw7) ----------------------- */

/** One office card's state (same in-place-update discipline as the
 * jellyfin/immich cards; the secret clears on settle like a password). */
interface OfficeCardState {
  baseUrl: string;
  jwtSecret: string;
  callbackBaseUrl: string;
  working: boolean;
  disconnecting: boolean;
  refusal: Refusal | null;
  /** This render cycle's status answer (the connected facts come from
   * the server's status face — the row survives reloads, unlike the
   * connect 201 above). */
  status: OfficeStatusResponse | null;
  statusRefusal: Refusal | null;
}

function blankOfficeCard(): OfficeCardState {
  return {
    baseUrl: "", jwtSecret: "", callbackBaseUrl: "",
    working: false, disconnecting: false,
    refusal: null, status: null, statusRefusal: null,
  };
}

let officeState: OfficeCardState = blankOfficeCard();

/** Renders the ONLYOFFICE card: status line (server truth) + connect
 * form (baseUrl + shared JWT secret + optional DS→Naslo base) +
 * disconnect when connected. No managed-install hint — the DS deploys
 * independently; Naslo never installs it. */
export function officeCard(): HTMLElement {
  const state = officeState;
  // 同 jellyfin/immich 卡(2026-11-11 用户裁决):连接表单开在弹窗里;
  // 行内只留 scope、status 事实行(server truth,写后必观察)与开窗/
  // 断开按钮。状态读失败仍行内逐字呈现(未动作的拒绝,既有形态)。
  const card = el("div", { class: "settings-connect-card",
    "data-testid": "apps-official-connect-onlyoffice-card" });

  // 长说明归弹窗(noteKey);行内只留状态事实一行(行式卡形态)。
  const scope = el("p", {
    class: "settings-scope",
    "data-testid": "apps-official-connect-onlyoffice-scope",
    "data-i18n": "apps.official.connect.onlyoffice.scope",
  }, t("apps.official.connect.onlyoffice.scope"));
  scope.hidden = true;

  const statusNote = el("p", {
    class: "settings-scan",
    "data-testid": "apps-official-connect-onlyoffice-status",
  });
  const statusRefusalSlot = el("div", { "data-testid": "apps-official-connect-onlyoffice-status-refusal-slot" });

  const paintStatus = (): void => {
    if (state.statusRefusal !== null) {
      statusNote.hidden = true;
      statusRefusalSlot.replaceChildren(
        errorBox("apps-official-connect-onlyoffice-status-error", state.statusRefusal));
      return;
    }
    statusRefusalSlot.replaceChildren();
    if (state.status === null) {
      statusNote.hidden = true;
      return;
    }
    statusNote.hidden = false;
    if (!state.status.connected || state.status.instance === undefined) {
      statusNote.textContent = t("apps.official.connect.onlyoffice.notConnected");
      return;
    }
    statusNote.textContent = t("apps.official.connect.onlyoffice.connected")
      .replace("{baseUrl}", state.status.instance.baseUrl)
      .replace("{backendVersion}", state.status.instance.backendVersion)
      .replace("{supportedContract}", state.status.instance.supportedContract);
  };
  const disconnectBtn = el("button", {
    type: "button",
    class: "settings-action",
    "data-testid": "apps-official-connect-onlyoffice-disconnect",
    "data-i18n": "apps.official.connect.onlyoffice.disconnect",
  }, t("apps.official.connect.onlyoffice.disconnect"));
  disconnectBtn.hidden = state.status?.connected !== true;
  const paintWorking = (): void => {
    disconnectBtn.disabled = state.disconnecting;
    disconnectBtn.hidden = state.status?.connected !== true;
  };
  disconnectBtn.addEventListener("click", () => void runOfficeDisconnect(state, () => {
    paintStatus();
    paintWorking();
  }));

  const opener = el("button", { type: "button", class: "settings-action settings-action-primary",
    "data-testid": "apps-official-connect-onlyoffice-open",
    "data-i18n": "apps.official.connect.onlyoffice.submit" },
  t("apps.official.connect.onlyoffice.submit"));
  opener.addEventListener("click", () => {
    // 值来自 state(重开保留已敲内容;secret 在 settle 后已清——口令即弃)。
    const baseUrlInput = el("input", {
      type: "text",
      "data-testid": "apps-official-connect-onlyoffice-baseUrl",
      "aria-label": t("apps.official.connect.onlyoffice.baseUrl"),
      value: state.baseUrl,
      autocomplete: "off",
      spellcheck: "false",
    });
    baseUrlInput.addEventListener("input", () => {
      state.baseUrl = baseUrlInput.value;
    });
    const secretInput = el("input", {
      type: "password",
      "data-testid": "apps-official-connect-onlyoffice-jwtSecret",
      "aria-label": t("apps.official.connect.onlyoffice.jwtSecret"),
      value: state.jwtSecret,
      autocomplete: "new-password",
    });
    secretInput.addEventListener("input", () => {
      state.jwtSecret = secretInput.value;
    });
    const callbackInput = el("input", {
      type: "text",
      "data-testid": "apps-official-connect-onlyoffice-callbackBaseUrl",
      "aria-label": t("apps.official.connect.onlyoffice.callbackBaseUrl"),
      value: state.callbackBaseUrl,
      autocomplete: "off",
      spellcheck: "false",
    });
    callbackInput.addEventListener("input", () => {
      state.callbackBaseUrl = callbackInput.value;
    });
    void openFormDialog({
      titleKey: "apps.official.connect.onlyoffice.title",
      noteKey: "apps.official.connect.onlyoffice.scope",
      fields: [
        { labelKey: "apps.official.connect.onlyoffice.baseUrl", input: baseUrlInput,
          testid: "apps-official-connect-onlyoffice-baseUrl" },
        { labelKey: "apps.official.connect.onlyoffice.jwtSecret", input: secretInput,
          testid: "apps-official-connect-onlyoffice-jwtSecret" },
        { labelKey: "apps.official.connect.onlyoffice.callbackBaseUrl", input: callbackInput,
          testid: "apps-official-connect-onlyoffice-callbackBaseUrl" },
      ],
      submitTestid: "apps-official-connect-onlyoffice-submit",
      submitKey: "apps.official.connect.onlyoffice.submit",
      pendingKey: "apps.official.connect.onlyoffice.submitting",
      // 输入值在提交时读取;形状门归服务端。拒绝原词上抛 → 弹窗内逐字
      // 呈现;成功 → secret 清除 + status 面读回(server truth)→ 关窗,
      // 行内状态行就地刷新。
      onSubmit: async () => {
        if (state.working) return;
        state.working = true;
        try {
          await connectOfficialOnlyOffice({
            baseUrl: baseUrlInput.value,
            jwtSecret: secretInput.value,
            ...(callbackInput.value.trim() !== "" ? { callbackBaseUrl: callbackInput.value.trim() } : {}),
          });
          state.jwtSecret = "";
          state.working = false;
          try {
            state.status = await fetchOnlyOfficeStatus();
            state.statusRefusal = null;
          } catch (e) {
            state.status = null;
            state.statusRefusal = refuseOf(e);
          }
          paintStatus();
          paintWorking();
          notify(t("apps.official.connect.done").replace("{baseUrl}", baseUrlInput.value));
        } catch (e) {
          state.working = false;
          state.jwtSecret = "";
          throw refuseOf(e);
        }
      },
    });
  });

  const main = el("div", { class: "settings-connect-card-main" });
  main.append(
    el("h4", { class: "settings-connect-card-title",
      "data-i18n": "apps.official.connect.onlyoffice.title" },
    t("apps.official.connect.onlyoffice.title")),
    scope,
    statusNote,
    statusRefusalSlot,
  );
  const actions = el("div", { class: "settings-connect-card-actions" });
  actions.append(opener, disconnectBtn);
  card.append(main, actions);
  paintStatus();
  paintWorking();
  void refreshOfficeStatus(state, () => {
    paintStatus();
    paintWorking();
  });
  return card;
}

async function refreshOfficeStatus(state: OfficeCardState, repaint: () => void): Promise<void> {
  try {
    state.status = await fetchOnlyOfficeStatus();
    state.statusRefusal = null;
  } catch (e) {
    state.status = null;
    state.statusRefusal = refuseOf(e);
  }
  repaint();
}


async function runOfficeDisconnect(state: OfficeCardState, repaint: () => void): Promise<void> {
  if (state.disconnecting) return;
  state.disconnecting = true;
  state.refusal = null;
  repaint();
  try {
    await disconnectOfficialOnlyOffice();
    // 写后必观察:摘除事实同样以 status 面读回为准。
    try {
      state.status = await fetchOnlyOfficeStatus();
      state.statusRefusal = null;
    } catch (e) {
      state.status = null;
      state.statusRefusal = refuseOf(e);
    }
  } catch (e) {
    state.refusal = refuseOf(e);
  }
  state.disconnecting = false;
  repaint();
}
