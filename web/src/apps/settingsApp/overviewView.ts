/*
 * System Overview admin view (naslo-53j.6, qna/03 §B1 + 02-requirements
 * §12; naslo-jaq wires the identity/history/disk gaps) over SEVEN read
 * faces — this file only renders:
 *
 *   - api/status.ts            GET /api/v1/status   (health snapshot:
 *     CPU / Memory / temperatures / disks / UPS / diagnostics notes; the
 *     three-state discipline lives on the face — OBSERVATION_STALE is
 *     the typed "no fresh observation yet", rendered verbatim, reload
 *     polls again);
 *   - api/setup.ts             GET /api/v1/setup    (NAS name + timezone
 *     — the recorded wizard identity; nasName is the PRODUCT name);
 *   - api/build.ts             GET /api/v1/build    (build facts; see the
 *     honesty ledger below);
 *   - api/host.ts              GET /api/v1/host     (the kernel hostname);
 *   - api/storageTopology.ts   GET /api/v1/storage/topology (deduped
 *     capacity aggregate, §3.1 容量不重复累加 — OPTIONAL face: unwired
 *     assemblies answer 404, rendered as the honest absence it is);
 *   - api/services.ts          GET /api/v1/services  (NAS native-service
 *     registry rows with the identity verdict).
 *
 * naslo-jaq wires the 53j.6 gaps; the read set is now seven faces and
 * every registered gap above is closed over its own backend face:
 *
 *   - api/build.ts     GET /api/v1/build   (build facts — version IS
 *     build information, rendered verbatim; identity gap ① closed);
 *   - api/host.ts      GET /api/v1/host    (the kernel hostname —
 *     setup.nasName is the product name, this is the host's own; identity
 *     gap ② closed);
 *   - api/status.ts    GET /api/v1/status now carries `disks`
 *     (SMART health/temperature per device; per-axis absence stays
 *     absent, a 0 reading is a REAL device-reported reading) — §B1
 *     按能力显示: rows render what the device reported, Unknown stays
 *     "not observable";
 *   - api/status.ts    GET /api/v1/status/history (short-term resource
 *     history, 02-req §12 — in-memory ring, empty after restart);
 *   - api/services.ts  GET /api/v1/services rows now carry the live
 *     active/enabled WORDS (same channel as the per-service read);
 *     a row's word may be unobserved — the reason travels with it.
 *
 * Honesty ledger (standing rules — scope notes, NEVER invented controls
 * or placeholder readings):
 *   - CPU/memory absence (nil) = "not observable in this sample" — the
 *     domain's absence word, presented as UI copy, never folded to zero;
 *   - empty temps = the host reports no sensors; nil UPS = no UPS
 *     observation source configured; empty disks = the disk observation
 *     channel is absent (reason in the notes).
 *
 * The storage block renders FOLDED (<details>) — the overview is a
 * glance surface; the capacity fold opens on demand. Numbers come only
 * from the server's deduped projection, never a client-side re-sum.
 *
 * Lifecycle: the shell re-renders this view on locale switches; each
 * read loop carries its OWN seq guard (the four reads run concurrently
 * at mount and must not invalidate each other), and in-flight answers
 * are dropped, never applied to a stale view.
 */
import { t, languageStore, type CatalogKey } from "../../i18n.ts";
import { getStatus, getStatusHistory, type StatusView, type StatusHistoryView } from "../../api/status.ts";
import { getSetupState, type SetupState } from "../../api/setup.ts";
import { getBuild, type BuildView } from "../../api/build.ts";
import { getHost, type HostView } from "../../api/host.ts";
import { getSpaceTopology, type StorageSpaceTopology } from "../../api/storageTopology.ts";
import { listNativeServices, type NativeService } from "../../api/services.ts";
import { el } from "../../ui/dom.ts";
import { errorBox, refuseOf, type Refusal } from "../../ui/refusal.ts";
import { pageHeader } from "../../ui/pageHeader.ts";
import { skeleton } from "../../ui/skeleton.ts";
import { formatSize } from "./storageView.ts";

