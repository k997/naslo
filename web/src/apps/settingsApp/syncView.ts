/*
 * Sync admin view (naslo-8u8d) over api/sync.ts (internal/api/sync.go +
 * sync_endpoints.go + sync_rebaseline.go — the wire contracts; this file
 * only renders).
 *
 * Placement (qna/01 §G11 + G20, architecture.md §11.1): the §8.2 verb
 * family lives inside the ONE Data Protection region — the protection tab
 * mounts this view as its sync block (protectionView.ts holds the host;
 * this view owns that host EXCLUSIVELY, the protocolsApp plane pattern).
 *
 * Honesty contract rendered here:
 *  - wire words are product data: direction/mode/policy words, decision
 *    words, outcome words, capability verdicts, fingerprints, UIDs,
 *    timestamps render VERBATIM; each PINNED judgement word gets one
 *    honest note line next to it (the word is never replaced by it, a
 *    word outside the pin table renders alone — drift stays visible);
 *  - absent facts render their honest absence words (manual job, no
 *    in-flight run) — the wire omits absent facts and this view never
 *    fabricates a zero-value in their place;
 *  - the registry view never shows credential material (the wire shape
 *    has none); the register form's secrets ride THIS request only and
 *    are never re-displayed after a re-render;
 *  - TOFU: the register form demands the operator-observed SHA256:
 *    fingerprint and the standing note says the platform never
 *    blind-adopts a first-connect fingerprint;
 *  - the capabilities probe renders the THREE-STATE verdict verbatim —
 *    CAPABILITIES_PROVEN with its facts + mode gates, the deterministic
 *    ENDPOINT_CAPABILITY_UNSUPPORTED, and ENDPOINT_UNAVAILABLE with its
 *    typed reason word and NO invented facts;
 *  - the deletion-propagation verb exists ONLY on unauthorized
 *    MIRROR_MIRROR rows (honest verb absence elsewhere — the domain
 *    would refuse anything else typed); authorize + rebaseline + endpoint
 *    delete go through the strong confirm gate; rebaseline is the only
 *    way back after HISTORY_UNKNOWN and its note says so; the authorize
 *    confirm grounds on the loaded preview — a TRUNCATED preview with
 *    planned deletions shows the authoritative total in the dialog and
 *    rides the deletionsExpected receipt on the request (naslo-kwppx);
 *  - every management write is NAS-Admin-only (§8.2, naslo-7pn/naslo-t80):
 *    a typed 403 PERMISSION_DENIED renders its message VERBATIM in the
 *    admin-refusal box — never hidden, never retried; all other refusals
 *    render through the shared errorBox (verbatim raw line inside);
 *  - 写后必观察: every write is followed by the re-read that settles it
 *    (register/delete → registry re-read; create → jobs re-read); the
 *    authorize/rebaseline receipts render their own bodies (the original
 *    stamp / the readmission report).
 */
import { t, type CatalogKey } from "../../i18n.ts";
import {
  authorizeSyncDeletion,
  createSyncJob,
  deleteSyncEndpoint,
  getSyncEndpointCapabilities,
  getSyncPreview,
  listSyncConflicts,
  listSyncEndpoints,
  listSyncJobs,
  pauseSyncJob,
  registerSyncEndpoint,
  rebaselineSyncJob,
  resolveSyncConflicts,
  resumeSyncJob,
  runSyncJob,
  SYNC_AUTH_PASSWORD,
  SYNC_AUTH_PRIVATE_KEY,
  SYNC_CONFLICT_FAIL,
  SYNC_DECISION_KEEP_BOTH,
  SYNC_DECISION_KEEP_REMOTE,
  SYNC_DECISION_MANUAL,
  SYNC_DELETE_KEEP_REMOTE,
  SYNC_DELETE_MIRROR,
  SYNC_DIRECTION_ONE_WAY,
  SYNC_DIRECTION_TWO_WAY,
  SYNC_MODE_MIRROR_MIRROR,
  SYNC_MODE_MIRROR_UPDATE,
  SYNC_OUTCOME_FAILED,
  SYNC_OUTCOME_PENDING,
  SYNC_OUTCOME_RESOLVED,
  SYNC_VERDICT_PROVEN,
  SYNC_VERDICT_UNAVAILABLE,
  SYNC_VERDICT_UNSUPPORTED,
  type SyncAuthorizeDeletionResult,
  type SyncConflictSelection,
  type SyncConflictView,
  type SyncEndpointCapabilitiesView,
  type SyncEndpointView,
  type SyncJobSummary,
  type SyncPreview,
  type SyncRebaselineResult,
  type SyncResolveResult,
} from "../../api/sync.ts";
import { isApiError, newIdempotencyKey } from "../../api/client.ts";
import { listSpaces, type StorageSpace } from "../../api/storage.ts";
import { storageManagementLabel } from "../storageLabels.ts";
import { getOperation, operationSettled, transientOperationObserveFailure, type OperationView } from "../../api/operations.ts";
import { el } from "../../ui/dom.ts";
import { errorBox, refuseOf, type Refusal } from "../../ui/refusal.ts";
import { confirmDialog } from "../../ui/confirm.ts";
import { pageHeader } from "../../ui/pageHeader.ts";
import { skeleton } from "../../ui/skeleton.ts";
import { taskStateLabel } from "../../shell/taskCenter.ts";

/** One honest note line per pinned verdict word; the WORD itself renders
 * verbatim next to it. Words outside the pin table render without a note. */
const VERDICT_NOTES: Record<string, CatalogKey> = {
  [SYNC_VERDICT_PROVEN]: "sync.capabilities.verdict.CAPABILITIES_PROVEN",
  [SYNC_VERDICT_UNSUPPORTED]: "sync.capabilities.verdict.ENDPOINT_CAPABILITY_UNSUPPORTED",
  [SYNC_VERDICT_UNAVAILABLE]: "sync.capabilities.verdict.ENDPOINT_UNAVAILABLE",
};

/** One honest note line per baseline validity word. */
const BASELINE_NOTES: Record<string, CatalogKey> = {
  VALID: "sync.preview.baseline.VALID",
  HISTORY_UNKNOWN: "sync.preview.baseline.HISTORY_UNKNOWN",
};

/** One honest note line per preview action word (domain word list). */
const ACTION_NOTES: Record<string, CatalogKey> = {
  CREATE: "sync.preview.action.CREATE",
  UPDATE: "sync.preview.action.UPDATE",
  KEEP: "sync.preview.action.KEEP",
  KEPT_REMOTE: "sync.preview.action.KEPT_REMOTE",
  DELETE: "sync.preview.action.DELETE",
};

/** One honest note line per decision word (the domain's decision list). */
const DECISION_NOTES: Record<string, CatalogKey> = {
  [SYNC_DECISION_KEEP_REMOTE]: "sync.conflicts.decision.KEEP_REMOTE",
  [SYNC_DECISION_KEEP_BOTH]: "sync.conflicts.decision.KEEP_BOTH",
  [SYNC_DECISION_MANUAL]: "sync.conflicts.decision.MANUAL",
};

/** One honest note line per per-item outcome word. */
const OUTCOME_NOTES: Record<string, CatalogKey> = {
  [SYNC_OUTCOME_RESOLVED]: "sync.conflicts.outcome.RESOLVED",
  [SYNC_OUTCOME_PENDING]: "sync.conflicts.outcome.PENDING",
  [SYNC_OUTCOME_FAILED]: "sync.conflicts.outcome.FAILED",
};

/** Endpoint scopes for the create form (the wire's PASSWORD/PRIVATE_KEY
 * credential pairing). */
const AUTH_METHODS: string[] = [SYNC_AUTH_PASSWORD, SYNC_AUTH_PRIVATE_KEY];
const DIRECTIONS: string[] = [SYNC_DIRECTION_ONE_WAY, SYNC_DIRECTION_TWO_WAY];
const DELETE_POLICIES: string[] = [SYNC_DELETE_KEEP_REMOTE, SYNC_DELETE_MIRROR];

/* --- frozen-vocabulary label maps (naslo-g30og) --------------------------
 * The wire words are the domain's single-point vocabulary; the UI renders
 * them through localized labels. An unknown word stays VERBATIM (wire drift
 * must stay visible), and the raw word always survives on the element's
 * data-word / title for evidence. */
