/*
 * System Logs settings view (naslo-j7ic, qna/03 §B4) over the journal
 * read face — internal/api/logs.go via api/systemLogs.ts (that Go file
 * is the wire contract; this file only renders).
 *
 * Placement (§B1): System Logs sits in the Core System Overview family,
 * so it is a Settings tab of its own right after "System Overview"
 * (§11.1: each Settings tab is one Category; a filterable/paginated read
 * face is a Category, not a glance block inside overview).
 *
 * Scope (§B4 + openapi /api/v1/system-logs): NAS 自身 (scope=nas, unit
 * filter optional — absent merges the NAS's own units) and 已纳管服务
 * (scope=managed, unit required and registry-checked server-side).
 * Filter words pass through VERBATIM — scope/level option VALUES are the
 * contract's closed words (localized labels only, notificationRecords
 * discipline); the domain rejects anything else and the refusal renders
 * in place. Pagination is the contract's until-cursor walk backwards in
 * time ("Load older" = until=nextUntil); the face has NO streaming leg
 * and NO host-wide-journal scope (§B4's「高级查看」is outside this
 * contract) — nothing invented here.
 *
 * Unit suggestions: the <datalist> is input AID populated from the
 * EXISTING registry read (GET /api/v1/services, api/services.ts — the
 * same registry the managed-units source projects). A failed suggestion
 * read renders no options and no note: it is not a fact surface, the
 * query's own typed refusals are where honesty lives (NOT_FOUND for an
 * unlisted unit renders verbatim). The input stays free-form — the
 * client never copies the membership vocabulary.
 *
 * NOT on this page: the audit-events read face (uty.7). §B4 defines
 * System Logs as runtime journal facts (NAS + managed services); the
 * audit trail is principal-action accountability — a different family,
 * and its only consumption ruling belongs to its own ticket.
 *
 * Lifecycle: the shell re-renders this view on locale switches (filter
 * state survives — inputs write back into state on change); every read
 * loop carries a seq guard and stale answers are dropped, never applied
 * to a newer view.
 */
import { t, type CatalogKey } from "../../i18n.ts";
import {
  SYSTEM_LOG_LEVELS,
  SYSTEM_LOG_SCOPES,
  listSystemLogs,
  type SystemLogEntry,
} from "../../api/systemLogs.ts";
import { listNativeServices } from "../../api/services.ts";
import { el } from "../../ui/dom.ts";
import { errorBox, refuseOf, type Refusal } from "../../ui/refusal.ts";
import { pageHeader } from "../../ui/pageHeader.ts";
import { skeleton } from "../../ui/skeleton.ts";

/** The i18n label key for one frozen scope word (closed set — the map is
 * total over SYSTEM_LOG_SCOPES). */
const SCOPE_LABEL_KEYS: Record<(typeof SYSTEM_LOG_SCOPES)[number], CatalogKey> = {
  nas: "settings.logs.scope.nas",
  managed: "settings.logs.scope.managed",
};

/** The i18n label key for one frozen journal priority word (closed set —
 * the map is total over SYSTEM_LOG_LEVELS). */
const LEVEL_LABEL_KEYS: Record<(typeof SYSTEM_LOG_LEVELS)[number], CatalogKey> = {
  emerg: "settings.logs.level.emerg",
  alert: "settings.logs.level.alert",
  crit: "settings.logs.level.crit",
  err: "settings.logs.level.err",
  warning: "settings.logs.level.warning",
  notice: "settings.logs.level.notice",
  info: "settings.logs.level.info",
  debug: "settings.logs.level.debug",
};

/** Renders the System Logs view into `root` (called fresh on every tab
 * switch and locale change; the caller owns the node). */
