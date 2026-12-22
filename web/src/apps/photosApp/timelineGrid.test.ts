/*
 * Timeline grid pins (naslo-6xx.5.1.1, §6.6: the virtualized timeline is
 * built FROM the server's buckets; Naslo builds no photo index). Pure
 * bucket→row math first, then the DOM contract on the rendered window —
 * only the visible window ± buffer rows exists as rows, sizer height
 * tracks the full layout, visible buckets drive the per-bucket lazy fetch.
 * Since naslo-h0tb the windowing kernel is @tanstack/virtual-core (via
 * ui/virtual.ts) with the layout heights fed as authoritative sizes; the
 * window numbers below are the ones the retired px-margin walk produced
 * for these layouts, and the buffer semantic is now literally "rows"
 * (the documented contract) instead of the old buffer×cellPx margin.
 * (jsdom has no layout: scrollTop/clientHeight/clientWidth are
 * stubbed/pushed directly, exactly the inputs the adapter reads.)
 */
import { describe, expect, it } from "vitest";
import {
  TIMELINE_HEADER_ROW_PX,
  TIMELINE_ROW_VPAD_PX,
  layoutTimeline,
  columnsFor,
  rowKindAt,
  rowHeightAt,
  locateCell,
  createTimelineGrid,
  type TimelineLayout,
} from "./timelineGrid.ts";

const CELL = 100;

function sampleLayout(): TimelineLayout {
  // bucket A: 7 assets → 2 rows of 4; bucket B: 3 assets → 1 row.
  return layoutTimeline([
    { timeBucket: "2026-08", count: 7 },
    { timeBucket: "2026-09", count: 3 },
  ], 4);
}

describe("layoutTimeline (pure)", () => {
  it("headers + ceil(count/columns) rows, flattened in bucket order", () => {
    const layout = sampleLayout();
    expect(layout.entries[0]).toEqual({ timeBucket: "2026-08", count: 7, headerRow: 0, firstCellRow: 1, rowCount: 2 });
    expect(layout.entries[1]).toEqual({ timeBucket: "2026-09", count: 3, headerRow: 3, firstCellRow: 4, rowCount: 1 });
    expect(layout.rows).toBe(5);
  });

  it("zero-count buckets keep their header row (the month exists on the wire)", () => {
    const layout = layoutTimeline([{ timeBucket: "2020-01", count: 0 }], 4);
    expect(layout.rows).toBe(1);
    expect(rowKindAt(layout, 0)).toBe("header");
  });

  it("columns clamp to ≥ 1", () => {
    expect(columnsFor(950, CELL)).toBe(9);
    expect(columnsFor(0, CELL)).toBe(1);
    expect(columnsFor(100, 0)).toBe(1);
  });

  it("columns account for the row's horizontal padding + gap (naslo-fbsv ②)", () => {
    // .photos-timeline-row (photos.css): padding 4px 4px 0 (horizontal
    // pad 8px) + column gap 4px. n columns need
    // 8 + n*160 + (n-1)*4 = 164n + 4 px; the plain floor(w/160) answer
    // overflowed the row at widths in [160c, 164c+4) — the last cell
    // spilled out and forced a horizontal scrollbar.
    const PAD = 8;
    const GAP = 4;
    const CELLPX = 160;
    expect(columnsFor(164 * 3 + 4, CELLPX, PAD, GAP)).toBe(3); // exactly 3 columns
    // Old-arithmetic boundary: floor(640/160) = 4, but 640px only fits
    // floor((640-8+4)/164) = 3 columns without overflow.
    expect(columnsFor(640, CELLPX, PAD, GAP)).toBe(3);
    expect(columnsFor(650, CELLPX, PAD, GAP)).toBe(3); // mid-interval
    expect(columnsFor(660, CELLPX, PAD, GAP)).toBe(4); // exactly 4 columns (164*4)
    expect(columnsFor(163, CELLPX, PAD, GAP)).toBe(1); // clamp keeps ≥ 1
    expect(columnsFor(0, CELLPX, PAD, GAP)).toBe(1);
  });
});