const DIRECTION_LABEL_KEYS: Record<string, CatalogKey> = {
  ONE_WAY: "sync.word.direction.ONE_WAY",
  TWO_WAY: "sync.word.direction.TWO_WAY",
};
const MODE_LABEL_KEYS: Record<string, CatalogKey> = {
  MIRROR_UPDATE: "sync.word.mode.MIRROR_UPDATE",
  MIRROR_MIRROR: "sync.word.mode.MIRROR_MIRROR",
};
const CONFLICT_POLICY_LABEL_KEYS: Record<string, CatalogKey> = {
  FAIL: "sync.word.conflict.FAIL",
};
const DELETE_POLICY_LABEL_KEYS: Record<string, CatalogKey> = {
  KEEP_REMOTE: "sync.word.delete.KEEP_REMOTE",
  MIRROR: "sync.word.delete.MIRROR",
};
const RUN_STATE_LABEL_KEYS: Record<string, CatalogKey> = {
  IDLE: "sync.word.run.IDLE",
  SCANNING: "sync.word.run.SCANNING",
  PLANNED: "sync.word.run.PLANNED",
  APPLYING: "sync.word.run.APPLYING",
  VERIFYING: "sync.word.run.VERIFYING",
  COMPLETED: "sync.word.run.COMPLETED",
  PARTIAL: "sync.word.run.PARTIAL",
  CONFLICTED: "sync.word.run.CONFLICTED",
  BLOCKED: "sync.word.run.BLOCKED",
  HISTORY_UNKNOWN: "sync.word.run.HISTORY_UNKNOWN",
};
const AXIS_LABEL_KEYS: Record<string, CatalogKey> = {
  enumeration: "sync.word.axis.enumeration",
  fencedWrite: "sync.word.axis.fencedWrite",
  contentIdentity: "sync.word.axis.contentIdentity",
  conditionalDeletion: "sync.word.axis.conditionalDeletion",
};
const BASELINE_LABEL_KEYS: Record<string, CatalogKey> = {
  VALID: "sync.preview.baseline.VALID.word",
  HISTORY_UNKNOWN: "sync.preview.baseline.HISTORY_UNKNOWN.word",
};

function wordLabel(maps: Record<string, CatalogKey>, word: string): string {
  const key = maps[word];
  return key === undefined ? word : t(key);
}

function booleanLabel(value: boolean): string {
  return t(value ? "labels.boolean.yes" : "labels.boolean.no");
}

/** Renders the sync admin view into `root` (the caller owns the node; the
 * protection tab gives this view one host it owns exclusively). */