/** UPS condition labels (naslo-9o28c): the frozen wire vocabulary
 * (api/status.ts over status.go UpsView — ONLINE/ON_BATTERY/LOW_BATTERY/
 * FORCED_SHUTDOWN/UNKNOWN) renders its localized word; an unknown value
 * stays VERBATIM (never an invented label). */
const UPS_CONDITION_LABEL_KEYS: Record<string, CatalogKey> = {
  ONLINE: "labels.upsCondition.ONLINE",
  ON_BATTERY: "labels.upsCondition.ON_BATTERY",
  LOW_BATTERY: "labels.upsCondition.LOW_BATTERY",
  FORCED_SHUTDOWN: "labels.upsCondition.FORCED_SHUTDOWN",
  UNKNOWN: "labels.upsCondition.UNKNOWN",
};

/** systemd state words (naslo-9o28c): the live active/enabled words are
 * systemctl's own vocabulary (api/services.ts NativeServiceStateWord) —
 * the common words render their localized word, anything else stays
 * verbatim (honest fallback, never a guessed state). */
const SERVICE_STATE_LABEL_KEYS: Record<string, CatalogKey> = {
  active: "labels.serviceState.active",
  activating: "labels.serviceState.activating",
  deactivating: "labels.serviceState.deactivating",
  inactive: "labels.serviceState.inactive",
  failed: "labels.serviceState.failed",
  enabled: "labels.serviceState.enabled",
  disabled: "labels.serviceState.disabled",
  masked: "labels.serviceState.masked",
  static: "labels.serviceState.static",
  indirect: "labels.serviceState.indirect",
};

function upsConditionLabel(condition: string): string {
  const key = UPS_CONDITION_LABEL_KEYS[condition];
  return key === undefined ? condition : t(key);
}

function serviceStateLabel(word: string): string {
  const key = SERVICE_STATE_LABEL_KEYS[word];
  return key === undefined ? word : t(key);
}

/** One CPU percentage presentation: one decimal + the unit sign. The
 * wire number stays authoritative; this is display formatting only
 * (formatSize precedent). */
export function formatPercent(value: number): string {
  return `${value.toFixed(1)}%`;
}

/** Renders the System Overview view into `root` (called fresh on every
 * tab switch and locale change; the caller owns the node). */