describe("rowKindAt / rowHeightAt", () => {
  it("header rows carry the fixed height, cell rows the cell px + vpad (naslo-09in)", () => {
    const layout = sampleLayout();
    expect(rowKindAt(layout, 0)).toBe("header");
    expect(rowHeightAt(layout, 0, CELL)).toBe(TIMELINE_HEADER_ROW_PX);
    expect(rowKindAt(layout, 1)).toBe("cell");
    expect(rowHeightAt(layout, 1, CELL)).toBe(CELL + TIMELINE_ROW_VPAD_PX);
    expect(rowKindAt(layout, 99)).toBeUndefined();
    expect(rowHeightAt(layout, -1, CELL)).toBeUndefined();
  });

  it("cell rows absorb the CSS 4px top padding: height = cellPx + vpad (naslo-09in)", () => {
    // .photos-timeline-row is border-box with `padding: 4px 4px 0` while
    // cells paint at cellPx — a cell row sized at bare cellPx left only
    // cellPx-4 of content box, so every cell overflowed 4px into the
    // next row's top and consecutive cell rows touched with ZERO
    // vertical gap (horizontal gap: 4px). The layout math must buy the
    // vertical term: row height = cellPx + TIMELINE_ROW_VPAD_PX, giving
    // every cell a 4px bottom offset that equals the horizontal gap.
    expect(TIMELINE_ROW_VPAD_PX).toBe(4);
    const layout = sampleLayout();
    expect(rowHeightAt(layout, 1, CELL)).toBe(CELL + TIMELINE_ROW_VPAD_PX);
  });
});

describe("locateCell (flat ordinal → bucket + in-bucket index)", () => {
  it("walks buckets in order", () => {
    const layout = sampleLayout();
    expect(locateCell(layout, 0)).toEqual({ timeBucket: "2026-08", index: 0 });
    expect(locateCell(layout, 6)).toEqual({ timeBucket: "2026-08", index: 6 });
    expect(locateCell(layout, 7)).toEqual({ timeBucket: "2026-09", index: 0 });
    expect(locateCell(layout, 9)).toEqual({ timeBucket: "2026-09", index: 2 });
    expect(locateCell(layout, 10)).toBeUndefined();
  });
});

