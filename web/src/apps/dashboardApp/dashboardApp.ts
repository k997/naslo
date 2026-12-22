/*
 * Dashboard App body — the §5 rewrite (naslo-omsy; supersede the qna/07
 * nine-face glance of naslo-9fl). The Dashboard is an ORDINARY closable
 * singleton App Window whose default content is EXACTLY the spec §5
 * five data groups. Storage and metrics lead the primary overview; the
 * secondary rail carries shortcuts, network status, and tasks:
 *
 *   1. dashboard-health   NAS 名称与系统健康 — NAS name (GET /api/v1/setup,
 *      the recorded wizard identity; SKIPPED → the honest "(not set)" word,
 *      refusal → in-place error, never a guessed name) + system health
 *      (GET /api/v1/status: collectedAt / temps / UPS / diagnostics notes;
 *      CPU + memory live in block 2 now).
 *   2. dashboard-metrics  CPU、内存实时指标 — big numbers (24–28px/600,
 *      see dashboard.css) from the status snapshot (nil cpu/mem = the
 *      sample's own "not observable" absence, never zero). CPU and memory
 *      remain paired on phones; secondary memory bytes are expandable.
 *   3. dashboard-history  资源变化趋势图 — GET /api/v1/status/history as
 *      two thin hand-drawn SVG polylines (no dependency, stroke 2px with
 *      vector-effect non-scaling-stroke), shown only after five samples
 *      span at least one minute and labelled with their measured range;
 *      updates animate over 200ms
 *      (rAF interpolation, skipped under prefers-reduced-motion; the CSS
 *      side carries the matching @media kill-switch for the width
 *      transitions). An empty or insufficient ring renders an honest
 *      note, never a fabricated flat line.
 *   4. dashboard-storage  存储空间及容量使用 — spaces rows (shared
 *      management/availability labels; unknown values stay verbatim), disk summary +
 *      scan coverage, and the OPTIONAL topology face's deduped capacity
 *      aggregate (§3.1 容量不重复累加 — numbers come only from the server's
 *      projection; a 404 unwired face renders the honest unavailable note).
 *      One segmented composition bar: each segment shows an observed
 *      filesystem group's share of the deduplicated total (server bytes ÷
 *      server total — presentation arithmetic, not a client-side re-sum).
 *      The percentage legend names that denominator; the absence of
 *      used-space data and raw identifiers stay in technical details.
 *      Unobserved groups render the domain's own "not counted as zero"
 *      word and never get an invented segment.
 *   5. dashboard-tasks    后台任务与通知摘要 — recent operations
 *      (GET /api/v1/operations, six-state vocabulary labeled,
 *      interrupted stays its OWN state, known kinds get a user label,
 *      raw kinds stay in the technical detail) and the
 *      unread notification slice (GET /api/v1/notifications, readAt's
 *      absence sieved client-side, naslo-cmaf).
 *
 * The former key-services block left with the rewrite: services is not in
 * §5's default content list (api/services.ts stays for its other
 * consumers); jumps to the owning apps remain on the two blocks that have
 * one (storage → settings, network → network — 复杂操作跳转对应 App, §5).
 *
 * Copy: visible UI wording and documented status labels live in i18n.ts.
 * Original API values remain available in the relevant detail disclosures.
 *
 * Lifecycle: one PRIVATE seq guard per read face (the reads run
 * concurrently at mount and must not invalidate each other); in-flight
 * answers are dropped, never applied to a stale view. Status + history
 * re-poll on a 5s cadence so blocks 2/3 are actually live (the §7 chart
 * update transition needs real updates) — through the shared
 * ui/panelPoll.ts loop (naslo-l7g4): hidden ticks skip their fetches at
 * a ×5 backoff and the visibilitychange leg refreshes on return. Every
 * face also re-reads on the head reload button. The view re-renders on
 * locale switches and tears its subscriptions + poll loop down when the
 * window closes.
 */
import "../../styles/dashboard.css";
import { languageStore, t, type CatalogKey } from "../../i18n.ts";
import { listNotificationRecords, type NotificationsListResult } from "../../api/notificationRecords.ts";
import { listOperations, OPERATION_STATES, type OperationState, type OperationsListResult } from "../../api/operations.ts";
import { observeNetwork, type NetworkObservation } from "../../api/network.ts";
import { capabilitiesStore, managerAxes } from "../../store/capabilities.ts";
import { getSetupState, type SetupState } from "../../api/setup.ts";
import { errorBox as sharedErrorBox, refuseOf } from "../../ui/refusal.ts";
import { skeleton } from "../../ui/skeleton.ts";
import { appIcon, functionalIcon } from "../../ui/icons/index.ts";
import { windowManager } from "../../wm/windowManager.ts";
import { openTaskCenter } from "../../shell/taskCenter.ts";
import type { WindowRecord } from "../../wm/types.ts";
import { el } from "./dom.ts";
import {
  getStatus,
  getStatusHistory,
  listSpaces,
  listDisks,
  getSpaceTopology,
  formatSize,
  formatPercent,
  type Refusal,
  type StatusView,
  type StatusHistoryView,
  type StorageSpacesResponse,
  type StorageDisksResponse,
  type StorageSpaceTopology,
} from "./data.ts";
import { storageAvailabilityLabel, storageManagementLabel } from "../storageLabels.ts";
import { mountPanelPoll } from "../../ui/panelPoll.ts";

/** The six-state wire vocabulary → localized LABEL keys (frozen
 * vocabulary mapping, qna/07 §I.3). Unknown words are NOT mapped — they
 * render verbatim at the call site. */
const OPERATION_STATE_LABELS: Record<OperationState, CatalogKey> = {
  queued: "dashboard.ops.state.queued",
  running: "dashboard.ops.state.running",
  succeeded: "dashboard.ops.state.succeeded",
  failed: "dashboard.ops.state.failed",
  cancelled: "dashboard.ops.state.cancelled",
  interrupted: "dashboard.ops.state.interrupted",
};

/** One operation state word → its localized label; a word outside the
 * frozen six comes back verbatim (never folded, never invented). */
export function operationStateLabel(state: string): string {
  if ((OPERATION_STATES as readonly string[]).includes(state)) {
    return t(OPERATION_STATE_LABELS[state as OperationState]);
  }
  return state;
}

/** The notification severity word stays verbatim as the chip's text; only
 * the chip's TONE maps the standard vocabulary (critical/fatal/error →
 * danger, warn → warning) — anything else keeps the neutral chip. */
export function severityChipClass(severity: string): string {
  const s = severity.toUpperCase();
  if (s.includes("CRIT") || s.includes("FATAL") || s.includes("ERR")) {
    return "dashboard-sevchip dashboard-sevchip-bad";
  }
  if (s.includes("WARN")) return "dashboard-sevchip dashboard-sevchip-warn";
  return "dashboard-sevchip";
}

/** naslo-cmaf: how many unread rows the notifications slice shows. */
const ALERTS_SHOWN = 8;
/** naslo-cmaf: the page size sieved for unread rows. The READ fact is
 * readAt's ABSENCE — "unread" is not a word on the delivery-state axis
 * (internal/domain/notify/query.go refuses it with typed SCHEMA_INVALID),
 * so the slice fetches a wider newest-first page and filters here. 100 is
 * the domain default, inside the validated 1..500 window (query.go
 * ListDefaultLimit/ListMaxLimit). */
const ALERTS_FETCH_LIMIT = 100;

/** How many recent operations the summary shows. */
const OPS_SHOWN = 8;

/* Health badge labels; the unknown tone reuses dashboard.identity.unknown. */
const BADGE_HEALTHY_KEY: CatalogKey = "dashboard.health.badge.healthy";
const BADGE_UNHEALTHY_KEY: CatalogKey = "dashboard.health.badge.unhealthy";

/** A trend needs enough distinct observations over time to be informative.
 * The host health cache refreshes at half its 30s freshness window; five
 * observations across at least one minute avoid drawing a chart from a
 * couple of near-simultaneous readings. */
const MIN_TREND_SAMPLES = 5;
const MIN_TREND_SPAN_MS = 60_000;

const OPERATION_KIND_LABELS: Readonly<Record<string, CatalogKey>> = {
  "protection.backup.run": "dashboard.ops.kind.backup",
  "protection.snapshot.create": "dashboard.ops.kind.snapshot",
};

type HistorySample = StatusHistoryView["samples"][number];
interface TimedHistoryValue {
  at: number;
  value: number;
}

function historyAxisValues(
  samples: readonly HistorySample[],
  read: (sample: HistorySample) => number | undefined,
): TimedHistoryValue[] {
  const points: TimedHistoryValue[] = [];
  for (const sample of samples) {
    const value = read(sample);
    const at = Date.parse(sample.collectedAt);
    if (value !== undefined && Number.isFinite(value) && Number.isFinite(at)) points.push({ at, value });
  }
  return points.sort((a, b) => a.at - b.at);
}

function hasEnoughHistory(points: readonly TimedHistoryValue[]): boolean {
  if (points.length < MIN_TREND_SAMPLES) return false;
  const first = points[0];
  const last = points[points.length - 1];
  return first !== undefined && last !== undefined && last.at - first.at >= MIN_TREND_SPAN_MS;
}

function historyValueRangeText(points: readonly TimedHistoryValue[]): string | null {
  if (points.length < 2) return null;
  const first = points[0]?.at;
  const last = points[points.length - 1]?.at;
  if (first === undefined || last === undefined || last <= first) return null;
  const span = last - first;
  const seconds = Math.max(1, Math.round(span / 1000));
  const minutes = Math.floor(seconds / 60);
  const remainder = seconds % 60;
  const range = seconds < 60
    ? t("dashboard.history.duration.seconds").replace("{n}", String(seconds))
    : remainder === 0
      ? t("dashboard.history.duration.minutes").replace("{n}", String(minutes))
      : t("dashboard.history.duration.minutesSeconds")
        .replace("{minutes}", String(minutes))
        .replace("{seconds}", String(remainder));
  return t("dashboard.history.range")
    .replace("{range}", range)
    .replace("{samples}", String(points.length));
}

function historySampleRangeText(samples: readonly HistorySample[]): string | null {
  const points = samples
    .map((sample) => ({ at: Date.parse(sample.collectedAt), value: 0 }))
    .filter((point) => Number.isFinite(point.at))
    .sort((a, b) => a.at - b.at);
  return historyValueRangeText(points);
}

function formatCollectedAt(value: string): string {
  const timestamp = Date.parse(value);
  if (!Number.isFinite(timestamp)) return t("dashboard.health.collectedAt.unavailable");
  const locale = languageStore.getState().locale === "zh" ? "zh-CN" : "en-US";
  return new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" }).format(timestamp);
}

