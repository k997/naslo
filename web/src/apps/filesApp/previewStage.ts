/*
 * Preview media stage (naslo-btdnk): the interactive media surface inside
 * the Files quick pane — image zoom + full-frame edge gestures, audio and
 * video as their native controls. One mount per pane render; the caller
 * destroys the handle before the next render replaces the body.
 *
 * Behavior pins (the fork's ExtendedImage.vue is the declared reference —
 * read-only; the mobile PageView+InteractiveViewer pair is the product
 * precedent):
 *   - Zoom bounds [1, 4]. The wheel steps ADDITIVELY by 0.25 (fork's
 *     zoomStep); double-click cycles 1 → 2 → 4 → 1 (the ticket's pin).
 *   - Edge gestures exist ONLY at scale 1 (zoomed state pans instead).
 *     The axis is decided once, after ~12px with a 1.12 ratio (fork's
 *     decideEdgeKind); horizontal commit at 130px (left drag = previous,
 *     right drag = next — the direction the content follows the finger),
 *     downward dismiss at 110px; beyond the 100px rubber band the offset
 *     resists at a 0.32 factor and springs back on release.
 *   - Deciding which intents are AVAILABLE (there is no previous image at
 *     the gallery's head) is the HOST's business: the stage reports the
 *     committed intent and always springs its own offset back.
 *
 * Desktop mouse first, touch best-effort: Pointer Events unify both; the
 * gestures read one active pointer only (a second pointer down cancels
 * the gesture rather than guessing at pinch semantics).
 */

/** Zoom bounds and wheel step (fork ExtendedImage zoomStep/max/min). */
export const STAGE_ZOOM_MIN = 1;
export const STAGE_ZOOM_MAX = 4;
export const STAGE_ZOOM_WHEEL_STEP = 0.25;

/** The double-click zoom cycle: 1 → 2 → 4 → 1 (the ticket's pin; the
 * levels are the fork's maxScale family rounded to readable powers). */
export function zoomCycle(scale: number): number {
  if (scale < 2) return 2;
  if (scale < 4) return 4;
  return 1;
}

/** One wheel step: additive ±0.25, clamped to [1, 4] (deltaY < 0 = zoom
 * in, the universal wheel direction). */
export function zoomWheel(scale: number, deltaY: number): number {
  const next = deltaY < 0 ? scale + STAGE_ZOOM_WHEEL_STEP : scale - STAGE_ZOOM_WHEEL_STEP;
  return Math.min(STAGE_ZOOM_MAX, Math.max(STAGE_ZOOM_MIN, next));
}

/** Rubber-band resistance (fork's rubberband): inside `max` the offset
 * follows the pointer 1:1, beyond it the excess moves at 0.32. Sign
 * preserved. */
export function rubberband(value: number, max: number): number {
  const sign = value < 0 ? -1 : 1;
  const a = Math.abs(value);
  if (a <= max) return value;
  return sign * (max + (a - max) * 0.32);
}

export const GESTURE_AXIS_THRESHOLD_PX = 12;
export const GESTURE_AXIS_RATIO = 1.12;
export const GESTURE_COMMIT_X_PX = 130;
export const GESTURE_COMMIT_Y_PX = 110;
export const GESTURE_RUBBER_MAX_PX = 100;

export type GestureKind = "horizontal" | "vertical-dismiss" | null;

/** The one-time axis decision (fork's decideEdgeKind): below 12px on both
 * axes nothing is decided yet; then the clearly longer axis wins (1.12
 * ratio). Downward is the only dismiss direction (up-drag never closes a
 * pane the user is reaching into). */
export function decideGesture(dx: number, dy: number): GestureKind {
  const ax = Math.abs(dx);
  const ay = Math.abs(dy);
  if (ax < GESTURE_AXIS_THRESHOLD_PX && ay < GESTURE_AXIS_THRESHOLD_PX) return null;
  if (dy > ax * GESTURE_AXIS_RATIO && dy > GESTURE_AXIS_THRESHOLD_PX) return "vertical-dismiss";
  if (ax > ay * GESTURE_AXIS_RATIO && ax > GESTURE_AXIS_THRESHOLD_PX) return "horizontal";
  return null;
}

