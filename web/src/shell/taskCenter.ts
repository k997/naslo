/*
 * Shell-level task center (naslo-v7e, qna/06 Q43 + qna/07 §D): ONE global
 * surface for server-owned Operations — not a heavy tray, not per-app
 * chrome. Mounted by the desktop shell next to the launcher/search; the
 * button opens a panel that mirrors the operation read face and speaks
 * the one cancel verb.
 *
 * Discipline carried by this component:
 *  - SIX-STATE VOCABULARY verbatim (openapi OperationView.state /
 *    architecture.md §9): queued/running/succeeded/failed/cancelled/
 *    interrupted. interrupted renders as its OWN state (uncertain outcome,
 *    holds retained) — never folded into failed, never offered a retry
 *    (no such endpoint exists; the honest next step is re-observation,
 *    the reload button). interrupted rows DO get an explicit ABANDON
 *    entry (naslo-yrqc): the row is non-terminal on the server and its
 *    fences block the owning domain's later work (e.g. the next scheduled
 *    backup slot); abandoning goes through the same cancel endpoint,
 *    which composes a result-unknown abandonment note (naslo-z8y2) —
 *    always behind its own confirm dialog.
 *  - Cancel on non-terminal rows (queued/running; interrupted via the
 *    abandon entry above). The confirm gate
 *    follows the row's OperationView.confirm semantics (openapi):
 *    NOT_REQUIRED cancels directly; PENDING/CONFIRMED (the dangerous
 *    family) pass the normal-tier confirm dialog first. A 200 answer is
 *    rendered VERBATIM — a still-running answer keeps showing running
 *    with a "request delivered" note; the terminal state settles via the
 *    server's own observation (诚实呈现, internal/api/operations.go
 *    header). A terminal-row cancel refusal (DEPENDENCY_BLOCKED) renders
 *    in place, never retried blindly.
 *  - errorMessage renders verbatim (原文透传); API refusals render per
 *    qna/07 §I.2 — localized message by stable code, raw
 *    code/message/details folded into a "view details" region, unknown
 *    codes shown verbatim.
 *  - Grouping (§11.1 "App 内显示关联 Task 详情，同时保留 Global Tasks
 *    汇总"): rows group by their kind word — the kind IS the source face.
 *    The reverse jump (open the owning App window on the row's resource)
 *    is NOT wired in this batch (the per-app surfaces are separate
 *    tickets' write sets); the kind group + verbatim target is the
 *    locating convention until those land — the gap is recorded on the
 *    ticket, not disguised with a fake link.
 *  - Polling: the list refreshes every 5s while the panel is open, every
 *    30s while closed, and backs off ×5 while document.hidden (the
 *    visibility listener also refreshes immediately on re-visible).
 *    The tick ALSO carries the shell's mid-session capability
 *    re-discovery (naslo-lgrh): every tick at least TASK_POLL_CLOSED_MS
 *    past the last capability read re-reads GET /api/v1/capabilities —
 *    no independent timer, and the same hidden backoff covers it.
 *  - Every stable node carries a data-testid; assertions never bind copy.
 */
import "../styles/shellpanels.css";
import "../styles/taskcenter.css";
import { el } from "../ui/dom.ts";
import { languageStore, t, type CatalogKey } from "../i18n.ts";
import { isApiError } from "../api/client.ts";
import {
  OPERATION_STATES,
  cancelOperation,
  listOperations,
  type OperationView,
} from "../api/operations.ts";
import { taskStore, type WireRefusal } from "../store/taskStore.ts";
import { capabilitiesStore } from "../store/capabilities.ts";
import { windowManager } from "../wm/windowManager.ts";
import { confirmDialog } from "../ui/confirm.ts";
import { skeleton } from "../ui/skeleton.ts";
import { functionalIcon } from "../ui/icons/index.ts";
// Shared shell-panel mutual exclusion and Zag popover assembly.
import { mountShellPopover } from "./shellPanels.ts";
// Shared panel polling loop (naslo-j0vu, ui/ since naslo-tbi2): the
// setTimeout chain below.
import { mountPanelPoll } from "../ui/panelPoll.ts";

