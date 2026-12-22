/* Management actions require NAS Admin. Observations and receipts preserve
 * their independent evidence and three-state results. */
import { t } from "../../i18n.ts";
import {
  getS3GatewayObservation,
  applyS3GatewayPlan,
  S3GATEWAY_ACTIONS,
  S3GATEWAY_METADATA,
  type S3GatewayObservationView,
  type S3GatewayPlanRequest,
  type S3GatewayBucket,
} from "../../api/s3gateway.ts";
import { el } from "../../ui/dom.ts";
import { errorBox, refuseOf, type Refusal } from "../../ui/refusal.ts";
import { isSurfaceAbsent } from "../../api/managerPlane.ts";
import {
  backendChoiceNode,
  loadProtocolBackends,
  type ProtocolBackend,
} from "./instancePicker.ts";
import { factPanel, factRow, tableFlow } from "./planeChrome.ts";
import {
  captureOpenFolds,
  cardFold,
  combineTones,
  protocolCard,
  protocolCardHead,
  statusBadge,
  statusGrid,
  type StatusCell,
  type StatusTone,
} from "./protocolCard.ts";
import { axisStatus } from "../protocolStatus.ts";
import {
  protocolAvailabilityLabel,
  protocolPolicyLabel,
  protocolVerdictLabel,
  protocolReceiptStateLabel,
} from "../protocolLabels.ts";
import { diagnosisCopy } from "../protocolDiagnosis.ts";

/** In-progress plan-form typing, snapshotted before re-render. Secrets
 * are deliberately NOT part of the snapshot (a re-render never
 * round-trips a secret through component state). Buckets/grants live as
 * row objects re-read from the DOM on each render. */
interface PlanFormState {
  address: string | null;
  port: string | null;
  region: string | null;
  healthPath: string | null;
  sidecarDir: string | null;
  versioningDir: string | null;
  certPath: string | null;
  keyPath: string | null;
  digest: string | null;
  buckets: S3GatewayBucket[];
}

interface ReceiptShape {
  state: string;
  addr: string | null;
  nextDigest: string | null;
}

/** Renders the S3 gateway plane into `root`.
 *
 * naslo-mu545 (实例内部化): the plane resolves the provider's registered
 * backend itself and observes it on mount. naslo-gn1de (协议卡): card head
 * = protocol + provider + status badge, a 2×2 status grid, and the 20+
 * input fields folded away. The uid, creation word and identity state never
 * render. */
