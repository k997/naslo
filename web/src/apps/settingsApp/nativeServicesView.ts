/* NAS Admin performs service management writes. Impact and observation queries
 * preserve their existing authenticated read paths. */
import { t, type CatalogKey } from "../../i18n.ts";
import {
  listNativeServices,
  registerNativeService,
  getNativeServiceImpact,
  startNativeService,
  stopNativeService,
  retireNativeService,
  NATIVE_SERVICE_ACTIONS,
  type NativeService,
  type NativeServiceImpact,
  type NativeServiceAction,
} from "../../api/services.ts";
import { el } from "../../ui/dom.ts";
import { errorBox, refuseOf, type Refusal } from "../../ui/refusal.ts";
import { notify } from "../../ui/notify.ts";
import { confirmDialog } from "../../ui/confirm.ts";
import { isApiError } from "../../api/client.ts";
import { pageHeader } from "../../ui/pageHeader.ts";
import { skeleton } from "../../ui/skeleton.ts";

/** Renders the native services view into `root` (fresh on tab switch /
 * locale change; the caller owns the node). */
export function renderNativeServicesView(root: HTMLElement): void {
  let services: NativeService[] | null = null;
  let listError: Refusal | null = null;
  let loading = false;
  let seq = 0;
  // register form
  let registerUnit = "";
  let registerBinary = "";
  let registering = false;
  let registerError: Refusal | null = null;
  // selected row console
  let selectedUid: string | null = null;
  let impact: NativeServiceImpact | null = null;
  let impactLoading = false;
  let impactError: Refusal | null = null;
  let adminRefusal: string | null = null;
  let controlling: "start" | "stop" | null = null;
  let retiring = false;
  interface ControlReceipt {
    verb: string;
    state: string;
    activeWord: string;
    detail: string;
  }
  let receipt: ControlReceipt | null = null;
  interface RetireReceipt {
    rowExisted: boolean;
    recordRemoved: boolean;
  }
  let retireReceipt: RetireReceipt | null = null;
  let consoleAction: NativeServiceAction = NATIVE_SERVICE_ACTIONS[0];

  function render(): void {
    // In-progress register typing, snapshotted before replaceChildren.
    registerUnit = root.querySelector<HTMLInputElement>('[data-testid="services-register-unit"]')?.value ?? registerUnit;
    registerBinary = root.querySelector<HTMLInputElement>('[data-testid="services-register-binary"]')?.value ?? registerBinary;
    root.replaceChildren();

    const reload = el("button", { type: "button", class: "settings-action",
      "data-testid": "services-reload", "data-i18n": "services.list.reload" },
    t("services.list.reload"));
    reload.addEventListener("click", () => void loadServices());
    root.append(pageHeader("services.title", {
      descriptionKey: "services.description",
      actions: [reload],
    }));

    renderRegister(root);
    renderList(root);
    renderConsole(root);
  }

  function renderRegister(host: HTMLElement): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "services-register" });
    section.append(el("h4", { "data-i18n": "services.register.title" }, t("services.register.title")));
    section.append(el("p", { class: "settings-scope", "data-testid": "services-register-note",
      "data-i18n": "services.register.note" }, t("services.register.note")));

    const form = el("form", { class: "settings-form", "data-testid": "services-register-form" });
    const unit = el("input", { type: "text", "data-testid": "services-register-unit",
      placeholder: "naslo-helper.service", autocomplete: "off" });
    unit.setAttribute("aria-label", t("services.register.unit"));
    unit.value = registerUnit;
    const binary = el("input", { type: "text", "data-testid": "services-register-binary",
      autocomplete: "off" });
    binary.setAttribute("aria-label", t("services.register.binary"));
    binary.value = registerBinary;
    const submit = el("button", { type: "submit", class: "settings-action settings-action-primary",
      "data-testid": "services-register-submit" },
    registering ? t("services.register.submitting") : t("services.register.submit"));
    submit.disabled = registering;
    const unitLabel = el("label", { class: "settings-label" }, t("services.register.unit"));
    unitLabel.append(unit);
    const binaryLabel = el("label", { class: "settings-label" }, t("services.register.binary"));
    binaryLabel.append(binary);
    form.append(unitLabel, unit, binaryLabel, binary, submit);
    form.addEventListener("submit", (ev) => {
      ev.preventDefault();
      void submitRegister(unit.value.trim(), binary.value.trim());
    });
    section.append(form);
    if (registerError !== null) section.append(errorBox("services-register-error", registerError));
    if (adminRefusal !== null && registerCarriedAdminRefusal) section.append(renderAdminRefusal());
    host.append(section);
  }

  /** The admin refusal latches to the plane (not one form): the test
   * pins one box for management writes. */
  let registerCarriedAdminRefusal = false;

  function renderList(host: HTMLElement): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "services-list" });
    section.append(el("h4", { "data-i18n": "services.list.title" }, t("services.list.title")));
    if (listError !== null) section.append(errorBox("services-list-error", listError));
    if (services === null) {
      if (!loading) section.append(el("p", { class: "settings-empty", "data-testid": "services-list-empty",
        "data-i18n": "services.list.empty" }, t("services.list.empty")));
      else section.append(skeleton("services-list-loading", { rows: 3 }));
      host.append(section);
      return;
    }
    if (services.length === 0) {
      section.append(el("p", { class: "settings-empty", "data-testid": "services-list-empty",
        "data-i18n": "services.list.empty" }, t("services.list.empty")));
      host.append(section);
      return;
    }
    const table = el("table", { class: "settings-table", "data-testid": "services-table" });
    const thead = el("thead");
    const hr = el("tr");
    // naslo-mu545 实例内部化: the registry's uid, creation word and
    // identity state are internal facts — no column renders them. The
    // unit name is the row's visible identity; the uid folds one click
    // away inside that cell.
    for (const key of [
      "overview.services.col.unit",
      "services.col.binary",
      "overview.services.col.active",
      "overview.services.col.enabled",
    ] as CatalogKey[]) {
      hr.append(el("th", { "data-i18n": key }, t(key)));
    }
    thead.append(hr);
    table.append(thead);
    const tbody = el("tbody");
    for (const s of services) {
      const row = el("tr", {
        class: `settings-row${selectedUid === s.uid ? " is-active" : ""}`,
        "data-testid": "services-row",
        "data-uid": s.uid,
      });
      const unitCell = el("td", { class: "settings-mono", "data-testid": "services-cell-unit" }, s.unit);
      const uidFold = el("details", { class: "settings-advanced",
        "data-testid": "services-cell-uid-fold" });
      uidFold.append(el("summary", { "data-i18n": "settings.common.advanced" },
        t("settings.common.advanced")));
      uidFold.append(el("span", { class: "settings-mono" }, s.uid));
      unitCell.append(uidFold);
      // A disputed identity pauses management writes: a plain-language
      // note (never the raw state word, never the internal dispute
      // reason). The registry's state word is matched case-insensitively
      // (the wire carries the domain's own casing).
      if (s.identityState.toLowerCase() === "disputed") {
        unitCell.append(el("div", { class: "settings-scope", "data-testid": "services-cell-disputed" },
          t("overview.services.disputed")));
      }
      row.append(
        unitCell,
        el("td", { class: "settings-mono" }, s.binary ?? ""),
        stateWordCell(s.active, "services-cell-active"),
        stateWordCell(s.enabled, "services-cell-enabled"),
      );
      row.addEventListener("click", () => {
        selectedUid = s.uid;
        resetConsole();
        render();
      });
      tbody.append(row);
    }
    table.append(tbody);
    section.append(table);
    host.append(section);
  }

  /** One live state-word cell: the word verbatim; an unobserved word is
   * the honest not-observed note (data-word stays empty — nothing is
   * fabricated). */
  function stateWordCell(word: NativeService["active"], testid: string): HTMLElement {
    const cell = el("td", { class: "settings-mono", "data-testid": testid });
    if (word === undefined) {
      cell.setAttribute("data-word", "");
      cell.append(el("span", { class: "settings-empty" }, t("overview.services.state.unobserved")));
      return cell;
    }
    cell.setAttribute("data-word", word.word);
    cell.textContent = word.known
      ? word.word
      : `${t("overview.services.state.unobserved")}${word.detail === undefined ? "" : ` — ${word.detail}`}`;
    return cell;
  }

  function renderConsole(host: HTMLElement): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "services-console-section" });
    section.append(el("h4", { "data-i18n": "services.console.title" }, t("services.console.title")));
    if (selectedUid === null) {
      section.append(el("p", { class: "settings-empty", "data-testid": "services-console-hint",
        "data-i18n": "services.console.hint" }, t("services.console.hint")));
      host.append(section);
      return;
    }
    const consoleBox = el("div", { class: "settings-field", "data-testid": "services-console",
      "data-uid": selectedUid });

    const form = el("form", { class: "settings-form", "data-testid": "services-impact-form" });
    const action = el("select", { "data-testid": "services-state-select" });
    action.setAttribute("aria-label", t("services.action"));
    for (const a of NATIVE_SERVICE_ACTIONS) action.append(el("option", { value: a }, a));
    action.value = consoleAction;
    action.addEventListener("change", () => {
      consoleAction = action.value as NativeServiceAction;
    });
    const check = el("button", { type: "submit", class: "settings-action settings-action-primary",
      "data-testid": "services-impact-check" },
    impactLoading ? t("services.impact.checking") : t("services.impact.check"));
    check.disabled = impactLoading;
    form.append(action, check);
    form.addEventListener("submit", (ev) => {
      ev.preventDefault();
      void checkImpact(action.value as NativeServiceAction);
    });
    consoleBox.append(form);

    // The impact panel is an informative precheck. The POST itself applies
    // the Admin role gate; its typed refusal is rendered verbatim.
    const actions = el("div", { class: "settings-formactions", "data-testid": "services-actions" });
    const start = el("button", { type: "button", class: "settings-action settings-action-primary",
      "data-testid": "services-start" },
    controlling === "start" ? t("services.starting") : t("services.start"));
    start.disabled = controlling !== null;
    start.addEventListener("click", () => void control("start"));
    const stop = el("button", { type: "button", class: "settings-action settings-action-danger",
      "data-testid": "services-stop" },
    controlling === "stop" ? t("services.stopping") : t("services.stop"));
    stop.disabled = controlling !== null;
    stop.addEventListener("click", () => void control("stop"));
    const retire = el("button", { type: "button", class: "settings-action settings-action-danger",
      "data-testid": "services-retire" },
    retiring ? t("services.retiring") : t("services.retire"));
    retire.disabled = retiring;
    retire.addEventListener("click", () => void retireService());
    actions.append(start, stop, retire);
    consoleBox.append(actions);

    if (impactError !== null) consoleBox.append(errorBox("services-impact-error", impactError));
    if (adminRefusal !== null && !registerCarriedAdminRefusal) consoleBox.append(renderAdminRefusal());
    if (impact !== null) renderImpactPanel(consoleBox);
    if (receipt !== null) renderControlReceipt(consoleBox);
    if (retireReceipt !== null) renderRetireReceipt(consoleBox);

    section.append(consoleBox);
    host.append(section);
  }

  function renderImpactPanel(box: HTMLElement): void {
    const im = impact!;
    const panel = el("div", { class: "settings-field", "data-testid": "services-impact-panel" });
    panel.append(el("h5", { "data-i18n": "services.impact.title" }, t("services.impact.title")));
    const row = (labelKey: CatalogKey, testid: string, value: string): HTMLElement => {
      const r = el("div", {});
      r.append(el("span", { "data-i18n": labelKey }, t(labelKey)), ": ");
      r.append(el("span", { class: "settings-mono", "data-testid": testid }, value));
      return r;
    };
    // naslo-mu545 实例内部化: the impact's instanceUid and the provider
    // kind are internal carrier words and never render (the selected
    // row's own data-uid already identifies it for support). The action
    // and the affected resources are the pre-check's product answer.
    panel.append(row("services.impact.action", "services-impact-action", im.action));
    if (im.reason !== undefined && im.reason !== "") {
      panel.append(row("services.impact.reason", "services-impact-reason", im.reason));
    }
    const affected = el("div", { class: "settings-field", "data-testid": "services-impact-affected-box" });
    affected.append(el("span", { class: "settings-fieldlabel", "data-i18n": "services.impact.affected" },
      t("services.impact.affected")));
    const ul = el("ul", { class: "settings-conflicts" });
    for (const a of im.affected) ul.append(el("li", { class: "settings-mono", "data-testid": "services-impact-affected" }, a));
    affected.append(ul);
    panel.append(affected);

    box.append(panel);
  }


  /** The admin gate's refusal box: the typed 403's message VERBATIM — a
   * non-admin sees exactly what the server answered. */
  function renderAdminRefusal(): HTMLElement {
    const box = el("div", { class: "settings-error", role: "alert",
      "data-testid": "services-admin-refusal" });
    box.append(el("strong", {}, t("services.adminRefusal.title")));
    box.append(el("div", { class: "settings-mono", "data-testid": "services-admin-message" }, adminRefusal!));
    box.append(el("p", { class: "settings-scope", "data-i18n": "services.adminRefusal.hint" },
      t("services.adminRefusal.hint")));
    return box;
  }

  function renderControlReceipt(box: HTMLElement): void {
    const r = receipt!;
    const panel = el("div", { class: "settings-field", "data-testid": "services-receipt",
      "data-state": r.state });
    panel.append(el("h5", { "data-i18n": "services.receipt.title" }, t("services.receipt.title")));
    const stateRow = el("div", {});
    stateRow.append(el("span", { "data-i18n": "services.receipt.state" }, t("services.receipt.state")), ": ");
    stateRow.append(el("span", { class: "settings-mono", "data-testid": "services-receipt-state",
      "data-word": r.state }, r.state));
    const wordRow = el("div", {});
    wordRow.append(el("span", { "data-i18n": "services.receipt.activeWord" }, t("services.receipt.activeWord")), ": ");
    wordRow.append(el("span", { class: "settings-mono", "data-testid": "services-receipt-activeword" }, r.activeWord));
    panel.append(stateRow, wordRow);
    if (r.detail !== "") panel.append(el("div", { class: "settings-mono" }, r.detail));
    panel.append(el("p", { class: "settings-scope", "data-testid": "services-receipt-note",
      "data-i18n": "services.receipt.note" }, t("services.receipt.note")));
    box.append(panel);
  }

  function renderRetireReceipt(box: HTMLElement): void {
    const r = retireReceipt!;
    const panel = el("div", { class: "settings-field", "data-testid": "services-retire-receipt" });
    const rowExisted = el("div", {});
    rowExisted.append(el("span", { "data-i18n": "services.retire.rowExisted" }, t("services.retire.rowExisted")), ": ");
    rowExisted.append(el("span", { class: "settings-mono", "data-testid": "services-retire-rowexisted" },
      String(r.rowExisted)));
    const recordRemoved = el("div", {});
    recordRemoved.append(el("span", { "data-i18n": "services.retire.recordRemoved" }, t("services.retire.recordRemoved")), ": ");
    recordRemoved.append(el("span", { class: "settings-mono", "data-testid": "services-retire-removerecord" },
      String(r.recordRemoved)));
    panel.append(rowExisted, recordRemoved);
    panel.append(el("p", { class: "settings-scope", "data-testid": "services-retire-note",
      "data-i18n": "services.retireNote" }, t("services.retireNote")));
    box.append(panel);
  }


  function resetConsole(): void {
    impact = null;
    impactError = null;
    adminRefusal = null;
    receipt = null;
    retireReceipt = null;
    impactLoading = false;
    controlling = null;
    retiring = false;
  }

  /* --- data ------------------------------------------------------------- */
  async function loadServices(): Promise<void> {
    const mine = ++seq;
    loading = true;
    try {
      const rows = await listNativeServices();
      if (mine !== seq) return;
      services = rows;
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

  async function submitRegister(unit: string, binary: string): Promise<void> {
    if (registering || unit === "") return;
    registering = true;
    registerError = null;
    adminRefusal = null;
    registerCarriedAdminRefusal = false;
    render();
    try {
      await registerNativeService(unit, binary === "" ? undefined : binary);
      registering = false;
      notify(t("services.register.submit"));
      await loadServices();
    } catch (e) {
      registering = false;
      if (isApiError(e) && e.code === "PERMISSION_DENIED") {
        adminRefusal = e.wire.message;
        registerCarriedAdminRefusal = true;
      } else {
        registerError = refuseOf(e);
      }
      render();
    }
  }

  async function checkImpact(action: NativeServiceAction): Promise<void> {
    if (impactLoading || selectedUid === null) return;
    impactLoading = true;
    impactError = null;
    render();
    try {
      impact = await getNativeServiceImpact(selectedUid, action);
      impactLoading = false;
      render();
    } catch (e) {
      impactLoading = false;
      impactError = refuseOf(e);
      render();
    }
  }

  /* NAS Admin performs service management writes. Impact and observation queries
 * preserve their existing authenticated read paths. */



  async function control(verb: "start" | "stop"): Promise<void> {
    if (controlling !== null || selectedUid === null) return;
    const ok = await confirmDialog({
      tier: "normal",
      titleKey: "confirm.normal.title",
      message: verb === "start" ? t("services.start") : t("services.stop"),
    });
    if (!ok) return;
    controlling = verb;
    impactError = null;
    render();
    try {
      const view = verb === "start"
        ? await startNativeService(selectedUid)
        : await stopNativeService(selectedUid);
      controlling = null;
      receipt = {
        verb: view.verb,
        state: view.state,
        activeWord: view.activeWord,
        detail: view.detail ?? "",
      };
      notify(view.state);
      await loadServices();
    } catch (e) {
      controlling = null;
      impactError = refuseOf(e);
      render();
    }
  }

  async function retireService(): Promise<void> {
    if (retiring || selectedUid === null) return;
    const ok = await confirmDialog({
      tier: "normal",
      titleKey: "confirm.normal.title",
      message: t("services.retireConfirm"),
    });
    if (!ok) return;
    retiring = true;
    impactError = null;
    adminRefusal = null;
    registerCarriedAdminRefusal = false;
    render();
    try {
      const view = await retireNativeService(selectedUid);
      retiring = false;
      retireReceipt = { rowExisted: view.rowExisted, recordRemoved: view.recordRemoved };
      await loadServices();
    } catch (e) {
      retiring = false;
      if (isApiError(e) && e.code === "PERMISSION_DENIED") {
        adminRefusal = e.wire.message;
      } else {
        impactError = refuseOf(e);
      }
      render();
    }
  }

  render();
  void loadServices();
}
