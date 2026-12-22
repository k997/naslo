/*
 * Files App (issue naslo-53j.3, C 流): directory browsing over the files
 * read plane (api/files.ts), upload/download as transfers
 * (transferRunner), SSE-driven relisting (api/sse.ts), virtualized entry
 * list (virtualList.ts).
 *
 * Window contract (naslo-oivm.2): resourceKey is "rootId:displayPath" and
 * rootId is a STORAGE space UID (spc-*, the /api/v1/files/roots
 * vocabulary). A key WITHOUT a colon parses as that root id at "/" and the
 * files read plane refuses unknown ones with a typed error, rendered
 * verbatim (naslo-3gf removed the search-label compat reading —
 * registerResource callers must hand out rooted keys). An EMPTY key has NO
 * root: the window lists the roots endpoint first and enters the FIRST
 * covered storage; an empty answer renders the honest no-storage empty
 * state (the old DEFAULT_ROOT_ID="main" default is retired — the read
 * plane has no default root). While that enumeration is in flight the
 * skeleton holds the window — the empty state may not flash before the
 * directory state is known (naslo-87xa).
 *
 * Path formats: the UI speaks display paths (absolute, "/" = root); wire
 * paths are root-relative (api/files.ts header). Conversion is shared by
 * this file and transferRunner in paths.ts — one boundary, one home.
 *
 * SSE semantics (pinned to the landed events package): an event's path is
 * the CHANGED directory in read-plane vocabulary (root-relative, "" =
 * root — internal/api/events.go:15-19); the window relists from the head
 * (cursor dropped) when the current directory equals that path or lives
 * inside its subtree — stale-while-revalidate (naslo-7rxz): the loaded
 * rows and the sizer stay on screen until the fresh head page lands, so
 * the scroll position survives the relist. The terminal `resync` frame
 * (internal/events/sse.go:50-51) always relists from the head. The
 * subscription dies with the window: the component watches the
 * window-manager store (desktop.ts
 * removes closed window DOM itself; this component only drops its own
 * listeners/requests — transfers keep running, see transferRunner).
 *
 * UIP discipline: server refusals render in place as
 * `${error.inPlace.prefix} ${code} — ${message}` verbatim (the shared
 * formatRefusal, ui/refusal.ts), plus a short notify() supplement; the
 * UI never invents reasons and never hides the path it failed on behind
 * a translation.
 */
import "./../../styles/files.css";
import { t, languageStore } from "../../i18n.ts";
import { windowManager } from "../../wm/windowManager.ts";
import type { WindowRecord } from "../../wm/types.ts";
import {
  listFileRoots,
  listFiles,
  statFile,
  fetchPreview,
  readFile,
  createFileArchive,
  headFileArchive,
  downloadFileArchive,
  createFileDirectory,
  createEmptyFile,
  renameFileEntry,
  deleteFileEntry,
  moveFileEntry,
  copyFileEntry,
  submitFileBatch,
  extractArchive,
  fileErrorCode,
  fileErrorMessage,
  isFilesRescanRequired,
  type FileEntry,
  type FileRoot,
  type FileArchiveCreateRequest,
  type FileWriteResult,
  type FileOperationAccepted,
  type FileStat,
  type PreviewCapabilities,
} from "../../api/files.ts";
import { isApiError, newIdempotencyKey } from "../../api/client.ts";
import { cancelOperation, confirmOperation, getOperation, transientOperationObserveFailure, type OperationView } from "../../api/operations.ts";
import { transferStore, type TransferStatus } from "./transferStore.ts";
import { confirmDialog } from "../../ui/confirm.ts";
import { promptDialog } from "../../ui/prompt.ts";
import { notify } from "../../ui/notify.ts";
import {
  confirmTrashPurge,
  listTrashEntries,
  listTrashFolders,
  restoreTrashEntry,
  submitToTrash,
  submitTrashBatch,
  submitTrashPurge,
  type TrashEntry,
  type TrashPurge,
} from "../../api/trash.ts";
import { sessionStore } from "../../store/session.ts";
import { subscribeFilesChanged } from "../../api/sse.ts";
import { el } from "../../ui/dom.ts";
import { errorBox as renderErrorBox, formatRefusal, refuseOf, type Refusal } from "../../ui/refusal.ts";
import { skeleton } from "../../ui/skeleton.ts";
import { functionalIcon, type FunctionalIconName } from "../../ui/icons/index.ts";
import { registerShortcut, SHORTCUT_LAYERS } from "../../shortcuts/shortcuts.ts";
import { displayToWirePath, joinDisplayPath, wireParentPath } from "./paths.ts";
import { createVirtualList, FILE_ROW_HEIGHT_PX } from "./virtualList.ts";
import { filterVisible } from "./listFilter.ts";
import {
  loadShowHidden,
  loadSortPrefs,
  loadViewMode,
  parseSortKey,
  saveShowHidden,
  saveSortPrefs,
  saveViewMode,
  type FileSortKey,
  type FileSortPrefs,
} from "./viewPrefs.ts";
import { enqueueDownload, enqueueDropUpload, enqueueUpload, ensureDropDirs, saveArchiveBytes } from "./transferRunner.ts";
import { ensureTransferPanelMounted } from "./transferPanel.ts";
import {
  NASLO_INTERNAL_DRAG_MIME,
  activeInternalDragPayload,
  clipboardFilesOf,
  collectMkdirDirs,
  dropFlowOf,
  folderUploadTree,
  emptyDropTree,
  encodeInternalDragPayload,
  harvestDropEntries,
  parentDirWire,
  planInternalDrop,
  setActiveInternalDrag,
  walkDropTree,
  type DropTargetRef,
  type DropTreeResult,
  type InternalDragItem,
  type InternalDragPayload,
  type InternalMovePlan,
} from "./dragdrop.ts";
import {
  invalidateThumbnails,
  loadPreviewCapabilities,
  previewFormatOf,
  requestThumbnail,
  removeThumbnailListener,
  thumbnailState,
  thumbnailKey,
  type PreviewKind,
} from "./preview.ts";
import { planOpen, AUDIO_INLINE_MAX_BYTES, AUDIO_TOO_LARGE_CODE, type DocumentViewerId } from "./openwith.ts";
import { mountPreviewStage, type PreviewStageHandle, type SwipeIntent } from "./previewStage.ts";
import { createContextMenu, type ContextMenuItem } from "./contextMenu.ts";
import { openShareDialog } from "./shareDialog.ts";
import type { DocController } from "./docView.ts";

// FILE_ROW_HEIGHT_PX lives in virtualList.ts (naslo-nnn0): the CSS-free
// geometry home both the app and the e2e specs import — filesApp.ts drags
// the CSS chain, which playwright's transpiler must not see.

/** Grid view renders the LOADED entries only (the fixed-row virtual list
 * cannot window a flow grid without lying about geometry): an honest cap
 * plus a notice when the loaded set exceeds it, never a fabricated
 * "everything is here". */
export const GRID_MAX_ITEMS = 500;

/** Keep the Files API's stable error map where the decoder folds newer
 * file-only wire codes into INTERNAL. The original wire token stays in
 * the expandable technical details; product copy leads the interaction. */
function fileRefusalOf(error: unknown): Refusal {
  const refusal = refuseOf(error);
  return { ...refusal, code: fileErrorCode(error), message: fileErrorMessage(error) };
}

/** Grid-cap notice copy (catalog keys files.view.grid.limit/partial;
 * {n} substitution follows the search.indexed.* precedent). */
export function gridLimitNotice(max: number): string {
  return t("files.view.grid.limit").replace("{n}", String(max));
}

/** Partial-load notice for a grid whose directory has more pages on the
 * server. Kept as a function so tests and callers resolve the same
 * localized string. */
export function gridPartialNotice(): string {
  return t("files.view.grid.partial");
}

/** Back-compat alias used by tests; prefer gridPartialNotice(). */
export const GRID_PARTIAL_NOTICE = gridPartialNotice();

/* ---------------------------------------------------------------------- */
/* File clipboard (naslo-g30og)                                             */
/*                                                                          */
/* The desktop-OS clipboard vocabulary for Files: Ctrl/Cmd+C copies the     */
/* window's current selection, Ctrl/Cmd+X cuts it, Ctrl/Cmd+V pastes into   */
/* the focused window's current directory. MODULE-scope on purpose — the    */
/* clipboard is a desktop fact, not a window fact: copy in one Files        */
/* window, paste in another. Paths are ROOT-RELATIVE wire paths, so the     */
/* paste verb is same-root only (cross-root moves keep the "Move to…"       */
/* dialog with its explicit destination browser). A cut renders its rows    */
/* dimmed until the paste lands or another copy/cut replaces the set.       */
/* ---------------------------------------------------------------------- */
interface FileClipboardItem {
  wirePath: string;
  entry: FileEntry;
}
let fileClipboard: { mode: "copy" | "cut"; rootId: string; items: FileClipboardItem[] } | null = null;

/** Test seam (resetPreviewCapabilitiesForTest discipline): the clipboard is
 * module state shared across windows, so the suite resets it per test. */
export function resetFileClipboardForTest(): void {
  fileClipboard = null;
}

/** Human mtime presentation: the wire instant (RFC3339, sometimes
 * nanosecond precision) formatted as a short LOCAL-RELEVANT stamp
 * (naslo-9o28c): today shows the time-of-day (the Finder/Mail convention —
 * the only axis that changes within a session), the current year drops the
 * year (the column stops reserving room for a fact the viewer already
 * knows), everything else collapses to year + month + day. The wire value
 * stays the data source — an unparseable string renders verbatim rather
 * than being dropped (naslo-l0be acceptance: consumer files lists do not
 * show nanosecond ISO stamps). The full timestamp survives on the row's
 * title attribute through formatMtimeFull. */
export function formatMtime(iso: string, locale: string): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  const tag = locale === "zh" ? "zh-CN" : "en-US";
  const now = new Date();
  const sameDay = date.getFullYear() === now.getFullYear() &&
    date.getMonth() === now.getMonth() &&
    date.getDate() === now.getDate();
  if (sameDay) {
    return new Intl.DateTimeFormat(tag, { hour: "2-digit", minute: "2-digit", hour12: false }).format(date);
  }
  if (date.getFullYear() === now.getFullYear()) {
    return new Intl.DateTimeFormat(tag, { month: "short", day: "numeric" }).format(date);
  }
  return new Intl.DateTimeFormat(tag, { year: "numeric", month: "short", day: "numeric" }).format(date);
}

/** The row tooltip's full local timestamp (naslo-9o28c): the short column
 * format trades precision for width — the exact instant stays available
 * on hover, so nothing is lost, only moved. */
export function formatMtimeFull(iso: string, locale: string): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  return new Intl.DateTimeFormat(locale === "zh" ? "zh-CN" : "en-US", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  }).format(date);
}

/** Byte-size presentation (dashboardApp data.ts formatSize precedent,
 * copied — cross-app imports stay forbidden): binary units, one decimal
 * below three digits, rounding at the top of a band. */
export function formatSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  const units = ["KiB", "MiB", "GiB", "TiB", "PiB"] as const;
  let value = bytes;
  let unit: (typeof units)[number] | "B" = "B";
  for (const u of units) {
    if (value < 1024) break;
    value /= 1024;
    unit = u;
  }
  return `${value >= 100 ? Math.round(value) : value.toFixed(1)} ${unit}`;
}

/** The transfer-panel mirror payload for one accepted move/copy Operation
 * (naslo-s5747): the verb kind, the display label for the source(s), and
 * the display path of the destination directory. */
interface OperationTransferBridge {
  kind: "move" | "copy";
  fileName: string;
  targetPath: string;
}

/** Maps an Operation row's state onto the transfer row's vocabulary
 * (naslo-s5747). queued/running mirror as queued/active; the terminal
 * states land on their honest transfer terminal; interrupted — an
 * unproven outcome (§9) — lands uncertain, never folded into a terminal
 * word. An unknown state (wire drift) returns null: the mirror keeps its
 * current state rather than guessing. */
function operationStateToTransfer(state: string): TransferStatus | null {
  switch (state) {
    case "queued":
      return "queued";
    case "running":
      return "active";
    case "succeeded":
      return "committed";
    case "failed":
      return "failed";
    case "cancelled":
      return "aborted";
    case "interrupted":
      return "uncertain";
    default:
      return null;
  }
}

export interface FilesLocation {
  rootId: string;
  /** Display path: the key's verbatim path portion ("" key → "/" = root;
   * it may lack the leading slash and is never rewritten — see header).
   * Rendered verbatim everywhere. */
  path: string;
}

/** Parses the window resourceKey (see header for the shapes). A colon-less
 * key is NOT reinterpreted as a path (that legacy reading was removed in
 * naslo-3gf): the whole key becomes the root id — an unknown one, which
 * the read plane refuses with a typed error. An EMPTY key resolves at
 * runtime through the roots endpoint (first covered storage / empty
 * state). The UI never invents a path for an unrooted label. */
export function parseResourceKey(key: string): FilesLocation {
  if (key === "") return { rootId: "", path: "/" };
  const idx = key.indexOf(":");
  if (idx === -1) return { rootId: key, path: "/" };
  const rootId = key.slice(0, idx);
  const rest = key.slice(idx + 1);
  return { rootId, path: rest === "" ? "/" : rest };
}

/** Wire path → display path (the SSE event's path arrives in read-plane
 * vocabulary: root-relative, "" = root — internal/api/events.go:15-19
 * "path 与 files 读面同一词汇"). */
export function wireToDisplayPath(wire: string): string {
  return wire === "" ? "/" : `/${wire}`;
}

/** The changed directory affects the browsed one when they are equal or
 * the browsed one sits inside its subtree. The event's path is WIRE form
 * (root-relative) and the browsed path is DISPLAY form — converted here,
 * the single boundary for this direction. */
export function changedDirAffects(eventPathWire: string, currentDirDisplay: string): boolean {
  const changed = wireToDisplayPath(eventPathWire);
  if (currentDirDisplay === changed) return true;
  const prefix = changed.endsWith("/") ? changed : `${changed}/`;
  return currentDirDisplay.startsWith(prefix);
}

/** naslo-nro6f 连帧合并:coalesces SSE-triggered relists so a burst of
 * frames arriving in ONE event-loop turn (the browser dispatches every SSE
 * message parsed from one network chunk inside a single task; an Operation
 * terminal publishes one frame per directory) collapses into ONE relist.
 * The first affecting frame schedules the drain on a microtask; later
 * frames in the same turn see the pending schedule and no-op. A frame in a
 * LATER turn relists again — this is a burst merge, not a timed debounce:
 * no invented coalescing window, and the per-frame predicate (`affects`)
 * is still judged at arrival against the then-current location. Concurrent
 * relist exclusion itself stays load()'s (seq + abort). `schedule` is
 * injectable so tests pin the merge without depending on microtask
 * timing. */
export function createSseRelistCoalescer(
  relist: () => void,
  schedule: (fn: () => void) => void = queueMicrotask,
): (affects: boolean) => void {
  let scheduled = false;
  return (affects: boolean) => {
    if (!affects || scheduled) return;
    scheduled = true;
    schedule(() => {
      scheduled = false;
      relist();
    });
  };
}

/** Renders one Files window body. The component owns its listeners and
 * cleans them up when the window record leaves the window manager. */
