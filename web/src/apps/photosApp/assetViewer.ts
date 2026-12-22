/*
 * Asset Viewer (issue naslo-6xx.5.1.1): the full-window overlay that
 * shows one asset — preview/original playback, zoom, prev/next across the
 * current context, the verbatim detail projection (EXIF facts, OCR,
 * people, description), and the trash-restore leg.
 *
 * Wire honesty (all pinned to internal/api/photos.go):
 *   - The preview rides the streaming thumbnail route (size=preview),
 *     video rides /video (Range/206 is the server's job — the <video>
 *     element's native range requests pass through untouched).
 *   - isFavorite is DISPLAYED, not toggled: this wire face projects no
 *     favorite-mutation route (§6.15) — the viewer renders the fact and
 *     says so, it never pretends a control exists.
 *   - Restore (POST /api/photos/trash/restore with this id) is offered
 *     through the injected onRestore — the face projects no trash
 *     listing, so the viewer is where a known asset id meets the
 *     restore leg.
 *   - Detail facts render verbatim (UIP): file names, timestamps,
 *     city/country, description, OCR text, people names are product
 *     data from Immich (§6.11), never catalog copy.
 *
 * Dialog focus discipline (naslo-tmao): the overlay declares
 * role=dialog aria-modal, so it OWNS the keyboard while open — open()
 * takes focus (close button), Tab cycles the viewer's tabbables, close()
 * restores the opener. This is a minimal in-viewer trap on purpose: the
 * Zag dialog machine (confirm.ts's mechanism) couples its trap to
 * document-modal chrome (body pointer-events freeze / scroll lock via
 * modal:true, or outside-click swallowing via modal:false's trap), and
 * this overlay is an IN-WINDOW pane (position:absolute within the app
 * box; shortcut registry layer `overlay`), not a document-level modal —
 * the desktop around it must stay live. ←/→/Esc keep riding the
 * shortcut registry either way.
 */
import { t, type CatalogKey } from "../../i18n.ts";
import { el } from "../../ui/dom.ts";
import { notify } from "../../ui/notify.ts";
import { formatRefusal } from "../../ui/refusal.ts";
import { registerShortcut, SHORTCUT_LAYERS } from "../../shortcuts/shortcuts.ts";
import {
  photosThumbnailUrl,
  photosVideoUrl,
  photosOriginalUrl,
  photosErrorCode,
  photosErrorMessage,
} from "../../api/photos.ts";
import { photosFailureOrRefusal } from "./errorStates.ts";
import { functionalIcon } from "../../ui/icons/index.ts";
import type { PhotosAssetRef, PhotosAssetView } from "../../api/photos.ts";

/** Zoom bounds (pin: ZOOM_MIN ≤ scale ≤ ZOOM_MAX; wheel/buttons clamp). */
export const ZOOM_MIN = 1;
export const ZOOM_MAX = 8;
export const ZOOM_STEP = 1.5;

/** The tabbable vocabulary for the viewer's Tab cycle, in DOM order (the
 * same shape @zag-js/dom-query's focusableSelector spells — inlined here
 * because the viewer runs a minimal in-viewer trap, not the dialog
 * machine; see the open() comment for that 裁决). */
const FOCUSABLE_SELECTOR = [
  "a[href]",
  "button:not([disabled])",
  "input:not([type='hidden']):not([disabled])",
  "select:not([disabled])",
  "textarea:not([disabled])",
  "[tabindex]:not([tabindex='-1'])",
].join(", ");

export interface AssetViewerDeps {
  /** Loads the detail projection (api.photosAsset). */
  fetchDetail: (assetId: string) => Promise<PhotosAssetView>;
  /** The flat asset list the viewer navigates within (the context the
   * grid/search/album view is showing). */
  neighbors: () => readonly PhotosAssetRef[];
  /** The trash-restore leg (api.photosTrashRestore). Absent = the viewer
   * renders no restore control (honest: no invented actions). */
  onRestore?: (assetId: string) => Promise<void>;
  /** Called after a SUCCESSFUL restore, before the viewer closes
   * (naslo-6xx.31): the host drops the asset from its context and
   * invalidates the affected caches so its faces re-sync with the server.
   * Absent = the viewer still closes; only the toast remains. */
  onRestored?: (assetId: string) => void;
  /** Nine-state recovery entries (naslo-6xx.10) for states whose recovery
   * lies outside the viewer (library_unavailable → the Libraries view,
   * mapping_missing → the administration surface). The viewer owns retry
   * itself: it re-opens the current asset. Absent = those two entries
   * render as guidance text only (no dead buttons). */
  failureRecovery?: { openLibraries: () => void; openSettings: () => void };
  /** Testid suffix (the window id). */
  id: string;
}