export function renderOverviewView(root: HTMLElement): void {
  let status: StatusView | null = null;
  let statusError: Refusal | null = null;
  let setup: SetupState | null = null;
  let setupError: Refusal | null = null;
  let build: BuildView | null = null;
  let buildError: Refusal | null = null;
  let host: HostView | null = null;
  let hostError: Refusal | null = null;
  let history: StatusHistoryView | null = null;
  let historyError: Refusal | null = null;
  let topology: StorageSpaceTopology | null = null;
  let topologyError: Refusal | null = null;
  let services: NativeService[] | null = null;
  let servicesError: Refusal | null = null;
  // One PRIVATE guard per loop: the seven reads run concurrently at
  // mount; a shared counter would let a fast answer invalidate a slow
  // sibling (protectionView overviewSeq precedent).
  let statusSeq = 0;
  let setupSeq = 0;
  let buildSeq = 0;
  let hostSeq = 0;
  let historySeq = 0;
  let topologySeq = 0;
  let servicesSeq = 0;

  function render(): void {
    root.replaceChildren();
    renderHead();
    renderIdentity();
    renderHealth();
    renderHistory();
    renderStorage();
    renderServices();
  }

  function renderHead(): void {
    const reload = el(
      "button",
      {
        type: "button",
        class: "settings-action",
        "data-testid": "overview-reload",
        "data-i18n": "overview.reload",
      },
      t("overview.reload"),
    );
    reload.addEventListener("click", () => {
      void loadStatus();
      void loadSetup();
      void loadBuild();
      void loadHost();
      void loadHistory();
      void loadTopology();
      void loadServices();
    });
    root.append(pageHeader("overview.title", { actions: [reload] }));
  }

  /* --- identity (NAS name / timezone over the wizard state) --------------- */
  function renderIdentity(): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "overview-identity" });
    section.append(el("h4", { "data-i18n": "overview.identity.title" }, t("overview.identity.title")));
    if (setupError !== null) {
      section.append(errorBox("overview-identity-error", setupError));
      root.append(section);
      return;
    }
    if (setup === null) {
      section.append(skeleton("overview-identity-loading", { rows: 2 }));
      root.append(section);
      return;
    }
    section.append(
      fieldRow("overview.identity.name", setup.nasName.value ?? t("overview.identity.notSet"), "overview-identity-name"),
      fieldRow(
        "overview.identity.timezone",
        setup.timezone.value ?? t("overview.identity.notSet"),
        "overview-identity-timezone",
      ),
    );
    // naslo-jaq: both identity faces are wired. The version row is the
    // BUILD fact verbatim (build.ts honesty note: version = build
    // information, never a runtime semantic version); the hostname row is
    // the kernel's own (setup.nasName is the product name — two facts,
    // two faces). Each keeps its own tri-state: loading / typed refusal /
    // value; nothing is invented while a face has not answered.
    section.append(
      factRow(
        "overview.identity.version",
        "overview-identity-version",
        build,
        buildError,
        (b) => b.version,
      ),
      factRow(
        "overview.identity.hostname",
        "overview-identity-hostname",
        host,
        hostError,
        (h) => h.hostname,
      ),
    );
    root.append(section);
  }

  /** One identity fact over its own face: the value verbatim, the typed
   * refusal in place, or the loading word — never a placeholder. */
  function factRow<T>(
    labelKey: CatalogKey,
    testid: string,
    value: T | null,
    error: Refusal | null,
    pick: (v: T) => string,
  ): HTMLElement {
    const row = el("div", { class: "settings-field" });
    row.append(el("span", { class: "settings-fieldlabel", "data-i18n": labelKey }, t(labelKey)));
    if (error !== null) {
      row.append(
        errorBox(`${testid}-error`, error, { rootClass: "settings-inline-refusal" }),
      );
      return row;
    }
    if (value === null) {
      row.append(
        el("span", { class: "settings-empty", "data-testid": `${testid}-loading` }, t("settings.common.loading")),
      );
      return row;
    }
    row.append(el("span", { class: "settings-mono", "data-testid": testid }, pick(value)));
    return row;
  }

  /* --- health (CPU / Memory / temps / UPS over GET /status) ---------------- */
  function renderHealth(): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "overview-health" });
    section.append(el("h4", { "data-i18n": "overview.health.title" }, t("overview.health.title")));
    if (statusError !== null) {
      section.append(errorBox("overview-status-error", statusError));
      root.append(section);
      return;
    }
    if (status === null) {
      section.append(skeleton("overview-health-loading", { rows: 3 }));
      root.append(section);
      return;
    }
    section.append(
      fieldRow("overview.collectedAt", formatCollectedAt(status.collectedAt), "overview-collected-at"),
      cpuRow(status),
      memRow(status),
    );
    renderTemps(section, status);
    renderDisks(section, status);
    renderUps(section, status);
    renderNotes(section, status);
    root.append(section);
  }

  /** Disks (naslo-jaq): one row per device from the status face. Per-axis
   * absence stays absent — an Unknown axis renders "not observable" with
   * its reason; a 0 temperature is a REAL device-reported reading (virtio
   * machines report 0) and renders as 0, never as absence. An empty set
   * is the channel's own absence (reason in the notes), its own note. */
  function renderDisks(section: HTMLElement, status: StatusView): void {
    const block = el("div", { class: "settings-field", "data-testid": "overview-disks" });
    block.append(el("span", { class: "settings-fieldlabel", "data-i18n": "overview.disks.title" }, t("overview.disks.title")));
    if (status.disks.length === 0) {
      block.append(
        el(
          "span",
          { class: "settings-empty", "data-testid": "overview-disks-empty", "data-i18n": "overview.disks.empty" },
          t("overview.disks.empty"),
        ),
      );
      section.append(block);
      return;
    }
    const table = el("table", { class: "settings-table", "data-testid": "overview-disks-list" });
    const thead = el("thead");
    const headRow = el("tr");
    for (const key of [
      "overview.disks.col.device",
      "overview.disks.col.health",
      "overview.disks.col.temperature",
    ] as CatalogKey[]) {
      headRow.append(el("th", { "data-i18n": key }, t(key)));
    }
    thead.append(headRow);
    table.append(thead);
    const tbody = el("tbody");
    for (const disk of status.disks) {
      const row = el("tr", { class: "settings-row", "data-testid": "overview-disks-row" });
      row.append(el("td", { class: "settings-mono" }, disk.device));
      const healthCell = el("td", { class: "settings-mono", "data-testid": "overview-disk-health" });
      if (disk.healthPassed === undefined) {
        healthCell.append(
          el("span", { class: "settings-empty" }, t("overview.disks.unobservable")),
          disk.detail !== undefined ? el("div", { class: "settings-scope" }, disk.detail) : document.createDocumentFragment(),
        );
      } else {
        // naslo-9o28c: the boolean reads as its verdict word — a bare
        // "true"/"false" is not a human answer to "SMART health".
        healthCell.append(t(disk.healthPassed ? "overview.disks.health.passed" : "overview.disks.health.failed"));
      }
      row.append(healthCell);
      const tempCell = el("td", { class: "settings-mono", "data-testid": "overview-disk-temp" });
      if (disk.temperatureCelsius === undefined) {
        tempCell.append(el("span", { class: "settings-empty" }, t("overview.disks.unobservable")));
      } else {
        tempCell.append(String(disk.temperatureCelsius));
      }
      row.append(tempCell);
      tbody.append(row);
    }
    table.append(tbody);
    block.append(table);
    section.append(block);
  }

  /** Short-term resource history (naslo-jaq, 02-req §12): the ring's
   * samples as two sparklines (CPU% / memory-used%). Pure presentation —
   * the wire numbers stay authoritative; an empty ring is its own honest
   * note (in-memory only, empty after restart). */
  function renderHistory(): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "overview-history" });
    section.append(el("h4", { "data-i18n": "overview.history.title" }, t("overview.history.title")));
    if (historyError !== null) {
      section.append(errorBox("overview-history-error", historyError));
      root.append(section);
      return;
    }
    if (history === null) {
      section.append(skeleton("overview-history-loading", { rows: 2 }));
      root.append(section);
      return;
    }
    const samples = history.samples;
    if (samples.length < 2) {
      section.append(
        el(
          "p",
          { class: "settings-empty", "data-testid": "overview-history-empty", "data-i18n": "overview.history.empty" },
          t("overview.history.empty"),
        ),
      );
      root.append(section);
      return;
    }
    section.append(sparkline(samples, "overview-history-cpu", (s) => s.cpuPercent));
    section.append(sparkline(samples, "overview-history-mem", (s) =>
      s.mem === undefined ? undefined : (s.mem.usedBytes / s.mem.totalBytes) * 100,
    ));
    section.append(
      el("p", { class: "settings-scope", "data-testid": "overview-history-count" },
        `${samples.length} · ${samples[0]!.collectedAt} → ${samples[samples.length - 1]!.collectedAt}`),
    );
    root.append(section);
  }

  /** One sparkline: an SVG polyline over the samples that HAVE the axis
   * (absent samples are skipped, not folded to zero); the legend names
   * the axis and a text line names the fixed 0..100 percent scale
   * (naslo-wk6j light ticks). Values are percentages 0..100 by
   * construction of the axes picked here. */
  function sparkline(
    samples: StatusHistoryView["samples"],
    testid: string,
    pick: (s: StatusHistoryView["samples"][number]) => number | undefined,
  ): HTMLElement {
    const block = el("div", { class: "settings-field", "data-testid": testid });
    const values: number[] = [];
    for (const sample of samples) {
      const v = pick(sample);
      if (v !== undefined) values.push(v);
    }
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("class", "settings-spark");
    svg.setAttribute("viewBox", "0 0 100 24");
    svg.setAttribute("preserveAspectRatio", "none");
    svg.setAttribute("data-testid", `${testid}-chart`);
    if (values.length >= 2) {
      const poly = document.createElementNS("http://www.w3.org/2000/svg", "polyline");
      const pts = values.map((v, i) => {
        const x = (i / (values.length - 1)) * 100;
        const y = 23 - (Math.max(0, Math.min(100, v)) / 100) * 22;
        return `${x.toFixed(2)},${y.toFixed(2)}`;
      });
      poly.setAttribute("points", pts.join(" "));
      svg.append(poly);
    }
    block.append(svg);
    const legend = el("span", { class: "settings-scope" });
    legend.append(
      el("span", { "data-testid": `${testid}-legend` },
        testid === "overview-history-cpu" ? t("overview.history.cpu") : t("overview.history.mem")),
    );
    block.append(legend);
    // naslo-wk6j: light scale note — the polyline draws on a FIXED 0..100
    // percent band; its min/max is named right under the chart (text line,
    // not gridlines — no chart library).
    block.append(
      el("span", { class: "settings-scope", "data-testid": `${testid}-scale` }, t("overview.history.scale")),
    );
    return block;
  }

  /** CPU row: the reading or the sample's honest absence (nil = no
   * baseline/采集源缺席 — never zero, never "0%"). */
  function cpuRow(status: StatusView): HTMLElement {
    const row = el("div", { class: "settings-field", "data-testid": "overview-cpu" });
    row.append(
      el("span", { class: "settings-fieldlabel", "data-i18n": "overview.cpu" }, t("overview.cpu")),
    );
    if (status.cpuPercent === undefined) {
      row.append(
        el(
          "span",
          { class: "settings-empty", "data-testid": "overview-cpu-absent", "data-i18n": "overview.status.unobservable" },
          t("overview.status.unobservable"),
        ),
      );
    } else {
      row.append(el("span", { class: "settings-mono", "data-testid": "overview-cpu-value" }, formatPercent(status.cpuPercent)));
    }
    return row;
  }

  /** Memory row: the ledger's three byte counts (absent mem = the same
   * honest sample absence). */
  function memRow(status: StatusView): HTMLElement {
    const row = el("div", { class: "settings-field", "data-testid": "overview-mem" });
    row.append(
      el("span", { class: "settings-fieldlabel", "data-i18n": "overview.mem" }, t("overview.mem")),
    );
    if (status.mem === undefined) {
      row.append(
        el(
          "span",
          { class: "settings-empty", "data-testid": "overview-mem-absent", "data-i18n": "overview.status.unobservable" },
          t("overview.status.unobservable"),
        ),
      );
      return row;
    }
    row.append(
      cell("overview-mem-total", "overview.mem.total", formatSize(status.mem.totalBytes)),
      cell("overview-mem-used", "overview.mem.used", formatSize(status.mem.usedBytes)),
      cell("overview-mem-available", "overview.mem.available", formatSize(status.mem.availableBytes)),
    );
    return row;
  }

  function cell(testid: string, labelKey: CatalogKey, value: string): HTMLElement {
    const span = el("span", { class: "settings-scope", "data-testid": testid });
    span.append(
      el("span", { "data-i18n": labelKey }, t(labelKey)),
      el("span", { class: "settings-sep" }, ": "),
      el("span", { class: "settings-mono" }, value),
    );
    return span;
  }

  /** Temps: every zone verbatim; an EMPTY set is the host's "no sensors"
   * fact — its own honest note, never silence. */
  function renderTemps(section: HTMLElement, status: StatusView): void {
    const block = el("div", { class: "settings-field", "data-testid": "overview-temps" });
    block.append(el("span", { class: "settings-fieldlabel", "data-i18n": "overview.temps.title" }, t("overview.temps.title")));
    if (status.temps.length === 0) {
      block.append(
        el("span", { class: "settings-empty", "data-testid": "overview-temps-empty", "data-i18n": "overview.temps.empty" },
          t("overview.temps.empty")),
      );
      section.append(block);
      return;
    }
    const table = el("table", { class: "settings-table", "data-testid": "overview-temps-list" });
    const thead = el("thead");
    const headRow = el("tr");
    for (const key of ["overview.temps.col.name", "overview.temps.col.type", "overview.temps.col.celsius"] as CatalogKey[]) {
      headRow.append(el("th", { "data-i18n": key }, t(key)));
    }
    thead.append(headRow);
    table.append(thead);
    const tbody = el("tbody");
    for (const zone of status.temps) {
      const row = el("tr", { class: "settings-row", "data-testid": "overview-temps-row" });
      row.append(
        el("td", { class: "settings-mono" }, zone.name),
        el("td", { class: "settings-mono" }, zone.type ?? ""),
        el("td", { class: "settings-mono" }, String(zone.celsius)),
      );
      tbody.append(row);
    }
    table.append(tbody);
    block.append(table);
    section.append(block);
  }

  /** UPS: the observation verbatim (condition/reason are the domain's
   * words); nil = no UPS observation source configured. */
  function renderUps(section: HTMLElement, status: StatusView): void {
    const block = el("div", { class: "settings-field", "data-testid": "overview-ups" });
    block.append(el("span", { class: "settings-fieldlabel", "data-i18n": "overview.ups.title" }, t("overview.ups.title")));
    if (status.ups === undefined) {
      block.append(
        el("span", { class: "settings-empty", "data-testid": "overview-ups-absent", "data-i18n": "overview.ups.absent" },
          t("overview.ups.absent")),
      );
      section.append(block);
      return;
    }
    block.append(
      // naslo-9o28c: the condition enum renders its localized word (the
      // frozen vocabulary maps; unknown stays verbatim).
      cell("overview-ups-condition", "overview.ups.condition", upsConditionLabel(status.ups.condition)),
      cell("overview-ups-battery", "overview.ups.onBattery", String(status.ups.onBattery)),
    );
    if (status.ups.upsName !== undefined) {
      block.append(cell("overview-ups-name", "overview.ups.name", status.ups.upsName));
    }
    if (status.ups.reason !== undefined) {
      block.append(cell("overview-ups-reason", "overview.ups.reason", status.ups.reason));
    }
    section.append(block);
  }

  /** Diagnostics notes: the face's absence/partial-failure reasons,
   * verbatim (a diagnostics surface, never folded into judgement). */
  function renderNotes(section: HTMLElement, status: StatusView): void {
    if (status.notes === undefined || status.notes.length === 0) return;
    const box = el("div", { "data-testid": "overview-notes" });
    box.append(el("h4", { "data-i18n": "overview.notes.title" }, t("overview.notes.title")));
    const list = el("ul", { class: "settings-scanerrs" });
    for (const n of status.notes) {
      list.append(el("li", { class: "settings-mono", "data-testid": "overview-note" }, n));
    }
    box.append(list);
    section.append(box);
  }

  /* --- storage capacity (folded; server's deduped aggregate only) ---------- */
  function renderStorage(): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "overview-storage" });
    const details = el("details", { "data-testid": "overview-storage-details" }) as HTMLDetailsElement;
    const summary = el("summary", {
      class: "settings-fieldlabel",
      "data-testid": "overview-storage-summary",
      "data-i18n": "overview.storage.title",
    }, t("overview.storage.title"));
    details.append(summary);
    const body = el("div", { "data-testid": "overview-storage-body" });
    if (topologyError !== null) {
      const note = el("p", { class: "settings-scope", "data-testid": "overview-storage-unavailable" });
      note.append(el("span", { "data-i18n": "storage.topology.unavailable" }, t("storage.topology.unavailable")));
      body.append(note, errorBox("overview-storage-error", topologyError));
    } else if (topology === null) {
      body.append(skeleton("overview-storage-loading", { rows: 2 }));
    } else {
      const agg = topology.aggregate;
      body.append(
        cell("overview-storage-fscount", "storage.topology.fscount", String(agg.backendFsCount)),
        cell("overview-storage-total", "storage.topology.total", formatSize(agg.totalBytes)),
        cell("overview-storage-unobserved", "storage.topology.unobserved", String(agg.unobservedFs)),
        cell("overview-storage-unbound", "storage.topology.unbound", String(agg.unboundSpaces)),
      );
      for (const group of agg.groups) {
        const line = el("div", { class: "settings-scan", "data-testid": "overview-storage-group" });
        line.append(
          el("span", { class: "settings-mono" }, group.fsUuid),
          el("span", { class: "settings-sep" }, ": "),
          el("span", { class: "settings-mono", "data-testid": "overview-storage-group-spaces" },
            (group.spaceUids ?? []).join(", ")),
          el("span", { class: "settings-sep" }, " · "),
          el("span", { "data-i18n": "storage.topology.countedOnce" }, t("storage.topology.countedOnce")),
          el("span", { class: "settings-sep" }, " · "),
          group.observed
            ? el("span", { class: "settings-mono", "data-testid": "overview-storage-group-bytes" }, formatSize(group.bytesTotal))
            : el("span", { "data-i18n": "storage.topology.groupUnobserved", "data-testid": "overview-storage-group-unobserved" },
              t("storage.topology.groupUnobserved")),
        );
        body.append(line);
      }
    }
    details.append(body);
    section.append(details);
    root.append(section);
  }

  /* --- services (registry rows + identity verdict) -------------------------- */
  function renderServices(): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "overview-services" });
    section.append(el("h4", { "data-i18n": "overview.services.title" }, t("overview.services.title")));
    if (servicesError !== null) {
      section.append(errorBox("overview-services-error", servicesError));
      root.append(section);
      return;
    }
    if (services === null) {
      section.append(skeleton("overview-services-loading", { rows: 3 }));
      root.append(section);
      return;
    }
    if (services.length === 0) {
      section.append(
        el("p", { class: "settings-empty", "data-testid": "overview-services-empty", "data-i18n": "overview.services.empty" },
          t("overview.services.empty")),
      );
      root.append(section);
      return;
    }
    const table = el("table", { class: "settings-table", "data-testid": "overview-services-list" });
    const thead = el("thead");
    const headRow = el("tr");
    // naslo-mu545 实例内部化: the registry's creation word and identity
    // state are internal facts and are NOT columns. The row carries the
    // unit name (the provider-derived visible label), the live active/
    // enabled words, and the registry uid folded one click away.
    for (const key of [
      "overview.services.col.unit",
      "overview.services.col.active",
      "overview.services.col.enabled",
    ] as CatalogKey[]) {
      headRow.append(el("th", { "data-i18n": key }, t(key)));
    }
    thead.append(headRow);
    table.append(thead);
    const tbody = el("tbody");
    for (const s of services) {
      const row = el("tr", { class: "settings-row", "data-testid": "overview-service-row", "data-service-uid": s.uid });
      const unitCell = el("td", { class: "settings-mono" }, s.unit);
      // The registry uid stays internal (data-service-uid) and folds one
      // click away inside the unit cell — never a default column.
      const uidFold = el("details", { class: "settings-advanced",
        "data-testid": "overview-service-uid-fold" });
      uidFold.append(el("summary", { "data-i18n": "settings.common.advanced" },
        t("settings.common.advanced")));
      uidFold.append(el("span", { class: "settings-mono" }, s.uid));
      unitCell.append(uidFold);
      // A disputed identity pauses management writes: the operator gets a
      // plain-language note and the next step — never the raw state word
      // and never the internal dispute reason. The registry's state word
      // is matched case-insensitively (the wire carries the domain's own
      // casing).
      if (s.identityState.toLowerCase() === "disputed") {
        unitCell.append(el("div", { class: "settings-scope", "data-testid": "overview-service-dispute" },
          t("overview.services.disputed")));
      }
      row.append(
        unitCell,
        stateWordCell(s.active, `overview-service-active-${s.uid}`),
        stateWordCell(s.enabled, `overview-service-enabled-${s.uid}`),
      );
      tbody.append(row);
    }
    table.append(tbody);
    section.append(table);
    section.append(
      el("p", { class: "settings-scope", "data-testid": "overview-services-scope", "data-i18n": "overview.services.scope" },
        t("overview.services.scope")),
    );
    root.append(section);
  }

  /** One live state word (naslo-jaq): the systemd word verbatim when the
   * channel answered; "not observed" + the reason when it did not — the
   * absence word, never a guessed state. naslo-9o28c: the common systemd
   * words render their localized word (a user word, not unit jargon);
   * anything else stays verbatim. */
  function stateWordCell(word: NativeService["active"], testid: string): HTMLElement {
    const cell = el("td", { class: "settings-mono", "data-testid": testid });
    if (word === undefined) {
      cell.append(
        el("span", { class: "settings-empty" }, t("overview.services.state.unobserved")),
      );
      return cell;
    }
    if (!word.known) {
      cell.append(
        el("span", { class: "settings-empty" }, t("overview.services.state.unobserved")),
        word.detail !== undefined && word.detail !== ""
          ? el("div", { class: "settings-scope" }, word.detail)
          : document.createDocumentFragment(),
      );
      return cell;
    }
    cell.append(serviceStateLabel(word.word));
    return cell;
  }

  function fieldRow(labelKey: CatalogKey, value: string, testid: string): HTMLElement {
    const row = el("div", { class: "settings-field" });
    row.append(
      el("span", { class: "settings-fieldlabel", "data-i18n": labelKey }, t(labelKey)),
      el("span", { class: "settings-mono", "data-testid": testid }, value),
    );
    return row;
  }

  /** 采集时刻的本地化短格式(naslo-9o28c,同 dashboard formatCollectedAt 思路;
   * 不跨 app import,本地小函数)。wire 值仍是数据源——解析失败逐字呈现。 */
  function formatCollectedAt(iso: string): string {
    const date = new Date(iso);
    if (Number.isNaN(date.getTime())) return iso;
    const locale = languageStore.getState().locale;
    return new Intl.DateTimeFormat(locale === "zh" ? "zh-CN" : "en-US", {
      year: "numeric",
      month: "short",
      day: "numeric",
      hour: "2-digit",
      minute: "2-digit",
      hour12: false,
    }).format(date);
  }

  /* --- read loops (one private seq guard each) ------------------------------ */
  async function loadStatus(): Promise<void> {
    const mine = ++statusSeq;
    try {
      const res = await getStatus();
      if (mine !== statusSeq) return;
      status = res;
      statusError = null;
    } catch (e) {
      if (mine !== statusSeq) return;
      statusError = refuseOf(e);
    } finally {
      if (mine === statusSeq) render();
    }
  }

  async function loadSetup(): Promise<void> {
    const mine = ++setupSeq;
    try {
      const res = await getSetupState();
      if (mine !== setupSeq) return;
      setup = res;
      setupError = null;
    } catch (e) {
      if (mine !== setupSeq) return;
      setupError = refuseOf(e);
    } finally {
      if (mine === setupSeq) render();
    }
  }

  async function loadTopology(): Promise<void> {
    const mine = ++topologySeq;
    try {
      const res = await getSpaceTopology();
      if (mine !== topologySeq) return;
      topology = res;
      topologyError = null;
    } catch (e) {
      if (mine !== topologySeq) return;
      topologyError = refuseOf(e);
    } finally {
      if (mine === topologySeq) render();
    }
  }

  async function loadBuild(): Promise<void> {
    const mine = ++buildSeq;
    try {
      const res = await getBuild();
      if (mine !== buildSeq) return;
      build = res;
      buildError = null;
    } catch (e) {
      if (mine !== buildSeq) return;
      buildError = refuseOf(e);
    } finally {
      if (mine === buildSeq) render();
    }
  }

  async function loadHost(): Promise<void> {
    const mine = ++hostSeq;
    try {
      const res = await getHost();
      if (mine !== hostSeq) return;
      host = res;
      hostError = null;
    } catch (e) {
      if (mine !== hostSeq) return;
      hostError = refuseOf(e);
    } finally {
      if (mine === hostSeq) render();
    }
  }

  async function loadHistory(): Promise<void> {
    const mine = ++historySeq;
    try {
      const res = await getStatusHistory();
      if (mine !== historySeq) return;
      history = res;
      historyError = null;
    } catch (e) {
      if (mine !== historySeq) return;
      historyError = refuseOf(e);
    } finally {
      if (mine === historySeq) render();
    }
  }

  async function loadServices(): Promise<void> {
    const mine = ++servicesSeq;
    try {
      const res = await listNativeServices();
      if (mine !== servicesSeq) return;
      services = res;
      servicesError = null;
    } catch (e) {
      if (mine !== servicesSeq) return;
      servicesError = refuseOf(e);
    } finally {
      if (mine === servicesSeq) render();
    }
  }

  render();
  void loadStatus();
  void loadSetup();
  void loadBuild();
  void loadHost();
  void loadHistory();
  void loadTopology();
  void loadServices();
}
