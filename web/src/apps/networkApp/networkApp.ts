/*
 * Network management surface (naslo-5i6j; qna/06 Q41, qna/03 A1/A2,
 * architecture §10/§11.1). One view is mounted by both the Network App
 * and Settings. Basic mode is an observation face. Advanced controls are
 * limited to configuration families for which the current observation
 * supplies enough evidence; every write still goes through the server's
 * preview/apply/confirm gates.
 */
import "../../styles/network.css";
// The standalone Network window reuses Settings primitives
// (.settings-action/.settings-table/...); without this import those rules
// only load inside the Settings shell and the window renders bare UA
// controls (naslo-l0be).
import "../../styles/settings.css";
import { t, languageStore, type CatalogKey } from "../../i18n.ts";
import type { WindowRecord } from "../../wm/types.ts";
import { windowManager } from "../../wm/windowManager.ts";
import {
  applyNetworkChanges,
  confirmNetworkChange,
  getPendingNetworkChange,
  observeNetwork,
  previewNetworkChanges,
  type NetworkIntent,
  type NetworkIntentKind,
  type NetworkLink,
  type NetworkObservation,
  type NetworkPendingRollback,
  type NetworkPreview,
} from "../../api/network.ts";
import { errorBox, refuseOf, type Refusal } from "../../ui/refusal.ts";
import { confirmDialog } from "../../ui/confirm.ts";
import { pageHeader } from "../../ui/pageHeader.ts";
import { el } from "../../ui/dom.ts";

interface NetworkViewState {
  observation: NetworkObservation | null;
  observationError: Refusal | null;
  pending: NetworkPendingRollback | null;
  pendingRead: boolean;
  pendingError: Refusal | null;
  drafts: NetworkIntent[];
  preview: NetworkPreview | null;
  previewError: Refusal | null;
  applyError: Refusal | null;
  applyResult: { planDigest: string; appliedAt: string; rollback?: {
    deadline: string; delaySeconds: number; timerUnit: string; scriptPath: string; partialNote?: string;
  } } | null;
  confirmError: Refusal | null;
  confirmOutcome: string | null;
  loading: boolean;
  busy: "preview" | "apply" | "confirm" | null;
  advanced: boolean;
  action: NetworkIntentKind | null;
  sequence: number;
}

const KNOWN_ACTIONS: readonly NetworkIntentKind[] = [
  "static-address", "address-remove", "dhcp-enable", "dhcp-disable",
  "static-route", "route-remove", "mtu-set", "bond-create", "vlan-create",
  "bridge-create", "link-remove", "link-master", "link-unmaster", "bond-primary",
];
const ACTION_COPY_KEYS: Partial<Record<NetworkIntentKind, CatalogKey>> = {
  "static-address": "network.action.static-address",
  "address-remove": "network.action.address-remove",
  "dhcp-enable": "network.action.dhcp-enable",
  "dhcp-disable": "network.action.dhcp-disable",
  "static-route": "network.action.static-route",
  "route-remove": "network.action.route-remove",
  "mtu-set": "network.action.mtu-set",
  "bond-create": "network.action.bond-create",
  "vlan-create": "network.action.vlan-create",
  "bridge-create": "network.action.bridge-create",
  "link-remove": "network.action.link-remove",
  "link-master": "network.action.link-master",
  "link-unmaster": "network.action.link-unmaster",
  "bond-primary": "network.action.bond-primary",
};

function usableLinks(observation: NetworkObservation): NetworkLink[] {
  return observation.links;
}

/** Catalog text with {placeholder} substitution (usersView pattern). */
function catalogText(key: CatalogKey, values: Record<string, string>): string {
  let message = t(key);
  for (const [name, value] of Object.entries(values)) {
    message = message.replaceAll(`{${name}}`, value);
  }
  return message;
}

/** One state word's honest tone (naslo-9o28c): up/live words read as
 * success, down/partial/pending words as warning — the word itself stays
 * verbatim and color is presentation only (the tokens stay the only
 * color source). Anything unmapped keeps the neutral face. */
function stateTone(word: string): "success" | "warning" | null {
  switch (word.toUpperCase()) {
    case "UP":
    case "FULL":
    case "COMPLETE":
    case "ROUTABLE":
    case "CONFIRMED":
      return "success";
    case "DOWN":
    case "UNKNOWN":
    case "PARTIAL":
    case "SCHEDULED":
    case "SKIPPED-DRIFT":
    case "ROLLED-BACK":
      return "warning";
    default:
      return null;
  }
}

