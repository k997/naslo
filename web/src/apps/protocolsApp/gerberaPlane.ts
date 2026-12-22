/* Management actions require NAS Admin. Observations and receipts preserve
 * their independent evidence and three-state results. */
import { t, type CatalogKey } from "../../i18n.ts";
import {
  getGerberaObservation,
  applyGerberaPlan,
  deployGerbera,
  stopGerbera,
  type GerberaObservationView,
  type GerberaPlanRequest,
  type GerberaSourceSpec,
} from "../../api/gerbera.ts";
import { el } from "../../ui/dom.ts";
import { errorBox, refuseOf, type Refusal } from "../../ui/refusal.ts";
import { confirmDialog } from "../../ui/confirm.ts";
import { isSurfaceAbsent } from "../../api/managerPlane.ts";
import { listRootFolders, listRoots, type Folder } from "../../api/roots.ts";
import {
  backendChoiceNode,
  loadProtocolBackends,
  type ProtocolBackend,
} from "./instancePicker.ts";
import { factPanel, factRow } from "./planeChrome.ts";
import {
  captureOpenFolds,
  cardFold,
  combineTones,
  protocolCard,
  protocolCardHead,
  statusBadge,
  statusGrid,
  type StatusCell,
} from "./protocolCard.ts";
import { axisStatus, occupancyStatus, type AxisStatus } from "../protocolStatus.ts";
import { protocolAvailabilityLabel, protocolOutcomeLabel, protocolReceiptStateLabel } from "../protocolLabels.ts";
import { diagnosisCopy } from "../protocolDiagnosis.ts";

/** In-progress plan-form typing, snapshotted before re-render (the
 * sharingView formState precedent); sources live in component state as
 * row objects (the rows are re-created on every render). */
interface PlanFormState {
  friendly: string | null;
  port: string | null;
  ip: string | null;
  image: string | null;
  digest: string | null;
  sources: GerberaSourceSpec[];
}

/** Renders the DLNA(Gerbera) plane into `root`.
 *
 * naslo-mu545 (实例内部化): the plane resolves the provider's registered
 * backend itself and observes it on mount. naslo-gn1de (协议卡): card head
 * = protocol + provider + status badge, a 2×2 status grid, and every form
 * folded away by default. The uid, creation word and identity state never
 * render. */