export function renderFilesApp(record: WindowRecord): HTMLElement {
  // The transfer panel is global (survives windows); mounted by the
  // desktop shell at mount (naslo-kd0t) and idempotently re-ensured on
  // every Files window render (document.body fallback when no shell).
  ensureTransferPanelMounted();

  const winId = record.id;
  const location = parseResourceKey(record.resourceKey);
  let rootId = location.rootId;
  let currentPath = location.path;

  /* --- listing state --------------------------------------------------- */
  let entries: FileEntry[] = [];
  let cursor = "";
  /** The continuation's key half (naslo-nub6p): the server's nextCursorValue
   * echoed back as afterValue beside the cursor; null on the name sorts and
   * before any continuation lands. Travels WITH the cursor — a reset clears
   * both, so the pair never desynchronizes. */
  let cursorValue: number | null = null;
  let complete = false;
  let loading = false;
  /** naslo-87xa: true while an UNROOTED key's roots enumeration is in
   * flight. Until that answer lands the directory state is not KNOWN —
   * neither "empty" nor its upload CTA may render (loading 先于 empty):
   * the skeleton is the honest surface for this window. */
  let resolvingRoot = rootId === "";
  let loadSeq = 0;
  let listAbort: AbortController | null = null;
  let error: Refusal | null = null;
  let errorSource: "roots" | "list" | null = null;
  /** Set when background auto-pagination must stay OFF for this directory
   * session: after a 410 restart (a head page that immediately re-issues
   * the same poisoned cursor would chase 410s forever), after an EMPTY
   * page that still claims more (complete=false + nextCursor — a cursor
   * that yields nothing is not progressing), and after a FAILED
   * continuation (a poisoned cursor re-posted from the window-at-tail
   * trigger would loop its refusal forever — 确定性失败不重试). Explicit
   * navigation / reload / SSE relists re-enable it. */
  let autoPageBlocked = false;
  /** Set when the roots enumeration answered EMPTY for an unrooted key:
   * there is no storage to enter (naslo-oivm.2 honest empty state). */
  let noStorage = false;
  /** The API's covered roots are also the navigation model; the client
   * never invents a storage location or displays an uncovered root. */
  let availableRoots: FileRoot[] = [];
  let rootsLoading = true;
  /** Single-flight gate for the roots enumeration (naslo-byqj): the two
   * retry verbs (root-nav box and the main refusal box's errorSource
   * "roots" leg) may fire while a prior call is still in flight, and two
   * concurrent listFileRoots() legs resolving out of order would let the
   * OLDER answer overwrite the newer parse. rootsLoading stays a pure
   * render flag (true before the first call so the nav paints "loading",
   * never a premature empty state — naslo-87xa discipline); this marker
   * owns the reentry decision. */
  let rootsInFlight = false;
  let rootsError: { code: string; message: string } | null = null;
  /** View mode (naslo-btdnk): list = virtualized rows, grid = the loaded
   * entries as thumbnail cards. Persisted per browser through
   * viewPrefs (naslo.files.viewMode.v1) — the initial value comes from
   * storage, the default stays "list"; a storage failure degrades to the
   * default (persistence is a courtesy, never an authority). */
  let viewMode: "list" | "grid" = loadViewMode();
  /** Hidden files (dotfiles) switch (naslo-btdnk): a pure front-end
   * filter axis over the listing names (qna 02 B10's protocol `hidden`
   * semantics stay untouched — the wire is not consulted). Persisted
   * through viewPrefs (naslo.files.showHidden.v1), default hidden. */
  let showHidden = loadShowHidden();
  /** Listing sort (naslo-nub6p): the SERVER is the sort authority — the key
   * and direction ride EVERY list request (per-page consistency is checked
   * against the signed cursor server-side), and a change refetches page 1.
   * Persisted per browser through viewPrefs (naslo.files.sort.v1); a
   * storage failure degrades to the default (name asc), like every
   * preference here. The filter stays a narrowing of the loaded set — it
   * never re-sorts (the server's order IS the listing order). */
  let sortState: FileSortPrefs = loadSortPrefs();
  /** In-directory instant filter (naslo-btdnk): a pure front-end narrowing
   * of the LOADED listing. Never refetches; resets when the location
   * changes (a fresh directory starts unfiltered). */
  let filterText = "";
  /** The listing's visible projection (filterVisible over `entries`),
   * recomputed once per render — the ONE set every rendering/selection
   * surface reads. Row indexes, the grid, ranges and select-all all speak
   * this vocabulary, so the selection semantics follow the filtered set. */
  let viewEntries: FileEntry[] = [];

  /* --- archive creation (naslo-6hfq) ----------------------------------- */
  const archiveSelection = new Map<string, FileEntry>();
  /** naslo-9o28c 直接选择的锚点行(Shift 范围选择的基准);纯点击选中、
   * Ctrl 切换都会重置它,Shift 范围覆盖 [anchor, clicked]。 */
  let lastSelectedIndex: number | null = null;
  let archiveBusy = false;
  let archiveOperationId = "";
  let archiveState = "";
  let archiveCanceling = false;
  let archiveCancelKey = "";
  let archiveCancelUncertain = false;
  let archivePendingRequest: FileArchiveCreateRequest | null = null;
  let archivePendingKey = "";
  let archiveSubmissionUncertain = false;
  let archiveStatusText = "";
  // naslo-ndr9.c: announcement class of archiveStatusText. false —
  // progress/intermediate copy (submitting, accepted, per-tick progress,
  // observe retries, cancel-requested): renders in the NON-live line; the
  // 750ms monitor poll rewrites it on every tick and a live region would
  // make screen readers announce the whole status nonstop. true — terminal
  // states and errors (download-started/saved/unavailable,
  // cancelled/failed/interrupted, observe-lost give-up, uncertain
  // submission/cancellation, save-path validation refusal): the one-shot
  // copy that enters the polite live region. The failure box (role=alert)
  // stays outside it either way — nested live regions double-announce.
  let archiveStatusFinal = false;
  let archiveFailure: Refusal | null = null;
  /** The download leg's pending retry (naslo-twfx): set when fetching the
   * archive bytes refused (typed envelope, truncation, over-limit) so the
   * failure box carries its own retry verb — a refusal never lands as
   * "download started". Null = no download retry to offer. */
  let archiveDownloadRetry: { uid: string; format: "zip" | "tar.gz" } | null = null;
  let archivePollAbort: AbortController | null = null;
  /** Component-level abort for the archive SUBMISSION request
   * (naslo-rrlf): createFileArchive used to fly without a signal, so a
   * window closed mid-submission left the POST running (download mode
   * holds server spool) with no client record. Only one submission can be
   * in flight (archiveBusy gates the button), so one controller per call
   * is assigned here; teardown aborts whatever is still pending. */
  let archiveSubmitAbort: AbortController | null = null;
  let archivePathEdited = false;
  let archiveDialogOpen = false;

  /* --- write plane state (naslo-tijz) ----------------------------------- */
  /** One synchronous write verb (mkdir/create/rename/delete) or one batch
   * submission (move/copy/batch) in flight. The bar and its verbs stay
   * disabled while set — a second write never races the first. */
  let writeBusy = false;
  /** Status lines: progress copy (non-live) + terminal/error copy (polite
   * live) — the archive flow's naslo-ndr9.c strategy, same shape. */
  let writeStatusText = "";
  let writeStatusFinal = false;
  let writeFailure: Refusal | null = null;
  /** The batch submission's uncertain leg (response lost): retrying reuses
   * the same request, exactly like the archive flow. */
  let writePendingBatch: { kind: "files.move" | "files.copy" | "files.delete"; items: Array<{ src: string; dst?: string }> } | null = null;
  let writePendingKey = "";
  /** Component-level abort for the in-flight write request; teardown
   * aborts whatever is still pending (archive flow's discipline). */
  let writeSubmitAbort: AbortController | null = null;
  let writePollAbort: AbortController | null = null;
  /** Move/copy dialog state. */
  let writeDialogOpen = false;
  let writeDialogMode: "move" | "copy" = "move";
  /** Destination-picker state (naslo-s5747): the dialog's chosen target
   * root and the WIRE path of the directory currently browsed ("" = that
   * root's "/"). The browser lists the target root's DIRECTORIES only —
   * the client assembles dst as destDir + "/" + each source name. */
  let writeDestRootId = "";
  let writeDestDir = "";
  let writeDestBrowserDirs: FileEntry[] = [];
  let writeDestBrowserLoading = false;
  let writeDestBrowserError: Refusal | null = null;
  /** True when the destination listing hit its page cap before completing:
   * the honest partial notice renders (never a fabricated "all folders"). */
  let writeDestBrowserPartial = false;
  let writeDestBrowserSeq = 0;
  let writeDestBrowserAbort: AbortController | null = null;

  /* --- properties dialog state (naslo-s5747) ------------------------------ */
  let propertiesOpen = false;
  let propertiesLoading = false;
  let propertiesError: Refusal | null = null;
  /** The stat query pinned at open time (root + wire path + token). */
  let propertiesQuery: { rootId: string; path: string; objectToken?: string } | null = null;
  /** The stat answer's presentation fields (wire verbatim; only fields the
   * stat face carries are rendered — nothing invented). */
  let propertiesStat: FileStat | null = null;
  let propertiesSeq = 0;
  let propertiesAbort: AbortController | null = null;

  /* --- Operation → transfer-panel bridge (naslo-s5747) --------------------- */
  /** Transfer ids this window created for accepted move/copy Operations.
   * While the window lives, its poll ticks sync the row; at teardown the
   * still-unsettled rows patch to the panel's uncertain terminal (the
   * server Operation keeps running; the panel's CONFIRM re-observes). */
  const operationTransferIds = new Set<string>();
  /** The bridge payload of the batch request currently pending (an
   * uncertain submission retry must re-enqueue the same mirror). */
  let writePendingBridge: OperationTransferBridge | null = null;

  /* --- preview state (naslo-d9x.8) --------------------------------------- */
  /** The server capability report — the ONLY source for which preview
   * entries render (无能力不显示入口). Null until it lands: rows render
   * without preview entries, then re-render when it arrives. */
  let caps: PreviewCapabilities | null = null;
  /** The open preview pane: what it shows and the fetch generation it
   * belongs to (a stale answer never replaces a newer pane state). */
  let preview: {
    name: string;
    wirePath: string;
    objectToken?: string;
    kind: PreviewKind;
    seq: number;
    state: "loading" | "ready" | "failed";
    refusal?: Refusal;
    /** Text samples land here (textContent-only rendering — never innerHTML). */
    text?: string;
  } | null = null;
  let previewSeq = 0;
  let previewAbort: AbortController | null = null;
  /** Object URLs created for the open pane; revoked on close/replace. */
  let previewUrls: string[] = [];
  /** The mounted media stage (naslo-btdnk): zoom + edge gestures for
   * images, native controls for audio/video. One per pane render; the
   * next render destroys it before the body is replaced. */
  let stageCtl: PreviewStageHandle | null = null;

  /* --- document surface state (naslo-ajyh) ------------------------------- */
  /** The open document view (打开文件): a DocController mounted into
   * docHost, created by a DYNAMIC docView.ts import so the editor/viewer
   * libraries never enter the Files first-screen chunk. */
  let docCtl: DocController | null = null;

  /* --- static skeleton -------------------------------------------------- */
  const box = el("section", { class: "files-app", "data-testid": `app-files-${winId}` });
  // 上下文菜单(naslo-9o28c):行级动词的右键直达;宿主即窗口根,
  // 定位/收起/键盘由组件负责,动词装配见 buildContextMenuItems。
  const contextMenu = createContextMenu(box);
  const sidebar = el("aside", {
    class: "files-sidebar",
    "aria-label": t("files.locations.title"),
  });
  const sidebarBrand = el("div", { class: "files-sidebar-brand" });
  const sidebarBrandIcon = el("span", { class: "files-sidebar-brand-icon", "aria-hidden": "true" });
  sidebarBrandIcon.append(functionalIcon("folder-open", { size: 20 }));
  sidebarBrand.append(
    sidebarBrandIcon,
    el("span", { class: "files-sidebar-brand-name", "data-i18n": "app.files.title" }, t("app.files.title")),
  );
  const rootsHeading = el("div", {
    class: "files-sidebar-section-title",
    "data-i18n": "files.locations.title",
  }, t("files.locations.title"));
  const rootNav = el("nav", {
    class: "files-root-nav",
    "data-testid": `files-root-nav-${winId}`,
    "aria-label": t("files.locations.title"),
  });
  sidebar.append(sidebarBrand, rootsHeading, rootNav);
  const main = el("main", { class: "files-main" });

  const toolbar = el("div", { class: "files-toolbar" });
  // 上一级(naslo-9o28c):Finder 的常态手势——面包屑只能跳到已显示的
  // 层级,深路径折叠后更不可达;按钮按路径事实显隐(根目录无上级)。
  const parentDirBtn = el("button", {
    type: "button",
    class: "files-parent-btn",
    "data-testid": `files-parent-${winId}`,
    "data-i18n-aria": "files.list.parent.aria",
    "aria-label": t("files.list.parent.aria"),
    title: t("files.list.parent.aria"),
  }, functionalIcon("chevron-left"));
  parentDirBtn.addEventListener("click", () => {
    if (!canUseDirectoryActions()) return;
    const parent = currentPath.replace(/\/[^/]*\/?$/, "");
    navigateTo(parent === "" ? "/" : parent);
  });
  const crumbs = el("nav", { class: "files-crumbs", "data-testid": `files-crumbs-${winId}`, "aria-label": t("app.files.title") });
  // The visible "Path: …" line is gone — the crumbs are the single path
  // surface. The code node survives as the screen-reader-facing verbatim
  // path (CSS sr-only): its testids (files-path-* and the 53j.2 legacy
  // alias app-files-path-*) are the pinned contract (registry.test.ts /
  // desktop.test.ts read its textContent byte for byte).
  const pathDisplay = el("span", { class: "files-path", "data-testid": `files-path-${winId}` });
  const pathCode = el("code", { class: "files-path-value", "data-testid": `app-files-path-${winId}` });
  pathDisplay.append(pathCode);
  // View toggle: list (virtualized rows) vs grid (loaded entries as
  // thumbnail cards). Icon buttons — the label rides aria/title so the
  // toolbar stays compact.
  const viewGroup = el("div", { class: "files-view-group" });
  const viewListBtn = el("button", {
    type: "button",
    class: "files-view-btn",
    "data-testid": `files-view-list-${winId}`,
    "data-i18n-aria": "files.view.list.aria",
    "aria-label": t("files.view.list.aria"),
    title: t("files.view.list"),
    "aria-pressed": "true",
  }, functionalIcon("list"));
  const viewGridBtn = el("button", {
    type: "button",
    class: "files-view-btn",
    "data-testid": `files-view-grid-${winId}`,
    "data-i18n-aria": "files.view.grid.aria",
    "aria-label": t("files.view.grid.aria"),
    title: t("files.view.grid"),
    "aria-pressed": "false",
  }, functionalIcon("layout-grid"));
  viewGroup.append(viewListBtn, viewGridBtn);
  // Server-side listing sort (naslo-nub6p): a key select plus a direction
  // toggle. The word form rides EVERY list request (the server checks
  // per-page consistency against the signed cursor); a change refetches
  // page 1 — the listing order is the server's answer, never a client-side
  // re-sort. State projects like the hidden toggle: the direction word and
  // its aria ride the flipped keys, re-projected by render() so a locale
  // switch re-translates them.
  const sortKeySelect = el("select", {
    class: "files-sort-key",
    "data-testid": `files-sort-key-${winId}`,
    "data-i18n-aria": "files.sort.key.aria",
    "aria-label": t("files.sort.key.aria"),
  });
  for (const key of ["name", "size", "mtime"] as const) {
    sortKeySelect.append(el("option", { value: key, "data-i18n": `files.sort.key.${key}` }, t(`files.sort.key.${key}`)));
  }
  sortKeySelect.value = sortState.key;
  sortKeySelect.addEventListener("change", () => {
    // Tolerant re-parse of the select's own value: the DOM value can only be
    // a word we put into an option, but the parse keeps the state word
    // canonical by construction.
    const key = parseSortKey(sortKeySelect.value);
    if (key === sortState.key) return;
    sortState = { ...sortState, key };
    saveSortPrefs(sortState);
    void load(true); // 回第 1 页重列(排序权威在服务端)
    render();
  });
  const sortDirBtn = el("button", {
    type: "button",
    class: "files-sort-dir",
    "data-testid": `files-sort-dir-${winId}`,
    "data-i18n-aria": "files.sort.dir.asc.aria",
    "aria-label": t("files.sort.dir.asc.aria"),
    title: t("files.sort.dir.asc"),
    "aria-pressed": String(sortState.order === "desc"),
  }, t(sortState.order === "desc" ? "files.sort.dir.desc" : "files.sort.dir.asc"));
  sortDirBtn.addEventListener("click", () => {
    const order = sortState.order === "asc" ? "desc" : "asc";
    sortState = { ...sortState, order };
    saveSortPrefs(sortState);
    void load(true); // 回第 1 页重列(排序权威在服务端)
    render();
  });
  // 列头排序(naslo-g30og):列表视图的排序装配点是列头本身——点击激活列,
  // 再点切换方向(Finder 惯例);工具栏的排序对在列表视图下让位,只在网格
  // 视图(无列可点)保留。首次激活的默认方向按列取常用值:名称升序、
  // 大小/时间降序。
  function applyHeaderSort(key: FileSortKey): void {
    if (sortState.key === key) {
      sortState = { ...sortState, order: sortState.order === "asc" ? "desc" : "asc" };
    } else {
      sortState = { key, order: key === "name" ? "asc" : "desc" };
    }
    saveSortPrefs(sortState);
    void load(true); // 回第 1 页重列(排序权威在服务端)
    render();
  }
  const listHeader = el("div", {
    class: "files-list-header",
    "data-testid": `files-list-header-${winId}`,
    role: "row",
  });
  listHeader.append(el("span", { class: "files-list-header-spacer", "aria-hidden": "true" }));
  const headerCells: Partial<Record<FileSortKey, HTMLButtonElement>> = {};
  const headerArrow: Partial<Record<FileSortKey, HTMLSpanElement>> = {};
  for (const key of ["name", "size", "mtime"] as const) {
    const cell = el("button", {
      type: "button",
      class: `files-list-header-cell files-list-header-${key}`,
      "data-testid": `files-sort-header-${key}-${winId}`,
    });
    cell.append(el("span", { class: "files-list-header-label", "data-i18n": `files.sort.key.${key}` },
      t(`files.sort.key.${key}`)));
    const arrow = el("span", { class: "files-list-header-arrow", "aria-hidden": "true" });
    cell.append(arrow);
    cell.addEventListener("click", () => applyHeaderSort(key));
    headerCells[key] = cell;
    headerArrow[key] = arrow;
    listHeader.append(cell);
  }
  listHeader.append(el("span", { class: "files-list-header-actions-spacer", "aria-hidden": "true" }));
  // In-directory instant filter (naslo-btdnk): narrows the LOADED listing
  // client-side, live on every keystroke. Escape clears; a location change
  // resets it (a fresh directory starts unfiltered).
  const filterInput = el("input", {
    type: "text",
    class: "files-filter-input",
    "data-testid": `files-filter-${winId}`,
    "data-i18n-placeholder": "files.filter.placeholder",
    "data-i18n-aria": "files.filter.aria",
    placeholder: t("files.filter.placeholder"),
    "aria-label": t("files.filter.aria"),
  });
  filterInput.addEventListener("input", () => {
    filterText = filterInput.value;
    render();
  });
  // Escape inside the input clears the filter (the registry stands down on
  // editable focus by design — this is the input's own local gesture, not
  // a global shortcut). Enter is inert: a filter has no submit semantics.
  filterInput.addEventListener("keydown", (event: KeyboardEvent) => {
    if (event.key === "Escape") {
      event.preventDefault();
      if (filterText !== "") {
        filterText = "";
        filterInput.value = "";
        render();
      }
    } else if (event.key === "Enter") {
      event.preventDefault();
    }
  });
  // Hidden files switch (naslo-btdnk): toggles the front-end dotfile axis
  // (listFilter's showHidden); the choice persists per browser through
  // viewPrefs. The state rides aria-pressed + the flipped action label —
  // never color alone (render() re-projects both so a locale switch
  // re-translates them).
  const hiddenToggleBtn = el("button", {
    type: "button",
    class: "files-hidden-toggle",
    "data-testid": `files-hidden-toggle-${winId}`,
    "data-i18n-aria": "files.hidden.show.aria",
    "aria-label": t("files.hidden.show.aria"),
    title: t("files.hidden.show.aria"),
    "aria-pressed": String(showHidden),
  }, functionalIcon("eye-off"));
  hiddenToggleBtn.addEventListener("click", () => {
    showHidden = !showHidden;
    saveShowHidden(showHidden);
    render();
  });
  const reloadBtn = el("button", {
    type: "button",
    class: "files-reload",
    "data-testid": `files-reload-${winId}`,
    "data-i18n-aria": "files.reload.aria",
    "aria-label": t("files.reload.aria"),
    title: t("files.reload.aria"),
  }, functionalIcon("refresh"));
  const uploadBtn = el("button", {
    type: "button",
    class: "files-upload",
    "data-testid": `files-upload-${winId}`,
    "data-i18n": "files.upload.button",
  }, t("files.upload.button"));
  const fileInput = el("input", {
    type: "file",
    class: "files-upload-input",
    "data-testid": `files-upload-input-${winId}`,
    "aria-label": t("files.upload.aria"),
    multiple: "multiple",
  });
  fileInput.hidden = true;
  // 文件夹上传入口(naslo-398yo):webkitdirectory 让浏览器把整棵目录树
  // 作为平铺 FileList 交回(每项的 webkitRelativePath 携带相对路径);
  // 收集后与外部拖入共用同一 mkdir-先行时序与上传队列(dragdrop.ts 的
  // folderUploadTree/collectMkdirDirs + transferRunner.ensureDropDirs),
  // 不造第二条目录创建管道。自动建目录 = 既有外部拖入的先例语义。
  const uploadFolderBtn = el("button", {
    type: "button",
    class: "files-upload-folder",
    "data-testid": `files-upload-folder-${winId}`,
    "data-i18n": "files.upload.folder.button",
  }, t("files.upload.folder.button"));
  const folderInput = el("input", {
    type: "file",
    class: "files-upload-input",
    "data-testid": `files-upload-folder-input-${winId}`,
    "aria-label": t("files.upload.folder.aria"),
    multiple: "multiple",
    webkitdirectory: "webkitdirectory",
  });
  folderInput.hidden = true;
  // naslo-tijz write verbs: single-object synchronous actions on the
  // toolbar (new folder / new file) — the selection-scoped verbs live in
  // the write bar below.
  const newFolderBtn = el("button", {
    type: "button",
    class: "files-write-new-folder",
    "data-testid": `files-new-folder-${winId}`,
    "data-i18n": "files.write.new-folder",
  }, t("files.write.new-folder"));
  const newFileBtn = el("button", {
    type: "button",
    class: "files-write-new-file",
    "data-testid": `files-new-file-${winId}`,
    "data-i18n": "files.write.new-file",
  }, t("files.write.new-file"));
  // Trash face (naslo-5ms8): the recycle-bin panel opens from the
  // toolbar (not selection-scoped); the listing is per-subject
  // server-side, so the entry is honest for every role.
  const trashOpenBtn = el("button", {
    type: "button",
    class: "files-toolbar-trash",
    "data-testid": `files-trash-open-${winId}`,
    "data-i18n": "files.trash.open",
  }, t("files.trash.open"));
  // 全选(naslo-9o28c):勾选框范式的唯一替代入口之外,再给键盘 Ctrl+A
  // 与触屏一个显式开关;三态(全选/部分/无)由 aria-pressed 与 data-
  // partial 投影,样式不作信息唯一载体。
  const selectAllBtn = el("button", {
    type: "button",
    class: "files-select-all",
    "data-testid": `files-select-all-${winId}`,
    "data-i18n-aria": "files.list.select-all",
    "aria-label": t("files.list.select-all"),
    title: t("files.list.select-all"),
    "aria-pressed": "false",
  }, functionalIcon("tasks"));
  selectAllBtn.addEventListener("click", () => {
    if (!canUseDirectoryActions() || archiveBusy || writeBusy) return;
    // 全选语义随过滤集走(naslo-btdnk):全选的是当前可见集,不是整页
    // 装载集——被过滤掉的条目不该被不可见的勾选卷进批量动词。
    const selectable = viewEntries.filter((entry) => typeof entry.objectToken === "string" && entry.objectToken !== "");
    const allSelected = selectable.length > 0 &&
      selectable.every((entry) => archiveSelection.has(displayToWirePath(joinDisplayPath(currentPath, entry.name))));
    archiveSelection.clear();
    if (!allSelected) {
      for (const entry of selectable) {
        archiveSelection.set(displayToWirePath(joinDisplayPath(currentPath, entry.name)), entry);
      }
    }
    lastSelectedIndex = null;
    renderArchiveControls();
    renderWriteControls();
  });
  const toolbarActions = el("div", { class: "files-toolbar-actions" });
  toolbarActions.append(filterInput, sortKeySelect, sortDirBtn, viewGroup, hiddenToggleBtn, reloadBtn, parentDirBtn, selectAllBtn, newFolderBtn, newFileBtn, uploadBtn, uploadFolderBtn, trashOpenBtn, fileInput, folderInput);
  toolbar.append(crumbs, pathDisplay, toolbarActions);

  const archiveBar = el("div", { class: "files-archive-toolbar", "data-testid": `files-archive-toolbar-${winId}` });
  const archiveFormatSelect = el("select", {
    class: "files-archive-select-format",
    "data-testid": `files-archive-format-${winId}`,
    "aria-label": t("files.archive.format.aria"),
  });
  archiveFormatSelect.append(
    el("option", { value: "zip" }, "ZIP"),
    el("option", { value: "tar.gz" }, "tar.gz"),
  );
  const archiveModeSelect = el("select", {
    class: "files-archive-select-mode",
    "data-testid": `files-archive-mode-${winId}`,
    "aria-label": t("files.archive.mode.aria"),
  });
  archiveModeSelect.append(
    el("option", { value: "download" }, t("files.archive.mode.download")),
    el("option", { value: "save" }, t("files.archive.mode.save")),
  );
  const archiveSavePath = el("input", {
    type: "text",
    class: "files-archive-save-path",
    "data-testid": `files-archive-save-path-${winId}`,
    "aria-label": t("files.archive.save-path.aria"),
    placeholder: t("files.archive.save-path.placeholder"),
  });
  const archiveCreateBtn = el("button", {
    type: "button",
    class: "files-archive-create",
    "data-testid": `files-archive-create-${winId}`,
    "data-i18n": "files.archive.create",
  }, t("files.archive.create"));
  const archiveConfigureBtn = el("button", {
    type: "button",
    class: "files-archive-configure",
    "data-testid": `files-archive-configure-${winId}`,
    "data-i18n": "files.archive.configure",
  }, t("files.archive.configure"));
  const archiveCancelBtn = el("button", {
    type: "button",
    class: "files-archive-cancel",
    "data-testid": `files-archive-cancel-${winId}`,
    "data-i18n": "files.archive.cancel",
  }, t("files.archive.cancel"));
  const archiveDismissBtn = el("button", {
    type: "button",
    class: "files-archive-dismiss",
    "data-testid": `files-archive-dismiss-${winId}`,
    "data-i18n": "files.archive.dismiss",
  }, t("files.archive.dismiss"));
  // naslo-ndr9.c announcement strategy: the status surface is a plain
  // container (NOT a live region) holding two lines with different duties —
  // the visible progress line (no live semantics; rewritten every poll
  // tick) and the polite live line (terminal states and errors ONLY).
  // Previously the whole container was role=status/aria-live=polite and
  // renderArchiveControls rewrote it fully each 750ms tick, so screen
  // readers kept announcing the progress copy for the entire operation.
  const archiveStatus = el("div", {
    class: "files-archive-status",
    "data-testid": `files-archive-status-${winId}`,
    hidden: "true",
  });
  const archiveProgressLine = el("p", { class: "files-archive-status-summary" });
  const archiveLive = el("p", {
    class: "files-archive-status-live",
    "data-testid": `files-archive-live-${winId}`,
    role: "status",
    "aria-live": "polite",
  });
  // Both lines stay permanently mounted: a live region announces reliably
  // only when the element is already in the layout when its content lands
  // (a freshly created or display:none-hidden one may stay silent in
  // several reader/browser pairs). The empty lines take no space via the
  // :empty margin reset in files.css.
  archiveStatus.append(archiveProgressLine, archiveLive);
  const archiveSelectedCount = el("span", { class: "files-selection-count",
    "data-testid": `files-selection-count-${winId}` });
  archiveBar.append(archiveSelectedCount, archiveConfigureBtn);

  const archiveDialog = el("dialog", {
    class: "files-archive-dialog",
    "data-testid": `files-archive-dialog-${winId}`,
    "aria-labelledby": `files-archive-title-${winId}`,
  });
  const archiveDialogHeading = el("header", { class: "files-archive-dialog-head" });
  archiveDialogHeading.append(el("h2", {
    id: `files-archive-title-${winId}`,
    "data-i18n": "files.archive.dialog.title",
  }, t("files.archive.dialog.title")));
  const archiveDialogCount = el("p", {
    class: "files-archive-dialog-count",
    "data-testid": `files-archive-dialog-count-${winId}`,
  });
  const archiveFormatRow = el("label", { class: "files-archive-field" });
  archiveFormatRow.append(
    el("span", { "data-i18n": "files.archive.format.label" }, t("files.archive.format.label")),
    archiveFormatSelect,
  );
  const archiveModeRow = el("label", { class: "files-archive-field" });
  archiveModeRow.append(
    el("span", { "data-i18n": "files.archive.mode.label" }, t("files.archive.mode.label")),
    archiveModeSelect,
  );
  const archiveSavePathRow = el("label", { class: "files-archive-field files-archive-save-row" });
  archiveSavePathRow.append(
    el("span", { "data-i18n": "files.archive.save-path.label" }, t("files.archive.save-path.label")),
    archiveSavePath,
  );
  const archiveDialogActions = el("footer", { class: "files-archive-dialog-actions" });
  archiveDialogActions.append(archiveDismissBtn, archiveCancelBtn, archiveCreateBtn);
  archiveDialog.append(archiveDialogHeading, archiveDialogCount, archiveFormatRow,
    archiveModeRow, archiveSavePathRow, archiveDialogActions);
  archiveConfigureBtn.addEventListener("click", () => openArchiveDialog());
  archiveDismissBtn.addEventListener("click", () => closeArchiveDialog());
  archiveDialog.addEventListener("cancel", (event) => {
    event.preventDefault();
    closeArchiveDialog();
  });
  archiveDialog.addEventListener("close", () => { archiveDialogOpen = false; });

  /* --- write plane: selection action bar + destination dialog (naslo-tijz) */
  // The bar reuses THE selection (archiveSelection is the one selection
  // model: checkboxes feed both the archive face and the write verbs).
  // Rename is single-selection only; delete/move/copy accept multi.
  const writeDestRootSelect = el("select", {
    class: "files-write-dest-root",
    "data-testid": `files-write-dest-root-${winId}`,
    "aria-label": t("files.write.dest-root.aria"),
  });
  const writeDestPath = el("input", {
    type: "text",
    class: "files-write-dest-path",
    "data-testid": `files-write-dest-path-${winId}`,
    "aria-label": t("files.write.dest-path.aria"),
    placeholder: t("files.write.dest-path.placeholder"),
  });
  const writeDialogSubmitBtn = el("button", {
    type: "button",
    class: "files-write-dialog-submit",
    "data-testid": `files-write-dialog-submit-${winId}`,
  });
  const writeDialogDismissBtn = el("button", {
    type: "button",
    class: "files-write-dialog-dismiss",
    "data-testid": `files-write-dialog-dismiss-${winId}`,
    "data-i18n": "files.archive.dismiss",
  }, t("files.archive.dismiss"));
  const writeBar = el("div", {
    class: "files-write-toolbar",
    "data-testid": `files-write-toolbar-${winId}`,
    hidden: "true",
  });
  const writeSelectedCount = el("span", {
    class: "files-selection-count",
    "data-testid": `files-write-selection-count-${winId}`,
  });
  const renameBtn = el("button", {
    type: "button",
    class: "files-write-rename",
    "data-testid": `files-rename-${winId}`,
    "data-i18n": "files.write.rename",
  }, t("files.write.rename"));
  // 删除(35lga 裁决票 C):默认语义=回收站流——可恢复,无 confirm 腿;
  // 永久删是显式次级动词(deleteForeverBtn)。submit 需要的 folderUid 解析
  // 走回收站自己的会话门读面 GET /api/v1/files/trash/folders(naslo-atbqu,
  // 票 A)——逐主体过滤在装配,入口对全角色呈现。
  const deleteBtn = el("button", {
    type: "button",
    class: "files-write-delete",
    "data-testid": `files-delete-${winId}`,
    "data-i18n": "files.write.delete",
  }, t("files.write.delete"));
  const moveBtn = el("button", {
    type: "button",
    class: "files-write-move",
    "data-testid": `files-move-${winId}`,
    "data-i18n": "files.write.move",
  }, t("files.write.move"));
  const copyBtn = el("button", {
    type: "button",
    class: "files-write-copy",
    "data-testid": `files-copy-${winId}`,
    "data-i18n": "files.write.copy",
  }, t("files.write.copy"));
  // 永久删除(35lga 裁决票 C):删除的默认语义已翻转走回收站流(可恢复,
  // 无 confirm 腿),永久删降级为显式次级动词排在浮条末位——strong confirm
  // 逐字重 typing(runTrashPurge 样板)是它的唯一门。
  const deleteForeverBtn = el("button", {
    type: "button",
    class: "files-write-delete-forever",
    "data-testid": `files-delete-forever-${winId}`,
    "data-i18n": "files.write.deleteForever",
  }, t("files.write.deleteForever"));
  writeBar.append(writeSelectedCount, renameBtn, deleteBtn, moveBtn, copyBtn, deleteForeverBtn);
  const writeProgressLine = el("p", { class: "files-write-status-summary" });
  const writeLive = el("p", {
    class: "files-write-status-live",
    "data-testid": `files-write-live-${winId}`,
    role: "status",
    "aria-live": "polite",
  });
  const writeStatus = el("div", {
    class: "files-write-status",
    "data-testid": `files-write-status-${winId}`,
    hidden: "true",
  });
  writeStatus.append(writeProgressLine, writeLive);

  // Destination dialog (move/copy, naslo-s5747): pick the target root +
  // browse to the target DIRECTORY (two steps). The dialog's semantics
  // line reads 「move/copy N item(s) to [browsed directory]」; the client
  // assembles dst as destDir + "/" + each source name (single and multi
  // alike). The default target directory is the directory the operation
  // was launched from. The bare path input survives as the collapsed
  // 「Advanced」 fallback (progressive disclosure). The default
  // destination root is the current root (same-root moves stay
  // synchronous; another root answers 202 with an Operation).
  const writeDialog = el("dialog", {
    class: "files-write-dialog",
    "data-testid": `files-write-dialog-${winId}`,
    "aria-labelledby": `files-write-dialog-title-${winId}`,
  });
  const writeDialogHeading = el("header", { class: "files-write-dialog-head" });
  const writeDialogTitle = el("h2", { id: `files-write-dialog-title-${winId}` });
  writeDialogHeading.append(writeDialogTitle);
  // The semantics line: verb + count label (catalog) + the browsed wire
  // directory verbatim (product data — mono, never translated).
  const writeDialogTarget = el("p", {
    class: "files-write-dialog-target",
    "data-testid": `files-write-target-${winId}`,
  });
  const writeDialogTargetLabel = el("span", { class: "files-write-dialog-target-label" });
  const writeDialogTargetDir = el("code", { class: "files-write-dialog-target-dir" });
  writeDialogTarget.append(writeDialogTargetLabel, document.createTextNode(" "), writeDialogTargetDir);
  const writeDialogRootRow = el("label", { class: "files-write-field" });
  writeDialogRootRow.append(
    el("span", { "data-i18n": "files.write.dest-root.label" }, t("files.write.dest-root.label")),
    writeDestRootSelect,
  );
  // The mini directory browser: crumbs + directory rows + loading/error
  // states, rendered by renderWriteDestBrowser().
  const writeDestBrowser = el("div", {
    class: "files-write-dest-browser",
    "data-testid": `files-write-dest-browser-${winId}`,
    "aria-label": t("files.write.dest-browser.aria"),
  });
  const writeDestCrumbs = el("nav", {
    class: "files-write-dest-crumbs",
    "data-testid": `files-write-dest-crumbs-${winId}`,
    "aria-label": t("files.write.dest-browser.aria"),
  });
  const writeDestDirList = el("div", { class: "files-write-dest-list" });
  writeDestBrowser.append(writeDestCrumbs, writeDestDirList);
  // Advanced fallback (渐进披露): the original bare path input, collapsed
  // by default, its value mirroring the browsed directory.
  const writeDestAdvanced = el("details", { class: "files-write-dest-advanced" });
  const writeDestAdvancedSummary = el("summary", {
    class: "files-write-dest-advanced-summary",
    "data-testid": `files-write-dest-advanced-${winId}`,
    "data-i18n": "files.write.advanced.summary",
  }, t("files.write.advanced.summary"));
  const writeDialogPathRow = el("label", { class: "files-write-field" });
  writeDialogPathRow.append(
    el("span", { "data-i18n": "files.write.dest-path.label" }, t("files.write.dest-path.label")),
    writeDestPath,
  );
  writeDestAdvanced.append(writeDestAdvancedSummary, writeDialogPathRow);
  const writeDialogActions = el("footer", { class: "files-write-dialog-actions" });
  writeDialogActions.append(writeDialogDismissBtn, writeDialogSubmitBtn);
  writeDialog.append(writeDialogHeading, writeDialogTarget, writeDialogRootRow, writeDestBrowser, writeDestAdvanced, writeDialogActions);

  // Properties dialog (naslo-s5747): one statFile answer, presented
  // verbatim — only the fields the wire carries (name/type/size/modTime/
  // path), nothing invented. Same dialog vocabulary as the write dialog
  // (Escape cancels, dismiss button, errorBox in place).
  const propertiesDialog = el("dialog", {
    class: "files-properties-dialog",
    "data-testid": `files-properties-dialog-${winId}`,
    "aria-labelledby": `files-properties-title-${winId}`,
  });
  const propertiesHead = el("header", { class: "files-write-dialog-head" });
  propertiesHead.append(el("h2", {
    id: `files-properties-title-${winId}`,
    "data-i18n": "files.properties.title",
  }, t("files.properties.title")));
  const propertiesBody = el("div", {
    class: "files-properties-body",
    "data-testid": `files-properties-body-${winId}`,
  });
  const propertiesActions = el("footer", { class: "files-write-dialog-actions" });
  const propertiesCloseBtn = el("button", {
    type: "button",
    class: "files-write-dialog-dismiss",
    "data-testid": `files-properties-close-${winId}`,
    "data-i18n": "files.properties.close",
  }, t("files.properties.close"));
  propertiesActions.append(propertiesCloseBtn);
  propertiesDialog.append(propertiesHead, propertiesBody, propertiesActions);

  const errorBox = el("div", {
    class: "files-error",
    "data-testid": `files-error-${winId}`,
    role: "alert",
    hidden: "true",
  });
  const pageContinuation = el("div", {
    class: "files-page-continuation",
    "data-testid": `files-page-continuation-${winId}`,
    role: "status",
    hidden: "true",
  });
  const pageContinuationCopy = el("span", {
    "data-i18n": "files.list.continuation.blocked",
  }, t("files.list.continuation.blocked"));
  const pageContinuationButton = el("button", {
    type: "button",
    class: "files-page-continuation-button",
    "data-testid": `files-page-continuation-button-${winId}`,
    "data-i18n": "files.list.continuation.action",
  }, t("files.list.continuation.action"));
  pageContinuation.append(pageContinuationCopy, pageContinuationButton);

  const loadingEl = skeleton(`files-loading-${winId}`, { labelKey: "files.list.loading" });
  const emptyEl = el("p", {
    class: "files-status",
    "data-testid": `files-empty-${winId}`,
    "data-i18n": "files.list.empty",
  }, t("files.list.empty"));
  // Empty-state presentation (fnOS 观察:空态即解锁第一步 — reference/
  // fnos/ui-patterns §9):artwork + copy + 前置上传 CTA。copy 节点(测试
  // 钉其 textContent)与 artwork/CTA 保持兄弟,文案永不混入图标或按钮。
  const emptyArt = el("span", { class: "files-empty-art", "aria-hidden": "true" });
  emptyArt.append(functionalIcon("folder-open", { size: 40 }));
  const emptyCta = el("button", {
    type: "button",
    class: "files-empty-cta",
    "data-testid": `files-empty-upload-${winId}`,
    "data-i18n": "files.upload.button",
  }, t("files.upload.button"));
  emptyCta.addEventListener("click", () => {
    fileInput.click();
  });
  const emptyState = el("div", {
    class: "files-empty-state",
    "data-testid": `files-empty-state-${winId}`,
  });
  emptyState.append(emptyArt, emptyEl, emptyCta);

  // naslo-oivm.2 honest no-storage state: the roots enumeration answered
  // empty and the window carries no rooted key — there is NO default root
  // to enter, and the UI says so IN THE SAME grammar as the empty
  // directory (artwork + copy + CTA); the CTA hands the user the next
  // step (Settings) through the window manager, dashboard jumpButton
  // precedent.
  const noStorageArt = el("span", { class: "files-empty-art", "aria-hidden": "true" });
  noStorageArt.append(functionalIcon("folder-open", { size: 40 }));
  const noStorageEl = el("p", {
    class: "files-status",
    "data-testid": `files-nostorage-${winId}`,
    "data-i18n": "files.roots.empty",
  }, t("files.roots.empty"));
  const noStorageCta = el("button", {
    type: "button",
    class: "files-empty-cta",
    "data-testid": `files-nostorage-settings-${winId}`,
    "data-i18n": "app.settings.title",
  }, t("app.settings.title"));
  noStorageCta.addEventListener("click", () => {
    windowManager.getState().open("settings");
  });
  const noStorageState = el("div", {
    class: "files-empty-state",
    "data-testid": `files-nostorage-state-${winId}`,
  });
  noStorageState.append(noStorageArt, noStorageEl, noStorageCta);

  const listEl = el("div", { class: "files-list", "data-testid": `files-list-${winId}` });

  // 过滤无匹配状态(naslo-btdnk):目录不为空但可见集为空(过滤词无命中,
  // 或隐藏文件开关滤掉了全部)时,渲染这条诚实提示而不是空目录文案——
  // 空目录的判据是 entries.length === 0,与"加载了但都被滤掉"是两回事。
  const filterEmptyEl = el("p", {
    class: "files-status",
    "data-testid": `files-filter-empty-${winId}`,
    "data-i18n": "files.list.filter-empty",
  }, t("files.list.filter-empty"));

  // 列表计数行(naslo-9o28c):一页多少项是选择/翻页决策的依据,此前只能
  // 数行数或看续页提示。诚实边界:计数是本页已装载数,还有续页时由
  // pageContinuation 原文提示(计数行不虚构成目录总数)。
  const listMeta = el("div", {
    class: "files-listmeta",
    "data-testid": `files-count-${winId}`,
    "aria-live": "off",
  });

  // Grid view (same entries data as the list — never a second fetch):
  // a scroll surface with the card flow and the honest limit notice.
  const gridScroll = el("div", { class: "files-grid", "data-testid": `files-grid-${winId}`, hidden: "true" });
  const gridCards = el("div", { class: "files-grid-cards" });
  const gridNote = el("p", {
    class: "files-grid-note",
    "data-testid": `files-grid-note-${winId}`,
    hidden: "true",
  });
  gridScroll.append(gridCards, gridNote);

  // Preview pane (naslo-d9x.8): one per window, hidden until opened. The
  // failure state leads with localized guidance and keeps wire details
  // behind the shared disclosure.
  const previewPane = el("section", {
    class: "files-preview",
    "data-testid": `files-preview-${winId}`,
    hidden: "true",
  });
  const previewClose = el("button", {
    type: "button",
    class: "files-preview-close",
    "data-testid": `files-preview-close-${winId}`,
    "data-i18n-aria": "files.preview.close.aria",
    "aria-label": t("files.preview.close.aria"),
  }, functionalIcon("close"));
  const previewTitle = el("span", { class: "files-preview-name", "data-testid": `files-preview-name-${winId}` });
  // 图片画廊导航(naslo-btdnk):上一张/下一张 + 「n / N」指示,仅在当前
  // 可见集里存在多于一张图片时出现;导航基于可见集的图片类条目排序。
  const galleryPrevBtn = el("button", {
    type: "button",
    class: "files-preview-gallery-btn",
    "data-testid": `files-preview-gallery-prev-${winId}`,
    "data-i18n-aria": "files.preview.gallery.prev.aria",
    "aria-label": t("files.preview.gallery.prev.aria"),
    title: t("files.preview.gallery.prev.aria"),
  }, functionalIcon("chevron-left"));
  const galleryPos = el("span", {
    class: "files-preview-gallery-pos",
    "data-testid": `files-preview-gallery-pos-${winId}`,
  });
  const galleryNextBtn = el("button", {
    type: "button",
    class: "files-preview-gallery-btn",
    "data-testid": `files-preview-gallery-next-${winId}`,
    "data-i18n-aria": "files.preview.gallery.next.aria",
    "aria-label": t("files.preview.gallery.next.aria"),
    title: t("files.preview.gallery.next.aria"),
  }, functionalIcon("chevron-right"));
  const galleryNav = el("div", {
    class: "files-preview-gallery",
    "data-testid": `files-preview-gallery-${winId}`,
  });
  galleryNav.append(galleryPrevBtn, galleryPos, galleryNextBtn);
  const previewBody = el("div", {
    class: "files-preview-body",
    "data-testid": `files-preview-body-${winId}`,
  });
  const previewHead = el("header", { class: "files-preview-head" });
  previewHead.append(previewTitle, galleryNav, previewClose);
  previewPane.append(previewHead, previewBody);

  // Document surface host (naslo-ajyh): the in-window "打开文件" view. The
  // controller mounts into it lazily (docView.ts is a dynamic import) and
  // the listing yields while it is open.
  const docHost = el("section", {
    class: "files-doc-host",
    "data-testid": `files-doc-host-${winId}`,
    hidden: "true",
  });

  /* --- trash panel (naslo-5ms8): listing / restore / two-phase purge --- */
  const trashDialog = el("dialog", {
    class: "files-trash-dialog",
    "data-testid": `files-trash-dialog-${winId}`,
    "aria-labelledby": `files-trash-title-${winId}`,
  });
  const trashHead = el("header", { class: "files-write-dialog-head" });
  const trashTitle = el("h2", { id: `files-trash-title-${winId}`, "data-i18n": "files.trash.title" },
    t("files.trash.title"));
  trashHead.append(trashTitle);
  const trashStatus = el("p", { class: "files-trash-status", "data-testid": `files-trash-status-${winId}` });
  const trashError: { refusal: Refusal | null } = { refusal: null };
  const trashBusy = { value: false };
  const trashTable = el("table", { class: "settings-table", "data-testid": `files-trash-list-${winId}` });
  const trashHead2 = el("thead");
  const trashHeadRow = el("tr");
  for (const key of ["files.trash.col.path", "files.trash.col.root", "files.trash.col.deletedAt", "files.trash.col.restore"] as const) {
    trashHeadRow.append(el("th", { "data-i18n": key }, t(key)));
  }
  trashHead2.append(trashHeadRow);
  trashTable.append(trashHead2);
  const trashBody = el("tbody");
  trashTable.append(trashBody);
  const trashEmpty = el("p", { class: "settings-empty", "data-testid": `files-trash-empty-${winId}`,
    "data-i18n": "files.trash.empty" }, t("files.trash.empty"));
  const trashActions = el("div", { class: "settings-formrow" });
  const trashReloadBtn = el("button", { type: "button", class: "settings-action",
    "data-testid": `files-trash-reload-${winId}`, "data-i18n": "files.trash.reload" }, t("files.trash.reload"));
  const trashPurgeBtn = el("button", { type: "button", class: "settings-action settings-action-danger",
    "data-testid": `files-trash-purge-${winId}`, "data-i18n": "files.trash.purge" }, t("files.trash.purge"));
  trashPurgeBtn.hidden = sessionStore.getState().role !== "ADMIN";
  const trashCloseBtn = el("button", { type: "button", class: "settings-action",
    "data-testid": `files-trash-close-${winId}`, "data-i18n": "files.trash.close" }, t("files.trash.close"));
  trashActions.append(trashReloadBtn, trashPurgeBtn, trashCloseBtn);
  trashDialog.append(trashHead, trashStatus, trashTable, trashEmpty, trashActions);

  async function loadTrashEntries(): Promise<void> {
    if (trashBusy.value) return;
    trashBusy.value = true;
    trashError.refusal = null;
    trashStatus.textContent = "";
    let entries: TrashEntry[] = [];
    try {
      // busy clears BEFORE the rows build: the row buttons' enabled state
      // is evaluated at creation, and a redraw after this function would
      // only repaint the other sections, never this table.
      const res = await listTrashEntries();
      entries = res.entries;
      trashBusy.value = false;
      trashBody.replaceChildren();
      for (const entry of entries) {
        trashBody.append(trashRow(entry));
      }
      trashEmpty.hidden = entries.length > 0;
      trashTable.hidden = entries.length === 0;
      trashPurgeBtn.disabled = entries.length === 0;
    } catch (error) {
      trashBusy.value = false;
      trashError.refusal = fileRefusalOf(error);
      renderTrashError();
    }
    trashReloadBtn.disabled = false;
  }

  function trashRow(entry: TrashEntry): HTMLElement {
    const row = el("tr", { class: "settings-row", "data-testid": `files-trash-row-${winId}`,
      "data-trash-uid": entry.uid });
    const restoreBtn = el("button", { type: "button", class: "settings-action",
      "data-testid": `files-trash-restore-${winId}` }, t("files.trash.restore"));
    restoreBtn.disabled = entry.state !== "ACTIVE" || trashBusy.value;
    restoreBtn.addEventListener("click", () => void runTrashRestore(entry));
    const actionCell = el("td", {});
    actionCell.append(restoreBtn);
    row.append(
      el("td", { class: "settings-mono" }, entry.originRel),
      el("td", { class: "settings-mono" }, entry.rootId),
      el("td", { class: "settings-mono" }, entry.deletedAt ?? ""),
      actionCell,
    );
    return row;
  }

  function renderTrashError(): void {
    trashStatus.replaceChildren();
    if (trashError.refusal !== null) {
      trashStatus.append(renderErrorBox(`files-trash-error-${winId}`, trashError.refusal));
    }
  }

  async function runTrashRestore(entry: TrashEntry): Promise<void> {
    if (trashBusy.value) return;
    trashBusy.value = true;
    trashError.refusal = null;
    renderTrashError();
    try {
      await restoreTrashEntry(entry.uid);
      notify(t("files.trash.restore.done"));
      // The restored object re-enters its origin directory — the listing
      // behind this panel must re-read to show it (the trash faces emit
      // no files.changed event).
      void load(true);
    } catch (error) {
      trashError.refusal = fileRefusalOf(error);
      renderTrashError();
    }
    // busy clears BEFORE the reload — loadTrashEntries early-returns on a
    // set flag, and the reload is the whole point of this tail.
    trashBusy.value = false;
    await loadTrashEntries();
  }

  async function runTrashPurge(): Promise<void> {
    if (trashBusy.value || trashPurgeBtn.hidden) return;
    const ok = await confirmDialog({
      tier: "strong",
      titleKey: "files.trash.purge.confirmTitle",
      message: t("files.trash.purge.confirmMessage"),
      resourceName: "naslo",
    });
    if (!ok) return;
    trashBusy.value = true;
    trashError.refusal = null;
    trashStatus.textContent = t("files.trash.purge.submitting");
    try {
      // Two phases (trash.go contract): submit freezes the WHOLE-ledger
      // decision set (202, PENDING), confirm authorizes and dispatches
      // the async deletion. The task center owns the terminal state.
      const purge = await submitTrashPurge();
      await confirmTrashPurge(purge.uid);
      trashStatus.textContent = t("files.trash.purge.submitted");
    } catch (error) {
      trashBusy.value = false;
      trashError.refusal = fileRefusalOf(error);
      renderTrashError();
      return;
    }
    trashBusy.value = false;
    await loadTrashEntries();
  }

  function openTrashDialog(): void {
    trashError.refusal = null;
    renderTrashError();
    // Non-modal on purpose: the purge's confirm overlay appends to
    // document.body — a showModal() dialog would put it in the top
    // layer's shadow (inert inputs, a Confirm that can never enable).
    if (typeof trashDialog.show === "function") trashDialog.show();
    else trashDialog.setAttribute("open", "");
    void loadTrashEntries();
  }

  function closeTrashDialog(): void {
    if (trashDialog.open && typeof trashDialog.close === "function") trashDialog.close();
    else trashDialog.removeAttribute("open");
  }

  trashOpenBtn.addEventListener("click", openTrashDialog);
  trashReloadBtn.addEventListener("click", () => void loadTrashEntries());
  trashPurgeBtn.addEventListener("click", () => void runTrashPurge());
  trashCloseBtn.addEventListener("click", closeTrashDialog);
  // Escape 关闭(naslo-9o28c):归档/移动对话框都有 cancel 通道,回收站
  // 对话框此前只能点关闭——补齐同一手势词汇。非模态 dialog 的 cancel
  // 只在焦点位于对话框内时触发(焦点在外时外点/Esc 走既有路径)。
  trashDialog.addEventListener("cancel", (event) => {
    event.preventDefault();
    closeTrashDialog();
  });

  /** 删除(35lga 裁决票 C):默认动词=回收站流。单选(含右键目录,
   * naslo-7wqby 的目录裁决)走同步 submit;多选走批动词
   * files.trash.batch(202 已接纳 Operation, NORMAL danger 无 confirm
   * 腿)。可恢复语义——这里没有 confirm 腿;破坏性意图走 runDeleteForever
   * 的 strong confirm。响应丢失呈 honest uncertain 行(票 B 接线)。 */
  async function runDelete(dirTarget?: { wirePath: string }): Promise<void> {
    if (writeBusy || !canUseDirectoryActions() || rootId === "") return;
    // 目标集(naslo-7wqby):selection 优先;右键在未选中的目录上时
    // (无 token 目录,选择模型装不下它——properties 同款裁决)以该目录为
    // 目标。文件仍走 selection(与 delete 的目标集词汇一致)。
    const targets: Array<{ wirePath: string }> = dirTarget !== undefined
      ? [dirTarget]
      : selectedWriteEntries();
    if (targets.length === 0) return;
    const verb = t("files.write.delete");
    writeBusy = true;
    writeFailure = null;
    renderWriteControls();
    const ac = new AbortController();
    writeSubmitAbort = ac;
    try {
      // The trash policy is per shared folder; resolve ONE folder of this
      // storage whose anchor covers the target paths. Resolution walks
      // the trash face's own session-gated enumeration
      // (GET /api/v1/files/trash/folders, naslo-atbqu — 35lga 裁决票 A):
      // per-subject filtered assembly-side, so a non-admin sees exactly the
      // trash-enabled folders of the storages they hold a grant on. There
      // is NO fallback: a refusal (403 no grant, 404 unknown root) renders
      // verbatim through writeRefused — the old manager-plane leg was
      // admin-only by construction and never answered for this role.
      const covering = (anchor: string, rel: string): boolean =>
        anchor === "" || rel === anchor || rel.startsWith(`${anchor}/`);
      const pickCovering = (
        folders: Array<{ uid: string; path: string }>,
      ): string => {
        let folderUid = "";
        let best = -1;
        for (const folder of folders) {
          const covered = targets.every((tg) => covering(folder.path, relOfWire(tg.wirePath)));
          if (covered && folder.path.length > best) {
            folderUid = folder.uid;
            best = folder.path.length;
          }
        }
        return folderUid;
      };
      const res = await listTrashFolders(rootId, { signal: ac.signal });
      const folderUid = pickCovering(res.folders);
      if (folderUid === "") {
        writeFailure = fileRefusalOf(new Error("trash: no shared folder of this storage covers the selection; enable the trash on a covering folder first"));
        writeBusy = false;
        renderWriteControls();
        return;
      }
      if (targets.length === 1) {
        // Single target: the synchronous verb (200 + the post-submit ledger
        // row) — same-root move semantics, no Operation roundtrip.
        await submitToTrash(
          { folderUid, rootId, path: relOfWire(targets[0]!.wirePath) },
          { signal: ac.signal },
        );
        writeSucceed(verb);
        return;
      }
      // Multi-select: the Operation ledger verb (naslo-7wqby, kind
      // files.trash.batch) — 202 + accepted row, per-item trash evidence
      // rows and terminal verdicts live in the operation (the task center
      // observes what the old per-item loop could never show). NORMAL
      // danger: no confirm leg. A lost response is the honest uncertain
      // line — the operation (if accepted) is visible in the task center,
      // never a fabricated success.
      const accepted = await submitTrashBatch(
        {
          folderUid,
          rootId,
          items: targets.map((tg) => ({ path: relOfWire(tg.wirePath) })),
        },
        { idempotencyKey: newIdempotencyKey(), signal: ac.signal },
      );
      await finishAcceptedWriteOperation(trashOperationAccepted(accepted), verb);
    } catch (error) {
      if (!isApiError(error)) {
        writeBusy = false;
        writeStatusText = t("files.write.status.uncertain");
        writeStatusFinal = true;
        renderWriteControls();
        return;
      }
      writeRefused(error);
    } finally {
      if (writeSubmitAbort === ac) writeSubmitAbort = null;
    }
  }

  /** Maps the trash operation row (TrashPurge wire shape) onto the
   * accepted-row shape the write-face observation flow consumes. The trash
   * row carries no progress counters — the poll ticks re-seed them from
   * the operations face; createdAt is not consumed by the observation. */
  function trashOperationAccepted(view: TrashPurge): FileOperationAccepted {
    return {
      uid: view.uid,
      kind: view.kind,
      target: view.target,
      state: view.state,
      danger: view.danger,
      confirm: view.confirm,
      progressDone: 0,
      progressTotal: 0,
      createdAt: "",
    };
  }

  /** Strips the root prefix off a wire path (submit addresses the root
   * and the relative path separately — internal/api/trash.go body). */
  function relOfWire(wirePath: string): string {
    return wirePath.startsWith(`${rootId}/`) ? wirePath.slice(rootId.length + 1) : wirePath;
  }

  main.append(toolbar, archiveBar, archiveStatus, writeBar, writeStatus, errorBox, pageContinuation, listMeta, loadingEl, emptyState, noStorageState, filterEmptyEl, listHeader, listEl, gridScroll, previewPane, docHost, archiveDialog, writeDialog, propertiesDialog, trashDialog);
  box.append(sidebar, main);

  /* --- virtual list ------------------------------------------------------ */
  /** One row/grid inline action as a quiet icon button: Lucide glyph +
   * catalog aria (the label keys predate the icon face and stay the
   * accessible name); hover/focus-within reveals it (files.css). */
  function entryActionButton(opts: {
    className: string;
    testid: string;
    ariaKey: "files.preview.action" | "files.entry.action.download" | "files.entry.action.share";
    iconName: FunctionalIconName;
    onClick: (ev: MouseEvent) => void;
  }): HTMLButtonElement {
    const btn = el("button", {
      type: "button",
      class: opts.className,
      "data-testid": opts.testid,
      "data-i18n-aria": opts.ariaKey,
      "aria-label": t(opts.ariaKey),
      title: t(opts.ariaKey),
      ...(canUseDirectoryActions() ? {} : { disabled: "true" }),
    }, functionalIcon(opts.iconName, { size: 16 }));
    btn.addEventListener("click", opts.onClick);
    return btn;
  }

  function defaultArchivePath(format: "zip" | "tar.gz"): string {
    const dir = displayToWirePath(currentPath);
    return `${dir === "" ? "" : `${dir}/`}archive.${format}`;
  }

  archiveSavePath.value = defaultArchivePath("zip");

  function isArchiveDialogOpen(): boolean {
    return archiveDialogOpen || archiveDialog.open;
  }

  function openArchiveDialog(): void {
    if (isArchiveDialogOpen()) return;
    if (typeof archiveDialog.showModal === "function") archiveDialog.showModal();
    else archiveDialog.setAttribute("open", "");
    archiveDialogOpen = true;
    archiveFormatSelect.focus();
  }

  function closeArchiveDialog(): void {
    if (archiveDialog.open && typeof archiveDialog.close === "function") archiveDialog.close();
    else archiveDialog.removeAttribute("open");
    archiveDialogOpen = false;
    if (archiveConfigureBtn.isConnected) archiveConfigureBtn.focus();
  }

  function renderArchiveControls(): void {
    const retryingSubmission = archiveSubmissionUncertain && archivePendingRequest !== null && archivePendingKey !== "";
    const canArchiveCurrentSelection = canUseDirectoryActions() && archiveSelection.size > 0;
    archiveCreateBtn.disabled = archiveBusy || (!retryingSubmission && !canArchiveCurrentSelection);
    archiveCreateBtn.textContent = retryingSubmission ? t("files.archive.retry-submission") : t("files.archive.create");
    archiveCreateBtn.setAttribute("data-i18n", retryingSubmission ? "files.archive.retry-submission" : "files.archive.create");
    archiveFormatSelect.disabled = archiveBusy || archiveSubmissionUncertain;
    archiveModeSelect.disabled = archiveBusy || archiveSubmissionUncertain;
    archiveSavePathRow.hidden = archiveModeSelect.value !== "save";
    archiveSavePath.disabled = archiveModeSelect.value !== "save" || archiveBusy || archiveSubmissionUncertain;
    archiveCancelBtn.hidden = !archiveBusy || archiveOperationId === "" || archiveCanceling || (archiveState !== "queued" && archiveState !== "running");
    archiveCancelBtn.disabled = archiveCanceling;
    archiveCancelBtn.textContent = archiveCancelUncertain ? t("files.archive.retry-cancel") : t("files.archive.cancel");
    archiveCancelBtn.setAttribute("data-i18n", archiveCancelUncertain ? "files.archive.retry-cancel" : "files.archive.cancel");
    archiveSelectedCount.textContent = t("files.selection.count").replace("{count}", String(archiveSelection.size));
    archiveDialogCount.textContent = t("files.selection.count").replace("{count}", String(archiveSelection.size));
    archiveConfigureBtn.disabled = !canArchiveCurrentSelection && !archiveBusy && !archiveSubmissionUncertain;
    archiveConfigureBtn.textContent = retryingSubmission ? t("files.archive.retry-submission") : t("files.archive.configure");
    archiveConfigureBtn.setAttribute("data-i18n", retryingSubmission ? "files.archive.retry-submission" : "files.archive.configure");
    // 同 write bar:文档面打开时收起(naslo-9o28c 悬浮条纪律)。
    archiveBar.hidden = docCtl !== null ||
      (archiveSelection.size === 0 && !archiveBusy && !archiveSubmissionUncertain);
    // naslo-ndr9.c: progress/intermediate copy goes to the non-live line,
    // terminal states and errors to the polite live one (strategy comment
    // at the archiveLive declaration). The live line mutates only when its
    // copy actually changed: re-writing identical text on unrelated
    // re-renders (selection toggles, toolbar refreshes while a verdict is
    // on screen) can re-announce in several reader/browser pairs.
    archiveProgressLine.textContent = archiveStatusFinal ? "" : archiveStatusText;
    const liveText = archiveStatusFinal ? archiveStatusText : "";
    if (archiveLive.textContent !== liveText) archiveLive.textContent = liveText;
    archiveStatus.replaceChildren(archiveProgressLine, archiveLive);
    if (archiveFailure !== null) {
      archiveStatus.append(renderErrorBox(`files-archive-error-${winId}`, archiveFailure, {
        rootClass: "files-refusal",
        // role=alert is implicitly assertive-live; the box must stay a
        // SIBLING of the polite line, never inside it (nested live regions
        // double-announce).
        rootRole: "alert",
        // naslo-twfx: a refused archive byte leg keeps its retry verb in
        // the box — the snapshot stays downloadable until server GC, so
        // the same uid is re-fetched, never a silent dead end.
        ...(archiveDownloadRetry !== null
          ? {
              retry: () => {
                const pending = archiveDownloadRetry;
                if (pending === null) return;
                void runArchiveDownload(pending.uid, pending.format);
              },
            }
          : {}),
      }));
    }
    archiveStatus.hidden = archiveFailure === null && archiveStatusText === "";
    for (const input of box.querySelectorAll<HTMLInputElement>("[data-archive-select]")) {
      input.disabled = input.dataset["archiveSelectable"] !== "true" || archiveBusy ||
        archiveSubmissionUncertain || !canUseDirectoryActions();
      // naslo-9o28c: the checkbox mirrors THE selection map — pointer
      // gestures (row click / ctrl / shift) mutate the map directly, so
      // the checked state projects from it instead of staying stale.
      const path = input.dataset["archivePath"];
      if (path !== undefined && path !== "") input.checked = archiveSelection.has(path);
      const row = input.closest<HTMLElement>(".files-row, .files-grid-card");
      if (row !== null) row.dataset["selected"] = String(input.checked);
    }
    // 全选钮的三态投影(naslo-9o28c):全选/部分/无 — aria-pressed 只表达
    // "全选成立",部分态由 data-partial 供样式区分,不冒充全选。计数随
    // 可见集走(naslo-btdnk):过滤集之外的选择在勾选映射里仍有效,但
    // 全选态只对当前可见集裁决。
    const selectableCount = viewEntries.filter((entry) => isSelectable(entry)).length;
    const selectedInViewCount = viewEntries.filter(
      (entry) => isSelectable(entry) && archiveSelection.has(wirePathOf(entry)),
    ).length;
    const allSelected = selectableCount > 0 && selectedInViewCount === selectableCount;
    selectAllBtn.setAttribute("aria-pressed", String(allSelected));
    selectAllBtn.dataset["partial"] = String(!allSelected && selectedInViewCount > 0);
    selectAllBtn.disabled = !canUseDirectoryActions() || selectableCount === 0 || archiveBusy;
    selectAllBtn.title = allSelected ? t("files.list.select-all.exit") : t("files.list.select-all");
  }

  function canUseDirectoryActions(): boolean {
    return rootId !== "" && !noStorage && error === null && !loading;
  }

  function archiveSelectionControl(entry: FileEntry, index: number): HTMLElement {
    const wirePath = displayToWirePath(joinDisplayPath(currentPath, entry.name));
    const selectable = typeof entry.objectToken === "string" && entry.objectToken !== "";
    const control = el("label", { class: "files-selection-control" });
    const input = el("input", {
      type: "checkbox",
      class: "files-archive-entry-select",
      "data-testid": `files-archive-select-${winId}-${String(index)}`,
      "data-archive-select": "true",
      "data-archive-selectable": String(selectable),
      // naslo-9o28c: the row-click/ctrl/shift gestures mutate THE selection
      // map directly — the checkbox reads its checked state back from the
      // same map through this path key (one source of truth, two inputs).
      "data-archive-path": wirePath,
      "aria-label": `${t("files.archive.select.aria")} ${entry.name}`,
      title: selectable ? t("files.archive.select.aria") : t("files.archive.select.unavailable"),
    }) as HTMLInputElement;
    input.checked = archiveSelection.has(wirePath);
    input.disabled = !selectable || archiveBusy || !canUseDirectoryActions();
    input.addEventListener("click", (ev) => ev.stopPropagation());
    input.addEventListener("change", () => {
      if (input.checked && selectable) archiveSelection.set(wirePath, entry);
      else archiveSelection.delete(wirePath);
      renderArchiveControls();
      // naslo-tijz: the write bar's verbs scope off the same selection.
      renderWriteControls();
    });
    control.append(input);
    return control;
  }

  /* --- direct selection & context menu (naslo-9o28c) ----------------------
   * The checkbox stays the precise pointer for accessibility, but rows and
   * grid cards now answer the Finder gestures too: a plain click selects
   * (exclusively), Ctrl/meta toggles, Shift takes the range from the last
   * anchor, right-click opens the verb menu over the current selection.
   * All verbs delegate to the SAME handlers the write bar uses — no second
   * implementation of the semantics. Directory rows keep single-click
   * navigation (the primary browsing gesture, pinned by e2e); the menu
   * covers their selection-scoped verbs instead. */

  function isSelectable(entry: FileEntry): boolean {
    return typeof entry.objectToken === "string" && entry.objectToken !== "";
  }

  function wirePathOf(entry: FileEntry): string {
    return displayToWirePath(joinDisplayPath(currentPath, entry.name));
  }

  function syncSelection(): void {
    renderArchiveControls();
    renderWriteControls();
  }

  function selectOnly(index: number): void {
    const entry = viewEntries[index];
    if (entry === undefined || !isSelectable(entry)) return;
    archiveSelection.clear();
    archiveSelection.set(wirePathOf(entry), entry);
    lastSelectedIndex = index;
    syncSelection();
  }

  function toggleSelect(index: number): void {
    const entry = viewEntries[index];
    if (entry === undefined || !isSelectable(entry)) return;
    const wirePath = wirePathOf(entry);
    if (archiveSelection.has(wirePath)) archiveSelection.delete(wirePath);
    else archiveSelection.set(wirePath, entry);
    lastSelectedIndex = index;
    syncSelection();
  }

  function rangeSelect(index: number): void {
    if (lastSelectedIndex === null) {
      selectOnly(index);
      return;
    }
    const from = Math.min(lastSelectedIndex, index);
    const to = Math.max(lastSelectedIndex, index);
    archiveSelection.clear();
    // 范围的两侧索引是可见集索引(naslo-btdnk):Shift 范围随过滤集走。
    for (let i = from; i <= to; i += 1) {
      const entry = viewEntries[i];
      if (entry !== undefined && isSelectable(entry)) archiveSelection.set(wirePathOf(entry), entry);
    }
    syncSelection();
  }

  function selectAllEntries(): void {
    archiveSelection.clear();
    // Ctrl+A 与全选钮同语义:当前可见集(naslo-btdnk)。
    for (const entry of viewEntries) {
      if (isSelectable(entry)) archiveSelection.set(wirePathOf(entry), entry);
    }
    syncSelection();
  }

  /** One row/grid-card pointer contract: modifiers choose the selection
   * gesture; affordances (checkbox, buttons) keep their own handlers via
   * the closest() guard. Returns true when the click was consumed as a
   * selection gesture (callers skip their own open/navigation then). */
  function handleEntryClick(event: MouseEvent, index: number): boolean {
    if (event.target instanceof Element &&
        event.target.closest("button, label, input, a") !== null) return false;
    if (event.shiftKey) rangeSelect(index);
    else if (event.ctrlKey || event.metaKey) toggleSelect(index);
    else selectOnly(index);
    return true;
  }

  /** One row/grid-card keyboard contract (naslo-9o28c): the row becomes
   * Tab-reachable, Enter opens (dirs navigate), F2 renames a single
   * selection, Delete runs the delete flow, Menu/Shift+F10 opens the verb
   * menu, ArrowUp/Down walk rows — the keyboard parity the checkbox-only
   * era never had. */
  function attachEntryKeyboard(element: HTMLElement, entry: FileEntry, index: number): void {
    element.tabIndex = 0;
    element.addEventListener("keydown", (event: KeyboardEvent) => {
      if (event.key === "Enter" && !event.ctrlKey && !event.metaKey && !event.altKey) {
        if (entry.isDir) {
          event.preventDefault();
          if (canUseDirectoryActions()) navigateTo(joinDisplayPath(currentPath, entry.name));
        } else {
          event.preventDefault();
          if (canUseDirectoryActions()) openEntry(entry);
        }
        return;
      }
      if ((event.key === "F2") && canUseDirectoryActions()) {
        event.preventDefault();
        if (archiveSelection.size === 1) void runRename();
        else if (isSelectable(entry)) {
          selectOnly(index);
          void runRename();
        }
        return;
      }
      if ((event.key === "Delete") && canUseDirectoryActions()) {
        event.preventDefault();
        if (isSelectable(entry) && !archiveSelection.has(wirePathOf(entry))) selectOnly(index);
        void runDelete();
        return;
      }
      if ((event.key === "ContextMenu" || (event.key === "F10" && event.shiftKey))) {
        event.preventDefault();
        const rect = element.getBoundingClientRect();
        openContextMenuAt(
          rect.left + rect.width / 2,
          rect.top + rect.height / 2,
          entry,
          index,
        );
        return;
      }
      if (event.key === "ArrowDown" || event.key === "ArrowUp") {
        event.preventDefault();
        const next = element.parentElement?.children[index + (event.key === "ArrowDown" ? 1 : -1)];
        if (next instanceof HTMLElement) next.focus();
      }
    });
  }

  /* --- drag & drop (naslo-w8r0v) -------------------------------------------
   * 外部拖入(上传)与内部条目拖动(移动)按 dataTransfer.types 互斥:
   * 内部拖动只带 NASLO_INTERNAL_DRAG_MIME,OS 文件只带 "Files"(见
   * dragdrop.dropFlowOf)。内部移动的裁决全部出自 dragdrop.planInternalDrop
   * (纯函数);本文件只是 DOM 薄胶水:dragstart 打标、dragover 可供态、
   * drop 走既有 move 提交管线(moveFileEntry 单发 / submitWriteBatch 批,
   * 跨根携 dstRootId 走 202 Operation 面——与 move 对话框同一管线)。dom
   * 拖事件不进单元测试(薄胶水),纯逻辑全部钉在 dragdrop.test.ts。
   *
   * 与既有语义共存:dragstart 只在条目可选(isSelectable)时打标;未选中
   * 条目先选中再拖(fork 行为),已选中条目的选区与 anchor 原样保留;
   * 过滤激活时被隐藏的条目不进拖动集(naslo-btdnk:语义随可见集走);
   * naslo-s5747 悬浮操作条不是拖放目标,dragover 高亮类只落在行/卡片/
   * 面包屑/根导航与 listing 表面上。 */

  const DROP_TARGET_CLASS = "is-drop-target";
  const DROP_SURFACE_CLASS = "is-drop-surface";
  /** dragenter/dragleave 抖动防护:在子元素之间移动会成对触发,只有
   * 每元素计数从 >0 归 0 才真正清理高亮(relatedTarget 判定在跨
   * shadow/虚拟行场景不可靠,计数是稳的)。 */
  const dragDepth = new WeakMap<HTMLElement, number>();

  /** 拖动集 = 当前选区 ∩ 当前可见集(naslo-btdnk):被过滤隐藏的条目
   * 不参与拖动,即使它仍留在选区映射里。 */
  function dragItemsFromSelection(): InternalDragItem[] {
    const visible = new Set(viewEntries.map((entry) => wirePathOf(entry)));
    const items: InternalDragItem[] = [];
    for (const [wirePath, entry] of archiveSelection) {
      if (!visible.has(wirePath)) continue;
      items.push({ path: wirePath, name: entry.name, isDir: entry.isDir });
    }
    return items;
  }

  function onEntryDragStart(event: DragEvent, entry: FileEntry, index: number): void {
    setActiveInternalDrag(null);
    if (event.dataTransfer === null || !canUseDirectoryActions() || !isSelectable(entry)) {
      event.preventDefault();
      return;
    }
    // 未选中条目先选中再拖(fork 行为);已选中条目不动选区与 anchor。
    const wirePath = wirePathOf(entry);
    if (!archiveSelection.has(wirePath)) selectOnly(index);
    const items = dragItemsFromSelection();
    if (items.length === 0) {
      event.preventDefault();
      return;
    }
    const payload: InternalDragPayload = { rootId, items };
    setActiveInternalDrag(payload);
    event.dataTransfer.setData(NASLO_INTERNAL_DRAG_MIME, encodeInternalDragPayload(payload));
    event.dataTransfer.effectAllowed = "move";
  }

  function onEntryDragEnd(): void {
    setActiveInternalDrag(null);
    clearDragHighlights();
  }

  /** 行/卡片的拖动源(仅可选条目):dragstart 携内部 MIME + 当前选区。 */
  function attachEntryDrag(element: HTMLElement, entry: FileEntry, index: number): void {
    if (!isSelectable(entry)) return;
    element.draggable = true;
    element.addEventListener("dragstart", (ev) => onEntryDragStart(ev, entry, index));
    element.addEventListener("dragend", onEntryDragEnd);
  }

  function clearDragHighlights(): void {
    for (const node of box.querySelectorAll<HTMLElement>(`.${DROP_TARGET_CLASS}, .${DROP_SURFACE_CLASS}`)) {
      node.classList.remove(DROP_TARGET_CLASS, DROP_SURFACE_CLASS);
      dragDepth.delete(node);
    }
  }

  function trackDragEnterLeave(
    element: HTMLElement,
    event: DragEvent,
    onEnter: () => void,
    onLeave: () => void,
  ): void {
    if (event.type === "dragenter") {
      const depth = (dragDepth.get(element) ?? 0) + 1;
      dragDepth.set(element, depth);
      if (depth === 1) onEnter();
    } else if (event.type === "dragleave") {
      const depth = (dragDepth.get(element) ?? 0) - 1;
      if (depth <= 0) {
        dragDepth.delete(element);
        onLeave();
      } else {
        dragDepth.set(element, depth);
      }
    }
  }

  /** 一个内部拖放目标的统一装配:目标 ref 由工厂闭包给出(目录行 = 该
   * 目录、面包屑 = 该层、根导航 = 该根的 "/")。裁决以 dragdrop 为准:
   * 可执行(move/crossRoot)目标高亮 + 接受 drop;typed 拒绝(SAME_DIR/
   * INTO_SUBTREE)接受 drop 但不高亮,落点 toast 逐字说明(对齐 fork:
   * 允许松手、由提示解释);繁忙/无活动目标不接 drop(浏览器原生
   * no-drop 光标)。 */
  function attachInternalDropTarget(element: HTMLElement, targetFactory: () => DropTargetRef | null): void {
    const planFor = (): InternalMovePlan | null => {
      const target = targetFactory();
      const active = activeInternalDragPayload();
      if (target === null || active === null || !canUseDirectoryActions() || writeBusy) return null;
      return planInternalDrop(active, target);
    };
    const actionable = (plan: InternalMovePlan | null): boolean =>
      plan !== null && (plan.action === "move" || plan.action === "crossRoot");
    element.addEventListener("dragenter", (ev) => {
      if (dropFlowOf(ev.dataTransfer?.types ?? []) !== "internal") return;
      const plan = planFor();
      if (plan === null) return;
      ev.preventDefault();
      const highlight = actionable(plan);
      trackDragEnterLeave(element, ev,
        () => { if (highlight) element.classList.add(DROP_TARGET_CLASS); },
        () => {});
    });
    element.addEventListener("dragover", (ev) => {
      if (ev.dataTransfer === null) return;
      if (dropFlowOf(ev.dataTransfer.types) !== "internal") return;
      const plan = planFor();
      if (plan === null) return;
      // 可执行与 typed 拒绝都接受 drop(拒绝的说明在落点 toast);繁忙
      // 时不 preventDefault,浏览器原生呈现 no-drop。
      ev.preventDefault();
      ev.stopPropagation();
      ev.dataTransfer.dropEffect = "move";
    });
    element.addEventListener("dragleave", (ev) => {
      if (dropFlowOf(ev.dataTransfer?.types ?? []) !== "internal") return;
      trackDragEnterLeave(element, ev, () => {}, () => element.classList.remove(DROP_TARGET_CLASS));
    });
    element.addEventListener("drop", (ev) => {
      clearDragHighlights();
      if (dropFlowOf(ev.dataTransfer?.types ?? []) !== "internal") return;
      const plan = planFor();
      if (plan === null) return;
      ev.preventDefault();
      ev.stopPropagation();
      actInternalMovePlan(plan);
    });
  }

  /** Executes one planned internal move: same-root → the existing move
   * verbs; cross-root → the same verbs with dstRootId (the 202 Operation
   * face the move dialog drives — driven directly because a drag can
   * cross windows and the dialog would move its OWN window's selection);
   * typed refusals → verbatim toasts; "none" swallows. */
  function actInternalMovePlan(plan: InternalMovePlan): void {
    if (plan.action === "move") {
      void runDragMove(plan.items, undefined);
      return;
    }
    if (plan.action === "crossRoot") {
      void runDragMove(plan.items, { rootId: plan.rootId });
      return;
    }
    if (plan.action === "refused") {
      notify(t(plan.code === "SAME_DIR" ? "files.drag.sameDir" : "files.drag.intoSelf"), { kind: "error" });
    }
    // "none": the current directory's own surface — swallow silently.
  }

  /** The drop's move submission, riding THE write-bar pipeline: single
   * item = moveFileEntry (200 sync same-root / 202 Operation with
   * dstRootId), multi = submitWriteBatch files.move (202 + per-item
   * verdicts); the transfer-panel mirror, writeBusy single-flight and
   * UNCERTAIN legs are the existing machinery, not a second
   * implementation. `crossRoot` (from planInternalDrop) supplies the
   * destination root — src/dst stay in the SOURCE root's vocabulary
   * exactly as the move dialog's cross-root leg sends them. */
  async function runDragMove(
    items: Array<{ src: string; dst: string }>,
    crossRoot?: { rootId: string },
  ): Promise<void> {
    if (writeBusy || !canUseDirectoryActions() || items.length === 0) return;
    const verb = t("files.write.move");
    const first = items[0];
    if (first === undefined) return;
    const targetDirWire = parentDirWire(first.dst);
    const bridge: OperationTransferBridge = {
      kind: "move",
      fileName: items.length === 1
        ? (first.dst.split("/").pop() ?? first.src)
        : t("transfer.operation.items").replace("{count}", String(items.length)),
      targetPath: wireToDisplayPath(targetDirWire),
    };
    writeBusy = true;
    writeFailure = null;
    writeStatusText = t("files.write.status.submitting").replace("{verb}", verb);
    writeStatusFinal = false;
    renderWriteControls();
    const ac = new AbortController();
    writeSubmitAbort = ac;
    try {
      if (items.length === 1) {
        const result = await moveFileEntry(
          {
            rootId,
            src: first.src,
            dst: first.dst,
            ...(crossRoot !== undefined ? { dstRootId: crossRoot.rootId } : {}),
          },
          { signal: ac.signal },
        );
        if (isWriteOperationAccepted(result)) {
          await finishAcceptedWriteOperation(result, verb, bridge);
        } else {
          writeSucceed(verb);
        }
        return;
      }
      await submitWriteBatch("files.move", items, crossRoot?.rootId, bridge);
    } catch (error) {
      writeRefused(error);
    } finally {
      if (writeSubmitAbort === ac) writeSubmitAbort = null;
    }
  }

  /** 外部文件拖入的 listing 表面(list / grid / 空态 / 过滤空态):拖入
   * 即上传到当前目录。内部拖动不触发本表面(dragover 不 preventDefault,
   * drop 也按 flow 拒收),互斥由 dropFlowOf 保证。 */
  function attachExternalDropSurface(surface: HTMLElement): void {
    surface.addEventListener("dragenter", (ev) => {
      if (dropFlowOf(ev.dataTransfer?.types ?? []) !== "external") return;
      if (!canUseDirectoryActions()) return;
      ev.preventDefault();
      trackDragEnterLeave(surface, ev,
        () => surface.classList.add(DROP_SURFACE_CLASS),
        () => {});
    });
    surface.addEventListener("dragover", (ev) => {
      if (ev.dataTransfer === null) return;
      if (dropFlowOf(ev.dataTransfer.types) !== "external") return;
      if (!canUseDirectoryActions()) return;
      ev.preventDefault();
      ev.stopPropagation();
      ev.dataTransfer.dropEffect = "copy";
      surface.classList.add(DROP_SURFACE_CLASS);
    });
    surface.addEventListener("dragleave", (ev) => {
      if (dropFlowOf(ev.dataTransfer?.types ?? []) !== "external") return;
      trackDragEnterLeave(surface, ev, () => {}, () => surface.classList.remove(DROP_SURFACE_CLASS));
    });
    surface.addEventListener("drop", (ev) => {
      clearDragHighlights();
      if (ev.dataTransfer === null) return;
      if (dropFlowOf(ev.dataTransfer.types) !== "external") return;
      ev.preventDefault();
      ev.stopPropagation();
      void startExternalDropUploads(ev.dataTransfer);
    });
  }

  /** Collects a dropped tree and enqueues its uploads. webkitGetAsEntry
   * 的收割必须发生在 drop 事件内(条目随事件失效),读取是异步的;目录
   * 读取按 readEntries 空批契约循环(Chrome ~100 截断,dragdrop.walkDropTree)。
   * mkdir 时序(票面核查结论):tus 会话可以对不存在的嵌套路径创建,但
   * 发布腿在父目录缺席时 typed SCHEMA_INVALID 拒绝(upload_service.go),
   * mkdir 单层、占名 ALREADY_EXISTS(write_ops.go Mkdir)→ 先整树逐级
   * mkdir(ALREADY_EXISTS = 已存在跳过),再逐文件 tus 上传。mkdir 失败
   * typed 逐字上报且不入队必败上传;读取失败逐条 toast,不静默吞。 */
  async function startExternalDropUploads(dataTransfer: DataTransfer): Promise<void> {
    if (rootId === "" || !canUseDirectoryActions()) return;
    const tree = emptyDropTree();
    const entries = harvestDropEntries(dataTransfer.items);
    if (entries !== null) {
      for (const entry of entries) {
        await walkDropTree(entry, entry.name, tree);
      }
    } else {
      // entries API 缺席的引擎:退回平铺 dataTransfer.files(结构丢失是
      // 该引擎的事实,不虚构目录)。
      for (const f of Array.from(dataTransfer.files)) {
        tree.files.push({ file: f, relPath: f.name });
      }
    }
    await submitUploadTree(tree);
  }

  /** 一棵已收集的上传树 → mkdir 先行 + 逐文件入队(naslo-398yo:外部拖入
   * 与文件夹选择器共用这一条提交腿;两种入口只在"树是怎么收集的"上不
   * 同)。mkdir 失败 typed 逐字上报且不入队必败上传。 */
  async function submitUploadTree(tree: DropTreeResult): Promise<void> {
    for (const failure of tree.errors) {
      notify(
        t("files.drop.readFailed").replace("{path}", failure.path).replace("{message}", failure.message),
        { kind: "error" },
      );
    }
    if (tree.files.length === 0 && tree.dirs.length === 0) return;
    const mkdirPlan = collectMkdirDirs(
      displayToWirePath(currentPath),
      tree.files.map((dropped) => dropped.relPath),
      tree.dirs,
    );
    try {
      await ensureDropDirs(rootId, mkdirPlan);
    } catch (err: unknown) {
      notify(formatRefusal(fileErrorCode(err), fileErrorMessage(err)), { kind: "error" });
      return;
    }
    for (const dropped of tree.files) {
      enqueueDropUpload(dropped.file, rootId, currentPath, dropped.relPath, []);
    }
  }

  /** The context-menu opener keyed by client coordinates (the keyboard's
   * Menu key has no pointer event — the row's center stands in). Same
   * selection-joining rule as the pointer path. */
  function openContextMenuAt(clientX: number, clientY: number, entry: FileEntry, index: number): void {
    if (!canUseDirectoryActions() || archiveBusy) return;
    const wirePath = wirePathOf(entry);
    if (!archiveSelection.has(wirePath) && isSelectable(entry)) {
      archiveSelection.clear();
      archiveSelection.set(wirePath, entry);
      lastSelectedIndex = index;
      syncSelection();
    }
    const items = buildContextMenuItems(entry);
    if (items.length > 0) contextMenu.open(clientX, clientY, items);
  }
  function openContextMenuFor(event: MouseEvent, entry: FileEntry, index: number): void {
    if (!canUseDirectoryActions() || archiveBusy) return;
    event.preventDefault();
    const wirePath = wirePathOf(entry);
    if (!archiveSelection.has(wirePath)) {
      if (!event.shiftKey && !event.ctrlKey && !event.metaKey) {
        archiveSelection.clear();
        if (isSelectable(entry)) archiveSelection.set(wirePath, entry);
        lastSelectedIndex = index;
        syncSelection();
      }
    }
    const items = buildContextMenuItems(entry);
    if (items.length > 0) contextMenu.open(event.clientX, event.clientY, items);
  }

  function buildContextMenuItems(entry: FileEntry): readonly ContextMenuItem[] {
    const selected = selectedWriteEntries();
    const single = selected.length === 1 ? selected[0] : undefined;
    const dirPath = joinDisplayPath(currentPath, entry.name);
    const format = entry.isDir ? null : previewFormatOf(entry.name, caps);
    const items: ContextMenuItem[] = [];
    const add = (item: ContextMenuItem): void => {
      items.push(item);
    };
    if (entry.isDir) {
      add({ label: t("files.menu.open"), iconName: "folder-open", onSelect: () => navigateTo(dirPath) });
    } else {
      add({ label: t("files.menu.open"), iconName: "file", onSelect: () => openEntry(entry) });
      if (format !== null) {
        add({ label: t("files.menu.preview"), iconName: "eye", onSelect: () => openPreview(entry) });
      }
      add({ label: t("files.menu.download"), iconName: "download", onSelect: () => enqueueDownload(rootId, currentPath, entry) });
    }
    add({
      label: t("files.menu.rename"),
      iconName: "pencil",
      disabled: single === undefined,
      onSelect: () => {
        if (single === undefined) return;
        void runRename();
      },
    });
    add({
      label: t("files.menu.move"),
      iconName: "folder-input",
      disabled: selected.length === 0,
      onSelect: () => openWriteDialog("move"),
    });
    add({
      label: t("files.menu.copy"),
      iconName: "copy",
      disabled: selected.length === 0,
      onSelect: () => openWriteDialog("copy"),
    });
    // Clipboard trio (naslo-g30og): the desktop Cut/Copy/Paste vocabulary
    // beside the explicit-destination verbs — same-root only; cross-root
    // keeps the destination dialogs above.
    add({
      label: t("files.menu.clipboardCut"),
      iconName: "scissors",
      disabled: selected.length === 0,
      onSelect: () => copySelectionToClipboard("cut"),
    });
    add({
      label: t("files.menu.clipboardCopy"),
      iconName: "copy",
      disabled: selected.length === 0,
      onSelect: () => copySelectionToClipboard("copy"),
    });
    if (entry.isDir) {
      add({ label: t("files.menu.share"), iconName: "share", onSelect: () => {
        void openShareDialog({ rootId, dirPath: displayToWirePath(dirPath), dirName: entry.name });
      } });
    }
    if (!entry.isDir && isArchiveEntry(entry.name) && caps !== null && caps.extract) {
      add({ label: t("files.menu.extract"), iconName: "file-archive", onSelect: () => { void runExtract(entry); } });
    }
    if (archiveSelection.size > 0 && canUseDirectoryActions()) {
      add({ label: t("files.menu.archive"), iconName: "external-link", onSelect: () => openArchiveDialog() });
    }
    // 属性(naslo-s5747):单对象 stat 面——恰好一个目标时可用。目标取
    // 当前唯一选中项;右键在未选中的条目上时(例如无 token 的目录,选择
    // 模型装不下它)以该条目为目标;多选时禁用。
    const propertiesTarget = selected.length === 0 ? entry : single?.entry;
    add({
      label: t("files.menu.properties"),
      iconName: "info",
      disabled: propertiesTarget === undefined,
      onSelect: () => {
        if (propertiesTarget === undefined) return;
        openProperties(propertiesTarget);
      },
    });
    // 删除(35lga 裁决票 C):默认动词=回收站流,全角色可见(解析面
    // trash/folders 已是会话门逐主体读,非管理员对无授权空间拿到 typed
    // 403 如实呈现)。目录提交入口(naslo-7wqby):右键未选中的目录
    // (properties 同款裁决)以该目录为目标——目录没有 token,选择模型
    // 装不下它,禁用即目录永无删除。可恢复动词,不再 danger 着色。
    const trashDirTarget = selected.length === 0 && entry.isDir
      ? { wirePath: wirePathOf(entry) }
      : undefined;
    add({
      label: t("files.menu.delete"),
      iconName: "trash",
      disabled: selected.length === 0 && trashDirTarget === undefined,
      onSelect: () => void runDelete(trashDirTarget),
    });
    // 永久删除(次级动词,danger):选择集驱动的显式破坏性动词——回收站
    // 不收,唯一门是 runDeleteForever 的 strong confirm 逐字重 typing。
    add({
      label: t("files.menu.deleteForever"),
      iconName: "trash",
      danger: true,
      disabled: selected.length === 0,
      onSelect: () => void runDeleteForever(),
    });
    return items;
  }

  /** Archive-suffix probe for the extract verb (naslo-vkvt's zip/tar.gz/tar
   * family — the same vocabulary the backend accepts; anything else never
   * sees the entry). */
  function isArchiveEntry(name: string): boolean {
    const lower = name.toLowerCase();
    return lower.endsWith(".zip") || lower.endsWith(".tar.gz") || lower.endsWith(".tar");
  }

  /** 解压到当前文件夹(naslo-d9x.9 backend face + naslo-9o28c client):the
   * destination defaults to the directory being viewed; the three-state
   * settlement renders through the write-status channels (succeeded/done
   * line, FAILED → refusal box with the server's own rows, UNCERTAIN →
   * honest unconfirmed copy that never claims success). */
  async function runExtract(entry: FileEntry): Promise<void> {
    if (writeBusy || !canUseDirectoryActions()) return;
    writeBusy = true;
    writeFailure = null;
    writeStatusText = t("files.extract.status.running");
    writeStatusFinal = false;
    renderWriteControls();
    const ac = new AbortController();
    writeSubmitAbort = ac;
    try {
      const result = await extractArchive(
        {
          rootId,
          path: displayToWirePath(joinDisplayPath(currentPath, entry.name)),
          destRootId: rootId,
          destDir: displayToWirePath(currentPath),
        },
        { signal: ac.signal },
      );
      writeBusy = false;
      if (result.state === "SUCCEEDED") {
        writeStatusText = t("files.extract.status.done")
          .replace("{done}", String(result.done))
          .replace("{total}", String(result.total));
        writeStatusFinal = true;
      } else if (result.state === "UNCERTAIN") {
        writeStatusText = t("files.extract.status.uncertain")
          .replace("{done}", String(result.done))
          .replace("{total}", String(result.total));
        writeStatusFinal = true;
      } else {
        // FAILED: the server's own failure rows/errors verbatim (UIP) —
        // a synthesized "something went wrong" would hide the evidence.
        const detail = [
          ...(result.errors ?? []),
          ...(result.failures ?? []).slice(0, 5).map((f) => `${f.entry}: ${f.reason}`),
        ].join("; ");
        writeFailure = {
          code: "EXTRACT_FAILED",
          message: t("files.extract.refused")
            .replace("{failed}", String(result.failed))
            .replace("{total}", String(result.total)) + (detail !== "" ? ` — ${detail}` : ""),
        };
      }
      archiveSelection.clear();
      renderWriteControls();
      void load(true);
    } catch (error) {
      writeRefused(error);
    } finally {
      if (writeSubmitAbort === ac) writeSubmitAbort = null;
    }
  }

  /* --- write plane handlers (naslo-tijz, internal/api/files_write.go) ------
   * Synchronous verbs answer 200 with the post-effect observation; the
   * batch face answers 202 with an accepted Operation whose row is the
   * only truth (the UI never upgrades "accepted" to "done"). A DANGEROUS
   * delete batch parks queued until the explicit confirm act. */

  function writeJoinWire(dir: string, name: string): string {
    return dir === "" ? name : `${dir}/${name}`;
  }

  /** Parent directory of a root-relative wire path ("" = the root itself):
   * the inverse of writeJoinWire — used by the paste verb's same-directory
   * pre-guard. */
  function wireParentDir(wirePath: string): string {
    const idx = wirePath.lastIndexOf("/");
    return idx === -1 ? "" : wirePath.slice(0, idx);
  }

  function selectedWriteEntries(): Array<{ wirePath: string; entry: FileEntry }> {
    return Array.from(archiveSelection.entries()).map(([wirePath, entry]) => ({ wirePath, entry }));
  }

  function renderWriteControls(): void {
    const selected = archiveSelection.size;
    const enabled = canUseDirectoryActions() && !writeBusy && !archiveBusy;
    newFolderBtn.disabled = !enabled;
    newFileBtn.disabled = !enabled;
    renameBtn.disabled = !enabled || selected !== 1;
    deleteBtn.disabled = !enabled || selected === 0;
    moveBtn.disabled = !enabled || selected === 0;
    copyBtn.disabled = !enabled || selected === 0;
    deleteForeverBtn.disabled = !enabled || selected === 0;
    writeSelectedCount.textContent = t("files.selection.count").replace("{count}", String(selected));
    // naslo-9o28c: 悬浮操作条不进文档面——全屏文档(编辑器/查看器)打开时
    // 收起(选择保留,关闭文档后条随选择回来),否则条悬浮在编辑器正文上,
    // 正文下半部的点击全被截走(e2e doc-edit 实证)。
    writeBar.hidden = docCtl !== null ||
      (selected === 0 && !writeBusy && writeStatusText === "");
    // Same naslo-ndr9.c announcement strategy as the archive flow:
    // progress copy on the non-live line, terminal/error copy on the
    // polite live one.
    writeProgressLine.textContent = writeStatusFinal ? "" : writeStatusText;
    const liveText = writeStatusFinal ? writeStatusText : "";
    if (writeLive.textContent !== liveText) writeLive.textContent = liveText;
    writeStatus.replaceChildren(writeProgressLine, writeLive);
    if (writeFailure !== null) {
      writeStatus.append(renderErrorBox(`files-write-error-${winId}`, writeFailure, {
        rootClass: "files-refusal",
        rootRole: "alert",
        // An uncertain batch submission keeps its retry verb: the retry
        // reuses the same request (same idempotency key), never a blind
        // re-dispatch.
        ...(writePendingBatch !== null && writePendingKey !== ""
          ? { retry: () => { void retryWriteBatch(); } }
          : {}),
      }));
    }
    writeStatus.hidden = writeFailure === null && writeStatusText === "";
    for (const input of box.querySelectorAll<HTMLInputElement>("[data-archive-select]")) {
      input.disabled = input.dataset["archiveSelectable"] !== "true" || writeBusy ||
        archiveBusy || !canUseDirectoryActions();
    }
  }

  function writeSucceed(verb: string): void {
    writeBusy = false;
    writeStatusText = t("files.write.status.done").replace("{verb}", verb);
    writeStatusFinal = true;
    renderWriteControls();
    archiveSelection.clear();
    void load(true);
  }

  function writeRefused(error: unknown): void {
    writeFailure = fileRefusalOf(error);
    writeBusy = false;
    renderWriteControls();
  }

  async function runNewFolder(): Promise<void> {
    if (writeBusy || !canUseDirectoryActions()) return;
    const name = await promptDialog({
      titleKey: "files.write.new-folder",
      labelKey: "files.write.folder-name.label",
      placeholder: t("files.write.folder-name.placeholder"),
    });
    if (name === null) return;
    const trimmed = name.trim();
    if (trimmed === "") return;
    const verb = t("files.write.new-folder");
    writeBusy = true;
    writeFailure = null;
    writeStatusText = t("files.write.status.creating");
    writeStatusFinal = false;
    renderWriteControls();
    const ac = new AbortController();
    writeSubmitAbort = ac;
    try {
      await createFileDirectory(
        { rootId, path: writeJoinWire(displayToWirePath(currentPath), trimmed) },
        { signal: ac.signal },
      );
      writeSucceed(verb);
    } catch (error) {
      writeRefused(error);
    } finally {
      if (writeSubmitAbort === ac) writeSubmitAbort = null;
    }
  }

  async function runNewFile(): Promise<void> {
    if (writeBusy || !canUseDirectoryActions()) return;
    const name = await promptDialog({
      titleKey: "files.write.new-file",
      labelKey: "files.write.file-name.label",
      placeholder: t("files.write.file-name.placeholder"),
    });
    if (name === null) return;
    const trimmed = name.trim();
    if (trimmed === "") return;
    const verb = t("files.write.new-file");
    writeBusy = true;
    writeFailure = null;
    writeStatusText = t("files.write.status.creating");
    writeStatusFinal = false;
    renderWriteControls();
    const ac = new AbortController();
    writeSubmitAbort = ac;
    try {
      await createEmptyFile(
        { rootId, path: writeJoinWire(displayToWirePath(currentPath), trimmed) },
        { signal: ac.signal },
      );
      writeSucceed(verb);
    } catch (error) {
      writeRefused(error);
    } finally {
      if (writeSubmitAbort === ac) writeSubmitAbort = null;
    }
  }

  async function runRename(): Promise<void> {
    if (writeBusy || !canUseDirectoryActions()) return;
    const selected = selectedWriteEntries();
    if (selected.length !== 1) return;
    const target = selected[0];
    if (target === undefined) return;
    const verb = t("files.write.rename");
    const name = await promptDialog({
      titleKey: "files.write.rename",
      labelKey: "files.write.rename.label",
      placeholder: t("files.write.rename.placeholder"),
      initialValue: target.entry.name,
    });
    if (name === null) return;
    const trimmed = name.trim();
    if (trimmed === "" || trimmed === target.entry.name) return;
    const parent = wireParentPath(target.wirePath);
    writeBusy = true;
    writeFailure = null;
    writeStatusText = t("files.write.status.renaming");
    writeStatusFinal = false;
    renderWriteControls();
    const ac = new AbortController();
    writeSubmitAbort = ac;
    try {
      await renameFileEntry(
        {
          rootId,
          src: target.wirePath,
          dst: writeJoinWire(parent, trimmed),
          ...(target.entry.objectToken !== undefined ? { objectToken: target.entry.objectToken } : {}),
        },
        { signal: ac.signal },
      );
      writeSucceed(verb);
    } catch (error) {
      writeRefused(error);
    } finally {
      if (writeSubmitAbort === ac) writeSubmitAbort = null;
    }
  }

  /** 永久删除(35lga 裁决票 C):显式次级动词——删除的默认语义已是回收
   * 站流,只有这里直接销毁。唯一的门是 confirm.ts strong 档逐字重 typing
   * (runTrashPurge 样板):单选重输对象名(产品数据逐字,永不过目录),
   * 多选无单一对象名可输,沿用清空回收站的产品词 naslo。提交腿保留原
   * 语义:单选同步 DELETE;多选 files.delete 批(DANGEROUS 行先确认再
   * 观察到终态)。 */
  async function runDeleteForever(): Promise<void> {
    if (writeBusy || !canUseDirectoryActions()) return;
    const selected = selectedWriteEntries();
    if (selected.length === 0) return;
    const verb = t("files.write.deleteForever");
    const ok = await confirmDialog({
      tier: "strong",
      titleKey: "files.write.deleteForever.confirmTitle",
      message:
        selected.length === 1
          ? t("files.write.deleteForever.confirm.one").replace("{name}", selected[0]?.entry.name ?? "")
          : t("files.write.deleteForever.confirm.many").replace("{count}", String(selected.length)),
      resourceName: selected.length === 1 ? selected[0]?.entry.name ?? "" : "naslo",
    });
    if (!ok) return;
    writeBusy = true;
    writeFailure = null;
    writeStatusText = t("files.write.status.deleting");
    writeStatusFinal = false;
    renderWriteControls();
    const ac = new AbortController();
    writeSubmitAbort = ac;
    try {
      const single = selected.length === 1 ? selected[0] : undefined;
      if (single !== undefined) {
        await deleteFileEntry(
          {
            rootId,
            path: single.wirePath,
            ...(single.entry.objectToken !== undefined ? { objectToken: single.entry.objectToken } : {}),
          },
          { signal: ac.signal },
        );
        writeSucceed(verb);
        return;
      }
      // Multi-select: the DANGEROUS batch parks queued until confirmed.
      await submitWriteBatch("files.delete", selected.map((s) => ({ src: s.wirePath })));
    } catch (error) {
      writeRefused(error);
    } finally {
      if (writeSubmitAbort === ac) writeSubmitAbort = null;
    }
  }

  /** The target-line copy key: verb + count with the delete-confirmation
   * singular/plural split. */
  function writeTargetKey(mode: "move" | "copy", count: number):
    | "files.write.move.target.one"
    | "files.write.move.target.many"
    | "files.write.copy.target.one"
    | "files.write.copy.target.many" {
    if (mode === "move") return count === 1 ? "files.write.move.target.one" : "files.write.move.target.many";
    return count === 1 ? "files.write.copy.target.one" : "files.write.copy.target.many";
  }

  /** The Advanced input mirrors the browsed directory. A late listing
   * landing must not clobber active typing (the focused input wins); an
   * explicit navigation (enter / root switch) re-syncs deliberately. */
  function syncWriteDestAdvancedInput(force = false): void {
    if (!force && document.activeElement === writeDestPath) return;
    writeDestPath.value = writeDestDir;
  }

  function openWriteDialog(mode: "move" | "copy"): void {
    if (writeBusy || writeDialogOpen || !canUseDirectoryActions()) return;
    const selected = selectedWriteEntries();
    if (selected.length === 0) return;
    writeDialogMode = mode;
    writeDialogTitle.textContent = t(mode === "move" ? "files.write.move.title" : "files.write.copy.title");
    writeDialogTitle.setAttribute("data-i18n", mode === "move" ? "files.write.move.title" : "files.write.copy.title");
    writeDialogSubmitBtn.textContent = t(mode === "move" ? "files.write.move" : "files.write.copy");
    writeDialogSubmitBtn.setAttribute("data-i18n", mode === "move" ? "files.write.move" : "files.write.copy");
    writeDestRootSelect.replaceChildren(
      ...availableRoots.map((root) => {
        const option = el("option", { value: root.id }, root.name);
        if (root.id === rootId) option.selected = true;
        return option;
      }),
    );
    // Default destination (naslo-s5747): the current root and the
    // directory the operation was launched from — the old prefill of the
    // first selected entry's name is retired; single and multi selections
    // behave alike (dst is always destDir + "/" + source name).
    writeDestRootId = writeDestRootSelect.value !== "" ? writeDestRootSelect.value : rootId;
    writeDestDir = displayToWirePath(currentPath);
    syncWriteDestAdvancedInput();
    if (typeof writeDialog.showModal === "function") writeDialog.showModal();
    else writeDialog.setAttribute("open", "");
    writeDialogOpen = true;
    renderWriteDestBrowser();
    void loadDestBrowser();
    // Focus lands on the browser region's first verb (a directory row when
    // the listing is instant, else the root select while the skeleton is
    // up) — the browser is the dialog's primary surface now.
    const firstControl = writeDestDirList.querySelector<HTMLElement>("button:not([disabled])");
    (firstControl ?? writeDestRootSelect).focus();
  }

  function closeWriteDialog(): void {
    if (writeDialog.open && typeof writeDialog.close === "function") writeDialog.close();
    else writeDialog.removeAttribute("open");
    writeDialogOpen = false;
    // The browser's listing is dialog-local state: stop its request with
    // the dialog (a reopen re-reads the target root's head).
    writeDestBrowserSeq += 1;
    writeDestBrowserAbort?.abort();
    writeDestBrowserAbort = null;
  }

  /** Loads the target root's directory listing for the browser: one head
   * page at the wire's 500 cap — more pages render the honest partial
   * notice, never a fabricated "this is every folder". The listing owns
   * its generation: a stale answer never replaces a newer browser state. */
  const WRITE_DEST_BROWSER_LIMIT = 500;

  async function loadDestBrowser(): Promise<void> {
    const seq = ++writeDestBrowserSeq;
    writeDestBrowserAbort?.abort();
    const ac = new AbortController();
    writeDestBrowserAbort = ac;
    writeDestBrowserLoading = true;
    writeDestBrowserError = null;
    renderWriteDestBrowser();
    try {
      const res = await listFiles(
        { rootId: writeDestRootId, path: writeDestDir, limit: WRITE_DEST_BROWSER_LIMIT },
        { signal: ac.signal },
      );
      if (seq !== writeDestBrowserSeq || !writeDialogOpen) return;
      writeDestBrowserDirs = res.entries.filter((entry) => entry.isDir);
      writeDestBrowserPartial = !res.complete;
      writeDestBrowserLoading = false;
      writeDestBrowserError = null;
    } catch (err: unknown) {
      if (seq !== writeDestBrowserSeq || !writeDialogOpen) return;
      writeDestBrowserDirs = [];
      writeDestBrowserPartial = false;
      writeDestBrowserLoading = false;
      writeDestBrowserError = fileRefusalOf(err);
    }
    renderWriteDestBrowser();
  }

  function enterDestDir(wireDir: string): void {
    if (wireDir === writeDestDir) return;
    writeDestDir = wireDir;
    // Explicit navigation is the deliberate target change: the Advanced
    // input re-syncs even if it holds focus.
    syncWriteDestAdvancedInput(true);
    void loadDestBrowser();
  }

  /** One directory row of the destination browser: 32px row, folder glyph,
   * verbatim name; a click enters the directory. */
  function destDirRow(dir: FileEntry, index: number): HTMLElement {
    const row = el("button", {
      type: "button",
      class: "files-write-dest-dir",
      "data-testid": `files-write-dest-dir-${winId}-${String(index)}`,
    });
    const icon = el("span", { class: "files-write-dest-dir-icon", "aria-hidden": "true" });
    icon.append(functionalIcon("folder", { size: 16 }));
    row.append(icon, el("span", { class: "files-write-dest-dir-name", title: dir.name }, dir.name));
    row.addEventListener("click", () => enterDestDir(writeJoinWire(writeDestDir, dir.name)));
    return row;
  }

  /** Renders the browser region from its state: crumbs (every level
   * clickable, the deepest marked current), directory rows, skeleton while
   * loading, and on a refused listing the typed refusal + retry with the
   * submit verb disabled — 无能力不显示入口: a destination the client
   * cannot observe is not one it may submit into (the Advanced path stays
   * for the rare typed fallback, but the dialog will not pretend a
   * listing it never saw). Also mirrors the browsed directory into the
   * Advanced input and the target line. */
  function renderWriteDestBrowser(): void {
    if (!writeDialogOpen) return;
    syncWriteDestAdvancedInput();
    writeDialogTargetLabel.textContent = t(writeTargetKey(writeDialogMode, selectedWriteEntries().length));
    writeDialogTargetDir.textContent = writeDestDir === "" ? "/" : `/${writeDestDir}`;
    // Crumbs: index 0 is the target root (its friendly name like the
    // sidebar; an unknown root falls back to the id verbatim).
    const crumbs: HTMLElement[] = [];
    const rootName = availableRoots.find((r) => r.id === writeDestRootId)?.name ?? writeDestRootId;
    const rootCrumb = el("button", {
      type: "button",
      class: "files-write-dest-crumb",
      "data-testid": `files-write-dest-crumb-${winId}-0`,
      title: "/",
    }, rootName);
    rootCrumb.addEventListener("click", () => enterDestDir(""));
    crumbs.push(rootCrumb);
    const segments = writeDestDir.split("/").filter((s) => s !== "");
    for (let i = 0; i < segments.length; i += 1) {
      const seg = segments[i];
      if (seg === undefined) break;
      crumbs.push(el("span", { class: "files-write-dest-crumb-sep", "aria-hidden": "true" }, "/"));
      const target = segments.slice(0, i + 1).join("/");
      const crumb = el("button", {
        type: "button",
        class: "files-write-dest-crumb",
        "data-testid": `files-write-dest-crumb-${winId}-${String(i + 1)}`,
        title: `/${target}`,
      }, seg);
      crumb.addEventListener("click", () => enterDestDir(target));
      crumbs.push(crumb);
    }
    crumbs[crumbs.length - 1]?.setAttribute("aria-current", "true");
    writeDestCrumbs.replaceChildren(...crumbs);

    writeDestDirList.replaceChildren();
    if (writeDestBrowserLoading) {
      writeDestDirList.append(skeleton(`files-write-dest-loading-${winId}`, { labelKey: "files.list.loading", rows: 3 }));
    } else if (writeDestBrowserError !== null) {
      writeDestDirList.append(renderErrorBox(`files-write-dest-error-${winId}`, writeDestBrowserError, {
        rootClass: "files-refusal",
        retry: () => { void loadDestBrowser(); },
      }));
    } else if (writeDestBrowserDirs.length === 0) {
      writeDestDirList.append(el("p", {
        class: "files-write-dest-empty",
        "data-testid": `files-write-dest-empty-${winId}`,
        "data-i18n": "files.write.dest-browser.empty",
      }, t("files.write.dest-browser.empty")));
    } else {
      for (let i = 0; i < writeDestBrowserDirs.length; i += 1) {
        const dir = writeDestBrowserDirs[i];
        if (dir === undefined) break;
        writeDestDirList.append(destDirRow(dir, i));
      }
    }
    if (!writeDestBrowserLoading && writeDestBrowserError === null && writeDestBrowserPartial) {
      writeDestDirList.append(el("p", {
        class: "files-write-dest-partial",
        "data-testid": `files-write-dest-partial-${winId}`,
        "data-i18n": "files.write.dest-browser.partial",
      }, t("files.write.dest-browser.partial")));
    }
    // Submit gates on an observed destination: a refused listing disables
    // the verb (retry stays in the box), everything else keeps it live.
    writeDialogSubmitBtn.disabled = writeDestBrowserError !== null;
  }

  async function submitWriteDialog(): Promise<void> {
    if (writeBusy || !writeDialogOpen) return;
    const selected = selectedWriteEntries();
    if (selected.length === 0) return;
    // The Advanced input IS the effective destination directory: browsing
    // keeps it synced; a manual edit overrides the browser (the rare
    // typed fallback). "" is a legal wire path — the target root's "/".
    const destDir = writeDestPath.value.trim();
    const dstRootId = writeDestRootId;
    closeWriteDialog();
    await runMoveCopyWrite(writeDialogMode, selected, destDir, dstRootId);
  }

  /** The one move/copy submission leg shared by the destination-dialog verb
   * and the clipboard paste (naslo-g30og): single-item requests ride the
   * dedicated endpoints (the move endpoint owns the same-root/cross-root
   * split — 200 is the synchronous rename handshake, 202 the accepted
   * Operation), multi-item rides the 202 batch. dst is assembled
   * client-side for every selection size alike (naslo-s5747). */
  async function runMoveCopyWrite(
    mode: "move" | "copy",
    selected: Array<{ wirePath: string; entry: FileEntry }>,
    destDir: string,
    dstRootId: string,
  ): Promise<void> {
    const first = selected[0];
    if (first === undefined) return;
    const items = selected.map((s) => ({
      src: s.wirePath,
      dst: writeJoinWire(destDir, s.entry.name),
    }));
    const bridge: OperationTransferBridge = {
      kind: mode,
      fileName: selected.length === 1
        ? first.entry.name
        : t("transfer.operation.items").replace("{count}", String(selected.length)),
      targetPath: destDir === "" ? "/" : `/${destDir}`,
    };
    writeBusy = true;
    writeFailure = null;
    writeStatusText = t("files.write.status.submitting").replace("{verb}", t(mode === "move" ? "files.write.move" : "files.write.copy"));
    writeStatusFinal = false;
    renderWriteControls();
    const ac = new AbortController();
    writeSubmitAbort = ac;
    try {
      if (mode === "move" && selected.length === 1) {
        const result = await moveFileEntry(
          { rootId, src: first.wirePath, dst: writeJoinWire(destDir, first.entry.name), ...(dstRootId !== rootId ? { dstRootId } : {}) },
          { signal: ac.signal },
        );
        if (isWriteOperationAccepted(result)) {
          await finishAcceptedWriteOperation(result, t("files.write.move"), bridge);
        } else {
          writeSucceed(t("files.write.move"));
        }
        return;
      }
      if (mode === "copy" && selected.length === 1) {
        const accepted = await copyFileEntry(
          { rootId, src: first.wirePath, dst: writeJoinWire(destDir, first.entry.name), ...(dstRootId !== rootId ? { dstRootId } : {}) },
          { signal: ac.signal },
        );
        await finishAcceptedWriteOperation(accepted, t("files.write.copy"), bridge);
        return;
      }
      await submitWriteBatch(mode === "move" ? "files.move" : "files.copy", items, dstRootId, bridge);
    } catch (error) {
      writeRefused(error);
    } finally {
      if (writeSubmitAbort === ac) writeSubmitAbort = null;
    }
  }

  /* --- clipboard verbs (naslo-g30og) ------------------------------------- */

  /** Cut rows project dimmed (the desktop "these are leaving" cue); the
   * class is recomputed on every render because the clipboard is
   * module-scoped and another window may have changed it. */
  function isCutWirePath(wirePath: string): boolean {
    return fileClipboard !== null && fileClipboard.mode === "cut" &&
      fileClipboard.items.some((item) => item.wirePath === wirePath);
  }

  function copySelectionToClipboard(mode: "copy" | "cut"): void {
    if (!canUseDirectoryActions() || writeBusy || archiveBusy) return;
    const selected = selectedWriteEntries();
    if (selected.length === 0) return;
    fileClipboard = { mode, rootId, items: selected };
    notify(t(mode === "copy" ? "files.clipboard.copied" : "files.clipboard.cut")
      .replace("{count}", String(selected.length)), { kind: "info" });
    // Project the cut dim / clear a stale dim. The virtual list owns its
    // rows — render() alone does not rebuild them, refresh() does.
    render();
    virtual.refresh();
  }

  function clipboardPasteReady(): boolean {
    return fileClipboard !== null && fileClipboard.rootId === rootId &&
      fileClipboard.items.length > 0 && canUseDirectoryActions() && !writeBusy && !archiveBusy;
  }

  async function pasteFromClipboard(): Promise<void> {
    if (!clipboardPasteReady()) return;
    const clip = fileClipboard;
    if (clip === null) return;
    const destDir = displayToWirePath(currentPath);
    if (clip.mode === "cut") {
      // Same-directory cut has nothing to do: every src already lives in
      // the paste target (the server would answer the same fact as
      // SAME_DIR). A copy in the same folder is NOT a no-op (duplicate
      // semantics belong to the server) and rides through.
      const allAlreadyHere = clip.items.every((item) => wireParentDir(item.wirePath) === destDir);
      if (allAlreadyHere) {
        notify(t("files.clipboard.alreadyHere"), { kind: "info" });
        fileClipboard = null;
        render();
        virtual.refresh();
        return;
      }
    }
    await runMoveCopyWrite(clip.mode === "cut" ? "move" : "copy", clip.items, destDir, rootId);
    // A landed cut empties the clipboard (a landed copy keeps it — the
    // desktop convention: paste-copy is repeatable, paste-cut is not). A
    // refusal keeps it for a retry.
    if (writeFailure === null && fileClipboard === clip && clip.mode === "cut") {
      fileClipboard = null;
      render();
      virtual.refresh();
    }
  }

  /** Lands one move/copy mirror on the panel's uncertain terminal — only
   * while the row is still unsettled (queued/active). Used by the
   * observation-lost leg and by teardown (naslo-s5747): a settled row
   * (including one the user already re-observed) never regresses. */
  function patchOperationMirrorUncertain(id: string): void {
    const rec = transferStore.getState().list().find((r) => r.id === id);
    if (rec === undefined) return;
    if (rec.state !== "queued" && rec.state !== "active") return;
    transferStore.getState().patch(id, { state: "uncertain" });
  }

  /** 202 leg shared by every batch path: record the accepted row, run the
   * DANGEROUS confirm act when the row parks PENDING, then observe to the
   * terminal row. A move/copy bridge (naslo-s5747) mirrors the Operation
   * into the transfer panel from acceptance on. */
  async function finishAcceptedWriteOperation(accepted: FileOperationAccepted, verb: string, bridge?: OperationTransferBridge): Promise<void> {
    const transferId = bridge !== undefined ? enqueueOperationTransfer(accepted, bridge) : undefined;
    writeStatusText = t("files.write.status.accepted").replace("{verb}", verb);
    writeStatusFinal = false;
    renderWriteControls();
    if (accepted.danger === "DANGEROUS" && accepted.confirm === "PENDING") {
      writeStatusText = t("files.write.status.confirming");
      renderWriteControls();
      try {
        await confirmOperation(accepted.uid);
      } catch (error) {
        writeRefused(error);
        return;
      }
    }
    await observeWriteOperation(accepted.uid, verb, transferId);
  }

  /** Mirrors one accepted move/copy Operation into the transfer panel
   * (naslo-s5747): the row exists from acceptance on, so closing this
   * window can never orphan the only observation surface. The acceptance
   * body's counters seed the row — progress is the Operation's own
   * numbers, synced from poll ticks, never fabricated. */
  function enqueueOperationTransfer(accepted: FileOperationAccepted, bridge: OperationTransferBridge): string {
    const id = transferStore.getState().enqueue({
      kind: bridge.kind,
      rootId,
      path: bridge.targetPath,
      fileName: bridge.fileName,
      totalSize: accepted.progressTotal,
      sent: accepted.progressDone,
      state: operationStateToTransfer(accepted.state) ?? "queued",
      operationUid: accepted.uid,
    });
    operationTransferIds.add(id);
    return id;
  }

  /** One poll tick → the panel mirror (naslo-s5747). Only wire facts land:
   * counters from the row, state through the typed map; an unknown state
   * (drift) leaves the mirror untouched rather than guessing. A mirror the
   * user already removed (ABANDON / dismiss = tracking stopped) is
   * skipped — stopped means stopped. An already-SETTLED mirror
   * (teardown's uncertain verdict, or any terminal) is never overwritten
   * by this window's stale tick — the panel's row is the longer-lived
   * surface and its settled word stands. */
  function syncOperationTransfer(id: string, row: OperationView): void {
    const rec = transferStore.getState().list().find((r) => r.id === id);
    if (rec === undefined) return;
    if (rec.state !== "queued" && rec.state !== "active") return;
    const mapped = operationStateToTransfer(row.state);
    if (mapped === null) return;
    if (mapped === "committed") {
      // Commit gate mirrors the transfer discipline: the full counter is
      // the completed evidence.
      transferStore.getState().patch(id, { state: "committed", sent: row.progressTotal, totalSize: row.progressTotal });
      return;
    }
    if (mapped === "failed") {
      transferStore.getState().patch(id, {
        state: "failed",
        errorCode: row.state,
        errorMessage: row.errorMessage ?? "",
        sent: row.progressDone,
        totalSize: row.progressTotal,
      });
      return;
    }
    if (mapped === "uncertain") {
      // interrupted: an unproven outcome — the uncertain terminal, never
      // folded into a failure word (§9).
      transferStore.getState().patch(id, {
        state: "uncertain",
        errorCode: row.state,
        errorMessage: row.errorMessage ?? "",
        sent: row.progressDone,
        totalSize: row.progressTotal,
      });
      return;
    }
    transferStore.getState().patch(id, { state: mapped, sent: row.progressDone, totalSize: row.progressTotal });
  }

  /** Submits a batch verb (202), confirms a DANGEROUS delete batch, and
   * observes the accepted Operation to its terminal row. An uncertain
   * submission (the response was lost) keeps the pending request for the
   * same-key retry verb — never a blind re-dispatch. */
  async function submitWriteBatch(
    kind: "files.move" | "files.copy" | "files.delete",
    items: Array<{ src: string; dst?: string }>,
    dstRootId?: string,
    bridge?: OperationTransferBridge,
  ): Promise<void> {
    // files.delete 只从 runDeleteForever(永久删次级动词)进入——它的
    // 动词词是 deleteForever,与默认删除(回收站流)的词严格分开。
    const verb = t(kind === "files.delete" ? "files.write.deleteForever" : kind === "files.move" ? "files.write.move" : "files.write.copy");
    const key = newIdempotencyKey();
    writePendingBatch = { kind, items };
    writePendingKey = key;
    writePendingBridge = bridge ?? null;
    let accepted: FileOperationAccepted;
    try {
      accepted = await submitFileBatch(
        {
          kind,
          rootId,
          ...(dstRootId !== undefined && dstRootId !== rootId ? { dstRootId } : {}),
          items,
        },
        { idempotencyKey: key },
      );
    } catch (error) {
      if (!isApiError(error)) {
        // Network-level failure: the outcome is unverifiable — keep the
        // pending request (and its move/copy bridge) for the same-key
        // retry: if the retry answers 202, the mirror still gets created
        // exactly once.
        writeBusy = false;
        writeStatusText = t("files.write.status.uncertain");
        writeStatusFinal = true;
        renderWriteControls();
        return;
      }
      writePendingBatch = null;
      writePendingKey = "";
      writePendingBridge = null;
      throw error;
    }
    writePendingBatch = null;
    writePendingKey = "";
    writePendingBridge = null;
    // DANGEROUS rows park queued until the explicit confirm act (inside
    // finishAcceptedWriteOperation) — the confirmation CAS and the
    // dispatch land as one server-side change.
    await finishAcceptedWriteOperation(accepted, verb, bridge ?? undefined);
  }

  async function retryWriteBatch(): Promise<void> {
    const pending = writePendingBatch;
    const key = writePendingKey;
    const bridge = writePendingBridge;
    if (pending === null || key === "" || writeBusy) return;
    writeBusy = true;
    writeFailure = null;
    renderWriteControls();
    try {
      let accepted: FileOperationAccepted;
      try {
        accepted = await submitFileBatch({ kind: pending.kind, rootId, items: pending.items }, { idempotencyKey: key });
      } catch (error) {
        if (!isApiError(error)) {
          writeBusy = false;
          writeStatusText = t("files.write.status.uncertain");
          writeStatusFinal = true;
          renderWriteControls();
          return;
        }
        throw error;
      }
      writePendingBatch = null;
      writePendingKey = "";
      writePendingBridge = null;
      await finishAcceptedWriteOperation(
        accepted,
        t(pending.kind === "files.delete" ? "files.write.deleteForever" : pending.kind === "files.move" ? "files.write.move" : "files.write.copy"),
        bridge ?? undefined,
      );
    } catch (error) {
      writePendingBridge = null;
      writeRefused(error);
    }
  }

  /** Observes one accepted Operation to its terminal row (the archive
   * flow's polling discipline: bounded consecutive-failure backoff, the
   * typed give-up, never an open-ended loop). The row's own state is the
   * only truth — succeeded/failed/cancelled/interrupted render as
   * themselves, never folded. A transfer-panel mirror id (naslo-s5747)
   * receives every tick; the observation-lost leg lands that mirror on
   * the panel's uncertain terminal — the Operation continues server-side
   * and the panel's CONFIRM re-observes it. */
  async function observeWriteOperation(uid: string, verb: string, transferId?: string): Promise<void> {
    writePollAbort?.abort();
    const ac = new AbortController();
    writePollAbort = ac;
    let failures = 0;
    try {
      for (;;) {
        if (ac.signal.aborted) return;
        let row;
        try {
          row = await getOperation(uid);
          failures = 0;
          if (transferId !== undefined) syncOperationTransfer(transferId, row);
        } catch (error) {
          if (!transientOperationObserveFailure(error) || failures >= ARCHIVE_OBSERVE_RETRY_DELAYS_MS.length) {
            writeBusy = false;
            writeStatusText = t("files.write.status.observe-lost");
            writeStatusFinal = true;
            if (transferId !== undefined) patchOperationMirrorUncertain(transferId);
            renderWriteControls();
            return;
          }
          failures += 1;
          writeStatusText = t("files.write.status.progress")
            .replace("{verb}", verb)
            .replace("{state}", "…")
            .replace("{done}", "0")
            .replace("{total}", "0");
          renderWriteControls();
          await archiveDelay(ac.signal, ARCHIVE_OBSERVE_RETRY_DELAYS_MS[failures - 1]);
          continue;
        }
        if (terminalArchiveState(row.state)) {
          writeBusy = false;
          if (row.state === "succeeded") {
            writeSucceed(verb);
          } else {
            // The row's own terminal state — never folded into success —
            // and the server's verbatim errorMessage when it carries one
            // (原文透传, the same discipline as the task center).
            writeStatusText = t(
              row.state === "failed"
                ? "files.write.status.failed"
                : row.state === "cancelled"
                  ? "files.write.status.cancelled"
                  : "files.write.status.interrupted",
            ).replace("{verb}", verb);
            if (row.errorMessage !== undefined && row.errorMessage !== "") {
              writeStatusText = `${writeStatusText} — ${row.errorMessage}`;
            }
            writeStatusFinal = true;
            renderWriteControls();
          }
          return;
        }
        writeStatusText = t("files.write.status.progress")
          .replace("{verb}", verb)
          .replace("{state}", row.state)
          .replace("{done}", String(row.progressDone))
          .replace("{total}", String(row.progressTotal));
        renderWriteControls();
        await archiveDelay(ac.signal, 750);
      }
    } finally {
      if (writePollAbort === ac) writePollAbort = null;
    }
  }

  function isWriteOperationAccepted(value: FileWriteResult | FileOperationAccepted): value is FileOperationAccepted {
    return typeof (value as FileOperationAccepted).kind === "string";
  }

  newFolderBtn.addEventListener("click", () => { void runNewFolder(); });
  newFileBtn.addEventListener("click", () => { void runNewFile(); });
  renameBtn.addEventListener("click", () => { void runRename(); });
  deleteBtn.addEventListener("click", () => { void runDelete(); });
  deleteForeverBtn.addEventListener("click", () => { void runDeleteForever(); });
  moveBtn.addEventListener("click", () => openWriteDialog("move"));
  copyBtn.addEventListener("click", () => openWriteDialog("copy"));
  // 根切换(naslo-s5747):浏览器重置到该根的 "/",重新拉取目录条目。
  writeDestRootSelect.addEventListener("change", () => {
    if (!writeDialogOpen) return;
    writeDestRootId = writeDestRootSelect.value;
    writeDestDir = "";
    syncWriteDestAdvancedInput(true);
    void loadDestBrowser();
  });
  writeDialogSubmitBtn.addEventListener("click", () => { void submitWriteDialog(); });
  writeDialogDismissBtn.addEventListener("click", () => closeWriteDialog());
  writeDialog.addEventListener("cancel", (event) => {
    event.preventDefault();
    closeWriteDialog();
  });
  writeDialog.addEventListener("close", () => { writeDialogOpen = false; });

  /* --- properties dialog wiring (naslo-s5747) ------------------------------ */
  propertiesCloseBtn.addEventListener("click", () => closePropertiesDialog());
  // Escape 关闭:与 write/trash 对话框同一 cancel 通道词汇。
  propertiesDialog.addEventListener("cancel", (event) => {
    event.preventDefault();
    closePropertiesDialog();
  });
  propertiesDialog.addEventListener("close", () => { propertiesOpen = false; });

  /** Opens the properties face for one entry (single-object only): the
   * stat query pins the entry's wire path + object token; the dialog
   * shows the skeleton until the answer lands. */
  function openProperties(entry: FileEntry): void {
    if (propertiesOpen) return;
    propertiesQuery = {
      rootId,
      path: displayToWirePath(joinDisplayPath(currentPath, entry.name)),
      ...(entry.objectToken !== undefined && entry.objectToken !== ""
        ? { objectToken: entry.objectToken }
        : {}),
    };
    propertiesStat = null;
    propertiesError = null;
    propertiesLoading = true;
    if (typeof propertiesDialog.showModal === "function") propertiesDialog.showModal();
    else propertiesDialog.setAttribute("open", "");
    propertiesOpen = true;
    renderPropertiesDialog();
    void loadProperties();
  }

  async function loadProperties(): Promise<void> {
    const q = propertiesQuery;
    if (q === null) return;
    const seq = ++propertiesSeq;
    propertiesAbort?.abort();
    const ac = new AbortController();
    propertiesAbort = ac;
    propertiesLoading = true;
    propertiesError = null;
    renderPropertiesDialog();
    try {
      const stat = await statFile(q, { signal: ac.signal });
      if (seq !== propertiesSeq || !propertiesOpen) return;
      propertiesStat = stat;
      propertiesLoading = false;
    } catch (err: unknown) {
      if (seq !== propertiesSeq || !propertiesOpen) return;
      propertiesStat = null;
      propertiesLoading = false;
      propertiesError = fileRefusalOf(err);
    }
    renderPropertiesDialog();
  }

  function closePropertiesDialog(): void {
    if (propertiesDialog.open && typeof propertiesDialog.close === "function") propertiesDialog.close();
    else propertiesDialog.removeAttribute("open");
    propertiesOpen = false;
    propertiesSeq += 1;
    propertiesAbort?.abort();
    propertiesAbort = null;
  }

  /** Renders the properties body from its state. Only the stat wire's own
   * fields appear (name/type/size/modTime/path — nothing invented);
   * refusal renders in place with a retry verb; loading renders the
   * skeleton. */
  function renderPropertiesDialog(): void {
    if (!propertiesOpen) return;
    propertiesBody.replaceChildren();
    if (propertiesError !== null) {
      propertiesBody.append(renderErrorBox(`files-properties-error-${winId}`, propertiesError, {
        rootClass: "files-refusal",
        rootRole: "alert",
        retry: () => { void loadProperties(); },
      }));
      return;
    }
    if (propertiesLoading || propertiesStat === null) {
      propertiesBody.append(skeleton(`files-properties-loading-${winId}`, { labelKey: "files.list.loading", rows: 4 }));
      return;
    }
    const stat = propertiesStat;
    const list = el("dl", { class: "files-properties-list" });
    const addRow = (labelKey: "files.properties.name" | "files.properties.type" | "files.properties.size" | "files.properties.modified" | "files.properties.path", testid: string, value: Node): void => {
      list.append(el("dt", { class: "files-properties-label", "data-i18n": labelKey }, t(labelKey)));
      const dd = el("dd", { class: "files-properties-value", "data-testid": `files-properties-${testid}-${winId}` });
      dd.append(value);
      list.append(dd);
    };
    // 名称/路径是产品数据,逐字呈现;类型词走 catalog;大小走二进制单位;
    // 修改时间走完整本地时间戳(formatMtimeFull,解析失败退回原文)。
    addRow("files.properties.name", "name", document.createTextNode(stat.name));
    const typeKey = stat.isDir ? "files.properties.type.dir" : "files.properties.type.file";
    addRow("files.properties.type", "type", el("span", { "data-i18n": typeKey }, t(typeKey)));
    addRow("files.properties.size", "size", document.createTextNode(formatSize(stat.size)));
    addRow("files.properties.modified", "modtime", document.createTextNode(formatMtimeFull(stat.modTime, languageStore.getState().locale)));
    addRow("files.properties.path", "path", el("code", { class: "files-properties-path" }, stat.path));
    propertiesBody.append(list);
  }

  function archiveDelay(signal: AbortSignal, ms = 750): Promise<void> {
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

  /** Bounded backoff for transient archive-observation failures
   * (naslo-rrlf): increasing waits 400ms/800ms/1.6s, then the typed
   * give-up — never an open-ended retry loop. A SUCCESSFUL observation
   * resets the budget, so the bound counts consecutive failures, not the
   * archive's lifetime. */
  const ARCHIVE_OBSERVE_RETRY_DELAYS_MS = [400, 800, 1600] as const;

  /** Transient-vs-deterministic split for a failed archive observation
   * (naslo-rrlf). Transient — may self-heal, bounded retry: network-layer
   * failures (fetch rejected without an envelope: connection blip,
   * momentary offline) and 5xx answers (500 INTERNAL, 503 SERVER_BUSY /
   * OPERATION_UNCERTAIN, 504 TIMEOUT). This is deliberately the SAME
   * predicate the archive submission and cancel paths use for their
   * "uncertain" verdicts (createArchive/cancelArchive below), so one
   * vocabulary owns the transient/deterministic decision for this
   * component. Deterministic — typed give-up, no retry: every 4xx
   * envelope, because none of them heals by waiting — 404 NOT_FOUND (the
   * archive uid is not observable now and will not become observable), 403
   * PERMISSION_DENIED (authorization never self-heals, client.ts
   * AUTHORIZATION_REQUIRED note), the 410 family (the observation
   * reference itself is gone). */
  function terminalArchiveState(state: string): boolean {
    return state === "succeeded" || state === "failed" || state === "cancelled" || state === "interrupted";
  }

  /** Fetches the completed archive's bytes and hands them to the disk
   * under the transfer download discipline (naslo-twfx). The bare
   * <a download> navigation is retired: it bypassed the client boundary
   * (no envelope decoding, no 401 session-death event) and a typed
   * refusal body could be saved by the browser as archive-<uid>.zip.
   * Here the GET rides requestRaw (via api/files.ts), refusals render
   * in place through fileRefusalOf with a retry verb, and the terminal
   * "download started" copy is reserved for a delivery that actually
   * happened. */
  async function runArchiveDownload(uid: string, format: "zip" | "tar.gz"): Promise<void> {
    const fileName = `archive-${uid}${format === "zip" ? ".zip" : ".tar.gz"}`;
    archiveDownloadRetry = null;
    archiveFailure = null;
    archiveStatusText = t("files.archive.status.downloading");
    archiveStatusFinal = false;
    renderArchiveControls();
    try {
      const res = await downloadFileArchive(uid);
      const save = await saveArchiveBytes(res, fileName);
      if (save.outcome === "cancelled") {
        // The user closed the save picker: stop = stop — no invented
        // failure, and the retry verb keeps the archive one click away.
        archiveDownloadRetry = { uid, format };
        archiveStatusText = "";
        archiveStatusFinal = true;
        renderArchiveControls();
        return;
      }
      if (save.outcome === "refused") {
        archiveDownloadRetry = { uid, format };
        archiveFailure = { code: save.code, message: save.message };
        archiveStatusText = "";
        archiveStatusFinal = true;
        renderArchiveControls();
        return;
      }
      archiveStatusText = t("files.archive.status.download-started");
      archiveStatusFinal = true;
    } catch (err: unknown) {
      // Typed envelope refusals (session revoked, principal changed,
      // snapshot GC'd, still-running, …) land here: in-place verbatim,
      // retryable — never "download started".
      archiveDownloadRetry = { uid, format };
      archiveFailure = fileRefusalOf(err);
      archiveStatusText = "";
      archiveStatusFinal = true;
    }
    renderArchiveControls();
  }

  async function monitorArchive(uid: string, operationId: string, format: "zip" | "tar.gz", outputMode: "download" | "save"): Promise<void> {
    const ac = new AbortController();
    archivePollAbort?.abort();
    archivePollAbort = ac;
    // Consecutive transient observation failures (network blip, temporary
    // 5xx, a 2xx whose X-Archive-State header a proxy stripped). One
    // observation failure must NOT kill the poll while the server-side
    // Operation keeps running (naslo-rrlf): each failure spends one retry
    // from the bounded budget above; a good observation resets it.
    let observeFailures = 0;
    try {
      while (!ac.signal.aborted && !torn) {
        let response: Response | null = null;
        let observeErr: unknown = null;
        try {
          response = await headFileArchive(uid, { signal: ac.signal });
        } catch (err: unknown) {
          observeErr = err;
        }
        const state = response?.headers.get("X-Archive-State") ?? "";
        if (observeErr !== null || response === null || state === "") {
          if (ac.signal.aborted || torn) return;
          // An empty state header has no error object: the server always
          // sets X-Archive-State on this route (api/files_archive.go), so
          // its absence is ambiguous transport-layer evidence (e.g. a
          // proxy stripping it) — it shares the TRANSIENT path and the
          // bounded retries, never an instant verdict.
          const transient = response !== null || transientOperationObserveFailure(observeErr);
          if (!transient) {
            // Deterministic 4xx refusal: typed evidence that retrying
            // cannot heal — surface it verbatim and stop (UIP: the
            // server's answer, never re-derived).
            archiveBusy = false;
            archiveCanceling = false;
            archiveFailure = fileRefusalOf(observeErr);
            archiveStatusText = "";
            archiveStatusFinal = true;
            renderArchiveControls();
            return;
          }
          if (observeFailures >= ARCHIVE_OBSERVE_RETRY_DELAYS_MS.length) {
            // Budget exhausted: the Operation keeps running server-side —
            // the typed give-up points the status copy at the Dashboard
            // task summary (architecture.md §11.1) instead of silently
            // deleting this window's only "keep watching" entry. The
            // refusal box keeps the last failure's typed evidence.
            archiveBusy = false;
            archiveCanceling = false;
            archiveFailure = observeErr === null ? null : fileRefusalOf(observeErr);
            archiveStatusText = t("files.archive.status.observe-lost");
            archiveStatusFinal = true;
            renderArchiveControls();
            return;
          }
          const delay = ARCHIVE_OBSERVE_RETRY_DELAYS_MS[observeFailures] ?? 1600;
          observeFailures += 1;
          archiveStatusText = t("files.archive.status.observe-retry")
            .replace("{n}", String(observeFailures))
            .replace("{max}", String(ARCHIVE_OBSERVE_RETRY_DELAYS_MS.length));
          archiveStatusFinal = false;
          renderArchiveControls();
          await archiveDelay(ac.signal, delay);
          continue;
        }
        observeFailures = 0;
        archiveState = state;
        if (!terminalArchiveState(state)) {
          const done = response.headers.get("X-Operation-Progress-Done") ?? "0";
          const total = response.headers.get("X-Operation-Progress-Total") ?? "0";
          archiveStatusText = t("files.archive.status.progress")
            .replace("{state}", state)
            .replace("{done}", done)
            .replace("{total}", total);
          archiveStatusFinal = false;
          renderArchiveControls();
          await archiveDelay(ac.signal);
          continue;
        }
        archiveBusy = false;
        archiveCanceling = false;
        if (state === "succeeded") {
          archiveFailure = null;
          if (outputMode === "save") {
            const savedPath = response.headers.get("X-Archive-Saved-Path");
            archiveStatusText = savedPath === null
              ? t("files.archive.status.unavailable")
              : t("files.archive.status.saved").replace("{path}", savedPath);
            archiveStatusFinal = true;
          } else {
            // naslo-twfx: the byte leg owns its status surface from here
            // — "downloading…" while it flies, "download started" only
            // after the bytes reached disk, a refusal in place with a
            // retry verb. Returning now keeps this monitor's terminal
            // framing (final=true + one last render) from racing the
            // async leg's own first paint.
            void runArchiveDownload(uid, format);
            return;
          }
        } else if (state === "cancelled") {
          archiveStatusText = t("files.archive.state.cancelled");
          archiveStatusFinal = true;
        } else {
          try {
            const operation = await getOperation(operationId);
            archiveStatusText = t(`files.archive.state.${state}` as "files.archive.state.failed" | "files.archive.state.interrupted");
            archiveStatusFinal = true;
            if (operation.errorMessage !== undefined && operation.errorMessage !== "") {
              archiveFailure = { code: operation.state, message: operation.errorMessage };
            }
          } catch (err: unknown) {
            archiveStatusText = "";
            archiveStatusFinal = true;
            archiveFailure = fileRefusalOf(err);
          }
        }
        renderArchiveControls();
        return;
      }
    } finally {
      if (archivePollAbort === ac) archivePollAbort = null;
    }
  }

  async function createArchive(): Promise<void> {
    if (archiveBusy || !isArchiveDialogOpen()) return;
    const retryingSubmission = archiveSubmissionUncertain && archivePendingRequest !== null && archivePendingKey !== "";
    let format: "zip" | "tar.gz";
    let mode: "download" | "save";
    if (retryingSubmission) {
      const pending = archivePendingRequest;
      if (pending === null) return;
      format = pending.format;
      mode = pending.output.mode;
    } else {
      if (archiveSelection.size === 0 || rootId === "" || noStorage) return;
      format = archiveFormatSelect.value as "zip" | "tar.gz";
      mode = archiveModeSelect.value as "download" | "save";
      const items = Array.from(archiveSelection.entries()).map(([path, entry]) => ({ path, entry }));
      if (items.some(({ entry }) => !entry.objectToken)) return;
      const output = mode === "download"
        ? { mode: "download" as const }
        : { mode: "save" as const, rootId, path: archiveSavePath.value };
      if (mode === "save" && archiveSavePath.value === "") {
        archiveStatusText = t("files.archive.save-path.required");
        // Deterministic validation refusal — the user must act on it.
        archiveStatusFinal = true;
        renderArchiveControls();
        return;
      }
      archivePendingRequest = {
        rootId,
        items: items.map(({ path, entry }) => ({ path, objectToken: entry.objectToken ?? "" })),
        format,
        output,
      };
      archivePendingKey = newIdempotencyKey();
    }
    archiveBusy = true;
    archiveFailure = null;
    archiveDownloadRetry = null;
    archiveOperationId = "";
    archiveState = "queued";
    archiveSubmissionUncertain = false;
    archiveCancelKey = "";
    archiveCancelUncertain = false;
    archiveStatusText = retryingSubmission ? t("files.archive.status.retrying") : t("files.archive.status.submitting");
    archiveStatusFinal = false;
    renderArchiveControls();
    try {
      const request = archivePendingRequest;
      const key = archivePendingKey;
      if (request === null || key === "") throw new Error("archive submission snapshot missing");
      const submitAbort = new AbortController();
      archiveSubmitAbort = submitAbort;
      try {
        const result = await createFileArchive(request, { idempotencyKey: key, signal: submitAbort.signal });
        if (torn) return;
        archivePendingRequest = null;
        archivePendingKey = "";
        archiveOperationId = result.operationId;
        archiveState = result.state;
        archiveStatusText = t("files.archive.status.accepted");
        // Transient milestone: the monitor loop's first tick replaces it —
        // announcing it would speak over the progress copy's lifecycle.
        archiveStatusFinal = false;
        renderArchiveControls();
        void monitorArchive(result.uid, result.operationId, format, mode);
      } finally {
        if (archiveSubmitAbort === submitAbort) archiveSubmitAbort = null;
      }
    } catch (err: unknown) {
      if (torn) return;
      archiveBusy = false;
      const uncertain = transientOperationObserveFailure(err);
      if (uncertain) {
        archiveSubmissionUncertain = true;
        archiveStatusText = t("files.archive.status.uncertain");
        archiveStatusFinal = true;
      } else {
        archivePendingRequest = null;
        archivePendingKey = "";
        archiveSubmissionUncertain = false;
        archiveStatusText = "";
        archiveStatusFinal = true;
      }
      archiveFailure = fileRefusalOf(err);
      renderArchiveControls();
    }
  }

  async function cancelArchive(): Promise<void> {
    if (!archiveBusy || archiveOperationId === "" || archiveCanceling) return;
    archiveCanceling = true;
    archiveFailure = null;
    if (archiveCancelKey === "") archiveCancelKey = newIdempotencyKey();
    renderArchiveControls();
    try {
      const operation = await cancelOperation(archiveOperationId, archiveCancelKey);
      if (torn) return;
      archiveCancelKey = "";
      archiveCancelUncertain = false;
      archiveState = operation.state;
      if (operation.state === "cancelled") {
        archiveBusy = false;
        archiveStatusText = t("files.archive.state.cancelled");
        archiveStatusFinal = true;
        archivePollAbort?.abort();
      } else {
        archiveStatusText = t("files.archive.status.cancel-requested").replace("{state}", operation.state);
        archiveStatusFinal = false;
      }
    } catch (err: unknown) {
      if (torn) return;
      const uncertain = transientOperationObserveFailure(err);
      if (!uncertain) archiveCancelKey = "";
      archiveCancelUncertain = uncertain;
      archiveStatusText = uncertain
        ? t("files.archive.status.cancel-uncertain")
        : "";
      archiveStatusFinal = true;
      archiveFailure = fileRefusalOf(err);
    } finally {
      archiveCanceling = false;
      renderArchiveControls();
    }
  }

  function renderRow(index: number): HTMLElement {
    // 行索引是可见集索引(naslo-btdnk):虚拟列表的 count 即可见集长度。
    const entry = viewEntries[index];
    if (entry === undefined) return el("div", { class: "files-row" });
    const row = el("div", { class: "files-row", "data-testid": `files-entry-${winId}-${String(index)}` });
    row.setAttribute("data-is-dir", String(entry.isDir));
    // 剪贴板剪切态(naslo-g30og):待移走的行淡化——桌面“这些将离开”线索。
    if (isCutWirePath(wirePathOf(entry))) row.classList.add("files-row-cut");
    row.append(archiveSelectionControl(entry, index));
    // Preview affordances come ONLY from the server capability report
    // (无能力不显示入口): no caps yet → no preview UI, re-rendered when
    // the report lands.
    const format = entry.isDir ? null : previewFormatOf(entry.name, caps);
    if (format !== null && format.thumbnail) {
      row.append(renderThumbnailCell(entry));
    } else {
      // Type icon: the row's identity marker when no thumbnail exists
      // (Finder anatomy: every row names its kind visually).
      const iconCell = el("span", {
        class: `files-entry-icon${entry.isDir ? " files-entry-icon-dir" : ""}`,
        "aria-hidden": "true",
      });
      iconCell.append(functionalIcon(entry.isDir ? "folder" : "file", { size: 16 }));
      row.append(iconCell);
    }
    row.append(
      // name is product data — verbatim; size is the raw byte count
      // dressed through the shared binary-unit formatter; modTime is the
      // wire instant through the shared short formatter (raw on parse
      // failure).
      el("span", { class: "files-entry-name", title: entry.name }, entry.name),
      el("span", { class: "files-entry-size" }, entry.isDir ? "" : formatSize(entry.size)),
      // The short column stamp trades precision for width; the exact
      // instant stays on the tooltip (naslo-9o28c, formatMtimeFull).
      el("span", {
        class: "files-entry-modtime",
        title: formatMtimeFull(entry.modTime, languageStore.getState().locale),
      }, formatMtime(entry.modTime, languageStore.getState().locale)),
    );
    // THE unified open action on files (naslo-ajyh): double-click opens
    // through the registry (document view / quick pane / download). Dirs
    // keep single-click navigation; the row's eye button stays the quick
    // pane for files. naslo-9o28c: a plain click now SELECTS a file (the
    // Finder gesture — Ctrl toggles, Shift ranges, see handleEntryClick),
    // the context menu covers the row verbs, and the row answers the
    // keyboard (Enter opens, F2 renames, Delete removes, Menu/Shift+F10
    // opens the verb menu).
    if (!entry.isDir) {
      row.classList.add("files-row-file", "is-clickable");
      row.addEventListener("dblclick", () => {
        if (!canUseDirectoryActions()) return;
        openEntry(entry);
      });
      row.addEventListener("click", (ev) => {
        if (!canUseDirectoryActions()) return;
        handleEntryClick(ev, index);
      });
    }
    if (entry.isDir) {
      row.classList.add("files-row-dir", "is-clickable");
      row.addEventListener("click", (ev) => {
        if (!canUseDirectoryActions()) return;
        // Ctrl/meta toggles the directory's selection instead of
        // navigating, Shift takes a range (the multi-select gestures must
        // reach dirs too — the checkboxes already accepted them); the
        // plain click keeps its navigation semantics (pinned by e2e).
        if (ev.ctrlKey || ev.metaKey) {
          ev.preventDefault();
          toggleSelect(index);
          return;
        }
        if (ev.shiftKey) {
          ev.preventDefault();
          rangeSelect(index);
          return;
        }
        navigateTo(joinDisplayPath(currentPath, entry.name));
      });
      // naslo-svh14: the directory's SHARE entry (the all-in-one dialog:
      // folder + access + bindings in one chain). The button stops the
      // row's own navigation click.
      const dirActions = el("span", { class: "files-entry-actions" });
      dirActions.append(entryActionButton({
        className: "files-entry-share",
        testid: `files-entry-share-${winId}-${String(index)}`,
        ariaKey: "files.entry.action.share",
        iconName: "share",
        onClick: (ev) => {
          ev.stopPropagation();
          void openShareDialog({
            rootId,
            dirPath: displayToWirePath(joinDisplayPath(currentPath, entry.name)),
            dirName: entry.name,
          });
        },
      }));
      row.append(dirActions);
    } else {
      const actions = el("span", { class: "files-entry-actions" });
      if (format !== null) {
        actions.append(entryActionButton({
          className: "files-entry-preview",
          testid: `files-entry-preview-${winId}-${String(index)}`,
          ariaKey: "files.preview.action",
          iconName: "eye",
          onClick: () => {
            openPreview(entry);
          },
        }));
      }
      actions.append(entryActionButton({
        className: "files-entry-download",
        testid: `files-entry-download-${winId}-${String(index)}`,
        ariaKey: "files.entry.action.download",
        iconName: "download",
        onClick: () => {
          enqueueDownload(rootId, currentPath, entry);
        },
      }));
      row.append(actions);
    }
    // 行级右手手势与键盘(naslo-9o28c):右键开动词菜单,行本体键盘可达。
    row.addEventListener("contextmenu", (ev) => openContextMenuFor(ev, entry, index));
    attachEntryKeyboard(row, entry, index);
    // 拖放(naslo-w8r0v):可选条目为拖动源;目录行是内部移动的落点。
    attachEntryDrag(row, entry, index);
    if (entry.isDir) {
      attachInternalDropTarget(row, () => ({ kind: "dir", rootId, dirWire: wirePathOf(entry) }));
    }
    return row;
  }

  /** Opaque per-key DOM token for the completion patch. The cache key
   * embeds a NUL separator and CSS.escape maps NUL to U+FFFD, so a
   * selector over the raw key can never match its own attribute —
   * hover-still cells stayed "loading" forever while the cache already
   * held the resolved image (observed in the dev harness: grid cards,
   * which re-read the cache at render time, showed thumbnails while
   * list rows never patched). Tokens are plain ASCII and unique within
   * this window; the real key stays on data-thumb-key for debugging.
   * The patch queries this window's subtree only (box), so a repaint
   * that replaces cells mid-flight still finds the live ones and the
   * settled state lands wherever the key is showing. */
  const thumbTokens = new Map<string, string>();
  const thumbCallbacks = new Map<string, (key: string) => void>();

  function thumbnailCallback(key: string, name: string): (key: string) => void {
    const existing = thumbCallbacks.get(key);
    if (existing !== undefined) return existing;
    const callback = (settledKey: string): void => {
      const settled = thumbnailState(settledKey);
      if (settled !== undefined) {
        const token = thumbTokens.get(settledKey);
        if (token !== undefined) {
          for (const node of box.querySelectorAll<HTMLElement>(`[data-thumb-cell="${token}"]`)) {
            fillThumbnailCell(node, settled, name);
          }
        }
      }
      thumbCallbacks.delete(key);
    };
    thumbCallbacks.set(key, callback);
    return callback;
  }

  /** One thumbnail cell: synchronous state from the cache, requests ride
   * the bounded queue; the completion patches every live cell of the key
   * in this window. A generation failure keeps its VISIBLE failed marker
   * with the server's verbatim refusal (never a blank that pretends
   * nothing happened). The key carries the entry's modTime (naslo-lh0b):
   * a same-name replacement lands on a fresh key, so the re-render
   * refetches instead of serving the replaced file's old blob. */
  function renderThumbnailCell(entry: FileEntry): HTMLElement {
    const wirePath = displayToWirePath(joinDisplayPath(currentPath, entry.name));
    const key = thumbnailKey(rootId, wirePath, entry.modTime);
    let token = thumbTokens.get(key);
    if (token === undefined) {
      token = `t${String(thumbTokens.size)}`;
      thumbTokens.set(key, token);
    }
    const cell = el("span", {
      class: "files-entry-thumb",
      "data-thumb-key": key,
      "data-thumb-cell": token,
      "data-thumb-state": "loading",
    });
    const state = thumbnailState(key);
    if (state === undefined || state.state === "loading") {
      requestThumbnail(rootId, wirePath, entry.modTime, entry.objectToken, thumbnailCallback(key, entry.name));
      return cell;
    }
    fillThumbnailCell(cell, state, entry.name);
    return cell;
  }

  function fillThumbnailCell(
    cell: HTMLElement,
    state: NonNullable<ReturnType<typeof thumbnailState>>,
    name: string,
  ): void {
    cell.replaceChildren();
    if (state.state === "ok") {
      cell.setAttribute("data-thumb-state", "ok");
      const img = el("img", { class: "files-thumb-img", alt: name, src: state.url });
      cell.append(img);
      return;
    }
    if (state.state === "failed") {
      cell.setAttribute("data-thumb-state", "failed");
      // The typed refusal stays visible: marker title + aria carry the
      // server's verbatim answer (UIP — the UI never invents a reason).
      const marker = el("span", {
        class: "files-thumb-failed",
        "data-testid": `files-thumb-failed-${winId}`,
        "data-i18n-aria": "files.thumb.failed.aria",
        "aria-label": t("files.thumb.failed.aria"),
        title: t("files.thumb.failed.aria"),
      }, "!");
      cell.append(marker);
      return;
    }
    cell.setAttribute("data-thumb-state", "loading");
  }

  const virtual = createVirtualList(listEl, {
    rowHeight: FILE_ROW_HEIGHT_PX,
    renderRow,
    onWindowChange: (w) => {
      // Local pages + server cursor: when the rendered window reaches the
      // loaded tail and the server says more exists, append the next page.
      // Blocked after a 410 restart, an empty page that still claims more,
      // or a failed continuation (see autoPageBlocked) — the user's
      // explicit navigation/reload/SSE relist re-arms it.
      if (!complete && !loading && !autoPageBlocked && cursor !== "" && w.end >= entries.length) {
        void load(false);
      }
    },
  });

  /* --- grid view (loaded entries, honest cap) ----------------------------- */
  /** One grid card over the SAME entries data the rows render — never a
   * second fetch, never invented entries. Dirs navigate; previewable
   * files open the pane; only previewable files get a stand-in glyph
   * (no capability → an honest empty thumb ground, no fake artwork). */
  function renderGridCard(entry: FileEntry, index: number): HTMLElement {
    const card = el("div", {
      class: "files-grid-card",
      "data-testid": `files-grid-entry-${winId}-${String(index)}`,
    });
    card.setAttribute("data-is-dir", String(entry.isDir));
    // 剪贴板剪切态(naslo-g30og):与列表行同款淡化线索。
    if (isCutWirePath(wirePathOf(entry))) card.classList.add("files-row-cut");
    card.append(archiveSelectionControl(entry, index));
    const format = entry.isDir ? null : previewFormatOf(entry.name, caps);
    const thumb = el("span", { class: "files-grid-thumb" });
    if (entry.isDir) {
      thumb.append(functionalIcon("folder-open", { size: 28 }));
    } else if (format !== null && format.thumbnail) {
      thumb.append(renderThumbnailCell(entry));
    } else if (format !== null) {
      // Previewable without a thumbnail (text/video/…): the preview
      // glyph stands in; no capability at all renders nothing.
      thumb.append(functionalIcon("eye", { size: 22 }));
    } else {
      // Plain file: the type icon marks the kind without faking a
      // thumbnail (honest stand-in, same as the list rows).
      thumb.append(functionalIcon("file", { size: 22 }));
    }
    card.append(thumb, el("span", { class: "files-grid-name", title: entry.name }, entry.name));
    // naslo-9o28c: the grid speaks the same gesture language as the list —
    // plain click selects (Ctrl toggles, Shift ranges), double-click opens,
    // right-click opens the verb menu, the keyboard matches the rows. The
    // old single-click-open on file cards is retired: one semantics per
    // gesture across both views (简洁不等于两套规则).
    if (entry.isDir) {
      card.classList.add("files-grid-card-dir", "is-clickable");
      card.addEventListener("click", (ev) => {
        if (!canUseDirectoryActions()) return;
        if (ev.ctrlKey || ev.metaKey) {
          ev.preventDefault();
          toggleSelect(index);
          return;
        }
        if (ev.shiftKey) {
          ev.preventDefault();
          rangeSelect(index);
          return;
        }
        navigateTo(joinDisplayPath(currentPath, entry.name));
      });
      // naslo-svh14: the grid card carries the same SHARE entry as the
      // list row; the click never navigates the card underneath.
      card.append(entryActionButton({
        className: "files-entry-share",
        testid: `files-grid-share-${winId}-${String(index)}`,
        ariaKey: "files.entry.action.share",
        iconName: "share",
        onClick: (ev) => {
          ev.stopPropagation();
          void openShareDialog({
            rootId,
            dirPath: displayToWirePath(joinDisplayPath(currentPath, entry.name)),
            dirName: entry.name,
          });
        },
      }));
    } else {
      // THE unified open action (naslo-ajyh): double-click opens through
      // the registry — pane vs document vs download verdicts unchanged. A
      // download-verdict file keeps is-clickable OFF for the double-click
      // open (the download button stays the explicit path; an accidental
      // gesture must not start a transfer — same rule as before, now on
      // the dblclick axis).
      const plan = planOpen({ name: entry.name, size: entry.size }, caps);
      if (plan.action !== "download") {
        card.classList.add("is-clickable");
        card.addEventListener("dblclick", () => {
          if (!canUseDirectoryActions()) return;
          openEntry(entry);
        });
      }
      card.addEventListener("click", (ev) => {
        if (!canUseDirectoryActions()) return;
        handleEntryClick(ev, index);
      });
      card.append(entryActionButton({
        className: "files-entry-download",
        testid: `files-grid-download-${winId}-${String(index)}`,
        ariaKey: "files.entry.action.download",
        iconName: "download",
        onClick: (ev) => {
          ev.stopPropagation(); // the card's own click selects, never downloads
          enqueueDownload(rootId, currentPath, entry);
        },
      }));
    }
    card.addEventListener("contextmenu", (ev) => openContextMenuFor(ev, entry, index));
    attachEntryKeyboard(card, entry, index);
    // 拖放(naslo-w8r0v):与列表行同一手势族——卡片是拖动源,目录卡片
    // 是内部移动的落点。
    attachEntryDrag(card, entry, index);
    if (entry.isDir) {
      attachInternalDropTarget(card, () => ({ kind: "dir", rootId, dirWire: wirePathOf(entry) }));
    }
    return card;
  }

  function renderGrid(): void {
    // 网格吃可见集(naslo-btdnk):过滤后喂给同一条渲染管线;上限与
    // 部分装载提示都按可见集裁决(描述的是当前网格,不是整页装载集)。
    const shown = viewEntries.slice(0, GRID_MAX_ITEMS);
    const cards: HTMLElement[] = [];
    for (let i = 0; i < shown.length; i += 1) {
      const entry = shown[i];
      if (entry === undefined) break;
      cards.push(renderGridCard(entry, i));
    }
    gridCards.replaceChildren(...cards);
    if (viewEntries.length > GRID_MAX_ITEMS) {
      gridNote.textContent = gridLimitNotice(GRID_MAX_ITEMS);
      gridNote.hidden = false;
    } else if (viewEntries.length > 0 && !complete) {
      gridNote.textContent = gridPartialNotice();
      gridNote.hidden = false;
    } else {
      gridNote.textContent = "";
      gridNote.hidden = true;
    }
  }

  /* --- listing ----------------------------------------------------------- */
  /** One listing step. A RESET generation (navigation target, reload
   * button, SSE relist of the current location, 410 restart) refetches
   * the head page; a non-reset one appends the next cursor page.
   *
   * naslo-7rxz stale-while-revalidate: a reset of the CURRENT location
   * keeps the loaded rows on screen while the fresh head page is in
   * flight — clearing entries here hid the list behind the skeleton and
   * setCount(0) collapsed the sizer, so the browser clamped scrollTop to
   * 0 on every files.changed (e.g. this window's own upload commits).
   * The fresh page lands as an ATOMIC replacement, never a concat onto
   * the stale set. Callers that CHANGE the location (navigateTo) drop
   * the old rows themselves: another directory's rows are not SWR data
   * for this one. */
  async function load(reset: boolean): Promise<void> {
    if (reset) {
      cursor = "";
      cursorValue = null;
      complete = false;
      error = null;
      errorSource = null;
      archiveSelection.clear();
      closeArchiveDialog();
    }
    const seq = ++loadSeq;
    listAbort?.abort();
    const ac = new AbortController();
    listAbort = ac;
    loading = true;
    render();
    try {
      const res = await listFiles(
        {
          rootId,
          path: displayToWirePath(currentPath),
          // The sort word form rides EVERY page (naslo-nub6p): the server
          // checks sort/order/afterValue consistency against the signed
          // cursor, so the echo must be verbatim. listFiles omits the wire
          // defaults, keeping pre-sort requests byte-identical. The key
          // value is gated on the key axis too — a name listing has no
          // anchor value by wire shape (the name is the whole anchor), so
          // the echo never rides one even against a wire-drifted peer.
          sort: sortState.key,
          order: sortState.order,
          ...(cursor !== "" ? { cursor } : {}),
          ...(cursor !== "" && sortState.key !== "name" && cursorValue !== null ? { afterValue: cursorValue } : {}),
        },
        { signal: ac.signal },
      );
      if (seq !== loadSeq) return;
      entries = reset ? res.entries : entries.concat(res.entries);
      if (reset) {
        // naslo-lh0b: the fresh page is the new truth for THIS directory.
        // Thumbnails it does not confirm (replaced/removed files) are
        // stale evidence — dropped and revoked before the rows re-render,
        // so the re-render refetches instead of serving the old blob.
        // Other directories' entries are not this listing's to judge.
        const dirWire = displayToWirePath(currentPath);
        const confirmed = new Set<string>();
        for (const e of entries) {
          confirmed.add(`${displayToWirePath(joinDisplayPath(currentPath, e.name))}\u0000${e.modTime}`);
        }
        invalidateThumbnails(
          rootId,
          (path, modTime) => wireParentPath(path) === dirWire && !confirmed.has(`${path}\u0000${modTime}`),
        );
      }
      cursor = res.nextCursor ?? "";
      cursorValue = res.nextCursorValue ?? null;
      complete = res.complete;
      // An EMPTY page that still claims more is evidence the cursor is
      // not progressing: stop the background auto-paginator instead of
      // chasing it page after empty page (see autoPageBlocked).
      if (res.entries.length === 0 && !res.complete) autoPageBlocked = true;
      error = null;
      errorSource = null;
    } catch (err: unknown) {
      if (seq !== loadSeq) return;
      if (cursor !== "" && isFilesRescanRequired(err)) {
        // 410 on a cursor continuation (RESCAN_REQUIRED family): the only
        // correct handling is to drop the local pages and relist from the
        // head — never stitch pages across generations (NX-0388). The
        // restart carries cursor="", so a second 410 falls through to the
        // verbatim error box instead of looping.
        autoPageBlocked = true;
        void load(true);
        return;
      }
      // Any other failed CONTINUATION must not be re-posted by the
      // window-at-tail trigger: the cursor stays poisoned until an
      // explicit relist, and a blind immediate retry would loop the same
      // refusal forever (确定性失败不重试). Reset loads carry cursor=""
      // here, so their failures fall straight through to the error box.
      if (cursor !== "") autoPageBlocked = true;
      const refusal = fileRefusalOf(err);
      if (refusal.code === "PERMISSION_DENIED" || refusal.code === "NOT_FOUND") {
        // These are definitive changes to what this account may see or
        // whether the resource still exists. Drop rows from the prior
        // observation instead of leaving their names visible as stale data.
        entries = [];
        archiveSelection.clear();
        closeArchiveDialog();
        closePreview();
      }
      error = refusal;
      errorSource = "list";
    } finally {
      if (seq === loadSeq) {
        loading = false;
        render();
      }
    }
  }

  function navigateTo(path: string): void {
    currentPath = path;
    if (!archivePathEdited) archiveSavePath.value = defaultArchivePath(archiveFormatSelect.value as "zip" | "tar.gz");
    autoPageBlocked = false; // new directory session: auto-pagination re-armed
    // A fresh directory starts unfiltered (naslo-btdnk): the filter narrows
    // ONE directory's loaded set, and carrying it across a navigation would
    // silently hide the new directory's entries behind a stale query.
    filterText = "";
    filterInput.value = "";
    // The previous directory's scroll offset is not this directory's
    // either (naslo-2edo): a fresh session starts at the top.
    savedListScrollTop = 0;
    // The previous directory's rows are not stale-while-revalidate data
    // for the new one: drop them so the new location's skeleton shows.
    entries = [];
    void load(true);
    closeDoc(); // the document view follows the browsed directory, never lags it
    closePreview(); // the pane follows the browsed directory, never lags it
  }

  /* --- preview pane -------------------------------------------------------- */
  /* --- 图片画廊(naslo-btdnk)----------------------------------------------
   * 画廊 = 当前可见集中 previewFormatOf 判为 image 的条目,顺序即 listing
   * 顺序(过滤集保序);隐藏文件/被过滤条目不出现在画廊里——与选择/全选
   * 同一「语义随可见集走」的裁决。 */
  function imageGalleryEntries(): FileEntry[] {
    return viewEntries.filter((entry) => {
      if (entry.isDir) return false;
      return previewFormatOf(entry.name, caps)?.kind === "image";
    });
  }

  /** The open preview's position in the gallery (0-based; -1 = not in the
   * gallery — e.g. a single image with no siblings). Matched by wirePath:
   * the pane's identity word for one object (root is fixed for the pane). */
  function galleryIndexOf(list: readonly FileEntry[]): number {
    if (preview === null) return -1;
    return list.findIndex((entry) => {
      const wirePath = displayToWirePath(joinDisplayPath(currentPath, entry.name));
      return wirePath === preview?.wirePath;
    });
  }

  /** One gallery step: re-opens the pane on the neighbor entry (a full
   * open — the fetch generation machinery handles a mid-flight switch).
   * Out-of-range steps are no-ops: the ends are honest dead ends, never a
   * fabricated wrap-around. */
  function galleryMove(delta: number): void {
    const list = imageGalleryEntries();
    const idx = galleryIndexOf(list);
    if (idx === -1) return;
    const target = list[idx + delta];
    if (target === undefined) return;
    openPreview(target);
  }

  function onStageSwipe(intent: SwipeIntent): void {
    if (intent === "close") closePreview();
    else if (intent === "prev") galleryMove(-1);
    else galleryMove(1);
  }

  function openPreview(entry: FileEntry): void {
    const format = previewFormatOf(entry.name, caps);
    if (format === null) return; // no capability, no entry, no request
    previewAbort?.abort();
    const ac = new AbortController();
    previewAbort = ac;
    const seq = ++previewSeq;
    const wirePath = displayToWirePath(joinDisplayPath(currentPath, entry.name));
    preview = {
      name: entry.name,
      wirePath,
      ...(entry.objectToken !== undefined ? { objectToken: entry.objectToken } : {}),
      kind: format.kind,
      seq,
      state: "loading",
    };
    // naslo-y6lj ②: switching previews retires the previous blob URL NOW —
    // the pane is about to leave the old media behind (the loading skeleton
    // replaces the body), so nothing references it from this moment.
    // Revoking only in closePreview let every opened preview park its blob
    // (≤ the preview byte limit each) until the pane closed.
    for (const url of previewUrls) URL.revokeObjectURL(url);
    previewUrls = [];
    renderPreviewPane();
    void (async () => {
      try {
        // Audio (naslo-btdnk) rides the READ face, not the preview face:
        // the server's preview classifier answers audio content with a
        // typed UNSUPPORTED (internal/domain/content PreviewKindOther →
        // files_preview.go's default leg), so routing it there would
        // manufacture a fake failure for every playable file. The read
        // face is the same authorized byte source a download uses; the
        // browser's <audio> decoder is the playback engine. The listing's
        // size gates the heap-bound blob decode BEFORE any byte moves
        // (the client's own typed refusal — the budget is client-owned).
        if (format.kind === "audio") {
          if (entry.size > AUDIO_INLINE_MAX_BYTES) {
            if (preview !== null && preview.seq === seq) {
              const limit = `${String(AUDIO_INLINE_MAX_BYTES / (1024 * 1024))} MiB`;
              preview = {
                ...preview,
                state: "failed",
                refusal: {
                  code: AUDIO_TOO_LARGE_CODE,
                  message: t("files.preview.audio.tooLarge").replace("{limit}", limit),
                },
              };
              renderPreviewPane();
            }
            return;
          }
          const res = await readFile(
            { rootId, path: wirePath, ...(entry.objectToken !== undefined ? { objectToken: entry.objectToken } : {}) },
            { signal: ac.signal },
          );
          const blob = await res.blob();
          if (seq !== previewSeq) return;
          const url = URL.createObjectURL(blob);
          previewUrls.push(url);
          if (preview !== null && preview.seq === seq) {
            preview = { ...preview, state: "ready" };
            renderPreviewPane();
          }
          return;
        }
        const res = await fetchPreview(
          { rootId, path: wirePath, ...(entry.objectToken !== undefined ? { objectToken: entry.objectToken } : {}) },
          { signal: ac.signal },
        );
        const blob = await res.blob();
        if (seq !== previewSeq) return;
        if (format.kind === "text") {
          const text = await blob.text();
          if (seq !== previewSeq) return;
          if (preview !== null && preview.seq === seq) {
            preview = { ...preview, state: "ready", text };
            renderPreviewPane();
          }
          return;
        }
        const url = URL.createObjectURL(blob);
        previewUrls.push(url);
        if (preview !== null && preview.seq === seq) {
          preview = { ...preview, state: "ready" };
          renderPreviewPane();
        }
      } catch (err: unknown) {
        if (seq !== previewSeq) return;
        const refusal = fileRefusalOf(err);
        if (preview !== null && preview.seq === seq) {
          preview = { ...preview, state: "failed", refusal };
          renderPreviewPane();
        }
      }
    })();
  }

  function closePreview(): void {
    previewAbort?.abort();
    previewAbort = null;
    preview = null;
    stageCtl?.destroy();
    stageCtl = null;
    for (const url of previewUrls) URL.revokeObjectURL(url);
    previewUrls = [];
    renderPreviewPane();
  }

  /** Renders the pane from the preview state. A ready image/video/audio
   * mounts the media stage (naslo-btdnk); a ready text sample renders via
   * textContent only — never innerHTML. The gallery chrome (prev/next +
   * 「n / N」) projects from the CURRENT visible set's image entries and
   * the open pane's position within them. */
  function renderPreviewPane(): void {
    if (preview === null) {
      previewPane.hidden = true;
      galleryNav.hidden = true;
      previewBody.replaceChildren();
      previewTitle.textContent = "";
      return;
    }
    previewPane.hidden = false;
    previewTitle.textContent = preview.name; // product data, verbatim
    // Gallery chrome: only when the pane shows an image and the visible
    // set holds more than one (a single image has no gallery).
    const gallery = preview.kind === "image" ? imageGalleryEntries() : [];
    const galleryIdx = galleryIndexOf(gallery);
    const galleryActive = gallery.length > 1 && galleryIdx !== -1;
    galleryNav.hidden = !galleryActive;
    if (galleryActive) {
      galleryPos.textContent = `${String(galleryIdx + 1)} / ${String(gallery.length)}`;
      galleryPos.setAttribute("aria-label",
        t("files.preview.gallery.position.aria")
          .replace("{n}", String(galleryIdx + 1))
          .replace("{m}", String(gallery.length)));
      galleryPrevBtn.disabled = galleryIdx <= 0;
      galleryNextBtn.disabled = galleryIdx >= gallery.length - 1;
    }
    stageCtl?.destroy();
    stageCtl = null;
    previewBody.replaceChildren();
    previewBody.setAttribute("data-preview-state", preview.state);
    if (preview.state === "loading") {
      previewBody.append(skeleton(`files-preview-loading-${winId}`, { labelKey: "files.preview.loading" }));
      return;
    }
    if (preview.state === "failed") {
      previewBody.append(renderErrorBox(`files-preview-error-${winId}`, preview.refusal ?? {
        code: "INTERNAL",
        message: "",
      }, { rootClass: "files-refusal", rootRole: "alert" }));
      return;
    }
    if (preview.kind === "text") {
      previewBody.append(
        el("pre", {
          class: "files-preview-text",
          "data-testid": `files-preview-text-${winId}`,
        }, preview.text ?? ""),
      );
      return;
    }
    // A ready media pane mounts the interactive stage. Note the object
    // URL only exists for the LAST fetch of THIS pane generation — an
    // empty url here would be a state bug, and an empty src would render
    // a broken media element silently; render nothing instead.
    const url = previewUrls[previewUrls.length - 1] ?? "";
    if (url === "") return;
    stageCtl = mountPreviewStage(previewBody, {
      id: winId,
      kind: preview.kind === "image" ? "image" : preview.kind === "video" ? "video" : "audio",
      url,
      ...(preview.kind === "image" ? { name: preview.name } : {}),
      ...(preview.kind === "image" ? { onSwipe: onStageSwipe } : {}),
    });
  }

  /* --- unified open action + document surface (naslo-ajyh) ----------------- */
  /** THE open verdict for one entry: quick preview pane (image/video), the
   * document surface (text/markdown/csv/pdf/docx/xlsx), a friendly notice
   * (Office formats with no engine and no lightweight fallback), or the
   * download transfer. The registry is the single decision point — this
   * call site never inspects extensions itself. */
  function openEntry(entry: FileEntry): void {
    if (entry.isDir) {
      navigateTo(joinDisplayPath(currentPath, entry.name));
      return;
    }
    const plan = planOpen({ name: entry.name, size: entry.size }, caps);
    switch (plan.action) {
      case "quickPreview":
        openPreview(entry);
        return;
      case "document":
        void openDocument(entry, plan.viewer, plan.editable);
        return;
      case "officeMissing":
        // Honest fallback: no engine, no lightweight renderer — the notice
        // names it; the row's download affordance stays the way out.
        notify(t("files.doc.office.missing").replace("{ext}", plan.ext));
        return;
      case "download":
        enqueueDownload(rootId, currentPath, entry);
        return;
    }
  }

  async function openDocument(entry: FileEntry, viewer: DocumentViewerId, editable: boolean): Promise<void> {
    closeDoc();
    closePreview();
    docHost.replaceChildren();
    // The surface mounts its own skeleton while loading; the module import
    // is the lazy boundary (docView + its viewer libraries are dynamic).
    try {
      const { renderDocView } = await import("./docView.ts");
      const wirePath = displayToWirePath(joinDisplayPath(currentPath, entry.name));
      docCtl = renderDocView(docHost, {
        winId,
        rootId,
        displayPath: joinDisplayPath(currentPath, entry.name),
        wirePath,
        name: entry.name,
        size: entry.size,
        viewer,
        editable,
        onSaved: (res) => refreshEntryAfterSave(res),
        onDownload: () => enqueueDownload(rootId, currentPath, entry),
        onClose: () => closeDoc(),
      });
      render();
    } catch {
      // The lazy import itself failed (network/build): honest failure state.
      docHost.replaceChildren(renderErrorBox(`files-doc-open-error-${winId}`, {
        code: "INTERNAL",
        message: "",
      }, { rootClass: "files-refusal", rootRole: "alert" }));
      docHost.hidden = false;
    }
  }

  function closeDoc(): void {
    if (docCtl === null) return;
    docCtl.destroy();
    docCtl = null;
    docHost.replaceChildren();
    docHost.hidden = true;
    render();
  }

  /** Post-save listing refresh for the SAME window: size/modTime move to
   * the fresh observation (the thumbnail key carries modTime, so a stale
   * row can never serve the pre-save image). */
  function refreshEntryAfterSave(res: { path: string; size: number; modTime: string }): void {
    const name = res.path.split("/").pop() ?? "";
    for (const entry of entries) {
      if (entry.name === name) {
        entry.size = res.size;
        entry.modTime = res.modTime;
      }
    }
    render();
  }

  /* --- rendering ---------------------------------------------------------- */
  function renderCrumbs(): void {
    const segments = currentPath.split("/").filter((s) => s !== "");
    const parts: HTMLElement[] = [];
    // Root crumb: the root's FRIENDLY name (naslo-9o28c — the sidebar
    // carries the same name; a bare uid here was vocabulary only the
    // system could read). An unknown root (enumeration not landed) falls
    // back to the id verbatim — product data stays product data.
    const rootName = availableRoots.find((r) => r.id === rootId)?.name ?? rootId;
    const rootBtn = el("button", {
      type: "button",
      class: "files-crumb files-crumb-root",
      "data-testid": `files-crumb-${winId}-0`,
      title: rootName,
    }, rootName);
    rootBtn.addEventListener("click", () => navigateTo("/"));
    // 拖放(naslo-w8r0v):每级面包屑(含根)都是内部移动的合法落点;
    // 当前目录自身这一级由 planInternalDrop 判 SAME_DIR(typed toast)。
    attachInternalDropTarget(rootBtn, () => ({ kind: "dir", rootId, dirWire: "" }));
    parts.push(rootBtn);
    // 上一级按钮的显隐是路径事实(根目录没有上一级,naslo-9o28c)。
    parentDirBtn.hidden = currentPath === "/" || !canUseDirectoryActions();
    for (let i = 0; i < segments.length; i += 1) {
      const seg = segments[i];
      if (seg === undefined) break;
      parts.push(el("span", { class: "files-crumb-sep", "aria-hidden": "true" }, "/"));
      const btn = el("button", {
        type: "button",
        class: "files-crumb",
        "data-testid": `files-crumb-${winId}-${String(i + 1)}`,
      }, seg);
      const target = `/${segments.slice(0, i + 1).join("/")}`;
      btn.addEventListener("click", () => navigateTo(target));
      attachInternalDropTarget(btn, () => ({ kind: "dir", rootId, dirWire: displayToWirePath(target) }));
      parts.push(btn);
    }
    crumbs.replaceChildren(...parts);
  }

  function renderRootNavigation(): void {
    rootNav.replaceChildren();
    if (rootsError !== null && rootId !== "") {
      rootNav.append(renderErrorBox(`files-roots-error-${winId}`, rootsError, {
        rootClass: "files-refusal files-roots-refusal",
        retry: () => void loadRoots(),
      }));
    }
    if (availableRoots.length === 0) {
      if (rootsError !== null) return;
      rootNav.append(el("p", {
        class: "files-root-empty",
        "data-testid": `files-roots-empty-${winId}`,
        "data-i18n": rootsLoading ? "files.list.loading" : "files.roots.empty",
      }, t(rootsLoading ? "files.list.loading" : "files.roots.empty")));
      return;
    }
    for (const rootItem of availableRoots) {
      const selected = rootId === rootItem.id;
      const button = el("button", {
        type: "button",
        class: `files-location${selected ? " is-active" : ""}`,
        "data-testid": `files-root-${winId}-${rootItem.id}`,
        "data-root-id": rootItem.id,
        "aria-current": selected ? "page" : "false",
        "aria-label": rootItem.name,
        ...(archiveBusy ? { disabled: "true" } : {}),
      });
      const icon = el("span", { class: "files-location-icon", "aria-hidden": "true" });
      icon.append(functionalIcon("folder", { size: 18 }));
      button.append(icon, el("span", { class: "files-location-name" }, rootItem.name));
      button.addEventListener("click", () => selectRoot(rootItem.id));
      // 拖放(naslo-w8r0v):每个根条目都是落点(目标 = 该根的 "/")。
      // 同根 → 即时 move(其下当前目录为 "/" 时按 SAME_DIR 拒);跨根 →
      // 同一 move 提交管线携 dstRootId(202 Operation 面)。
      attachInternalDropTarget(button, () => ({ kind: "dir", rootId: rootItem.id, dirWire: "" }));
      rootNav.append(button);
    }
  }

  async function loadRoots(): Promise<void> {
    // Reentry gate (naslo-byqj): one enumeration in flight per window — a
    // second concurrent leg could resolve out of order and its (older)
    // answer would overwrite the newer parse of availableRoots/rootId.
    if (rootsInFlight) return;
    rootsInFlight = true;
    rootsLoading = true;
    rootsError = null;
    if (rootId === "") {
      error = null;
      errorSource = null;
      resolvingRoot = true;
    }
    render();
    try {
      const result = await listFileRoots();
      if (torn) return;
      availableRoots = result.roots;
      rootsError = null;
      rootsLoading = false;
      if (rootId === "") {
        const first = availableRoots[0];
        if (first === undefined) {
          resolvingRoot = false;
          noStorage = true;
          error = null;
          errorSource = null;
          render();
          return;
        }
        rootId = first.id; // the first covered Storage from the server's stable order
        noStorage = false;
      }
      resolvingRoot = false;
      error = null;
      errorSource = null;
      render();
      void load(true);
    } catch (err: unknown) {
      if (torn) return;
      rootsError = fileRefusalOf(err);
      rootsLoading = false;
      if (rootId === "") {
        resolvingRoot = false;
        error = rootsError;
        errorSource = "roots";
      }
      render();
      if (rootId !== "") void load(true);
    } finally {
      rootsInFlight = false;
    }
  }

  function selectRoot(nextRootId: string): void {
    if (nextRootId === rootId || archiveBusy) return;
    rootId = nextRootId;
    currentPath = "/";
    entries = [];
    cursor = "";
    complete = false;
    noStorage = false;
    autoPageBlocked = false;
    error = null;
    errorSource = null;
    // Same navigation rule as navigateTo: a fresh location starts
    // unfiltered (naslo-btdnk).
    filterText = "";
    filterInput.value = "";
    savedListScrollTop = 0;
    archivePathEdited = false;
    archiveSavePath.value = defaultArchivePath(archiveFormatSelect.value as "zip" | "tar.gz");
    closePreview();
    void load(true);
  }

  function render(updateVirtual = true): void {
    // The visible projection is recomputed FIRST, once per render: every
    // surface below (rows, grid, counts, selection chrome) reads the same
    // filtered set (naslo-btdnk).
    viewEntries = filterVisible(entries, filterText, showHidden);
    box.dataset["actionsAvailable"] = String(canUseDirectoryActions());
    renderRootNavigation();
    renderCrumbs();
    uploadBtn.disabled = !canUseDirectoryActions();
    uploadFolderBtn.disabled = !canUseDirectoryActions();
    emptyCta.disabled = !canUseDirectoryActions();
    reloadBtn.disabled = loading || resolvingRoot;
    renderArchiveControls();
    renderWriteControls();
    pathCode.textContent = currentPath;
    viewListBtn.setAttribute("aria-pressed", String(viewMode === "list"));
    viewListBtn.classList.toggle("is-active", viewMode === "list");
    viewGridBtn.setAttribute("aria-pressed", String(viewMode === "grid"));
    viewGridBtn.classList.toggle("is-active", viewMode === "grid");
    // 隐藏文件开关的三态投影(naslo-btdnk):aria-pressed 表达"当前显示
    // 隐藏文件",动作文案随状态翻转(显示↔隐藏),locale 切换由 render()
    // 统一重写。
    hiddenToggleBtn.setAttribute("aria-pressed", String(showHidden));
    const hiddenAriaKey = showHidden ? "files.hidden.hide.aria" : "files.hidden.show.aria";
    hiddenToggleBtn.setAttribute("data-i18n-aria", hiddenAriaKey);
    hiddenToggleBtn.setAttribute("aria-label", t(hiddenAriaKey));
    hiddenToggleBtn.title = t(hiddenAriaKey);
    // 排序控件的状态投影(naslo-nub6p):键随 sortState、方向词与 aria 随
    // 翻转状态重写(locale 切换由 data-i18n* 属性驱动的统一翻译重写)。
    // naslo-g30og:列表视图由列头承载排序(工具栏对让位);网格视图保留
    // 工具栏对(卡片无列可点)。
    const headerOwnsSort = viewMode === "list";
    sortKeySelect.hidden = headerOwnsSort;
    sortDirBtn.hidden = headerOwnsSort;
    sortKeySelect.value = sortState.key;
    const dirWordKey = sortState.order === "desc" ? "files.sort.dir.desc" : "files.sort.dir.asc";
    const dirAriaKey = sortState.order === "desc" ? "files.sort.dir.desc.aria" : "files.sort.dir.asc.aria";
    sortDirBtn.setAttribute("aria-pressed", String(sortState.order === "desc"));
    sortDirBtn.setAttribute("data-i18n", dirWordKey);
    sortDirBtn.setAttribute("data-i18n-aria", dirAriaKey);
    sortDirBtn.setAttribute("aria-label", t(dirAriaKey));
    sortDirBtn.title = t(dirWordKey);
    sortDirBtn.textContent = t(dirWordKey);
    // (listHeader visibility is projected where the list itself is, below.)
    for (const key of ["name", "size", "mtime"] as const) {
      const cell = headerCells[key];
      const arrow = headerArrow[key];
      if (cell === undefined || arrow === undefined) continue;
      const active = sortState.key === key;
      cell.setAttribute("aria-sort", active
        ? (sortState.order === "asc" ? "ascending" : "descending")
        : "none");
      cell.classList.toggle("is-active", active);
      arrow.textContent = active ? (sortState.order === "asc" ? "↑" : "↓") : "";
    }
    if (error === null) {
      errorBox.hidden = true;
      errorBox.replaceChildren();
    } else {
      errorBox.replaceChildren(renderErrorBox(`files-list-refusal-${winId}`, error, {
        rootClass: "files-refusal",
        retry: () => {
          if (errorSource === "roots") {
            void loadRoots();
          } else {
            autoPageBlocked = false;
            void load(true);
          }
        },
      }));
      errorBox.hidden = false;
    }
    const showLoading = (loading || resolvingRoot) && entries.length === 0;
    const showError = error !== null;
    const showPageContinuation = autoPageBlocked && !complete && !loading;
    const showEmpty = !loading && !resolvingRoot && !showError && !showPageContinuation && entries.length === 0 && !noStorage;
    const showNoStorage = !loading && !resolvingRoot && !showError && noStorage;
    // 过滤无匹配(naslo-btdnk):装载集非空而可见集为空——不是空目录,
    // 是过滤词(或隐藏轴)滤掉了全部;诚实提示,不冒充空目录文案。
    const showNoMatches = !loading && !resolvingRoot && !showError && !showPageContinuation &&
      !noStorage && !showEmpty && entries.length > 0 && viewEntries.length === 0;
    loadingEl.hidden = !showLoading;
    pageContinuation.hidden = !showPageContinuation;
    pageContinuationButton.hidden = cursor === "";
    pageContinuationButton.disabled = loading || cursor === "" || complete;
    emptyState.hidden = !showEmpty;
    emptyEl.hidden = !showEmpty;
    emptyCta.disabled = !canUseDirectoryActions();
    filterEmptyEl.hidden = !showNoMatches;
    // The copy node keeps its own hidden toggle (the no-storage test pins
    // it as the visibility signal); the wrapper carries the artwork+CTA.
    noStorageEl.hidden = !showNoStorage;
    noStorageState.hidden = !showNoStorage;
    // naslo-buf8: an error must not destroy LOADED rows. Hiding the list
    // kills its scroll box ([hidden] → display:none), which zeroes
    // scrollTop and wipes the virtual rows with it — a failed cursor
    // continuation leaves the loaded page as the honest data, so the
    // refusal renders as the in-place strip above the KEPT list (the
    // box and the list are siblings; both visible). Only an error with
    // no rows to keep (failed first page / roots enumeration) owns the
    // full surface. The autoPageBlocked no-retry guard is untouched.
    const surfacesHidden = docCtl !== null || showLoading || showEmpty || showNoStorage ||
      showNoMatches || (showError && entries.length === 0);
    docHost.hidden = docCtl === null;
    listEl.hidden = surfacesHidden || viewMode !== "list";
    // 列头随列表本体显隐(naslo-g30og):没有列表可排序的表面(加载骨架、
    // 空态、无存储、文档面)不渲染列头。
    listHeader.hidden = listEl.hidden;
    gridScroll.hidden = surfacesHidden || viewMode !== "grid";
    // 计数行随列表表面显隐(naslo-9o28c):当前可见集条数(naslo-btdnk;
    // 过滤收窄的是已装载集,不虚构目录总数),不虚构目录总数。
    listMeta.hidden = surfacesHidden;
    listMeta.textContent = t("files.list.count").replace("{count}", String(viewEntries.length));
    if (!gridScroll.hidden) renderGrid();
    if (updateVirtual) virtual.setCount(viewEntries.length);
  }

  /* --- actions ------------------------------------------------------------ */
  /** naslo-2edo: scroll offset captured when the list surface is swapped
   * for the grid. Hiding the list destroys its scroll box (files.css
   * [hidden] → display:none) and the browser zeroes scrollTop with it —
   * the mediaApp back-stack save/restore precedent (mediaApp.ts: capture
   * before the surface leaves, restore after it returns). */
  let savedListScrollTop = 0;

  function setViewMode(mode: "list" | "grid"): void {
    if (viewMode === mode) return;
    if (viewMode === "list") savedListScrollTop = listEl.scrollTop;
    viewMode = mode;
    saveViewMode(mode); // naslo-btdnk: the choice survives a reload
    const restoringList = mode === "list";
    render(!restoringList);
    if (restoringList) {
      // Restore AFTER the surface is unhidden (a hidden box has no scroll
      // range; the browser clamps the assignment to the content length —
      // the honest cap when a relist shrank the set). Configure once after
      // the offset is live: a real browser fires the scroll event for the
      // assignment asynchronously, so the virtual window cannot wait for it.
      listEl.scrollTop = savedListScrollTop;
      virtual.setCount(entries.length);
    }
  }
  viewListBtn.addEventListener("click", () => setViewMode("list"));
  viewGridBtn.addEventListener("click", () => setViewMode("grid"));
  pageContinuationButton.addEventListener("click", () => {
    if (loading || cursor === "" || complete) return;
    void load(false);
  });
  archiveFormatSelect.addEventListener("change", () => {
    if (!archivePathEdited) archiveSavePath.value = defaultArchivePath(archiveFormatSelect.value as "zip" | "tar.gz");
    renderArchiveControls();
  });
  archiveModeSelect.addEventListener("change", renderArchiveControls);
  archiveSavePath.addEventListener("input", () => { archivePathEdited = true; });
  archiveCreateBtn.addEventListener("click", () => { void createArchive(); });
  archiveCancelBtn.addEventListener("click", () => { void cancelArchive(); });
  reloadBtn.addEventListener("click", () => {
    autoPageBlocked = false;
    void load(true);
  });
  uploadBtn.addEventListener("click", () => {
    fileInput.click();
  });
  fileInput.addEventListener("change", () => {
    const selected = fileInput.files;
    if (selected === null || rootId === "") return;
    // One transfer per selected file; the runner owns execution and the
    // records survive this window closing.
    for (const f of Array.from(selected)) {
      enqueueUpload(f, rootId, currentPath);
    }
    fileInput.value = "";
  });
  uploadFolderBtn.addEventListener("click", () => {
    folderInput.click();
  });
  folderInput.addEventListener("change", () => {
    const selected = folderInput.files;
    folderInput.value = "";
    if (selected === null || selected.length === 0) return;
    if (rootId === "" || !canUseDirectoryActions()) return;
    // 同一棵树的提交腿:相对路径来自 webkitRelativePath,父目录先行
    // mkdir,再逐文件入队(submitUploadTree)。
    void submitUploadTree(folderUploadTree(Array.from(selected)));
  });
  // 剪贴板粘贴上传(naslo-398yo):Ctrl/Cmd+V 的 paste 事件携带文件时
  // 入现有上传队列(clipboardData.files/items → enqueueUpload)。与行间
  // 拖动=移动严格区隔:本腿只读剪贴板,不触碰任何 DnD 语义。文本粘贴
  // (无可上传文件)一律不接管——输入框内的原生粘贴不受影响。
  const onPasteFiles = (ev: Event): void => {
    if (torn || rootId === "" || !canUseDirectoryActions()) return;
    if (windowManager.getState().focusedWindowId !== winId) return;
    const target = ev.target;
    if (target instanceof HTMLElement &&
      (target.tagName === "INPUT" || target.tagName === "TEXTAREA" ||
        target.tagName === "SELECT" || target.getAttribute("contenteditable") === "true" ||
        target.isContentEditable)) {
      return;
    }
    const files = clipboardFilesOf((ev as ClipboardEvent).clipboardData);
    if (files.length === 0) return;
    ev.preventDefault();
    for (const f of files) enqueueUpload(f, rootId, currentPath);
  };
  document.addEventListener("paste", onPasteFiles);
  // 外部拖入上传的 listing 表面(naslo-w8r0v):列表、网格、空态与过滤
  // 空态——票面「listing 区(含空态)」。元素是稳定节点,监听器装配一次;
  // 行内目录落点由 renderRow/renderGridCard 的 attachInternalDropTarget
  // 装配(行随虚拟窗口重建)。
  attachExternalDropSurface(listEl);
  attachExternalDropSurface(gridScroll);
  attachExternalDropSurface(emptyState);
  attachExternalDropSurface(filterEmptyEl);

  // 空白处右键(naslo-g30og):目录级动词菜单——新建/上传/粘贴/刷新/显隐。
  // 行处理器先收到事件并 preventDefault(defaultPrevented 即“行已接管”);
  // 只有空白区域的右键落到这里。加载/无能力时不开(与行动词同门)。
  function buildBlankContextMenuItems(): readonly ContextMenuItem[] {
    const items: ContextMenuItem[] = [];
    items.push({
      label: t("files.menu.clipboardPaste"),
      iconName: "folder-input",
      disabled: !clipboardPasteReady(),
      onSelect: () => { void pasteFromClipboard(); },
    });
    items.push({
      label: t("files.write.new-folder"),
      iconName: "folder",
      disabled: writeBusy || !canUseDirectoryActions(),
      onSelect: () => { void runNewFolder(); },
    });
    items.push({
      label: t("files.write.new-file"),
      iconName: "file",
      disabled: writeBusy || !canUseDirectoryActions(),
      onSelect: () => { void runNewFile(); },
    });
    items.push({
      label: t("files.upload.button"),
      iconName: "upload",
      disabled: !canUseDirectoryActions(),
      onSelect: () => fileInput.click(),
    });
    items.push({
      label: t("files.reload.aria"),
      iconName: "refresh",
      onSelect: () => { void load(true); },
    });
    items.push({
      label: t(showHidden ? "files.hidden.hide.aria" : "files.hidden.show.aria"),
      iconName: "eye-off",
      onSelect: () => {
        showHidden = !showHidden;
        saveShowHidden(showHidden);
        render();
      },
    });
    return items;
  }

  function openBlankContextMenu(event: MouseEvent): void {
    if (event.defaultPrevented) return; // a row's own menu already opened
    if (!canUseDirectoryActions() || archiveBusy) return;
    event.preventDefault();
    contextMenu.open(event.clientX, event.clientY, buildBlankContextMenuItems());
  }
  listEl.addEventListener("contextmenu", openBlankContextMenu);
  gridScroll.addEventListener("contextmenu", openBlankContextMenu);

  /* --- SSE relisting -------------------------------------------------------- */
  let torn = false; // teardown 标(声明前移:连帧合并的 drain 闭包引用它,naslo-nro6f)
  // 连帧合并(naslo-nro6f):同目录多帧在同一事件循环轮内到达时合并成一
  // 次重列(微任务排程;并发重列互斥已有——load 的 seq + abort,这里补
  // 去抖,不加计时窗口)。帧谓词在到达时逐帧判定;drain 时窗口可能已导
  // 航——重列当前目录总是诚实行为。SSE 线协议零改动。
  const relistOnChangedFrames = createSseRelistCoalescer(() => {
    if (torn) return; // 拆卸后的迟到 drain 不再触发重列(teardown 已 abort + 推进 loadSeq)
    autoPageBlocked = false;
    void load(true);
  });
  const stopSse = subscribeFilesChanged({
    onChanged: (e) => {
      relistOnChangedFrames(e.rootId === rootId && changedDirAffects(e.path, currentPath));
    },
    onResync: () => {
      autoPageBlocked = false;
      void load(true);
    },
    // naslo-z1mu: the stream face died fatally (readyState=CLOSED, the
    // browser will not retry) while the session may still be valid — the
    // window would otherwise silently stop updating until a manual
    // reload. One honest relist NOW; no invented reason, and no pretend
    // live-updates afterward (the hint fires once per source lifetime).
    onStreamDead: () => {
      autoPageBlocked = false;
      void load(true);
    },
  });

  /* --- capability report (naslo-d9x.8) --------------------------------------- */
  // One shared fetch; when it lands the rows re-render with (or without)
  // their preview affordances. A refusal propagates to no one — the rows
  // simply keep rendering without preview entries until a later window
  // render retries the report (failed evidence is not cached evidence).
  previewClose.addEventListener("click", () => {
    closePreview();
  });
  galleryPrevBtn.addEventListener("click", () => galleryMove(-1));
  galleryNextBtn.addEventListener("click", () => galleryMove(1));
  // Escape closes the open preview pane — through the unified shortcut
  // registry (naslo-53j.5), overlay layer, active only while a pane is
  // actually open. The pane's own close button is the pointer path.
  const unregisterPreviewEscape = registerShortcut({
    id: "files.preview.escape",
    bindings: [{ key: "Escape" }],
    layer: SHORTCUT_LAYERS.overlay,
    active: () => preview !== null,
    handler: () => closePreview(),
  });
  // 图片画廊 ←/→(naslo-btdnk):overlay 层,仅当图片窗格开着且可见集里
  // 图片多于一张时激活;窗口须持焦点(两个 Files 窗各开一张图时按键只
  // 归焦点窗),且焦点不在列表/网格上(那里的方向键属于行间移动,行
  // 处理器先于注册表收到按键,双动作必须避免)。
  const galleryKeyboardEligible = (): boolean =>
    !torn && preview !== null && preview.kind === "image" &&
    windowManager.getState().focusedWindowId === winId &&
    !(document.activeElement instanceof Node &&
      (listEl.contains(document.activeElement) || gridScroll.contains(document.activeElement))) &&
    imageGalleryEntries().length > 1;
  const unregisterGalleryPrev = registerShortcut({
    id: "files.preview.gallery.prev",
    bindings: [{ key: "ArrowLeft" }],
    layer: SHORTCUT_LAYERS.overlay,
    active: galleryKeyboardEligible,
    handler: () => galleryMove(-1),
  });
  const unregisterGalleryNext = registerShortcut({
    id: "files.preview.gallery.next",
    bindings: [{ key: "ArrowRight" }],
    layer: SHORTCUT_LAYERS.overlay,
    active: galleryKeyboardEligible,
    handler: () => galleryMove(1),
  });
  // The document surface's Escape (registered after the pane's: within a
  // layer the most recent registration wins, so an open document takes the
  // key first; the pane path still fires when only the pane is open).
  const unregisterDocEscape = registerShortcut({
    id: "files.doc.escape",
    bindings: [{ key: "Escape" }],
    layer: SHORTCUT_LAYERS.overlay,
    active: () => docCtl !== null,
    handler: () => {
      docCtl?.handleClose();
    },
  });
  // Ctrl+A / ⌘A 全选(naslo-9o28c):直接选择范式的键盘腿。overlay 层 +
  // 三重门——本窗口持有焦点、没有打开的预览/文档面(编辑器内的原生
  // 全选不被劫持)、目录可操作。输入框聚焦时注册表本就不派发(默认
  // allowInInput=false),原生输入全选不受影响。
  const unregisterSelectAll = registerShortcut({
    id: "files.select.all",
    bindings: [
      { key: "a", ctrl: true },
      { key: "a", meta: true },
    ],
    layer: SHORTCUT_LAYERS.overlay,
    active: () => !torn && docCtl === null && preview === null &&
      canUseDirectoryActions() && windowManager.getState().focusedWindowId === winId,
    handler: () => {
      selectAllEntries();
    },
  });
  // 剪贴板/导航键(naslo-g30og):Ctrl/Cmd+C 复制、X 剪切、V 粘贴到当前目录,
  // Backspace 上一级,Ctrl/Cmd+F 聚焦过滤框——桌面文件管理器的肌肉记忆腿。
  // 三重门与 selectAll 相同(焦点窗、无预览/文档面、目录可操作);输入框
  // 聚焦时注册表本就不派发,原生复制/粘贴不受影响。
  const clipboardShortcutActive = (): boolean =>
    !torn && docCtl === null && preview === null &&
    windowManager.getState().focusedWindowId === winId;
  const unregisterClipCopy = registerShortcut({
    id: "files.clipboard.copy",
    bindings: [
      { key: "c", ctrl: true },
      { key: "c", meta: true },
    ],
    layer: SHORTCUT_LAYERS.overlay,
    active: clipboardShortcutActive,
    handler: () => copySelectionToClipboard("copy"),
  });
  const unregisterClipCut = registerShortcut({
    id: "files.clipboard.cut",
    bindings: [
      { key: "x", ctrl: true },
      { key: "x", meta: true },
    ],
    layer: SHORTCUT_LAYERS.overlay,
    active: clipboardShortcutActive,
    handler: () => copySelectionToClipboard("cut"),
  });
  const unregisterClipPaste = registerShortcut({
    id: "files.clipboard.paste",
    bindings: [
      { key: "v", ctrl: true },
      { key: "v", meta: true },
    ],
    layer: SHORTCUT_LAYERS.overlay,
    active: clipboardShortcutActive,
    handler: () => { void pasteFromClipboard(); },
  });
  const unregisterParentDir = registerShortcut({
    id: "files.nav.parent",
    bindings: [{ key: "Backspace" }],
    layer: SHORTCUT_LAYERS.overlay,
    active: clipboardShortcutActive,
    handler: () => {
      // Same semantics as the toolbar's 上一级 button; at the root there
      // is no parent — the key does nothing (no reload-as-noise).
      if (currentPath !== "/") parentDirBtn.click();
    },
  });
  const unregisterFilterFocus = registerShortcut({
    id: "files.filter.focus",
    bindings: [
      { key: "f", ctrl: true },
      { key: "f", meta: true },
    ],
    layer: SHORTCUT_LAYERS.overlay,
    active: clipboardShortcutActive,
    handler: () => filterInput.focus(),
  });
  void loadPreviewCapabilities()
    .then((report) => {
      if (torn) return;
      caps = report;
      render();
    })
    .catch(() => {
      // Honest absence: no capability report → no preview entries. The
      // next window render retries via the module cache reset.
    });

  /* --- lifecycle ------------------------------------------------------------ */
  const unsubLocale = languageStore.subscribe(() => {
    render();
  });
  const unsubWm = windowManager.subscribe(() => {
    // desktop.ts removes closed window DOM itself; this only drops the
    // component's own subscriptions/in-flight listing (transfers continue).
    if (!windowManager.getState().windows.some((w) => w.id === winId)) teardown();
  });
  function teardown(): void {
    if (torn) return;
    torn = true;
    closeArchiveDialog();
    stopSse();
    unsubLocale();
    unsubWm();
    unregisterPreviewEscape();
    unregisterGalleryPrev();
    unregisterGalleryNext();
    unregisterDocEscape();
    unregisterSelectAll();
    unregisterClipCopy();
    unregisterClipCut();
    unregisterClipPaste();
    unregisterParentDir();
    unregisterFilterFocus();
    contextMenu.destroy();
    document.removeEventListener("paste", onPasteFiles);
    for (const [key, callback] of thumbCallbacks) removeThumbnailListener(key, callback);
    thumbCallbacks.clear();
    archivePollAbort?.abort();
    archiveSubmitAbort?.abort();
    // naslo-s5747: this window was the only observer of its move/copy
    // mirrors. Rows that never settled land on the panel's uncertain
    // terminal — the server Operations keep running, and the panel's
    // CONFIRM (one observation) / ABANDON (stop tracking) settles the row
    // from there. Settled rows (committed/failed/aborted/uncertain) pass
    // untouched; the poll abort below ends only this window's own
    // observation.
    for (const id of operationTransferIds) {
      patchOperationMirrorUncertain(id);
    }
    operationTransferIds.clear();
    writePollAbort?.abort();
    writeSubmitAbort?.abort();
    // The destination browser and the properties face are dialog-local:
    // their requests stop with the window.
    writeDestBrowserSeq += 1;
    writeDestBrowserAbort?.abort();
    propertiesSeq += 1;
    propertiesAbort?.abort();
    loadSeq += 1;
    listAbort?.abort();
    docCtl?.destroy();
    docCtl = null;
    closePreview();
    // naslo-fbsv ⑤: the desktop removes the window's DOM tree, but the
    // tanstack virtualizer must be dropped by its owner (the photos app's
    // clearViewContent destroys its grid the same way) — the tree removal
    // alone is not the destroy path.
    virtual.destroy();
  }

  // Initial paint + first page. An unrooted key ("" = the launcher's plain
  // Files entry) resolves its root through the roots endpoint FIRST
  // (naslo-oivm.2: 先 list roots 再进第一个 Storage/空态) — the read plane
  // has no default root, so an empty enumeration renders the honest
  // no-storage state instead of a listing. A rooted key enters directly.
  render();
  void loadRoots();

  return box;
}