/** Refresh cadence while the panel is OPEN (ms). */
export const TASK_POLL_OPEN_MS = 5000;
/** Refresh cadence while the panel is CLOSED (the mirror stays fresh for
 * reopen and for delivered cancel requests to settle). This closed-cadence
 * value also feeds the settings protectionView's shared mirror — the
 * pinned duty at the poll assembly below. */
export const TASK_POLL_CLOSED_MS = 30000;
/** Multiplier applied to the cadence while document.hidden. */
export const TASK_HIDDEN_BACKOFF_FACTOR = 5;
/** Page size for the list read (bounded window; older rows via the
 * keyset "load more", never an unbounded replay). */
export const TASK_PAGE_LIMIT = 50;

/** §I.2: stable error codes plausible on this face map to a localized
 * message + suggested action; anything else falls to the verbatim
 * fallback (and always keeps the raw answer in the folded details). */
const ERROR_MESSAGE_KEYS: Record<string, CatalogKey> = {
  PERMISSION_DENIED: "taskcenter.error.PERMISSION_DENIED",
  UNAUTHORIZED: "taskcenter.error.UNAUTHORIZED",
  NOT_FOUND: "taskcenter.error.NOT_FOUND",
  DEPENDENCY_BLOCKED: "taskcenter.error.DEPENDENCY_BLOCKED",
  SCHEMA_INVALID: "taskcenter.error.SCHEMA_INVALID",
  IDEMPOTENCY_KEY_REUSED: "taskcenter.error.IDEMPOTENCY_KEY_REUSED",
  SERVER_BUSY: "taskcenter.error.SERVER_BUSY",
  TIMEOUT: "taskcenter.error.TIMEOUT",
};

function refusalFromError(err: unknown): WireRefusal {
  if (isApiError(err)) {
    return {
      code: err.code,
      message: err.wire.message,
      ...(err.wire.details !== undefined ? { details: err.wire.details } : {}),
    };
  }
  // Transport-level failure: the documented client-side INTERNAL
  // convention (never a fabricated server answer).
  return { code: "INTERNAL", message: err instanceof Error ? err.message : String(err) };
}

/** State label for a row: the localized label for a KNOWN six-state word;
 * any other wire value renders verbatim (honest fallback, never masked).
 * Exported for the in-app filtered task views (naslo-7m82 ②) so the
 * six-state label table stays single-sourced here. */
export function taskStateLabel(state: string): string {
  return (OPERATION_STATES as readonly string[]).includes(state)
    ? t(`taskcenter.state.${state}` as CatalogKey)
    : state;
}

/** The kind word IS the source face (api/operations.ts). The first dotted
 * prefix routes the reverse jump to the owning App window (qna/07 §D 双向
 * 跳转, naslo-7m82 ②): files.* opens Files; the settings-family prefixes
 * (protection/storage/principal/webauthn/share/config) open Settings —
 * the wm's app-level open() is the routing surface today. An unmapped
 * kind keeps its verbatim title with NO link (never a fabricated jump). */
const KIND_SOURCE_APPS: ReadonlyArray<readonly [prefix: string, appId: string]> = [
  ["files.", "files"],
  ["protection.", "settings"],
  ["storage.", "settings"],
  ["principal.", "settings"],
  ["webauthn.", "settings"],
  ["share.", "settings"],
  ["config.", "settings"],
];

function kindSourceApp(kind: string): string | undefined {
  for (const [prefix, appId] of KIND_SOURCE_APPS) {
    if (kind.startsWith(prefix)) return appId;
  }
  return undefined;
}

/** "1h 2m 3s"-style duration from two wire timestamps; null when either
 * side is absent or unparseable (an absent fact stays absent). */
function durationBetween(startIso: string | undefined, endIso: string | undefined): string | null {
  if (startIso === undefined || endIso === undefined) return null;
  const start = Date.parse(startIso);
  const end = Date.parse(endIso);
  if (Number.isNaN(start) || Number.isNaN(end)) return null;
  return formatDuration(Math.max(0, end - start));
}