export function renderGerberaPlane(root: HTMLElement): void {
  let observation: GerberaObservationView | null = null;
  let obsError: Refusal | null = null;
  let observing = false;
  // The backend this plane is observing (INTERNAL uid; never rendered).
  let selectedUid = "";
  let planForm: PlanFormState | null = null;
  let planError: Refusal | null = null;
  let submitting = false;
  let deploying = false;
  let stopping = false;
  let openFolds = new Set<string>();
  // The last write's receipt: state word + the note key it owes.
  interface ReceiptShape {
    state: string;
    noteKey: "protocols.gerbera.deployNote" | "protocols.gerbera.stopNote" | "protocols.receipt.unknownNote" | "protocols.gerbera.restartPending";
    nextDigest: string | null;
  }
  let planReceipt: ReceiptShape | null = null;
  let lifecycleReceipt: ReceiptShape | null = null;
  // Set ONCE when the backend answered an unenveloped 404 (the route is not
  // wired in this deployment). It never clears: a capability absence is a
  // standing fact of this page load, so later renders keep the empty state
  // instead of falling back to a form that can only fail again.
  let surfaceAbsent = false;
  // The provider's registered backends, resolved once per mount (null =
  // still loading). A typed refusal renders verbatim.
  let backends: ProtocolBackend[] | null = null;
  let backendsError: Refusal | null = null;
  // Content sources are PICKED from the shared folders this NAS serves
  // (naslo-bag6p): the operator never types a folder uid. null = loading.
  let folderChoices: Folder[] | null = null;
  let folderChoicesError: Refusal | null = null;
  let folderChoicesLoading = false;

  function render(): void {
    openFolds = captureOpenFolds(root);
    // The form snapshot only applies while the form exists in the DOM
    // (null = first render → the defaults, one empty source row).
    planForm = root.querySelector('[data-testid="gerbera-plan-form"]') === null
      ? null
      : {
        friendly: prevValue("gerbera-plan-friendly"),
        port: prevValue("gerbera-plan-port"),
        ip: prevValue("gerbera-plan-ip"),
        image: prevValue("gerbera-plan-image"),
        digest: prevValue("gerbera-plan-digest"),
        sources: currentSources(),
      };
    root.replaceChildren();
    renderPlane();
  }

  function prevValue(testid: string): string | null {
    const node = root.querySelector<HTMLInputElement>(`[data-testid="${testid}"]`);
    return node === null ? null : node.value;
  }

  /** Reads the source rows out of the CURRENT DOM (render() snapshot). */
  function currentSources(): GerberaSourceSpec[] {
    const rows = [...root.querySelectorAll('[data-testid="gerbera-source-row"]')];
    return rows.map((row) => ({
      folderUid: (row.querySelector<HTMLSelectElement | HTMLInputElement>(
        '[data-testid="gerbera-source-folder"]')?.value ?? "").trim(),
      name: (row.querySelector<HTMLInputElement>('[data-testid="gerbera-source-name"]')?.value ?? "").trim(),
    }));
  }

  function renderPlane(): void {
    const card = protocolCard("gerbera");
    const { head, providerSlot, badgeSlot } = protocolCardHead(
      "gerbera", "protocols.gerbera.title", t("protocols.gerbera.title"));
    card.append(head);
    // One short line: what this card serves.
    card.append(el("p", { class: "settings-scope", "data-testid": "gerbera-source",
      "data-i18n": "protocols.gerbera.source" }, t("protocols.gerbera.source")));

    if (surfaceAbsent) {
      renderSurfaceAbsent(card);
      root.append(card);
      return;
    }

    if (backendsError !== null) {
      providerSlot.append(errorBox("gerbera-backends-error", backendsError));
      badgeSlot.append(statusBadge("gerbera-status-badge", "error"));
      root.append(card);
      return;
    }
    if (backends === null) {
      providerSlot.append(el("p", { class: "settings-empty", "data-testid": "gerbera-loading",
        "data-i18n": "settings.common.loading" }, t("settings.common.loading")));
      root.append(card);
      return;
    }
    if (backends.length === 0) {
      // No registered DLNA backend in this deployment: the honest
      // capability empty state, never a form that can only fail.
      renderSurfaceAbsent(card);
      root.append(card);
      return;
    }

    const provider = backendChoiceNode("gerbera", backends, selectedUid,
      (uid) => void observeInstance(uid));
    if (provider !== null) providerSlot.append(provider);

    const cells = observation === null ? null : observationCells(observation);
    badgeSlot.append(statusBadge("gerbera-status-badge",
      cells === null ? "pending" : combineTones(cells.map((c) => c.tone))));

    if (obsError !== null) card.append(errorBox("gerbera-obs-error", obsError));
    if (observation === null) {
      if (obsError === null) {
        card.append(el("p", { class: "settings-empty", "data-testid": "gerbera-observing",
          "data-i18n": "settings.common.loading" }, t("settings.common.loading")));
      }
      root.append(card);
      return;
    }

    card.append(statusGrid("gerbera", cells ?? []));

    if (observation.planPersisted) {
      const config = cardFold("gerbera", "config", "protocols.fold.config", openFolds.has("config"));
      renderPlan(config);
      card.append(config);
      card.append(renderTechnicalFold());
    } else {
      // First landing: the configuration is the only actionable thing, but
      // the card still opens on STATE (visual), not on 20 inputs. The fold
      // stays closed; the status grid already says "not set up".
      const config = cardFold("gerbera", "config", "protocols.fold.config", openFolds.has("config"));
      renderPlan(config);
      card.append(config);
      card.append(renderTechnicalFold());
    }

    if (planReceipt !== null) renderPlanReceipt(card, planReceipt, "gerbera-plan-receipt", "gerbera-plan-state", "gerbera-plan-nextdigest", "gerbera-plan-restart");
    if (lifecycleReceipt !== null) renderLifecycleReceipt(card);
    root.append(card);
  }

  /** The capability empty state: this deployment does not serve the
   * protocol face at all, so the page says so instead of offering a form
   * whose every submission can only fail. */
  function renderSurfaceAbsent(card: HTMLElement): void {
    const box = el("div", { class: "settings-empty", "data-testid": "gerbera-unavailable" });
    box.append(
      el("p", { "data-i18n": "protocols.plane.unavailable" }, t("protocols.plane.unavailable")),
      el("p", { "data-i18n": "protocols.plane.unavailable.hint" }, t("protocols.plane.unavailable.hint")),
    );
    card.append(box);
  }

  /** 2×2 status cells (naslo-gn1de). Absent axes say 「未配置」 instead of
   * inventing a verdict; the axis rows with their wire words live in the
   * technical fold. */
  function observationCells(o: GerberaObservationView): StatusCell[] {
    const cells: StatusCell[] = [];
    if (o.face !== undefined) {
      const face = axisStatus(o.face.outcome, undefined);
      cells.push({
        testid: "gerbera-status-face",
        labelKey: "protocols.axis.face",
        label: t("protocols.axis.face"),
        short: face.short,
        detail: face.shown,
        tone: face.tone,
        wire: o.face.outcome,
      });
    }
    cells.push(combinedCell("gerbera-status-config", "protocols.axis.plan", [
      { outcome: o.plan?.outcome, detail: o.plan?.detail },
      { outcome: o.config?.outcome, detail: o.config?.detail },
    ]));
    cells.push(combinedCell("gerbera-status-rendered", "protocols.axis.renderedConfig", [
      {
        outcome: o.renderedPlan?.outcome,
        detail: o.renderedPlan?.diagnosis,
        expected: o.renderedPlan?.expectedDigest,
        observed: o.renderedPlan?.observedDigest,
      },
      {
        outcome: o.renderedConfig?.outcome,
        detail: o.renderedConfig?.diagnosis,
        expected: o.renderedConfig?.expectedDigest,
        observed: o.renderedConfig?.observedDigest,
      },
    ]));
    const occ = occupancyStatus(o.occupancy !== undefined && (o.occupancy.udpOccupied || o.occupancy.tcpOccupied));
    cells.push({
      testid: "gerbera-status-ports",
      labelKey: "protocols.axis.occupancy",
      label: t("protocols.axis.occupancy"),
      short: o.occupancy === undefined ? t("protocols.short.unknown") : occ.short,
      detail: o.occupancy === undefined ? t("protocols.diagnosis.unknown") : occ.shown,
      tone: o.occupancy === undefined ? "pending" : occ.tone,
      wire: o.occupancy === undefined ? "" : (o.occupancy.udpOccupied || o.occupancy.tcpOccupied ? "occupied" : "free"),
    });
    return cells;
  }

  /** One cell standing for several axes: the worst tone wins, and both the
   * short word and the full conclusion come from that axis. */
  function combinedCell(
    testid: string,
    labelKey: CatalogKey,
    axes: ReadonlyArray<{
      outcome: string | undefined;
      detail: string | undefined;
      expected?: string | undefined;
      observed?: string | undefined;
    }>,
  ): StatusCell {
    const present = axes.filter((a): a is typeof a & { outcome: string } => a.outcome !== undefined);
    if (present.length === 0) {
      return {
        testid, labelKey, label: t(labelKey), short: t("protocols.short.notCreated"),
        detail: t("protocols.diagnosis.notCreated"), tone: "unconfigured", wire: "",
      };
    }
    const rank: Record<StatusCell["tone"], number> = { ok: 0, unconfigured: 0, pending: 1, error: 2 };
    let worst: { rank: number; status: AxisStatus; wire: string } | null = null;
    for (const axis of present) {
      const status = axisStatus(axis.outcome, axis.detail, { expected: axis.expected, observed: axis.observed });
      const r = rank[status.tone];
      if (worst === null || r > worst.rank) worst = { rank: r, status, wire: axis.outcome };
    }
    const decided = worst!;
    return {
      testid, labelKey, label: t(labelKey), short: decided.status.short,
      detail: decided.status.shown, tone: decided.status.tone, wire: decided.wire,
    };
  }

  /** The technical fold: the observation fact panel (availability, face,
   * axes, container, occupancy) with every backend detail + digest folded. */
  function renderTechnicalFold(): HTMLElement {
    const fold = cardFold("gerbera", "technical", "protocols.technicalDetails", openFolds.has("technical"));
    const o = observation!;
    const panel = factPanel("gerbera", t("protocols.plane.observation"), "protocols.plane.observation");
    const availabilityWord = o.availability ?? "";
    panel.append(factRow("gerbera-availability-row", t("protocols.plane.availability"),
      protocolAvailabilityLabel(availabilityWord), availabilityWord,
      { valueTestid: "gerbera-availability", labelKey: "protocols.plane.availability" }));

    if (!o.planPersisted) {
      // First-landing pending: the honest absence + the server's detail.
      panel.append(el("p", { class: "settings-mono", "data-testid": "gerbera-notpersisted" }, o.detail ?? ""));
      fold.append(panel);
      return fold;
    }

    if (o.face !== undefined) {
      // The face probe is one evidence row: its outcome word is the value,
      // the observed identity facts ride in the same value cell (they are
      // details OF that observation, not sibling columns).
      // naslo-g30og: the axis label reads in user language (the raw field
      // name was "face"); the observed identity pins stay verbatim evidence.
      const faceFacts: string[] = [`${t("protocols.axis.face")}: ${protocolOutcomeLabel(o.face.outcome)}`];
      if (o.face.observedFriendlyName !== undefined) {
        faceFacts.push(`observedFriendlyName=${o.face.observedFriendlyName}`);
      }
      if (o.face.observedUDN !== undefined) {
        faceFacts.push(`observedUDN=${o.face.observedUDN}`);
      }
      panel.append(factRow("gerbera-face-panel", "face", faceFacts.join(" · "), o.face.outcome,
        { valueTestid: "gerbera-face" }));
    }

    // Evidence axes (naslo-lv9gv): user-word labels, humanized values; the
    // backend's English detail + digests ride the collapsed technical fold.
    if (o.plan !== undefined) {
      panel.append(axisRow("gerbera-axis-plan", "protocols.axis.plan", o.plan.outcome, o.plan.detail));
    }
    if (o.config !== undefined) {
      panel.append(axisRow("gerbera-axis-config", "protocols.axis.config", o.config.outcome, o.config.detail));
    }
    if (o.renderedPlan !== undefined) {
      panel.append(axisRow("gerbera-axis-renderedPlan", "protocols.axis.renderedConfig", o.renderedPlan.outcome,
        o.renderedPlan.diagnosis, { expected: o.renderedPlan.expectedDigest, observed: o.renderedPlan.observedDigest }));
    }
    if (o.renderedConfig !== undefined) {
      panel.append(axisRow("gerbera-axis-renderedConfig", "protocols.axis.renderedConfig", o.renderedConfig.outcome,
        o.renderedConfig.diagnosis, { expected: o.renderedConfig.expectedDigest, observed: o.renderedConfig.observedDigest }));
    }

    if (o.container !== undefined) {
      const c = o.container;
      panel.append(factRow("gerbera-container", t("protocols.gerbera.container"),
        c.status === undefined || c.status === ""
          ? t(c.running ? "protocols.word.running" : "protocols.word.stopped")
          : c.status, "",
        {
          valueTestid: "gerbera-container-status",
          labelKey: "protocols.gerbera.container",
          attrs: { "data-present": String(c.present), "data-running": String(c.running) },
        }));
    }
    if (o.occupancy !== undefined) {
      const occ = o.occupancy;
      // The raw port-holder dump is evidence, not product copy: the regular
      // view says whether the ports are free, the raw lists fold away.
      const occupied = occ.udpOccupied || occ.tcpOccupied;
      const raw = [
        `udpOccupied=${occ.udpOccupied}${occ.udpHolders !== undefined ? `(${occ.udpHolders.join(",")})` : ""}`,
        `tcpOccupied=${occ.tcpOccupied}${occ.tcpHolders !== undefined ? `(${occ.tcpHolders.join(",")})` : ""}`,
      ];
      panel.append(factRow("gerbera-occupancy", t("protocols.axis.occupancy"),
        t(occupied ? "protocols.diagnosis.portsTaken" : "protocols.diagnosis.portsFree"), "",
        { valueTestid: "gerbera-occupancy-words", labelKey: "protocols.axis.occupancy", technical: raw }));
    }
    if (o.detail !== undefined && o.detail !== "") {
      // The observation-level detail is raw backend prose — fold it.
      const detailFold = el("details", { class: "settings-advanced", "data-testid": "gerbera-obs-detail" });
      detailFold.append(el("summary", { "data-i18n": "protocols.technicalDetails" }, t("protocols.technicalDetails")));
      detailFold.append(el("div", { class: "settings-mono settings-technical-line" }, o.detail));
      panel.append(detailFold);
    }
    fold.append(panel);
    return fold;
  }

  /** One evidence axis: localized label key + humanized value; the raw
   * backend detail and digest pair stay in the collapsed technical fold. */
  function axisRow(
    testid: string,
    labelKey: CatalogKey,
    outcome: string,
    detail: string | undefined,
    digests?: { expected?: string | undefined; observed?: string | undefined },
  ): HTMLElement {
    const copy = diagnosisCopy(outcome, detail, digests);
    return factRow(testid, t(labelKey), copy.shown, outcome,
      { labelKey, technical: copy.technical });
  }

  function renderPlan(card: HTMLElement): void {
    const o = observation!;
    const box = el("div", { class: "settings-subsection", "data-testid": "gerbera-plan" });
    // The scope details that used to sit on the card face stay available
    // where they matter (the configuration form) and out of the default
    // view (naslo-lonbb): access limit + the Docker requirement.
    box.append(el("p", { class: "settings-scope", "data-testid": "gerbera-scope-note",
      "data-i18n": "protocols.gerbera.scopeNote" }, t("protocols.gerbera.scopeNote")));

    const form = el("form", { class: "settings-form", "data-testid": "gerbera-plan-form" });
    const friendly = el("input", { type: "text", "data-testid": "gerbera-plan-friendly", autocomplete: "off" });
    friendly.setAttribute("aria-label", t("protocols.gerbera.friendlyName"));
    friendly.value = planForm?.friendly ?? "";
    const port = el("input", { type: "number", "data-testid": "gerbera-plan-port", autocomplete: "off" });
    port.setAttribute("aria-label", t("protocols.gerbera.port"));
    port.value = planForm?.port ?? "";
    const ip = el("input", { type: "text", "data-testid": "gerbera-plan-ip", autocomplete: "off" });
    ip.setAttribute("aria-label", t("protocols.gerbera.ip"));
    ip.value = planForm?.ip ?? "";
    const image = el("input", { type: "text", "data-testid": "gerbera-plan-image", autocomplete: "off" });
    image.setAttribute("aria-label", t("protocols.gerbera.image"));
    image.value = planForm?.image ?? "";
    // The baseline seam: prefilled from the last read-back planDigest
    // (empty = first landing).
    const digest = el("input", { type: "text", "data-testid": "gerbera-plan-digest", autocomplete: "off" });
    digest.setAttribute("aria-label", t("protocols.gerbera.expectedDigest"));
    digest.value = planForm?.digest ?? (o.planDigest ?? "");

    const sourcesBox = el("div", { class: "settings-stack", "data-testid": "gerbera-sources" });
    sourcesBox.append(el("span", { class: "settings-fieldlabel", "data-i18n": "protocols.gerbera.sources" },
      t("protocols.gerbera.sources")));
    const rows = planForm?.sources ?? [{ folderUid: "", name: "" }];
    for (const s of rows) {
      sourcesBox.append(sourceRow(s.folderUid, s.name));
    }
    const add = el("button", { type: "button", class: "settings-action",
      "data-testid": "gerbera-source-add", "data-i18n": "protocols.gerbera.sourceAdd" },
    t("protocols.gerbera.sourceAdd"));
    add.addEventListener("click", () => {
      sourcesBox.append(sourceRow("", ""));
    });
    sourcesBox.append(add);

    const submit = el("button", { type: "submit", class: "settings-action settings-action-primary",
      "data-testid": "gerbera-plan-submit" },
    submitting ? t("protocols.gerbera.submitting") : t("protocols.gerbera.submit"));
    submit.disabled = submitting;
    form.append(
      labeled(t("protocols.gerbera.friendlyName"), friendly),
      labeled(t("protocols.gerbera.port"), port),
      labeled(t("protocols.gerbera.ip"), ip),
      labeled(t("protocols.gerbera.image"), image),
      labeled(t("protocols.gerbera.expectedDigest"), digest),
      sourcesBox,
      submit,
    );
    form.addEventListener("submit", (ev) => {
      ev.preventDefault();
      void submitPlan();
    });
    box.append(form);
    if (planError !== null) box.append(errorBox("gerbera-plan-error", planError));
    if (folderChoicesError !== null) box.append(errorBox("gerbera-sources-error", folderChoicesError));
    if (folderChoices === null && folderChoicesError === null && !folderChoicesLoading) {
      folderChoicesLoading = true;
      void loadFolderChoices().then((loaded) => {
        folderChoices = loaded;
        folderChoicesLoading = false;
        render();
      }).catch((e: unknown) => {
        folderChoicesError = refuseOf(e);
        folderChoicesLoading = false;
        render();
      });
    }

    // VERB CONDITIONAL RENDERING: deploy needs a persisted plan
    // generation; stop needs a container to remove.
    if (o.planPersisted) {
      const deploy = el("button", { type: "button", class: "settings-action settings-action-primary",
        "data-testid": "gerbera-deploy" },
      deploying ? t("protocols.gerbera.deploying") : t("protocols.gerbera.deploy"));
      deploy.disabled = deploying;
      deploy.addEventListener("click", () => void deployContainer());
      box.append(deploy);
    }
    if (o.container?.present === true) {
      const stop = el("button", { type: "button", class: "settings-action settings-action-danger",
        "data-testid": "gerbera-stop" },
      stopping ? t("protocols.gerbera.stopping") : t("protocols.gerbera.stop"));
      stop.disabled = stopping;
      stop.addEventListener("click", () => void stopContainer());
      box.append(stop);
    }
    card.append(box);
  }

  function sourceRow(folderUid: string, name: string): HTMLElement {
    const row = el("div", { class: "settings-form", "data-testid": "gerbera-source-row" });
    // A shared folder is picked BY NAME; the uid stays the option's value.
    const folder = el("select", { "data-testid": "gerbera-source-folder" });
    folder.setAttribute("aria-label", t("protocols.gerbera.sourceFolder"));
    folder.append(el("option", { value: "" }, t("protocols.gerbera.sourcePick")));
    const choices = folderChoices ?? [];
    for (const f of choices) folder.append(el("option", { value: f.uid }, f.name));
    folder.value = folderUid;
    // A stale uid (folder removed) falls back to the honest empty pick.
    if (folder.value !== folderUid) folder.value = "";
    const seg = el("input", { type: "text", "data-testid": "gerbera-source-name", autocomplete: "off" });
    seg.setAttribute("aria-label", t("protocols.gerbera.sourceName"));
    seg.value = name;
    const remove = el("button", { type: "button", class: "settings-action settings-action-danger",
      "data-testid": "gerbera-source-remove", "data-i18n": "protocols.gerbera.sourceRemove" },
    t("protocols.gerbera.sourceRemove"));
    remove.addEventListener("click", () => {
      row.remove();
    });
    // Visible labels (naslo-lonbb): a bare input per row told the operator
    // nothing about what to type.
    row.append(
      labeled(t("protocols.gerbera.sourceFolder"), folder),
      labeled(t("protocols.gerbera.sourceName"), seg),
      remove,
    );
    return row;
  }

  function labeled(label: string, input: HTMLElement): HTMLElement {
    const wrap = el("label", { class: "settings-label" }, label);
    wrap.append(input);
    return wrap;
  }

  function receiptNoteKey(state: string): ReceiptShape["noteKey"] {
    if (state === "unknown") return "protocols.receipt.unknownNote";
    return "protocols.gerbera.restartPending";
  }

  function renderPlanReceipt(
    card: HTMLElement,
    receipt: ReceiptShape,
    receiptTestid: string,
    stateTestid: string,
    digestTestid: string,
    noteTestid: string,
  ): void {
    const panel = el("div", { class: "settings-factlist", "data-testid": receiptTestid,
      "data-state": receipt.state });
    panel.append(el("h5", { "data-i18n": "protocols.gerbera.receiptTitle" }, t("protocols.gerbera.receiptTitle")));
    panel.append(factRow(`${receiptTestid}-state-row`, t("protocols.receipt.state"),
      protocolReceiptStateLabel(receipt.state),
      receipt.state, { valueTestid: stateTestid, labelKey: "protocols.receipt.state" }));
    if (receipt.nextDigest !== null && receipt.nextDigest !== "") {
      panel.append(factRow(`${receiptTestid}-nextdigest-row`, t("protocols.receipt.nextDigest"),
        receipt.nextDigest, "", { valueTestid: digestTestid, labelKey: "protocols.receipt.nextDigest" }));
    }
    panel.append(el("p", { class: "settings-scope", "data-testid": noteTestid, "data-i18n": receipt.noteKey },
      t(receipt.noteKey)));
    card.append(panel);
  }

  function renderLifecycleReceipt(card: HTMLElement): void {
    const receipt = lifecycleReceipt!;
    const panel = el("div", { class: "settings-factlist", "data-testid": "gerbera-lifecycle-receipt",
      "data-state": receipt.state });
    panel.append(factRow("gerbera-lifecycle-state-row", t("protocols.receipt.state"),
      protocolReceiptStateLabel(receipt.state),
      receipt.state, { valueTestid: "gerbera-lifecycle-state", labelKey: "protocols.receipt.state" }));
    panel.append(el("p", { class: "settings-scope", "data-testid": "gerbera-lifecycle-note",
      "data-i18n": receipt.noteKey }, t(receipt.noteKey)));
    card.append(panel);
  }

  /** Every shared folder this NAS serves, across all roots (the content
   * sources the operator can pick by name). One typed refusal renders
   * verbatim; nothing is invented. */
  async function loadFolderChoices(): Promise<Folder[]> {
    const { roots } = await listRoots();
    const pages = await Promise.all(roots.map((r) => listRootFolders(r.uid)));
    return pages.flatMap((page) => page.folders);
  }

  /* --- data ------------------------------------------------------------- */
  async function observeInstance(uid: string): Promise<void> {
    if (observing || uid === "") return;
    observing = true;
    obsError = null;
    selectedUid = uid;
    render();
    try {
      observation = await getGerberaObservation(uid);
      observing = false;
      planReceipt = null;
      lifecycleReceipt = null;
      render();
    } catch (e) {
      observing = false;
      if (isSurfaceAbsent(e)) {
        // Route absent (no envelope): the face is not part of this
        // deployment. Switch the plane to the capability empty state and
        // keep it there — no automatic retry, no form.
        surfaceAbsent = true;
        observation = null;
        obsError = null;
        planReceipt = null;
        lifecycleReceipt = null;
        render();
        return;
      }
      obsError = refuseOf(e);
      render();
    }
  }

  async function submitPlan(): Promise<void> {
    if (submitting || selectedUid === "") return;
    // Read the LIVE form at submit time (the snapshot is only for
    // preserving typing across re-renders; the submit always speaks for
    // the DOM the user is looking at).
    const value = (testid: string): string =>
      root.querySelector<HTMLInputElement>(`[data-testid="${testid}"]`)?.value ?? "";
    const portValue = Number.parseInt(value("gerbera-plan-port"), 10);
    const sources = root.querySelector('[data-testid="gerbera-sources"]') === null
      ? []
      : currentSources();
    const request: GerberaPlanRequest = {
      expectedPlanDigest: value("gerbera-plan-digest"),
      friendlyName: value("gerbera-plan-friendly"),
      port: Number.isNaN(portValue) ? 0 : portValue,
      image: value("gerbera-plan-image"),
      sources: sources.filter((s) => s.folderUid !== "" && s.name !== ""),
    };
    const ip = value("gerbera-plan-ip").trim();
    if (ip !== "") request.ip = ip;
    submitting = true;
    planError = null;
    render();
    try {
      const view = await applyGerberaPlan(selectedUid, request);
      submitting = false;
      planReceipt = {
        state: view.state,
        noteKey: receiptNoteKey(view.state),
        nextDigest: view.planDigest ?? null,
      };
      await reobserve();
    } catch (e) {
      submitting = false;
      planError = refuseOf(e);
      render();
    }
  }

  async function deployContainer(): Promise<void> {
    if (deploying || selectedUid === "") return;
    const ok = await confirmDialog({
      tier: "normal",
      titleKey: "confirm.normal.title",
      message: t("protocols.gerbera.deployConfirm"),
    });
    if (!ok) return;
    deploying = true;
    planError = null;
    render();
    try {
      const view = await deployGerbera(selectedUid);
      deploying = false;
      lifecycleReceipt = {
        state: view.state,
        noteKey: view.state === "unknown" ? "protocols.receipt.unknownNote" : "protocols.gerbera.deployNote",
        nextDigest: null,
      };
      await reobserve();
    } catch (e) {
      deploying = false;
      planError = refuseOf(e);
      render();
    }
  }

  async function stopContainer(): Promise<void> {
    if (stopping || selectedUid === "") return;
    const ok = await confirmDialog({
      tier: "normal",
      titleKey: "confirm.normal.title",
      message: t("protocols.gerbera.stopConfirm"),
    });
    if (!ok) return;
    stopping = true;
    planError = null;
    render();
    try {
      const view = await stopGerbera(selectedUid);
      stopping = false;
      lifecycleReceipt = {
        state: view.state,
        noteKey: view.state === "unknown" ? "protocols.receipt.unknownNote" : "protocols.gerbera.stopNote",
        nextDigest: null,
      };
      await reobserve();
    } catch (e) {
      stopping = false;
      planError = refuseOf(e);
      render();
    }
  }

  /** 写后必观察: the fresh observation is what the plane renders next (and
   * its planDigest becomes the next baseline prefill). */
  async function reobserve(): Promise<void> {
    try {
      observation = await getGerberaObservation(selectedUid);
      obsError = null;
    } catch (e) {
      obsError = refuseOf(e);
    }
    render();
  }

  render();
  // The provider's registered backends resolve once per mount (the
  // registry's provider word for the DLNA backend is "gerbera"); the
  // first backend is observed immediately — no operator input.
  void loadProtocolBackends("gerbera").then(({ backends: loaded, surfaceAbsent: absent }) => {
    if (absent) {
      surfaceAbsent = true;
      render();
      return;
    }
    backends = loaded;
    render();
    if (loaded.length > 0) void observeInstance(loaded[0]!.uid);
  }).catch((e: unknown) => {
    backendsError = refuseOf(e);
    render();
  });
}
