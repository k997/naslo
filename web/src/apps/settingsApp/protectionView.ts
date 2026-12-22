/*
 * Protection admin view over api/versions.ts + api/protection.ts
 * (internal/api/versions.go + protection_overview.go — the wire
 * contracts; this file only renders).
 *
 * naslo-dpt.3 four-partition overview (architecture.md §8.1): the entry
 * opens with four status cards (snapshot / backup / sync / version
 * history) over the aggregate face (GET /api/v1/protection/overview).
 * Every absent partition renders its typed reason word VERBATIM — the
 * aggregate never claims "all is well", and this view does not translate
 * wire words into invented copy. The version history card carries the
 * one in-product entry jump (the object picker below, the dpt.2 file
 * history face). The Shared Folder protection block
 * (renderFolderProtectionBlock) asks the folder question over the same
 * aggregate and is the embeddable component for a Shared Folder detail
 * page (53j.4).
 *
 * File history (naslo-dpt.2) below: architecture.md §6.3 统一文件历史
 * 入口: 选对象 → 版本列表(来源/时间/类型/字节数/可访问性逐条标注) →
 * 恢复两目标位(原位置 / 其他已授权位置)。恢复是写操作: 预览(§8.1 来
 * 源/目标/覆盖范围) → 确认门 → 提交(Idempotency-Key)→ 操作行轮询(写后
 * 必观察: 202 只是受理,终态才是观察)。
 *
 * Honesty: absent sources render their reason word verbatim (the snapshot
 * engine being unwired is the CURRENT product fact — 快照来源缺席词逐字
 * 上屏,不伪造快照版本); truncated 与 notes 逐字透传(预算截断与不可考
 * 点都是用户有权看到的事实); 服务端 typed 拒绝经 ui/refusal errorBox 呈现
 * (映射人话+建议动作,原 code/message 逐字保留), 绝不盲重试。Since
 * naslo-o4wv the tab itself is unconditional in the shell (settingsApp.ts)
 * — §8.1's one Data Protection entry stays reachable with no registered
 * source; §6.3 没有历史提供者时不显示虚构历史 is answered per block here:
 * the sources banner below renders the absent words verbatim (never
 * invented availability), the version blocks answer with honest
 * empty/refusal words, and the discovery section always mounts with its
 * own honest absence.
 *
 * Lifecycle: the shell re-renders this view on locale switches and drops
 * it with the window; in-flight responses are dropped by the seq guard,
 * never applied to a stale view.
 */
import { t, type CatalogKey } from "../../i18n.ts";
import {
  listObjectVersions,
  listVersionSources,
  previewObjectRestore,
  submitObjectRestore,
  type ObjectRestorePlan,
  type ObjectRestorePreviewView,
  type ObjectVersion,
  type OperationRow,
  type VersionNote,
  type VersionSource,
} from "../../api/versions.ts";
// naslo-jj21: the restore poll observes via THE operations read client
// (operations.ts) — versions.ts's duplicate 8-field face is gone. The
// polled OperationView is a structural superset of the submit handle
// (OperationRow over api.BackupOperationView), so `op` keeps the handle
// type and classifies through operationSettled either way.
import { getOperation, operationSettled, transientOperationObserveFailure } from "../../api/operations.ts";
import { newIdempotencyKey } from "../../api/client.ts";
import { listFileRoots, type FileRoot } from "../../api/files.ts";
import {
  listBackupOrphans,
  protectionOverview,
  runBackupTask,
  type BackupOperationAccepted,
  type BackupOrphansView,
  type FolderAddress,
  type ProtectionOverviewView,
  type ProtectionPartition,
} from "../../api/protection.ts";
import { renderSyncAdminView } from "./syncView.ts";
import {
  DISCOVERY_IMPORTABLE,
  discoveryNotWired,
  externalDiscoveryImport,
  externalDiscoveriesScan,
  isDiscoveryApiError,
  type ExternalBackupDiscoveryRow,
  type ExternalDiscoveriesScanView,
} from "../../api/externalDiscovery.ts";
import { notify } from "../../ui/notify.ts";
import { listSpaces, type StorageSpace } from "../../api/storage.ts";
import { storageManagementLabel } from "../storageLabels.ts";
import { el } from "../../ui/dom.ts";
import { errorBox, refuseOf, type Refusal } from "../../ui/refusal.ts";
import { pageHeader } from "../../ui/pageHeader.ts";
import { skeleton } from "../../ui/skeleton.ts";
import { confirmDialog } from "../../ui/confirm.ts";
import { promptDialog } from "../../ui/prompt.ts";
import { taskStore } from "../../store/taskStore.ts";
import { openTaskCenter, taskStateLabel } from "../../shell/taskCenter.ts";
import { formatSize } from "./storageView.ts";
// Shared polling loop (ui/panelPoll.ts since naslo-tbi2 — the ONE
// setTimeout chain with hidden backoff and the visibilitychange
// immediate-refresh leg; naslo-gwsk moved the restore terminal poll onto
// it, replacing the fixed 200ms loop that re-fetched and re-rendered
// 300×/min for a minutes-long restore).
import { mountPanelPoll, type PanelPollHandles } from "../../ui/panelPoll.ts";

/* --- external backup discovery (naslo-6yco, dpt.9) ------------------------ */
/*
 * The scan/import face over GET/POST
 * /api/v1/protection/external/discoveries* (internal/api/
 * externaldiscovery.go; the wire pins live in
 * api/externalDiscovery.test.ts). The five presentation disciplines and
 * their render decisions:
 *
 *   1. 发现行 ≠ 登记行: the section stands alone under
 *      protection-discovery and its standing note (i18n) says the honest
 *      semantics; a discovery row carries ONLY the importable flag + the
 *      importVerdict word — no element here ever claims a "verified
 *      repository" fact, and nothing merges into a registered list.
 *   2. The import button renders only on importable rows whose verdict
 *      word is DISCOVERY_IMPORTABLE; a 201 renders the task's OWN facts
 *      verbatim (schedule "{}" + retention "{}") next to the dpt.9 note:
 *      import is always a manual task, automatic runs need an explicitly
 *      configured schedule.
 *   3. Non-importable rows render their importVerdict word VERBATIM plus
 *      a per-word honest explanation line (the word is never replaced by
 *      it); a word outside the pin renders alone — drift stays visible,
 *      never relabeled.
 *   4. Channel rows render for EVERY channel, degraded ones included,
 *      reason word + counts verbatim (never hidden).
 *   5. The unwired surface (typed 409, fail-closed) renders honest
 *      absence under protection-discovery-unwired with its words
 *      verbatim — not an error box, not silence, no invented rows.
 *
 * Honesty defaults shared with the rest of the view: wire words are
 * product data, refusals render through errorBox verbatim, and the
 * import write is observed by its 201 body (no optimistic claims).
 */

/** One honest explanation line per verdict word; the WORD itself renders
 * verbatim next to it (i18n catalog — see i18n.ts header for this
 * section). Words outside the pin table render without a note. */
const DISCOVERY_VERDICT_NOTES: Record<string, CatalogKey> = {
  DISCOVERY_IMPORTABLE: "protection.discovery.verdict.DISCOVERY_IMPORTABLE",
  DISCOVERY_MIRROR_ONLY_NO_HISTORY_CONTRACT:
    "protection.discovery.verdict.DISCOVERY_MIRROR_ONLY_NO_HISTORY_CONTRACT",
  DISCOVERY_NOT_A_BACKUP_TASK: "protection.discovery.verdict.DISCOVERY_NOT_A_BACKUP_TASK",
  DISCOVERY_REPO_FORM_ABSENT: "protection.discovery.verdict.DISCOVERY_REPO_FORM_ABSENT",
  DISCOVERY_SOURCE_SHAPE_UNSUPPORTED:
    "protection.discovery.verdict.DISCOVERY_SOURCE_SHAPE_UNSUPPORTED",
  DISCOVERY_SOURCE_OUTSIDE_TASK_VOCABULARY:
    "protection.discovery.verdict.DISCOVERY_SOURCE_OUTSIDE_TASK_VOCABULARY",
  DISCOVERY_TARGET_OUTSIDE_TASK_VOCABULARY:
    "protection.discovery.verdict.DISCOVERY_TARGET_OUTSIDE_TASK_VOCABULARY",
  DISCOVERY_RCLONE_CHANNEL_UNPINNED:
    "protection.discovery.verdict.DISCOVERY_RCLONE_CHANNEL_UNPINNED",
  DISCOVERY_NOT_UNDERSTOOD: "protection.discovery.verdict.DISCOVERY_NOT_UNDERSTOOD",
};