function applyStateTone(node: HTMLElement, word: string): void {
  node.classList.add("network-state");
  const tone = stateTone(word);
  if (tone !== null) node.setAttribute("data-tone", tone);
}

/** One draft's human phrase (naslo-9o28c): the action word + the mapped
 * object fields composed plainly; a field with no safe mapping keeps its
 * raw word. The exact JSON payload stays one click away in the row's
 * fold. */
export function intentSummary(intent: NetworkIntent): string {
  const actionKey = ACTION_COPY_KEYS[intent.kind];
  const action = actionKey === undefined ? intent.kind : t(actionKey);
  const parts: string[] = [];
  // bond/bridge/vlan creation name the NEW interface in `link` — the
  // object word is the device itself, not an interface the change rides
  // on; every other link-bearing action operates ON an interface.
  const isCreate = intent.kind === "bond-create" || intent.kind === "bridge-create" || intent.kind === "vlan-create";
  const iface = intent.link ?? intent.dev ?? "";
  if (iface !== "") parts.push(isCreate ? iface : catalogText("network.draft.onLink", { link: iface }));
  for (const value of [intent.addr, intent.dst]) {
    if (value !== undefined && value !== "") parts.push(value);
  }
  for (const [word, value] of [
    ["via", intent.via],
    ["parent", intent.parent],
    ["mtu", intent.mtu],
    ["vlan", intent.vlanId],
    ["metric", intent.metric],
  ] as const) {
    if (value !== undefined && value !== "") parts.push(`${word} ${value}`);
  }
  return parts.length === 0 ? action : `${action} — ${parts.join(" · ")}`;
}

/**
 * The API projects the domain's optional-source evidence bits verbatim.
 * Keep ordinary controls read-only and expose edit families only when the
 * corresponding observation is complete and the relevant optional source
 * answered. The preview remains the final backend safety adjudication.
 */
export function supportedNetworkActions(observation: NetworkObservation): NetworkIntentKind[] {
  if (observation.coverage !== "FULL") return [];
  const links = usableLinks(observation);
  const actions: NetworkIntentKind[] = [];
  if (links.length > 0) actions.push("static-address", "address-remove", "mtu-set", "static-route");
  if (observation.routes.length > 0) actions.push("route-remove");
  if (links.length > 0 && observation.haveNetworkd) {
    actions.push("dhcp-enable", "dhcp-disable");
  }
  if (links.length > 0 && observation.haveLinkDetail) {
    actions.push("bond-create", "vlan-create", "bridge-create", "link-remove", "link-master", "link-unmaster", "bond-primary");
  }
  return KNOWN_ACTIONS.filter((action) => actions.includes(action));
}

function shortText(value: string | number | boolean | undefined | null): string {
  if (value === undefined || value === null) return "";
  return String(value);
}

function asInput(root: HTMLElement, name: string): HTMLInputElement | null {
  return root.querySelector<HTMLInputElement>(`[data-network-field="${name}"]`);
}

function asSelect(root: HTMLElement, name: string): HTMLSelectElement | null {
  return root.querySelector<HTMLSelectElement>(`[data-network-field="${name}"]`);
}

function value(root: HTMLElement, name: string): string {
  return asInput(root, name)?.value ?? asSelect(root, name)?.value ?? "";
}

function selectField(name: string, labelKey: CatalogKey, options: string[], selected = ""): HTMLElement {
  const label = el("label", { class: "network-label" });
  label.append(el("span", { "data-i18n": labelKey }, t(labelKey)));
  const select = el("select", { "data-network-field": name, "data-testid": `network-field-${name}` });
  for (const option of options) {
    const node = el("option", { value: option }, option);
    node.selected = option === selected;
    select.append(node);
  }
  label.append(select);
  return label;
}

function inputField(name: string, labelKey: CatalogKey, type = "text", required = false): HTMLElement {
  const label = el("label", { class: "network-label" });
  label.append(el("span", { "data-i18n": labelKey }, t(labelKey)));
  const input = el("input", {
    type,
    "data-network-field": name,
    "data-testid": `network-field-${name}`,
    ...(required ? { required: "true" } : {}),
  });
  if (type === "number") input.min = name === "metric" ? "0" : "1";
  label.append(input);
  return label;
}