export type SwipeIntent = "prev" | "next" | "close";

/** The release-time commit (fork's finishEdgeGesture): a decided
 * horizontal gesture past 130px flips (drag LEFT → next, drag RIGHT →
 * previous — the content follows the finger); a decided downward gesture
 * past 110px dismisses. Anything else snaps back. */
export function commitGesture(dx: number, dy: number): SwipeIntent | null {
  const kind = decideGesture(dx, dy);
  if (kind === "horizontal") {
    if (Math.abs(dx) >= GESTURE_COMMIT_X_PX) return dx > 0 ? "prev" : "next";
    return null;
  }
  if (kind === "vertical-dismiss") {
    if (dy >= GESTURE_COMMIT_Y_PX) return "close";
    return null;
  }
  return null;
}

/** The drag offset fed to the transform: horizontal follows fully up to
 * the rubber band; vertical only tracks DOWNWARD (an up-drag never drags
 * the image into a dismiss that cannot commit). */
export function gestureOffset(dx: number, dy: number): { x: number; y: number } {
  const kind = decideGesture(dx, dy);
  if (kind === "horizontal") {
    return { x: rubberband(dx, GESTURE_RUBBER_MAX_PX), y: 0 };
  }
  if (kind === "vertical-dismiss") {
    return { x: 0, y: rubberband(Math.max(dy, 0), GESTURE_RUBBER_MAX_PX) };
  }
  // Undecided: damp both by the same band so the image sticks to short
  // jitters without pre-committing an axis.
  const ax = Math.abs(dx);
  const ay = Math.abs(dy);
  if (ax <= 8 && ay <= 8) return { x: dx, y: dy };
  if (ax >= ay) return { x: rubberband(dx, GESTURE_RUBBER_MAX_PX), y: 0 };
  return { x: 0, y: rubberband(Math.max(dy, 0), GESTURE_RUBBER_MAX_PX) };
}

export interface PreviewStageOptions {
  /** Testid suffix (the window id), the filesApp testid convention. */
  id: string;
  kind: "image" | "audio" | "video";
  /** The object URL this stage renders (caller owns the URL lifecycle). */
  url: string;
  /** Alt text / product data (image only). */
  name?: string;
  /** Image intents (swipe commit); absent → no gesture wiring (audio). */
  onSwipe?: (intent: SwipeIntent) => void;
}

export interface PreviewStageHandle {
  root: HTMLElement;
  destroy: () => void;
}

/** Mounts the media stage into `host`. The stage owns its listeners and
 * releases them on destroy() (one AbortController per mount). */