/** One honest explanation line per channel availability word. */
const DISCOVERY_REASON_NOTES: Record<string, CatalogKey> = {
  AVAILABLE: "protection.discovery.reason.AVAILABLE",
  BINARY_ABSENT: "protection.discovery.reason.BINARY_ABSENT",
  NO_FILES: "protection.discovery.reason.NO_FILES",
  PARSER_UNPINNED: "protection.discovery.reason.PARSER_UNPINNED",
  SCAN_FAILED: "protection.discovery.reason.SCAN_FAILED",
  TRUNCATED: "protection.discovery.reason.TRUNCATED",
};

/** Refusal extraction for this face: the face-private DiscoveryApiError
 * keeps the envelope verbatim (code outside client.ts's union included);
 * anything else goes through the shared typed path. */
function discoveryRefusal(e: unknown): Refusal {
  return isDiscoveryApiError(e) ? { ...e.wire } : refuseOf(e);
}

export interface RestoreTarget {
  mode: "original" | "explicit";
  targetRel?: string;
}

/** Restore-operation poll cadence + hidden backoff (naslo-gwsk), the
 * panelPoll.ts discipline word shape (taskCenter.ts precedent: constants
 * stay in the adopter module, exported for the cadence tests). A restore
 * is minutes-long; the fixed 200ms this replaced re-fetched and
 * re-rendered 300×/min for the whole duration. */
export const RESTORE_POLL_MS = 2000;
export const RESTORE_POLL_HIDDEN_BACKOFF_FACTOR = 5;

/** Renders the file history view into `root` (called fresh on every tab
 * switch and locale change; the caller owns the node). */