describe("createTimelineGrid (DOM half)", () => {
  function mount(
    counts: { timeBucket: string; count: number }[],
    viewportHeight: number,
    scrollTop = 0,
    columns = 4,
    buffer = 0,
  ) {
    const container = document.createElement("div");
    Object.defineProperty(container, "clientHeight", { configurable: true, value: viewportHeight });
    Object.defineProperty(container, "scrollTop", { configurable: true, value: scrollTop });
    document.body.append(container);
    const headers: Array<{ timeBucket: string; count: number }> = [];
    const cells: Array<{ timeBucket: string; index: number }> = [];
    const bucketFires: string[][] = [];
    const handle = createTimelineGrid(container, {
      cellPx: CELL,
      buffer,
      columns: () => columns,
      renderHeader: (timeBucket, count) => {
        const elh = document.createElement("div");
        elh.className = "photos-timeline-header";
        elh.textContent = `${timeBucket} ${String(count)}`;
        headers.push({ timeBucket, count });
        return elh;
      },
      renderCell: (cell) => {
        const elc = document.createElement("div");
        elc.className = "photos-cell";
        elc.textContent = `${cell.timeBucket}:${String(cell.index)}`;
        cells.push(cell);
        return elc;
      },
      onBucketsVisible: (timeBuckets) => {
        bucketFires.push(timeBuckets);
      },
    });
    handle.setBuckets(counts);
    return { handle, container, headers, cells, bucketFires };
  }

  it("renders only the visible window's headers and cells", () => {
    const { container, headers, cells, bucketFires } = mount(
      [{ timeBucket: "2026-08", count: 7 }, { timeBucket: "2026-09", count: 3 }],
      TIMELINE_HEADER_ROW_PX + 3 * CELL,
    );
    expect(headers.map((h) => h.timeBucket)).toEqual(["2026-08", "2026-09"]);
    // The full viewport: every row is visible → 7 + 3 flat cells.
    expect(cells).toHaveLength(10);
    expect(cells[0]).toEqual({ timeBucket: "2026-08", index: 0 });
    expect(cells[9]).toEqual({ timeBucket: "2026-09", index: 2 });
    // The sizer is honest: full layout height, not the window's (cell
    // rows at CELL + TIMELINE_ROW_VPAD_PX — naslo-09in).
    const sizer = container.querySelector<HTMLElement>(".photos-timeline-sizer");
    expect(sizer?.style.height).toBe(`${String(2 * TIMELINE_HEADER_ROW_PX + 3 * (CELL + TIMELINE_ROW_VPAD_PX))}px`);
    // Both buckets are visible on the first paint → one deduped fire.
    expect(bucketFires).toEqual([["2026-08", "2026-09"]]);
    container.remove();
  });

  it("headers and rows sit at the deterministic layout offsets", () => {
    const { container, headers } = mount(
      [{ timeBucket: "2026-08", count: 7 }, { timeBucket: "2026-09", count: 3 }],
      TIMELINE_HEADER_ROW_PX + 3 * CELL,
    );
    // Row tops are the prefix sums of the layout heights (32/104/104/32
    // — cell rows at CELL + TIMELINE_ROW_VPAD_PX, naslo-09in): header A
    // at 0, header B at 32 + 2*104 = 240. Heights come from the layout
    // math, never from DOM measurement.
    const headerEls = [...container.querySelectorAll<HTMLElement>(".photos-timeline-header")];
    expect(headerEls[0]?.style.top).toBe("0px");
    expect(headerEls[0]?.style.height).toBe(`${String(TIMELINE_HEADER_ROW_PX)}px`);
    expect(headerEls[1]?.style.top).toBe("240px");
    expect(headers).toHaveLength(2);
    container.remove();
  });

  it("scrolling re-renders and lazy-fires only the newly visible buckets", () => {
    const { handle, container, headers, cells, bucketFires } = mount(
      [{ timeBucket: "2026-08", count: 7 }, { timeBucket: "2026-09", count: 3 }],
      TIMELINE_HEADER_ROW_PX + CELL,
    );
    // Only bucket A's header + first cell row fit.
    expect(headers.map((h) => h.timeBucket)).toEqual(["2026-08"]);
    expect(cells.every((c) => c.timeBucket === "2026-08")).toBe(true);
    const afterFirst = bucketFires.length;

    // Scroll so bucket B's header (row 3, top = 32 + 2*(CELL+vpad)) and
    // its cell row enter the window.
    Object.defineProperty(container, "scrollTop", { configurable: true, value: TIMELINE_HEADER_ROW_PX + 2 * (CELL + TIMELINE_ROW_VPAD_PX) });
    container.dispatchEvent(new Event("scroll"));
    expect(headers.at(-1)?.timeBucket).toBe("2026-09");
    expect(bucketFires.length).toBe(afterFirst + 1);
    expect(bucketFires.at(-1)).toEqual(["2026-09"]);

    // Scrolling within the same window must NOT re-fire the buckets.
    Object.defineProperty(container, "scrollTop", { configurable: true, value: TIMELINE_HEADER_ROW_PX + 2 * (CELL + TIMELINE_ROW_VPAD_PX) + 1 });
    container.dispatchEvent(new Event("scroll"));
    expect(bucketFires.length).toBe(afterFirst + 1);
    handle.destroy();
    expect(container.querySelector(".photos-timeline-sizer")).toBeNull();
  });

  it("buffer extends the window by whole rows on both sides", () => {
    // Viewport [400, 500) intersects only row 4; buffer 2 pulls in rows
    // 2 (bucket A's second cell row) and 3 (bucket B's header). Exactly
    // `buffer` rows — the documented contract (the retired implementation
    // applied the buffer as buffer×cellPx pixels of margin).
    const { headers, cells, bucketFires } = mount(
      [{ timeBucket: "2026-08", count: 7 }, { timeBucket: "2026-09", count: 3 }],
      CELL,
      400,
      4,
      2,
    );
    expect(headers.map((h) => h.timeBucket)).toEqual(["2026-09"]);
    expect(cells).toEqual([
      { timeBucket: "2026-08", index: 4 },
      { timeBucket: "2026-08", index: 5 },
      { timeBucket: "2026-08", index: 6 },
      { timeBucket: "2026-09", index: 0 },
      { timeBucket: "2026-09", index: 1 },
      { timeBucket: "2026-09", index: 2 },
    ]);
    expect(bucketFires).toEqual([["2026-08", "2026-09"]]);
  });

  it("columns drift 4→2 without setBuckets: the row partition is rebuilt, no cell silently drops", () => {
    // naslo-bbs0: the row partition (rowCount per bucket) is frozen when
    // setBuckets lays the timeline out, while a repaint after a container
    // resize used to re-read the live column count against that stale
    // partition — narrowing orphaned every cell beyond
    // rowCount×newColumns (photos vanished until the next SSE refresh).
    // Trigger path is the real one: the virtualizer's rect observer
    // (FakeRO, as in ui/virtual.test.ts) fires on the resize — no
    // setBuckets involved. Since naslo-hb4q the width-only rect change is
    // itself reported (the rect width joined the report signature), so
    // the FakeRO entry alone drives the drift repair; refresh() stays as
    // the deterministic re-report (configure always re-reports) and is
    // exactly the SSE-refresh repaint the app issues all the time. The
    // viewport holds the RE-PARTITIONED
    // 2-column layout (2 headers + 4 + 2 cell rows), so every cell of
    // every bucket must be covered after that repaint.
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
    const container = document.createElement("div");
    try {
      // 2×header + ceil(7/2)+ceil(3/2) cell rows — the narrowed layout's
      // honest total height — plus one spare row, so the re-partitioned
      // layout is fully visible and no clamp degeneracy kicks in.
      Object.defineProperty(container, "clientHeight", {
        configurable: true,
        value: 2 * TIMELINE_HEADER_ROW_PX + 4 * CELL + 2 * CELL + CELL,
      });
      document.body.append(container);
      // The column source is a mutable stand-in for the container width:
      // 4 columns at setBuckets time, 2 after the window narrows.
      let cols = 4;
      const handle = createTimelineGrid(container, {
        cellPx: CELL,
        columns: () => cols,
        renderHeader: (timeBucket, count) => {
          const elh = document.createElement("div");
          elh.className = "photos-timeline-header";
          elh.textContent = `${timeBucket} ${String(count)}`;
          return elh;
        },
        renderCell: (cell) => {
          const elc = document.createElement("div");
          elc.className = "photos-cell";
          elc.textContent = `${cell.timeBucket}:${String(cell.index)}`;
          return elc;
        },
      });
      handle.setBuckets([{ timeBucket: "2026-08", count: 7 }, { timeBucket: "2026-09", count: 3 }]);
      const domCells = (): string[] =>
        [...container.querySelectorAll<HTMLElement>(".photos-cell")].map((c) => c.textContent ?? "");
      // Sanity: the first paint at 4 columns covers all 10 flat cells.
      expect(domCells()).toHaveLength(10);

      cols = 2;
      FakeRO.latest?.trigger();
      // The next repaint (refresh — the SSE path) must still cover every
      // cell: bucket A needs 4 rows of 2, bucket B 2 rows of 2, and the
      // viewport shows the whole re-partitioned layout.
      handle.refresh();
      expect(domCells().sort()).toEqual([
        "2026-08:0",
        "2026-08:1",
        "2026-08:2",
        "2026-08:3",
        "2026-08:4",
        "2026-08:5",
        "2026-08:6",
        "2026-09:0",
        "2026-09:1",
        "2026-09:2",
      ]);
      // And a plain scroll repaint on the narrowed grid repaints the
      // re-partitioned rows: scrollTop 400 lands in A's row #4 (332..432),
      // the default buffer of 2 rows pulls the window's top edge up to
      // row #2 — r1 (A:0,1) is virtualized away by the buffer, NOT by the
      // stale-partition drop — and the tail through B:2 stays covered.
      Object.defineProperty(container, "scrollTop", { configurable: true, value: 4 * CELL });
      container.dispatchEvent(new Event("scroll"));
      container.dispatchEvent(new Event("scroll"));
      expect(domCells().sort()).toEqual([
        "2026-08:2",
        "2026-08:3",
        "2026-08:4",
        "2026-08:5",
        "2026-08:6",
        "2026-09:0",
        "2026-09:1",
        "2026-09:2",
      ]);
      handle.destroy();
      container.remove();
    } finally {
      delete (window as unknown as { ResizeObserver?: unknown }).ResizeObserver;
    }
  });

  it("columns drift 2→4 without setBuckets: rows re-partition — no empty rows, honest sizer", () => {
    // The widen half of naslo-bbs0: a layout frozen at 2 columns repaints
    // at 4 — the stale partition paints rows whose flat range starts past
    // the bucket count (empty .photos-timeline-row divs) and the sizer
    // keeps the 2-column total height. Same real trigger path as the
    // narrow case: FakeRO resize entry (now self-repairing since
    // naslo-hb4q) plus refresh() as the deterministic re-report seam.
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
    const container = document.createElement("div");
    try {
      // Tall enough for the frozen 2-column partition (2×header + 4+2
      // cell rows) AND the widened 4-column one (2×header + 2+1 rows).
      Object.defineProperty(container, "clientHeight", {
        configurable: true,
        value: 2 * TIMELINE_HEADER_ROW_PX + 4 * CELL + 2 * CELL + CELL,
      });
      document.body.append(container);
      let cols = 2;
      const handle = createTimelineGrid(container, {
        cellPx: CELL,
        columns: () => cols,
        renderHeader: (timeBucket, count) => {
          const elh = document.createElement("div");
          elh.className = "photos-timeline-header";
          elh.textContent = `${timeBucket} ${String(count)}`;
          return elh;
        },
        renderCell: (cell) => {
          const elc = document.createElement("div");
          elc.className = "photos-cell";
          elc.textContent = `${cell.timeBucket}:${String(cell.index)}`;
          return elc;
        },
      });
      handle.setBuckets([{ timeBucket: "2026-08", count: 7 }, { timeBucket: "2026-09", count: 3 }]);
      const sizer = container.querySelector<HTMLElement>(".photos-timeline-sizer");
      // Frozen at 2 columns: A spans 4 cell rows, B 2 → 2×32 + 6×104 = 688px
      // (cell rows at CELL + vpad — naslo-09in).
      expect(sizer?.style.height).toBe(`${String(2 * TIMELINE_HEADER_ROW_PX + 6 * (CELL + TIMELINE_ROW_VPAD_PX))}px`);

      cols = 4;
      FakeRO.latest?.trigger();
      handle.refresh();
      // Re-partitioned at 4 columns: A spans 2 cell rows, B 1 → back to
      // 2×32 + 3×104 = 376px — the sizer tracks the widened layout, not
      // the stale one.
      expect(sizer?.style.height).toBe(`${String(2 * TIMELINE_HEADER_ROW_PX + 3 * (CELL + TIMELINE_ROW_VPAD_PX))}px`);
      // No empty rows: every painted photo row carries at least one cell
      // (the stale 2-column partition at 4 columns paints rows whose flat
      // range starts past the bucket count).
      const rowEls = [...container.querySelectorAll<HTMLElement>(".photos-timeline-row")];
      expect(rowEls.length).toBe(3);
      expect(rowEls.every((r) => r.querySelectorAll(".photos-cell").length > 0)).toBe(true);
      // And all 10 cells are on screen again.
      const domCells = (): string[] =>
        [...container.querySelectorAll<HTMLElement>(".photos-cell")].map((c) => c.textContent ?? "");
      expect(domCells().sort()).toHaveLength(10);
      handle.destroy();
      container.remove();
    } finally {
      delete (window as unknown as { ResizeObserver?: unknown }).ResizeObserver;
    }
  });

  it("width-only resize 664→484 reflows to 2 columns with no scroll and no refresh (naslo-hb4q)", () => {
    // naslo-hb4q: row heights are width-independent, so a width-only
    // container resize recomputes to the same totalSize + index sequence;
    // the adapter's window signature swallowed it and paint() (the only
    // place the column drift is repaired) never ran — the first row kept
    // its stale 4-column cells until the next scroll/refresh. The real
    // trigger path is the rect observer (FakeRO, no refresh() involved)
    // and columns come from the LIVE clientWidth (no override stub):
    // columnsFor(664,160,8,4)=4 → columnsFor(484,160,8,4)=2.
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
    const container = document.createElement("div");
    try {
      // Tall enough for the re-partitioned 2-column layout (2×header +
      // 4+2 cell rows of 160px + vpad = 1048px) plus one spare row, so
      // every row of both partitions is inside the window.
      Object.defineProperty(container, "clientWidth", { configurable: true, value: 664 });
      Object.defineProperty(container, "clientHeight", {
        configurable: true,
        value: 2 * TIMELINE_HEADER_ROW_PX + 6 * (160 + TIMELINE_ROW_VPAD_PX) + 160,
      });
      document.body.append(container);
      const handle = createTimelineGrid(container, {
        cellPx: 160,
        renderHeader: (timeBucket, count) => {
          const elh = document.createElement("div");
          elh.className = "photos-timeline-header";
          elh.textContent = `${timeBucket} ${String(count)}`;
          return elh;
        },
        renderCell: (cell) => {
          const elc = document.createElement("div");
          elc.className = "photos-cell";
          elc.textContent = `${cell.timeBucket}:${String(cell.index)}`;
          return elc;
        },
      });
      handle.setBuckets([{ timeBucket: "2026-08", count: 7 }, { timeBucket: "2026-09", count: 3 }]);
      const domCells = (): string[] =>
        [...container.querySelectorAll<HTMLElement>(".photos-cell")].map((c) => c.textContent ?? "");
      // Sanity: the first paint at 4 columns covers all 10 flat cells in
      // A's 2 + B's 1 cell rows.
      expect(domCells()).toHaveLength(10);
      expect(container.querySelectorAll(".photos-timeline-row")).toHaveLength(3);

      // The resize: width only — no scroll, no refresh; the rect observer
      // entry is the ONLY event.
      Object.defineProperty(container, "clientWidth", { configurable: true, value: 484 });
      FakeRO.latest?.trigger();

      // columnsFor(484,160,8,4)=2: the row partition must be rebuilt
      // (A=4 rows [2,2,2,1] + B=2 rows [2,1]), every one of the 10 cells
      // stays covered, and the sizer tracks the re-partitioned height
      // (2×32 + 6×(160+4) = 1048px — cell rows carry the vpad, naslo-09in).
      const rowEls = [...container.querySelectorAll<HTMLElement>(".photos-timeline-row")];
      expect(rowEls).toHaveLength(6);
      expect(rowEls.map((r) => r.querySelectorAll(".photos-cell").length)).toEqual([2, 2, 2, 1, 2, 1]);
      expect(domCells().sort()).toEqual([
        "2026-08:0",
        "2026-08:1",
        "2026-08:2",
        "2026-08:3",
        "2026-08:4",
        "2026-08:5",
        "2026-08:6",
        "2026-09:0",
        "2026-09:1",
        "2026-09:2",
      ]);
      const sizer = container.querySelector<HTMLElement>(".photos-timeline-sizer");
      expect(sizer?.style.height).toBe(`${String(2 * TIMELINE_HEADER_ROW_PX + 6 * (160 + TIMELINE_ROW_VPAD_PX))}px`);
      handle.destroy();
      container.remove();
    } finally {
      delete (window as unknown as { ResizeObserver?: unknown }).ResizeObserver;
    }
  });

  it("re-entrant drift configure during refresh: destroy unmounts the LIVE instance (naslo-zto9)", () => {
    // naslo-zto9: columns() reads clientWidth synchronously while the
    // ResizeObserver callback waits for the next frame — a refresh() that
    // lands in that window paints a drifted column count, and paint()'s
    // repair re-enters virtualizer.configure() DURING the outer start().
    // Overwriting destroyInstance unconditionally (the old code) replaced
    // the inner configure's cleanup with the outer instance's already-
    // superseded one: destroy() unmounted a dead instance while the LIVE
    // one's scroll listener and rect observer leaked — once per drifted
    // refresh, for the session's life. FakeRO keeps every observer
    // instance so the leak is per-observer visible, and the scroll probe
    // after destroy proves no listener survived.
    class FakeRO {
      static all: FakeRO[] = [];
      private cb: ResizeObserverCallback;
      els: Element[] = [];
      constructor(cb: ResizeObserverCallback) {
        this.cb = cb;
        FakeRO.all.push(this);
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
    const container = document.createElement("div");
    try {
      // Short viewport: the scroll probe below must MOVE the rendered
      // window (a viewport taller than the layout never re-renders).
      Object.defineProperty(container, "clientHeight", { configurable: true, value: 500 });
      Object.defineProperty(container, "clientWidth", { configurable: true, value: 664 });
      document.body.append(container);
      let cellPaints = 0;
      const handle = createTimelineGrid(container, {
        cellPx: 160, // columnsFor(664,160,8,4)=4 → columnsFor(484,…)=2
        renderHeader: (timeBucket, count) => {
          const elh = document.createElement("div");
          elh.className = "photos-timeline-header";
          elh.textContent = `${timeBucket} ${String(count)}`;
          return elh;
        },
        renderCell: (cell) => {
          cellPaints += 1;
          const elc = document.createElement("div");
          elc.className = "photos-cell";
          elc.textContent = `${cell.timeBucket}:${String(cell.index)}`;
          return elc;
        },
      });
      handle.setBuckets([{ timeBucket: "2026-08", count: 7 }, { timeBucket: "2026-09", count: 3 }]);
      expect(cellPaints).toBeGreaterThan(0);

      // The container width changed but the RO callback has NOT been
      // delivered — the window the bug lives in. refresh()'s configure
      // paints the drifted count and the repair re-enters configure.
      Object.defineProperty(container, "clientWidth", { configurable: true, value: 484 });
      handle.refresh();

      handle.destroy();
      // Every observer ever created must have let go of the container.
      const leaked = FakeRO.all.filter((o) => o.els.length > 0);
      expect(leaked).toHaveLength(0);
      // And no scroll listener survived destroy: scrolling repaints nothing.
      const painted = cellPaints;
      Object.defineProperty(container, "scrollTop", { configurable: true, value: 800 });
      container.dispatchEvent(new Event("scroll"));
      expect(cellPaints).toBe(painted);
    } finally {
      delete (window as unknown as { ResizeObserver?: unknown }).ResizeObserver;
      container.remove();
    }
  });

  it("cell rows paint at cellPx + vpad and the sizer follows — the vertical rhythm equals the horizontal gap (naslo-09in)", () => {
    // The DOM half of the interlock: paint() writes the layout heights
    // as inline styles, so a cell row element must carry
    // cellPx+TIMELINE_ROW_VPAD_PX (border-box: 4px top pad + cellPx of
    // cells) and the sizer must total headers + cell rows at that same
    // math — the geometry the e2e reads back as bounding boxes.
    const { container } = mount(
      [{ timeBucket: "2026-08", count: 8 }],
      TIMELINE_HEADER_ROW_PX + 3 * CELL,
    );
    const row = container.querySelector<HTMLElement>(".photos-timeline-row");
    expect(row?.style.height).toBe(`${String(CELL + TIMELINE_ROW_VPAD_PX)}px`);
    const sizer = container.querySelector<HTMLElement>(".photos-timeline-sizer");
    expect(sizer?.style.height).toBe(`${String(TIMELINE_HEADER_ROW_PX + 2 * (CELL + TIMELINE_ROW_VPAD_PX))}px`);
    // Cells themselves still paint at the square cell size.
    const cell = container.querySelector<HTMLElement>(".photos-cell");
    expect(cell?.style.height).toBe(`${String(CELL)}px`);
    container.remove();
  });

  it("cells beyond the loaded tail render as placeholders (the app decides)", () => {
    // The consumer contract (photosApp.ts renderCell, pinned end-to-end in
    // photosApp.test.ts): a cell whose asset has not arrived renders the
    // app's EMPTY placeholder (no img); once the asset arrives the same
    // flat cell renders the img. The grid never injects or rewrites cell
    // content — it mounts exactly the node renderCell returned.
    const assets = new Set<string>();
    const returned: HTMLElement[] = [];
    const container = document.createElement("div");
    Object.defineProperty(container, "clientHeight", { configurable: true, value: TIMELINE_HEADER_ROW_PX + CELL });
    document.body.append(container);
    const handle = createTimelineGrid(container, {
      cellPx: CELL,
      columns: () => 4,
      renderHeader: (timeBucket) => {
        const head = document.createElement("div");
        head.className = "photos-timeline-header";
        head.textContent = timeBucket;
        return head;
      },
      renderCell: (cell) => {
        // The app's placeholder/loaded fork, mirrored: no asset yet → bare
        // placeholder; asset present → img.
        const node = document.createElement("button");
        node.className = "photos-cell";
        if (assets.has(`${cell.timeBucket}:${String(cell.index)}`)) {
          node.append(document.createElement("img"));
        }
        returned.push(node);
        return node;
      },
    });
    handle.setBuckets([{ timeBucket: "2026-08", count: 4 }]);
    // Unloaded: every mounted cell is the app's bare placeholder (no img).
    let mounted = [...container.querySelectorAll<HTMLElement>("button.photos-cell")];
    expect(mounted).toHaveLength(4);
    expect(mounted.every((c) => c.querySelector("img") === null)).toBe(true);
    // "The app decides" is literal: the grid mounted the exact nodes
    // renderCell returned — no cloning, no content injection.
    expect(mounted.every((c, i) => c === returned[i])).toBe(true);
    // Assets arrive → refresh → the same flat cells now carry imgs.
    for (let i = 0; i < 4; i += 1) assets.add(`2026-08:${String(i)}`);
    handle.refresh();
    mounted = [...container.querySelectorAll<HTMLElement>("button.photos-cell")];
    expect(mounted).toHaveLength(4);
    expect(mounted.every((c) => c.querySelector("img") !== null)).toBe(true);
    handle.destroy();
    container.remove();
  });
});