function formatDuration(ms: number): string {
  const totalSeconds = Math.floor(ms / 1000);
  const h = Math.floor(totalSeconds / 3600);
  const m = Math.floor((totalSeconds % 3600) / 60);
  const s = totalSeconds % 60;
  if (h > 0) return `${h}h ${m}m ${s}s`;
  if (m > 0) return `${m}m ${s}s`;
  return `${s}s`;
}

/** naslo-9o28c (任务时间本地化): the row's started moment in the user's
 * locale/zone — the raw RFC3339 wire word is a protocol fact, not a
 * presentation face (dashboardApp.ts formatCollectedAt's same approach,
 * kept local here: no cross-app import). An unparseable wire value stays
 * verbatim (honest fallback, never a fabricated date). */
function formatTimestamp(iso: string): string {
  const timestamp = Date.parse(iso);
  if (!Number.isFinite(timestamp)) return iso;
  const locale = languageStore.getState().locale === "zh" ? "zh-CN" : "en-US";
  return new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" }).format(timestamp);
}

export interface TaskCenterHandles {
  destroy: () => void;
}

/** The mounted panel's open hook, registered by mountTaskCenter and
 * cleared on destroy. The app-side task views jump through
 * openTaskCenter(); with no shell panel mounted it is an honest no-op
 * (never a fabricated surface). */
let activePanel: { open: () => void } | null = null;

/** Opens the global task center panel from an in-app task view
 * (naslo-7m82 ②). */
export function openTaskCenter(): void {
  activePanel?.open();
}

/**
 * Mounts the task center: the shell button into `topBar`, the panel into
 * `shellRoot` (the positioned desktop root). Returns the destroy hook.
 */