export function renderProtectionView(root: HTMLElement): void {
  let sources: VersionSource[] = [];
  let sourcesError: Refusal | null = null;
  let overview: ProtectionOverviewView | null = null;
  let overviewError: Refusal | null = null;
  /* --- backup task manual run (naslo-y6b1) --------------------------------
   * backupRunning gates the in-flight verb; backupStatus is the accepted
   * Operation's observation line (the row's own state is the only truth —
   * accepted is never rendered as done); backupFailure is the typed
   * refusal, verbatim. */
  let backupRunning: string | null = null;
  let backupStatus: { taskUid: string; opUID: string; line: string; final: boolean } | null = null;
  let backupFailure: Refusal | null = null;
  let backupPollAbort: AbortController | null = null;
  /* --- orphan snapshot read segment (naslo-y7nqz) -------------------------
   * One honest read per visible task after the overview lands: the
   * OPEN-count badge + per-row discovery time / disposal state (the read
   * gate is the task's own recovery-points chain; unauthorized and unknown
   * answers are the SAME empty 200, so a rendered segment never claims the
   * task exists). orphanRefusals keep typed refusals verbatim — never
   * silence. A superseded load (overview re-render) drops stale answers
   * via the seq guard. */
  let orphanViews: Record<string, BackupOrphansView> = {};
  let orphanRefusals: Record<string, Refusal> = {};
  let orphanLoadSeq = 0;
  let versions: ObjectVersion[] | null = null;
  let notes: VersionNote[] = [];
  let truncated = false;
  let objectError: Refusal | null = null;
  let loadingVersions = false;
  let rel = "";
  let fileRoots: FileRoot[] = [];
  let selectedRootId = "";
  let rootsLoading = true;
  let rootsError: Refusal | null = null;
  let busy = false;
  let restoreError: Refusal | null = null;
  let op: OperationRow | null = null;
  let opError: Refusal | null = null;
  /** Consecutive transient observation failures of the restore operation
   * poll (naslo-zpl3); reset on any successful read. */
  let opObserveTransientFailures = 0;
  const OP_OBSERVE_TRANSIENT_BUDGET = 3;
  /** Live restore terminal-poll handles (naslo-gwsk); null while no
   * restore is in flight. Destroyed on the terminal/refusal stop paths
   * and before re-arming. One honest residual: a view DROPPED mid-flight
   * stops the chain via continueWhen's root.isConnected but cannot
   * destroy its handles (this view has no teardown hook) — the idle
   * visibilitychange listener is reclaimed at the next restore's
   * stopRestorePoll() or at page unload, and never fetches. */
  let restorePoll: PanelPollHandles | null = null;
  let seq = 0;
  // External backup discovery (naslo-6yco): the scan answer + which
  // honest state the section is in. discoveryUnwired keeps the typed
  // 409's own words for the honest-absence rendering.
  let discovery: ExternalDiscoveriesScanView | null = null;
  let discoveryState: "idle" | "scanning" | "done" | "unwired" = "idle";
  let discoveryUnwired: { code: string; reason: string } | null = null;
  let discoveryError: Refusal | null = null;
  let importing = false;
  let importedTask: { uid: string; name: string; schedule: string; retention: string } | null = null;
  let importError: Refusal | null = null;
  let discoverySeq = 0;

  function render(): void {
    root.replaceChildren();
    renderOverview();
    renderSyncAdmin();
    renderFolderQuery();
    renderDiscovery();
    renderSources();
    renderPicker();
    renderVersions();
    renderRestoreError();
    renderOperation();
    root.append(tasksHost);
    renderTasks();
  }

  /* --- sync admin block (naslo-8u8d, §8.2 + §G11) ------------------------- */
  /* The §8.2 verb family (jobs, conflicts, deletion authorization,
   * rebaseline, endpoint registry) is Data Protection management
   * (qna/01 §G11/G20): the block mounts ONCE into a persistent host node
   * the sync view owns exclusively (the folderBlockHost precedent) —
   * unrelated re-renders of this tab re-attach the host with its state
   * intact instead of remounting the face. */
  const syncHost = el("div", { "data-testid": "protection-sync-host" });

  function renderSyncAdmin(): void {
    root.append(syncHost);
  }

  /* --- four-partition overview (§8.1 状态卡) ------------------------------ */
  function renderOverview(): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "protection-overview" });
    section.append(pageHeader("protection.overview.title"));
    if (overviewError !== null) {
      section.append(errorBox("protection-overview-error", overviewError));
      root.append(section);
      return;
    }
    if (overview === null) {
      section.append(skeleton("protection-overview-loading", { rows: 3 }));
      root.append(section);
      return;
    }
    section.append(
      overviewCard("snapshot", overview.snapshot),
      backupCard(overview.backup),
      backupStatusLine(),
      backupFailureBox(),
      syncCard(overview.sync),
      versionsCard(overview.versionHistory),
    );
    root.append(section);
  }

  /** One partition's status card: the availability badge + the absence
   * word verbatim (never translated into invented copy, never folded
   * into "all is well"). */
  function overviewCard(
    partition: "snapshot" | "backup" | "sync" | "versionHistory",
    status: ProtectionPartition,
  ): HTMLElement {
    const card = el("div", {
      class: "settings-field",
      "data-testid": `protection-overview-${partition}`,
    });
    const labelKey: CatalogKey = `protection.partition.${partition}`;
    card.append(
      el("span", { class: "settings-fieldlabel", "data-i18n": labelKey }, t(labelKey)),
      el(
        "span",
        { class: "settings-badge", "data-testid": `protection-overview-${partition}-state` },
        status.available ? t("protection.sources.available") : t("protection.sources.absent"),
      ),
    );
    if (!status.available && status.reason !== undefined) {
      card.append(
        el("span", { class: "settings-mono", "data-testid": `protection-overview-${partition}-reason` }, status.reason),
      );
    }
    return card;
  }

  /** backup card facts: the task list the aggregate carries (empty only
   * when the aggregate says so) + the newest capture across the set. */
  /** The manual-run observation line (progress copy is non-live; terminal
   * copy carries the row's own state and the server's verbatim
   * errorMessage). */
  function backupStatusLine(): HTMLElement {
    const line = el("p", {
      class: "settings-scope",
      "data-testid": "protection-backup-run-status",
      "data-word": backupStatus?.final === true ? "final" : "progress",
    });
    if (backupStatus === null) {
      line.hidden = true;
      return line;
    }
    line.textContent = `${t("backup.control.run")}: ${backupStatus.line}`;
    return line;
  }

  function backupFailureBox(): HTMLElement {
    const box = el("div", { "data-testid": "protection-backup-run-error", role: "alert", hidden: "true" });
    if (backupFailure !== null) {
      box.append(errorBox("protection-backup-run-error", backupFailure));
      box.hidden = false;
    }
    return box;
  }

  function backupCard(backup: ProtectionOverviewView["backup"]): HTMLElement {
    const card = overviewCard("backup", backup.status);
    if (backup.lastActivity !== undefined) {
      card.append(
        el("span", { class: "settings-scope", "data-testid": "protection-overview-backup-last" },
          `${t("protection.overview.lastActivity")}: ${backup.lastActivity}`),
      );
    }
    for (const task of backup.tasks) {
      const row = el("div", { class: "settings-scope", "data-testid": "protection-overview-backup-task" });
      row.append(el("span", { class: "settings-mono" }, task.name));
      if (task.lastActivity !== undefined) {
        row.append(el("span", { class: "settings-mono" }, task.lastActivity));
      }
      // naslo-y6b1: manual Run Now (admin role gate server-side; the
      // verb is always present, a typed 403 renders verbatim below).
      const runNow = el(
        "button",
        {
          type: "button",
          class: "settings-action",
          "data-testid": "protection-backup-run",
          "data-uid": task.uid,
        },
        backupRunning === task.uid ? t("backup.control.running") : t("backup.control.run"),
      ) as HTMLButtonElement;
      runNow.disabled = backupRunning !== null;
      runNow.addEventListener("click", () => void runBackupNow(task));
      row.append(runNow);
      appendOrphanSegment(row, task.uid);
      card.append(row);
    }
    return card;
  }

  /** One task's orphan segment (naslo-y7nqz): the OPEN-count badge over
   * per-row discovery time / disposal state. Rows render ONLY when the
   * face answered with rows — an empty segment is honest absence (no
   * invented "no orphans" claim); a typed refusal renders verbatim (never
   * silence). The state word and the settled note are wire facts, verbatim
   * (the OPEN/RECLAIMED/PROVEN_ABSENT vocabulary is never translated into
   * invented copy). The reclaim verb is server-side admin + confirm — not
   * re-offered here. */
  function appendOrphanSegment(row: HTMLElement, taskUid: string): void {
    const refusal = orphanRefusals[taskUid];
    if (refusal !== undefined) {
      row.append(errorBox("protection-backup-orphans-error", refusal));
      return;
    }
    const view = orphanViews[taskUid];
    if (view === undefined || view.orphans.length === 0) return;
    const seg = el("div", { class: "settings-scope", "data-testid": "protection-backup-orphans" });
    seg.append(el("span", { class: "settings-fieldlabel" }, t("backup.orphans.title")));
    if (view.openCount > 0) {
      seg.append(
        el("span", { class: "settings-badge", "data-testid": "protection-backup-orphans-open" },
          t("backup.orphans.openBadge").replace("{count}", String(view.openCount))),
      );
    }
    for (const orphan of view.orphans) {
      const bits = [orphan.discoveredAt, orphan.state];
      if (orphan.note !== undefined && orphan.note !== "") bits.push(orphan.note);
      seg.append(
        el("span", { class: "settings-mono", "data-testid": "protection-backup-orphan-row" }, bits.join(" · ")),
      );
    }
    row.append(seg);
  }

  /** sync card facts: the covering/listed jobs with in-flight state and
   * open conflicts (facts the aggregate carries, rendered verbatim) plus
   * the one in-product entry jump into the sync admin block below (the
   * §8.2 verb family — qna/01 §G11). */
  function syncCard(sync: ProtectionOverviewView["sync"]): HTMLElement {
    const card = overviewCard("sync", sync.status);
    for (const job of sync.jobs) {
      const row = el("div", { class: "settings-scope", "data-testid": "protection-overview-sync-job" });
      const bits = [job.uid, job.direction];
      if (job.activeRunState !== undefined) bits.push(job.activeRunState);
      if (job.openConflicts > 0) bits.push(`${job.openConflicts}`);
      row.append(el("span", { class: "settings-mono" }, bits.join(" · ")));
      card.append(row);
    }
    const jump = el(
      "button",
      {
        type: "button",
        class: "settings-action",
        "data-testid": "protection-overview-sync-manage",
        "data-i18n": "sync.manageEntry",
      },
      t("sync.manageEntry"),
    );
    jump.addEventListener("click", () => {
      const host = root.querySelector<HTMLElement>('[data-testid="protection-sync-host"]');
      host?.scrollIntoView({ block: "start" });
    });
    card.append(jump);
    return card;
  }

  /** version history card + the one in-product entry jump: the object
   * picker below is the file-history face (§8.1 四分区入口). */
  function versionsCard(versionsOv: ProtectionOverviewView["versionHistory"]): HTMLElement {
    const card = overviewCard("versionHistory", versionsOv.status);
    const jump = el(
      "button",
      {
        type: "button",
        class: "settings-action",
        "data-testid": "protection-overview-open-history",
        "data-i18n": "protection.overview.openHistory",
      },
      t("protection.overview.openHistory"),
    );
    jump.addEventListener("click", () => {
      const picker = root.querySelector<HTMLElement>('[data-testid="protection-pick-rel"]');
      picker?.scrollIntoView({ block: "center" });
      picker?.focus();
    });
    card.append(jump);
    return card;
  }

  /* --- sources banner (来源诚实呈现) ------------------------------------- */
  function renderSources(): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "protection-sources" });
    section.append(pageHeader("protection.sources.title"));
    if (sourcesError !== null) {
      section.append(errorBox("protection-sources-error", sourcesError));
      root.append(section);
      return;
    }
    if (sources.length === 0) {
      section.append(skeleton("protection-sources-loading", { rows: 2 }));
    }
    for (const s of sources) {
      const labelKey: CatalogKey =
        s.source === "snapshot" ? "protection.sources.snapshot" : "protection.sources.backup";
      const row = el("div", { class: "settings-field", "data-testid": `protection-source-${s.source}` });
      row.append(
        el("span", { class: "settings-fieldlabel", "data-i18n": labelKey }, t(labelKey)),
        el(
          "span",
          { class: "settings-badge", "data-testid": `protection-source-${s.source}-state` },
          s.available ? t("protection.sources.available") : t("protection.sources.absent"),
        ),
      );
      if (!s.available && s.reason !== undefined) {
        // 缺席词逐字(SNAPSHOT_ENGINE_NOT_WIRED 等 wire 词是产品事实)。
        row.append(
          el("span", { class: "settings-mono", "data-testid": `protection-source-${s.source}-reason` }, s.reason),
        );
      }
      section.append(row);
    }
    root.append(section);
  }

  /* --- object picker (选对象) -------------------------------------------- */
  function renderPicker(): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "protection-pick" });
    section.append(el("h3", { "data-i18n": "protection.pick.title" }, t("protection.pick.title")));
    const form = el("div", { class: "settings-form" });
    form.append(el("span", { class: "settings-fieldlabel", "data-i18n": "protection.pick.rootLabel" }, t("protection.pick.rootLabel")));
    const rootSelect = el("select", {
      class: "settings-input",
      "data-testid": "protection-pick-root",
      "aria-label": t("protection.pick.rootLabel"),
    }) as HTMLSelectElement;
    const emptyOption = document.createElement("option");
    emptyOption.value = "";
    emptyOption.textContent = rootsLoading ? t("protection.pick.loading") : "";
    rootSelect.append(emptyOption);
    for (const fileRoot of fileRoots) {
      const option = document.createElement("option");
      option.value = fileRoot.id;
      option.textContent = fileRoot.name;
      rootSelect.append(option);
    }
    rootSelect.value = selectedRootId;
    rootSelect.disabled = rootsLoading || busy;
    rootSelect.addEventListener("change", () => {
      selectedRootId = rootSelect.value;
      versions = null;
      objectError = null;
      render();
    });
    form.append(rootSelect);
    const relInput = el("input", {
      class: "settings-input",
      "data-testid": "protection-pick-rel",
      placeholder: t("protection.pick.relPlaceholder"),
    }) as HTMLInputElement;
    relInput.value = rel;
    relInput.addEventListener("input", () => {
      rel = relInput.value;
    });
    form.append(
      el("span", { class: "settings-fieldlabel", "data-i18n": "protection.pick.relLabel" }, t("protection.pick.relLabel")),
      relInput,
    );
    const load = el(
      "button",
      { type: "button", class: "settings-action", "data-testid": "protection-pick-load", "data-i18n": "protection.pick.load" },
      t("protection.pick.load"),
    ) as HTMLButtonElement;
    load.disabled = busy || rootsLoading || selectedRootId === "";
    load.addEventListener("click", () => void loadVersions());
    form.append(load);
    if (loadingVersions) {
      form.append(
        el("span", { class: "settings-empty", "data-testid": "protection-versions-loading" }, t("protection.pick.loading")),
      );
    }
    section.append(form);
    if (rootsError !== null) section.append(errorBox("protection-roots-error", rootsError));
    if (objectError !== null) section.append(errorBox("protection-versions-error", objectError));
    root.append(section);
  }

  /* --- versions list (版本列表带来源标注) --------------------------------- */
  function renderVersions(): void {
    if (versions === null) return;
    const section = el("div", { class: "settings-subsection", "data-testid": "protection-versions" });
    section.append(el("h3", { "data-i18n": "protection.versions.title" }, t("protection.versions.title")));
    if (versions.length === 0) {
      section.append(
        el("p", { class: "settings-empty", "data-testid": "protection-versions-empty" }, t("protection.versions.empty")),
      );
      root.append(section);
      return;
    }
    const table = el("table", { class: "settings-table", "data-testid": "protection-versions-list" });
    const thead = el("thead");
    const headRow = el("tr");
    for (const key of [
      "protection.versions.col.source",
      "protection.versions.col.time",
      "protection.versions.col.type",
      "protection.versions.col.size",
      "protection.versions.col.access",
    ] as CatalogKey[]) {
      headRow.append(el("th", { "data-i18n": key }, t(key)));
    }
    thead.append(headRow);
    table.append(thead);
    const tbody = el("tbody");
    for (const v of versions) {
      tbody.append(versionRow(v));
    }
    table.append(tbody);
    section.append(table);
    if (truncated) {
      section.append(
        el("p", { class: "settings-scope", "data-testid": "protection-versions-truncated" }, t("protection.versions.truncated")),
      );
    }
    if (notes.length > 0) renderNotes(section);
    root.append(section);
  }

  function versionRow(v: ObjectVersion): HTMLElement {
    const row = el("tr", { class: "settings-row", "data-testid": "protection-version-row", "data-source": v.source });
    row.append(
      el("td", { class: "settings-mono", "data-testid": "protection-version-name" }, v.name),
      el("td", { class: "settings-mono", "data-testid": "protection-version-time" }, v.time ?? ""),
      el("td", { "data-testid": "protection-version-itemtype" }, v.itemType),
      el("td", { "data-testid": "protection-version-size" }, formatSize(v.size)),
      el("td", { class: "settings-mono", "data-testid": "protection-version-access" }, v.accessibility),
    );
    const actions = el("td", {});
    const original = el(
      "button",
      {
        type: "button",
        class: "settings-action",
        "data-testid": "protection-restore-original",
        "data-i18n": "protection.restore.original",
      },
      t("protection.restore.original"),
    );
    original.addEventListener("click", () => void runRestore({ mode: "original" }, v));
    actions.append(original);
    const explicit = el(
      "button",
      {
        type: "button",
        class: "settings-action",
        "data-testid": "protection-restore-explicit",
        "data-i18n": "protection.restore.explicit",
      },
      t("protection.restore.explicit"),
    );
    explicit.addEventListener("click", () => {
      void promptDialog({
        titleKey: "protection.restore.explicit",
        labelKey: "protection.restore.targetLabel",
      }).then((input) => {
        if (input !== null && input.trim() !== "") {
          void runRestore({ mode: "explicit", targetRel: input.trim() }, v);
        }
      });
    });
    actions.append(explicit);
    row.append(actions);
    return row;
  }

  /** Disclosed non-entries (notes): a ledger point that could not prove
   * the object's membership — a fact, rendered verbatim, never silence. */
  function renderNotes(section: HTMLElement): void {
    const box = el("div", { "data-testid": "protection-notes" });
    box.append(el("h4", { "data-i18n": "protection.notes.title" }, t("protection.notes.title")));
    const list = el("ul", { class: "settings-scanerrs" });
    for (const n of notes) {
      const li = el("li", { class: "settings-mono", "data-testid": "protection-note" });
      li.append(`${n.ref} ${n.reason}`);
      list.append(li);
    }
    box.append(list);
    section.append(box);
  }

  function renderRestoreError(): void {
    if (restoreError !== null) root.append(errorBox("protection-restore-error", restoreError));
    if (opError !== null) root.append(errorBox("protection-op-error", opError));
  }

  function renderOperation(): void {
    if (op === null) return;
    const panel = el("div", { class: "settings-subsection", "data-testid": "protection-operation" });
    panel.append(
      el("span", { class: "settings-mono", "data-testid": "protection-operation-state" }, op.state),
      el("span", { class: "settings-sep" }, " "),
      el("span", { class: "settings-mono", "data-testid": "protection-operation-uid" }, op.uid),
    );
    if (op.state === "running" || op.state === "queued") {
      panel.append(el("span", { class: "settings-empty" }, t("protection.restore.running")));
    }
    if (op.state === "interrupted") {
      // 独立状态呈现(naslo-y5fm):不进 errorBox,出路指向任务中心的
      // 显式入口。
      panel.append(el("span", { class: "settings-empty", "data-testid": "protection-operation-interrupted" },
        t("protection.restore.interrupted")));
    }
    root.append(panel);
  }

  /* --- Shared Folder protection status (folder 问法) ---------------------- */
  /* The block itself is renderFolderProtectionBlock (module level, the
   * embeddable component for a Shared Folder detail page); this form is
   * the protection entry's own way to ask the folder question with the
   * same aggregate face — no other backend facts are involved. */
  let folderSpaceUid = "";
  let folderPath = "";
  // naslo-8rwsk uid internalization: the folder question's space is
  // PICKED by name (listSpaces dropdown; the uid stays the option's
  // internal value). null = still loading; a refusal degrades to an
  // honest note (the question needs a space — never a hand-typed uid).
  let folderSpaceOptions: StorageSpace[] | null = null;
  let folderSpaceError: Refusal | null = null;
  let folderSpacesLoading = false;
  const folderBlockHost = el("div", { "data-testid": "protection-folder-host" });

  function renderFolderQuery(): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "protection-folder" });
    section.append(el("h3", { "data-i18n": "protection.folder.title" }, t("protection.folder.title")));
    const form = el("div", { class: "settings-form" });
    const spaceSelect = el("select", {
      "data-testid": "protection-folder-space",
    }) as HTMLSelectElement;
    spaceSelect.setAttribute("aria-label", t("protection.folder.spaceLabel"));
    spaceSelect.append(el("option", { value: "" }, t("protection.folder.space.pick")));
    if (folderSpaceOptions !== null) {
      for (const sp of folderSpaceOptions) {
        spaceSelect.append(el("option", { value: sp.uid },
          `${sp.name} (${storageManagementLabel(sp.management)})`));
      }
    }
    spaceSelect.value = folderSpaceUid;
    if (spaceSelect.value !== folderSpaceUid) spaceSelect.value = ""; // stale uid → honest empty pick
    spaceSelect.addEventListener("change", () => {
      folderSpaceUid = spaceSelect.value;
    });
    const pathInput = el("input", {
      class: "settings-input",
      "data-testid": "protection-folder-path",
      placeholder: t("protection.folder.pathPlaceholder"),
      autocomplete: "off",
    }) as HTMLInputElement;
    pathInput.value = folderPath;
    pathInput.addEventListener("input", () => {
      folderPath = pathInput.value;
    });
    const load = el(
      "button",
      {
        type: "button",
        class: "settings-action",
        "data-testid": "protection-folder-load",
        "data-i18n": "protection.folder.load",
      },
      t("protection.folder.load"),
    ) as HTMLButtonElement;
    load.addEventListener("click", () => {
      if (folderSpaceUid.trim() === "" || folderPath.trim() === "") return; // 单边不问
      renderFolderProtectionBlock(folderBlockHost, {
        spaceUid: folderSpaceUid.trim(),
        path: folderPath.trim(),
      });
    });
    form.append(
      el("span", { class: "settings-fieldlabel", "data-i18n": "protection.folder.spaceLabel" }, t("protection.folder.spaceLabel")),
      spaceSelect,
      el("span", { class: "settings-fieldlabel", "data-i18n": "protection.folder.pathLabel" }, t("protection.folder.pathLabel")),
      pathInput,
      load,
    );
    if (folderSpaceError !== null) form.append(errorBox("protection-folder-spaces-error", folderSpaceError));
    section.append(form, folderBlockHost);
    root.append(section);
    if (folderSpaceOptions === null && folderSpaceError === null && !folderSpacesLoading) {
      folderSpacesLoading = true;
      void listSpaces().then((res) => {
        folderSpaceOptions = res.spaces;
        folderSpacesLoading = false;
        render();
      }).catch((e: unknown) => {
        folderSpaceError = refuseOf(e);
        folderSpacesLoading = false;
        render();
      });
    }
  }

  /* --- external backup discovery section (naslo-6yco) --------------------- */
  function renderDiscovery(): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "protection-discovery" });
    section.append(el("h3", { "data-i18n": "protection.discovery.title" }, t("protection.discovery.title")));
    // 发现行不是登记行: the standing note carries the honest semantics;
    // no element in this section ever claims a verified-repository fact.
    section.append(
      el("p", { class: "settings-scope", "data-testid": "protection-discovery-note" }, t("protection.discovery.note")),
    );
    const scan = el(
      "button",
      {
        type: "button",
        class: "settings-action",
        "data-testid": "protection-discovery-scan",
        "data-i18n": "protection.discovery.scan",
      },
      t("protection.discovery.scan"),
    ) as HTMLButtonElement;
    scan.disabled = discoveryState === "scanning";
    scan.addEventListener("click", () => void loadDiscoveries());
    section.append(scan);
    if (discoveryState === "idle" && discoveryError === null) {
      section.append(
        el("p", { class: "settings-empty", "data-testid": "protection-discovery-idle" }, t("protection.discovery.idle")),
      );
    }
    if (discoveryState === "scanning") {
      section.append(
        el("p", { class: "settings-empty", "data-testid": "protection-discovery-loading" }, t("protection.discovery.scanning")),
      );
    }
    // 纪律⑤: honest absence — the typed 409's own words on screen, not
    // an error box, not silence.
    if (discoveryState === "unwired" && discoveryUnwired !== null) {
      const box = el("div", { "data-testid": "protection-discovery-unwired" });
      box.append(
        el(
          "span",
          { class: "settings-badge", "data-testid": "protection-discovery-unwired-state" },
          t("protection.sources.absent"),
        ),
        el("span", { class: "settings-mono", "data-testid": "protection-discovery-unwired-code" }, discoveryUnwired.code),
        el("span", { class: "settings-mono", "data-testid": "protection-discovery-unwired-reason" }, discoveryUnwired.reason),
        el(
          "p",
          { class: "settings-scope", "data-testid": "protection-discovery-unwired-note" },
          t("protection.discovery.unwired"),
        ),
      );
      section.append(box);
    }
    if (discoveryError !== null) section.append(errorBox("protection-discovery-error", discoveryError));
    if (discoveryState === "done" && discovery !== null) {
      renderDiscoveryChannels(section);
      renderDiscoveryRows(section);
    }
    if (importError !== null) section.append(errorBox("protection-discovery-import-error", importError));
    if (importedTask !== null) renderDiscoveryImported(section);
    root.append(section);
  }

  /** 纪律④: one inventory row per channel, degraded ones included — the
   * reason word + counts are the whole honest answer, never hidden. */
  function renderDiscoveryChannels(section: HTMLElement): void {
    section.append(el("h4", { "data-i18n": "protection.discovery.channels" }, t("protection.discovery.channels")));
    for (const c of discovery?.channels ?? []) {
      const row = el("div", {
        class: "settings-field",
        "data-testid": "protection-discovery-channel",
        "data-channel": c.channel,
      });
      row.append(
        el("span", { class: "settings-mono", "data-testid": "protection-discovery-channel-name" }, c.channel),
        el(
          "span",
          { class: "settings-badge", "data-testid": "protection-discovery-channel-state" },
          c.available ? t("protection.sources.available") : t("protection.sources.absent"),
        ),
        el("span", { class: "settings-mono", "data-testid": "protection-discovery-channel-reason" }, c.reason),
      );
      const note = DISCOVERY_REASON_NOTES[c.reason];
      if (note !== undefined) {
        row.append(
          el("span", { class: "settings-scope", "data-testid": "protection-discovery-channel-reason-note" }, t(note)),
        );
      }
      if (c.detail !== undefined && c.detail !== "") {
        row.append(el("span", { class: "settings-scope", "data-testid": "protection-discovery-channel-detail" }, c.detail));
      }
      row.append(
        el(
          "span",
          { class: "settings-mono", "data-testid": "protection-discovery-channel-counts" },
          `lines=${c.linesSeen} rows=${c.rowsEmitted} unrecognized=${c.unrecognized}`,
        ),
      );
      section.append(row);
    }
  }

  /** 纪律①③: the discovered lines — verbatim text + facts, annotated
   * ONLY by importable + the verdict word; import button only on rows
   * the domain judged importable (纪律②). */
  function renderDiscoveryRows(section: HTMLElement): void {
    section.append(el("h4", { "data-i18n": "protection.discovery.rows" }, t("protection.discovery.rows")));
    const rows = discovery?.discoveries ?? [];
    if (rows.length === 0) {
      section.append(
        el(
          "p",
          { class: "settings-empty", "data-testid": "protection-discovery-rows-empty" },
          t("protection.discovery.rowsEmpty"),
        ),
      );
      return;
    }
    for (const row of rows) section.append(discoveryRow(row));
  }

  function discoveryRow(row: ExternalBackupDiscoveryRow): HTMLElement {
    const box = el("div", {
      class: "settings-field",
      "data-testid": "protection-discovery-row",
      "data-uid": row.uid,
      "data-importable": row.importable ? "true" : "false",
    });
    box.append(
      el("div", { class: "settings-mono settings-discovery-line", "data-testid": "protection-discovery-row-line" }, row.line),
      el("span", { class: "settings-mono", "data-testid": "protection-discovery-row-meta" }, discoveryMeta(row)),
    );
    if (row.sources !== undefined && row.sources.length > 0) {
      box.append(
        el(
          "span",
          { class: "settings-scope", "data-testid": "protection-discovery-row-sources" },
          `${t("protection.discovery.col.sources")}: ${row.sources.join(", ")}`,
        ),
      );
    }
    if (row.target !== undefined && row.target !== "") {
      box.append(
        el(
          "span",
          { class: "settings-scope", "data-testid": "protection-discovery-row-target" },
          `${t("protection.discovery.col.target")}: ${row.target}`,
        ),
      );
    }
    if (row.scheduleWord !== undefined && row.scheduleWord !== "") {
      // 宿主本地时间调度词原样(导入不换算——时区谎禁止)。
      box.append(
        el(
          "span",
          { class: "settings-mono", "data-testid": "protection-discovery-row-schedule" },
          `${t("protection.discovery.col.schedule")}: ${row.scheduleWord}`,
        ),
      );
    }
    box.append(el("span", { class: "settings-mono", "data-testid": "protection-discovery-row-verdict" }, row.importVerdict));
    const note = DISCOVERY_VERDICT_NOTES[row.importVerdict];
    if (note !== undefined) {
      box.append(
        el("span", { class: "settings-scope", "data-testid": "protection-discovery-row-verdict-note" }, t(note)),
      );
    }
    if (row.importable && row.importVerdict === DISCOVERY_IMPORTABLE) {
      const btn = el(
        "button",
        {
          type: "button",
          class: "settings-action",
          "data-testid": "protection-discovery-import",
          "data-uid": row.uid,
          "data-i18n": "protection.discovery.import",
        },
        t("protection.discovery.import"),
      ) as HTMLButtonElement;
      btn.disabled = importing;
      btn.addEventListener("click", () => void runImport(row.uid));
      box.append(btn);
    }
    return box;
  }

  /** The row's provenance line: channel · origin · state (+ engine +
   * subCommand when the wire carries them) — wire words verbatim. */
  function discoveryMeta(row: ExternalBackupDiscoveryRow): string {
    const bits = [row.channel, row.origin, row.state];
    if (row.engine !== undefined && row.engine !== "") bits.push(row.engine);
    if (row.subCommand !== undefined && row.subCommand !== "") bits.push(row.subCommand);
    return bits.join(" · ");
  }

  /** 纪律②: the import answer is the dpt.9 ruling made visible — the
   * task's own schedule/retention words verbatim ("{}"/"{}") next to the
   * manual-task note. */
  function renderDiscoveryImported(section: HTMLElement): void {
    const task = importedTask;
    if (task === null) return;
    const panel = el("div", { "data-testid": "protection-discovery-imported" });
    panel.append(
      el(
        "span",
        { class: "settings-mono", "data-testid": "protection-discovery-imported-task" },
        `${task.name} · ${task.uid}`,
      ),
      el(
        "span",
        { class: "settings-mono", "data-testid": "protection-discovery-imported-facts" },
        `schedule ${task.schedule} · retention ${task.retention}`,
      ),
      el(
        "p",
        { class: "settings-scope", "data-testid": "protection-discovery-imported-note" },
        t("protection.discovery.importedNote"),
      ),
    );
    section.append(panel);
  }

  /* --- data loops --------------------------------------------------------- */
  // overviewSeq 是总览循环的私有守卫:seq 被 sources/versions 两循环保守
  // 地共享(任一新的对象问法作废在途的旧应答),总览应答绝不该被它们作
  // 废——挂载时两个循环并发,共用一个计数器会把总览应答永久丢掉。
  let overviewSeq = 0;
  /* --- backup task manual run (naslo-y6b1) -------------------------------- */

  /** Run Now: 202 + the accepted Operation row; the observation line
   * follows the ROW's own state. A busy refusal (the run/GC occupancy
   * fence) is the typed OPERATION_IN_PROGRESS, verbatim; a non-admin
   * caller gets the typed 403, verbatim. */
  async function runBackupNow(task: { uid: string; name: string }): Promise<void> {
    if (backupRunning !== null) return;
    backupRunning = task.uid;
    backupFailure = null;
    render();
    try {
      const accepted: BackupOperationAccepted = await runBackupTask(task.uid, {
        idempotencyKey: newIdempotencyKey(),
      });
      backupStatus = { taskUid: task.uid, opUID: accepted.uid, line: t("backup.control.status.accepted"), final: false };
      backupRunning = null;
      render();
      void observeBackupRun(accepted.uid, task.uid);
    } catch (e) {
      backupRunning = null;
      backupFailure = refuseOf(e);
      render();
    }
  }

  /** Observes the accepted run Operation to its terminal row (the
   * operations client's bounded-backoff discipline). */
  async function observeBackupRun(opUID: string, taskUid: string): Promise<void> {
    backupPollAbort?.abort();
    const ac = new AbortController();
    backupPollAbort = ac;
    let failures = 0;
    try {
      for (;;) {
        if (ac.signal.aborted) return;
        // View-liveness guard (naslo-wpih, loadFileRoots pattern): once
        // the tab is switched away the shell drops this view's root — a
        // detached tree must end the 750ms observation loop, not keep
        // polling and rendering into it for the whole run.
        if (!root.isConnected) return;
        let row;
        try {
          row = await getOperation(opUID);
          failures = 0;
        } catch (e) {
          if (!transientOperationObserveFailure(e) || failures >= 3) {
            backupStatus = { taskUid, opUID, line: t("backup.control.status.observeLost"), final: true };
            render();
            return;
          }
          failures += 1;
          await new Promise((r) => setTimeout(r, [400, 800, 1600][failures - 1] ?? 1600));
          continue;
        }
        if (operationSettled(row)) {
          const line =
            row.state === "succeeded"
              ? t("backup.control.status.done")
              : row.state === "failed"
                ? t("backup.control.status.failed")
                : row.state === "cancelled"
                  ? t("backup.control.status.cancelled")
                  : t("backup.control.status.interrupted");
          backupStatus = {
            taskUid,
            opUID,
            line: row.errorMessage !== undefined && row.errorMessage !== "" ? `${line} — ${row.errorMessage}` : line,
            final: true,
          };
          render();
          return;
        }
        backupStatus = { taskUid, opUID, line: t("backup.control.status.progress").replace("{state}", taskStateLabel(row.state)), final: false };
        render();
        await new Promise((r) => setTimeout(r, 750));
      }
    } finally {
      if (backupPollAbort === ac) backupPollAbort = null;
    }
  }

  async function loadOverview(): Promise<void> {
    const mine = ++overviewSeq;
    try {
      const res = await protectionOverview();
      if (mine !== overviewSeq) return;
      overview = res;
      overviewError = null;
      // naslo-y7nqz: the overview answered which tasks exist — the orphan
      // segments read per visible task (stale answers dropped by seq).
      void loadOrphans();
    } catch (e) {
      if (mine !== overviewSeq) return;
      overviewError = refuseOf(e);
    } finally {
      if (mine === overviewSeq) render();
    }
  }

  /** One orphan read per visible task (naslo-y7nqz); sequential — the task
   * set is small and each answer is a cheap indexed read. A superseded
   * overview load (locale switch, re-entry) drops the stale answers
   * without rendering them. */
  async function loadOrphans(): Promise<void> {
    const mine = ++orphanLoadSeq;
    const tasks = overview?.backup.tasks ?? [];
    const views: Record<string, BackupOrphansView> = {};
    const refusals: Record<string, Refusal> = {};
    for (const task of tasks) {
      try {
        const res = await listBackupOrphans(task.uid);
        if (mine !== orphanLoadSeq) return;
        views[task.uid] = res;
      } catch (e) {
        if (mine !== orphanLoadSeq) return;
        refusals[task.uid] = refuseOf(e);
      }
    }
    orphanViews = views;
    orphanRefusals = refusals;
    if (!root.isConnected) return;
    render();
  }

  async function loadSources(): Promise<void> {
    const mine = ++seq;
    try {
      const res = await listVersionSources();
      if (mine !== seq) return;
      sources = res.sources;
      sourcesError = null;
    } catch (e) {
      if (mine !== seq) return;
      sourcesError = refuseOf(e);
    } finally {
      if (mine === seq) render();
    }
  }

  async function loadFileRoots(): Promise<void> {
    try {
      const res = await listFileRoots();
      if (!root.isConnected) return;
      fileRoots = res.roots;
      if (!fileRoots.some((r) => r.id === selectedRootId)) selectedRootId = fileRoots[0]?.id ?? "";
      rootsError = null;
    } catch (e) {
      if (!root.isConnected) return;
      rootsError = refuseOf(e);
    } finally {
      rootsLoading = false;
      if (root.isConnected) render();
    }
  }

  async function loadVersions(): Promise<void> {
    const mine = ++seq;
    loadingVersions = true;
    versions = null;
    notes = [];
    truncated = false;
    objectError = null;
    render();
    try {
      const res = await listObjectVersions(selectedRootId, rel);
      if (mine !== seq) return;
      versions = res.versions;
      notes = res.notes;
      truncated = res.truncated;
    } catch (e) {
      if (mine !== seq) return;
      objectError = refuseOf(e);
    } finally {
      if (mine === seq) {
        loadingVersions = false;
        render();
      }
    }
  }

  /** The discovery scan loop: the pure-read re-derivation over every
   * wired channel. A typed 409 (EXTERNAL_UNSUPPORTED + reason
   * EXTERNAL_DISCOVERY_NOT_WIRED) is the honest absence answer, not an
   * error; every other refusal lands in its own verbatim box. Auto-runs
   * once on mount (the absence must be visible without hunting for a
   * hidden button); the scan button re-runs it. Private seq guard — an
   * in-flight scan never lands on a dropped view. */
  async function loadDiscoveries(): Promise<void> {
    const mine = ++discoverySeq;
    discoveryState = "scanning";
    discoveryError = null;
    render();
    try {
      const res = await externalDiscoveriesScan();
      if (mine !== discoverySeq) return;
      discovery = res;
      discoveryState = "done";
      discoveryUnwired = null;
    } catch (e) {
      if (mine !== discoverySeq) return;
      discovery = null;
      importedTask = null;
      if (isDiscoveryApiError(e) && discoveryNotWired(e)) {
        discoveryState = "unwired";
        discoveryUnwired = { code: e.wire.code, reason: e.wire.details?.["reason"] ?? "" };
      } else {
        discoveryState = "idle";
        discoveryError = discoveryRefusal(e);
      }
    } finally {
      if (mine === discoverySeq) render();
    }
  }

  /** Import one IMPORTABLE row: {name} is the only client-carried field
   * (the server re-derives the row live). The 201 body is the
   * observation — the panel renders its own schedule/retention words. A
   * refusal (verdict word on a drifted row, 404 on a stale UID) renders
   * verbatim; no blind retry. */
  async function runImport(uid: string): Promise<void> {
    if (importing) return;
    const input = await promptDialog({
      titleKey: "protection.discovery.title",
      labelKey: "protection.discovery.namePrompt",
    });
    if (input === null || input.trim() === "") return;
    importing = true;
    importedTask = null;
    importError = null;
    render();
    try {
      const task = await externalDiscoveryImport(uid, input.trim());
      importedTask = { uid: task.uid, name: task.name, schedule: task.schedule, retention: task.retention };
    } catch (e) {
      importError = discoveryRefusal(e);
    } finally {
      importing = false;
      render();
    }
  }

  async function runRestore(target: RestoreTarget, v: ObjectVersion): Promise<void> {
    if (busy) return;
    busy = true;
    restoreError = null;
    opError = null;
    op = null;
    opObserveTransientFailures = 0;
    render();
    const plan: ObjectRestorePlan = {
      source: v.source,
      rootId: selectedRootId,
      rel,
      targetMode: target.mode,
      ...(target.mode === "original" ? {} : { targetRootId: selectedRootId, targetRel: target.targetRel }),
      ...(v.source === "backup" ? { pointUid: v.name } : { snapshotName: v.name }),
    };
    try {
      // 恢复前展示(§8.1):预览与冻结决策同一次受理推导,所见即所冻。
      const preview: ObjectRestorePreviewView = await previewObjectRestore(plan);
      const message =
        target.mode === "original"
          ? t("protection.restore.confirmOriginal")
          : t("protection.restore.confirmExplicit");
      let text = `${message}\n${previewScopeLine(preview)}`;
      if (preview.snapshot?.overwrite) text += `\n${t("protection.restore.overwriteNote")}`;
      const ok = await confirmDialog({
        tier: "normal",
        titleKey: "protection.restore.previewTitle",
        message: text,
      });
      if (!ok) {
        busy = false;
        render();
        return;
      }
      const submit = await submitObjectRestore(plan);
      op = submit.operation;
      render();
      await pollOperation(submit.operation.uid);
    } catch (e) {
      restoreError = refuseOf(e);
      busy = false;
      render();
    }
  }

  /** The preview's one-line scope (§8.1 来源/目标/覆盖范围 — product data
   * verbatim, the confirm gate shows what is about to happen). */
  function previewScopeLine(preview: ObjectRestorePreviewView): string {
    if (preview.backup !== undefined) {
      const b = preview.backup;
      return `${b.taskName}: ${b.source} → ${b.target} (${b.coverage.length}) [${b.include?.join(", ") ?? ""}]`;
    }
    const s = preview.snapshot;
    if (s !== undefined) {
      return `${s.snapshotName} → ${s.target} (${s.coverage.length})`;
    }
    return "";
  }

  // 写后必观察: poll the operation row until a terminal state lands. The
  // 202 is an admission — the observation is the operation read-back. The
  // FIRST read lands immediately (the read-back is not deferred a full
  // cadence); the CONTINUATION is the shared ui/panelPoll.ts loop
  // (naslo-gwsk): visible ticks at RESTORE_POLL_MS, hidden ticks SKIP
  // their fetch and reschedule at the backed-off delay, the
  // visibilitychange leg refreshes immediately on return. Every stop path
  // (terminal observation, observation refusal, dropped view) ends the
  // chain; a later restore re-arms a fresh loop.
  function stopRestorePoll(): void {
    restorePoll?.destroy();
    restorePoll = null;
  }

  /** One observation: read the operation row back, render it, and report
   * whether the poll must CONTINUE (false = terminal observed or the
   * observation was deterministically refused — never a silent success
   * claim, never a blind retry). Transient observation failures (network,
   * 5xx/SERVER_BUSY, OPERATION_UNCERTAIN) retry on the poll's own cadence
   * under a count budget (naslo-zpl3, filesApp archive observer's
   * discipline): a minutes-long restore must not be rendered as failed
   * because one read hiccuped. */
  async function observeOperation(uid: string): Promise<boolean> {
    try {
      const row = await getOperation(uid);
      opObserveTransientFailures = 0;
      op = row;
      if (operationSettled(row)) {
        busy = false;
        if (row.state === "succeeded") {
          notify(t("protection.restore.done"));
        } else if (row.state === "interrupted") {
          // interrupted 是结果不明的独立状态(naslo-y5fm):绝不折叠为
          // OPERATION_FAILED。轮询停止(出路是显式的——任务中心的
          // 重观察/放弃入口,naslo-yrqc),呈现保持原样 state + hint。
          opError = null;
        } else {
          opError = { code: "OPERATION_FAILED", message: row.errorMessage !== undefined && row.errorMessage !== "" ? row.errorMessage : row.state };
        }
        render();
        return false;
      }
      render();
      return true;
    } catch (e) {
      if (transientOperationObserveFailure(e) && opObserveTransientFailures < OP_OBSERVE_TRANSIENT_BUDGET) {
        opObserveTransientFailures += 1;
        render(); // busy stays; the row's last known state stays on screen
        return true;
      }
      opError = refuseOf(e);
      busy = false;
      render();
      return false;
    }
  }

  async function pollOperation(uid: string): Promise<void> {
    stopRestorePoll();
    if (!(await observeOperation(uid))) return;
    const poll = mountPanelPoll(
      () => true,
      {
        openMs: RESTORE_POLL_MS,
        closedMs: RESTORE_POLL_MS,
        hiddenBackoffFactor: RESTORE_POLL_HIDDEN_BACKOFF_FACTOR,
        // The subject ENDS: a settled row, a refused observation, or a
        // dropped view stops the chain, same predicate shape as the
        // mediaApp admin scan poll. The refusal leg must live IN the
        // predicate (naslo-l0co): panelPoll's reschedule tail re-arms
        // after the tick body's stopRestorePoll() whenever continueWhen
        // still holds, and a refused observation never updates `op` —
        // without this term the loop kept polling on the cadence after
        // the typed refusal, against its own no-blind-retry contract
        // (deterministically exposed by the fake-timer budget test:
        // 10 cadences past the refusal fired 10 more reads).
        continueWhen: () => root.isConnected && op !== null && opError === null && !operationSettled(op),
        tick: async () => {
          if (!(await observeOperation(uid))) stopRestorePoll();
        },
      },
    );
    restorePoll = poll;
    poll.scheduleTick();
  }

  /* --- in-app filtered task view (naslo-7m82 ②) --------------------------- */
  /* The protection tab renders the protection.* rows of the shared
   * operations mirror (store/taskStore, kept fresh by the shell task
   * center's own polling — this view starts NO fetch loop of its own).
   * Cancel and load-more stay in the global center; the button jumps
   * there (openTaskCenter). The subscription removes itself on the first
   * store event after the panel detaches. */
  const tasksHost = el("div", { "data-testid": "protection-tasks-host" });

  function renderTasks(): void {
    const section = el("div", { class: "settings-subsection", "data-testid": "protection-tasks" });
    section.append(el("h3", { "data-i18n": "protection.tasks.title" }, t("protection.tasks.title")));
    const jump = el("button", {
      type: "button",
      class: "settings-action",
      "data-testid": "protection-tasks-open-center",
      "data-i18n": "protection.tasks.openCenter",
    }, t("protection.tasks.openCenter"));
    jump.addEventListener("click", () => openTaskCenter());
    section.append(jump);
    const rows = taskStore.getState().operations.filter((o) => o.kind.startsWith("protection."));
    if (rows.length === 0) {
      section.append(el("p", { class: "settings-empty", "data-testid": "protection-tasks-empty" },
        t("protection.tasks.empty")));
    } else {
      for (const o of rows) {
        const row = el("div", { class: "settings-field", "data-testid": "protection-task-row", "data-state": o.state });
        row.append(
          el("span", { class: "settings-mono", "data-testid": "protection-task-kind" }, o.kind),
          el("span", { class: "settings-mono", "data-testid": "protection-task-target" }, o.target),
          el("span", { class: "settings-badge", "data-testid": "protection-task-state" }, taskStateLabel(o.state)),
        );
        if (o.progressTotal > 0) {
          row.append(el("span", { class: "settings-mono", "data-testid": "protection-task-progress" },
            `${String(o.progressDone)}/${String(o.progressTotal)}`));
        }
        if (o.errorMessage !== undefined) {
          // The domain's verbatim text — never rewritten.
          row.append(el("span", { class: "settings-scope", "data-testid": "protection-task-error" }, o.errorMessage));
        }
        section.append(row);
      }
    }
    tasksHost.replaceChildren(section);
  }

  const unsubTasks = taskStore.subscribe(() => {
    if (!root.isConnected) {
      unsubTasks();
      return;
    }
    renderTasks();
  });

  render();
  void loadOverview();
  void loadSources();
  void loadFileRoots();
  void loadDiscoveries();
  // The sync admin block mounts ONCE into its persistent host (see
  // renderSyncAdmin above): the §8.2 verb family over /api/v1/sync/*.
  renderSyncAdminView(syncHost);
}