function linkOptions(observation: NetworkObservation): string[] {
  return observation.links.map((link) => link.name);
}

function buildIntent(root: HTMLElement, action: NetworkIntentKind): NetworkIntent {
  const link = value(root, "link");
  switch (action) {
    case "static-address":
    case "address-remove":
      return { kind: action, link, addr: value(root, "addr") };
    case "dhcp-enable":
    case "dhcp-disable":
      return { kind: action, link };
    case "static-route":
      const gateway = value(root, "via");
      return {
        kind: action,
        dst: value(root, "dst"),
        ...(gateway !== "" ? { via: gateway } : {}),
        dev: link,
        metric: Number(value(root, "metric") || 0),
      };
    case "route-remove": {
      const gateway = value(root, "via");
      return {
        kind: action,
        dst: value(root, "dst"),
        ...(gateway !== "" ? { via: gateway } : {}),
        ...(link !== "" ? { dev: link } : {}),
      };
    }
    case "mtu-set":
      return { kind: action, link, mtu: Number(value(root, "mtu")) };
    case "bond-create":
    case "bridge-create":
      return { kind: action, link };
    case "vlan-create":
      return { kind: action, link, parent: value(root, "parent"), vlanId: Number(value(root, "vlanId")) };
    case "link-remove":
    case "link-unmaster":
      return { kind: action, link };
    case "link-master":
      return { kind: action, link, parent: value(root, "parent") };
    case "bond-primary":
      return { kind: action, link, parent: value(root, "parent") };
    default:
      throw new Error(`network action has no form: ${action}`);
  }
}