export function mountTaskCenter(topBar: HTMLElement, shellRoot: HTMLElement): TaskCenterHandles {
  /** Bumped on destroy; async continuations from earlier generations are
   * dropped instead of rendering into a dead panel. */
  let generation = 0;
  const mountedGeneration = generation;

  const button = el("button", {
    type: "button",
    class: "taskcenter-button",
    "data-testid": "taskcenter-button",
  });
  button.append(functionalIcon("tasks"));

  const panel = el("section", {
    class: "taskcenter-panel",
    "data-testid": "taskcenter-panel",
    hidden: "",
  });
  shellRoot.append(panel);
  topBar.append(button);

  const header = el("header", { class: "taskcenter-header" });
  const title = el("h2", { class: "taskcenter-title", "data-testid": "taskcenter-title" });
  const reloadButton = el("button", {
    type: "button",
    class: "taskcenter-tool",
    "data-testid": "taskcenter-reload",
  });
  reloadButton.replaceChildren(functionalIcon("refresh"));
  const closeButton = el("button", {
    type: "button",
    class: "taskcenter-tool",
    "data-testid": "taskcenter-close",
  });
  header.append(title, reloadButton, closeButton);

  const body = el("div", { class: "taskcenter-body", "data-testid": "taskcenter-body" });
  panel.append(header, body);

  let open = false;
  /** True once the first list read has ANSWERED (success or refusal) —
   * an empty list before that renders "loading", never a premature
   * "no tasks". */
  let loadedOnce = false;
  /** How many keyset pages the mirror currently holds (1 = the fresh
   * page only). A poll replaces the FIRST page and keeps anything the
   * "load more" appended — a routine refresh never wipes loaded rows. */
  let pagesLoaded = 1;
  /** Rows whose cancel POST answered 200 while the row still reads
   * non-terminal: the note stays until the server's observation settles
   * the row (never a local state upgrade). */
  const cancelDelivered = new Set<string>();
  /** Per-row cancel refusals (§I.2 presentation), keyed by uid. */
  const cancelRefusals = new Map<string, WireRefusal>();
  /** Rows with a cancel POST in flight (button disabled meanwhile). */
  const cancelPending = new Set<string>();

  function setButtonAria(): void {
    button.setAttribute("aria-label", t("taskcenter.button.aria"));
    button.setAttribute("title", t("taskcenter.button.aria"));
  }

  function setOpen(next: boolean): void {
    open = next;
    // The shared popover owns hidden/aria state; this callback owns the
    // task center's open-state side effects.
    if (open) {
      void refreshList();
    }
    // The cadence follows the open state NOW — a pending closed-cadence
    // timer must not delay the open cadence (and vice versa).
    poll.scheduleTick();
  }

  // --- shared shell-panel popover (naslo-s896) ---------------------------
  const shellPopover = mountShellPopover({
    key: "taskcenter",
    trigger: button,
    panel,
    onOpenChange: setOpen,
  });
  activePanel = { open: () => shellPopover.setOpen(true) };

  /** One list read; a refusal keeps the last known rows (a failed poll is
   * never rendered as "no tasks"). */
  async function refreshList(): Promise<void> {
    try {
      const page = await listOperations({ limit: TASK_PAGE_LIMIT });
      if (generation !== mountedGeneration) return;
      const store = taskStore.getState();
      if (pagesLoaded > 1) {
        // Keep the older rows "load more" brought in: the fresh page is
        // the newest window; anything it does not carry is older (wire
        // order newest → oldest). Operations rows are an append-only
        // ledger — they do not vanish between reads.
        const fresh = new Set(page.operations.map((op) => op.uid));
        const kept = store.operations.filter((op) => !fresh.has(op.uid));
        // naslo-b5u8: the merged mirror's pagination state belongs to the
        // DEEPEST loaded page, not to the fresh first window. The fresh
        // page's cursor points after the newest 50 — once the head has
        // moved, that boundary sits INSIDE the already-held region, so
        // reusing it would make the next "load more" re-fetch held rows
        // (and appendPage's dedupe would move them to the tail, scramb-
        // ling the newest→oldest order). The held cursor/complete are the
        // deepest page's own keyset answer; over an append-only ledger
        // they stay valid across refreshes. Re-sorting in appendPage can-
        // not substitute: a stale cursor would re-serve the same window
        // forever and pagination would never advance past it.
        store.setPage({
          operations: [...page.operations, ...kept],
          complete: store.listComplete,
          ...(store.nextCursor !== null ? { nextCursor: store.nextCursor } : {}),
        });
      } else {
        store.setPage(page);
      }
    } catch (err) {
      if (generation !== mountedGeneration) return;
      taskStore.getState().setRefusal(refusalFromError(err));
    }
    if (generation !== mountedGeneration) return;
    loadedOnce = true;
    render();
  }

  async function loadOlder(): Promise<void> {
    const cursor = taskStore.getState().nextCursor;
    if (cursor === null) return;
    try {
      const page = await listOperations({ limit: TASK_PAGE_LIMIT, cursor });
      if (generation !== mountedGeneration) return;
      taskStore.getState().appendPage(page);
      pagesLoaded += 1;
    } catch (err) {
      if (generation !== mountedGeneration) return;
      taskStore.getState().setRefusal(refusalFromError(err));
    }
    if (generation !== mountedGeneration) return;
    render();
  }

  /** The one cancel verb. Confirm gate per the row's confirm word
   * (NOT_REQUIRED → direct; PENDING/CONFIRMED → normal-tier dialog).
   * Interrupted rows get the SAME endpoint but an ABANDON decision
   * (naslo-yrqc): the outcome is unproven and the row holds fences —
   * the server composes an abandonment note (naslo-z8y2), so the entry
   * is always behind its own confirm, never one-click. */
  async function requestCancel(row: OperationView): Promise<void> {
    if (row.state === "interrupted") {
      // naslo-9o28c (danger 变体): both outcome-changing confirms here
      // carry the danger face — abandon discards an unproven outcome and
      // the dangerous-family cancel stops a DANGEROUS operation.
      const ok = await confirmDialog({
        tier: "normal",
        titleKey: "taskcenter.abandon.confirm.title",
        message: t("taskcenter.abandon.confirm.message"),
        danger: true,
      });
      if (!ok) return;
    } else {
      if (row.state !== "queued" && row.state !== "running") return;
      if (row.confirm !== "NOT_REQUIRED") {
        const ok = await confirmDialog({
          tier: "normal",
          titleKey: "confirm.normal.title",
          message: t("taskcenter.cancel.confirm.message"),
          danger: true,
        });
        if (!ok) return;
      }
    }
    cancelPending.add(row.uid);
    render();
    try {
      const updated = await cancelOperation(row.uid);
      if (generation !== mountedGeneration) return;
      cancelRefusals.delete(row.uid);
      taskStore.getState().patchOperation(updated);
      if (updated.state === "queued" || updated.state === "running") {
        // Honest delivery note — the terminal state settles via the
        // server's observation, not a local upgrade.
        cancelDelivered.add(row.uid);
      } else {
        cancelDelivered.delete(row.uid);
      }
    } catch (err) {
      if (generation !== mountedGeneration) return;
      cancelRefusals.set(row.uid, refusalFromError(err));
    } finally {
      cancelPending.delete(row.uid);
    }
    if (generation !== mountedGeneration) return;
    render();
  }

  function buildRefusalView(refusal: WireRefusal, testid: string): HTMLElement {
    const box = el("details", { class: "taskcenter-refusal", "data-testid": testid });
    const known = ERROR_MESSAGE_KEYS[refusal.code];
    const line = known !== undefined
      ? t(known)
      : `${t("taskcenter.error.prefix")} ${refusal.code} — ${refusal.message}`;
    box.append(el("span", { class: "taskcenter-refusal-line", "data-testid": `${testid}-line` }, line));
    const details = el("div", { class: "taskcenter-refusal-details", "data-testid": `${testid}-details` });
    details.append(
      el("code", {}, `code: ${refusal.code}`),
      el("code", {}, `message: ${refusal.message}`),
    );
    if (refusal.details !== undefined) {
      details.append(el("code", {}, `details: ${JSON.stringify(refusal.details)}`));
    }
    box.append(details, el("summary", {}, t("taskcenter.error.details")));
    return box;
  }

  function buildRow(row: OperationView): HTMLElement {
    const li = el("li", {
      class: "taskcenter-row",
      "data-testid": `task-row-${row.uid}`,
      "data-state": row.state,
    });

    const main = el("div", { class: "taskcenter-row-main" });
    main.append(
      el("span", {
        class: "taskcenter-state-chip",
        "data-testid": `task-row-state-${row.uid}`,
        "data-state": row.state,
      }, taskStateLabel(row.state)),
      el("span", {
        class: "taskcenter-row-target",
        "data-testid": `task-row-target-${row.uid}`,
      }, row.target),
    );
    li.append(main);

    // naslo-9o28c (任务时间本地化): started renders localized, not raw
    // RFC3339; an absent moment stays an em dash (never a fabricated zero).
    const started = row.startedAt !== undefined ? formatTimestamp(row.startedAt) : "—";
    // A running row's duration counts from the server's startedAt to
    // NOW (presentation of server facts, refreshed on every poll); a
    // terminal row uses the server's own finishedAt.
    const duration = row.state === "running"
      ? durationBetween(row.startedAt, new Date().toISOString())
      : durationBetween(row.startedAt, row.finishedAt);
    const meta = el("div", { class: "taskcenter-row-meta" });
    const progress = el("span", {
      class: "taskcenter-row-progress",
      "data-testid": `task-row-progress-${row.uid}`,
    }, `${row.progressDone}/${row.progressTotal}`);
    progress.setAttribute("title", t("taskcenter.column.progress"));
    const startedSpan = el("span", {
      class: "taskcenter-row-started",
      "data-testid": `task-row-started-${row.uid}`,
    }, started);
    startedSpan.setAttribute("title", t("taskcenter.column.started"));
    const durationSpan = el("span", {
      class: "taskcenter-row-duration",
      "data-testid": `task-row-duration-${row.uid}`,
    }, duration ?? "—");
    durationSpan.setAttribute("title", t("taskcenter.column.duration"));
    meta.append(progress, startedSpan, durationSpan);
    li.append(meta);

    if (row.state === "interrupted") {
      // §9: interrupted is its own state — the hint explains the honest
      // next step (re-observe), never folded into the failed presentation.
      li.append(el("p", {
        class: "taskcenter-row-hint",
        "data-testid": `task-row-hint-${row.uid}`,
      }, t("taskcenter.state.interrupted.hint")));
    }
    if (row.errorMessage !== undefined) {
      // The domain's verbatim text (原文透传, 不折叠不改写).
      li.append(el("p", {
        class: "taskcenter-row-error",
        "data-testid": `task-row-error-${row.uid}`,
      }, row.errorMessage));
    }
    if (cancelDelivered.has(row.uid) && (row.state === "queued" || row.state === "running")) {
      li.append(el("p", {
        class: "taskcenter-row-hint",
        "data-testid": `task-row-cancel-note-${row.uid}`,
      }, t("taskcenter.cancel.delivered")));
    }
    const rowRefusal = cancelRefusals.get(row.uid);
    if (rowRefusal !== undefined) {
      li.append(buildRefusalView(rowRefusal, `task-row-refusal-${row.uid}`));
    }

    if (row.state === "queued" || row.state === "running" || row.state === "interrupted") {
      const abandoning = row.state === "interrupted";
      const cancel = el("button", {
        type: "button",
        class: "taskcenter-cancel",
        "data-testid": `task-row-cancel-${row.uid}`,
        "aria-label": t(abandoning ? "taskcenter.abandon.aria" : "taskcenter.cancel.aria"),
      });
      cancel.textContent = t(abandoning ? "taskcenter.abandon" : "taskcenter.cancel");
      cancel.disabled = cancelPending.has(row.uid);
      cancel.addEventListener("click", () => {
        void requestCancel(row);
      });
      const actions = el("div", { class: "taskcenter-row-actions" });
      actions.append(cancel);
      li.append(actions);
    }
    return li;
  }

  function render(): void {
    title.textContent = t("taskcenter.title");
    reloadButton.setAttribute("aria-label", t("taskcenter.reload.aria"));
    closeButton.replaceChildren(functionalIcon("close"));
    closeButton.setAttribute("aria-label", t("taskcenter.close.aria"));
    panel.setAttribute("aria-label", t("taskcenter.title"));
    setButtonAria();

    const state = taskStore.getState();
    const children: HTMLElement[] = [];

    if (state.refusal !== null) {
      children.push(buildRefusalView(state.refusal, "taskcenter-refusal"));
    }

    if (state.operations.length === 0) {
      if (!loadedOnce && state.refusal === null) {
        // naslo-9o28c (面板首屏骨架): the first screen shows the shared
        // skeleton primitive (3 bars over the panel's row rhythm) instead
        // of a bare "Loading…" line; the catalog word stays as the
        // skeleton's caption/aria fallback. The empty word keeps its own
        // paragraph once the answer has landed.
        children.push(skeleton("taskcenter-empty", { rows: 3, labelKey: "taskcenter.loading" }));
      } else {
        children.push(el("p", {
          class: "taskcenter-status",
          "data-testid": "taskcenter-empty",
        }, t("taskcenter.empty")));
      }
    } else {
      // Group by kind (the source face), groups ordered by their newest
      // row; within a group the wire order stands (newest → oldest).
      const groups = new Map<string, OperationView[]>();
      for (const row of state.operations) {
        const bucket = groups.get(row.kind);
        if (bucket === undefined) groups.set(row.kind, [row]);
        else bucket.push(row);
      }
      for (const [kind, rows] of groups) {
        const group = el("section", {
          class: "taskcenter-group",
          "data-testid": `task-group-${kind}`,
        });
        group.setAttribute("aria-label", `${t("taskcenter.group.aria")}: ${kind}`);
        // Reverse jump (naslo-7m82 ②): a mapped kind group's title IS the
        // control that opens the owning App window; an unmapped kind keeps
        // the plain verbatim title (no link, never a fabricated one).
        const sourceApp = kindSourceApp(kind);
        const title: HTMLElement = sourceApp === undefined
          ? el("h3", {
              class: "taskcenter-group-title",
              "data-testid": `task-group-title-${kind}`,
            }, kind)
          : el("button", {
              type: "button",
              class: "taskcenter-group-title taskcenter-group-jump",
              "data-testid": `task-group-title-${kind}`,
              "data-group-jump": sourceApp,
              title: t("taskcenter.group.jump.aria"),
              "aria-label": `${t("taskcenter.group.jump.aria")}: ${kind}`,
            }, kind);
        if (sourceApp !== undefined) {
          title.addEventListener("click", () => {
            windowManager.getState().open(sourceApp);
          });
        }
        group.append(title);
        const ul = el("ul", { class: "taskcenter-rows", "data-testid": `task-group-rows-${kind}` });
        for (const row of rows) ul.append(buildRow(row));
        group.append(ul);
        children.push(group);
      }
      if (!state.listComplete && state.nextCursor !== null) {
        const more = el("button", {
          type: "button",
          class: "taskcenter-tool",
          "data-testid": "taskcenter-load-more",
        }, t("taskcenter.loadMore"));
        more.addEventListener("click", () => {
          void loadOlder();
        });
        children.push(more);
      }
    }
    body.replaceChildren(...children);
  }

  // --- polling (shared loop, naslo-j0vu) --------------------------------
  // DUTY OF THE 30s CLOSED CADENCE (pinned): beyond this panel's own
  // reopen, the closed-cadence polling keeps the shared operations mirror
  // (store/taskStore) fresh for the settings protectionView's in-app
  // filtered task view, which starts NO fetch loop of its own and rides
  // this panel's polling (evidence: apps/settingsApp/protectionView.ts —
  // "kept fresh by the shell task center's own polling"). Never fold it
  // into the open cadence.
  //
  // SECOND DUTY OF THE TICK (naslo-lgrh): mid-session capability
  // re-discovery (architecture.md §11.1 — Manager 状态变化后重新发现能力并
  // 更新导航). Before this, refresh() ran only at desktop mount
  // (router.ts) and once per session (shell/managerUI.ts), so a Manager
  // stopping or arriving mid-session never moved the launcher entries.
  // The re-read rides THIS loop's ticks — no independent timer: a tick at
  // least TASK_POLL_CLOSED_MS past the last capability read refreshes the
  // store (closed cadence reads every tick; the open cadence floors at
  // the closed cadence; hidden ticks skip their work, so the backoff
  // covers this leg too). Fire-and-forget like the router's boot probe:
  // the store folds any refusal fail-closed and never rejects, and a slow
  // face read must never stall the list cadence. Consumers (desktop
  // launcher/icons via capabilitiesStore.subscribe, registry's
  // moduleSeesApp live read) react to the flip on their own seams. The
  // clock starts at mount because the router's boot probe owns the
  // mount-time read — the first later read is one closed cadence in.
  let lastCapabilityReadAt = Date.now();
  async function tickWithCapabilityReDiscovery(): Promise<void> {
    const now = Date.now();
    if (now - lastCapabilityReadAt >= TASK_POLL_CLOSED_MS) {
      lastCapabilityReadAt = now;
      void capabilitiesStore.getState().refresh();
    }
    await refreshList();
  }
  const poll = mountPanelPoll(() => open, {
    openMs: TASK_POLL_OPEN_MS,
    closedMs: TASK_POLL_CLOSED_MS,
    hiddenBackoffFactor: TASK_HIDDEN_BACKOFF_FACTOR,
    // The panel polls for its whole lifetime; only teardown ends it.
    continueWhen: () => true,
    tick: tickWithCapabilityReDiscovery,
  });

  const unsubscribeLanguage = languageStore.subscribe(() => {
    render();
  });
  const unsubscribeTasks = taskStore.subscribe(() => {
    render();
  });

  reloadButton.addEventListener("click", () => {
    void refreshList();
  });
  closeButton.addEventListener("click", () => shellPopover.setOpen(false));

  // Initial paint + first fetch (the store mirror starts empty; the first
  // server answer, not an assumption, decides what the panel shows).
  render();
  void refreshList().then(() => {
    if (generation !== mountedGeneration) return;
    poll.scheduleTick();
  });

  return {
    destroy: () => {
      shellPopover.destroy();
      activePanel = null;
      generation += 1;
      poll.destroy();
      unsubscribeLanguage();
      unsubscribeTasks();
      cancelDelivered.clear();
      cancelRefusals.clear();
      cancelPending.clear();
      panel.remove();
      button.remove();
    },
  };
}