export function renderLogsView(root: HTMLElement): void {
  // Filter state (written back on every change so a locale re-render
  // keeps the user's filters). level "" = no filter (the domain's
  // wildcard); scope defaults to the NAS's own stream.
  let scope = "nas";
  let unit = "";
  let level = "";

  // Page state: the accumulated newest-first walk (fresh loads reset it,
  // "Load older" appends). nextUntil is the contract's resume cursor;
  // partial is the page's own truncation declaration.
  let entries: SystemLogEntry[] = [];
  let hasMore = false;
  let nextUntil = "";
  let partial = false;
  let loading = false;
  let loadingOlder = false;
  let error: Refusal | null = null;
  let olderError: Refusal | null = null;
  let seq = 0;

  // Unit-suggestion registry read (input aid only — see header).
  let units: string[] = [];
  let unitsSeq = 0;

  function render(): void {
    root.replaceChildren();
    renderFilters();
    renderResults();
  }

  /* --- filter bar ------------------------------------------------------------ */
  function renderFilters(): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "settings-logs-filters" });
    section.append(pageHeader("settings.logs.title", {
      level: 4,
      descriptionKey: "settings.logs.description",
      actions: [loadButton()],
    }));

    const form = el("div", { class: "settings-form", "data-testid": "settings-logs-filter-form" });

    const scopeSelect = el("select", {
      class: "settings-logs-select",
      "data-testid": "settings-logs-scope",
    }) as HTMLSelectElement;
    for (const word of SYSTEM_LOG_SCOPES) {
      const opt = el("option", { value: word }, t(SCOPE_LABEL_KEYS[word]));
      if (word === scope) opt.selected = true;
      scopeSelect.append(opt);
    }
    scopeSelect.addEventListener("change", () => {
      scope = scopeSelect.value;
    });

    const unitInput = el("input", {
      class: "settings-logs-unit",
      type: "text",
      autocomplete: "off",
      "data-testid": "settings-logs-unit",
      placeholder: t("settings.logs.unit.placeholder"),
      list: "settings-logs-unit-options",
    }) as HTMLInputElement;
    unitInput.value = unit;
    unitInput.addEventListener("input", () => {
      unit = unitInput.value;
    });
    const datalist = el("datalist", { id: "settings-logs-unit-options", "data-testid": "settings-logs-unit-options" });
    for (const u of units) {
      datalist.append(el("option", { value: u }));
    }

    const levelSelect = el("select", {
      class: "settings-logs-select",
      "data-testid": "settings-logs-level",
    }) as HTMLSelectElement;
    const anyOpt = el("option", { value: "" }, t("settings.logs.level.any"));
    if (level === "") anyOpt.selected = true;
    levelSelect.append(anyOpt);
    for (const word of SYSTEM_LOG_LEVELS) {
      const opt = el("option", { value: word }, t(LEVEL_LABEL_KEYS[word]));
      if (word === level) opt.selected = true;
      levelSelect.append(opt);
    }
    levelSelect.addEventListener("change", () => {
      level = levelSelect.value;
    });

    form.append(
      labeled("settings.logs.scope", scopeSelect),
      labeled("settings.logs.unit", unitInput),
      labeled("settings.logs.level", levelSelect),
      // The datalist rides in the tree (an orphaned datalist suggests
      // nothing and satisfies no query).
      datalist,
    );
    section.append(form);
    section.append(
      el("p", { class: "settings-scope", "data-testid": "settings-logs-level-hint", "data-i18n": "settings.logs.level.hint" },
        t("settings.logs.level.hint")),
    );
    root.append(section);
  }

  function loadButton(): HTMLButtonElement {
    const btn = el("button", {
      type: "button",
      class: "settings-action settings-action-primary",
      "data-testid": "settings-logs-load",
      "data-i18n": "settings.logs.load",
    }, t("settings.logs.load"));
    btn.addEventListener("click", () => void loadFresh());
    return btn;
  }

  function labeled(labelKey: CatalogKey, input: HTMLElement): HTMLElement {
    const wrap = el("label", { class: "settings-field" });
    wrap.append(
      el("span", { class: "settings-fieldlabel", "data-i18n": labelKey }, t(labelKey)),
      input,
    );
    return wrap;
  }

  /* --- results ---------------------------------------------------------------- */
  function renderResults(): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "settings-logs-results" });

    if (error !== null) {
      section.append(errorBox("settings-logs-error", error));
      root.append(section);
      return;
    }
    if (loading) {
      section.append(skeleton("settings-logs-loading", { rows: 4 }));
      root.append(section);
      return;
    }

    if (partial) {
      section.append(
        el("p", { class: "settings-scope", "data-testid": "settings-logs-partial", "data-i18n": "settings.logs.partial" },
          t("settings.logs.partial")),
      );
    }

    if (entries.length === 0) {
      section.append(
        el("p", { class: "settings-empty", "data-testid": "settings-logs-empty" }, t("settings.logs.empty")),
      );
    } else {
      const table = el("table", { class: "settings-table", "data-testid": "settings-logs-list" });
      const thead = el("thead");
      const headRow = el("tr");
      for (const key of ["settings.logs.col.at", "settings.logs.col.message"] as CatalogKey[]) {
        headRow.append(el("th", { "data-i18n": key }, t(key)));
      }
      thead.append(headRow);
      table.append(thead);
      const tbody = el("tbody");
      for (const entry of entries) {
        tbody.append(entryRow(entry));
      }
      table.append(tbody);
      section.append(table);
    }

    if (olderError !== null) section.append(errorBox("settings-logs-older-error", olderError));
    if (hasMore) {
      const older = el("button", {
        type: "button",
        class: "settings-action",
        "data-testid": "settings-logs-older",
        "data-i18n": "settings.logs.older",
      }, t("settings.logs.older"));
      older.disabled = loadingOlder;
      older.addEventListener("click", () => void loadOlder());
      section.append(older);
    }
    root.append(section);
  }

  function entryRow(entry: SystemLogEntry): HTMLElement {
    const row = el("tr", { class: "settings-logrow", "data-testid": "settings-logs-row" });
    row.append(
      el("td", { class: "settings-mono", "data-testid": "settings-logs-row-at" }, entry.at),
      el("td", { class: "settings-mono settings-logmsg", "data-testid": "settings-logs-row-message" }, entry.message),
    );
    return row;
  }

  /* --- read loops --------------------------------------------------------------- */
  function currentQuery(older: boolean): Parameters<typeof listSystemLogs>[0] {
    const q: Parameters<typeof listSystemLogs>[0] = { scope };
    if (unit.trim() !== "") q.unit = unit.trim();
    if (level !== "") q.level = level;
    if (older && nextUntil !== "") q.until = nextUntil;
    return q;
  }

  async function loadFresh(): Promise<void> {
    if (loading) return;
    const mine = ++seq;
    loading = true;
    error = null;
    olderError = null;
    entries = [];
    hasMore = false;
    nextUntil = "";
    partial = false;
    render();
    try {
      const page = await listSystemLogs(currentQuery(false));
      if (mine !== seq) return;
      entries = page.entries;
      hasMore = page.hasMore;
      nextUntil = page.nextUntil ?? "";
      partial = page.partial;
    } catch (e) {
      if (mine !== seq) return;
      error = refuseOf(e);
    } finally {
      // Reset the in-flight flag UNCONDITIONALLY (naslo-o4q9): Load and
      // Load older share `seq`, so an interleaved loadOlder (it bumps the
      // counter) would otherwise leave `loading` stuck true and the Load
      // verb permanently guarded out. The flag says "a fresh load is in
      // flight" — when THIS continuation ends, none is, whatever won the
      // race. Rendering stays seq-guarded: a superseded generation never
      // paints.
      loading = false;
      if (mine === seq) render();
    }
  }

  async function loadOlder(): Promise<void> {
    if (loadingOlder || nextUntil === "") return;
    const mine = ++seq;
    loadingOlder = true;
    olderError = null;
    render();
    try {
      const page = await listSystemLogs(currentQuery(true));
      if (mine !== seq) return;
      entries = [...entries, ...page.entries];
      hasMore = page.hasMore;
      nextUntil = page.nextUntil ?? "";
      partial = partial || page.partial;
    } catch (e) {
      if (mine !== seq) return;
      olderError = refuseOf(e);
    } finally {
      // Same unconditional reset as loadFresh (naslo-o4q9): an
      // interleaved Load bumps `seq`, and the older branch's
      // `mine === seq` finally would leave `loadingOlder` stuck true —
      // the "load older" button greyed until the tab is re-entered.
      // Rendering stays seq-guarded (the fresh generation owns the
      // paint after the interleave).
      loadingOlder = false;
      if (mine === seq) render();
    }
  }

  async function loadUnits(): Promise<void> {
    const mine = ++unitsSeq;
    try {
      const services = await listNativeServices();
      if (mine !== unitsSeq) return;
      units = services.map((s) => s.unit);
      render();
    } catch {
      // Input-aid absence is honest silence (header); the query's own
      // refusals are the fact surface. Never retried here.
    }
  }

  render();
  void loadFresh();
  void loadUnits();
}
