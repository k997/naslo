/*
 * Photos App (issue naslo-6xx.5.1.1): the §6.13 product surface —
 * Timeline (virtualized bucket grid), Asset Viewer (zoom/video/details/
 * restore), upload queue with failure recovery, Favorites, Trash
 * (phase 1); Albums, Search, People, Memories, Map, External Libraries
 * (phase 2 views in views.ts).
 *
 * Window contract: singleton ("photos"); the component keeps the 53j.2
 * registry contract unchanged (root testid app-photos-{id}).
 *
 * Design-system discipline: every visual is composed from ui/dom.el +
 * styles/photos.css consuming ONLY --naslo-* tokens — zero third-party
 * frontend code, zero immich-web material (GPL hard line).
 *
 * UIP discipline: server refusals render in place verbatim
 * (formatRefusal) plus a short notify() supplement; the timeline's
 * bucket strings, asset names, EXIF/OCR facts are product data and
 * render verbatim.
 *
 * Face honesty (pinned to internal/api/photos.go): no trash listing is
 * projected (restore takes explicit ids / the viewer leg), favorite
 * state is displayed read-only (no mutation route), album membership
 * and sharing management are not projected — the views say so instead
 * of inventing controls.
 */
import "./../../styles/photos.css";
import { t, type CatalogKey } from "../../i18n.ts";
import type { WindowRecord } from "../../wm/types.ts";
import { el } from "../../ui/dom.ts";
import { confirmDialog } from "../../ui/confirm.ts";
import { notify } from "../../ui/notify.ts";
import { formatRefusal } from "../../ui/refusal.ts";
import {
  photosTimelineBuckets,
  photosTimelineBucket,
  photosAsset,
  photosThumbnailUrl,
  photosSearch,
  photosTrashRestore,
  photosTrashEmpty,
  photosErrorCode,
  photosErrorMessage,
  type PhotosAssetRef,
  type PhotosAssetView,
  type PhotosTimelineBucketView,
} from "../../api/photos.ts";
import { windowManager } from "../../wm/windowManager.ts";
import { functionalIcon, type FunctionalIconName } from "../../ui/icons/functionalIcons.ts";
import { createTimelineGrid, type TimelineGridHandle } from "./timelineGrid.ts";
import { createAssetViewer } from "./assetViewer.ts";
import {
  uploadQueueStore,
  stopUpload,
  retryUpload,
  dismissUpload,
  subscribeUploadSettled,
} from "./uploadQueue.ts";
import {
  photosFailureOf,
  photosFailureOrRefusal,
  openAdminSurface,
  photosStateReasonKey,
  photosStateRecovery,
  photosStateRecoveryLabelKey,
  type PhotosFailureRecovery,
} from "./errorStates.ts";
import { subscribePhotosChanged } from "../../api/sse.ts";
import { sessionStore } from "../../store/session.ts";
import {
  renderAlbumsView,
  renderSearchView,
  renderPeopleView,
  renderMemoriesView,
  renderMapView,
  renderLibrariesView,
  type ViewContext,
} from "./views.ts";
import { flatAssetGrid, loadingNote, emptyNote, scopeNote, refusalOf } from "./kit.ts";

/** Square timeline cell in px (MUST match photos.css .photos-cell in the
 * timeline grid path). */
export const PHOTOS_CELL_PX = 160;
const TIMELINE_BUCKET_LOAD_CONCURRENCY = 2;

/** Tab glyphs from the shared functional vocabulary (functionalIcons.ts).
 * naslo-9o28c (photos tab 图标): all nine views carry a glyph — every one
 * maps to a Lucide match close enough to aid recognition (timeline's
 * asset grid, favorites' heart, people's users, memories' activity pulse,
 * map's map; the map glyph itself joined the set for this ticket). The
 * label span beside each icon stays the only carrier of the meaning
 * (spec §4: an icon never works alone). */
const VIEW_ICONS: Partial<Record<PhotosViewId, FunctionalIconName>> = {
  timeline: "layout-grid",
  favorites: "heart",
  albums: "folder-open",
  search: "search",
  people: "users",
  memories: "activity",
  map: "map",
  libraries: "external-link",
  trash: "trash",
};

export type PhotosViewId =
  | "timeline"
  | "favorites"
  | "albums"
  | "search"
  | "people"
  | "memories"
  | "map"
  | "libraries"
  | "trash";

export const PHOTOS_VIEW_IDS: readonly PhotosViewId[] = [
  "timeline",
  "favorites",
  "albums",
  "search",
  "people",
  "memories",
  "map",
  "libraries",
  "trash",
];

/** The i18n keys this module depends on (compile-time guard; the test
 * pins every key against both catalogs). */