/* --- Shared Folder protection block (embeddable) -------------------------- */
/**
 * Renders one Shared Folder's protection status into `into` (the caller
 * owns the node): the folder-scoped four-partition aggregate
 * (GET /api/v1/protection/overview?spaceUid&path) — the same face the
 * overview section uses, filtered server-side to the folder. Intended
 * embed point is a Shared Folder detail page (53j.4 storage/sharing
 * management); the block invents no backend fact: partition absence
 * words render verbatim, associated backup tasks and covering sync jobs
 * render exactly as the aggregate carries them.
 */
export function renderFolderProtectionBlock(
  into: HTMLElement,
  folder: FolderAddress,
): void {
  const section = el("div", {
    class: "settings-subsection",
    "data-testid": "sharing-folder-protection",
  });
  section.append(
    el("p", { class: "settings-empty", "data-testid": "sharing-folder-protection-loading" },
      t("settings.common.loading")),
  );
  into.replaceChildren(section);
  void (async () => {
    let view: ProtectionOverviewView;
    try {
      view = await protectionOverview(folder);
    } catch (e) {
      section.replaceChildren(errorBox("sharing-folder-protection-error", refuseOf(e)));
      return;
    }
    const body: HTMLElement[] = [];
    body.push(
      folderPartitionRow("snapshot", view.snapshot),
      folderPartitionRow("backup", view.backup.status),
      folderPartitionRow("sync", view.sync.status),
      folderPartitionRow("versionHistory", view.versionHistory.status),
    );
    // The folder answer's associated facts: backup tasks + sync jobs the
    // aggregate carries (empty sets render their partition absence word
    // above — nothing is hidden twice).
    for (const task of view.backup.tasks) {
      const row = el("div", { class: "settings-scope", "data-testid": "sharing-folder-protection-task" });
      const bits = [task.name];
      if (task.lastActivity !== undefined) bits.push(task.lastActivity);
      row.append(el("span", { class: "settings-mono" }, bits.join(" · ")));
      body.push(row);
    }
    for (const job of view.sync.jobs) {
      const row = el("div", { class: "settings-scope", "data-testid": "sharing-folder-protection-job" });
      const bits = [job.uid, job.direction];
      if (job.activeRunState !== undefined) bits.push(job.activeRunState);
      if (job.openConflicts > 0) bits.push(`${job.openConflicts}`);
      row.append(el("span", { class: "settings-mono" }, bits.join(" · ")));
      body.push(row);
    }
    section.replaceChildren(...body);
  })();
}

/** One folder block partition row: badge + absence word verbatim. */
function folderPartitionRow(
  partition: "snapshot" | "backup" | "sync" | "versionHistory",
  status: ProtectionPartition,
): HTMLElement {
  const row = el("div", {
    class: "settings-field",
    "data-testid": `sharing-folder-protection-${partition}`,
  });
  const labelKey: CatalogKey = `protection.partition.${partition}`;
  row.append(
    el("span", { class: "settings-fieldlabel", "data-i18n": labelKey }, t(labelKey)),
    el(
      "span",
      { class: "settings-badge", "data-testid": `sharing-folder-protection-${partition}-state` },
      status.available ? t("protection.sources.available") : t("protection.sources.absent"),
    ),
  );
  if (!status.available && status.reason !== undefined) {
    row.append(
      el("span", { class: "settings-mono", "data-testid": `sharing-folder-protection-${partition}-reason` }, status.reason),
    );
  }
  return row;
}