/** naslo-9o28c (操作行相对时间): the operation's creation moment as a
 * coarse relative age ("3 minutes ago") — the at-a-glance face for rows
 * whose freshness matters more than their clock time. An unparseable wire
 * value stays verbatim; a future timestamp (clock skew) reads as just
 * now rather than a negative count. */
function formatRelativeAge(value: string): string {
  const timestamp = Date.parse(value);
  if (!Number.isFinite(timestamp)) return value;
  const elapsedMs = Date.now() - timestamp;
  if (elapsedMs < 60000) return t("dashboard.time.just-now");
  const minutes = Math.floor(elapsedMs / 60000);
  if (minutes < 60) return t("dashboard.time.minutes-ago").replace("{n}", String(minutes));
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return t("dashboard.time.hours-ago").replace("{n}", String(hours));
  return t("dashboard.time.days-ago").replace("{n}", String(Math.floor(hours / 24)));
}

function upsSummaryKey(ups: NonNullable<StatusView["ups"]>): CatalogKey {
  switch (ups.condition) {
    case "ONLINE":
      return ups.onBattery ? "dashboard.health.ups.unconfirmed" : "dashboard.health.ups.mains";
    case "ON_BATTERY":
      return ups.onBattery ? "dashboard.health.ups.battery" : "dashboard.health.ups.unconfirmed";
    case "LOW_BATTERY":
      return ups.onBattery ? "dashboard.health.ups.batteryLow" : "dashboard.health.ups.mainsBatteryLow";
    case "FORCED_SHUTDOWN":
      return "dashboard.health.ups.shutdown";
    case "UNKNOWN":
    default:
      return "dashboard.health.ups.unconfirmed";
  }
}

function capacityShareLabel(share: number): string {
  if (share > 0 && Math.round(share * 10) === 0) return t("dashboard.storage.capacity.shareBelowTenth");
  return formatPercent(share);
}

function operationKindKey(kind: string): CatalogKey {
  return OPERATION_KIND_LABELS[kind] ?? "dashboard.ops.kind.other";
}

function networkLinkStatus(network: NetworkObservation): CatalogKey {
  if (network.links.some((link) => link.state === "UP")) return "dashboard.network.status.connected";
  if (network.links.length === 0) return "dashboard.network.status.noLinks";
  if (network.links.every((link) => link.state === "DOWN")) return "dashboard.network.status.disconnected";
  return "dashboard.network.status.unconfirmed";
}

/** The UPS vocabulary is only allowed to affect the glance badge when its
 * value is recognized and internally consistent. Connection/power state
 * is shown separately and is not presented as a health verdict. */
const UPS_CONDITIONS = ["ONLINE", "ON_BATTERY", "LOW_BATTERY", "FORCED_SHUTDOWN", "UNKNOWN"] as const;

function hasUnconfirmedUps(ups: NonNullable<StatusView["ups"]>): boolean {
  if (!(UPS_CONDITIONS as readonly string[]).includes(ups.condition)) return true;
  return upsSummaryKey(ups) === "dashboard.health.ups.unconfirmed";
}

/** Health-badge tone over the status face (the ONLY honesty-safe
 * mapping):
 *   unknown — no answer yet, a typed refusal, diagnostics notes on the
 *     snapshot (the server had something to say — a clean "normal"
 *     claim would not be honest), or the UPS observation's own
 *     "UNKNOWN" condition;
 *   bad     — an explicit battery event (ON_BATTERY / LOW_BATTERY /
 *     FORCED_SHUTDOWN);
 *   ok      — a fresh snapshot with nothing to flag. Never invented:
 *     without a snapshot there IS no health word. */
type HealthTone = "ok" | "bad" | "unknown";

/** Live re-poll cadence for the status snapshot + history ring (blocks
 * 2/3). The ring is server-side process memory; 5s keeps the charts
 * moving without leaning on the host. Exported for the cadence pin tests
 * (panelPoll.ts convention: cadence constants stay in the adopter
 * module). */
export const POLL_MS = 5000;

/** Hidden-tab backoff multiplier (naslo-l7g4): the shared panelPoll loop
 * skips a hidden tick's fetches and reschedules at cadence × factor —
 * the same ×5 the shell panels and the mediaApp admin scan poll run. */
export const DASHBOARD_HIDDEN_BACKOFF_FACTOR = 5;

/* --- trend chart (hand-drawn SVG, no dependency) --------------------------- */

const SVG_NS = "http://www.w3.org/2000/svg";
/** §7 Chart Update: 200ms — the polyline's points interpolate over this
 * window; the width bars get the same duration via CSS. */
const CHART_UPDATE_MS = 200;

/** Points for one polyline over percentage values on the fixed 0..100
 * band (viewBox 100×24). Shared by the animated history charts and the
 * stat cards' static mini sparks. */
function sparkPointsAttr(vals: readonly number[]): string {
  if (vals.length < 2) return "";
  const parts: string[] = [];
  for (let i = 0; i < vals.length; i++) {
    const x = (i / (vals.length - 1)) * 100;
    const y = 23 - (Math.max(0, Math.min(100, vals[i]!)) / 100) * 22;
    parts.push(`${x.toFixed(2)},${y.toFixed(2)}`);
  }
  return parts.join(" ");
}

/** The bottom grid baseline (one 1px line in the border color at the
 * 0% edge of the 0..100 band) — every spark carries it. */
function sparkBaseline(): SVGLineElement {
  const line = document.createElementNS(SVG_NS, "line");
  line.setAttribute("class", "dashboard-spark-baseline");
  line.setAttribute("x1", "0");
  line.setAttribute("y1", "23");
  line.setAttribute("x2", "100");
  line.setAttribute("y2", "23");
  line.setAttribute("vector-effect", "non-scaling-stroke");
  return line;
}

function sparkTopline(): SVGLineElement {
  const line = document.createElementNS(SVG_NS, "line");
  line.setAttribute("class", "dashboard-spark-guide");
  line.setAttribute("x1", "0");
  line.setAttribute("y1", "1");
  line.setAttribute("x2", "100");
  line.setAttribute("y2", "1");
  line.setAttribute("vector-effect", "non-scaling-stroke");
  return line;
}

function sparkMidline(): SVGLineElement {
  const line = document.createElementNS(SVG_NS, "line");
  line.setAttribute("class", "dashboard-spark-guide");
  line.setAttribute("x1", "0");
  line.setAttribute("y1", "11.5");
  line.setAttribute("x2", "100");
  line.setAttribute("y2", "11.5");
  line.setAttribute("vector-effect", "non-scaling-stroke");
  return line;
}

/** prefers-reduced-motion probe. jsdom (and other non-CSS hosts) carry no
 * matchMedia — absence of the API is NOT a reduced-motion claim, so the
 * probe answers false there instead of throwing. */
function prefersReducedMotion(): boolean {
  try {
    return window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  } catch {
    return false;
  }
}

/** One thin line chart: a polyline over percentage values on a fixed
 * 0..100 band (viewBox 100×24). setValues() redraws instantly on shape
 * changes (first draw, axis-carrying sample count changed, reduced
 * motion, no rAF host) and otherwise interpolates the existing points to
 * the new ones over CHART_UPDATE_MS — the §7 update transition. Absent
 * axis values are skipped upstream, never folded to zero. */
interface TrendChart {
  root: SVGSVGElement;
  setValues(values: readonly (number | undefined)[]): void;
}

function createTrendChart(testid: string): TrendChart {
  const svg = document.createElementNS(SVG_NS, "svg");
  svg.setAttribute("class", "dashboard-spark");
  svg.setAttribute("viewBox", "0 0 100 24");
  svg.setAttribute("preserveAspectRatio", "none");
  svg.setAttribute("data-testid", testid);
  // non-scaling-stroke: the viewBox stretches non-uniformly (wide, short
  // box); without it the "2px line" would smear with the x-scale.
  const topline = sparkTopline();
  const baseline = sparkBaseline();
  const midline = sparkMidline();
  const poly = document.createElementNS(SVG_NS, "polyline");
  poly.setAttribute("vector-effect", "non-scaling-stroke");
  svg.append(topline, midline, baseline, poly);

  let shown: number[] = [];
  let raf = 0;

  const draw = (vals: readonly number[]): void => {
    poly.setAttribute("points", sparkPointsAttr(vals));
    shown = vals.slice();
  };

  function setValues(next: readonly (number | undefined)[]): void {
    const target: number[] = [];
    for (const v of next) {
      if (v !== undefined) target.push(v);
    }
    if (raf !== 0 && typeof window.cancelAnimationFrame === "function") {
      window.cancelAnimationFrame(raf);
      raf = 0;
    }
    if (
      target.length < 2 ||
      shown.length !== target.length ||
      prefersReducedMotion() ||
      typeof window.requestAnimationFrame !== "function"
    ) {
      draw(target);
      return;
    }
    const from = shown.slice();
    const start = performance.now();
    const step = (now: number): void => {
      const k = Math.min(1, (now - start) / CHART_UPDATE_MS);
      const eased = 1 - (1 - k) * (1 - k);
      const mixed = target.map((v, i) => from[i]! + (v - from[i]!) * eased);
      poly.setAttribute("points", sparkPointsAttr(mixed));
      if (k < 1) {
        raf = window.requestAnimationFrame(step);
      } else {
        raf = 0;
        shown = target.slice();
      }
    };
    raf = window.requestAnimationFrame(step);
  }

  return { root: svg, setValues };
}

/** Renders the Dashboard body for one window record (called fresh on
 * locale change; the caller owns the node). */