export const PHOTOS_COPY_KEYS: readonly CatalogKey[] = [
  "app.photos.title",
  "photos.view.timeline",
  "photos.view.favorites",
  "photos.view.albums",
  "photos.view.search",
  "photos.view.people",
  "photos.view.memories",
  "photos.view.map",
  "photos.view.libraries",
  "photos.view.trash",
  "photos.common.loading",
  "photos.common.empty",
  "photos.common.back",
  "photos.upload.button",
  "photos.upload.aria",
  "photos.upload.queueTitle",
  "photos.upload.state.pending",
  "photos.upload.state.hashing",
  "photos.upload.state.checking",
  "photos.upload.state.uploading",
  "photos.upload.state.done",
  "photos.upload.state.duplicate",
  "photos.upload.state.failed",
  "photos.upload.state.stopped",
  "photos.upload.state.uncertain",
  "photos.upload.action.retry",
  "photos.upload.action.stop",
  "photos.upload.action.dismiss",
  // Nine-state failure copy (naslo-6xx.10, integrated-apps/README.md
  // §9:223-239) — every key resolves in both catalogs (pinned below).
  "photos.state.backend_unavailable",
  "photos.state.backend_auth_invalid",
  "photos.state.mapping_missing",
  "photos.state.permission_denied",
  "photos.state.library_unavailable",
  "photos.state.backend_contract_mismatch",
  "photos.state.operation_uncertain",
  "photos.state.resource_expired",
  "photos.state.configuration_drift",
  "photos.state.action.retry",
  "photos.state.action.openLibraries",
  "photos.state.action.openSettings",
  "photos.favorites.scope",
  "photos.trash.restoreLabel",
  "photos.trash.restoreButton",
  "photos.trash.emptyButton",
  "photos.trash.emptyPrompt",
  "photos.trash.scope",
  "photos.trash.restoredNotice",
  "photos.timeline.bucketError",
  "photos.viewer.prevAria",
  "photos.viewer.nextAria",
  "photos.viewer.closeAria",
  "photos.viewer.loading",
  "photos.viewer.favorite",
  "photos.viewer.readonlyNote",
  "photos.viewer.restore",
  "photos.viewer.download",
  "photos.viewer.restoredNotice",
  "photos.viewer.fileCreatedAt",
  "photos.viewer.fileModifiedAt",
  "photos.viewer.duration",
  "photos.viewer.place",
  "photos.viewer.description",
  "photos.viewer.ocr",
  "photos.viewer.people",
  "photos.albums.scope",
  "photos.albums.nameLabel",
  "photos.albums.descLabel",
  "photos.albums.create",
  "photos.albums.open",
  "photos.albums.delete",
  "photos.albums.deletePrompt",
  "photos.albums.rename",
  "photos.albums.shared",
  "photos.albums.contents",
  "photos.albums.findAssets",
  "photos.albums.searchTermRequired",
  "photos.albums.addAsset",
  "photos.albums.removeAsset",
  "photos.albums.members",
  "photos.albums.shareUser",
  "photos.albums.shareRole",
  "photos.albums.share",
  "photos.albums.unshare",
  "photos.albums.role.owner",
  "photos.albums.role.editor",
  "photos.albums.role.viewer",
  "photos.search.termLabel",
  "photos.search.typeLabel",
  "photos.search.submit",
  "photos.search.typeAny",
  "photos.search.typeImage",
  "photos.search.typeVideo",
  "photos.people.open",
  "photos.memories.open",
  "photos.map.scope",
  "photos.map.noCity",
  "photos.libraries.scope",
  "photos.libraries.nameLabel",
  "photos.libraries.ownerLabel",
  "photos.libraries.folderLabel",
  "photos.libraries.exclLabel",
  "photos.libraries.create",
  "photos.libraries.scan",
  "photos.libraries.delete",
  "photos.libraries.deletePrompt",
  "photos.libraries.scanAccepted",
  "photos.libraries.scanRunning",
  "photos.libraries.scanIdle",
];

/** Renders one Photos window body. The component owns its listeners and
 * cleans up when the window record leaves the window manager. */
