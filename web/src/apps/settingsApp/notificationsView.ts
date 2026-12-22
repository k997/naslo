/*
 * Notification settings admin view (naslo-53j.6, qna/03 §B5) over the
 * EXISTING rules face — internal/api/rules.go via api/notificationRules.ts
 * (that Go file is the wire contract; this file only renders).
 *
 * Scope (票面「渠道/规则」; naslo-jaq wires the channel-registry gap):
 *   - Channels: GET /api/v1/notification-channels (api/
 *     notificationChannels.ts over internal/api/notify_channels.go) —
 *     the Notifier registry's registration NAMES, read back verbatim.
 *     Credentials never cross that face; the name doubles as the
 *     transport type word in the current assembly (smtp/webhook/push, a
 *     closed set) and the client invents no separate "type" field. An
 *     empty registry arrives as [] and renders as its own honest note
 *     (in-site records are the fact source regardless). The rules' own
 *     channel strings stay visible per rule row below.
 *   - Rules: the full CRUD the face offers — list (registration order),
 *     register (POST; uid/timestamps are server-minted), revoke (DELETE;
 *     already-delivered records are NOT rolled back — the confirm says
 *     so). Vocabulary validation is the domain's single point
 *     (ValidateRule): the client sends what the form holds and renders
 *     typed refusals verbatim (SCHEMA_INVALID included), never
 *     pre-validates with a copied vocabulary, never blind-retries.
 *
 * NOT on this page: the delivery-records read face (GET
 * /api/v1/notifications, internal/api/notify.go) — that is the
 * notification center's reading matter, a separate page concern; no
 * invented scope here.
 *
 * Lifecycle: the shell re-renders this view on locale switches; the
 * list/create/delete loops carry seq guards and in-flight answers are
 * dropped, never applied to a stale view.
 */
import { t, type CatalogKey } from "../../i18n.ts";
import {
  listNotificationRules,
  addNotificationRule,
  removeNotificationRule,
  type NotificationRule,
} from "../../api/notificationRules.ts";
import { listNotificationChannels } from "../../api/notificationChannels.ts";
import { notify } from "../../ui/notify.ts";
import { confirmDialog } from "../../ui/confirm.ts";
import { el } from "../../ui/dom.ts";
import {
  createPrincipalPicker,
  loadPrincipalDirectory,
  type PrincipalDirectory,
} from "../../ui/principalPicker.ts";
import { errorBox, refuseOf, type Refusal } from "../../ui/refusal.ts";
import { pageHeader } from "../../ui/pageHeader.ts";
import { skeleton } from "../../ui/skeleton.ts";

/** One selector's presentation: the wire values verbatim, axes joined
 * (severity set · kind set · subject prefix); the domain guarantees at
 * least one non-empty axis. */
export function selectorText(rule: NotificationRule): string {
  const bits: string[] = [];
  if (rule.selector.severities !== undefined && rule.selector.severities.length > 0) {
    bits.push(rule.selector.severities.join(", "));
  }
  if (rule.selector.kinds !== undefined && rule.selector.kinds.length > 0) {
    bits.push(rule.selector.kinds.join(", "));
  }
  if (rule.selector.subjectPrefix !== undefined && rule.selector.subjectPrefix !== "") {
    bits.push(rule.selector.subjectPrefix);
  }
  return bits.join(" · ");
}

/** The closed selector vocabularies (api/notificationRules.ts over
 * internal/api/rules.go ValidateRule — severity ∈ INFO/WARNING/ERROR/
 * CRITICAL, kind ∈ ALERT/RECOVERY; the client never invents a word).
 * naslo-9o28c: the create form offers them as checkbox groups, so the
 * form can only SPEAK the vocabulary the server validates instead of
 * hoping a hand-typed string lands. */
const SEVERITY_WORDS: readonly string[] = ["INFO", "WARNING", "ERROR", "CRITICAL"];
const KIND_WORDS: readonly string[] = ["ALERT", "RECOVERY"];

/** Renders the notification settings view into `root` (called fresh on
 * every tab switch and locale change; the caller owns the node). */