export interface AssetViewerHandle {
  /** Opens (or re-opens) the viewer for one asset id. */
  open: (assetId: string) => void;
  close: () => void;
  destroy: () => void;
  isOpen: () => boolean;
}

/** Builds the viewer overlay (hidden until open()). The caller appends
 * the returned root into its own body; the viewer owns its listeners and
 * cleans them up on destroy(). */
export function createAssetViewer(host: HTMLElement, deps: AssetViewerDeps): AssetViewerHandle {
  const root = el("section", {
    class: "photos-viewer",
    "data-testid": `photos-viewer-${deps.id}`,
    role: "dialog",
    "aria-modal": "true",
    // Dialog-container anchor: focusable only programmatically (the trap
    // fallback, and what a screen reader re-lands on) — the same tabIndex
    // the Zag dialog machine puts on its content element.
    tabindex: "-1",
  });
  root.style.display = "none";

  const stage = el("div", { class: "photos-viewer-stage", "data-testid": `photos-viewer-stage-${deps.id}` });
  const toolbar = el("div", { class: "photos-viewer-toolbar" });
  const details = el("aside", {
    class: "photos-viewer-details",
    "data-testid": `photos-viewer-details-${deps.id}`,
  });

  const prevBtn = el("button", {
    type: "button",
    class: "photos-viewer-nav",
    "data-testid": `photos-viewer-prev-${deps.id}`,
    "aria-label": t("photos.viewer.prevAria"),
  }, functionalIcon("chevron-left"));
  const nextBtn = el("button", {
    type: "button",
    class: "photos-viewer-nav",
    "data-testid": `photos-viewer-next-${deps.id}`,
    "aria-label": t("photos.viewer.nextAria"),
  }, functionalIcon("chevron-right"));
  const closeBtn = el("button", {
    type: "button",
    class: "photos-viewer-close",
    "data-testid": `photos-viewer-close-${deps.id}`,
    "aria-label": t("photos.viewer.closeAria"),
  }, functionalIcon("close"));

  // naslo-s5747 (viewer 残留文本字形 → Lucide):the ± text glyphs become
  // real Lucide zoom glyphs; the reset keeps its "1:1" TEXT — that string
  // is the zoom-ratio semantics, not a glyph. The aria-labels ride the
  // shared catalog zoom vocabulary (files.doc.zoom.*) so the icon-only
  // buttons keep an accessible name (an icon is never the only carrier).
  const zoomOut = el("button", {
    type: "button",
    class: "photos-viewer-zoom",
    "data-testid": `photos-viewer-zoom-out-${deps.id}`,
    "aria-label": t("files.doc.zoom.out"),
    "data-i18n-aria": "files.doc.zoom.out",
  }, functionalIcon("zoom-out"));
  const zoomReset = el("button", { type: "button", class: "photos-viewer-zoom", "data-testid": `photos-viewer-zoom-reset-${deps.id}` }, "1:1");
  const zoomIn = el("button", {
    type: "button",
    class: "photos-viewer-zoom",
    "data-testid": `photos-viewer-zoom-in-${deps.id}`,
    "aria-label": t("files.doc.zoom.in"),
    "data-i18n-aria": "files.doc.zoom.in",
  }, functionalIcon("zoom-in"));
  // Download-original leg (streaming GET; session cookie rides along, the
  // browser's save flow does the rest). The suggested filename fills in
  // from the detail projection once loaded.
  const download = document.createElement("a");
  download.className = "photos-viewer-zoom";
  download.setAttribute("data-testid", `photos-viewer-download-${deps.id}`);
  download.setAttribute("aria-label", t("photos.viewer.download"));
  download.setAttribute("data-i18n-aria", "photos.viewer.download");
  download.append(functionalIcon("download"));

  // naslo-g30og: fullscreen (the Fullscreen API on the viewer root) and
  // the details-panel toggle — the stage can take the whole screen, and
  // the details column is a choice, not a tax on viewport height.
  const fullscreen = el("button", {
    type: "button",
    class: "photos-viewer-zoom",
    "data-testid": `photos-viewer-fullscreen-${deps.id}`,
    "aria-label": t("photos.viewer.fullscreen"),
    "data-i18n-aria": "photos.viewer.fullscreen",
  }, functionalIcon("maximize"));
  const detailsToggle = el("button", {
    type: "button",
    class: "photos-viewer-zoom",
    "data-testid": `photos-viewer-details-toggle-${deps.id}`,
    "aria-label": t("photos.viewer.details"),
    "data-i18n-aria": "photos.viewer.details",
    "aria-pressed": "true",
  }, functionalIcon("info"));

  const errorBox = el("div", { class: "photos-viewer-error", "data-testid": `photos-viewer-error-${deps.id}` });

  toolbar.append(prevBtn, zoomOut, zoomReset, zoomIn, fullscreen, download, detailsToggle, nextBtn, closeBtn);
  root.append(stage, errorBox, toolbar, details);

  let currentId: string | null = null;
  let scale = 1;
  /** naslo-g30og: zoomed panning — translate offsets applied with the
   * scale in one transform; 1:1 always means the centered origin. */
  let panX = 0;
  let panY = 0;
  let media: HTMLElement | null = null;
  let destroyed = false;
  /** naslo-tmao: the element that held focus when the viewer opened —
   * the restore target for close(). */
  let restoreEl: HTMLElement | null = null;

  function applyTransform(): void {
    if (media !== null) media.style.transform = `translate(${String(panX)}px, ${String(panY)}px) scale(${String(scale)})`;
    stage.classList.toggle("is-pannable", scale > 1);
  }

  function setScale(next: number): void {
    scale = Math.min(ZOOM_MAX, Math.max(ZOOM_MIN, next));
    if (scale === ZOOM_MIN) {
      panX = 0;
      panY = 0;
    }
    applyTransform();
  }

  /** naslo-tmao Tab containment: while the viewer is open, Tab/Shift+Tab
   * cycle the viewer's own tabbables (DOM order, wrapping). The root
   * declared aria-modal — this is the keyboard half of that promise.
   * Scope is deliberate on two axes: ONLY Tab is handled (←/→/Esc keep
   * riding the unified shortcut registry, registry layer `overlay`), and
   * the trap acts only while focus already sits inside THIS viewer (or
   * has fallen nowhere specific — body — when a focused control was
   * replaced mid-load). Focus owned by another surface — another
   * window's viewer, for two Photos windows can be open at once — is
   * left entirely alone; each open viewer's trap arbitrates over its own
   * focus, so two armed traps never fight over one keystroke. */
  function onTrapKeydown(e: KeyboardEvent): void {
    if (e.key !== "Tab" || root.style.display === "none") return;
    const active = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    if (active !== document.body && (active === null || !root.contains(active))) return;
    const focusables = [...root.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR)];
    e.preventDefault();
    if (focusables.length === 0) {
      root.focus();
      return;
    }
    const idx = focusables.indexOf(active);
    // idx === -1 (focus on body after a node swap) enters at the near
    // edge — the same near-edge rule the Zag dialog trap applies.
    const next = idx === -1
      ? (e.shiftKey ? focusables[focusables.length - 1] : focusables[0])
      : focusables[(idx + (e.shiftKey ? -1 : 1) + focusables.length) % focusables.length];
    if (next !== undefined) next.focus();
  }

  function close(): void {
    const wasOpen = root.style.display !== "none";
    currentId = null;
    root.style.display = "none";
    stage.replaceChildren();
    details.replaceChildren();
    errorBox.replaceChildren();
    media = null;
    scale = 1;
    panX = 0;
    panY = 0;
    stage.classList.remove("is-pannable");
    if (wasOpen) {
      document.removeEventListener("keydown", onTrapKeydown);
      // naslo-tmao: restore the opener's focus — but only while focus
      // still sits inside the viewer (or nowhere specific): focus that
      // legitimately moved elsewhere is not ours to yank back.
      const active = document.activeElement;
      const ours = active === null || active === document.body || root.contains(active);
      if (restoreEl !== null && restoreEl.isConnected && ours) restoreEl.focus();
      restoreEl = null;
    }
  }

  function renderDetail(asset: PhotosAssetView): void {
    details.replaceChildren();
    const title = el("h3", { class: "photos-viewer-filename" }, asset.originalFileName ?? asset.id);
    details.append(title);
    // The download leg binds the streaming original URL; the filename
    // comes from the wire projection (product data, verbatim).
    download.setAttribute("href", photosOriginalUrl(asset.id));
    download.setAttribute("download", asset.originalFileName ?? asset.id);
    if (asset.isFavorite === true) {
      details.append(el("p", { class: "photos-viewer-favorite", "data-i18n": "photos.viewer.favorite" }, t("photos.viewer.favorite")));
    }
    if (asset.fileCreatedAt !== undefined && asset.fileCreatedAt !== "") {
      details.append(detailRow("photos.viewer.fileCreatedAt", asset.fileCreatedAt));
    }
    if (asset.fileModifiedAt !== undefined && asset.fileModifiedAt !== "") {
      details.append(detailRow("photos.viewer.fileModifiedAt", asset.fileModifiedAt));
    }
    if (asset.duration !== undefined && asset.duration !== "") {
      details.append(detailRow("photos.viewer.duration", asset.duration));
    }
    if (asset.city !== undefined && asset.city !== "" || asset.country !== undefined && asset.country !== "") {
      const place = [asset.city, asset.country].filter((v) => v !== undefined && v !== "").join(", ");
      details.append(detailRow("photos.viewer.place", place));
    }
    if (asset.description !== undefined && asset.description !== "") {
      details.append(detailRow("photos.viewer.description", asset.description));
    }
    if (asset.ocr !== undefined && asset.ocr !== "") {
      details.append(detailRow("photos.viewer.ocr", asset.ocr));
    }
    const people = asset.people ?? [];
    if (people.length > 0) {
      const names = people.map((p) => (p.name !== undefined && p.name !== "" ? p.name : p.id)).join(", ");
      details.append(detailRow("photos.viewer.people", names));
    }
    // Honest face note: the favorite state is a fact here, not a
    // control — this wire projects no favorite mutation route.
    details.append(el("p", { class: "photos-viewer-note", "data-i18n": "photos.viewer.readonlyNote" }, t("photos.viewer.readonlyNote")));
    if (deps.onRestore !== undefined) {
      const restore = el("button", {
        type: "button",
        class: "photos-viewer-restore",
        "data-testid": `photos-viewer-restore-${deps.id}`,
        "data-i18n": "photos.viewer.restore",
      }, t("photos.viewer.restore"));
      restore.addEventListener("click", () => {
        if (currentId === null || deps.onRestore === undefined) return;
        // Capture the id the wire call is made with: a mid-flight
        // navigation must not close the WRONG asset's viewer (naslo-6xx.31).
        const restoredId = currentId;
        void deps.onRestore(restoredId).then(() => {
          // Host-owned sync first (context剔除 + cache invalidation), then
          // the viewer closes on the restored asset — a restore success
          // leaves the viewer showing a removed asset otherwise. A refused
          // restore changes nothing: the viewer stays, the refusal renders.
          deps.onRestored?.(restoredId);
          if (currentId === restoredId) close();
          notify(t("photos.viewer.restoredNotice"), { kind: "info" });
        }).catch((err: unknown) => {
          const code = photosErrorCode(err);
          const message = photosErrorMessage(err);
          notify(formatRefusal(code, message), { kind: "error" });
        });
      });
      details.append(restore);
    }
  }

  function renderMedia(asset: PhotosAssetView): void {
    stage.replaceChildren();
    if (asset.type === "VIDEO") {
      const video = document.createElement("video");
      video.className = "photos-viewer-media";
      video.setAttribute("data-testid", `photos-viewer-video-${deps.id}`);
      video.controls = true;
      video.src = photosVideoUrl(asset.id);
      media = video;
    } else {
      const img = document.createElement("img");
      img.className = "photos-viewer-media";
      img.setAttribute("data-testid", `photos-viewer-img-${deps.id}`);
      img.alt = asset.originalFileName ?? asset.id;
      // naslo-6xx.30: c=<thumbhash> cache key when the detail projection
      // carries the word (the placeholder render passes none — honest
      // absence until the facts face answers).
      img.src = photosThumbnailUrl(asset.id, "preview", asset.thumbhash);
      media = img;
    }
    // Native image drag would fight pointer panning (naslo-g30og).
    if (media instanceof HTMLImageElement) media.draggable = false;
    applyTransform();
    stage.append(media);
  }

  async function load(assetId: string): Promise<void> {
    errorBox.replaceChildren();
    details.replaceChildren(el("p", { class: "photos-viewer-loading", "data-i18n": "photos.viewer.loading" }, t("photos.viewer.loading")));
    // Placeholder media immediately: the streaming routes are the
    // latency face, the detail projection is the facts face.
    renderMedia({ id: assetId, type: "IMAGE", isFavorite: false });
    try {
      const asset = await deps.fetchDetail(assetId);
      if (currentId !== assetId || destroyed) return; // a newer open won
      renderDetail(asset);
      renderMedia(asset);
    } catch (err: unknown) {
      if (currentId !== assetId || destroyed) return;
      // Nine-state word → reason + recovery entry (naslo-6xx.10): the
      // viewer's own retry re-opens THIS asset; the two navigation entries
      // pass through when the host provided them, otherwise those states render guidance text
      // only (no dead buttons). No word → the plain verbatim refusal.
      // 无吞态.
      const external = deps.failureRecovery;
      errorBox.replaceChildren(photosFailureOrRefusal(err, `viewer-${deps.id}`, {
        retry: () => {
          if (currentId !== null) open(currentId);
        },
        ...(external !== undefined
          ? { openLibraries: external.openLibraries, openSettings: external.openSettings }
          : {}),
      }));
      details.replaceChildren();
    }
  }

  function move(delta: number): void {
    if (currentId === null) return;
    const list = deps.neighbors();
    const idx = list.findIndex((a) => a.id === currentId);
    if (idx === -1) return;
    const next = idx + delta;
    if (next < 0 || next >= list.length) return;
    const target = list[next];
    if (target === undefined) return;
    open(target.id);
  }

  prevBtn.addEventListener("click", () => move(-1));
  nextBtn.addEventListener("click", () => move(1));
  closeBtn.addEventListener("click", close);
  zoomIn.addEventListener("click", () => setScale(scale * ZOOM_STEP));
  zoomOut.addEventListener("click", () => setScale(scale / ZOOM_STEP));
  zoomReset.addEventListener("click", () => setScale(1));
  stage.addEventListener("wheel", (e) => {
    e.preventDefault();
    setScale(e.deltaY < 0 ? scale * ZOOM_STEP : scale / ZOOM_STEP);
  });
  // Zoomed panning (naslo-g30og): Pointer Events with capture — one hand
  // drag moves the media while scale > 1; at 1:1 the stage is inert (a
  // drag at 1:1 is an accidental gesture, not a pan).
  let panning = false;
  let panPointerId: number | null = null;
  let panStartX = 0;
  let panStartY = 0;
  let panOriginX = 0;
  let panOriginY = 0;
  stage.addEventListener("pointerdown", (e) => {
    if (scale <= ZOOM_MIN || media === null) return;
    if (!(e.target instanceof Node) || !media.contains(e.target)) return;
    panning = true;
    panPointerId = e.pointerId;
    panStartX = e.clientX;
    panStartY = e.clientY;
    panOriginX = panX;
    panOriginY = panY;
    try {
      stage.setPointerCapture?.(e.pointerId);
    } catch {
      // Engines that reject synthetic/inactive pointer ids: the pan still
      // works through the move/up listeners on the stage.
    }
  });
  stage.addEventListener("pointermove", (e) => {
    if (!panning || e.pointerId !== panPointerId) return;
    panX = panOriginX + (e.clientX - panStartX);
    panY = panOriginY + (e.clientY - panStartY);
    applyTransform();
  });
  const endPan = (e: PointerEvent): void => {
    if (e.pointerId !== panPointerId) return;
    panning = false;
    panPointerId = null;
    try {
      stage.releasePointerCapture?.(e.pointerId);
    } catch {
      // See setPointerCapture above.
    }
  };
  stage.addEventListener("pointerup", endPan);
  stage.addEventListener("pointercancel", endPan);
  // Double-click = the desktop reset convention: back to 1:1, centered.
  stage.addEventListener("dblclick", () => setScale(ZOOM_MIN));

  // Fullscreen (naslo-g30og): the Fullscreen API on the viewer root; the
  // same button leaves it. Engines without the API render a no-op button
  // (guarded calls, no invented capability).
  fullscreen.addEventListener("click", () => {
    if (document.fullscreenElement !== null) {
      void document.exitFullscreen?.();
    } else {
      void root.requestFullscreen?.();
    }
  });
  // Details toggle (naslo-g30og): the aside collapses to give the stage
  // the height; the state is per-viewer and survives navigation.
  detailsToggle.addEventListener("click", () => {
    const hidden = details.style.display === "none";
    details.style.display = hidden ? "" : "none";
    detailsToggle.setAttribute("aria-pressed", String(hidden));
  });
  // Keyboard legs through the unified shortcut registry (naslo-53j.5):
  // overlay layer, gated on the viewer actually being open (a hidden
  // viewer no longer swallows keys). The master switch in Settings
  // disables all of them at once; the close button stays as the
  // pointer-equivalent path either way.
  const isOpenOrPending = (): boolean => root.style.display !== "none";
  const unregisterKeys = [
    registerShortcut({
      id: "photos.viewer.escape",
      bindings: [{ key: "Escape" }],
      layer: SHORTCUT_LAYERS.overlay,
      active: isOpenOrPending,
      handler: () => close(),
    }),
    registerShortcut({
      id: "photos.viewer.prev",
      bindings: [{ key: "ArrowLeft" }],
      layer: SHORTCUT_LAYERS.overlay,
      active: isOpenOrPending,
      handler: () => move(-1),
    }),
    registerShortcut({
      id: "photos.viewer.next",
      bindings: [{ key: "ArrowRight" }],
      layer: SHORTCUT_LAYERS.overlay,
      active: isOpenOrPending,
      handler: () => move(1),
    }),
  ];

  /** naslo-6xx.31: fires ONE detail GET per adjacent id on open (the
   * host's detail cache turns the actual prev/next into a cache hit — no
   * upstream-style multi-stage cascade). A failed prefetch is swallowed
   * HERE because the data is not needed yet: when the neighbor is really
   * opened, its fetch runs again and its refusal surfaces in place
   * (无吞态 at the face that consumes the answer). */
  function prefetchNeighbors(assetId: string): void {
    const list = deps.neighbors();
    const idx = list.findIndex((a) => a.id === assetId);
    if (idx === -1) return;
    const prev = list[idx - 1];
    const next = list[idx + 1];
    for (const neighbor of [prev, next]) {
      if (neighbor === undefined) continue;
      void deps.fetchDetail(neighbor.id).catch(() => {});
    }
  }

  function open(assetId: string): void {
    const opening = root.style.display === "none";
    if (opening) {
      // naslo-tmao: the opener is the restore target, captured BEFORE
      // focus moves in (the same pin confirm.ts applies to its dialog —
      // a trap's own capture is a frame late there, and here there is no
      // trap-side capture at all). Then focus the viewer's close
      // affordance: a dialog that never takes focus is a dialog screen
      // readers never announce.
      restoreEl = document.activeElement instanceof HTMLElement ? document.activeElement : null;
      root.style.display = "";
      document.addEventListener("keydown", onTrapKeydown);
      closeBtn.focus();
    }
    currentId = assetId;
    scale = 1;
    panX = 0;
    panY = 0;
    // The download leg works from the moment the viewer opens (the
    // streaming route needs only the id); the detail projection refines
    // the suggested filename once loaded.
    download.setAttribute("href", photosOriginalUrl(assetId));
    download.setAttribute("download", assetId);
    void load(assetId);
    prefetchNeighbors(assetId);
  }

  host.append(root);

  return {
    open,
    close,
    destroy() {
      destroyed = true;
      // close() first: it disarms the Tab listener and restores focus
      // (no-op when already closed — the listener was never armed).
      close();
      for (const unregister of unregisterKeys) unregister();
      root.remove();
    },
    isOpen: () => root.style.display !== "none",
  };
}

function detailRow(labelKey: CatalogKey, value: string): HTMLElement {
  const row = el("div", { class: "photos-viewer-row" });
  const label = el("span", { class: "photos-viewer-row-label", "data-i18n": labelKey }, t(labelKey));
  const valueEl = el("span", { class: "photos-viewer-row-value" }, value);
  row.append(label, valueEl);
  return row;
}
