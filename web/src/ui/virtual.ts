/*
 * Thin vanilla adapter for @tanstack/virtual-core (naslo-h0tb). The core
 * ships no official vanilla adapter; this file is the repo's single
 * integration point, following the same lifecycle the framework adapters
 * use: construct → _didMount → _willUpdate → read getVirtualItems().
 *
 * It deliberately adds almost nothing:
 *   - rows are virtual items (index/start/size), painted by the caller;
 *   - sizes come ONLY from estimateSize — measureElement is never wired,
 *     so layout stays exactly what the caller computes (fixed row height
 *     or deterministic layout math), with no DOM re-measure jitter;
 *   - the rect observer reads the scroll container's clientWidth/client-
 *     Height: that is the box the retired handwritten windowing used, and
 *     exactly the stub jsdom tests push. Resize responses fire only where
 *     ResizeObserver exists (real browsers);
 *   - the core recomputes on every notify dep flip, including the
 *     isScrolling flip its scroll-stop debounce fires ~150ms after a
 *     gesture (and sub-row scrolls) — a window-identical recompute. The
 *     adapter swallows those: only a frame whose container width +
 *     totalSize + item index sequence actually differs from the last
 *     reported one is painted and handed to onChange. A fresh instance
 *     (mount, configure) always reports its first frame regardless.
 *   - the core's maybeNotify memo itself only re-notifies when the
 *     rendered RANGE moved (isScrolling + range indexes), and row heights
 *     are width-independent — a width-only resize would die upstream of
 *     the signature check, never reaching fire() (naslo-hb4q). The rect
 *     observer therefore re-reports a width change explicitly. A scroll
 *     never changes the box width, so the isScrolling swallow
 *     (naslo-u1q7) is unaffected.
 */

import {
  Virtualizer,
  elementScroll,
  observeElementOffset,
  type Rect,
  type VirtualItem,
} from "@tanstack/virtual-core";

/** scrollToFn guard (naslo-ndr9.d): virtual-core's scroll-element attach
 * tail (3.17.11 _willUpdate) ends EVERY instance build with an
 * unconditional scrollToFn(getScrollOffset()) — and this adapter rebuilds
 * the instance on every configure(), i.e. on every relist (filesApp
 * render → setCount/refresh). The write targets the offset just read from
 * the live scrollTop, so it cannot move the position; its ONLY observable
 * effect is cancelling an in-flight scroll animation. Real-Chromium
 * reproduction: a smooth scroll froze dead at the write point (621 of
 * 3000, twice); compositor touch flings survived the write (3 runs,
 * evidence in the ticket notes) — the fix removes the hazard for both.
 * Suppression is provably safe for every other caller: a write that would
 * actually move the position (clamped restores, adjustment retries,
 * reconcile corrections) fails the delta check and passes through, and
 * explicit smooth-scroll requests are never suppressed. */
function guardedElementScroll(
  offset: number,
  options: { adjustments?: number; behavior?: "auto" | "smooth" | "instant" },
  instance: Virtualizer<HTMLElement, Element>,
): void {
  if (options.behavior !== "smooth") {
    const scrollEl = instance.scrollElement;
    if (scrollEl !== null) {
      const toOffset = offset + (options.adjustments ?? 0);
      const current = instance.options.horizontal ? scrollEl.scrollLeft : scrollEl.scrollTop;
      if (Math.abs(toOffset - current) < 0.5) return;
    }
  }
  elementScroll(offset, options, instance);
}

/** One paint unit: the rendered window plus the honest full height. */
export interface VanillaVirtualFrame {
  items: VirtualItem[];
  /** Total scroll height of ALL rows in px (the sizer value). */
  totalSize: number;
}

export interface VanillaVirtualizerOptions {
  /** The scroll container (overflow auto); its box is the caller's. */
  container: HTMLElement;
  count: number;
  /** Authoritative row size in px, consulted by the core per index. */
  estimateSize: (index: number) => number;
  /** Rows rendered beyond the visible range on both sides. */
  overscan: number;
  /** Runs after every core recompute that changes the report signature:
   * mount, scroll across a range boundary, container resize (where
   * ResizeObserver exists), configure(). Window-identical recomputes —
   * the isScrolling flip the core's scroll-stop debounce fires, sub-row
   * scrolls — are swallowed here, so this stays "only when the rendered
   * window content or the container width changes" (the width term lets
   * a width-only resize through: the vertical window is unchanged but
   * consumers re-run column layout from onChange, naslo-hb4q). Exactly
   * one call per real rebuild, even for degenerate ranges (count 0). */
  onChange: (frame: VanillaVirtualFrame) => void;
}