export function renderSyncAdminView(root: HTMLElement): void {
  /* --- endpoint state ------------------------------------------------ */
  let endpoints: SyncEndpointView[] = [];
  let endpointsError: Refusal | null = null;
  let endpointsLoading = true;
  let capabilities: SyncEndpointCapabilitiesView | null = null;
  let probing: string | null = null; // uid of the endpoint being probed
  let deleting: string | null = null; // uid of the endpoint being removed
  let registering = false;
  let registerError: Refusal | null = null;
  /* --- job state ------------------------------------------------------ */
  let jobs: SyncJobSummary[] = [];
  let jobsCursor: string | null = null; // next keyset anchor (null = exhausted)
  let jobsError: Refusal | null = null;
  let jobsLoading = false;
  let selectedUid: string | null = null;
  let creating = false;
  let createError: Refusal | null = null;
  /* --- per-job faces --------------------------------------------------- */
  let conflicts: SyncConflictView[] | null = null; // null = not loaded yet
  let conflictsJob: string | null = null; // which job the conflicts belong to
  let conflictsLoading = false;
  let conflictsError: Refusal | null = null;
  let decisions: Record<string, string> = {};
  let resolving = false;
  let resolveReport: SyncResolveResult | null = null;
  let preview: SyncPreview | null = null;
  let previewJob: string | null = null;
  let previewLoading = false;
  let previewError: Refusal | null = null;
  let authorizing: string | null = null;
  let authorizeResult: SyncAuthorizeDeletionResult | null = null;
  let authorizeError: Refusal | null = null;
  let rebaselining: string | null = null;
  let rebaselineResult: SyncRebaselineResult | null = null;
  let rebaselineJob: string | null = null;
  let rebaselineError: Refusal | null = null;
  /* --- task control (naslo-y6b1): Run Now + scheduling pause/resume ----
   * runningJob/pausingJob gate the in-flight verb; controlStatus is the
   * accepted-Operation observation line (its row's own state is the only
   * truth — accepted is never rendered as done); controlFailure is the
   * verb's typed refusal, verbatim. */
  let runningJob: string | null = null;
  let pausingJob: string | null = null;
  let controlStatus: { jobUid: string; verb: string; opUID: string; line: string; final: boolean } | null = null;
  let controlFailure: Refusal | null = null;
  let controlPollAbort: AbortController | null = null;
  /* --- the admin gate's standing refusal (latest 403, verbatim) -------- */
  let adminRefusal: string | null = null;

  /* --- form state (secrets are never re-displayed) --------------------- */
  let epName = "";
  let epHost = "";
  let epPort = "";
  let epUsername = "";
  let epAuth: string = SYNC_AUTH_PASSWORD;
  let epPassword = "";
  let epPrivateKey = "";
  let epPassphrase = "";
  let epFingerprint = "";
  let epRoot = "";
  let jobSrcStorage = "";
  let jobSrcScope = "";
  let jobDstStorage = "";
  let jobDstScope = "";
  // naslo-bag6p: the source/destination space is PICKED by name (listSpaces
  // dropdown; the uid stays the option's internal value). A hand-typed
  // identifier was a uid leak — the operator can now choose by name alone.
  let jobSpaces: StorageSpace[] | null = null;
  let jobSpacesError: Refusal | null = null;
  let jobSpacesLoading = false;
  let jobDirection: string = SYNC_DIRECTION_ONE_WAY;
  let jobMode = ""; // "" = legacy conflict-face Profile
  let jobConflict: string = SYNC_CONFLICT_FAIL;
  let jobDelete: string = SYNC_DELETE_KEEP_REMOTE;
  let jobFilterRev = "";

  function render(): void {
    root.replaceChildren();
    renderSection();
  }

  function renderSection(): void {
    const section = el("section", { class: "settings-subsection", "data-testid": "sync-admin" });
    // naslo-9o28c: the head rides the shared pageHeader primitive at
    // subsection level — this block mounts INSIDE the protection view,
    // so a bare page-level h3 was one heading level too heavy.
    const syncHead = pageHeader("sync.title", { level: 4 });
    syncHead.querySelector("h4")?.setAttribute("data-testid", "sync-title");
    section.append(
      syncHead,
      el("p", { class: "settings-scope", "data-testid": "sync-description", "data-i18n": "sync.description" },
        t("sync.description")),
    );
    if (adminRefusal !== null) section.append(renderAdminRefusal());
    section.append(renderEndpoints());
    section.append(renderJobs());
    root.append(section);
  }

  /** The admin gate's typed 403 PERMISSION_DENIED, verbatim (the
   * nativeServicesView pattern: message + standing hint, never hidden). */
  function renderAdminRefusal(): HTMLElement {
    const box = el("div", { class: "settings-error", role: "alert", "data-testid": "sync-admin-refusal" });
    box.append(
      el("strong", { "data-testid": "sync-admin-refusal-title" }, t("sync.adminRefusal.title")),
      el("div", { class: "settings-mono", "data-testid": "sync-admin-refusal-message" }, adminRefusal ?? ""),
      el("p", { class: "settings-scope", "data-testid": "sync-admin-refusal-hint", "data-i18n": "sync.adminRefusal.hint" },
        t("sync.adminRefusal.hint")),
    );
    return box;
  }

  /** Typed 403 extraction: PERMISSION_DENIED keeps its message verbatim in
   * the standing admin box; everything else renders through errorBox. */
  function takeRefusal(e: unknown): Refusal {
    if (isApiError(e) && e.code === "PERMISSION_DENIED") {
      adminRefusal = e.wire.message;
      return refuseOf(e);
    }
    return refuseOf(e);
  }

  /* ====================================================================== */
  /* endpoint registry                                                       */
  /* ====================================================================== */
  function renderEndpoints(): HTMLElement {
    const block = el("div", { "data-testid": "sync-endpoints" });
    block.append(
      el("h4", { "data-i18n": "sync.endpoints.title" }, t("sync.endpoints.title")),
      el("p", { class: "settings-scope", "data-testid": "sync-endpoints-note", "data-i18n": "sync.endpoints.note" },
        t("sync.endpoints.note")),
    );
    if (endpointsLoading && endpoints.length === 0 && endpointsError === null) {
      block.append(skeleton("sync-endpoints-loading", { rows: 2 }));
      return block;
    }
    if (endpointsError !== null) {
      block.append(errorBox("sync-endpoints-error", endpointsError));
    } else if (endpoints.length === 0) {
      block.append(
        el("p", { class: "settings-empty", "data-testid": "sync-endpoints-empty", "data-i18n": "sync.endpoints.empty" },
          t("sync.endpoints.empty")),
      );
    } else {
      block.append(renderEndpointTable());
    }
    block.append(renderRegisterForm());
    if (capabilities !== null) block.append(renderCapabilities(capabilities));
    return block;
  }

  function renderEndpointTable(): HTMLElement {
    const table = el("table", { class: "settings-table", "data-testid": "sync-endpoints-list" });
    const thead = el("thead");
    const hr = el("tr");
    for (const key of [
      "sync.endpoints.col.name",
      "sync.endpoints.col.host",
      "sync.endpoints.col.username",
      "sync.endpoints.col.auth",
      "sync.endpoints.col.fingerprint",
      "sync.endpoints.col.actions",
    ] as CatalogKey[]) {
      hr.append(el("th", { "data-i18n": key }, t(key)));
    }
    thead.append(hr);
    table.append(thead);
    const tbody = el("tbody");
    for (const endpoint of endpoints) tbody.append(endpointRow(endpoint));
    table.append(tbody);
    return table;
  }

  function endpointRow(endpoint: SyncEndpointView): HTMLElement {
    const tr = el("tr", { class: "settings-row", "data-testid": "sync-endpoint-row", "data-uid": endpoint.uid });
    const hostCell = el("td", {});
    hostCell.append(
      el("span", { class: "settings-mono", "data-testid": "sync-endpoint-host" }, `${endpoint.host}:${endpoint.port}`),
      ...(endpoint.root !== undefined && endpoint.root !== ""
        ? [el("span", { class: "settings-scope", "data-testid": "sync-endpoint-root" }, `root=${endpoint.root}`)]
        : []),
    );
    tr.append(
      el("td", { class: "settings-mono", "data-testid": "sync-endpoint-name" }, endpoint.name),
      hostCell,
      el("td", { class: "settings-mono" }, endpoint.username),
      el("td", { class: "settings-mono", "data-testid": "sync-endpoint-auth", "data-word": endpoint.authMethod }, endpoint.authMethod),
      el("td", { class: "settings-mono", "data-testid": "sync-endpoint-fingerprint" }, endpoint.hostKeyFingerprint),
    );
    const actions = el("td", {});
    const probe = el(
      "button",
      {
        type: "button",
        class: "settings-action",
        "data-testid": "sync-endpoint-capabilities",
        "data-uid": endpoint.uid,
      },
      probing === endpoint.uid ? t("sync.endpoints.probing") : t("sync.endpoints.capabilities"),
    ) as HTMLButtonElement;
    probe.disabled = probing !== null;
    probe.addEventListener("click", () => void probeCapabilities(endpoint.uid));
    actions.append(probe);
    const remove = el(
      "button",
      {
        type: "button",
        class: "settings-action settings-action-danger",
        "data-testid": "sync-endpoint-delete",
        "data-uid": endpoint.uid,
      },
      deleting === endpoint.uid ? t("sync.endpoints.deleting") : t("sync.endpoints.delete"),
    ) as HTMLButtonElement;
    remove.disabled = deleting !== null;
    remove.addEventListener("click", () => void removeEndpoint(endpoint));
    actions.append(remove);
    tr.append(actions);
    return tr;
  }

  function renderRegisterForm(): HTMLElement {
    const block = el("div", {});
    block.append(el("h5", { "data-i18n": "sync.endpoints.register.title" }, t("sync.endpoints.register.title")));
    const form = el("form", { class: "settings-form", "data-testid": "sync-endpoint-form" });
    const addInput = (testid: string, labelKey: CatalogKey, value: string, onInput: (v: string) => void,
      type: "text" | "password" = "text"): void => {
      const input = el("input", {
        class: "settings-input",
        type,
        "data-testid": testid,
        autocomplete: type === "password" ? "new-password" : "off",
      }) as HTMLInputElement;
      if (type !== "password") input.value = value; // secrets are never re-displayed
      input.addEventListener("input", () => onInput(input.value));
      form.append(
        el("span", { class: "settings-fieldlabel", "data-i18n": labelKey }, t(labelKey)),
        input,
      );
    };
    addInput("sync-ep-name", "sync.endpoints.register.name", epName, (v) => { epName = v; });
    addInput("sync-ep-host", "sync.endpoints.register.host", epHost, (v) => { epHost = v; });
    addInput("sync-ep-port", "sync.endpoints.register.port", epPort, (v) => { epPort = v; });
    addInput("sync-ep-username", "sync.endpoints.register.username", epUsername, (v) => { epUsername = v; });
    const auth = el("select", { class: "settings-select", "data-testid": "sync-ep-auth" }) as HTMLSelectElement;
    for (const word of AUTH_METHODS) auth.append(el("option", { value: word }, word));
    auth.value = epAuth;
    auth.addEventListener("change", () => { epAuth = auth.value; render(); });
    form.append(
      el("span", { class: "settings-fieldlabel", "data-i18n": "sync.endpoints.register.auth" }, t("sync.endpoints.register.auth")),
      auth,
    );
    addInput("sync-ep-password", "sync.endpoints.register.password", "", (v) => { epPassword = v; }, "password");
    addInput("sync-ep-privatekey", "sync.endpoints.register.privateKey", "", (v) => { epPrivateKey = v; }, "password");
    addInput("sync-ep-passphrase", "sync.endpoints.register.passphrase", "", (v) => { epPassphrase = v; }, "password");
    addInput("sync-ep-fingerprint", "sync.endpoints.register.fingerprint", epFingerprint, (v) => { epFingerprint = v; });
    addInput("sync-ep-root", "sync.endpoints.register.root", epRoot, (v) => { epRoot = v; });
    const submit = el(
      "button",
      { type: "submit", class: "settings-action settings-action-primary", "data-testid": "sync-endpoint-register" },
      registering ? t("sync.endpoints.register.submitting") : t("sync.endpoints.register.submit"),
    ) as HTMLButtonElement;
    submit.disabled = registering;
    form.append(submit);
    form.addEventListener("submit", (ev) => {
      ev.preventDefault();
      void register();
    });
    block.append(form);
    // The TOFU standing note: the platform never blind-adopts a
    // first-connect fingerprint; the credential rides this request only.
    block.append(
      el("p", { class: "settings-scope", "data-testid": "sync-endpoint-register-note",
        "data-i18n": "sync.endpoints.register.note" }, t("sync.endpoints.register.note")),
    );
    if (registerError !== null) block.append(errorBox("sync-endpoint-register-error", registerError));
    return block;
  }

  function renderCapabilities(view: SyncEndpointCapabilitiesView): HTMLElement {
    const panel = el("div", { class: "settings-field", "data-testid": "sync-capabilities", "data-verdict": view.verdict });
    panel.append(el("h5", { "data-i18n": "sync.capabilities.title" }, t("sync.capabilities.title")));
    panel.append(
      el("span", { class: "settings-fieldlabel settings-mono" }, "verdict"),
      el("span", { class: "settings-mono", "data-testid": "sync-capabilities-verdict", "data-word": view.verdict }, view.verdict),
    );
    const note = VERDICT_NOTES[view.verdict];
    if (note !== undefined) {
      panel.append(
        el("span", { class: "settings-scope", "data-testid": "sync-capabilities-verdict-note" }, t(note)),
      );
    }
    if (view.detail !== undefined && view.detail !== "") {
      panel.append(
        el("span", { class: "settings-mono", "data-testid": "sync-capabilities-detail", "data-word": view.detail }, view.detail),
      );
    }
    if (view.capabilities !== undefined) {
      const facts = el("div", { "data-testid": "sync-capabilities-facts" });
      for (const axis of ["enumeration", "fencedWrite", "contentIdentity", "conditionalDeletion"] as const) {
        const word = view.capabilities[axis] ? "true" : "false";
        const row = el("div", { class: "settings-field", "data-axis": axis });
        row.append(
          // naslo-g30og: the axis name reads as a capability, the fact as
          // yes/no; the raw words stay on data-axis/data-word.
          el("span", { class: "settings-fieldlabel" }, wordLabel(AXIS_LABEL_KEYS, axis)),
          el("span", { class: "settings-mono", "data-testid": `sync-cap-fact-${axis}`, "data-word": word },
            booleanLabel(view.capabilities[axis])),
        );
        facts.append(row);
      }
      panel.append(facts);
    }
    if (view.modeGates !== undefined && view.modeGates.length > 0) {
      panel.append(el("p", { class: "settings-scope", "data-i18n": "sync.capabilities.gates" }, t("sync.capabilities.gates")));
      for (const gate of view.modeGates) {
        const row = el("div", {
          class: "settings-field",
          "data-testid": "sync-capabilities-gate",
          "data-mode": gate.mode,
        });
        row.append(
          el("span", { class: "settings-mono", "data-testid": "sync-gate-mode", "data-word": gate.mode },
            wordLabel(MODE_LABEL_KEYS, gate.mode)),
          el("span", { class: "settings-mono", "data-testid": "sync-gate-enabled", "data-word": String(gate.enabled) },
            booleanLabel(gate.enabled)),
        );
        if (gate.reason !== undefined && gate.reason !== "") {
          row.append(el("span", { class: "settings-mono", "data-testid": "sync-gate-reason", "data-word": gate.reason }, gate.reason));
        }
        panel.append(row);
      }
    }
    return panel;
  }

  /* ====================================================================== */
  /* jobs                                                                    */
  /* ====================================================================== */
  function renderJobs(): HTMLElement {
    const block = el("div", { "data-testid": "sync-jobs" });
    block.append(
      el("h4", { "data-i18n": "sync.jobs.title" }, t("sync.jobs.title")),
      el("p", { class: "settings-scope", "data-testid": "sync-jobs-hint", "data-i18n": "sync.jobs.selectHint" },
        t("sync.jobs.selectHint")),
    );
    if (jobsLoading && jobs.length === 0 && jobsError === null) {
      block.append(skeleton("sync-jobs-loading", { rows: 2 }));
    } else if (jobsError !== null) {
      block.append(errorBox("sync-jobs-error", jobsError));
    } else if (jobs.length === 0) {
      block.append(
        el("p", { class: "settings-empty", "data-testid": "sync-jobs-empty", "data-i18n": "sync.jobs.empty" },
          t("sync.jobs.empty")),
      );
    } else {
      block.append(renderJobTable());
      if (jobsCursor !== null) {
        const more = el(
          "button",
          { type: "button", class: "settings-action", "data-testid": "sync-jobs-more", "data-i18n": "sync.jobs.loadMore" },
          t("sync.jobs.loadMore"),
        ) as HTMLButtonElement;
        more.disabled = jobsLoading;
        more.addEventListener("click", () => void loadJobs(jobsCursor ?? undefined));
        block.append(more);
      }
    }
    if (authorizeResult !== null) block.append(renderAuthorizeResult(authorizeResult));
    if (authorizeError !== null) block.append(errorBox("sync-authorize-error", authorizeError));
    if (rebaselineResult !== null && rebaselineJob !== null) {
      block.append(renderRebaselineResult(rebaselineResult));
    }
    if (rebaselineError !== null) block.append(errorBox("sync-rebaseline-error", rebaselineError));
    if (controlStatus !== null) {
      const line = el("p", {
        class: controlStatus.final ? "settings-scope" : "settings-scope",
        "data-testid": "sync-control-status",
        "data-word": controlStatus.final ? "final" : "progress",
      });
      line.textContent = `${controlStatus.verb}: ${controlStatus.line}`;
      block.append(line);
    }
    if (controlFailure !== null) block.append(errorBox("sync-control-error", controlFailure));
    block.append(renderCreateForm());
    if (selectedUid !== null) {
      const selected = jobs.find((j) => j.uid === selectedUid);
      if (selected !== undefined) block.append(renderJobDetail(selected));
    }
    return block;
  }

  function renderJobTable(): HTMLElement {
    const table = el("table", { class: "settings-table", "data-testid": "sync-jobs-list" });
    const thead = el("thead");
    const hr = el("tr");
    for (const key of [
      "sync.jobs.col.id",
      "sync.jobs.col.endpoints",
      "sync.jobs.col.policy",
      "sync.jobs.col.state",
      "sync.jobs.col.conflicts",
      "sync.jobs.col.deletion",
      "sync.endpoints.col.actions",
    ] as CatalogKey[]) {
      hr.append(el("th", { "data-i18n": key }, t(key)));
    }
    thead.append(hr);
    table.append(thead);
    const tbody = el("tbody");
    for (const job of jobs) tbody.append(jobRow(job));
    table.append(tbody);
    return table;
  }

  /** The policy cell, localized (naslo-g30og): direction/mode/policies
   * through the label maps — the RAW wire words ride the cell's title for
   * evidence. Absent mode (legacy conflict face) renders no mode word;
   * the filter revision is detail-plane data, not a policy word. */
  function policyLabel(job: SyncJobSummary): { text: string; raw: string } {
    const bits = [wordLabel(DIRECTION_LABEL_KEYS, job.direction)];
    const rawBits = [job.direction];
    if (job.mode !== undefined && job.mode !== "") {
      bits.push(wordLabel(MODE_LABEL_KEYS, job.mode));
      rawBits.push(job.mode);
    }
    if (job.conflictPolicy !== "") {
      bits.push(wordLabel(CONFLICT_POLICY_LABEL_KEYS, job.conflictPolicy));
      rawBits.push(job.conflictPolicy);
    }
    bits.push(wordLabel(DELETE_POLICY_LABEL_KEYS, job.deletePolicy));
    rawBits.push(job.deletePolicy);
    rawBits.push(`r${String(job.filterRevision)}`);
    return { text: bits.join(" · "), raw: rawBits.join(" · ") };
  }

  function jobRow(job: SyncJobSummary): HTMLElement {
    const tr = el("tr", { class: "settings-row", "data-testid": "sync-job-row", "data-uid": job.uid });
    // The job id is an identifier, not a name (naslo-g30og): short form in
    // the cell, the full uid one hover away.
    tr.append(
      el("td", { class: "settings-mono", "data-testid": "sync-job-uid", title: job.uid }, shortUid(job.uid)),
      el("td", { class: "settings-mono", "data-testid": "sync-job-endpoints" },
        `${refText(job.source)} → ${refText(job.destination)}`),
    );
    const policy = policyLabel(job);
    tr.append(el("td", { class: "settings-mono", "data-testid": "sync-job-policy", title: policy.raw }, policy.text));
    const state = el("td", {});
    state.append(
      job.activeRunState !== undefined && job.activeRunState !== ""
        ? el("span", { class: "settings-mono", "data-testid": "sync-job-runstate", "data-word": job.activeRunState },
          wordLabel(RUN_STATE_LABEL_KEYS, job.activeRunState))
        : el("span", { class: "settings-scope", "data-testid": "sync-job-runstate" }, t("sync.jobs.noRun")),
      el("span", { class: "settings-scope", "data-testid": "sync-job-schedule" },
        job.dailyAtUtc !== undefined && job.dailyAtUtc !== "" ? job.dailyAtUtc : t("sync.jobs.manual")),
      // naslo-y6b1: the scheduling pause bit is its own fact — paused is
      // not disabled, and a paused task still accepts a manual run.
      job.paused
        ? el("span", { class: "settings-scope", "data-testid": "sync-job-paused" }, t("sync.control.paused"))
        : el("span"),
    );
    tr.append(state);
    tr.append(el("td", { class: "settings-mono", "data-testid": "sync-job-conflicts" }, String(job.openConflicts)));
    const authCell = el("td", {});
    authCell.append(
      el("span", { class: "settings-mono", "data-testid": "sync-job-auth", "data-word": String(job.deleteAuthorized) },
        booleanLabel(job.deleteAuthorized)),
      job.deleteAuthorizedAt !== undefined && job.deleteAuthorizedAt !== ""
        ? el("span", { class: "settings-scope", "data-testid": "sync-job-auth-at" }, job.deleteAuthorizedAt)
        : el("span"),
    );
    tr.append(authCell);
    const actions = el("td", {});
    // Honest verb absence: the deletion-propagation verb exists ONLY on
    // unauthorized MIRROR_MIRROR rows — the domain refuses anything else.
    if (job.mode === SYNC_MODE_MIRROR_MIRROR && !job.deleteAuthorized) {
      const authorize = el(
        "button",
        {
          type: "button",
          class: "settings-action settings-action-danger",
          "data-testid": "sync-job-authorize",
          "data-uid": job.uid,
        },
        authorizing === job.uid ? t("sync.authorize.authorizing") : t("sync.authorize.action"),
      ) as HTMLButtonElement;
      authorize.disabled = authorizing !== null;
      authorize.addEventListener("click", () => void authorizeDeletion(job));
      actions.append(authorize);
    }
    // naslo-y6b1: Run Now (same engine as the scheduler; the single-run
    // guard refuses a second in-flight run typed) and the scheduling
    // pause/resume gate. A typed 403 renders verbatim in the admin box.
    const runNow = el(
      "button",
      {
        type: "button",
        class: "settings-action",
        "data-testid": "sync-job-run",
        "data-uid": job.uid,
      },
      runningJob === job.uid ? t("sync.control.running") : t("sync.control.run"),
    ) as HTMLButtonElement;
    runNow.disabled = runningJob !== null || pausingJob !== null || rebaselining !== null;
    runNow.addEventListener("click", () => void runNowVerb(job));
    actions.append(runNow);
    const pauseResume = el(
      "button",
      {
        type: "button",
        class: "settings-action",
        "data-testid": job.paused ? "sync-job-resume" : "sync-job-pause",
        "data-uid": job.uid,
      },
      pausingJob === job.uid
        ? t("sync.control.pausing")
        : job.paused
          ? t("sync.control.resume")
          : t("sync.control.pause"),
    ) as HTMLButtonElement;
    pauseResume.disabled = pausingJob !== null || runningJob !== null || rebaselining !== null;
    pauseResume.addEventListener("click", () => void pauseResumeVerb(job));
    actions.append(pauseResume);
    const rebaseline = el(
      "button",
      {
        type: "button",
        class: "settings-action",
        "data-testid": "sync-job-rebaseline",
        "data-uid": job.uid,
      },
      rebaselining === job.uid ? t("sync.rebaseline.reconfirming") : t("sync.rebaseline.action"),
    ) as HTMLButtonElement;
    rebaseline.disabled = rebaselining !== null;
    rebaseline.addEventListener("click", () => void runRebaseline(job));
    actions.append(rebaseline);
    tr.append(actions);
    tr.addEventListener("click", () => {
      selectedUid = job.uid;
      conflicts = null;
      conflictsJob = null;
      conflictsError = null;
      decisions = {};
      resolveReport = null;
      preview = null;
      previewJob = null;
      previewError = null;
      render();
      // naslo-g30og: the detail's two read faces (conflicts + preview)
      // ride WITH the open — the counts are already on the row, the detail
      // opening to bare Load buttons makes the operator ask twice.
      void loadConflicts(job.uid);
      void loadPreview(job.uid);
    });
    return tr;
  }

  /** One endpoint ref as text: storageUid[/scope] (the wire's own
   * addressing words, verbatim). */
  function refText(ref: SyncJobSummary["source"]): string {
    return ref.scope !== undefined && ref.scope !== "" ? `${ref.storageUid}/${ref.scope}` : ref.storageUid;
  }

  /** Short id form for table cells (naslo-g30og): the full uid rides the
   * cell's title; identifiers stop shouting. */
  function shortUid(uid: string): string {
    return uid.length > 10 ? `${uid.slice(0, 10)}…` : uid;
  }

  /* --- job detail (§11.1: list → detail) --------------------------------- */
  function renderJobDetail(job: SyncJobSummary): HTMLElement {
    const panel = el("div", { class: "settings-subsection", "data-testid": "sync-job-detail", "data-uid": job.uid });
    panel.append(
      el("h5", { "data-i18n": "sync.jobs.detail" }, t("sync.jobs.detail")),
      el("span", { class: "settings-mono", "data-testid": "sync-job-detail-uid" }, job.uid),
    );
    panel.append(renderConflictsFace(job));
    panel.append(renderPreviewFace(job));
    return panel;
  }

  function renderConflictsFace(job: SyncJobSummary): HTMLElement {
    const block = el("div", { "data-testid": "sync-job-conflicts-face" });
    block.append(el("h6", { "data-i18n": "sync.conflicts.title" }, t("sync.conflicts.title")));
    if (conflicts === null && conflictsLoading) {
      // Auto-load in flight (naslo-g30og) — a skeleton, not a button.
      block.append(skeleton("sync-conflicts-loading", { rows: 2 }));
    } else if (conflicts === null || conflictsJob !== job.uid) {
      // The retry verb (after a refusal, or a stale job's face): auto-load
      // covers the normal open.
      const load = el(
        "button",
        {
          type: "button",
          class: "settings-action",
          "data-testid": "sync-conflicts-load",
        },
        t("sync.conflicts.load"),
      ) as HTMLButtonElement;
      load.addEventListener("click", () => void loadConflicts(job.uid));
      block.append(load);
    }
    if (conflictsError !== null && conflictsJob === job.uid) {
      block.append(errorBox("sync-conflicts-error", conflictsError));
    }
    if (conflicts !== null && conflictsJob === job.uid) {
      if (conflicts.length === 0) {
        block.append(
          el("p", { class: "settings-empty", "data-testid": "sync-conflicts-empty", "data-i18n": "sync.conflicts.empty" },
            t("sync.conflicts.empty")),
        );
      } else {
        const list = el("div", { "data-testid": "sync-conflicts-list" });
        for (const conflict of conflicts) list.append(conflictRow(conflict));
        block.append(list);
        const anyDecision = conflicts.some((c) => (decisions[c.uid] ?? "") !== "");
        const resolve = el(
          "button",
          {
            type: "button",
            class: "settings-action settings-action-primary",
            "data-testid": "sync-conflicts-resolve",
          },
          resolving ? t("sync.conflicts.resolving") : t("sync.conflicts.resolve"),
        ) as HTMLButtonElement;
        resolve.disabled = resolving || !anyDecision;
        resolve.addEventListener("click", () => void runResolve(job.uid));
        block.append(resolve);
      }
      if (resolveReport !== null) block.append(renderResolveReport(resolveReport));
    }
    return block;
  }

  function conflictRow(conflict: SyncConflictView): HTMLElement {
    const row = el("div", {
      class: "settings-field",
      "data-testid": "sync-conflict-row",
      "data-uid": conflict.uid,
    });
    const pins: string[] = [];
    const sourceVersion = conflict.source["version"] ?? "";
    // naslo-g30og: the pins read as labeled facts (源版本 v1 · 源摘要 …),
    // not as wire assignments; the values themselves stay verbatim.
    pins.push(
      sourceVersion === ""
        ? t("sync.conflicts.sourceAbsent")
        : `${t("sync.conflicts.pin.source")} ${sourceVersion}`,
    );
    if (conflict.source["digest"] !== undefined && conflict.source["digest"] !== "") {
      pins.push(`${t("sync.conflicts.pin.srcDigest")} ${conflict.source["digest"]}`);
    }
    const destVersion = conflict.dest["version"] ?? "";
    pins.push(`${t("sync.conflicts.pin.dest")} ${destVersion}`);
    if (conflict.dest["digest"] !== undefined && conflict.dest["digest"] !== "") {
      pins.push(`${t("sync.conflicts.pin.destDigest")} ${conflict.dest["digest"]}`);
    }
    row.append(
      el("span", { class: "settings-mono", "data-testid": "sync-conflict-path" }, conflict.pathKey),
      el("span", { class: "settings-mono", "data-testid": "sync-conflict-state", "data-word": conflict.state }, conflict.state),
      el("span", { class: "settings-mono", "data-testid": "sync-conflict-reason", "data-word": conflict.reason ?? "" },
        conflict.reason ?? ""),
      el("span", { class: "settings-scope", "data-testid": "sync-conflict-pins" }, pins.join(" · ")),
    );
    const decision = el("select", { class: "settings-select", "data-testid": "sync-conflict-decision" }) as HTMLSelectElement;
    decision.append(el("option", { value: "" }, t("sync.conflicts.undecided")));
    for (const word of [SYNC_DECISION_KEEP_REMOTE, SYNC_DECISION_KEEP_BOTH, SYNC_DECISION_MANUAL]) {
      decision.append(el("option", { value: word }, word));
    }
    decision.value = decisions[conflict.uid] ?? "";
    decision.addEventListener("change", () => {
      decisions = { ...decisions, [conflict.uid]: decision.value };
      render();
    });
    const decisionCell = el("div", {});
    decisionCell.append(
      el("span", { class: "settings-fieldlabel", "data-i18n": "sync.conflicts.col.decision" }, t("sync.conflicts.col.decision")),
      decision,
    );
    const chosen = decisions[conflict.uid] ?? "";
    if (chosen !== "") {
      const note = DECISION_NOTES[chosen];
      if (note !== undefined) {
        decisionCell.append(
          el("span", { class: "settings-scope", "data-testid": "sync-conflict-decision-note" }, t(note)),
        );
      }
    }
    row.append(decisionCell);
    return row;
  }

  /** The resolve Plan: pins copied VERBATIM off the conflict view (an
   * empty source.version stays empty — it pins "source missing"). */
  function buildSelections(): SyncConflictSelection[] {
    const out: SyncConflictSelection[] = [];
    if (conflicts === null) return out;
    for (const conflict of conflicts) {
      const decision = decisions[conflict.uid] ?? "";
      if (decision === "") continue; // left out of the Plan
      const sourceVersion = conflict.source["version"] ?? "";
      const destinationVersion = conflict.dest["version"] ?? "";
      const sourceDigest = conflict.source["digest"];
      const destinationDigest = conflict.dest["digest"];
      out.push({
        conflictUid: conflict.uid,
        decision,
        sourceVersion,
        ...(sourceDigest !== undefined && sourceDigest !== "" ? { sourceDigest } : {}),
        destinationVersion,
        ...(destinationDigest !== undefined && destinationDigest !== "" ? { destinationDigest } : {}),
      });
    }
    return out;
  }

  function renderResolveReport(report: SyncResolveResult): HTMLElement {
    const block = el("div", { "data-testid": "sync-resolve-report" });
    block.append(el("h6", { "data-i18n": "sync.conflicts.report" }, t("sync.conflicts.report")));
    for (const applied of report.applied) {
      const row = el("div", {
        class: "settings-field",
        "data-testid": "sync-resolve-outcome",
        "data-uid": applied.conflictUid,
        "data-outcome": applied.outcome,
      });
      row.append(
        el("span", { class: "settings-mono", "data-testid": "sync-resolve-outcome-path" }, applied.pathKey),
        el("span", { class: "settings-mono", "data-testid": "sync-resolve-outcome-word", "data-word": applied.outcome },
          applied.outcome),
      );
      const note = OUTCOME_NOTES[applied.outcome];
      if (note !== undefined) {
        row.append(el("span", { class: "settings-scope", "data-testid": "sync-resolve-outcome-note" }, t(note)));
      }
      if (applied.detail !== undefined && applied.detail !== "") {
        row.append(
          el("span", { class: "settings-scope", "data-testid": "sync-resolve-outcome-detail" }, applied.detail),
        );
      }
      block.append(row);
    }
    return block;
  }

  function renderPreviewFace(job: SyncJobSummary): HTMLElement {
    const block = el("div", { "data-testid": "sync-job-preview-face" });
    block.append(el("h6", { "data-i18n": "sync.preview.title" }, t("sync.preview.title")));
    if (preview === null && previewLoading) {
      // Auto-load in flight (naslo-g30og) — a skeleton, not a button.
      block.append(skeleton("sync-preview-loading", { rows: 2 }));
    } else if (preview === null || previewJob !== job.uid) {
      const load = el(
        "button",
        { type: "button", class: "settings-action", "data-testid": "sync-preview-load" },
        t("sync.preview.load"),
      ) as HTMLButtonElement;
      load.addEventListener("click", () => void loadPreview(job.uid));
      block.append(load);
    }
    if (previewError !== null && previewJob === job.uid) {
      block.append(errorBox("sync-preview-error", previewError));
    }
    if (preview !== null && previewJob === job.uid) block.append(renderPreview(preview));
    return block;
  }

  function renderPreview(p: SyncPreview): HTMLElement {
    const panel = el("div", { "data-testid": "sync-job-preview", "data-mode": p.mode });
    panel.append(
      el("span", { class: "settings-fieldlabel settings-mono" }, t("sync.preview.mode")),
      el("span", { class: "settings-mono", "data-testid": "sync-preview-mode", "data-word": p.mode },
        wordLabel(MODE_LABEL_KEYS, p.mode)),
      el("span", { class: "settings-fieldlabel settings-mono" }, t("sync.preview.baseline")),
      el("span", { class: "settings-mono", "data-testid": "sync-preview-baseline", "data-word": p.baselineState },
        wordLabel(BASELINE_LABEL_KEYS, p.baselineState)),
    );
    const baselineNote = BASELINE_NOTES[p.baselineState];
    if (baselineNote !== undefined) {
      panel.append(
        el("span", { class: "settings-scope", "data-testid": "sync-preview-baseline-note" }, t(baselineNote)),
      );
    }
    // naslo-g30og: the counts read as labeled facts in user language; the
    // numbers are the server's own counters, verbatim.
    panel.append(
      el("span", { class: "settings-fieldlabel settings-mono" }, t("sync.preview.deleteAuthorized")),
      el("span", { class: "settings-mono", "data-testid": "sync-preview-auth", "data-word": String(p.deleteAuthorized) },
        booleanLabel(p.deleteAuthorized)),
      el("span", { class: "settings-scope", "data-testid": "sync-preview-counts" },
        `${t("sync.preview.counts.source")} ${p.sourceItems} · ${t("sync.preview.counts.dest")} ${p.destItems} · `
        + `${t("sync.preview.counts.create")} ${p.creates ?? 0} · ${t("sync.preview.counts.update")} ${p.updates ?? 0} · `
        + `${t("sync.preview.counts.keep")} ${p.keeps ?? 0} · ${t("sync.preview.counts.keptRemote")} ${p.keptRemote ?? 0} · `
        + `${t("sync.preview.counts.delete")} ${p.deletions ?? 0}`),
    );
    const table = el("table", { class: "settings-table", "data-testid": "sync-preview-items" });
    const thead = el("thead");
    const hr = el("tr");
    for (const key of ["sync.preview.col.path", "sync.preview.col.action"] as CatalogKey[]) {
      hr.append(el("th", { "data-i18n": key }, t(key)));
    }
    thead.append(hr);
    table.append(thead);
    const tbody = el("tbody");
    for (const item of p.items) {
      const tr = el("tr", {
        class: "settings-row",
        "data-testid": "sync-preview-item",
        "data-action": item.action,
        ...(item.requiresAuthorization ? { "data-requires-authorization": "true" } : {}),
      });
      tr.append(
        el("td", { class: "settings-mono", "data-testid": "sync-preview-path" }, item.pathKey),
      );
      const actionCell = el("td", {});
      actionCell.append(
        el("span", { class: "settings-mono", "data-testid": "sync-preview-action", "data-word": item.action }, item.action),
      );
      const note = ACTION_NOTES[item.action];
      if (note !== undefined) {
        actionCell.append(el("span", { class: "settings-scope", "data-testid": "sync-preview-action-note" }, t(note)));
      }
      if (item.requiresAuthorization) {
        actionCell.append(
          el("span", { class: "settings-scope", "data-testid": "sync-preview-requires-auth", "data-i18n": "sync.preview.requiresAuth" },
            t("sync.preview.requiresAuth")),
        );
      }
      tr.append(actionCell);
      tbody.append(tr);
    }
    table.append(tbody);
    panel.append(table);
    if (p.itemsTruncated) {
      panel.append(
        el("p", { class: "settings-scope", "data-testid": "sync-preview-truncated", "data-i18n": "sync.preview.truncated" },
          t("sync.preview.truncated")),
      );
    }
    return panel;
  }

  function renderAuthorizeResult(result: SyncAuthorizeDeletionResult): HTMLElement {
    const panel = el("div", { class: "settings-field", "data-testid": "sync-authorize-result", "data-uid": result.jobUid });
    panel.append(
      el("h5", { "data-i18n": "sync.authorize.title" }, t("sync.authorize.title")),
      el("span", { class: "settings-fieldlabel settings-mono" }, t("sync.authorize.authorizedAt")),
      el("span", { class: "settings-mono", "data-testid": "sync-authorize-at" }, result.authorizedAt),
    );
    if (result.alreadyAuthorized) {
      panel.append(
        el("p", { class: "settings-scope", "data-testid": "sync-authorize-replayed", "data-i18n": "sync.authorize.replayed" },
          t("sync.authorize.replayed")),
      );
    }
    return panel;
  }

  function renderRebaselineResult(result: SyncRebaselineResult): HTMLElement {
    const panel = el("div", { class: "settings-field", "data-testid": "sync-rebaseline-result", "data-uid": result.jobUid });
    panel.append(
      el("h5", { "data-i18n": "sync.rebaseline.title" }, t("sync.rebaseline.title")),
      el("span", { class: "settings-fieldlabel settings-mono" }, t("sync.rebaseline.head")),
      el("span", { class: "settings-mono", "data-testid": "sync-rebaseline-head" }, result.head),
    );
    if (result.supersededHead !== undefined && result.supersededHead !== "") {
      panel.append(
        el("span", { class: "settings-fieldlabel settings-mono" }, t("sync.rebaseline.superseded")),
        el("span", { class: "settings-mono", "data-testid": "sync-rebaseline-superseded" }, result.supersededHead),
      );
    }
    panel.append(
      el("span", { class: "settings-fieldlabel settings-mono" }, t("sync.rebaseline.accepted")),
      el("span", { class: "settings-mono", "data-testid": "sync-rebaseline-accepted" }, String(result.accepted)),
      el("span", { class: "settings-fieldlabel settings-mono" }, t("sync.rebaseline.coverage")),
      el("span", { class: "settings-mono", "data-testid": "sync-rebaseline-coverage" },
        `complete=${String(result.coverage.complete)} sourceItems=${result.coverage.sourceItems} destItems=${result.coverage.destItems}`),
    );
    return panel;
  }

  /* --- create form -------------------------------------------------------- */
  function renderCreateForm(): HTMLElement {
    const block = el("div", {});
    block.append(el("h5", { "data-i18n": "sync.jobs.create.title" }, t("sync.jobs.create.title")));
    const form = el("form", { class: "settings-form", "data-testid": "sync-job-form" });
    const addInput = (testid: string, labelKey: CatalogKey, value: string, onInput: (v: string) => void,
      type: "text" | "number" = "text"): void => {
      const input = el("input", {
        class: "settings-input",
        type,
        "data-testid": testid,
        autocomplete: "off",
      }) as HTMLInputElement;
      input.value = value;
      input.addEventListener("input", () => onInput(input.value));
      form.append(
        el("span", { class: "settings-fieldlabel", "data-i18n": labelKey }, t(labelKey)),
        input,
      );
    };
    const addSelect = (testid: string, labelKey: CatalogKey, words: string[], value: string,
      onChange: (v: string) => void, disabled = false): HTMLSelectElement => {
      const select = el("select", {
        class: "settings-select",
        "data-testid": testid,
        ...(disabled ? { disabled: "disabled" } : {}),
      }) as HTMLSelectElement;
      for (const word of words) {
        const key: CatalogKey | null = testid === "sync-job-mode" && word === "" ? "sync.jobs.create.mode.legacy" : null;
        select.append(el("option", { value: word }, key !== null ? t(key) : word));
      }
      select.value = value;
      select.addEventListener("change", () => onChange(select.value));
      form.append(
        el("span", { class: "settings-fieldlabel", "data-i18n": labelKey }, t(labelKey)),
        select,
      );
      return select;
    };
    const addSpace = (testid: string, labelKey: CatalogKey, value: string,
      onChange: (v: string) => void): void => {
      const select = el("select", {
        class: "settings-select",
        "data-testid": testid,
      }) as HTMLSelectElement;
      select.setAttribute("aria-label", t(labelKey));
      select.append(el("option", { value: "" }, t("protection.folder.space.pick")));
      for (const sp of jobSpaces ?? []) {
        select.append(el("option", { value: sp.uid }, `${sp.name} (${storageManagementLabel(sp.management)})`));
      }
      select.value = value;
      // A stale uid (space gone) falls back to the honest empty pick.
      if (select.value !== value) select.value = "";
      select.addEventListener("change", () => onChange(select.value));
      form.append(
        el("span", { class: "settings-fieldlabel", "data-i18n": labelKey }, t(labelKey)),
        select,
      );
    };
    addSpace("sync-job-src-storage", "sync.jobs.create.srcStorage", jobSrcStorage, (v) => { jobSrcStorage = v; });
    addInput("sync-job-src-scope", "sync.jobs.create.srcScope", jobSrcScope, (v) => { jobSrcScope = v; });
    addSpace("sync-job-dst-storage", "sync.jobs.create.dstStorage", jobDstStorage, (v) => { jobDstStorage = v; });
    addInput("sync-job-dst-scope", "sync.jobs.create.dstScope", jobDstScope, (v) => { jobDstScope = v; });
    addSelect("sync-job-direction", "sync.jobs.create.direction", DIRECTIONS, jobDirection, (v) => { jobDirection = v; render(); });
    // Mode change pairs the delete word per the wire's own pairing
    // (vocab.go: DeletePolicy = KEEP_REMOTE for MIRROR_UPDATE, MIRROR for
    // MIRROR_MIRROR; legacy conflict face keeps KEEP_REMOTE). The select
    // still offers both words — a manual override outside the admitted
    // pairing is refused typed by the domain and renders verbatim.
    addSelect("sync-job-mode", "sync.jobs.create.mode", ["", SYNC_MODE_MIRROR_UPDATE, SYNC_MODE_MIRROR_MIRROR], jobMode,
      (v) => {
        jobMode = v;
        jobDelete = v === SYNC_MODE_MIRROR_MIRROR ? SYNC_DELETE_MIRROR : SYNC_DELETE_KEEP_REMOTE;
        render();
      });
    // Mirror modes have NO conflict face (the wire/domain admission): the
    // field disables and the body carries conflictPolicy "".
    addSelect("sync-job-conflict", "sync.jobs.create.conflict", [SYNC_CONFLICT_FAIL], jobConflict,
      (v) => { jobConflict = v; render(); }, jobMode !== "");
    addSelect("sync-job-delete", "sync.jobs.create.delete", DELETE_POLICIES, jobDelete, (v) => { jobDelete = v; });
    addInput("sync-job-filterrev", "sync.jobs.create.filterRev", jobFilterRev, (v) => { jobFilterRev = v; }, "number");
    const submit = el(
      "button",
      { type: "submit", class: "settings-action settings-action-primary", "data-testid": "sync-job-create" },
      creating ? t("sync.jobs.create.submitting") : t("sync.jobs.create.submit"),
    ) as HTMLButtonElement;
    submit.disabled = creating;
    form.append(submit);
    form.addEventListener("submit", (ev) => {
      ev.preventDefault();
      void create();
    });
    block.append(form);
    block.append(
      el("p", { class: "settings-scope", "data-testid": "sync-job-create-note", "data-i18n": "sync.jobs.create.note" },
        t("sync.jobs.create.note")),
    );
    if (createError !== null) block.append(errorBox("sync-job-create-error", createError));
    if (jobSpacesError !== null) block.append(errorBox("sync-job-spaces-error", jobSpacesError));
    if (jobSpaces === null && jobSpacesError === null && !jobSpacesLoading) {
      jobSpacesLoading = true;
      void listSpaces().then((res) => {
        jobSpaces = res.spaces;
        jobSpacesLoading = false;
        render();
      }).catch((e: unknown) => {
        jobSpacesError = refuseOf(e);
        jobSpacesLoading = false;
        render();
      });
    }
    return block;
  }

  /* ====================================================================== */
  /* data loops (each with its own seq guard; a dropped view never applies   */
  /* a stale answer)                                                         */
  /* ====================================================================== */
  let endpointsSeq = 0;
  async function loadEndpoints(): Promise<void> {
    const mine = ++endpointsSeq;
    endpointsLoading = true;
    render();
    try {
      const res = await listSyncEndpoints();
      if (mine !== endpointsSeq) return;
      endpoints = res.endpoints;
      endpointsError = null;
    } catch (e) {
      if (mine !== endpointsSeq) return;
      endpointsError = refuseOf(e);
    } finally {
      if (mine === endpointsSeq) {
        endpointsLoading = false;
        render();
      }
    }
  }

  let jobsSeq = 0;
  async function loadJobs(cursor?: string): Promise<void> {
    const mine = ++jobsSeq;
    jobsLoading = true;
    render();
    try {
      const res = await listSyncJobs(undefined, cursor);
      if (mine !== jobsSeq) return;
      const page = res.jobs ?? [];
      if (cursor === undefined) jobs = page;
      else jobs = [...jobs, ...page];
      jobsCursor = res.complete ? null : (res.nextCursor ?? null);
      jobsError = null;
    } catch (e) {
      if (mine !== jobsSeq) return;
      jobsError = refuseOf(e);
    } finally {
      if (mine === jobsSeq) {
        jobsLoading = false;
        render();
      }
    }
  }

  async function register(): Promise<void> {
    if (registering) return;
    const port = Number.parseInt(epPort, 10);
    registering = true;
    registerError = null;
    adminRefusal = null;
    render();
    try {
      await registerSyncEndpoint({
        name: epName,
        host: epHost,
        port: Number.isNaN(port) ? 0 : port,
        username: epUsername,
        authMethod: epAuth,
        ...(epAuth === SYNC_AUTH_PASSWORD
          ? { password: epPassword }
          : { ...(epPrivateKey !== "" ? { privateKeyPem: epPrivateKey } : {}), ...(epPassphrase !== "" ? { keyPassphrase: epPassphrase } : {}) }),
        hostKeyFingerprint: epFingerprint,
        ...(epRoot !== "" ? { root: epRoot } : {}),
      });
      // 写后必观察: the 201 is the admission — the fresh registry read is
      // the observation the view renders next.
      epPassword = "";
      epPrivateKey = "";
      epPassphrase = "";
      registering = false;
      await loadEndpoints();
    } catch (e) {
      registering = false;
      registerError = takeRefusal(e);
      render();
    }
  }

  async function removeEndpoint(endpoint: SyncEndpointView): Promise<void> {
    if (deleting !== null) return;
    const ok = await confirmDialog({
      tier: "strong",
      titleKey: "confirm.strong.title",
      message: t("sync.endpoints.deleteConfirm"),
      resourceName: endpoint.name,
    });
    if (!ok) return;
    deleting = endpoint.uid;
    adminRefusal = null;
    render();
    try {
      await deleteSyncEndpoint(endpoint.uid);
      deleting = null;
      await loadEndpoints(); // 写后必观察
    } catch (e) {
      deleting = null;
      takeRefusal(e);
      render();
    }
  }

  async function probeCapabilities(uid: string): Promise<void> {
    if (probing !== null) return;
    probing = uid;
    render();
    try {
      capabilities = await getSyncEndpointCapabilities(uid);
      probing = null;
      render();
    } catch (e) {
      probing = null;
      takeRefusal(e);
      render();
    }
  }

  async function create(): Promise<void> {
    if (creating) return;
    creating = true;
    createError = null;
    adminRefusal = null;
    render();
    const spec = {
      source: {
        storageUid: jobSrcStorage,
        ...(jobSrcScope !== "" ? { scope: jobSrcScope } : {}),
      },
      destination: {
        storageUid: jobDstStorage,
        ...(jobDstScope !== "" ? { scope: jobDstScope } : {}),
      },
      direction: jobDirection,
      ...(jobMode !== "" ? { mode: jobMode } : {}),
      // Mirror modes have no conflict face: the wire carries "" there.
      conflictPolicy: jobMode !== "" ? "" : jobConflict,
      deletePolicy: jobDelete,
      filterRevision: Number.parseInt(jobFilterRev, 10) || 0,
    };
    try {
      await createSyncJob(spec);
      creating = false;
      await loadJobs(); // 写后必观察
    } catch (e) {
      creating = false;
      createError = takeRefusal(e);
      render();
    }
  }

  async function loadConflicts(jobUid: string): Promise<void> {
    if (conflictsLoading) return;
    conflictsLoading = true;
    render();
    try {
      const res = await listSyncConflicts(jobUid);
      conflicts = res.conflicts;
      conflictsJob = jobUid;
      conflictsError = null;
      decisions = {};
      // The LAST Plan's report survives the re-read (it is the write's own
      // answer; the refreshed OPEN set renders beside it).
      conflictsLoading = false;
      render();
    } catch (e) {
      conflictsLoading = false;
      conflictsJob = jobUid;
      conflictsError = takeRefusal(e);
      render();
    }
  }

  async function runResolve(jobUid: string): Promise<void> {
    if (resolving) return;
    const selections = buildSelections();
    if (selections.length === 0) return;
    resolving = true;
    adminRefusal = null;
    render();
    try {
      resolveReport = await resolveSyncConflicts(jobUid, selections);
      resolving = false;
      render();
      await loadConflicts(jobUid); // 写后必观察: the OPEN set re-reads after the Plan
    } catch (e) {
      resolving = false;
      takeRefusal(e);
      render();
    }
  }

  async function loadPreview(jobUid: string): Promise<void> {
    if (previewLoading) return;
    previewLoading = true;
    render();
    try {
      preview = await getSyncPreview(jobUid);
      previewJob = jobUid;
      previewError = null;
      previewLoading = false;
      render();
    } catch (e) {
      previewLoading = false;
      previewJob = jobUid;
      previewError = takeRefusal(e);
      render();
    }
  }

  async function authorizeDeletion(job: SyncJobSummary): Promise<void> {
    if (authorizing !== null) return;
    // naslo-kwppx 计数回执:决策证据落在最新可得的预览投影上——本任务的
    // 预览还不在屏上就先加载(尽力而为:读取失败不阻塞既有授权流,缺回
    // 接的 typed 拒绝由服务端自己的核对补上)。呈现面被截断且有计划删除
    // 时,确认对话框必须展示全量总数,请求必须回传该计数(deletionsExpected
    // 回执);未截断保持无字段命令体(现有授权流不变)。
    if (preview === null || previewJob !== job.uid) await loadPreview(job.uid);
    const p = preview !== null && previewJob === job.uid ? preview : null;
    const deletions = p?.deletions ?? 0;
    const needReceipt = p !== null && p.itemsTruncated === true && deletions > 0;
    const message = needReceipt
      ? `${t("sync.authorize.confirm")} ${t("sync.preview.truncated")} `
        + `${t("sync.preview.counts.delete")} ${deletions}`
      : t("sync.authorize.confirm");
    const ok = await confirmDialog({
      tier: "strong",
      titleKey: "confirm.strong.title",
      message,
      resourceName: job.uid,
    });
    if (!ok) return;
    authorizing = job.uid;
    authorizeResult = null;
    authorizeError = null;
    adminRefusal = null;
    render();
    try {
      authorizeResult = await authorizeSyncDeletion(job.uid,
        needReceipt ? { deletionsExpected: deletions } : {});
      authorizing = null;
      render();
      await loadJobs(); // 写后必观察: the row's deleteAuthorized fact re-reads
    } catch (e) {
      authorizing = null;
      authorizeError = takeRefusal(e);
      render();
    }
  }

  async function runRebaseline(job: SyncJobSummary): Promise<void> {
    if (rebaselining !== null) return;
    const ok = await confirmDialog({
      tier: "strong",
      titleKey: "confirm.strong.title",
      message: t("sync.rebaseline.confirm"),
      resourceName: job.uid,
    });
    if (!ok) return;
    rebaselining = job.uid;
    rebaselineResult = null;
    rebaselineError = null;
    adminRefusal = null;
    render();
    try {
      rebaselineResult = await rebaselineSyncJob(job.uid);
      rebaselineJob = job.uid;
      rebaselining = null;
      render();
    } catch (e) {
      rebaselining = null;
      rebaselineError = takeRefusal(e);
      render();
    }
  }

  /* ====================================================================== */
  /* task control (naslo-y6b1)                                              */
  /* ====================================================================== */

  /** Run Now: 202 + the accepted Operation row. The observation line
   * follows the ROW's own state (succeeded/failed/cancelled/interrupted
   * verbatim) — acceptance is never rendered as completion. A busy refusal
   * (the single-run guard) is the typed OPERATION_IN_PROGRESS, verbatim. */
  async function runNowVerb(job: SyncJobSummary): Promise<void> {
    if (runningJob !== null) return;
    runningJob = job.uid;
    controlFailure = null;
    adminRefusal = null;
    render();
    try {
      const accepted = await runSyncJob(job.uid, { idempotencyKey: newIdempotencyKey() });
      controlStatus = {
        jobUid: job.uid,
        verb: t("sync.control.run"),
        opUID: accepted.uid,
        line: t("sync.control.status.accepted"),
        final: false,
      };
      runningJob = null;
      render();
      void observeControlOperation(accepted.uid, job.uid, t("sync.control.run"));
    } catch (e) {
      runningJob = null;
      controlFailure = takeControlRefusal(e);
      render();
    }
  }

  /** Pause/Resume: the scheduling gate's two directions. The response is
   * the post-effect task summary; a CAS conflict (concurrent double-write)
   * is the typed refusal, verbatim — the pause bit never silently
   * overwrites. */
  async function pauseResumeVerb(job: SyncJobSummary): Promise<void> {
    if (pausingJob !== null) return;
    pausingJob = job.uid;
    controlFailure = null;
    adminRefusal = null;
    render();
    try {
      if (job.paused) {
        await resumeSyncJob(job.uid);
        controlStatus = { jobUid: job.uid, verb: t("sync.control.resume"), opUID: "", line: t("sync.control.status.resumed"), final: true };
      } else {
        await pauseSyncJob(job.uid);
        controlStatus = { jobUid: job.uid, verb: t("sync.control.pause"), opUID: "", line: t("sync.control.status.paused"), final: true };
      }
      pausingJob = null;
      render();
      await loadJobs(); // 写后必观察: the row's paused fact re-reads
    } catch (e) {
      pausingJob = null;
      controlFailure = takeControlRefusal(e);
      render();
    }
  }

  /** Observes the accepted run Operation to its terminal row (bounded
   * backoff, the typed give-up — the operations client's discipline). The
   * row's errorMessage rides the terminal line verbatim. */
  async function observeControlOperation(opUID: string, jobUid: string, verb: string): Promise<void> {
    controlPollAbort?.abort();
    const ac = new AbortController();
    controlPollAbort = ac;
    let failures = 0;
    try {
      for (;;) {
        if (ac.signal.aborted) return;
        // View-liveness guard (naslo-wpih, protectionView observeBackupRun
        // pattern): once the tab is switched away the shell drops this
        // view's root — a detached tree must end the 750ms observation
        // loop, not keep polling and rendering into it for the whole run.
        if (!root.isConnected) return;
        let row: OperationView;
        try {
          row = await getOperation(opUID);
          failures = 0;
        } catch (e) {
          if (!transientOperationObserveFailure(e) || failures >= 3) {
            controlStatus = { jobUid, verb, opUID, line: t("sync.control.status.observeLost"), final: true };
            render();
            return;
          }
          failures += 1;
          await controlDelay(ac.signal, [400, 800, 1600][failures - 1] ?? 1600);
          continue;
        }
        if (operationSettled(row)) {
          const line =
            row.state === "succeeded"
              ? t("sync.control.status.done")
              : row.state === "failed"
                ? t("sync.control.status.failed")
                : row.state === "cancelled"
                  ? t("sync.control.status.cancelled")
                  : t("sync.control.status.interrupted");
          controlStatus = {
            jobUid,
            verb,
            opUID,
            line: row.errorMessage !== undefined && row.errorMessage !== "" ? `${line} — ${row.errorMessage}` : line,
            final: true,
          };
          render();
          return;
        }
        controlStatus = { jobUid, verb, opUID, line: t("sync.control.status.progress").replace("{state}", taskStateLabel(row.state)), final: false };
        render();
        await controlDelay(ac.signal, 750);
      }
    } finally {
      if (controlPollAbort === ac) controlPollAbort = null;
    }
  }

  function controlDelay(signal: AbortSignal, ms: number): Promise<void> {
    return new Promise((resolve) => {
      if (signal.aborted) {
        resolve();
        return;
      }
      const timer = setTimeout(() => {
        signal.removeEventListener("abort", abort);
        resolve();
      }, ms);
      const abort = (): void => {
        clearTimeout(timer);
        signal.removeEventListener("abort", abort);
        resolve();
      };
      signal.addEventListener("abort", abort, { once: true });
    });
  }

  /** A control verb's refusal: the typed 403 lands in the standing admin
   * box (verbatim); everything else renders in the control line's box. */
  function takeControlRefusal(e: unknown): Refusal {
    if (isApiError(e) && e.status === 403 && adminRefusal === null) {
      adminRefusal = e.message;
    }
    return refuseOf(e);
  }

  render();
  void loadEndpoints();
  void loadJobs();
}
