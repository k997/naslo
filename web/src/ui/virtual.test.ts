/*
 * Vanilla adapter pins (naslo-h0tb): the glue must behave like the retired
 * handwritten windowing from the caller's seat — one report per mount and
 * per configure, scroll-driven reports only when the rendered window
 * content changes (totalSize + item index sequence),
 * honest total size, degenerate inputs still reported. (jsdom has no
 * layout: clientHeight/scrollTop are stubbed/pushed directly, exactly what
 * the adapter's rect/offset observers read.)
 */
import { describe, expect, it, vi } from "vitest";
import { createVanillaVirtualizer, type VanillaVirtualFrame } from "./virtual.ts";

function mount(opts?: { count?: number; rowHeight?: number; overscan?: number; viewportHeight?: number; scrollTop?: number }) {
  const container = document.createElement("div");
  Object.defineProperty(container, "clientHeight", {
    configurable: true,
    value: opts?.viewportHeight ?? 300,
  });
  if (opts?.scrollTop !== undefined) {
    Object.defineProperty(container, "scrollTop", { configurable: true, value: opts.scrollTop });
  }
  document.body.append(container);
  const frames: VanillaVirtualFrame[] = [];
  const handle = createVanillaVirtualizer({
    container,
    count: opts?.count ?? 1000,
    estimateSize: () => opts?.rowHeight ?? 30,
    overscan: opts?.overscan ?? 2,
    onChange: (frame) => {
      frames.push({ items: frame.items, totalSize: frame.totalSize });
    },
  });
  return { container, handle, frames };
}