export function mountPreviewStage(host: HTMLElement, opts: PreviewStageOptions): PreviewStageHandle {
  const control = new AbortController();
  const { signal } = control;

  if (opts.kind === "audio") {
    const audio = document.createElement("audio");
    audio.className = "files-preview-media files-preview-audio";
    audio.setAttribute("data-testid", `files-preview-audio-${opts.id}`);
    audio.setAttribute("controls", "controls");
    audio.src = opts.url;
    const root = document.createElement("div");
    root.className = "files-preview-stage files-preview-stage-audio";
    root.append(audio);
    host.append(root);
    return { root, destroy: () => control.abort() };
  }

  if (opts.kind === "video") {
    const video = document.createElement("video");
    video.className = "files-preview-media";
    video.setAttribute("data-testid", `files-preview-video-${opts.id}`);
    video.setAttribute("controls", "controls");
    video.src = opts.url;
    const root = document.createElement("div");
    root.className = "files-preview-stage files-preview-stage-video";
    root.append(video);
    host.append(root);
    return { root, destroy: () => control.abort() };
  }

  // Image: the zoom + gesture surface.
  const root = document.createElement("div");
  root.className = "files-preview-stage";
  root.setAttribute("data-testid", `files-preview-stage-${opts.id}`);
  const img = document.createElement("img");
  img.className = "files-preview-media files-preview-stage-img";
  img.setAttribute("data-testid", `files-preview-img-${opts.id}`);
  img.alt = opts.name ?? "";
  img.src = opts.url;
  img.draggable = false; // the image is a gesture surface, not a drag source
  root.append(img);
  host.append(root);

  let scale = 1;
  // Pan offsets at scale > 1 (translate before scale, origin center).
  let panX = 0;
  let panY = 0;
  // The active gesture (one pointer only).
  let pointerId: number | null = null;
  let startX = 0;
  let startY = 0;
  let curDx = 0;
  let curDy = 0;

  const applyTransform = (offsetX: number, offsetY: number, transition: boolean): void => {
    img.style.transition = transition ? "transform 0.22s cubic-bezier(0.32, 0.72, 0, 1)" : "none";
    if (scale === 1) {
      img.style.transform = `translate(${String(offsetX)}px, ${String(offsetY)}px) scale(1)`;
    } else {
      img.style.transform = `translate(${String(panX + offsetX)}px, ${String(panY + offsetY)}px) scale(${String(scale)})`;
    }
  };

  const setScale = (next: number): void => {
    scale = Math.min(STAGE_ZOOM_MAX, Math.max(STAGE_ZOOM_MIN, next));
    if (scale === 1) {
      panX = 0;
      panY = 0;
    }
    applyTransform(0, 0, false);
  };

  root.addEventListener("wheel", (ev: WheelEvent) => {
    ev.preventDefault();
    setScale(zoomWheel(scale, ev.deltaY));
  }, { signal, passive: false });

  root.addEventListener("dblclick", (ev: MouseEvent) => {
    ev.preventDefault();
    setScale(zoomCycle(scale));
  }, { signal });

  root.addEventListener("pointerdown", (ev: PointerEvent) => {
    // Primary button for mice; touch/pen pointers are always primary.
    if (!ev.isPrimary || (ev.pointerType === "mouse" && ev.button !== 0)) return;
    // A second pointer joins: the one-pointer gesture cancels (no pinch
    // guessing — the zoom paths are the wheel and double-click).
    if (pointerId !== null) {
      pointerId = null;
      curDx = 0;
      curDy = 0;
      applyTransform(0, 0, true);
      return;
    }
    pointerId = ev.pointerId;
    startX = ev.clientX;
    startY = ev.clientY;
    curDx = 0;
    curDy = 0;
    root.setPointerCapture(ev.pointerId);
  }, { signal });

  root.addEventListener("pointermove", (ev: PointerEvent) => {
    if (pointerId !== ev.pointerId) return;
    curDx = ev.clientX - startX;
    curDy = ev.clientY - startY;
    if (scale > 1) {
      // Zoomed: the drag PANS (translate carries the accumulated offset;
      // no axis lock, no commit — pan is not a page gesture).
      applyTransform(curDx, curDy, false);
      return;
    }
    const offset = gestureOffset(curDx, curDy);
    applyTransform(offset.x, offset.y, false);
  }, { signal });

  const endGesture = (ev: PointerEvent): void => {
    if (pointerId !== ev.pointerId) return;
    pointerId = null;
    if (root.hasPointerCapture(ev.pointerId)) root.releasePointerCapture(ev.pointerId);
    if (scale > 1) {
      // Zoomed pan: the offset STAYS where the pointer left it.
      panX += curDx;
      panY += curDy;
      curDx = 0;
      curDy = 0;
      applyTransform(0, 0, false);
      return;
    }
    const intent = commitGesture(curDx, curDy);
    curDx = 0;
    curDy = 0;
    // Spring back FIRST (the transform transition runs); the host's
    // navigation replaces the pane content right after — the spring keeps
    // a refused intent (gallery edge) visibly honest either way.
    applyTransform(0, 0, true);
    if (intent !== null) opts.onSwipe?.(intent);
  };
  root.addEventListener("pointerup", endGesture, { signal });
  root.addEventListener("pointercancel", endGesture, { signal });

  return {
    root,
    destroy: () => control.abort(),
  };
}