export function renderPhotosApp(record: WindowRecord): HTMLElement {
  const winId = record.id;

  const box = el("section", { class: "photos-app", "data-testid": `app-photos-${winId}` });
  const content = el("div", { class: "photos-content photos-content-grow", "data-testid": `photos-content-${winId}` });
  const uploadsPanel = el("div", { class: "photos-uploads", "data-testid": `photos-uploads-${winId}` });
  uploadsPanel.style.display = "none";

  /* --- viewer (one per window, over any view) -------------------------- */
  /** The flat asset context the viewer navigates within; every view that
   * opens an asset reports its current list here. */
  let viewerContext: readonly { id: string }[] = [];
  const viewer = createAssetViewer(box, {
    id: winId,
    fetchDetail: (id) => assetDetailCache(id),
    neighbors: () => viewerContext,
    onRestore: (id) => photosTrashRestore([id]),
    // naslo-6xx.31: restore success → the host re-syncs its faces (context
    //剔除 + affected bucket cache invalidated) before the viewer closes.
    onRestored: (id) => syncAfterRestore(id),
    // Nine-state recovery entries the viewer's own failure surface uses
    // (naslo-6xx.10): the viewer owns retry (it re-opens the asset).
    failureRecovery: {
      openLibraries: () => showView("libraries"),
      openSettings: openAdminSurface,
    },
  });

  /** Asset detail for the viewer (naslo-6xx.31): successful projections
   * are cached by id and in-flight requests deduped, so the viewer's
   * neighbor prefetch turns the actual prev/next into a cache hit. A
   * rejected fetch evicts itself — failures are never cached, the next
   * open re-fetches and surfaces the refusal honestly. The cache is
   * cleared wherever the view data is invalidated (view switch, SSE
   * refresh) and per-id on restore, so facts cannot outlive the
   * server's answer. */
  const detailCache = new Map<string, Promise<PhotosAssetView>>();
  function assetDetailCache(id: string): Promise<PhotosAssetView> {
    const hit = detailCache.get(id);
    if (hit !== undefined) return hit;
    const pending = photosAsset(id).catch((err: unknown) => {
      detailCache.delete(id);
      throw err;
    });
    detailCache.set(id, pending);
    return pending;
  }

  // naslo-ecpcn ②:管理 UI 的角色事实来自 sessionStore(服务端投影的
  // 产品角色),缺席/未知词形按非管理收口(mediaApp adminVisible 同款)。
  const adminVisible = sessionStore.getState().role === "ADMIN";
  const ctx: ViewContext = {
    winId,
    openAsset: (assetId, context) => {
      viewerContext = context;
      viewer.open(assetId);
    },
    openView: (view) => showView(view),
    adminVisible,
  };

  /* --- toolbar ---------------------------------------------------------- */
  // Two groups: view tabs on the left, verbs on the far side — a wrap
  // splits at the tab|action boundary instead of orphaning one button.
  const toolbar = el("div", { class: "photos-toolbar" });
  const tabsBox = el("div", { class: "photos-tabs", role: "tablist" });
  const tabButtons = new Map<PhotosViewId, HTMLElement>();
  for (const view of PHOTOS_VIEW_IDS) {
    const key: CatalogKey = `photos.view.${view}`;
    const btn = el("button", {
      type: "button",
      class: "photos-tab",
      "data-testid": `photos-tab-${view}-${winId}`,
      role: "tab",
      "aria-selected": "false",
    });
    const icon = VIEW_ICONS[view];
    if (icon !== undefined) btn.append(functionalIcon(icon, { size: 18 }));
    // The label span (not the button) carries data-i18n: applyI18n writes
    // textContent, which would wipe an icon appended to the same node.
    btn.append(el("span", { "data-i18n": key }, t(key)));
    btn.addEventListener("click", () => showView(view));
    tabButtons.set(view, btn);
    tabsBox.append(btn);
  }
  const actionsBox = el("div", { class: "photos-actions" });

  const uploadInput = el("input", {
    type: "file",
    class: "photos-upload-input",
    "data-testid": `photos-upload-input-${winId}`,
    multiple: "",
  });
  const uploadBtn = el("button", {
    type: "button",
    class: "photos-button photos-button-primary",
    "data-testid": `photos-upload-${winId}`,
    "aria-label": t("photos.upload.aria"),
    "data-i18n-aria": "photos.upload.aria",
  });
  uploadBtn.append(
    functionalIcon("upload", { size: 18 }),
    el("span", { "data-i18n": "photos.upload.button" }, t("photos.upload.button")),
  );
  uploadBtn.addEventListener("click", () => uploadInput.click());
  uploadInput.addEventListener("change", () => {
    const files = Array.from(uploadInput.files ?? []);
    if (files.length > 0) {
      uploadQueueStore.getState().enqueue(files);
      uploadsPanel.style.display = "";
    }
    uploadInput.value = "";
  });

  // The queue switch is an icon-only toggle: its aria-label rides
  // data-i18n-aria (re-resolved on locale switch) and aria-expanded
  // tracks the panel it controls.
  uploadsPanel.id = `photos-uploads-${winId}`;
  const uploadsToggle = el("button", {
    type: "button",
    class: "photos-button photos-icon-button",
    "data-testid": `photos-uploads-toggle-${winId}`,
    "aria-label": t("photos.upload.queueTitle"),
    "data-i18n-aria": "photos.upload.queueTitle",
    "aria-expanded": "false",
    "aria-controls": `photos-uploads-${winId}`,
  }, functionalIcon("tasks", { size: 18 }));
  uploadsToggle.addEventListener("click", () => {
    const opening = uploadsPanel.style.display === "none";
    uploadsPanel.style.display = opening ? "" : "none";
    uploadsToggle.setAttribute("aria-expanded", opening ? "true" : "false");
    renderUploads();
  });

  actionsBox.append(uploadBtn, uploadsToggle, uploadInput);
  toolbar.append(tabsBox, actionsBox);

  /* --- uploads panel ----------------------------------------------------- */
  function renderUploads(): void {
    uploadsPanel.replaceChildren();
    uploadsPanel.append(el("h3", { class: "photos-detail-title", "data-i18n": "photos.upload.queueTitle" }, t("photos.upload.queueTitle")));
    const items = uploadQueueStore.getState().list();
    if (items.length === 0) {
      uploadsPanel.append(emptyNote(`uploads-${winId}`));
      return;
    }
    for (const item of items) {
      const row = el("div", { class: "photos-upload-row", "data-testid": `photos-upload-${item.id}` });
      const name = el("span", { class: "photos-list-title" }, item.fileName);
      // operation_uncertain is NOT a failed completion (naslo-6xx.10):
      // the row's state label says the result is unconfirmed.
      const stateKey: CatalogKey = item.errorState === "operation_uncertain"
        ? "photos.upload.state.uncertain"
        : `photos.upload.state.${item.state}`;
      const state = el("span", { class: "photos-list-meta", "data-testid": `photos-upload-state-${item.id}` }, t(stateKey));
      row.append(name, state);
      if (item.errorCode !== undefined) {
        // Server refusal verbatim in place (UIP); the notify supplement
        // already fired at failure time.
        row.append(el("span", { class: "photos-list-meta" }, formatRefusal(item.errorCode, item.errorMessage ?? "")));
      }
      if (item.errorState !== undefined) {
        // Nine-state word (naslo-6xx.10): the actionable reason renders in
        // the row — a state word is never folded into the generic refusal.
        row.append(el("span", {
          class: "photos-list-meta",
          "data-testid": `photos-upload-stateword-${item.id}`,
          "data-i18n": photosStateReasonKey(item.errorState),
        }, t(photosStateReasonKey(item.errorState))));
      }
      if (item.state === "failed" || item.state === "stopped") {
        // backend_auth_invalid offers NO retry button: the stored backend
        // credentials are dead until an administrator re-takes over — a
        // retry would be a fake recovery (naslo-6xx.10).
        if (item.errorState !== "backend_auth_invalid") {
          const retry = el("button", {
            type: "button",
            class: "photos-button",
            "data-testid": `photos-upload-retry-${item.id}`,
            "data-i18n": "photos.upload.action.retry",
          }, t("photos.upload.action.retry"));
          retry.addEventListener("click", () => retryUpload(item.id));
          row.append(retry);
        }
      }
      if (item.errorState !== undefined) {
        const kind = photosStateRecovery(item.errorState);
        if (kind === "openLibraries" || kind === "openSettings") {
          const nav = el("button", {
            type: "button",
            class: "photos-button",
            "data-testid": `photos-upload-recovery-${item.id}`,
            "data-recovery": kind,
            "data-i18n": photosStateRecoveryLabelKey(kind),
          }, t(photosStateRecoveryLabelKey(kind)));
          nav.addEventListener("click", () => {
            if (kind === "openLibraries") showView("libraries");
            else openAdminSurface();
          });
          row.append(nav);
        }
      }
      if (item.state === "hashing" || item.state === "checking" || item.state === "uploading" || item.state === "pending") {
        const stop = el("button", {
          type: "button",
          class: "photos-button photos-button-danger",
          "data-testid": `photos-upload-stop-${item.id}`,
          "data-i18n": "photos.upload.action.stop",
        }, t("photos.upload.action.stop"));
        stop.addEventListener("click", () => {
          stopUpload(item.id);
          renderUploads();
        });
        row.append(stop);
      }
      if (item.state === "done" || item.state === "duplicate" || item.state === "failed" || item.state === "stopped") {
        const dismiss = el("button", {
          type: "button",
          class: "photos-button",
          "data-testid": `photos-upload-dismiss-${item.id}`,
          "data-i18n": "photos.upload.action.dismiss",
        }, t("photos.upload.action.dismiss"));
        dismiss.addEventListener("click", () => {
          dismissUpload(item.id);
          renderUploads();
        });
        row.append(dismiss);
      }
      uploadsPanel.append(row);
    }
  }

  const unsubscribeUploads = uploadQueueStore.subscribe(() => {
    if (uploadsPanel.style.display !== "none") renderUploads();
  });

  /* --- views -------------------------------------------------------------- */

  /** The in-app recovery face for nine-state failures (naslo-6xx.10):
   * retry re-runs the given load; library_unavailable opens the Libraries
   * view; mapping_missing opens the administration surface. */
  function appRecovery(retry: () => void): PhotosFailureRecovery {
    return {
      retry,
      openLibraries: () => showView("libraries"),
      openSettings: openAdminSurface,
    };
  }

  let grid: TimelineGridHandle | null = null;
  /** Bucket assets cache: timeBucket → refs (the wire's per-bucket face;
   * Naslo builds no client-side photo index beyond this cache). */
  const bucketAssets = new Map<string, PhotosAssetRef[]>();
  /** The SERVER's bucket order from the most recent setBuckets — the
   * ORDER AUTHORITY for the viewer's flat context (naslo-jatf). The Map
   * above inserts in per-bucket FETCH COMPLETION order (onBucketsVisible
   * issues the loads; a mid-scroll refresh or a drag-to-bottom mount
   * interleaves them), so iterating its insertion order scrambles viewer
   * prev/next across bucket boundaries relative to the grid. */
  let timelineBucketOrder: readonly string[] = [];
  const bucketsLoading = new Set<string>();
  const bucketQueue: Array<{ timeBucket: string; epoch: number; signal: AbortSignal }> = [];
  let bucketLoadsInFlight = 0;
  let currentView: PhotosViewId = "timeline";
  let timelineEpoch = 0;
  /** Abort surface for the CURRENT view generation's in-flight reads
   * (timeline buckets, per-bucket assets, favorites — the searchView.ts
   * seq+abort discipline, naslo-6xx.28): clearViewContent and
   * refreshTimeline kill them so a slow answer can neither hold the
   * transport hostage nor write into a cleared/switched view. */
  let viewLoadAbort: AbortController | null = null;
  /** Favorites' own seq: a re-entry into favorites re-renders the view,
   * so the currentView guard alone cannot catch a previous render's late
   * answer (favorites → timeline → favorites). */
  let favoritesSeq = 0;
  let timelineScroller: HTMLElement | null = null;
  let photosRefreshTimer: number | null = null;

  /** The current view generation's abort signal (created lazily; the
   * generation's loads share one controller). */
  function viewLoadSignal(): AbortSignal {
    if (viewLoadAbort === null) viewLoadAbort = new AbortController();
    return viewLoadAbort.signal;
  }

  function abortViewLoads(): void {
    viewLoadAbort?.abort();
    viewLoadAbort = null;
  }

  function setActiveTab(view: PhotosViewId): void {
    for (const [id, btn] of tabButtons) {
      const active = id === view;
      btn.classList.toggle("photos-tab-active", active);
      btn.setAttribute("aria-selected", active ? "true" : "false");
    }
  }

  function showView(view: PhotosViewId): void {
    currentView = view;
    setActiveTab(view);
    viewer.close();
    clearViewContent();
    renderViewContent(view);
  }

  function clearViewContent(): void {
    timelineEpoch += 1;
    favoritesSeq += 1; // invalidate an in-flight favorites load
    abortViewLoads();
    grid?.destroy();
    grid = null;
    timelineScroller = null;
    bucketAssets.clear();
    timelineBucketOrder = [];
    bucketsLoading.clear();
    bucketQueue.length = 0;
    detailCache.clear(); // naslo-6xx.31: cached facts die with the view data
    content.replaceChildren();
  }

  function renderViewContent(view: PhotosViewId): void {
    if (view === "timeline") renderTimeline();
    else if (view === "favorites") renderFavorites();
    else if (view === "trash") renderTrash();
    else if (view === "albums") renderAlbumsView(content, ctx);
    else if (view === "search") renderSearchView(content, ctx);
    else if (view === "people") renderPeopleView(content, ctx);
    else if (view === "memories") renderMemoriesView(content, ctx);
    else if (view === "map") renderMapView(content, ctx);
    else if (view === "libraries") renderLibrariesView(content, ctx);
  }

  function reloadCurrentView(): void {
    if (currentView === "timeline") {
      refreshTimeline();
      return;
    }
    // Keep the active view and any open viewer intact; only replace the
    // underlying view's data projection.
    clearViewContent();
    renderViewContent(currentView);
  }

  function schedulePhotosRefresh(): void {
    if (photosRefreshTimer !== null) window.clearTimeout(photosRefreshTimer);
    photosRefreshTimer = window.setTimeout(() => {
      photosRefreshTimer = null;
      reloadCurrentView();
    }, 120);
  }

  const unsubscribePhotosEvents = subscribePhotosChanged({
    onChanged: schedulePhotosRefresh,
    onResync: schedulePhotosRefresh,
  });
  const unsubscribeUploadSettled = subscribeUploadSettled(() => {
    schedulePhotosRefresh();
  });

  /* --- Timeline ---------------------------------------------------------- */

  function renderTimeline(): void {
    const scroller = el("div", {
      class: "photos-timeline",
      "data-testid": `photos-timeline-${winId}`,
    });
    timelineScroller = scroller;
    content.append(scroller);
    scroller.append(loadingNote(`timeline-${winId}`));
    requestTimelineBuckets();
  }

  function requestTimelineBuckets(): void {
    const epoch = ++timelineEpoch;
    const scroller = timelineScroller;
    if (scroller === null) return;
    void (async () => {
      try {
        const { buckets } = await photosTimelineBuckets({ signal: viewLoadSignal() });
        if (currentView !== "timeline" || epoch !== timelineEpoch || timelineScroller !== scroller) return;
        if (buckets.length === 0) {
          // naslo-ihh0: an empty library is an honest empty state, not a
          // 0-row scroll rectangle — the shared centered empty face every
          // other view answers with. A grid left by a previous generation
          // dies with the empty answer; the next non-empty refresh
          // rebuilds it (grid === null → the create branch below).
          grid?.destroy();
          grid = null;
          scroller.replaceChildren(emptyNote(`timeline-${winId}`));
          return;
        }
        if (grid === null) {
          scroller.replaceChildren();
          grid = createTimelineGrid(scroller, {
            cellPx: PHOTOS_CELL_PX,
            renderHeader: (timeBucket, count) => {
              const head = el("div", { class: "photos-timeline-header" });
              const label = el("span", { class: "photos-timeline-bucket" }, timeBucket);
              const n = el("span", { class: "photos-list-meta" }, String(count));
              head.append(label, n);
              return head;
            },
            renderCell: (cell) => {
              const node = el("button", {
                type: "button",
                class: "photos-cell",
                "data-testid": `photos-cell-${cell.timeBucket}-${String(cell.index)}`,
              });
              const asset = bucketAssets.get(cell.timeBucket)?.[cell.index];
              if (asset !== undefined) {
                const img = document.createElement("img");
                // 不用 loading="lazy":虚拟izer 的渲染窗口(可见行 ± overscan)
                // 本身就是懒加载边界,窗口外单元格根本不在 DOM 里。lazy 只会
                // 让窗口内靠下的单元格停在「未请求/在途」中间态——截图与
                // e2e 因此落在墙钟竞速上,且滚动回收把这些未决加载全部作废
                // (见下方 error 守卫)。
                // naslo-p72a (completing naslo-6xx.30): the bucket face now
                // projects the thumbhash word (columnar decode + adapter
                // projection), so the URL attaches c=<thumbhash> exactly
                // when the ref carries it. The upstream thumbnail answer is
                // hard-cached (max-age=86400 + SWR, live-pinned v3.2.4) —
                // this key is what makes a replaced asset visible on a
                // plain refresh. A wordless ref stays bare (honest
                // absence; no invented version word).
                img.src = photosThumbnailUrl(asset.id, "thumbnail", asset.thumbhash);
                img.alt = "";
                // naslo-fbsv ④: a failed thumbnail answer (404/401 …) must
                // not render as the same empty box as the unloaded
                // placeholder — the error flips the cell's state attribute
                // and the CSS failure skin keys off it (the filesApp thumb
                // failure marker is the precedent). No retry here: the
                // next refresh re-renders the cell from the bucket cache.
                //
                // 但「加载途中的 img 被虚拟izer 回收(replaceChildren)时,
                // Chromium 也会对已脱离文档的 img 发 error 事件」——字节应答
                // 照样落地进缓存,那不是缩略图的失败。只把仍附着在文档里的
                // img 的 error 记为失败皮肤;否则滚动/relayout 回收会让正常
                // 单元格批量误报红格(实测:最大化窗口触发 ResizeObserver
                // 重排,在途缩略图被移除,16+ 单元格误翻 failed)。
                img.addEventListener("error", () => {
                  if (!img.isConnected) return;
                  node.setAttribute("data-thumb-state", "failed");
                });
                node.append(img);
                node.setAttribute("data-asset-id", asset.id);
                node.addEventListener("click", () => {
                  ctx.openAsset(asset.id, flatContext());
                });
              }
              return node;
            },
            onBucketsVisible: (timeBuckets) => {
              for (const tb of timeBuckets) void loadBucket(tb);
            },
          });
        }
        // The server's bucket order is recorded WITH the layout it built
        // (grid rows and flatContext must read the same sequence); a
        // refresh's new answer replaces it wholesale.
        timelineBucketOrder = buckets.map((b) => b.timeBucket);
        grid.setBuckets(buckets);
      } catch (err: unknown) {
        if (currentView !== "timeline" || epoch !== timelineEpoch || timelineScroller !== scroller) return;
        grid?.destroy();
        grid = null;
        bucketAssets.clear();
        bucketsLoading.clear();
        bucketQueue.length = 0;
        // Nine-state word → reason + recovery entry; no word → the plain
        // verbatim refusal (无吞态, naslo-6xx.10). Retry re-enters the
        // timeline view (a fresh scroller, cache reset — never a stale
        // continuation stitched under the old surface).
        const face = photosFailureOrRefusal(err, `timeline-${winId}`, appRecovery(() => showView("timeline")));
        if (refusalOf(err).code === "NOT_FOUND") {
          // Service absent: the layered refusal inside the centered empty
          // state — the window should not read as "banner + blank".
          const empty = el("div", { class: "photos-empty photos-timeline-absent" });
          const art = el("div", { class: "photos-empty-art", "aria-hidden": "true" });
          art.append(functionalIcon("image-off", { size: 40 }));
          empty.append(art, face);
          scroller.replaceChildren(empty);
        } else {
          scroller.replaceChildren(face);
        }
      }
    })();
  }

  function refreshTimeline(): void {
    if (currentView !== "timeline") return;
    bucketAssets.clear();
    bucketsLoading.clear();
    bucketQueue.length = 0;
    detailCache.clear(); // naslo-6xx.31: cached facts die with the refresh
    // The cache is gone: the old generation's in-flight reads are dead
    // weight AND their late answers would be discarded anyway — abort.
    abortViewLoads();
    requestTimelineBuckets();
    grid?.refresh();
  }

  /** The full flat context across loaded buckets (viewer prev/next):
   * the SERVER's bucket order from the last setBuckets, filtered to the
   * buckets whose assets have landed — never the bucketAssets Map's
   * insertion (fetch completion) order (naslo-jatf). */
  function flatContext(): readonly { id: string }[] {
    const out: { id: string }[] = [];
    for (const tb of timelineBucketOrder) {
      const refs = bucketAssets.get(tb);
      if (refs === undefined) continue;
      for (const r of refs) out.push(r);
    }
    return out;
  }

  function loadBucket(tb: string): void {
    if (bucketsLoading.has(tb)) return;
    // Present AND non-empty = the cached answer. An empty entry is the
    // restore-sync placeholder (naslo-6xx.31): the bucket keeps its slot
    // while it re-loads, so it must be fetched again.
    const cached = bucketAssets.get(tb);
    if (cached !== undefined && cached.length > 0) return;
    const epoch = timelineEpoch;
    bucketsLoading.add(tb);
    bucketQueue.push({ timeBucket: tb, epoch, signal: viewLoadSignal() });
    pumpBucketLoads();
  }

  function pumpBucketLoads(): void {
    while (bucketLoadsInFlight < TIMELINE_BUCKET_LOAD_CONCURRENCY && bucketQueue.length > 0) {
      const job = bucketQueue.shift();
      if (job === undefined) return;
      if (currentView !== "timeline" || job.epoch !== timelineEpoch) {
        if (job.epoch === timelineEpoch) bucketsLoading.delete(job.timeBucket);
        continue;
      }
      bucketLoadsInFlight += 1;
      void loadBucketRequest(job.timeBucket, job.epoch, job.signal).finally(() => {
        if (job.epoch === timelineEpoch) bucketsLoading.delete(job.timeBucket);
        bucketLoadsInFlight -= 1;
        pumpBucketLoads();
      });
    }
  }

  async function loadBucketRequest(tb: string, epoch: number, signal: AbortSignal): Promise<void> {
    try {
      const bucket: PhotosTimelineBucketView = await photosTimelineBucket(tb, { signal });
      if (currentView !== "timeline" || epoch !== timelineEpoch) return;
      bucketAssets.set(tb, bucket.assets ?? []);
      if (currentView === "timeline") grid?.refresh();
    } catch (err: unknown) {
      if (currentView !== "timeline" || epoch !== timelineEpoch) return;
      // In-place per-bucket refusal: the bucket's cells stay empty and
      // the toolbar-level note carries the verbatim answer — plus, when
      // the envelope carries a nine-state word, that state's actionable
      // reason + recovery entry (naslo-6xx.10; a state word is never
      // folded into the generic note). No retry loop — the user can
      // scroll away and back (the bucket is dropped from the loading set
      // so a re-entry re-fetches), or use the recovery entry.
      const r = refusalOf(err);
      notify(formatRefusal(r.code, r.message), { kind: "error" });
      content.querySelector('[data-testid^="photos-timeline-note-"]')?.remove();
      // Layered in-place note (the errorBox posture, composed here because
      // the bucket prefix rides the verbatim line): the refusal line leads,
      // and when the envelope carries a nine-state word that state's
      // reason + recovery entry render beneath it — never folded into the
      // generic line (naslo-6xx.10).
      const note = el("div", {
        class: "photos-refusal photos-timeline-note",
        "data-testid": `photos-timeline-note-${winId}`,
      });
      note.append(el("span", {
        class: "photos-refusal-code",
      }, `${t("photos.timeline.bucketError")} ${tb}: ${formatRefusal(r.code, r.message)}`));
      if (photosFailureOf(err) !== null) {
        note.append(photosFailureOrRefusal(err, `bucket-${tb}`, appRecovery(() => void loadBucket(tb))));
      }
      content.append(note);
    }
  }

  /** naslo-6xx.31: restore success → the local faces re-sync with the
   * server instead of waiting for a manual view switch. The asset leaves
   * the viewer's flat context; every loaded timeline bucket that carried
   * it is invalidated and re-loaded (the grid re-renders from the SERVER's
   * answer, never from the stale cache — the re-fetch decides whether the
   * asset is still there); the restored asset's cached detail projection
   * is dropped (the next open re-fetches). Runs before the viewer closes
   * (the viewer calls onRestored first). */
  function syncAfterRestore(assetId: string): void {
    viewerContext = viewerContext.filter((a) => a.id !== assetId);
    for (const [tb, refs] of [...bucketAssets]) {
      if (refs.some((r) => r.id === assetId)) {
        // [] placeholder on the EXISTING key (naslo-6xx.31): the bucket
        // keeps its cache slot while it re-loads. flatContext's order no
        // longer rides the Map's insertion slots at all — the server-order
        // walk (timelineBucketOrder) is the authority — but keeping the
        // slot preserves the "present AND non-empty = cached" invariant
        // loadBucket re-fetches through.
        bucketAssets.set(tb, []);
        void loadBucket(tb);
      }
    }
    detailCache.delete(assetId);
  }

  /* --- Favorites ----------------------------------------------------------- */

  function renderFavorites(): void {
    content.append(scopeNote("photos.favorites.scope", `favorites-${winId}`));
    // The results surface + continuation offer (naslo-ihh0): the favorites
    // list paginates exactly like the Search view — a page larger than the
    // upstream page size must APPEND through the cursor word, never
    // silently truncate to the first page.
    const results = el("div", { class: "photos-content", "data-testid": `photos-favorites-results-${winId}` });
    const moreBtn = el("button", {
      type: "button",
      class: "photos-button",
      "data-testid": `photos-favorites-more-${winId}`,
      "data-i18n": "photos.search.loadMore",
      hidden: "true",
    }, t("photos.search.loadMore"));
    content.append(results, moreBtn);
    results.append(loadingNote(`favorites-${winId}`));

    /** The accumulated hits of the CURRENT favorites render plus the
     * upstream continuation word (naslo-ihh0). nextCursor === undefined =
     * end of pages — no button, no invented "there is more" (the Search
     * view's naslo-6xx.38 honest-absence posture). */
    let hits: PhotosAssetView[] = [];
    let nextCursor: string | undefined = undefined;
    /** In-flight guard: a second click while a page is loading is a
     * no-op — the cursor word only advances on an answered page. */
    let loadingPage = false;

    function renderGrid(): void {
      moreBtn.hidden = nextCursor === undefined || nextCursor === "" || hits.length === 0;
      results.replaceChildren(
        hits.length === 0 ? emptyNote(`favorites-${winId}`) : flatAssetGrid(hits, (id) => ctx.openAsset(id, hits), `favorites-${winId}`),
      );
    }

    /** The shared in-place failure face: retry re-enters the favorites
     * view (fresh load from the head — never a stale continuation). The
     * refusal replaces the results surface, so the continuation offer
     * goes with it. */
    function renderFailure(err: unknown): void {
      moreBtn.hidden = true;
      results.replaceChildren(photosFailureOrRefusal(err, `favorites-${winId}`, appRecovery(() => showView("favorites"))));
    }

    moreBtn.addEventListener("click", () => {
      if (loadingPage || nextCursor === undefined || nextCursor === "") return;
      // Load-more joins the SAME seq+abort guard as the head load
      // (naslo-6xx.28): a re-render (view re-entry, SSE refresh) moves
      // favoritesSeq AND aborts the shared view controller at the
      // transport — a superseded page's late answer writes nothing.
      const mySeq = ++favoritesSeq;
      loadingPage = true;
      void photosSearch({ favorite: true, cursor: nextCursor }, { signal: viewLoadSignal() }).then(({ assets, nextCursor: cursor }) => {
        if (mySeq !== favoritesSeq || currentView !== "favorites") return;
        hits = hits.concat(assets);
        nextCursor = cursor;
        renderGrid();
      }).catch((err: unknown) => {
        if (mySeq !== favoritesSeq || currentView !== "favorites") return;
        renderFailure(err);
      }).finally(() => {
        if (mySeq === favoritesSeq) loadingPage = false;
      });
    });

    // seq+abort (naslo-6xx.28): a re-render (view re-entry, SSE refresh)
    // supersedes the in-flight favorites search and aborts it at the
    // transport — its late answer never writes into the fresh surface.
    const mySeq = ++favoritesSeq;
    void (async () => {
      try {
        const { assets, nextCursor: cursor } = await photosSearch({ favorite: true }, { signal: viewLoadSignal() });
        if (mySeq !== favoritesSeq || currentView !== "favorites") return;
        hits = assets;
        nextCursor = cursor;
        renderGrid();
      } catch (err: unknown) {
        if (mySeq !== favoritesSeq || currentView !== "favorites") return;
        renderFailure(err);
      }
    })();
  }

  /* --- Trash ---------------------------------------------------------------- */

  function renderTrash(): void {
    // Honest scope: this wire face projects NO trash listing — the view
    // leads with that fact as an explanatory empty state (art + copy)
    // instead of inventing an index. The two wire legs are still here:
    // empty everything (strong confirm, the view's one forward action)
    // and restore explicit ids — the specialist's path, collapsed into a
    // secondary disclosure so "paste ids" never reads as the main move.
    const state = el("div", { class: "photos-empty photos-trash-state", "data-testid": `photos-trash-state-${winId}` });
    const art = el("div", { class: "photos-empty-art", "aria-hidden": "true" });
    art.append(functionalIcon("trash", { size: 40 }));
    state.append(
      art,
      el("p", { class: "photos-empty-title", "data-i18n": "photos.common.empty" }, t("photos.common.empty")),
      scopeNote("photos.trash.scope", `trash-${winId}`),
    );
    content.append(state);

    const restoreInput = el("input", {
      type: "text",
      class: "photos-input",
      "data-testid": `photos-trash-ids-${winId}`,
    });
    const restoreBtn = el("button", {
      type: "button",
      class: "photos-button",
      "data-testid": `photos-trash-restore-${winId}`,
      "data-i18n": "photos.trash.restoreButton",
    }, t("photos.trash.restoreButton"));
    const restoreRow = el("div", { class: "photos-form photos-advanced-form" });
    restoreRow.append(
      el("span", { class: "photos-form-label", "data-i18n": "photos.trash.restoreLabel" }, t("photos.trash.restoreLabel")),
      restoreInput,
      restoreBtn,
    );
    const advanced = el("details", { class: "photos-advanced", "data-testid": `photos-trash-advanced-${winId}` });
    advanced.append(
      el("summary", { "data-i18n": "photos.trash.restoreButton" }, t("photos.trash.restoreButton")),
      restoreRow,
    );

    restoreBtn.addEventListener("click", () => {
      const ids = restoreInput.value.split(/[\s,;]+/).map((s) => s.trim()).filter((s) => s !== "");
      if (ids.length === 0) return;
      void photosTrashRestore(ids).then(() => {
        restoreInput.value = "";
        notify(t("photos.trash.restoredNotice"), { kind: "info" });
      }).catch((err: unknown) => {
        notify(formatRefusal(photosErrorCode(err), photosErrorMessage(err)), { kind: "error" });
      });
    });

    const emptyBtn = el("button", {
      type: "button",
      class: "photos-button photos-button-danger",
      "data-testid": `photos-trash-empty-${winId}`,
      "data-i18n": "photos.trash.emptyButton",
    }, t("photos.trash.emptyButton"));
    emptyBtn.addEventListener("click", () => {
      void confirmDialog({
        tier: "strong",
        titleKey: "confirm.strong.title",
        message: t("photos.trash.emptyPrompt"),
        resourceName: t("photos.trash.emptyButton"),
      }).then((ok) => {
        if (!ok) return;
        void photosTrashEmpty().then(() => {
          // The emptied view would otherwise look identical to "nothing
          // happened" — the settled write gets its own notice.
          notify(t("photos.trash.emptiedNotice"), { kind: "info" });
        }).catch((err: unknown) => {
          notify(formatRefusal(photosErrorCode(err), photosErrorMessage(err)), { kind: "error" });
        });
      });
    });
    // Order inside the empty state: the view's one forward action (empty,
    // strong-confirmed), THEN the secondary restore disclosure — both live
    // in the centered column so they don't strand at the content edge.
    state.append(emptyBtn, advanced);
  }

  /* --- lifecycle ------------------------------------------------------------ */

  showView("timeline");

  /** Watches the window manager: when this record leaves, drop every
   * listener/request surface the component owns (the upload queue itself
   * is a module singleton and keeps running — closing the window never
   * kills an upload). The subscription removes itself on fire. */
  watchWindowRemoval(winId, () => {
    unsubscribeUploads();
    unsubscribePhotosEvents();
    unsubscribeUploadSettled();
    if (photosRefreshTimer !== null) {
      window.clearTimeout(photosRefreshTimer);
      photosRefreshTimer = null;
    }
    viewer.destroy();
    clearViewContent();
  });

  box.append(toolbar, content, uploadsPanel);
  return box;
}

/** Subscribes to the window-manager store and fires `onRemoved` once when
 * this window's record disappears. Returns the unsubscribe function (the
 * same pattern apps/filesApp uses for its SSE relisting lifecycle). */
function watchWindowRemoval(winId: string, onRemoved: () => void): () => void {
  let gone = false;
  const unsubscribe = windowManager.subscribe(() => {
    if (gone) return;
    if (!windowManager.getState().windows.some((w) => w.id === winId)) {
      gone = true;
      unsubscribe();
      onRemoved();
    }
  });
  return unsubscribe;
}