export function renderDashboardApp(record: WindowRecord): HTMLElement {
  const root = el("div", { class: "dashboard", "data-testid": `app-dashboard-${record.id}` });

  // One slot per face: null = not answered yet (loading), refusal =
  // answered with a typed error. Absence INSIDE an answer is the face's
  // own vocabulary and renders as such.
  let setup: SetupState | null = null;
  let setupError: Refusal | null = null;
  let status: StatusView | null = null;
  let statusError: Refusal | null = null;
  let history: StatusHistoryView | null = null;
  let historyError: Refusal | null = null;
  let spaces: StorageSpacesResponse | null = null;
  let spacesError: Refusal | null = null;
  let disks: StorageDisksResponse | null = null;
  let disksError: Refusal | null = null;
  let topology: StorageSpaceTopology | null = null;
  let topologyError: Refusal | null = null;
  let network: NetworkObservation | null = null;
  let networkError: Refusal | null = null;
  let networkRateNote: HTMLElement | null = null;
  let alerts: NotificationsListResult | null = null;
  let alertsError: Refusal | null = null;
  let operations: OperationsListResult | null = null;
  let operationsError: Refusal | null = null;

  // One PRIVATE guard per loop (overviewView precedent): the reads run
  // concurrently at mount; a shared counter would let a fast answer
  // invalidate a slow sibling.
  let setupSeq = 0;
  let statusSeq = 0;
  let historySeq = 0;
  let spacesSeq = 0;
  let disksSeq = 0;
  let topologySeq = 0;
  let networkSeq = 0;
  let alertsSeq = 0;
  let operationsSeq = 0;

  // Trend charts persist across data applies (the 200ms interpolation
  // needs the SAME nodes); only a locale re-render rebuilds them.
  let cpuChart: TrendChart | null = null;
  let memChart: TrendChart | null = null;

  // Per-face patch slots: data answers patch their slot in place (charts
  // and DOM state survive); the full render() below only runs at mount
  // and on locale switches.
  const nasNameNode = el("h1", { class: "dashboard-nasname", "data-testid": "dashboard-nas-name" });
  /** The head's health chip: tone (data-tone) + word derive ONLY from
   * the status face (see healthTone). Persists across data applies like
   * nasNameNode. */
  const healthBadge = el("span", { class: "dashboard-healthbadge", "data-testid": "dashboard-health-badge" });
  const slotIdentity = el("div", { "data-testid": "dashboard-identity-slot" });
  const slotUnavailable = el("div", { "data-testid": "dashboard-unavailable-slot", hidden: "true" });
  const slotHealth = el("div", { "data-testid": "dashboard-health-slot" });
  const slotMetrics = el("div", { class: "dashboard-metrics-grid", "data-testid": "dashboard-metrics-slot" });
  const slotNetwork = el("div", { "data-testid": "dashboard-network-slot" });
  const slotHistory = el("div", { "data-testid": "dashboard-history-slot" });
  const slotSpaces = el("div", { "data-testid": "dashboard-storage-spaces-slot" });
  const slotDisks = el("div", { "data-testid": "dashboard-storage-disks-slot" });
  const slotCapacity = el("div", { "data-testid": "dashboard-storage-capacity-slot" });
  const slotOps = el("div", { "data-testid": "dashboard-ops-slot" });
  const slotAlerts = el("div", { "data-testid": "dashboard-alerts-slot" });
  let opsSubheading: HTMLElement | null = null;
  let alertsSubheading: HTMLElement | null = null;

  /* --- scaffolding --------------------------------------------------------- */

  /** One §5 block: bordered section with a heading row (+ optional
   * actions). The heading is either a catalog key or a pending-key
   * literal (see the i18n ledger in the header). */
  function block(testid: string, title: HTMLElement, actions: HTMLElement[] = []): HTMLElement {
    const sec = el("section", { class: "dashboard-block", "data-testid": testid });
    const head = el("div", { class: "dashboard-blockhead" });
    head.append(title);
    for (const a of actions) head.append(a);
    sec.append(head);
    return sec;
  }

  function titleKey(key: CatalogKey): HTMLElement {
    return el("h3", { "data-i18n": key }, t(key));
  }

  /** A labeled sub-group heading inside a block (second-level copy,
   * always a real catalog key). */
  function subhead(key: CatalogKey): HTMLElement {
    return el("div", { class: "dashboard-subhead", "data-i18n": key }, t(key));
  }

  /** Loading face = the SHARED skeleton (ui/skeleton.ts), captioned with
   * the dashboard's own loading word (kept as the visible fallback +
   * aria label). The testid passes through unchanged. */
  function loadingNote(testid: string): HTMLElement {
    return skeleton(testid, { rows: 2, labelKey: "dashboard.loading" });
  }

  /** The honest absence word for a whole metric axis (not observable) —
   * never a zero, never a placeholder reading. */
  function unknownNote(testid: string, key: CatalogKey): HTMLElement {
    return el(
      "div",
      { class: "dashboard-metric-unknown", "data-testid": testid, "data-i18n": key },
      t(key),
    );
  }

  /** In-place error presentation — the SHARED refusal box (ui/refusal.ts,
   * §I.2 layering): the mapped human message leads, the suggested action
   * follows, the raw code+message stay verbatim as the alert line, and
   * the technical record folds away in the details. This face appends its
   * own retry button — retrying a read is the face's own legal path
   * (OBSERVATION_STALE included), never a blind mutation retry. */
  function errorBox(testid: string, refusal: Refusal, retry: () => void, messageKey?: CatalogKey): HTMLElement {
    const box = sharedErrorBox(testid, refusal, {
      ...(messageKey !== undefined
        ? { messageKey, actionSlot: null }
        : refusal.code === "NOT_FOUND"
          ? { messageKey: "dashboard.data.unavailable" as CatalogKey, actionSlot: null }
          : {}),
    });
    box.classList.add("dashboard-refusal");
    box.setAttribute("role", "alert");
    const retryBtn = el(
      "button",
      {
        type: "button",
        class: "dashboard-action dashboard-error-retry",
        "data-testid": `${testid}-retry`,
        "data-i18n": "dashboard.error.retry",
      },
      t("dashboard.error.retry"),
    );
    retryBtn.addEventListener("click", retry);
    box.append(retryBtn);
    return box;
  }

  function sectionUnavailable(testid: string): HTMLElement {
    return el("p", {
      class: "dashboard-section-unavailable",
      "data-testid": testid,
      "data-i18n": "dashboard.sectionUnavailable",
    }, t("dashboard.sectionUnavailable"));
  }

  /** Task and alert routes share a compact failure summary. Health,
   * history, network, and capacity failures stay visible in their own
   * faces with the refusal details and retry action in place. */
  function applyUnavailableSummary(): void {
    const rows: Array<{ title: CatalogKey; error: HTMLElement }> = [];
    const add = (title: CatalogKey, testid: string, refusal: Refusal | null, retry: () => void): void => {
      if (refusal?.code === "NOT_FOUND") rows.push({ title, error: errorBox(testid, refusal, retry) });
    };
    if (statusError !== null && statusError.code !== "NOT_FOUND") {
      rows.push({
        title: "dashboard.health.title",
        error: errorBox("dashboard-health-error", statusError, () => void loadStatus()),
      });
    }
    if (historyError !== null && historyError.code !== "NOT_FOUND") {
      rows.push({
        title: "dashboard.history.title",
        error: errorBox("dashboard-history-error", historyError, () => void loadHistory()),
      });
    }
    const sharedTasks = sharedTasksRefusal();
    if (sharedTasks?.code === "NOT_FOUND") {
      rows.push({
        title: "dashboard.tasks.title",
        error: errorBox("dashboard-tasks-shared-error", sharedTasks, () => {
          void loadOperations();
          void loadAlerts();
        }),
      });
    } else {
      add("dashboard.ops.title", "dashboard-ops-error", operationsError, () => void loadOperations());
      add("dashboard.alerts.title", "dashboard-alerts-error", alertsError, () => void loadAlerts());
    }

    if (rows.length === 0) {
      slotUnavailable.replaceChildren();
      slotUnavailable.hidden = true;
      return;
    }
    const panel = el("section", {
      class: "dashboard-unavailable-summary",
      "data-testid": "dashboard-unavailable-summary",
    });
    panel.append(el("p", {
      class: "dashboard-unavailable-copy",
      "data-i18n": "dashboard.partialUnavailable",
    }, t("dashboard.partialUnavailable")));
    const details = el("details", { class: "dashboard-unavailable-details" });
    details.append(el("summary", { "data-i18n": "dashboard.unavailable.details" },
      t("dashboard.unavailable.details")));
    for (const row of rows) {
      const item = el("div", { class: "dashboard-unavailable-item" });
      item.append(el("h4", { "data-i18n": row.title }, t(row.title)), row.error);
      details.append(item);
    }
    panel.append(details);
    slotUnavailable.replaceChildren(panel);
    slotUnavailable.hidden = false;
  }

  function labelValue(testid: string, labelKey: CatalogKey, value: string): HTMLElement {
    const row = el("div", { class: "dashboard-field" });
    const span = el("span", { class: "dashboard-value", "data-testid": testid });
    span.append(
      el("span", { "data-i18n": labelKey }, t(labelKey)),
      el("span", { class: "dashboard-sep" }, ": "),
      el("span", { class: "dashboard-mono" }, value),
    );
    row.append(span);
    return row;
  }

  function absentNote(testid: string, key: CatalogKey): HTMLElement {
    return el(
      "span",
      { class: "dashboard-empty", "data-testid": testid, "data-i18n": key },
      t(key),
    );
  }

  /** The ONE kind of verb a glance surface carries: a jump to the owning
   * app (§5 快捷操作). open() is the wm's own policy hit: focus + raise
   * for an existing singleton window, creation otherwise. */
  function jumpButton(testid: string, appId: string, label: HTMLElement, resourceKey?: string): HTMLElement {
    const btn = el("button", { type: "button", class: "dashboard-action", "data-testid": testid });
    btn.append(label);
    btn.addEventListener("click", () => {
      if (resourceKey === undefined) windowManager.getState().open(appId);
      else windowManager.getState().open(appId, { resourceKey });
    });
    return btn;
  }

  /* --- full render (mount + locale switch) ---------------------------------- */

  function render(): void {
    root.replaceChildren();
    cpuChart = null;
    memChart = null;

    // The board is a home surface: identity first, then storage and health
    // in the primary reading column, with shortcuts and tasks on the rail.
    const board = el("div", { class: "dashboard-board" });

    // Head: the NAS identity (label + 22px name + health badge, §3 App
    // Heading) on the left, the ONE global control — reload every face —
    // as an icon button on the right (the catalog word stays as the
    // button's accessible name; no data-i18n here, an icon is the
    // content). A refused identity renders its error in the head, under
    // the honest Unknown word.
    const head = el("header", { class: "dashboard-head" });
    const headIdentity = el("div", { class: "dashboard-head-identity", "data-testid": "dashboard-head-identity" });
    const nameRow = el("div", { class: "dashboard-nasname-row" });
    nameRow.append(nasNameNode, healthBadge);
    headIdentity.append(
      el("div", { class: "dashboard-naslabel", "data-i18n": "overview.identity.name" }, t("overview.identity.name")),
      nameRow,
      slotIdentity,
    );
    const reload = el("button", {
      type: "button",
      class: "dashboard-iconbtn",
      "data-testid": "dashboard-reload",
      "aria-label": t("dashboard.reload"),
      title: t("dashboard.reload"),
    });
    reload.append(functionalIcon("refresh"));
    reload.addEventListener("click", () => {
      void loadSetup();
      void loadStatus();
      void loadHistory();
      void loadSpaces();
      void loadDisks();
      void loadTopology();
      void loadNetwork();
      void loadAlerts();
      void loadOperations();
    });
    head.append(headIdentity, reload);
    board.append(head);

    // §5 item 1 — NAS 名称与系统健康 (the identity face lives in the head
    // above; the duplicate subhead left with it).
    const systemBlock = block("dashboard-health", titleKey("dashboard.health.title"));
    systemBlock.append(slotHealth);

    // §5 item 2 — CPU and memory are the high-signal live readings. Network
    // observation has its own block so the two metric cards can stay paired
    // on phones without pushing storage below the first useful screen.
    const metricsBlock = block("dashboard-metrics", titleKey("dashboard.metrics.title"));
    const metricsRow = el("div", { class: "dashboard-metricsrow" });
    metricsRow.append(slotMetrics);
    metricsBlock.append(metricsRow);

    // Network link state is a separate glance block. Addresses, interface
    // names, routes, and coverage remain available in its technical detail.
    const networkBlock = block(
      "dashboard-network",
      titleKey("dashboard.network.title"),
      [
        jumpButton(
          "dashboard-network-open-network",
          "network",
          el("span", { "data-i18n": "dashboard.network.openNetwork" }, t("dashboard.network.openNetwork")),
        ),
      ],
    );
    const netGroup = el("div", {
      class: "dashboard-metric-group dashboard-metric-network",
      "data-testid": "dashboard-metric-network",
    });
    networkRateNote = el(
      "p",
      {
        class: "dashboard-scope",
        "data-testid": "dashboard-network-rate-unobservable",
        "data-i18n": "dashboard.network.rate.unobservable",
      },
      t("dashboard.network.rate.unobservable"),
    );
    netGroup.append(networkRateNote);
    netGroup.append(slotNetwork);
    networkBlock.append(netGroup);

    // §5 item 3 — 资源变化趋势图.
    const historyBlock = block("dashboard-history", titleKey("dashboard.history.title"));
    historyBlock.append(slotHistory);

    // §5 item 4 — 存储空间及容量使用. The jump deep-links the unified
    // Settings host's storage tab (naslo-occ4i; was the retired
    // manager-settings host pre-unification).
    const storageBlock = block(
      "dashboard-storage",
      titleKey("dashboard.storage.title"),
      [
        jumpButton(
          "dashboard-storage-open-settings",
          "settings",
          el("span", { "data-i18n": "dashboard.storage.openSettings" }, t("dashboard.storage.openSettings")),
          "storage",
        ),
      ],
    );
    storageBlock.append(slotSpaces, slotDisks, slotCapacity);

    // §5 item 5 — 后台任务与通知摘要.
    const tasksBlock = block("dashboard-tasks", titleKey("dashboard.tasks.title"));
    opsSubheading = subhead("dashboard.ops.title");
    alertsSubheading = subhead("dashboard.alerts.title");
    slotOps.hidden = false;
    slotAlerts.hidden = false;
    // naslo-g30og: the summary block carries its own way OUT — the task
    // center holds the full ledger (same reverse jump the task center's
    // groups use to come here).
    const opsJump = el("button", {
      type: "button",
      class: "dashboard-action",
      "data-testid": "dashboard-ops-open-center",
      "data-i18n": "dashboard.ops.openCenter",
    }, t("dashboard.ops.openCenter"));
    opsJump.addEventListener("click", () => openTaskCenter());
    tasksBlock.append(opsSubheading, slotOps, opsJump, alertsSubheading, slotAlerts);

    const primary = el("div", { class: "dashboard-primary" });
    const secondary = el("div", { class: "dashboard-secondary" });
    const shortcutsBlock = el("section", {
      class: "dashboard-block dashboard-shortcuts",
      "data-testid": "dashboard-shortcuts",
    });
    const shortcutsHead = el("div", { class: "dashboard-blockhead" });
    shortcutsHead.append(titleKey("dashboard.shortcuts.title"));
    shortcutsBlock.append(shortcutsHead);
    const shortcuts = el("nav", {
      class: "dashboard-shortcut-grid",
      "aria-label": t("dashboard.shortcuts.title"),
    });
    const shortcutApps = [
      ["files", "app.files.title"],
      ["photos", "app.photos.title"],
      ["media", "app.media.title"],
      ["settings", "app.settings.title"],
    ] as const;
    for (const [appId, titleKeyName] of shortcutApps) {
      const shortcut = el("button", {
        type: "button",
        class: "dashboard-shortcut",
        "data-testid": `dashboard-shortcut-${appId}`,
      });
      const icon = el("span", { class: "dashboard-shortcut-icon", "aria-hidden": "true" });
      icon.append(appIcon(appId));
      shortcut.append(
        icon,
        el("span", { class: "dashboard-shortcut-label", "data-i18n": titleKeyName }, t(titleKeyName)),
      );
      shortcut.addEventListener("click", () => windowManager.getState().open(appId));
      shortcuts.append(shortcut);
    }
    shortcutsBlock.append(shortcuts);
    const layout = el("div", { class: "dashboard-layout" });
    // Storage and live metrics form the home overview. naslo-9o28c (块序):
    // live metrics (CPU/memory) lead the primary column — the glanceable
    // now-face — with storage second; the phone grid (≤520 container
    // query) mirrors the same order. Network and tasks stay in the
    // secondary rail on desktop. The storage and network blocks are
    // MANAGEMENT-plane data (their owning APIs are the manager module's,
    // via api/managerPlane.ts): deployments without a usable manager
    // module render the content home without them — no management
    // entries, no refused fetches (naslo-rpjx Phase 3, §5.3
    // dashboard-as-content-home ruling).
    if (managerUsable()) {
      primary.append(metricsBlock, storageBlock, systemBlock, historyBlock);
      secondary.append(shortcutsBlock, networkBlock, tasksBlock);
    } else {
      primary.append(metricsBlock, systemBlock, historyBlock);
      secondary.append(shortcutsBlock, tasksBlock);
    }
    layout.append(primary, secondary);

    board.append(head, slotUnavailable, layout);
    root.append(board);

    applyIdentity();
    applyHealth();
    applyMetrics();
    applyNetwork();
    applyHistory();
    applySpaces();
    applyDisks();
    applyCapacity();
    applyOps();
    applyAlerts();
  }

  /* --- §5 item 1: NAS name (setup face) -------------------------------------- */

  /** The recorded wizard identity. A refusal is NOT "not set": the name
   * slot renders the honest unknown word while the typed error lands in
   * the slot below with a retry. */
  function applyIdentity(): void {
    if (setupError !== null) {
      nasNameNode.textContent = t("dashboard.identity.unknown");
      nasNameNode.setAttribute("data-i18n", "dashboard.identity.unknown");
      slotIdentity.replaceChildren(errorBox("dashboard-identity-error", setupError, () => void loadSetup()));
      return;
    }
    if (setup === null) {
      nasNameNode.textContent = t("dashboard.loading");
      nasNameNode.removeAttribute("data-i18n");
      slotIdentity.replaceChildren();
      return;
    }
    nasNameNode.removeAttribute("data-i18n");
    const value = setup.nasName.value;
    nasNameNode.textContent = value !== undefined && value !== "" ? value : t("overview.identity.notSet");
    slotIdentity.replaceChildren();
  }

  /* --- §5 item 1: system health (status snapshot, minus cpu/mem) -------------- */

  /** The head badge's tone over the CURRENT status face (see HealthTone
   * for the honesty-safe mapping). */
  function healthTone(): HealthTone {
    if (statusError !== null || status === null) return "unknown";
    if (status.ups !== undefined && hasUnconfirmedUps(status.ups)) return "unknown";
    if (status.ups !== undefined && ["ON_BATTERY", "LOW_BATTERY", "FORCED_SHUTDOWN"].includes(status.ups.condition)) {
      return "bad";
    }
    if ((status.notes?.length ?? 0) > 0) return "unknown";
    return "ok";
  }

  function applyHealthBadge(): void {
    const tone = healthTone();
    const key: CatalogKey =
      tone === "ok"
        ? BADGE_HEALTHY_KEY
        : tone === "bad"
          ? BADGE_UNHEALTHY_KEY
          : statusError?.code === "NOT_FOUND"
            ? "dashboard.health.unconfirmed.short"
            : "dashboard.identity.unknown";
    healthBadge.className = `dashboard-healthbadge dashboard-healthbadge-${tone}`;
    healthBadge.setAttribute("data-tone", tone);
    healthBadge.setAttribute("data-i18n", key);
    healthBadge.textContent = t(key);
  }

  function applyHealth(): void {
    applyHealthBadge();
    if (statusError !== null) {
      slotHealth.replaceChildren(statusError.code === "NOT_FOUND"
        ? errorBox("dashboard-health-error", statusError, () => void loadStatus())
        : sectionUnavailable("dashboard-health-unavailable"));
      return;
    }
    if (status === null) {
      slotHealth.replaceChildren(loadingNote("dashboard-health-loading"));
      return;
    }
    const body = el("div", { class: "dashboard-health-summary", "data-testid": "dashboard-health-summary" });
    const collectedAt = el("time", {
      class: "dashboard-health-value",
      "data-testid": "dashboard-collected-at",
      datetime: status.collectedAt,
    }, formatCollectedAt(status.collectedAt));
    body.append(healthSummaryRow(
      t("dashboard.collectedAt"),
      collectedAt,
      "dashboard-health-collected-at-row",
    ));

    const temps = status.temps;
    if (temps.length === 0) {
      body.append(healthSummaryRow(
        t("dashboard.health.temps.title"),
        el("span", {
          class: "dashboard-health-value dashboard-health-value-muted",
          "data-testid": "dashboard-temps-unavailable",
          "data-i18n": "dashboard.health.temps.unavailable",
        }, t("dashboard.health.temps.unavailable")),
        "dashboard-health-temperature-row",
      ));
    } else {
      temps.forEach((zone, index) => {
        const label = temps.length === 1
          ? t("dashboard.health.temps.device")
          : t("dashboard.health.temps.deviceNumber").replace("{n}", String(index + 1));
        body.append(healthSummaryRow(
          label,
          el("span", {
            class: "dashboard-health-value",
            "data-testid": "dashboard-temps-celsius",
          }, `${String(zone.celsius)} °C`),
          "dashboard-health-temperature-row",
        ));
      });
    }

    const upsValueKey = status.ups === undefined
      ? "dashboard.health.ups.unavailable"
      : upsSummaryKey(status.ups);
    body.append(healthSummaryRow(
      t("dashboard.health.ups.title"),
      el("span", {
        class: "dashboard-health-value",
        "data-testid": status.ups === undefined ? "dashboard-ups-absent" : "dashboard-ups-summary",
        "data-i18n": upsValueKey,
      }, t(upsValueKey)),
      "dashboard-health-ups-row",
    ));

    if ((status.notes?.length ?? 0) > 0) {
      body.append(healthSummaryRow(
        t("dashboard.health.monitoring"),
        el("span", {
          class: "dashboard-health-value dashboard-health-value-muted",
          "data-testid": "dashboard-health-notes-summary",
          "data-i18n": "dashboard.health.notes.summary",
        }, t("dashboard.health.notes.summary")),
        "dashboard-health-notes-row",
      ));
    }

    const details = el("details", {
      class: "dashboard-health-details",
      "data-testid": "dashboard-health-details",
    });
    details.append(el("summary", {
      "data-i18n": "dashboard.health.details",
    }, t("dashboard.health.details")));
    const raw = el("div", { class: "dashboard-health-raw" });
    raw.append(labelValue("dashboard-health-raw-collected-at", "dashboard.collectedAt", status.collectedAt));
    status.temps.forEach((zone, index) => {
      raw.append(labelValue(`dashboard-health-raw-temp-name-${index}`, "dashboard.health.temps.sensor", zone.name));
      if (zone.type !== undefined) {
        raw.append(labelValue(`dashboard-health-raw-temp-type-${index}`, "dashboard.health.temps.type", zone.type));
      }
    });
    if (status.ups !== undefined) {
      raw.append(
        labelValue("dashboard-ups-condition", "dashboard.health.ups.condition", status.ups.condition),
        labelValue("dashboard-ups-battery", "dashboard.health.ups.onBattery", String(status.ups.onBattery)),
      );
      if (status.ups.upsName !== undefined) {
        raw.append(labelValue("dashboard-ups-name", "dashboard.health.ups.name", status.ups.upsName));
      }
      if (status.ups.reason !== undefined) {
        raw.append(labelValue("dashboard-ups-reason", "dashboard.health.ups.reason", status.ups.reason));
      }
    }
    for (const [index, note] of (status.notes ?? []).entries()) {
      raw.append(el("div", {
        class: "dashboard-scope dashboard-health-raw-note",
        "data-testid": "dashboard-note",
      }, `${t("dashboard.health.diagnostic")} ${index + 1}: ${note}`));
    }
    details.append(raw);
    body.append(details);
    slotHealth.replaceChildren(body);
  }

  function healthSummaryRow(label: string, value: HTMLElement, testid: string): HTMLElement {
    const row = el("div", { class: "dashboard-health-row", "data-testid": testid });
    row.append(el("span", { class: "dashboard-health-label" }, label), value);
    return row;
  }

  /* --- §5 item 2: CPU / memory big numbers (status snapshot) ------------------- */

  function applyMetrics(): void {
    if (statusError !== null) {
      // Health and metrics read the same status snapshot. Keep one detailed
      // refusal and retry in the health card; this short note names the
      // shared dependency without duplicating its error controls.
      slotMetrics.replaceChildren(el("p", {
        class: "dashboard-shared-unavailable",
        "data-testid": "dashboard-metrics-shared-error",
        "data-i18n": "dashboard.metrics.sharedUnavailable",
      }, t("dashboard.metrics.sharedUnavailable")));
      return;
    }
    if (status === null) {
      slotMetrics.replaceChildren(loadingNote("dashboard-metrics-loading"));
      return;
    }

    // The card pair renders into one responsive row. Each card keeps the
    // current reading prominent; the full history section below owns the
    // time-labelled chart rather than duplicating tiny unlabeled lines here.
    const cpuGroup = el("div", { class: "dashboard-metric-group", "data-testid": "dashboard-metric-cpu" });
    const cpuMain = el("div", { class: "dashboard-metric-content" });
    cpuGroup.append(
      el("div", { class: "dashboard-metric-label", "data-i18n": "dashboard.health.cpu" }, t("dashboard.health.cpu")),
    );
    if (status.cpuPercent === undefined) {
      cpuMain.append(unknownNote("dashboard-cpu-absent", "dashboard.health.unobservable"));
    } else {
      cpuMain.append(
        el("div", { class: "dashboard-metric", "data-testid": "dashboard-cpu-value" }, formatPercent(status.cpuPercent)),
      );
    }
    cpuGroup.append(cpuMain);

    const memGroup = el("div", { class: "dashboard-metric-group", "data-testid": "dashboard-metric-mem" });
    const memMain = el("div", { class: "dashboard-metric-content" });
    memGroup.append(
      el("div", { class: "dashboard-metric-label", "data-i18n": "dashboard.health.mem" }, t("dashboard.health.mem")),
    );
    if (status.mem === undefined || status.mem.totalBytes <= 0) {
      memMain.append(unknownNote("dashboard-mem-absent", "dashboard.health.unobservable"));
    } else {
      // Presentation arithmetic over ONE server projection (the mem
      // ledger) — the same class of ratio the overview sparkline draws;
      // no cross-source re-summing anywhere.
      const usedPercent = (status.mem.usedBytes / status.mem.totalBytes) * 100;
      memMain.append(
        el("div", { class: "dashboard-metric", "data-testid": "dashboard-mem-value" }, formatPercent(usedPercent)),
      );
      const details = el("details", {
        class: "dashboard-metric-details",
        "data-testid": "dashboard-memory-details",
      });
      details.append(
        el("summary", { "data-i18n": "dashboard.health.mem.details" }, t("dashboard.health.mem.details")),
      );
      const aux = el("div", { class: "dashboard-metric-aux" });
      aux.append(
        auxCell("dashboard-mem-total", "dashboard.health.mem.total", formatSize(status.mem.totalBytes)),
        auxCell("dashboard-mem-used", "dashboard.health.mem.used", formatSize(status.mem.usedBytes)),
        auxCell("dashboard-mem-available", "dashboard.health.mem.available", formatSize(status.mem.availableBytes)),
      );
      details.append(aux);
      memMain.append(details);
    }
    memGroup.append(memMain);

    slotMetrics.replaceChildren(cpuGroup, memGroup);
  }

  function auxCell(testid: string, labelKey: CatalogKey, value: string): HTMLElement {
    const row = el("div");
    row.append(
      el("span", { "data-i18n": labelKey }, t(labelKey)),
      el("span", { class: "dashboard-sep" }, ": "),
      el("span", { class: "dashboard-mono", "data-testid": testid }, value),
    );
    return row;
  }

  /* --- §5 item 2: network group (observation face; rates honestly absent) ------- */

  function applyNetwork(): void {
    if (networkRateNote !== null) networkRateNote.hidden = networkError !== null;
    if (networkError !== null) {
      slotNetwork.replaceChildren(errorBox("dashboard-network-error", networkError, () => void loadNetwork()));
      applyUnavailableSummary();
      return;
    }
    if (network === null) {
      slotNetwork.replaceChildren(loadingNote("dashboard-network-loading"));
      return;
    }
    const body = el("div");
    const summary = el("div", { class: "dashboard-network-summary", "data-testid": "dashboard-network-summary" });
    const statusKey = networkLinkStatus(network);
    const status = el("span", {
      class: "dashboard-network-status",
      "data-testid": "dashboard-network-status",
      "data-i18n": statusKey,
    }, t(statusKey));
    status.dataset["tone"] = statusKey === "dashboard.network.status.connected"
      ? "ok"
      : statusKey === "dashboard.network.status.disconnected"
        ? "warn"
        : "neutral";
    summary.append(status);
    if (network.coverage === "PARTIAL" || Object.keys(network.sourceErrs ?? {}).length > 0) {
      summary.append(el("span", {
        class: "dashboard-network-coverage-note",
        "data-testid": "dashboard-network-partial",
        "data-i18n": "dashboard.network.status.partial",
      }, t("dashboard.network.status.partial")));
    }
    body.append(summary);

    const details = el("details", {
      class: "dashboard-network-details",
      "data-testid": "dashboard-network-details",
    });
    details.append(el("summary", {
      "data-i18n": "dashboard.network.details",
    }, t("dashboard.network.details")));
    const detailBody = el("div", { class: "dashboard-network-detail-body" });
    detailBody.append(el("p", {
      class: "dashboard-scope",
      "data-testid": "dashboard-network-rate-details",
      "data-i18n": "dashboard.network.rate.unobservable.details",
    }, t("dashboard.network.rate.unobservable.details")));
    const links = el("div", { class: "dashboard-field", "data-testid": "dashboard-network-links" });
    if (network.links.length === 0) {
      links.append(absentNote("dashboard-network-links-empty", "dashboard.network.links.empty"));
    } else {
      for (const link of network.links) {
        const row = el("div", { class: "dashboard-row", "data-testid": "dashboard-network-link-row" });
        const addr = link.addresses.length === 0
          ? t("dashboard.network.addresses.none")
          : link.addresses.map((a) => a.cidr).join(", ");
        row.append(
          el("span", { class: "dashboard-mono", "data-testid": "dashboard-network-link-name" }, link.name),
          el("span", { class: "dashboard-mono", "data-testid": "dashboard-network-link-state" }, link.state),
          el("span", { class: "dashboard-mono dashboard-scope", "data-testid": "dashboard-network-link-addresses" }, addr),
        );
        links.append(row);
      }
    }
    detailBody.append(links);
    const routes = network.routes.filter((r) => r.default);
    const routesField = el("div", { class: "dashboard-field", "data-testid": "dashboard-network-routes" });
    routesField.append(
      el("span", { class: "dashboard-fieldlabel", "data-i18n": "dashboard.network.routes.title" }, t("dashboard.network.routes.title")),
    );
    if (routes.length === 0) {
      routesField.append(absentNote("dashboard-network-routes-empty", "dashboard.network.routes.empty"));
    } else {
      for (const r of routes) {
        const parts = [r.via, r.dev, r.metric !== undefined ? String(r.metric) : undefined].filter(
          (p): p is string => p !== undefined && p !== "",
        );
        routesField.append(
          el("div", { class: "dashboard-row", "data-testid": "dashboard-network-route-row" }, parts.join(" · ")),
        );
      }
    }
    detailBody.append(routesField);
    // The face's own honesty fields, verbatim.
    detailBody.append(labelValue("dashboard-network-coverage", "dashboard.network.coverage", network.coverage));
    if (network.sourceErrs !== undefined) {
      for (const [source, err] of Object.entries(network.sourceErrs)) {
        detailBody.append(
          el("div", { class: "dashboard-scope", "data-testid": "dashboard-network-source-err" }, `${source}: ${err}`),
        );
      }
    }
    details.append(detailBody);
    body.append(details);
    slotNetwork.replaceChildren(body);
    applyUnavailableSummary();
  }

  /* --- §5 item 3: trend charts (history ring) ----------------------------------- */

  function applyHistory(): void {
    if (historyError !== null) {
      cpuChart = null;
      memChart = null;
      slotHistory.replaceChildren(historyError.code === "NOT_FOUND"
        ? errorBox("dashboard-history-error", historyError, () => void loadHistory())
        : sectionUnavailable("dashboard-history-unavailable"));
      applyUnavailableSummary();
      return;
    }
    if (history === null) {
      slotHistory.replaceChildren(loadingNote("dashboard-history-loading"));
      return;
    }
    const samples = history.samples;
    if (samples.length < 2) {
      cpuChart = null;
      memChart = null;
      slotHistory.replaceChildren(absentNote("dashboard-history-empty", "dashboard.history.empty"));
      applyUnavailableSummary();
      return;
    }
    const cpuValues = historyAxisValues(samples, (sample) => sample.cpuPercent);
    const memValues = historyAxisValues(samples, (sample) =>
      sample.mem === undefined || sample.mem.totalBytes <= 0
        ? undefined
        : (sample.mem.usedBytes / sample.mem.totalBytes) * 100,
    );
    const cpuReady = hasEnoughHistory(cpuValues);
    const memReady = hasEnoughHistory(memValues);
    if (!cpuReady) cpuChart = null;
    if (!memReady) memChart = null;
    if (cpuReady && cpuChart === null) cpuChart = createTrendChart("dashboard-history-cpu-chart");
    if (memReady && memChart === null) memChart = createTrendChart("dashboard-history-mem-chart");

    const content: HTMLElement[] = [];
    if (cpuReady && cpuChart !== null) {
      content.push(chartField(
        cpuChart.root,
        "dashboard-history-cpu",
        "dashboard.history.cpu",
        cpuValues,
        statusError === null ? status?.cpuPercent : undefined,
      ));
    }
    if (memReady && memChart !== null) {
      const currentMem = statusError === null && status?.mem !== undefined && status.mem.totalBytes > 0
        ? (status.mem.usedBytes / status.mem.totalBytes) * 100
        : undefined;
      content.push(chartField(
        memChart.root,
        "dashboard-history-mem",
        "dashboard.history.mem",
        memValues,
        currentMem,
      ));
    }
    if (!cpuReady && !memReady) {
      content.push(absentNote("dashboard-history-insufficient", "dashboard.history.insufficient"));
    } else {
      if (!cpuReady) content.push(absentNote("dashboard-history-cpu-insufficient", "dashboard.history.insufficient"));
      if (!memReady) content.push(absentNote("dashboard-history-mem-insufficient", "dashboard.history.insufficient"));
    }
    const rangeText = !cpuReady && !memReady ? historySampleRangeText(samples) : null;
    if (rangeText !== null) {
      content.push(el("div", {
        class: "dashboard-scope dashboard-history-range",
        "data-testid": "dashboard-history-count",
      }, rangeText));
    }
    slotHistory.replaceChildren(...content);

    if (cpuReady && cpuChart !== null) {
      cpuChart.setValues(cpuValues.map((point) => point.value));
    }
    if (memReady && memChart !== null) {
      memChart.setValues(memValues.map((point) => point.value));
    }
    applyUnavailableSummary();
  }

  /** One chart has a labeled current value and its own measured point
   * range. The fixed 0..100 axis is explicit beside the plot. */
  function chartField(
    chartRoot: SVGSVGElement,
    testid: string,
    legendKey: CatalogKey,
    points: readonly TimedHistoryValue[],
    currentValue: number | undefined,
  ): HTMLElement {
    const field = el("div", { class: "dashboard-chart", "data-testid": testid });
    const meta = el("div", { class: "dashboard-chartmeta" });
    const metricName = t(legendKey);
    const currentText = currentValue === undefined
      ? t("dashboard.history.currentUnavailable")
      : t("dashboard.history.current").replace("{value}", formatPercent(currentValue));
    meta.append(
      el("span", { class: "dashboard-chartmeta-legend", "data-testid": `${testid}-legend`, "data-i18n": legendKey }, metricName),
      el("span", { class: "dashboard-chartmeta-current", "data-testid": `${testid}-current` }, currentText),
    );
    const rangeText = historyValueRangeText(points);
    if (rangeText !== null) {
      meta.append(el("span", {
        class: "dashboard-chartmeta-range",
        "data-testid": `${testid}-range`,
      }, rangeText));
    }

    chartRoot.setAttribute("role", "img");
    chartRoot.setAttribute("aria-label", t("dashboard.history.chart.accessible")
      .replace("{metric}", metricName));
    const plot = el("div", { class: "dashboard-chartplot" });
    const axis = el("div", {
      class: "dashboard-chart-axis",
      "aria-label": t("dashboard.history.scale"),
    });
    axis.append(
      el("span", { "data-i18n": "dashboard.history.axis.top" }, t("dashboard.history.axis.top")),
      el("span", { "data-i18n": "dashboard.history.axis.middle" }, t("dashboard.history.axis.middle")),
      el("span", { "data-i18n": "dashboard.history.axis.bottom" }, t("dashboard.history.axis.bottom")),
    );
    plot.append(axis, chartRoot);
    field.append(meta, plot);
    return field;
  }

  /* --- §5 item 4: storage (spaces / disks / capacity composition) ---------------- */

  function applySpaces(): void {
    if (spacesError !== null) {
      slotSpaces.replaceChildren(errorBox("dashboard-storage-spaces-error", spacesError, () => void loadSpaces()));
      return;
    }
    if (spaces === null) {
      slotSpaces.replaceChildren(loadingNote("dashboard-storage-spaces-loading"));
      return;
    }
    if (spaces.spaces.length === 0) {
      slotSpaces.replaceChildren(absentNote("dashboard-storage-spaces-empty", "dashboard.storage.spaces.empty"));
      return;
    }
    const field = el("div", { class: "dashboard-space-list", "data-testid": "dashboard-storage-spaces" });
    for (const space of spaces.spaces) {
      const row = el("div", { class: "dashboard-row dashboard-space-row", "data-testid": "dashboard-storage-space-row" });
      row.append(
        el("span", { class: "dashboard-space-name", "data-testid": "dashboard-storage-space-name" }, space.name),
        el("span", {
          class: "dashboard-space-property dashboard-space-management",
          "data-management": space.management,
          "data-testid": "dashboard-storage-space-management",
        }, storageManagementLabel(space.management)),
        el("span", {
          class: "dashboard-space-property dashboard-space-availability",
          "data-testid": "dashboard-storage-space-availability",
          "data-availability": space.availability.toLowerCase(),
        }, storageAvailabilityLabel(space.availability)),
      );
      if (space.drift) {
        row.append(
          el(
            "span",
            { class: "dashboard-drift", "data-testid": "dashboard-storage-space-drift", "data-i18n": "dashboard.storage.space.drift" },
            t("dashboard.storage.space.drift"),
          ),
        );
      }
      field.append(row);
    }
    slotSpaces.replaceChildren(field);
  }

  function applyDisks(): void {
    if (disksError !== null) {
      slotDisks.replaceChildren(errorBox("dashboard-storage-disks-error", disksError, () => void loadDisks()));
      return;
    }
    if (disks === null) {
      slotDisks.replaceChildren(loadingNote("dashboard-storage-disks-loading"));
      return;
    }
    if (disks.scan === null && disks.disks.length === 0) {
      slotDisks.replaceChildren(absentNote("dashboard-storage-disks-empty", "dashboard.storage.disks.empty"));
      return;
    }
    const field = el("div", { class: "dashboard-field", "data-testid": "dashboard-storage-disks" });
    const summary = el("span", { class: "dashboard-value", "data-testid": "dashboard-storage-disks-summary" });
    summary.append(
      el("span", { class: "dashboard-mono" }, t("dashboard.storage.disks.summary").replace("{disks}", String(disks.disks.length))),
    );
    field.append(summary);
    if (disks.scan !== null) {
      const coverageKey = scanCoverageKey(disks.scan.coverage);
      field.append(
        labelValue(
          "dashboard-storage-disks-coverage",
          "dashboard.storage.disks.coverage",
          coverageKey === null ? disks.scan.coverage : t(coverageKey),
        ),
      );
    }
    slotDisks.replaceChildren(field);
  }

  function scanCoverageKey(coverage: string): CatalogKey | null {
    switch (coverage) {
      case "COMPLETE": return "storage.disks.scan.status.complete";
      case "PARTIAL": return "storage.disks.scan.status.partial";
      case "FAILED": return "storage.disks.scan.status.failed";
      case "UNKNOWN": return "storage.disks.scan.status.unknown";
      default: return null;
    }
  }

  /** Capacity over the OPTIONAL topology face: an unwired assembly
   * answers NOT_FOUND and shows that refusal in this face, never as a
   * fabricated 0. Wired, the
   * one composition bar uses each OBSERVED backend filesystem's share of
   * the server's deduplicated total (server bytes ÷ server total). */
  function applyCapacity(): void {
    if (topologyError !== null) {
      const panel = errorBox(
        "dashboard-storage-capacity-error",
        topologyError,
        () => void loadTopology(),
        "dashboard.storage.capacity.unavailable",
      );
      panel.querySelector(".naslo-refusal-message")?.setAttribute(
        "data-testid",
        "dashboard-storage-capacity-unavailable",
      );
      slotCapacity.replaceChildren(panel);
      applyUnavailableSummary();
      return;
    }
    if (topology === null) {
      slotCapacity.replaceChildren(loadingNote("dashboard-storage-capacity-loading"));
      applyUnavailableSummary();
      return;
    }
    const agg = topology.aggregate;
    const body = el("div", { "data-testid": "dashboard-storage-capacity" });
    const total = el("div", { class: "dashboard-capacity-hero" });
    total.append(
      el("span", { class: "dashboard-capacity-label", "data-i18n": "dashboard.storage.capacity.total" },
        t("dashboard.storage.capacity.total")),
      el("strong", { class: "dashboard-capacity-value", "data-testid": "dashboard-storage-capacity-total" },
        agg.totalBytes > 0
          ? formatSize(agg.totalBytes)
          : t("dashboard.storage.capacity.totalUnavailable")),
    );
    body.append(total);

    const compositionLabel = el("div", {
      class: "dashboard-capacity-label",
      "data-i18n": "dashboard.storage.capacity.composition",
    }, t("dashboard.storage.capacity.composition"));
    body.append(compositionLabel);

    const nameByUid = new Map((spaces?.spaces ?? []).map((space) => [space.uid, space.name]));
    const technicalGroupLabels: string[] = [];
    const segments: HTMLElement[] = [];
    const compositionSummary: string[] = [];
    const groupRows = el("div", { class: "dashboard-capacity-rows", "data-testid": "dashboard-storage-groups" });
    for (const [index, group] of agg.groups.entries()) {
      const names = [...new Set(group.spaceUids.map((uid) => nameByUid.get(uid)).filter(
        (name): name is string => name !== undefined,
      ))];
      const label = names.length > 0
        ? names.join(" · ")
        : t("dashboard.storage.capacity.groupFallback").replace("{n}", String(index + 1));
      technicalGroupLabels.push(label + " · " + group.fsUuid);
      const row = el("div", { class: "dashboard-row dashboard-capacity-row", "data-testid": "dashboard-storage-group" });
      const tone = String(index % 4);
      if (group.observed && group.bytesTotal > 0 && agg.totalBytes > 0) {
        row.append(el("span", {
          class: "dashboard-capacity-swatch",
          "data-testid": "dashboard-storage-capacity-swatch",
          "data-segment-tone": tone,
          "aria-hidden": "true",
        }));
      }
      row.append(el("span", { class: "dashboard-space-name", "data-testid": "dashboard-storage-group-name" }, label));
      if (group.observed) {
        row.append(
          el("span", { class: "dashboard-mono dashboard-capacity-bytes", "data-testid": "dashboard-storage-group-bytes" }, formatSize(group.bytesTotal)),
        );
        if (agg.totalBytes > 0) {
          const share = (group.bytesTotal / agg.totalBytes) * 100;
          const percent = capacityShareLabel(share);
          row.append(el("span", {
            class: "dashboard-capacity-share",
            "data-testid": "dashboard-storage-group-share",
          }, t("dashboard.storage.capacity.share").replace("{percent}", percent)));
          const segment = el("span", {
            class: "dashboard-capacity-segment",
            "data-testid": "dashboard-storage-bar-fill",
            "data-segment-tone": tone,
            "aria-hidden": "true",
          });
          segment.style.width = Math.max(0, Math.min(100, share)) + "%";
          if (group.bytesTotal > 0) {
            segments.push(segment);
            compositionSummary.push(label + " " + percent);
          }
        } else {
          row.append(el("span", {
            class: "dashboard-capacity-share dashboard-scope",
            "data-testid": "dashboard-storage-group-share-unavailable",
            "data-i18n": "dashboard.storage.capacity.shareUnavailable",
          }, t("dashboard.storage.capacity.shareUnavailable")));
        }
      } else {
        // The API has no observed byte fact for this group. Keep that
        // distinction explicit without drawing a zero-width composition segment.
        row.append(el("span", {
          class: "dashboard-empty",
          "data-testid": "dashboard-storage-group-unobserved",
          "data-i18n": "dashboard.storage.capacity.groupUnavailable",
        }, t("dashboard.storage.capacity.groupUnavailable")));
      }
      groupRows.append(row);
    }

    if (segments.length > 0) {
      const bar = el("div", {
        class: "dashboard-capacity-composition",
        "data-testid": "dashboard-storage-bar",
        role: "img",
      });
      bar.setAttribute(
        "aria-label",
        t("dashboard.storage.capacity.composition") + ": " + compositionSummary.join(", "),
      );
      bar.append(...segments);
      body.append(bar);
    } else {
      body.append(el("p", {
        class: "dashboard-scope dashboard-capacity-share-unavailable",
        "data-testid": "dashboard-storage-composition-unavailable",
        "data-i18n": "dashboard.storage.capacity.shareUnavailable",
      }, t("dashboard.storage.capacity.shareUnavailable")));
    }
    body.append(groupRows);

    if (technicalGroupLabels.length > 0 || agg.unobservedFs > 0 || agg.unboundSpaces > 0) {
      const details = el("details", {
        class: "dashboard-capacity-details",
        "data-testid": "dashboard-storage-capacity-details",
      });
      details.append(el("summary", { "data-i18n": "dashboard.storage.capacity.details" },
        t("dashboard.storage.capacity.details")));
      details.append(el("p", {
        class: "dashboard-scope",
        "data-testid": "dashboard-storage-usage-unobservable",
        "data-i18n": "dashboard.storage.usage.unobservable",
      }, t("dashboard.storage.usage.unobservable")));
      if (agg.unobservedFs > 0) {
        details.append(labelValue("dashboard-storage-capacity-unobserved", "storage.topology.unobserved", String(agg.unobservedFs)));
      }
      for (const label of technicalGroupLabels) details.append(el("div", { class: "dashboard-mono" }, label));
      body.append(details);
    }
    slotCapacity.replaceChildren(body);
    applyUnavailableSummary();
  }

  /* --- §5 item 5: recent tasks (operations) -------------------------------------- */

  /** The harness and some installations may leave both reads behind the
   * same unavailable API boundary. When their complete refusal answers
   * match, keep one shared message and one retry that refreshes both faces. */
  function sharedTasksRefusal(): Refusal | null {
    if (operationsError === null || alertsError === null) return null;
    return operationsError.code === alertsError.code
      && operationsError.message === alertsError.message
      ? operationsError
      : null;
  }

  function applySharedTasksRefusal(): boolean {
    const refusal = sharedTasksRefusal();
    if (refusal === null || opsSubheading === null || alertsSubheading === null) {
      if (opsSubheading !== null) opsSubheading.hidden = false;
      if (alertsSubheading !== null) alertsSubheading.hidden = false;
      slotOps.hidden = false;
      slotAlerts.hidden = false;
      return false;
    }
    opsSubheading.hidden = true;
    alertsSubheading.hidden = true;
    slotAlerts.hidden = true;
    slotAlerts.replaceChildren();
    slotOps.hidden = false;
    slotOps.replaceChildren(refusal.code === "NOT_FOUND"
      ? sectionUnavailable("dashboard-tasks-shared-unavailable")
      : errorBox("dashboard-tasks-shared-error", refusal, () => {
        void loadOperations();
        void loadAlerts();
      }));
    applyUnavailableSummary();
    return true;
  }

  function applyOps(): void {
    if (applySharedTasksRefusal()) return;
    if (operationsError !== null) {
      slotOps.replaceChildren(operationsError.code === "NOT_FOUND"
        ? sectionUnavailable("dashboard-ops-unavailable")
        : errorBox("dashboard-ops-error", operationsError, () => void loadOperations()));
      applyUnavailableSummary();
      return;
    }
    if (operations === null) {
      slotOps.replaceChildren(loadingNote("dashboard-ops-loading"));
      applyUnavailableSummary();
      return;
    }
    if (operations.operations.length === 0) {
      slotOps.replaceChildren(absentNote("dashboard-ops-empty", "dashboard.ops.empty"));
      applyUnavailableSummary();
      return;
    }
    const body = el("div");
    for (const op of operations.operations) {
      const row = el("div", { class: "dashboard-listrow", "data-testid": "dashboard-op-row", "data-state": op.state });
      const kindKey = operationKindKey(op.kind);
      const heading = el("div", { class: "dashboard-operation-heading" });
      heading.append(
        el("span", {
          class: "dashboard-operation-title",
          "data-testid": "dashboard-op-kind",
          "data-i18n": kindKey,
        }, t(kindKey)),
        el("span", { class: "dashboard-state", "data-testid": "dashboard-op-state" }, operationStateLabel(op.state)),
      );
      // naslo-9o28c (running 进度): a live row's progress figure rides
      // beside the state chip so the now-face answers "how far along"
      // without opening the collapsed details (which keeps the same
      // numbers). queued counts as live; uncertain does NOT get one —
      // its outcome is unproven, a progress figure would dress a guess.
      if ((op.state === "running" || op.state === "queued") && op.progressTotal > 0) {
        heading.append(
          el("span", {
            class: "dashboard-mono dashboard-operation-progress-inline",
            "data-testid": "dashboard-op-progress-inline",
          }, `${String(op.progressDone)}/${String(op.progressTotal)}`),
        );
      }
      row.append(
        heading,
        el("span", { class: "dashboard-operation-target", "data-testid": "dashboard-op-target" }, op.target),
      );
      const details = el("details", {
        class: "dashboard-operation-details",
        "data-testid": "dashboard-op-details",
      });
      details.append(
        el("summary", { "data-i18n": "dashboard.ops.details" }, t("dashboard.ops.details")),
        el("code", { class: "dashboard-mono", "data-testid": "dashboard-op-kind-technical" }, op.kind),
      );
      if (op.progressTotal > 0) {
        details.append(
          el(
            "span",
            { class: "dashboard-mono", "data-testid": "dashboard-op-progress" },
            String(op.progressDone) + "/" + String(op.progressTotal),
          ),
        );
      }
      row.append(details);
      if (op.errorMessage !== undefined) {
        row.append(el("span", { class: "dashboard-scope dashboard-listrow-error", "data-testid": "dashboard-op-error" }, op.errorMessage));
      }
      // naslo-9o28c (操作行时间本地化): a relative age for the row's
      // creation moment (the alert rows below keep the absolute short
      // form — notification arrivals are read against the clock).
      row.append(
        el("span", { class: "dashboard-scope dashboard-listrow-time", "data-testid": "dashboard-op-created" },
          formatRelativeAge(op.createdAt)),
      );
      body.append(row);
    }
    if (!operations.complete) {
      body.append(
        el("p", { class: "dashboard-scope", "data-testid": "dashboard-ops-more", "data-i18n": "dashboard.ops.more" }, t("dashboard.ops.more")),
      );
    }
    slotOps.replaceChildren(body);
    applyUnavailableSummary();
  }

  /* --- §5 item 5: notifications (unread = readAt absent) --------------------------- */

  function applyAlerts(): void {
    if (applySharedTasksRefusal()) return;
    if (alertsError !== null) {
      slotAlerts.replaceChildren(alertsError.code === "NOT_FOUND"
        ? sectionUnavailable("dashboard-alerts-unavailable")
        : errorBox("dashboard-alerts-error", alertsError, () => void loadAlerts()));
      applyUnavailableSummary();
      return;
    }
    if (alerts === null) {
      slotAlerts.replaceChildren(loadingNote("dashboard-alerts-loading"));
      applyUnavailableSummary();
      return;
    }
    if (alerts.notifications.length === 0) {
      slotAlerts.replaceChildren(absentNote("dashboard-alerts-empty", "dashboard.alerts.empty"));
      return;
    }
    const body = el("div");
    for (const n of alerts.notifications) {
      const row = el("div", { class: "dashboard-listrow", "data-testid": "dashboard-alert-row", "data-notification-uid": n.uid });
      row.append(
        el("span", { class: severityChipClass(n.severity), "data-testid": "dashboard-alert-severity" }, n.severity),
        el("span", { class: "dashboard-listrow-title", "data-testid": "dashboard-alert-title" }, n.title),
      );
      if (n.occurrences > 1) {
        row.append(el("span", { class: "dashboard-mono", "data-testid": "dashboard-alert-occurrences" }, `×${String(n.occurrences)}`));
      }
      // naslo-9o28c (通知行时间本地化): the arrival moment renders in the
      // user's locale/zone (the same short form the health face uses) —
      // the raw RFC3339 wire word is not a presentation face.
      row.append(el("span", { class: "dashboard-scope dashboard-listrow-time", "data-testid": "dashboard-alert-created" }, formatCollectedAt(n.createdAt)));
      body.append(row);
    }
    if (!alerts.complete) {
      body.append(
        el("p", { class: "dashboard-scope", "data-testid": "dashboard-alerts-more", "data-i18n": "dashboard.alerts.more" }, t("dashboard.alerts.more")),
      );
    }
    slotAlerts.replaceChildren(body);
    applyUnavailableSummary();
  }

  /* --- read loops (one private seq guard each) -------------------------------- */

  /** A 200 whose body lacks the expected envelope shape is malformed, not
   * an observation: the typed client-side refusal (client.ts INTERNAL
   * convention) turns the block into the honest error + retry instead of a
   * render crash on absent fields. */
  function requireEnvelopeField<T>(res: T, field: string): T {
    const value = (res as unknown as Record<string, unknown> | null)?.[field];
    if (!Array.isArray(value)) throw new Error(`malformed envelope: ${field} missing`);
    return res;
  }

  function requireEnvelopeAggregate<T>(res: T): T {
    const aggregate = (res as unknown as Record<string, unknown> | null)?.["aggregate"];
    if (typeof aggregate !== "object" || aggregate === null) {
      throw new Error("malformed envelope: aggregate missing");
    }
    return res;
  }

  async function loadSetup(): Promise<void> {
    const mine = ++setupSeq;
    try {
      const res = await getSetupState();
      if (mine !== setupSeq) return;
      if (typeof (res as unknown as Record<string, unknown> | null)?.["nasName"] !== "object") {
        throw new Error("malformed envelope: nasName missing");
      }
      setup = res;
      setupError = null;
    } catch (e) {
      if (mine !== setupSeq) return;
      setupError = refuseOf(e);
    } finally {
      if (mine === setupSeq) applyIdentity();
    }
  }

  /** The manager module's usability axes for THIS principal (fail-closed
   * for an unread/absent row — store/capabilities.ts). Presentation leg
   * only; the owning APIs keep their own gates. */
  function managerUsable(): boolean {
    const axes = managerAxes(capabilitiesStore.getState());
    return axes.installed && axes.permitted && axes.available;
  }

  /** Reads the management-plane faces (storage spaces/disks/topology +
  * network observation) — only on deployments with a usable manager
  * module, and at most once per session (a mid-session manager
  * appearance starts them; disappearances just prune the blocks). */
  function loadManagerPlaneFaces(): void {
    if (!managerUsable() || managerLoadsStarted) return;
    managerLoadsStarted = true;
    void loadSpaces();
    void loadDisks();
    void loadTopology();
    void loadNetwork();
  }

  async function loadStatus(): Promise<void> {
    const mine = ++statusSeq;
    try {
      const res = await getStatus();
      if (mine !== statusSeq) return;
      requireEnvelopeField(res, "temps");
      status = res;
      statusError = null;
    } catch (e) {
      if (mine !== statusSeq) return;
      statusError = refuseOf(e);
    } finally {
      if (mine === statusSeq) {
        applyHealth();
        applyMetrics();
        applyHistory();
        applyUnavailableSummary();
      }
    }
  }

  async function loadHistory(): Promise<void> {
    const mine = ++historySeq;
    try {
      const res = await getStatusHistory();
      if (mine !== historySeq) return;
      requireEnvelopeField(res, "samples");
      history = res;
      historyError = null;
    } catch (e) {
      if (mine !== historySeq) return;
      historyError = refuseOf(e);
    } finally {
      if (mine === historySeq) {
        applyHistory();
      }
    }
  }

  async function loadSpaces(): Promise<void> {
    const mine = ++spacesSeq;
    try {
      const res = await listSpaces();
      if (mine !== spacesSeq) return;
      requireEnvelopeField(res, "spaces");
      spaces = res;
      spacesError = null;
    } catch (e) {
      if (mine !== spacesSeq) return;
      spacesError = refuseOf(e);
    } finally {
      if (mine === spacesSeq) {
        applySpaces();
        // Topology may resolve first; refresh its labels when the space
        // names arrive so the normal view does not expose filesystem IDs.
        applyCapacity();
      }
    }
  }

  async function loadDisks(): Promise<void> {
    const mine = ++disksSeq;
    try {
      const res = await listDisks();
      if (mine !== disksSeq) return;
      requireEnvelopeField(res, "disks");
      disks = res;
      disksError = null;
    } catch (e) {
      if (mine !== disksSeq) return;
      disksError = refuseOf(e);
    } finally {
      if (mine === disksSeq) applyDisks();
    }
  }

  async function loadTopology(): Promise<void> {
    const mine = ++topologySeq;
    try {
      const res = await getSpaceTopology();
      if (mine !== topologySeq) return;
      requireEnvelopeAggregate(res);
      topology = res;
      topologyError = null;
    } catch (e) {
      if (mine !== topologySeq) return;
      topologyError = refuseOf(e);
    } finally {
      if (mine === topologySeq) applyCapacity();
    }
  }

  async function loadNetwork(): Promise<void> {
    const mine = ++networkSeq;
    try {
      // The shared network client (naslo-5i6j) — the answer wraps the
      // observation in {observation}; unwrapped once, at the only call
      // site.
      const res = await observeNetwork();
      if (mine !== networkSeq) return;
      const observation = res.observation;
      requireEnvelopeField(observation, "links");
      network = observation;
      networkError = null;
    } catch (e) {
      if (mine !== networkSeq) return;
      networkError = refuseOf(e);
    } finally {
      if (mine === networkSeq) applyNetwork();
    }
  }

  async function loadAlerts(): Promise<void> {
    const mine = ++alertsSeq;
    try {
      // The shared notification client validates the envelope itself
      // (client-side INTERNAL on poison payloads) — no local re-check.
      // naslo-cmaf: NO state filter — the state axis is the DELIVERY
      // vocabulary (PENDING/SENDING/SENT/FAILED/EXPIRED), "unread" would
      // be a typed SCHEMA_INVALID refusal. Unread is readAt's absence,
      // sieved client-side over a wider newest-first page.
      const res = await listNotificationRecords({ limit: ALERTS_FETCH_LIMIT });
      if (mine !== alertsSeq) return;
      const unread = res.notifications.filter((n) => n.readAt === undefined);
      alerts = {
        notifications: unread.slice(0, ALERTS_SHOWN),
        // The slice's "more" note: the shown slice is everything the
        // sieve found, and the page itself was not truncated mid-scan.
        complete: res.complete && unread.length <= ALERTS_SHOWN,
      };
      alertsError = null;
    } catch (e) {
      if (mine !== alertsSeq) return;
      alertsError = refuseOf(e);
    } finally {
      if (mine === alertsSeq) applyAlerts();
    }
  }

  async function loadOperations(): Promise<void> {
    const mine = ++operationsSeq;
    try {
      // Shared operations client (envelope validated there).
      const res = await listOperations({ limit: OPS_SHOWN });
      if (mine !== operationsSeq) return;
      operations = res;
      operationsError = null;
    } catch (e) {
      if (mine !== operationsSeq) return;
      operationsError = refuseOf(e);
    } finally {
      if (mine === operationsSeq) applyOps();
    }
  }

  const unsubLocale = languageStore.subscribe(render);
  // Capability flips re-render the board (naslo-rpjx): a manager module
  // appearing mid-session adds the storage/network blocks and starts
  // their reads once; a manager going away prunes the blocks (in-flight
  // answers land in detached slots — inert). Content faces are immune.
  let managerLoadsStarted = false;
  const unsubCapabilities = capabilitiesStore.subscribe(() => {
    render();
    loadManagerPlaneFaces();
  });
  // Live re-poll (naslo-l7g4): the loop mechanics are the shared
  // ui/panelPoll.ts chain the shell panels and the mediaApp admin scan
  // poll already run — hidden ticks SKIP their fetches and reschedule at
  // the backed-off delay, and the visibilitychange leg refreshes
  // immediately on return (a tab switched away no longer keeps hitting
  // status+history every 5s). The Dashboard is an ordinary App window,
  // not a shell popover with an open state: the cadence does not
  // distinguish one (openMs = closedMs).
  let torn = false;
  const poll = mountPanelPoll(
    () => true,
    {
      openMs: POLL_MS,
      closedMs: POLL_MS,
      hiddenBackoffFactor: DASHBOARD_HIDDEN_BACKOFF_FACTOR,
      // Window closed → tear the subscriptions + poll loop down
      // (settingsApp precedent for the subscriptions; the loop is this
      // rewrite's addition and MUST leave with the window). Also read
      // live by the visibilitychange leg: no refresh for a dead view.
      continueWhen: () => !torn,
      tick: async () => {
        await Promise.all([loadStatus(), loadHistory()]);
      },
    },
  );
  const unsubWm = windowManager.subscribe(() => {
    if (!windowManager.getState().windows.some((w) => w.id === record.id)) teardown();
  });
  function teardown(): void {
    if (torn) return;
    torn = true;
    poll.destroy();
    unsubLocale();
    unsubCapabilities();
    unsubWm();
  }

  render();
  void loadSetup();
  void loadStatus();
  void loadHistory();
  loadManagerPlaneFaces();
  void loadAlerts();
  void loadOperations();
  poll.scheduleTick();
  return root;
}