export function renderS3GatewayPlane(root: HTMLElement): void {
  let observation: S3GatewayObservationView | null = null;
  let obsError: Refusal | null = null;
  let observing = false;
  // The backend this plane is observing (INTERNAL uid; never rendered).
  let selectedUid = "";
  let planForm: PlanFormState | null = null;
  let planError: Refusal | null = null;
  let submitting = false;
  let receipt: ReceiptShape | null = null;
  let openFolds = new Set<string>();
  // Set ONCE when the backend answered an unenveloped 404 (the route is not
  // wired in this deployment). It never clears: a capability absence is a
  // standing fact of this page load, so later renders keep the empty state
  // instead of falling back to a form that can only fail again.
  let surfaceAbsent = false;
  // The provider's registered backends, resolved once per mount (null =
  // still loading). A typed refusal renders verbatim.
  let backends: ProtocolBackend[] | null = null;
  let backendsError: Refusal | null = null;

  function render(): void {
    openFolds = captureOpenFolds(root);
    // The form snapshot only applies while the form exists in the DOM
    // (null = first render → the defaults, one empty bucket row with one
    // empty grant row).
    planForm = root.querySelector('[data-testid="s3gateway-plan-form"]') === null
      ? null
      : {
        address: prevValue("s3gateway-plan-endpoint-address"),
        port: prevValue("s3gateway-plan-endpoint-port"),
        region: prevValue("s3gateway-plan-region"),
        healthPath: prevValue("s3gateway-plan-healthpath"),
        sidecarDir: prevValue("s3gateway-plan-sidecardir"),
        versioningDir: prevValue("s3gateway-plan-versioningdir"),
        certPath: prevValue("s3gateway-plan-cert"),
        keyPath: prevValue("s3gateway-plan-key"),
        digest: prevValue("s3gateway-plan-digest"),
        buckets: currentBuckets(),
      };
    root.replaceChildren();
    renderPlane();
  }

  function prevValue(testid: string): string | null {
    const node = root.querySelector<HTMLInputElement>(`[data-testid="${testid}"]`);
    return node === null ? null : node.value;
  }

  function currentBuckets(): S3GatewayBucket[] {
    const rows = [...root.querySelectorAll('[data-testid="s3gateway-bucket-row"]')];
    return rows.map((row) => {
      const grantRows = [...row.querySelectorAll('[data-testid="s3gateway-grant-row"]')];
      const grants = grantRows
        .map((grow) => {
          const account =
            grow.querySelector<HTMLInputElement>('[data-testid="s3gateway-grant-account"]')?.value ?? "";
          const actions = [
            ...grow.querySelectorAll<HTMLInputElement>('[data-testid="s3gateway-grant-action"]'),
          ]
            .filter((box) => box.checked)
            .map((box) => box.value);
          return { account: account.trim(), actions };
        })
        .filter((g) => g.account !== "");
      return { name: (row.querySelector<HTMLInputElement>('[data-testid="s3gateway-bucket-name"]')?.value ?? "").trim(), grants };
    });
  }

  function renderPlane(): void {
    const card = protocolCard("s3gateway");
    const { head, providerSlot, badgeSlot } = protocolCardHead(
      "s3gateway", "protocols.s3gateway.title", t("protocols.s3gateway.title"));
    card.append(head);
    // One short line: what this card serves, plus the structural plan-only
    // boundary (the plane has NO lifecycle controls to render, ever).
    card.append(el("p", { class: "settings-scope", "data-testid": "s3gateway-source",
      "data-i18n": "protocols.s3gateway.source" }, t("protocols.s3gateway.source")));
    card.append(el("p", { class: "settings-scope", "data-testid": "s3gateway-planonly",
      "data-i18n": "protocols.s3gateway.planOnly" }, t("protocols.s3gateway.planOnly")));

    if (surfaceAbsent) {
      renderSurfaceAbsent(card);
      root.append(card);
      return;
    }

    if (backendsError !== null) {
      providerSlot.append(errorBox("s3gateway-backends-error", backendsError));
      badgeSlot.append(statusBadge("s3gateway-status-badge", "error"));
      root.append(card);
      return;
    }
    if (backends === null) {
      providerSlot.append(el("p", { class: "settings-empty", "data-testid": "s3gateway-loading",
        "data-i18n": "settings.common.loading" }, t("settings.common.loading")));
      root.append(card);
      return;
    }
    if (backends.length === 0) {
      // No registered S3 gateway backend in this deployment: the honest
      // capability empty state, never a form that can only fail.
      renderSurfaceAbsent(card);
      root.append(card);
      return;
    }

    const provider = backendChoiceNode("s3gateway", backends, selectedUid,
      (uid) => void observeInstance(uid));
    if (provider !== null) providerSlot.append(provider);

    const cells = observation === null ? null : observationCells(observation);
    badgeSlot.append(statusBadge("s3gateway-status-badge",
      cells === null ? "pending" : combineTones(cells.map((c) => c.tone))));

    if (obsError !== null) card.append(errorBox("s3gateway-obs-error", obsError));
    if (observation === null) {
      if (obsError === null) {
        card.append(el("p", { class: "settings-empty", "data-testid": "s3gateway-observing",
          "data-i18n": "settings.common.loading" }, t("settings.common.loading")));
      }
      root.append(card);
      return;
    }

    card.append(statusGrid("s3gateway", cells ?? []));

    if (observation.planPersisted) {
      const config = cardFold("s3gateway", "config", "protocols.fold.config", openFolds.has("config"));
      renderPlan(config);
      card.append(config);
      card.append(renderTechnicalFold());
    } else {
      // First landing: the configuration is the only actionable thing, but
      // the card still opens on STATE (visual), not on 20 inputs. The fold
      // stays closed; the status grid already says "not set up".
      const config = cardFold("s3gateway", "config", "protocols.fold.config", openFolds.has("config"));
      renderPlan(config);
      card.append(config);
      card.append(renderTechnicalFold());
    }

    if (receipt !== null) renderReceipt(card);
    root.append(card);
  }

  /** The capability empty state: this deployment does not serve the
   * protocol face at all, so the page says so instead of offering a form
   * whose every submission can only fail. */
  function renderSurfaceAbsent(card: HTMLElement): void {
    const box = el("div", { class: "settings-empty", "data-testid": "s3gateway-unavailable" });
    box.append(
      el("p", { "data-i18n": "protocols.plane.unavailable" }, t("protocols.plane.unavailable")),
      el("p", { "data-i18n": "protocols.plane.unavailable.hint" }, t("protocols.plane.unavailable.hint")),
    );
    card.append(box);
  }

  /** 2×2 status cells (naslo-gn1de): reachability, protocol face, config
   * byte identity, bucket probes. The evidence rows with their wire words
   * and per-bucket tables live in the technical fold. */
  function observationCells(o: S3GatewayObservationView): StatusCell[] {
    const ev = o.evidence;
    if (ev === undefined) {
      return [{
        testid: "s3gateway-status-config",
        labelKey: "protocols.axis.config",
        label: t("protocols.axis.config"),
        short: t("protocols.short.notCreated"),
        detail: t("protocols.diagnosis.notCreated"),
        tone: "unconfigured",
        wire: "",
      }];
    }
    const cells: StatusCell[] = [];
    // L1 reachability.
    cells.push(ev.reachability === undefined
      ? missingCell("s3gateway-status-reachability", "protocols.axis.reachability")
      : cell("s3gateway-status-reachability", "protocols.axis.reachability",
        ev.reachability.outcome, ev.reachability.detail));
    // L2 protocol face.
    cells.push(ev.face === undefined
      ? missingCell("s3gateway-status-face", "protocols.axis.face")
      : cell("s3gateway-status-face", "protocols.axis.face", ev.face.outcome, ev.face.detail));
    // L3 config byte identity.
    cells.push(ev.plan === undefined
      ? missingCell("s3gateway-status-config", "protocols.axis.config")
      : cell("s3gateway-status-config", "protocols.axis.config", ev.plan.outcome, ev.plan.diagnosis,
        { expected: ev.plan.expectedDigest, observed: ev.plan.observedDigest }));
    // Bucket probes summary (the per-bucket rows stay in the technical fold).
    cells.push(probeCell(ev.face?.probes));
    return cells;
  }

  function missingCell(testid: string, labelKey: StatusCell["labelKey"]): StatusCell {
    return {
      testid, labelKey, label: t(labelKey),
      short: t("protocols.short.notCreated"), detail: t("protocols.diagnosis.notCreated"),
      tone: "unconfigured", wire: "",
    };
  }

  /** Per-bucket probe roll-up: any negative → error, any undecided →
   * pending, otherwise ok. No probes = unconfigured (nothing declared). */
  function probeCell(probes: { verdict: string }[] | undefined): StatusCell {
    const labelKey = "protocols.s3gateway.buckets";
    if (probes === undefined || probes.length === 0) {
      return {
        testid: "s3gateway-status-buckets", labelKey, label: t(labelKey),
        short: t("protocols.short.notCreated"), detail: t("protocols.diagnosis.notCreated"),
        tone: "unconfigured", wire: "",
      };
    }
    let tone: StatusTone = "ok";
    let short = t("protocols.short.bucketsOk");
    if (probes.some((p) => p.verdict === "negative")) {
      tone = "error";
      short = t("protocols.short.invalid");
    } else if (probes.some((p) => p.verdict !== "positive")) {
      tone = "pending";
      short = t("protocols.short.unknown");
    }
    return {
      testid: "s3gateway-status-buckets", labelKey, label: t(labelKey), short,
      detail: t("protocols.s3gateway.bucketsCount").replace("{count}", String(probes.length)),
      tone,
      wire: String(probes.length),
    };
  }

  function cell(
    testid: string,
    labelKey: StatusCell["labelKey"],
    outcome: string,
    detail: string | undefined,
    digests?: { expected?: string | undefined; observed?: string | undefined },
  ): StatusCell {
    const status = axisStatus(outcome, detail, digests);
    return {
      testid, labelKey, label: t(labelKey), short: status.short,
      detail: status.shown, tone: status.tone, wire: outcome,
    };
  }

  /** The technical fold: the evidence fact panel with the per-bucket probe
   * table, each row carrying its wire word and vendored detail. */
  function renderTechnicalFold(): HTMLElement {
    const fold = cardFold("s3gateway", "technical", "protocols.technicalDetails", openFolds.has("technical"));
    const o = observation!;
    const panel = factPanel("s3gateway", t("protocols.plane.observation"), "protocols.plane.observation");
    const availabilityWord = o.evidence?.availability ?? "";
    panel.append(factRow("s3gateway-availability-row", t("protocols.plane.availability"),
      protocolAvailabilityLabel(availabilityWord), availabilityWord,
      { valueTestid: "s3gateway-availability", labelKey: "protocols.plane.availability" }));

    if (!o.planPersisted) {
      // First-landing pending: the honest absence + the server's detail.
      panel.append(el("p", { class: "settings-mono", "data-testid": "s3gateway-notpersisted" }, o.detail ?? ""));
      fold.append(panel);
      return fold;
    }
    const ev = o.evidence;
    if (ev === undefined) {
      fold.append(panel);
      return fold;
    }

    if (ev.reachability !== undefined) {
      const copy = diagnosisCopy(ev.reachability.outcome, ev.reachability.detail);
      panel.append(factRow("s3gateway-reachability-panel", t("protocols.axis.reachability"),
        copy.shown, ev.reachability.outcome,
        { valueTestid: "s3gateway-reachability", labelKey: "protocols.axis.reachability",
          technical: copy.technical }));
    }
    if (ev.face !== undefined) {
      const copy = diagnosisCopy(ev.face.outcome, ev.face.detail);
      panel.append(factRow("s3gateway-face-panel", t("protocols.axis.face"),
        copy.shown, ev.face.outcome,
        { valueTestid: "s3gateway-face", labelKey: "protocols.axis.face", technical: copy.technical }));
      if (ev.face.probes !== undefined && ev.face.probes.length > 0) {
        const table = el("table", { class: "settings-table", "data-testid": "s3gateway-probes" });
        const thead = el("thead");
        const hr = el("tr");
        // naslo-g30og: column headers read in user language (the raw words
        // were the wire's field names).
        for (const head of [
          ["protocols.s3gateway.col.bucket", "bucket"],
          ["protocols.s3gateway.col.verdict", "verdict"],
          ["protocols.s3gateway.col.policyMatch", "policyMatch"],
        ] as const) {
          hr.append(el("th", { class: "settings-mono", "data-i18n": head[0], "data-word": head[1] }, t(head[0])));
        }
        thead.append(hr);
        table.append(thead);
        const tbody = el("tbody");
        for (const p of ev.face.probes) {
          const tr = el("tr", { class: "settings-row", "data-testid": "s3gateway-probe-row",
            "data-bucket": p.bucket });
          tr.append(
            el("td", { class: "settings-mono" }, p.bucket),
            el("td", { class: "settings-mono", "data-testid": "s3gateway-probe-verdict",
              "data-word": p.verdict }, protocolVerdictLabel(p.verdict)),
            el("td", { class: "settings-mono", "data-testid": "s3gateway-probe-policy",
              "data-word": p.policyMatch,
              ...(p.detail === undefined ? {} : { title: p.detail }) },
            protocolPolicyLabel(p.policyMatch)),
          );
          tbody.append(tr);
        }
        table.append(tbody);
        panel.append(tableFlow(table));
      }
    }
    if (ev.plan !== undefined) {
      // The digest pair is evidence: it folds away; the regular view shows
      // the humanized conclusion.
      const copy = diagnosisCopy(ev.plan.outcome, ev.plan.diagnosis, {
        expected: ev.plan.expectedDigest,
        observed: ev.plan.observedDigest,
      });
      panel.append(factRow("s3gateway-planl3", t("protocols.axis.plan"),
        copy.shown, ev.plan.outcome,
        { labelKey: "protocols.axis.plan", technical: copy.technical }));
    }
    fold.append(panel);
    return fold;
  }

  function renderPlan(card: HTMLElement): void {
    const o = observation!;
    const box = el("div", { class: "settings-subsection", "data-testid": "s3gateway-plan" });
    // The full lifecycle/permission facts the card face used to spell out
    // live here (naslo-lonbb): the default view keeps one phrase, the fold
    // keeps the explanation next to the form it describes.
    box.append(el("p", { class: "settings-scope", "data-testid": "s3gateway-lifecycle-note",
      "data-i18n": "protocols.s3gateway.lifecycleNote" }, t("protocols.s3gateway.lifecycleNote")));

    const form = el("form", { class: "settings-form", "data-testid": "s3gateway-plan-form" });
    const address = el("input", { type: "text", "data-testid": "s3gateway-plan-endpoint-address", autocomplete: "off" });
    address.setAttribute("aria-label", t("protocols.s3gateway.endpointAddress"));
    address.value = planForm?.address ?? "";
    const port = el("input", { type: "number", "data-testid": "s3gateway-plan-endpoint-port", autocomplete: "off" });
    port.setAttribute("aria-label", t("protocols.s3gateway.endpointPort"));
    port.value = planForm?.port ?? "";
    const trusted = el("input", { type: "checkbox", "data-testid": "s3gateway-plan-endpoint-trusted" });
    trusted.setAttribute("aria-label", t("protocols.s3gateway.endpointTrusted"));
    const region = el("input", { type: "text", "data-testid": "s3gateway-plan-region", autocomplete: "off" });
    region.setAttribute("aria-label", t("protocols.s3gateway.region"));
    region.value = planForm?.region ?? "";
    const healthPath = el("input", { type: "text", "data-testid": "s3gateway-plan-healthpath", autocomplete: "off" });
    healthPath.setAttribute("aria-label", t("protocols.s3gateway.healthPath"));
    healthPath.value = planForm?.healthPath ?? "";
    const metadata = el("select", { "data-testid": "s3gateway-plan-metadata" });
    metadata.setAttribute("aria-label", t("protocols.s3gateway.metadata"));
    for (const m of S3GATEWAY_METADATA) metadata.append(el("option", { value: m }, m));
    const sidecarDir = el("input", { type: "text", "data-testid": "s3gateway-plan-sidecardir", autocomplete: "off" });
    sidecarDir.setAttribute("aria-label", t("protocols.s3gateway.sidecarDir"));
    sidecarDir.value = planForm?.sidecarDir ?? "";
    const readOnly = el("input", { type: "checkbox", "data-testid": "s3gateway-plan-readonly" });
    readOnly.setAttribute("aria-label", t("protocols.s3gateway.readOnly"));
    const bucketLinks = el("input", { type: "checkbox", "data-testid": "s3gateway-plan-bucketlinks" });
    bucketLinks.setAttribute("aria-label", t("protocols.s3gateway.bucketLinks"));
    const versioningDir = el("input", { type: "text", "data-testid": "s3gateway-plan-versioningdir", autocomplete: "off" });
    versioningDir.setAttribute("aria-label", t("protocols.s3gateway.versioningDir"));
    versioningDir.value = planForm?.versioningDir ?? "";
    const certPath = el("input", { type: "text", "data-testid": "s3gateway-plan-cert", autocomplete: "off" });
    certPath.setAttribute("aria-label", t("protocols.s3gateway.certPath"));
    certPath.value = planForm?.certPath ?? "";
    const keyPath = el("input", { type: "text", "data-testid": "s3gateway-plan-key", autocomplete: "off" });
    keyPath.setAttribute("aria-label", t("protocols.s3gateway.keyPath"));
    keyPath.value = planForm?.keyPath ?? "";
    const insecure = el("input", { type: "checkbox", "data-testid": "s3gateway-plan-insecure" });
    insecure.setAttribute("aria-label", t("protocols.s3gateway.probeTLSInsecure"));
    const accessKey = el("input", { type: "password", "data-testid": "s3gateway-plan-accesskey",
      autocomplete: "off" });
    accessKey.setAttribute("aria-label", t("protocols.s3gateway.accessKey"));
    const secretKey = el("input", { type: "password", "data-testid": "s3gateway-plan-secretkey",
      autocomplete: "new-password" });
    secretKey.setAttribute("aria-label", t("protocols.s3gateway.secretKey"));
    const digest = el("input", { type: "text", "data-testid": "s3gateway-plan-digest", autocomplete: "off" });
    digest.setAttribute("aria-label", t("protocols.gerbera.expectedDigest"));
    digest.value = planForm?.digest ?? (o.planDigest ?? "");

    const bucketsBox = el("div", { class: "settings-stack", "data-testid": "s3gateway-buckets" });
    bucketsBox.append(el("span", { class: "settings-fieldlabel", "data-i18n": "protocols.s3gateway.buckets" },
      t("protocols.s3gateway.buckets")));
    const bucketRows = planForm?.buckets ?? [{ name: "", grants: [{ account: "", actions: [] }] }];
    for (const b of bucketRows) {
      bucketsBox.append(bucketRow(b.name, b.grants ?? []));
    }
    const bucketAdd = el("button", { type: "button", class: "settings-action",
      "data-testid": "s3gateway-bucket-add", "data-i18n": "protocols.s3gateway.bucketAdd" },
    t("protocols.s3gateway.bucketAdd"));
    bucketAdd.addEventListener("click", () => {
      bucketsBox.append(bucketRow("", []));
    });
    bucketsBox.append(bucketAdd);

    const submit = el("button", { type: "submit", class: "settings-action settings-action-primary",
      "data-testid": "s3gateway-plan-submit" },
    submitting ? t("protocols.s3gateway.submitting") : t("protocols.s3gateway.submit"));
    submit.disabled = submitting;
    form.append(
      labeled(t("protocols.s3gateway.endpointAddress"), address),
      labeled(t("protocols.s3gateway.endpointPort"), port),
      checkLabeled(t("protocols.s3gateway.endpointTrusted"), trusted),
      labeled(t("protocols.s3gateway.region"), region),
      labeled(t("protocols.s3gateway.healthPath"), healthPath),
      labeled(t("protocols.s3gateway.metadata"), metadata),
      labeled(t("protocols.s3gateway.sidecarDir"), sidecarDir),
      checkLabeled(t("protocols.s3gateway.readOnly"), readOnly),
      checkLabeled(t("protocols.s3gateway.bucketLinks"), bucketLinks),
      labeled(t("protocols.s3gateway.versioningDir"), versioningDir),
      labeled(t("protocols.s3gateway.certPath"), certPath),
      labeled(t("protocols.s3gateway.keyPath"), keyPath),
      checkLabeled(t("protocols.s3gateway.probeTLSInsecure"), insecure),
      labeled(t("protocols.s3gateway.accessKey"), accessKey),
      labeled(t("protocols.s3gateway.secretKey"), secretKey),
      labeled(t("protocols.gerbera.expectedDigest"), digest),
      bucketsBox,
      submit,
    );
    form.addEventListener("submit", (ev) => {
      ev.preventDefault();
      void submitPlan();
    });
    // Root credentials ride THIS request only: one short standing line,
    // inside the fold (never page chrome).
    box.append(el("p", { class: "settings-scope", "data-testid": "s3gateway-roothint",
      "data-i18n": "protocols.s3gateway.rootHint" }, t("protocols.s3gateway.rootHint")));
    box.append(form);
    if (planError !== null) box.append(errorBox("s3gateway-plan-error", planError));
    card.append(box);
  }

  function bucketRow(name: string, grants: Array<{ account: string; actions: string[] }>): HTMLElement {
    const row = el("div", { class: "settings-form", "data-testid": "s3gateway-bucket-row" });
    const nameInput = el("input", { type: "text", "data-testid": "s3gateway-bucket-name", autocomplete: "off" });
    nameInput.setAttribute("aria-label", t("protocols.s3gateway.bucketName"));
    nameInput.value = name;
    // Visible label (naslo-lonbb): the per-row box is not otherwise
    // identifiable — the group caption alone does not say what to type.
    row.append(labeled(t("protocols.s3gateway.bucketName"), nameInput));
    const grantsBox = el("div", { class: "settings-stack", "data-testid": "s3gateway-grants" });
    grantsBox.append(el("span", { class: "settings-fieldlabel", "data-i18n": "protocols.s3gateway.grants" },
      t("protocols.s3gateway.grants")));
    const grantRows = grants.length > 0 ? grants : [{ account: "", actions: [] }];
    for (const g of grantRows) {
      grantsBox.append(grantRow(g.account, g.actions));
    }
    const grantAdd = el("button", { type: "button", class: "settings-action",
      "data-testid": "s3gateway-grant-add", "data-i18n": "protocols.s3gateway.grantAdd" },
    t("protocols.s3gateway.grantAdd"));
    grantAdd.addEventListener("click", () => {
      grantsBox.append(grantRow("", []));
    });
    grantsBox.append(grantAdd);
    row.append(grantsBox);
    const remove = el("button", { type: "button", class: "settings-action settings-action-danger",
      "data-testid": "s3gateway-bucket-remove", "data-i18n": "protocols.s3gateway.bucketRemove" },
    t("protocols.s3gateway.bucketRemove"));
    remove.addEventListener("click", () => {
      row.remove();
    });
    row.append(remove);
    return row;
  }

  function grantRow(account: string, actions: string[]): HTMLElement {
    const row = el("div", { class: "settings-form", "data-testid": "s3gateway-grant-row" });
    const accountInput = el("input", { type: "text", "data-testid": "s3gateway-grant-account", autocomplete: "off" });
    accountInput.setAttribute("aria-label", t("protocols.s3gateway.grantAccount"));
    accountInput.value = account;
    // Visible label (naslo-lonbb): the per-row access-key box had no
    // on-screen hint of its own.
    row.append(labeled(t("protocols.s3gateway.grantAccount"), accountInput));
    // The closed s3: action vocabulary as checkboxes — the wire's own
    // tokens are the labels (never folded to RW/RO).
    for (const action of S3GATEWAY_ACTIONS) {
      const box = el("input", { type: "checkbox", "data-testid": "s3gateway-grant-action", value: action });
      box.setAttribute("aria-label", action);
      box.checked = actions.includes(action);
      row.append(box, el("span", { class: "settings-mono" }, action));
    }
    const remove = el("button", { type: "button", class: "settings-action settings-action-danger",
      "data-testid": "s3gateway-grant-remove", "data-i18n": "protocols.s3gateway.bucketRemove" },
    t("protocols.s3gateway.bucketRemove"));
    remove.addEventListener("click", () => {
      row.remove();
    });
    row.append(remove);
    return row;
  }

  function labeled(label: string, input: HTMLElement): HTMLElement {
    const wrap = el("label", { class: "settings-label" }, label);
    wrap.append(input);
    return wrap;
  }

  function checkLabeled(label: string, box: HTMLInputElement): HTMLElement {
    const wrap = el("label", { class: "settings-label settings-check" }, label);
    wrap.append(box);
    return wrap;
  }

  function renderReceipt(card: HTMLElement): void {
    const r = receipt!;
    const panel = el("div", { class: "settings-factlist", "data-testid": "s3gateway-plan-receipt",
      "data-state": r.state });
    panel.append(el("h5", { "data-i18n": "protocols.s3gateway.receiptTitle" }, t("protocols.s3gateway.receiptTitle")));
    panel.append(factRow("s3gateway-plan-state-row", t("protocols.receipt.state"),
      protocolReceiptStateLabel(r.state), r.state,
      { valueTestid: "s3gateway-plan-state", labelKey: "protocols.receipt.state" }));
    if (r.addr !== null && r.addr !== "") {
      panel.append(factRow("s3gateway-plan-addr-row", t("protocols.receipt.addr"), r.addr, "",
        { valueTestid: "s3gateway-plan-addr", labelKey: "protocols.receipt.addr" }));
    }
    if (r.nextDigest !== null && r.nextDigest !== "") {
      panel.append(factRow("s3gateway-plan-nextdigest-row", t("protocols.receipt.nextDigest"),
        r.nextDigest, "", { valueTestid: "s3gateway-plan-nextdigest", labelKey: "protocols.receipt.nextDigest" }));
    }
    if (r.state === "unknown") {
      panel.append(el("p", { class: "settings-scope", "data-testid": "s3gateway-plan-note",
        "data-i18n": "protocols.receipt.unknownNote" }, t("protocols.receipt.unknownNote")));
    }
    card.append(panel);
  }

  /* --- data ------------------------------------------------------------- */
  async function observeInstance(uid: string): Promise<void> {
    if (observing || uid === "") return;
    observing = true;
    obsError = null;
    selectedUid = uid;
    render();
    try {
      observation = await getS3GatewayObservation(uid);
      observing = false;
      receipt = null;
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
        receipt = null;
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
    // preserving typing across re-renders).
    const value = (testid: string): string =>
      root.querySelector<HTMLInputElement>(`[data-testid="${testid}"]`)?.value ?? "";
    const checked = (testid: string): boolean =>
      root.querySelector<HTMLInputElement>(`[data-testid="${testid}"]`)?.checked ?? false;
    const portValue = Number.parseInt(value("s3gateway-plan-endpoint-port"), 10);
    const buckets = root.querySelector('[data-testid="s3gateway-buckets"]') === null
      ? []
      : currentBuckets();
    const request: S3GatewayPlanRequest = {
      expectedPlanDigest: value("s3gateway-plan-digest"),
      endpoint: { address: value("s3gateway-plan-endpoint-address"), port: Number.isNaN(portValue) ? 0 : portValue },
      region: value("s3gateway-plan-region"),
      metadata: (root.querySelector<HTMLSelectElement>('[data-testid="s3gateway-plan-metadata"]')?.value ??
        "xattr") as S3GatewayPlanRequest["metadata"],
      tls: {},
      buckets: buckets.filter((b) => b.name !== ""),
    };
    // Optional fields stay ABSENT when empty — omitted ≠ empty string.
    if (checked("s3gateway-plan-endpoint-trusted")) request.endpoint.trusted = true;
    const healthPath = value("s3gateway-plan-healthpath").trim();
    if (healthPath !== "") request.healthPath = healthPath;
    const sidecarDir = value("s3gateway-plan-sidecardir").trim();
    if (sidecarDir !== "") request.sidecarDir = sidecarDir;
    if (checked("s3gateway-plan-readonly")) request.readOnly = true;
    if (checked("s3gateway-plan-bucketlinks")) request.bucketLinks = true;
    const versioningDir = value("s3gateway-plan-versioningdir").trim();
    if (versioningDir !== "") request.versioningDir = versioningDir;
    const cert = value("s3gateway-plan-cert").trim();
    const key = value("s3gateway-plan-key").trim();
    if (cert !== "" && key !== "") request.tls = { certPath: cert, keyPath: key };
    if (checked("s3gateway-plan-insecure")) request.probeTLSInsecure = true;
    const accessKey = value("s3gateway-plan-accesskey");
    const secretKey = value("s3gateway-plan-secretkey");
    if (accessKey !== "") request.rootAccessKey = accessKey;
    if (secretKey !== "") request.rootSecretKey = secretKey;

    submitting = true;
    planError = null;
    render();
    try {
      const view = await applyS3GatewayPlan(selectedUid, request);
      submitting = false;
      receipt = { state: view.state, addr: view.addr ?? null, nextDigest: view.planDigest ?? null };
      await reobserve();
    } catch (e) {
      submitting = false;
      planError = refuseOf(e);
      render();
    }
  }

  /** 写后必观察: the fresh observation is what the plane renders next. */
  async function reobserve(): Promise<void> {
    try {
      observation = await getS3GatewayObservation(selectedUid);
      obsError = null;
    } catch (e) {
      obsError = refuseOf(e);
    }
    render();
  }

  render();
  // The provider's registered backends resolve once per mount (the
  // registry's provider word for the S3 gateway backend is "s3gateway");
  // the first backend is observed immediately — no operator input.
  void loadProtocolBackends("s3gateway").then(({ backends: loaded, surfaceAbsent: absent }) => {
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