describe("createVanillaVirtualizer", () => {
  it("reports the initial window once, with the honest total size", () => {
    const { handle, frames } = mount({ count: 1000, viewportHeight: 300, overscan: 2 });
    expect(frames).toHaveLength(1);
    // {0,9} intersecting + 2 overscan → 0..11.
    expect(frames[0]?.items.map((i) => i.index)).toEqual([0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11]);
    expect(frames[0]?.items[0]?.start).toBe(0);
    expect(frames[0]?.items[11]?.start).toBe(11 * 30);
    expect(frames[0]?.totalSize).toBe(1000 * 30);
    handle.destroy();
  });

  it("reports on scroll only when the rendered window content changes", () => {
    const { container, handle, frames } = mount({ count: 1000, viewportHeight: 300, overscan: 2 });
    expect(frames).toHaveLength(1);
    // 15px: the top edge is inside row 0 but the bottom edge now touches
    // row 10 → the window grows to 0..12 → report.
    Object.defineProperty(container, "scrollTop", { configurable: true, value: 15 });
    container.dispatchEvent(new Event("scroll"));
    expect(frames).toHaveLength(2);
    expect(frames[1]?.items.map((i) => i.index)).toEqual([0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12]);
    // 10px more: neither edge crosses a row boundary → no report.
    Object.defineProperty(container, "scrollTop", { configurable: true, value: 25 });
    container.dispatchEvent(new Event("scroll"));
    expect(frames).toHaveLength(2);
    // Crossing row 1's boundary: the core's internal range moves, but with
    // overscan 2 the painted window is still 0..12 — identical content. The
    // adapter swallows it; re-reporting would rebuild the exact same DOM.
    Object.defineProperty(container, "scrollTop", { configurable: true, value: 30 });
    container.dispatchEvent(new Event("scroll"));
    expect(frames).toHaveLength(2);
    // 60px: the window grows past row 12 → re-report.
    Object.defineProperty(container, "scrollTop", { configurable: true, value: 60 });
    container.dispatchEvent(new Event("scroll"));
    expect(frames).toHaveLength(3);
    expect(frames[2]?.items[0]?.index).toBe(0);
    expect(frames[2]?.items.map((i) => i.index)).toEqual([0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13]);
    handle.destroy();
  });

  it("scroll stop's isScrolling flip must not re-report an unchanged window", () => {
    vi.useFakeTimers();
    const { container, handle, frames } = mount({ count: 1000, viewportHeight: 300, overscan: 2 });
    try {
      expect(frames).toHaveLength(1);
      // 15px: the range moves (bottom edge touches row 10).
      Object.defineProperty(container, "scrollTop", { configurable: true, value: 15 });
      container.dispatchEvent(new Event("scroll"));
      expect(frames).toHaveLength(2);
      // Real browsers debounce a scroll-stop ~150ms later: the core flips
      // isScrolling and notifies again even though the window is identical.
      // The adapter must swallow that same-window fire.
      vi.advanceTimersByTime(200);
      expect(frames).toHaveLength(2);
    } finally {
      handle.destroy();
      vi.useRealTimers();
    }
  });

  it("configure rebuilds and reports exactly one frame with the new sizes", () => {
    const { handle, frames } = mount({ count: 1000, viewportHeight: 300, overscan: 2 });
    handle.configure({ count: 5, estimateSize: () => 100 });
    expect(frames).toHaveLength(2);
    expect(frames[1]?.items.map((i) => i.index)).toEqual([0, 1, 2, 3, 4]);
    expect(frames[1]?.items[1]?.size).toBe(100);
    expect(frames[1]?.totalSize).toBe(500);
    handle.destroy();
  });

  it("update changes count and repaints without remounting the core virtualizer", () => {
    class FakeResizeObserver {
      static instances: FakeResizeObserver[] = [];
      constructor(_callback: ResizeObserverCallback) {
        FakeResizeObserver.instances.push(this);
      }
      observe(): void {}
      unobserve(): void {}
      disconnect(): void {}
    }
    FakeResizeObserver.instances = [];
    (window as unknown as { ResizeObserver: unknown }).ResizeObserver = FakeResizeObserver;
    let handle: ReturnType<typeof createVanillaVirtualizer> | null = null;
    try {
      const mounted = mount({ count: 0, viewportHeight: 300, overscan: 2 });
      handle = mounted.handle;
      const { frames } = mounted;
      expect(FakeResizeObserver.instances).toHaveLength(1);
      handle.update({ count: 2, estimateSize: () => 100 });
      expect(FakeResizeObserver.instances).toHaveLength(1);
      expect(frames).toHaveLength(2);
      expect(frames[1]?.items.map((i) => i.index)).toEqual([0, 1]);
      expect(frames[1]?.items[1]?.size).toBe(100);
      expect(frames[1]?.totalSize).toBe(200);

      // A same-size re-list still refreshes row contents through onChange,
      // without replacing the observer-owning virtualizer instance.
      handle.update({ count: 2, estimateSize: () => 100 });
      expect(FakeResizeObserver.instances).toHaveLength(1);
      expect(frames).toHaveLength(3);

    } finally {
      handle?.destroy();
      delete (window as unknown as { ResizeObserver?: unknown }).ResizeObserver;
    }
  });

  it("seeds the offset from the container so rebuilds land mid-scroll", () => {
    const { handle, frames } = mount({ count: 1000, viewportHeight: 300, overscan: 0, scrollTop: 600 });
    expect(frames[0]?.items[0]?.index).toBe(20);
    handle.configure({ count: 1000, estimateSize: () => 30 });
    expect(frames).toHaveLength(2);
    expect(frames[1]?.items[0]?.index).toBe(20);
    handle.destroy();
  });

  it("degenerate counts still report one empty frame", () => {
    const { handle, frames } = mount({ count: 0 });
    expect(frames).toHaveLength(1);
    expect(frames[0]?.items).toEqual([]);
    expect(frames[0]?.totalSize).toBe(0);
    handle.destroy();
  });

  it("destroy stops reporting (scroll listeners are gone)", () => {
    const { container, handle, frames } = mount();
    handle.destroy();
    Object.defineProperty(container, "scrollTop", { configurable: true, value: 300 });
    container.dispatchEvent(new Event("scroll"));
    expect(frames).toHaveLength(1);
  });

  it("container resize re-reports when ResizeObserver exists", () => {
    class FakeRO {
      static latest: FakeRO | null = null;
      private cb: ResizeObserverCallback;
      private els: Element[] = [];
      constructor(cb: ResizeObserverCallback) {
        this.cb = cb;
        FakeRO.latest = this;
      }
      observe(el: Element): void {
        this.els.push(el);
      }
      unobserve(el: Element): void {
        this.els = this.els.filter((e) => e !== el);
      }
      disconnect(): void {
        this.els = [];
      }
      trigger(): void {
        this.cb([], this as unknown as ResizeObserver);
      }
    }
    (window as unknown as { ResizeObserver: unknown }).ResizeObserver = FakeRO;
    try {
      const { container, handle, frames } = mount({ count: 1000, viewportHeight: 300, overscan: 2 });
      expect(frames).toHaveLength(1);
      Object.defineProperty(container, "clientHeight", { configurable: true, value: 600 });
      FakeRO.latest?.trigger();
      // 20 visible rows + 2 overscan below (none above at the top edge).
      expect(frames).toHaveLength(2);
      expect(frames[1]?.items).toHaveLength(22);
      handle.destroy();
    } finally {
      delete (window as unknown as { ResizeObserver?: unknown }).ResizeObserver;
    }
  });

  it("width-only resize re-reports the identical vertical window (naslo-hb4q)", () => {
    // Row heights are width-independent, so a container resize recomputes
    // to the SAME totalSize + index sequence — precisely the
    // window-identical frame the swallow must NOT eat: consumers repair
    // column layouts only inside onChange (the timeline grid's drift
    // check). The rect width is part of the report signature, so a
    // scroll-stop isScrolling flip (no width change) stays swallowed
    // (pinned above) while a real width change re-reports an unchanged
    // vertical window.
    class FakeRO {
      static latest: FakeRO | null = null;
      private cb: ResizeObserverCallback;
      private els: Element[] = [];
      constructor(cb: ResizeObserverCallback) {
        this.cb = cb;
        FakeRO.latest = this;
      }
      observe(el: Element): void {
        this.els.push(el);
      }
      unobserve(el: Element): void {
        this.els = this.els.filter((e) => e !== el);
      }
      disconnect(): void {
        this.els = [];
      }
      trigger(): void {
        this.cb([], this as unknown as ResizeObserver);
      }
    }
    (window as unknown as { ResizeObserver: unknown }).ResizeObserver = FakeRO;
    try {
      const container = document.createElement("div");
      Object.defineProperty(container, "clientWidth", { configurable: true, value: 664 });
      Object.defineProperty(container, "clientHeight", { configurable: true, value: 300 });
      document.body.append(container);
      const frames: VanillaVirtualFrame[] = [];
      const handle = createVanillaVirtualizer({
        container,
        count: 1000,
        estimateSize: () => 30,
        overscan: 2,
        onChange: (frame) => {
          frames.push({ items: frame.items, totalSize: frame.totalSize });
        },
      });
      expect(frames).toHaveLength(1);
      const firstIndexes = frames[0]?.items.map((i) => i.index);
      Object.defineProperty(container, "clientWidth", { configurable: true, value: 484 });
      FakeRO.latest?.trigger();
      expect(frames).toHaveLength(2);
      // The vertical window is bit-identical — the report exists solely so
      // the consumer can re-run width-dependent layout.
      expect(frames[1]?.items.map((i) => i.index)).toEqual(firstIndexes);
      expect(frames[1]?.totalSize).toBe(frames[0]?.totalSize);
      handle.destroy();
      container.remove();
    } finally {
      delete (window as unknown as { ResizeObserver?: unknown }).ResizeObserver;
    }
  });

  it("a box returning from a display:none destroy reseeds the window from the live scrollTop (naslo-zr9e)", () => {
    // Minimize hides the window root: the scroll container's box dies
    // ([hidden] → display:none), the RO reports 0×0 and the browser
    // ZEROES the real scrollTop — with no scroll event ever reporting
    // it (the box is gone). On restore the RO reports the real box
    // again, but the live instance still caches the pre-hide
    // scrollOffset (getScrollOffset only reads initialOffset while
    // scrollOffset === null), so its recompute paints the window
    // around an offset the viewport no longer sits at — a blank list
    // until the next 1px scroll. The adapter must resync: rebuild so
    // build()'s initialOffset reads the LIVE scrollTop.
    class FakeRO {
      static latest: FakeRO | null = null;
      private cb: ResizeObserverCallback;
      constructor(cb: ResizeObserverCallback) {
        this.cb = cb;
        FakeRO.latest = this;
      }
      observe(): void {}
      unobserve(): void {}
      disconnect(): void {}
      trigger(): void {
        this.cb([], this as unknown as ResizeObserver);
      }
    }
    (window as unknown as { ResizeObserver: unknown }).ResizeObserver = FakeRO;
    try {
      const { container, handle, frames } = mount({ count: 1000, viewportHeight: 300, overscan: 2, scrollTop: 0 });
      expect(frames).toHaveLength(1);
      expect(frames[0]?.items[0]?.index).toBe(0);
      // Scroll into the middle of the set — the state a minimize hides.
      Object.defineProperty(container, "scrollTop", { configurable: true, value: 1500 });
      container.dispatchEvent(new Event("scroll"));
      expect(frames).toHaveLength(2);
      expect(frames[1]?.items[0]?.index).toBeGreaterThan(10);
      // Minimize: the box reports 0×0 — the range dies, the rows clear.
      Object.defineProperty(container, "clientHeight", { configurable: true, value: 0 });
      FakeRO.latest?.trigger();
      expect(frames[frames.length - 1]?.items).toHaveLength(0);
      // Restore: the box is back and the browser's scrollTop is 0 (the
      // destroyed box's offset was lost). The next report must be a
      // window seeded at the LIVE offset, not the cached 1500.
      Object.defineProperty(container, "clientHeight", { configurable: true, value: 300 });
      Object.defineProperty(container, "scrollTop", { configurable: true, value: 0 });
      FakeRO.latest?.trigger();
      expect(
        frames[frames.length - 1]?.items[0]?.index,
        "the restored window is seeded from the live scrollTop",
      ).toBe(0);
      handle.destroy();
    } finally {
      delete (window as unknown as { ResizeObserver?: unknown }).ResizeObserver;
    }
  });

  it("neither mount nor a relist (configure) may issue a programmatic scroll write at the current offset (naslo-ndr9.d)", () => {
    // Red-first (real-Chromium reproduction, evidence in the ticket notes):
    // virtual-core's scroll-element attach tail (3.17.11 _willUpdate) ends
    // EVERY instance build with an unconditional
    // scrollToFn(getScrollOffset()) — and configure() rebuilds the instance
    // on every relist (filesApp render → setCount/refresh). The write
    // targets the offset just read from the live scrollTop, so it cannot
    // move the position; its only observable effect is CANCELLING an
    // in-flight scroll animation — reproduced as the smooth scroll frozen
    // dead at the write point (621 of 3000, twice), while compositor touch
    // flings survived it (3 runs). The adapter must swallow positionally
    // no-op writes; moving writes (clamped restores, adjustment retries)
    // still pass the delta check.
    const writes: Array<{ top: number; behavior?: string | undefined }> = [];
    const container = document.createElement("div");
    Object.defineProperty(container, "clientHeight", { configurable: true, value: 300 });
    // Mid-scroll state: the relist lands while the user sits at 621.
    Object.defineProperty(container, "scrollTop", { configurable: true, value: 621 });
    container.scrollTo = (arg?: number | ScrollToOptions): void => {
      writes.push({
        top: typeof arg === "number" ? arg : (arg?.top ?? 0),
        behavior: typeof arg === "number" ? undefined : arg?.behavior,
      });
    };
    document.body.append(container);
    try {
      const handle = createVanillaVirtualizer({
        container,
        count: 1000,
        estimateSize: () => 30,
        overscan: 2,
        onChange: () => {},
      });
      handle.configure({ count: 1000, estimateSize: () => 30 });
      expect(writes, `programmatic scroll writes: ${JSON.stringify(writes)}`).toHaveLength(0);
      handle.destroy();
    } finally {
      container.remove();
    }
  });

  it("a configure during the dead-box episode reseeds from the offset the box returns with, not the dead read (naslo-zr9e)", () => {
    // The polarity a real Chromium manifests: files.changed relists land
    // on MINIMIZED windows (the SSE subscription outlives the hide), and
    // that render/configure runs while the box is dead — scrollTop READS
    // 0 through display:none, so the rebuild seeds scrollOffset=0. On
    // restore the browser hands the box its pre-hide offset back (probe:
    // restored before the RO callback), the core recomputes at the dead
    // 0 and paints the top window while the viewport sits at the restored
    // offset — blank until the next scroll. The reseed must read the
    // LIVE offset at the box-return edge.
    class FakeRO {
      static latest: FakeRO | null = null;
      private cb: ResizeObserverCallback;
      constructor(cb: ResizeObserverCallback) {
        this.cb = cb;
        FakeRO.latest = this;
      }
      observe(): void {}
      unobserve(): void {}
      disconnect(): void {}
      trigger(): void {
        this.cb([], this as unknown as ResizeObserver);
      }
    }
    (window as unknown as { ResizeObserver: unknown }).ResizeObserver = FakeRO;
    try {
      const { container, handle, frames } = mount({ count: 1000, viewportHeight: 300, overscan: 2, scrollTop: 0 });
      expect(frames).toHaveLength(1);
      // Scroll to the middle — the offset a minimize hides.
      Object.defineProperty(container, "scrollTop", { configurable: true, value: 1500 });
      container.dispatchEvent(new Event("scroll"));
      expect(frames).toHaveLength(2);
      expect(frames[1]?.items[0]?.index).toBeGreaterThan(10);
      // Minimize: box dead (0×0), and the READ offset is 0 (jsdom does no
      // layout — the browser's display:none zeroing is pushed by hand).
      Object.defineProperty(container, "clientHeight", { configurable: true, value: 0 });
      Object.defineProperty(container, "scrollTop", { configurable: true, value: 0 });
      FakeRO.latest?.trigger();
      expect(frames[frames.length - 1]?.items).toHaveLength(0);
      // A configure() DURING the dead-box episode (files.changed relist
      // on a minimized window): build() seeds scrollOffset from the dead
      // 0 read.
      handle.configure({ count: 500, estimateSize: () => 30 });
      // Restore: the box is back and the browser returned the pre-hide
      // offset (probe: restored before the RO callback fires).
      Object.defineProperty(container, "clientHeight", { configurable: true, value: 300 });
      Object.defineProperty(container, "scrollTop", { configurable: true, value: 1500 });
      FakeRO.latest?.trigger();
      expect(
        frames[frames.length - 1]?.items[0]?.index,
        "the restored window is seeded from the live scrollTop, not the dead read",
      ).toBeGreaterThan(10);
      handle.destroy();
    } finally {
      delete (window as unknown as { ResizeObserver?: unknown }).ResizeObserver;
    }
  });
});