export function renderNotificationsView(root: HTMLElement): void {
  let rules: NotificationRule[] = [];
  let listError: Refusal | null = null;
  let channels: string[] | null = null;
  let channelsError: Refusal | null = null;
  let channelsSeq = 0;
  let loading = false;
  let creating = false;
  let createError: Refusal | null = null;
  let deletingUid: string | null = null;
  let deleteError: Refusal | null = null;
  let seq = 0;
  // naslo-0jxys uid internalization: recipients are PICKED by name (the
  // principal picker — ONE instance per view mount, its node re-attaches
  // across re-renders; a protocol backend is not a message reader, so only
  // users and groups list here). One rule per picked recipient is
  // registered on submit — the wire's rule carries exactly one recipient.
  // The directory resolves the rules table's recipient column by name
  // (best-effort display; unresolved recipients render verbatim).
  let recipientSelection: string[] = [];
  let pickerFetchInFlight = false;
  const recipientPicker = createPrincipalPicker({
    prefix: "notifications-recipient",
    includeProtocol: false,
  });
  recipientPicker.onChange(() => {
    recipientSelection = recipientPicker.getSelected().map((p) => p.subject);
  });
  let directory: PrincipalDirectory | null = null;

  function recipientDisplay(recipient: string): string {
    return directory?.displayName(recipient) ?? recipient;
  }

  function render(): void {
    root.replaceChildren();
    renderChannels();
    renderRules();
    renderCreateForm();
  }

  /* --- channels (the registry's names, read back verbatim) ----------------- */
  function renderChannels(): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "notifications-channels" });
    section.append(el("h4", { "data-i18n": "notifications.channels.title" }, t("notifications.channels.title")));
    if (channelsError !== null) {
      section.append(errorBox("notifications-channels-error", channelsError));
      root.append(section);
      return;
    }
    if (channels === null) {
      section.append(skeleton("notifications-channels-loading", { rows: 2 }));
      root.append(section);
      return;
    }
    if (channels.length === 0) {
      // Empty registry = the honest "delivery falls back to in-site
      // records" fact — not an error, not a fabricated channel.
      section.append(
        el("p", { class: "settings-empty", "data-testid": "notifications-channels-empty" },
          t("notifications.channels.empty")),
      );
      root.append(section);
      return;
    }
    const list = el("ul", { class: "settings-scanerrs", "data-testid": "notifications-channels-list" });
    for (const channel of channels) {
      list.append(el("li", { class: "settings-mono", "data-testid": "notifications-channel-row" }, channel));
    }
    section.append(list);
    root.append(section);
  }

  /* --- rules table ---------------------------------------------------------- */
  function renderRules(): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "notifications-rules" });
    const reload = el("button", { type: "button", class: "settings-action",
      "data-testid": "notifications-rules-reload", "data-i18n": "notifications.rules.reload" },
    t("notifications.rules.reload"));
    reload.addEventListener("click", () => void loadRules());
    section.append(pageHeader("notifications.rules.title", { level: 4, actions: [reload] }));

    if (deleteError !== null) section.append(errorBox("notifications-rule-delete-error", deleteError));
    if (listError !== null) section.append(errorBox("notifications-rules-error", listError));

    const table = el("table", { class: "settings-table", "data-testid": "notifications-rules-list" });
    const thead = el("thead");
    const headRow = el("tr");
    for (const key of [
      "notifications.rules.col.name",
      "notifications.rules.col.recipient",
      "notifications.rules.col.channel",
      "notifications.rules.col.selector",
      "notifications.rules.col.created",
    ] as CatalogKey[]) {
      headRow.append(el("th", { "data-i18n": key }, t(key)));
    }
    headRow.append(el("th", { "data-i18n": "notifications.rules.delete" }, t("notifications.rules.delete")));
    thead.append(headRow);
    table.append(thead);
    const tbody = el("tbody");
    for (const rule of rules) {
      tbody.append(ruleRow(rule));
    }
    table.append(tbody);
    section.append(table);

    if (rules.length === 0 && listError === null && !loading) {
      section.append(
        el("p", { class: "settings-empty", "data-testid": "notifications-rules-empty" }, t("notifications.rules.empty")),
      );
    }
    root.append(section);
  }

  function ruleRow(rule: NotificationRule): HTMLElement {
    const row = el("tr", { class: "settings-row", "data-testid": "notifications-rule-row", "data-rule-uid": rule.uid });
    row.append(
      el("td", { class: "settings-mono", "data-testid": "notifications-rule-name" }, rule.name),
      // The recipient by name (naslo-0jxys uid internalization); the raw
      // wire value stays visible when the directory cannot resolve it
      // (never a guessed name).
      el("td", { class: "settings-mono" }, recipientDisplay(rule.recipient)),
      el("td", { class: "settings-mono", "data-testid": "notifications-rule-channel" }, rule.channel),
      el("td", { class: "settings-mono", "data-testid": "notifications-rule-selector" }, selectorText(rule)),
      el("td", { class: "settings-mono" }, rule.createdAt),
    );
    const deleting = deletingUid === rule.uid;
    const del = el("button", { type: "button", class: "settings-action settings-action-danger",
      "data-testid": "notifications-rule-delete" },
    deleting ? t("notifications.rules.deleting") : t("notifications.rules.delete"));
    del.disabled = deletingUid !== null;
    del.addEventListener("click", () => void removeRule(rule));
    const actionCell = el("td", {});
    actionCell.append(del);
    row.append(actionCell);
    return row;
  }

  /* --- register form (server validates; refusals verbatim) ------------------ */
  /** One checkbox group over a closed wire vocabulary (naslo-9o28c): the
   * words render verbatim — they ARE the selector's product data. */
  function checkGroup(labelKey: CatalogKey, testid: string, words: readonly string[]): HTMLElement {
    const wrap = el("div", { class: "settings-field", role: "group", "aria-label": t(labelKey) });
    wrap.append(el("span", { class: "settings-fieldlabel", "data-i18n": labelKey }, t(labelKey)));
    const box = el("div", { class: "settings-checkrow", "data-testid": testid });
    for (const word of words) {
      const label = el("label", { class: "settings-check" }, word);
      label.prepend(el("input", {
        type: "checkbox",
        value: word,
        "data-testid": `${testid}-${word}`,
      }));
      box.append(label);
    }
    wrap.append(box);
    return wrap;
  }

  function checkedWords(testid: string): string[] {
    return [...root.querySelectorAll<HTMLInputElement>(`[data-testid="${testid}"] input:checked`)]
      .map((box) => box.value);
  }

  function renderCreateForm(): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "notifications-create" });
    section.append(el("h4", { "data-i18n": "notifications.create.title" }, t("notifications.create.title")));
    const form = el("div", { class: "settings-form", "data-testid": "notifications-create-form" });

    const name = el("input", { class: "settings-input", "data-testid": "notifications-create-name",
      autocomplete: "off", placeholder: t("notifications.create.name.placeholder") }) as HTMLInputElement;
    // naslo-9o28c: the channel is PICKED from the registry this tab
    // already read — a hand-typed connection reference was a refusal
    // generator. When the registry has not answered (empty/error), the
    // honest fallback stays the free-text field; the server remains the
    // vocabulary's single owner either way.
    const channelRegistry = channels !== null && channels.length > 0;
    const channel = (channelRegistry
      ? el("select", { class: "settings-input", "data-testid": "notifications-create-channel" })
      : el("input", { class: "settings-input", "data-testid": "notifications-create-channel",
        autocomplete: "off", placeholder: t("notifications.create.channel.placeholder") })) as
        HTMLSelectElement | HTMLInputElement;
    if (channel instanceof HTMLSelectElement) {
      for (const option of channels!) channel.append(el("option", { value: option }, option));
    }
    const subjectPrefix = el("input", { class: "settings-input", "data-testid": "notifications-create-subject-prefix",
      autocomplete: "off", placeholder: t("notifications.create.subjectPrefix.placeholder") }) as HTMLInputElement;

    // Recipients are PICKED by name (naslo-0jxys): one checked principal =
    // one registered rule (the wire's rule carries exactly one recipient).
    recipientPicker.rerender();
    recipientPicker.setSelected(recipientSelection);
    const recipientLabel = el("span", { class: "settings-fieldlabel",
      "data-i18n": "notifications.create.recipient" }, t("notifications.create.recipient"));

    const submit = el("button", { type: "button", class: "settings-action settings-action-primary",
      "data-testid": "notifications-create-submit" },
    creating ? t("notifications.create.submitting") : t("notifications.create.submit"));
    submit.disabled = creating;
    submit.addEventListener("click", () => {
      const severities = checkedWords("notifications-create-severities");
      const kinds = checkedWords("notifications-create-kinds");
      void createRule({
        name: name.value.trim(),
        channel: channel.value.trim(),
        selector: {
          ...(severities.length > 0 ? { severities } : {}),
          ...(kinds.length > 0 ? { kinds } : {}),
          ...(subjectPrefix.value.trim() !== "" ? { subjectPrefix: subjectPrefix.value.trim() } : {}),
        },
      });
    });

    form.append(
      labeled("notifications.create.name", name),
      recipientLabel,
      recipientPicker.node,
      labeled("notifications.create.channel", channel),
      checkGroup("notifications.create.severities", "notifications-create-severities", SEVERITY_WORDS),
      checkGroup("notifications.create.kinds", "notifications-create-kinds", KIND_WORDS),
      labeled("notifications.create.subjectPrefix", subjectPrefix),
      submit,
    );
    section.append(form);
    if (createError !== null) section.append(errorBox("notifications-create-error", createError));
    root.append(section);
  }

  function labeled(labelKey: CatalogKey, control: HTMLInputElement | HTMLSelectElement): HTMLElement {
    const wrap = el("label", { class: "settings-field" });
    wrap.append(
      el("span", { class: "settings-fieldlabel", "data-i18n": labelKey }, t(labelKey)),
      control,
    );
    return wrap;
  }

  /* --- write loops ---------------------------------------------------------- */
  async function loadChannels(): Promise<void> {
    const mine = ++channelsSeq;
    try {
      const res = await listNotificationChannels();
      if (mine !== channelsSeq) return;
      channels = res.channels;
      channelsError = null;
    } catch (e) {
      if (mine !== channelsSeq) return;
      channelsError = refuseOf(e);
    } finally {
      if (mine === channelsSeq) render();
    }
  }

  async function loadRules(): Promise<void> {
    const mine = ++seq;
    loading = true;
    try {
      const res = await listNotificationRules();
      if (mine !== seq) return;
      rules = res.rules;
      listError = null;
    } catch (e) {
      if (mine !== seq) return;
      listError = refuseOf(e);
    } finally {
      if (mine === seq) {
        loading = false;
        render();
      }
    }
  }

  /** Registers ONE rule per picked recipient (sequential ordinary writes;
   * the first refusal stops the loop — the rules that landed stay and the
   * list re-read shows exactly what the server holds). */
  async function createRule(spec: Omit<Parameters<typeof addNotificationRule>[0], "recipient">): Promise<void> {
    if (creating) return;
    const recipients = [...recipientSelection];
    if (recipients.length === 0) return;
    creating = true;
    createError = null;
    render();
    let refused: Refusal | null = null;
    for (const recipient of recipients) {
      try {
        await addNotificationRule({ ...spec, recipient });
      } catch (e) {
        // Typed refusal verbatim (SCHEMA_INVALID from ValidateRule is the
        // expected shape); exactly one submit per recipient — no blind retry.
        refused = refuseOf(e);
        break;
      }
    }
    creating = false;
    if (refused === null) notify(t("notifications.create.saved"));
    else createError = refused;
    await loadRules();
  }

  async function removeRule(rule: NotificationRule): Promise<void> {
    if (deletingUid !== null) return;
    const ok = await confirmDialog({
      tier: "normal",
      titleKey: "confirm.normal.title",
      message: t("notifications.rules.delete.confirm"),
    });
    if (!ok) return;
    deletingUid = rule.uid;
    deleteError = null;
    render();
    try {
      await removeNotificationRule(rule.uid);
      deletingUid = null;
      notify(t("notifications.rules.deleted"));
    } catch (e) {
      deletingUid = null;
      deleteError = refuseOf(e);
    }
    await loadRules();
  }

  render();
  void loadChannels();
  void loadRules();
  // The directory behind the rules table's recipient names: one fetch per
  // mount; the table re-renders with names when it arrives (a refusal
  // degrades honestly to the raw wire recipients — display only).
  void loadPrincipalDirectory().then((dir) => {
    directory = dir;
    render();
  }).catch(() => {});
  // The recipient picker's rows: one fetch per mount, in place (a refusal
  // renders INSIDE the picker — an honest error, never an empty list
  // dressed up as fact; auto-retries only on user-triggered re-renders).
  if (!recipientPicker.isLoaded() && !pickerFetchInFlight) {
    pickerFetchInFlight = true;
    recipientPicker.load().then(() => {
      pickerFetchInFlight = false;
    }).catch((e: unknown) => {
      pickerFetchInFlight = false;
      recipientPicker.node.append(errorBox("notifications-recipient-picker-error", refuseOf(e)));
    });
  }
}