/** Mount the shared Network view into a Settings panel or app window. */
export function mountNetworkView(root: HTMLElement): { render: () => void } {
  const state: NetworkViewState = {
    observation: null,
    observationError: null,
    pending: null,
    pendingRead: false,
    pendingError: null,
    drafts: [],
    preview: null,
    previewError: null,
    applyError: null,
    applyResult: null,
    confirmError: null,
    confirmOutcome: null,
    loading: false,
    busy: null,
    advanced: false,
    action: null,
    sequence: 0,
  };

  async function load(): Promise<void> {
    const current = ++state.sequence;
    state.loading = true;
    state.pendingRead = true;
    state.observation = null;
    state.pending = null;
    state.observationError = null;
    state.pendingError = null;
    state.preview = null;
    render();
    const [observationResult, pendingResult] = await Promise.allSettled([
      observeNetwork(),
      getPendingNetworkChange(),
    ]);
    if (current !== state.sequence) return;
    if (observationResult.status === "fulfilled") {
      state.observation = observationResult.value.observation;
      state.observationError = null;
    } else {
      state.observation = null;
      state.observationError = refuseOf(observationResult.reason);
    }
    if (pendingResult.status === "fulfilled") {
      state.pending = pendingResult.value.pending;
      state.pendingError = null;
    } else {
      state.pending = null;
      state.pendingError = refuseOf(pendingResult.reason);
    }
    state.pendingRead = false;
    state.loading = false;
    if (state.action === null && state.observation !== null) {
      state.action = supportedNetworkActions(state.observation)[0] ?? null;
    }
    render();
  }

  function render(): void {
    root.replaceChildren();
    root.classList.add("network-root");
    root.dataset["testid"] = "network-view";

    // naslo-9o28c: the page head is the shared pageHeader primitive (same
    // face as the settings tab heads), not a hand-rolled heading.
    const reload = el("button", {
      type: "button",
      class: "settings-action",
      "data-testid": "network-refresh",
      "data-i18n": state.loading ? "network.refreshing" : "network.refresh",
      ...(state.loading ? { disabled: "true" } : {}),
    }, t(state.loading ? "network.refreshing" : "network.refresh"));
    reload.addEventListener("click", () => void load());
    root.append(pageHeader("network.title", { actions: [reload] }));

    const mode = el("div", { class: "network-mode", role: "group", "data-testid": "network-mode" });
    const basic = el("button", {
      type: "button",
      class: `settings-action${state.advanced ? "" : " settings-action-primary"}`,
      "data-testid": "network-mode-basic",
      "aria-pressed": String(!state.advanced),
      "data-i18n": "network.mode.basic",
    }, t("network.mode.basic"));
    basic.addEventListener("click", () => { state.advanced = false; render(); });
    const advanced = el("button", {
      type: "button",
      class: `settings-action${state.advanced ? " settings-action-primary" : ""}`,
      "data-testid": "network-mode-advanced",
      "aria-pressed": String(state.advanced),
      "data-i18n": "network.mode.advanced",
    }, t("network.mode.advanced"));
    advanced.addEventListener("click", () => { state.advanced = true; render(); });
    mode.append(basic, advanced);
    root.append(mode);

    const sharedReadFailure = state.observationError !== null
      && state.pendingError !== null
      && state.observationError.code === state.pendingError.code
      && state.observationError.message === state.pendingError.message;
    if (state.observationError !== null) {
      root.append(errorBox("network-observation-error", state.observationError, {
        retry: () => void load(),
        retryKey: "network.refresh",
        ...(state.observationError.code === "NOT_FOUND"
          ? {
            messageKey: "network.observation.unavailable" as CatalogKey,
            actionSlot: null,
            rootClass: "network-unavailable",
            rootRole: "status" as const,
          }
          : {}),
      }));
    }
    else if (state.loading && state.observation === null) {
      root.append(el("p", { class: "settings-empty", "data-testid": "network-observation-loading", "data-i18n": "settings.common.loading" },
        t("settings.common.loading")));
    }
    if (state.observation !== null) renderObservation(state.observation);
    renderPending(sharedReadFailure);
    if (state.advanced) renderAdvanced();
  }

  function renderObservation(observation: NetworkObservation): void {
    const section = el("section", { class: "network-section", "data-testid": "network-observation" });
    const summary = el("div", { class: "network-summary" });
    const coverageWord = el("strong", { class: "network-mono", "data-testid": "network-coverage" },
      observation.coverage);
    // naslo-9o28c: FULL/PARTIAL carry their semantic tone (word verbatim).
    applyStateTone(coverageWord, observation.coverage);
    summary.append(
      el("span", { "data-i18n": "network.coverage" }, t("network.coverage")),
      coverageWord,
      el("span", { "data-i18n": "network.observedAt" }, t("network.observedAt")),
      el("strong", { class: "network-mono", "data-testid": "network-observed-at" }, observation.observedAt),
    );
    section.append(summary);
    if (observation.sourceErrs !== undefined && Object.keys(observation.sourceErrs).length > 0) {
      const gaps = el("div", { class: "network-gaps", "data-testid": "network-source-errors" });
      gaps.append(el("h3", { "data-i18n": "network.sourceErrors" }, t("network.sourceErrors")));
      const list = el("ul");
      for (const [source, message] of Object.entries(observation.sourceErrs)) {
        list.append(el("li", {}, `${source}: ${message}`));
      }
      gaps.append(list);
      section.append(gaps);
    }

    const links = el("div", { class: "network-subsection" });
    links.append(el("h3", { "data-i18n": "network.links.title" }, t("network.links.title")));
    if (observation.links.length === 0) {
      links.append(el("p", { class: "settings-empty", "data-testid": "network-links-empty", "data-i18n": "network.links.empty" },
        t("network.links.empty")));
    } else {
      const table = el("table", { class: "settings-table", "data-testid": "network-links" });
      const head = el("tr");
      const headers: CatalogKey[] = ["network.links.name", "network.links.state", "network.links.addresses", "network.links.mtu", "network.links.master"];
      for (const key of headers) {
        head.append(el("th", { "data-i18n": key }, t(key)));
      }
      table.append(el("thead", {}, ""));
      table.querySelector("thead")?.append(head);
      const body = el("tbody");
      for (const link of observation.links) {
        const row = el("tr", { "data-testid": "network-link-row", "data-link": link.name });
        const addressText = link.addresses.map((address) => `${address.cidr}${address.dynamic ? " (dynamic)" : ""}`).join(", ");
        // naslo-9o28c: the UP/DOWN word carries its semantic tone; the
        // flags stay plain product data beside it.
        const stateCell = el("td", { class: "network-mono" });
        const stateWord = el("span", { "data-testid": "network-link-state" }, link.state);
        applyStateTone(stateWord, link.state);
        stateCell.append(stateWord);
        if (link.flags.length > 0) stateCell.append(` · ${link.flags.join(", ")}`);
        row.append(
          el("td", { class: "network-name" }, link.name),
          stateCell,
          el("td", { class: "network-mono" }, addressText),
          el("td", { class: "network-mono" }, shortText(link.mtu)),
          el("td", { class: "network-mono" }, link.master ?? "—"),
        );
        body.append(row);
      }
      table.append(body);
      links.append(table);
    }
    section.append(links);

    const routes = el("div", { class: "network-subsection" });
    routes.append(el("h3", { "data-i18n": "network.routes.title" }, t("network.routes.title")));
    if (observation.routes.length === 0) {
      routes.append(el("p", { class: "settings-empty", "data-testid": "network-routes-empty", "data-i18n": "network.routes.empty" },
        t("network.routes.empty")));
    } else {
      const table = el("table", { class: "settings-table", "data-testid": "network-routes" });
      const header = el("tr");
      const headers: CatalogKey[] = ["network.routes.destination", "network.routes.gateway", "network.routes.device", "network.routes.metric"];
      for (const key of headers) {
        header.append(el("th", { "data-i18n": key }, t(key)));
      }
      const thead = el("thead");
      thead.append(header);
      table.append(thead);
      const body = el("tbody");
      for (const route of observation.routes) {
        const row = el("tr", { "data-testid": "network-route-row" });
        row.append(
          el("td", { class: "network-mono" }, route.default ? "default" : route.dst ?? ""),
          el("td", { class: "network-mono" }, route.via ?? "—"),
          el("td", { class: "network-mono" }, route.dev),
          el("td", { class: "network-mono" }, shortText(route.metric)),
        );
        body.append(row);
      }
      table.append(body);
      routes.append(table);
    }
    section.append(routes);
    root.append(section);
  }

  function renderPending(sharedReadFailure = false): void {
    const section = el("section", { class: "network-section", "data-testid": "network-pending" });
    section.append(el("h3", { "data-i18n": "network.pending.title" }, t("network.pending.title")));
    if (state.pendingError !== null) {
      if (sharedReadFailure) {
        section.append(el("p", {
          class: "network-shared-state",
          "data-testid": "network-pending-shared-unavailable",
          "data-i18n": "network.pending.sharedUnavailable",
        }, t("network.pending.sharedUnavailable")));
      } else {
        section.append(errorBox("network-pending-error", state.pendingError, {
          retry: () => void load(),
          retryKey: "network.refresh",
          ...(state.pendingError.code === "NOT_FOUND"
            ? {
              messageKey: "network.pending.unavailable" as CatalogKey,
              actionSlot: null,
              rootClass: "network-unavailable",
              rootRole: "status" as const,
            }
            : {}),
        }));
      }
      root.append(section);
      return;
    }
    if (state.pendingRead || state.pending === null) {
      section.append(el("p", {
        class: "settings-empty",
        "data-testid": "network-pending-empty",
        "data-i18n": state.pendingRead ? "settings.common.loading" : "network.pending.empty",
      }, t(state.pendingRead ? "settings.common.loading" : "network.pending.empty")));
      root.append(section);
      return;
    }
    const pending = state.pending;
    const details = el("dl", { class: "network-facts", "data-testid": "network-pending-facts" });
    const facts: [CatalogKey, string | number | boolean | undefined][] = [
      ["network.pending.state", pending.state],
      ["network.pending.digest", pending.planDigest],
      ["network.pending.deadline", pending.deadline],
      ["network.pending.remaining", pending.secondsRemaining],
      ["network.pending.timer", pending.timerPending],
      ["network.pending.timerUnit", pending.timerUnit],
      ["network.pending.script", pending.scriptPath],
      ["network.pending.outcome", pending.outcome],
      ["network.pending.partial", pending.partialNote],
      ["network.pending.settledAt", pending.settledAt],
    ];
    for (const [key, fact] of facts) {
      if (fact === undefined) continue;
      const dd = el("dd", { class: "network-mono", "data-testid": `network-pending-${key.slice("network.pending.".length)}` });
      if (key === "network.pending.state" && typeof fact === "string") {
        // naslo-9o28c: the pending rollback state carries its semantic
        // tone (word verbatim).
        const word = el("span", { class: "network-state" }, fact);
        applyStateTone(word, fact);
        dd.append(word);
      } else {
        dd.append(shortText(fact));
      }
      details.append(
        el("dt", { "data-i18n": key }, t(key)),
        dd,
      );
    }
    section.append(details);
    if (pending.partialNote !== undefined && pending.partialNote !== "") {
      section.append(el("p", { class: "network-warning", "data-testid": "network-pending-partial" }, pending.partialNote));
    }
    if (pending.state === "scheduled") {
      const confirm = el("button", {
        type: "button",
        class: "settings-action settings-action-primary",
        "data-testid": "network-confirm",
        "data-i18n": "network.pending.confirm",
        ...(state.busy !== null ? { disabled: "true" } : {}),
      }, t("network.pending.confirm"));
      confirm.addEventListener("click", () => void confirmFromThisAddress(pending));
      section.append(
        el("p", { class: "network-warning", "data-i18n": "network.pending.confirmHint" }, t("network.pending.confirmHint")),
        confirm,
      );
    }
    root.append(section);
  }

  function renderAdvanced(): void {
    const section = el("section", { class: "network-section network-advanced", "data-testid": "network-advanced" });
    section.append(el("h3", { "data-i18n": "network.advanced.title" }, t("network.advanced.title")));
    if (state.observation === null) {
      section.append(el("p", { class: "settings-scope", "data-i18n": "network.advanced.requiresObservation" },
        t("network.advanced.requiresObservation")));
      root.append(section);
      return;
    }
    const actions = supportedNetworkActions(state.observation);
    if (actions.length === 0) {
      section.append(el("p", {
        class: "settings-scope",
        "data-testid": "network-no-supported-actions",
        "data-i18n": "network.advanced.unavailable",
      }, t("network.advanced.unavailable")));
      root.append(section);
      return;
    }
    if (state.action === null || !actions.includes(state.action)) state.action = actions[0] ?? null;
    if (state.action === null) {
      root.append(section);
      return;
    }
    const form = el("form", { class: "network-form", "data-testid": "network-intent-form" });
    const actionSelect = el("select", { "data-testid": "network-action", "aria-label": t("network.action.label") });
    for (const action of actions) {
      const actionKey = ACTION_COPY_KEYS[action];
      if (actionKey === undefined) continue;
      const option = el("option", { value: action, "data-i18n": actionKey }, t(actionKey));
      option.selected = action === state.action;
      actionSelect.append(option);
    }
    actionSelect.addEventListener("change", () => {
      state.action = actionSelect.value as NetworkIntentKind;
      render();
    });
    const actionLabel = el("label", { class: "network-label" });
    actionLabel.append(el("span", { "data-i18n": "network.action.label" }, t("network.action.label")), actionSelect);
    form.append(actionLabel);

    const links = linkOptions(state.observation);
    const action = state.action;
    if (["static-address", "address-remove", "dhcp-enable", "dhcp-disable", "mtu-set", "link-remove", "link-unmaster"].includes(action)) {
      form.append(selectField("link", "network.field.link", links, links[0] ?? ""));
    }
    if (action === "static-address" || action === "address-remove") {
      form.append(inputField("addr", "network.field.address", "text", true));
    }
    if (action === "static-route" || action === "route-remove") {
      form.append(inputField("dst", "network.field.destination", "text", true));
      form.append(inputField("via", "network.field.gateway"));
      if (action === "static-route") {
        form.append(selectField("link", "network.field.device", links, links[0] ?? ""));
        form.append(inputField("metric", "network.field.metric", "number"));
      } else {
        form.append(selectField("link", "network.field.deviceOptional", ["", ...links], ""));
      }
    }
    if (action === "mtu-set") form.append(inputField("mtu", "network.field.mtu", "number", true));
    if (action === "bond-create" || action === "bridge-create") form.append(inputField("link", "network.field.newDevice", "text", true));
    if (action === "vlan-create") {
      form.append(inputField("link", "network.field.newDevice", "text", true));
      form.append(selectField("parent", "network.field.parent", links, links[0] ?? ""));
      form.append(inputField("vlanId", "network.field.vlanId", "number", true));
    }
    if (action === "link-master" || action === "bond-primary") {
      form.append(selectField("link", "network.field.link", links, links[0] ?? ""));
      form.append(selectField("parent", "network.field.parent", links, links[0] ?? ""));
    }

    const add = el("button", {
      type: "submit",
      class: "settings-action",
      "data-testid": "network-draft-add",
      "data-i18n": "network.draft.add",
    }, t("network.draft.add"));
    form.append(add);
    form.addEventListener("submit", (event) => {
      event.preventDefault();
      const intent = buildIntent(form, action);
      state.drafts = [...state.drafts, intent];
      state.preview = null;
      state.previewError = null;
      state.applyError = null;
      state.applyResult = null;
      render();
    });
    section.append(form);
    renderDrafts(section);
    renderPreview(section);
    root.append(section);
  }

  function renderDrafts(section: HTMLElement): void {
    const drafts = el("div", { class: "network-drafts", "data-testid": "network-drafts" });
    drafts.append(el("h4", { "data-i18n": "network.draft.title" }, t("network.draft.title")));
    if (state.drafts.length === 0) {
      drafts.append(el("p", { class: "settings-empty", "data-testid": "network-drafts-empty", "data-i18n": "network.draft.empty" },
        t("network.draft.empty")));
    } else {
      const list = el("ol");
      state.drafts.forEach((intent, index) => {
        const row = el("li", { class: "network-draft-row", "data-testid": "network-draft-row" });
        // naslo-9o28c: the intent reads as an action sentence (the
        // mapped object words; unmapped fields keep their raw word) and
        // the exact JSON payload folds one click away — the technical
        // detail stays available, never the headline.
        row.append(
          el("span", { class: "network-draft-summary", "data-testid": "network-draft-summary" },
            intentSummary(intent)),
        );
        const jsonFold = el("details", { class: "network-draft-json" });
        jsonFold.append(
          el("summary", { "data-i18n": "network.draft.technical" }, t("network.draft.technical")),
          el("code", { "data-testid": "network-draft-json" }, JSON.stringify(intent)),
        );
        row.append(jsonFold);
        const remove = el("button", {
          type: "button",
          class: "settings-action",
          "data-testid": `network-draft-remove-${index}`,
          "data-i18n": "network.draft.remove",
        }, t("network.draft.remove"));
        remove.addEventListener("click", () => {
          state.drafts = state.drafts.filter((_, itemIndex) => itemIndex !== index);
          state.preview = null;
          render();
        });
        row.append(remove);
        list.append(row);
      });
      drafts.append(list);
      const previewButton = el("button", {
        type: "button",
        class: "settings-action settings-action-primary",
        "data-testid": "network-preview",
        "data-i18n": state.busy === "preview" ? "network.previewing" : "network.preview",
        ...(state.busy !== null ? { disabled: "true" } : {}),
      }, t(state.busy === "preview" ? "network.previewing" : "network.preview"));
      previewButton.addEventListener("click", () => void previewDrafts());
      drafts.append(previewButton);
    }
    section.append(drafts);
  }

  function renderPreview(section: HTMLElement): void {
    if (state.previewError !== null) section.append(errorBox("network-preview-error", state.previewError));
    if (state.applyError !== null) section.append(errorBox("network-apply-error", state.applyError));
    if (state.confirmError !== null) section.append(errorBox("network-confirm-error", state.confirmError));
    if (state.confirmOutcome !== null) {
      section.append(el("p", { class: "network-result", "data-testid": "network-confirm-outcome" }, state.confirmOutcome));
    }
    if (state.applyResult !== null) {
      const result = el("div", { class: "network-result", "data-testid": "network-apply-result" });
      result.append(
        el("h4", { "data-i18n": "network.apply.result" }, t("network.apply.result")),
        el("div", { class: "network-mono" }, state.applyResult.planDigest),
        el("div", { class: "network-mono" }, state.applyResult.appliedAt),
      );
      if (state.applyResult.rollback !== undefined) {
        const rollback = state.applyResult.rollback;
        result.append(
          el("div", {}, `${t("network.pending.deadline")}: ${rollback.deadline}`),
          el("div", {}, `${t("network.pending.timerUnit")}: ${rollback.timerUnit}`),
          el("div", {}, `${t("network.pending.script")}: ${rollback.scriptPath}`),
          el("div", {}, `${t("network.apply.rollbackDelay")}: ${rollback.delaySeconds}`),
        );
        if (rollback.partialNote !== undefined) result.append(el("p", { class: "network-warning" }, rollback.partialNote));
      }
      result.append(el("p", { class: "network-warning", "data-i18n": "network.apply.confirmHint" }, t("network.apply.confirmHint")));
      section.append(result);
    }
    if (state.preview === null) return;
    const preview = el("div", { class: "network-preview", "data-testid": "network-preview-result" });
    preview.append(el("h4", { "data-i18n": "network.preview.result" }, t("network.preview.result")));
    preview.append(
      el("div", { "data-testid": "network-preview-blocked" }, `${t("network.preview.blocked")}: ${state.preview.blocked}`),
      el("div", { "data-testid": "network-preview-survives" }, `${t("network.preview.survives")}: ${state.preview.survives}`),
      el("div", { "data-testid": "network-preview-refusals" }, `${t("network.preview.refusals")}: ${state.preview.refusals}`),
    );
    const verdicts = el("ul", { "data-testid": "network-preview-verdicts" });
    for (const verdict of state.preview.intents) {
      const message = [verdict.status, verdict.reason, verdict.message].filter(Boolean).join(" — ");
      verdicts.append(el("li", { "data-testid": "network-preview-verdict" }, `${verdict.index}: ${verdict.kind} — ${message}`));
    }
    preview.append(verdicts);
    if (state.preview.survivingPaths.length > 0) {
      preview.append(el("h5", { "data-i18n": "network.preview.survivingPaths" }, t("network.preview.survivingPaths")));
      const paths = el("ul");
      for (const path of state.preview.survivingPaths) paths.append(el("li", { class: "network-mono" }, `${path.link}: ${path.addr}`));
      preview.append(paths);
    }
    const canApply = !state.preview.blocked && state.preview.survives && state.drafts.length > 0;
    const apply = el("button", {
      type: "button",
      class: "settings-action settings-action-primary",
      "data-testid": "network-apply",
      "data-i18n": state.busy === "apply" ? "network.applying" : "network.apply",
      ...(!canApply || state.busy !== null ? { disabled: "true" } : {}),
    }, t(state.busy === "apply" ? "network.applying" : "network.apply"));
    apply.addEventListener("click", () => void applyDrafts());
    preview.append(apply);
    section.append(preview);
  }

  async function previewDrafts(): Promise<void> {
    if (state.drafts.length === 0 || state.busy !== null) return;
    state.busy = "preview";
    state.previewError = null;
    state.applyError = null;
    state.applyResult = null;
    state.confirmError = null;
    state.confirmOutcome = null;
    render();
    try {
      const result = await previewNetworkChanges(state.drafts);
      state.preview = result.preview;
    } catch (error) {
      state.preview = null;
      state.previewError = refuseOf(error);
    } finally {
      state.busy = null;
      render();
    }
  }

  async function applyDrafts(): Promise<void> {
    if (state.preview === null || state.preview.blocked || !state.preview.survives || state.busy !== null) return;
    state.busy = "apply";
    state.applyError = null;
    render();
    const accepted = await confirmDialog({
      tier: "normal",
      titleKey: "network.confirm.applyTitle",
      message: t("network.confirm.applyMessage"),
    });
    if (!accepted) {
      state.busy = null;
      render();
      return;
    }
    try {
      const result = await applyNetworkChanges(state.drafts);
      state.applyResult = result.result;
      state.preview = null;
      state.drafts = [];
      await load();
    } catch (error) {
      state.applyError = refuseOf(error);
      // Apply can have an uncertain result; re-read host-owned observation
      // and pending rollback before allowing another attempt.
      await load();
    } finally {
      state.busy = null;
      render();
    }
  }

  async function confirmFromThisAddress(pending: NetworkPendingRollback): Promise<void> {
    if (state.busy !== null) return;
    state.busy = "confirm";
    state.confirmError = null;
    state.confirmOutcome = null;
    render();
    try {
      const result = await confirmNetworkChange(pending.planDigest);
      state.confirmOutcome = result.result.outcome;
      await load();
    } catch (error) {
      state.confirmError = refuseOf(error);
      // Read back after a refused/uncertain confirmation before presenting
      // the current pending fact.
      await load();
    } finally {
      state.busy = null;
      render();
    }
  }

  render();
  void load();
  return { render };
}

/** Standalone App adapter; Settings and the manager settings host call
 * mountNetworkView directly. */
export function renderNetworkApp(record: WindowRecord): HTMLElement {
  const root = el("div", { class: "network-app", "data-testid": `app-network-${record.id}` });
  const viewRoot = el("div");
  root.append(viewRoot);
  const view = mountNetworkView(viewRoot);
  const unsubLocale = languageStore.subscribe(view.render);
  const unsubWm = windowManager.subscribe(() => {
    if (windowManager.getState().windows.some((window) => window.id === record.id)) return;
    unsubLocale();
    unsubWm();
  });
  return root;
}