export interface VanillaVirtualizerHandle {
  /** Updates count/size sources on the live core instance and reports one
   * fresh frame. Use when the scroll box and layout contract remain valid;
   * an estimate-function change invalidates the core's size measurements. */
  update: (next: { count: number; estimateSize: (index: number) => number }) => void;
  /** Swaps count/size sources and re-seeds scroll position from the live
   * container by rebuilding the core instance. */
  configure: (next: { count: number; estimateSize: (index: number) => number }) => void;
  destroy: () => void;
}

export function createVanillaVirtualizer(opts: VanillaVirtualizerOptions): VanillaVirtualizerHandle {
  let painted = false;
  // Latest observed container width (stashed by the rect observer below).
  // Part of the report signature: a width-only resize recomputes to the
  // same totalSize + index sequence (row heights are width-independent)
  // and must still be reported — the consumer's column re-layout runs
  // inside onChange (naslo-hb4q). Scrolls never change it, so the
  // isScrolling swallow (naslo-u1q7) is untouched.
  let rectWidth = 0;
  // Latest observed container height (null = never observed). A 0 height
  // observed earlier means the box was DESTROYED: minimize hides the
  // window root and [hidden] → display:none kills the scroll box —
  // scrollTop READS 0 through the dead box, and any configure() during
  // the episode (files.changed relists land on minimized windows) seeds
  // the core's cached scrollOffset from that dead read, while the box
  // COMES BACK with whatever offset the browser restores (real browsers
  // restore it before the RO callback fires). Either polarity of the
  // divergence paints the window away from where the viewport sits —
  // blank until the next scroll. The 0 → positive rect edge below is
  // where the adapter resyncs (naslo-zr9e).
  let rectHeight: number | null = null;
  // The configure() body needs the live count/estimate to rebuild on
  // that edge; setCount/refresh route through the same assignments.
  let currentCount = opts.count;
  let currentEstimate = opts.estimateSize;
  // Signature of the last reported frame: container width, totalSize and
  // the item index sequence. A fresh instance reports unconditionally
  // (null until its first fire), so configure() re-reports an unchanged
  // window — callers rely on that to re-run checks on refresh.
  let lastReported = "";
  let instance = build(opts.count, opts.estimateSize);
  let destroyInstance = start(instance);

  function frame(): VanillaVirtualFrame {
    return { items: instance.getVirtualItems(), totalSize: instance.getTotalSize() };
  }

  function fire(): void {
    const f = frame();
    const signature = `${String(rectWidth)}|${String(f.totalSize)}|${f.items.map((i) => i.index).join(",")}`;
    // The core notifies on every memo dep flip; the isScrolling flip at
    // scroll-stop (and sub-row scrolls) recomputes to the same window AND
    // the same box width. Painting those would rebuild identical DOM per
    // gesture, so a live instance's signature-identical notify is
    // swallowed.
    if (painted && signature === lastReported) return;
    painted = true;
    lastReported = signature;
    opts.onChange(f);
  }

  /** Same contract as the core's observeElementRect, but reading the
   * client box: clientWidth/clientHeight are what the retired handwritten
   * windowing computed from (and what jsdom stubs provide). Two width
   * duties beyond the core's own cb (scrollRect = rect; maybeNotify()):
   * the stash feeds fire()'s report signature, and — because the core's
   * maybeNotify memo only re-notifies when the rendered RANGE moved
   * (isScrolling + range indexes), so a width-only resize never reaches
   * fire() on its own — a width change is re-reported explicitly
   * (naslo-hb4q). The signature dedup keeps it to exactly one paint: when
   * the range moved too, cb's own notify already carried the new width
   * and this extra fire() computes the same signature and is swallowed. */
  function observeElementClientRect(
    v: Virtualizer<HTMLElement, Element>,
    cb: (rect: Rect) => void,
  ): (() => void) | undefined {
    const element = v.scrollElement;
    if (element === null) return undefined;
    const targetWindow = v.targetWindow;
    if (targetWindow === null) return undefined;
    const handler = (): void => {
      const width = element.clientWidth;
      const height = element.clientHeight;
      const widthChanged = width !== rectWidth;
      const boxReturned = rectHeight === 0 && height > 0;
      rectWidth = width;
      rectHeight = height;
      if (boxReturned) {
        // The live instance's cached scrollOffset predates the dead-box
        // episode (the pre-hide offset — or 0, seeded by a configure()
        // while hidden). A fresh instance is the honest resync: build()
        // reads the LIVE scrollTop as initialOffset, and the browser has
        // already restored the box's real offset by the time this RO
        // callback runs. configure() tears this observer's instance down
        // (unobserve inside the RO callback is legal) and reports one
        // fresh frame.
        configure({ count: currentCount, estimateSize: currentEstimate });
        return;
      }
      cb({ width, height });
      if (widthChanged) fire();
    };
    handler();
    if (typeof targetWindow.ResizeObserver !== "function") {
      return () => {};
    }
    const observer = new targetWindow.ResizeObserver(() => handler());
    observer.observe(element);
    return () => {
      observer.unobserve(element);
    };
  }

  function build(count: number, estimateSize: (index: number) => number): Virtualizer<HTMLElement, Element> {
    painted = false;
    lastReported = "";
    return new Virtualizer<HTMLElement, Element>({
      count,
      estimateSize,
      getScrollElement: () => opts.container,
      scrollToFn: guardedElementScroll,
      observeElementRect: observeElementClientRect,
      observeElementOffset,
      // The DOM offset observer has no initial read: seed the offset from
      // the container so (re)builds mid-scroll land on the right window.
      initialOffset: () => opts.container.scrollTop,
      overscan: opts.overscan,
      onChange: fire,
    });
  }

  function start(v: Virtualizer<HTMLElement, Element>): () => void {
    const cleanup = v._didMount();
    v._willUpdate();
    // A degenerate range (count 0 / zero-size viewport) never reaches the
    // observer path: report once anyway, like the old recompute did.
    if (!painted) fire();
    return cleanup;
  }

  // Hoisted so the rect observer's box-return edge (which fires from
  // inside start() during construction, before the handle exists) can
  // rebuild through the same path setCount/refresh use.
  function configure(next: { count: number; estimateSize: (index: number) => number }): void {
    currentCount = next.count;
    currentEstimate = next.estimateSize;
    destroyInstance();
    const v = build(next.count, next.estimateSize);
    instance = v;
    const cleanup = start(v);
    // A synchronous paint inside start() may re-enter configure() — the
    // timeline grid's column-drift repair does exactly that
    // (naslo-zto9): the re-entered call replaced `instance` and
    // registered ITS cleanup. This call's instance is already
    // superseded: tear it down and leave the newer registration alone.
    // Assigning unconditionally overwrote the live cleanup with this
    // superseded one, so destroy() unmounted a dead instance while the
    // live one's scroll listener and rect observer leaked. (Calling a
    // superseded instance's cleanup late is safe: the core's unmount
    // empties its unsub list, so it is idempotent, and this instance is
    // fully mounted by the time start() returns.)
    if (instance === v) {
      destroyInstance = cleanup;
    } else {
      cleanup();
    }
  }

  function update(next: { count: number; estimateSize: (index: number) => number }): void {
    const estimateChanged = currentEstimate !== next.estimateSize;
    const liveRect = { width: opts.container.clientWidth, height: opts.container.clientHeight };
    const boxReturned = rectHeight === 0 && liveRect.height > 0;
    currentCount = next.count;
    currentEstimate = next.estimateSize;
    instance.setOptions({
      ...instance.options,
      count: next.count,
      estimateSize: next.estimateSize,
    });
    // A same-tick mount can observe a zero-sized box before CSS/layout has
    // landed (and jsdom has no ResizeObserver). Refresh the cached box on
    // update so the live instance can paint its first non-empty range.
    rectWidth = liveRect.width;
    rectHeight = liveRect.height;
    instance.scrollRect = liveRect;
    if (boxReturned) instance.scrollOffset = opts.container.scrollTop;
    // Data can change without changing count (a same-size relist). Repaint
    // its rows, but keep the mounted core instance, scroll listener, and
    // observers alive.
    painted = false;
    lastReported = "";
    if (estimateChanged) {
      // TanStack's measurement memo does not key on estimateSize. Its
      // measure() invalidates that cache and synchronously reports a frame.
      instance.measure();
      return;
    }
    fire();
  }

  return {
    configure,
    update,
    destroy() {
      destroyInstance();
    },
  };
}
