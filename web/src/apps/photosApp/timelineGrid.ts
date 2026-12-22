/*
 * Virtualized bucket timeline grid (issue naslo-6xx.5.1.1, §6.6: the
 * front end builds the virtualized timeline FROM the server's buckets —
 * Naslo builds no photo index of its own). Layout model:
 *
 *   bucket A (count 7, columns 4)  → 1 header row + 2 cell rows
 *   bucket B (count 3, columns 4)  → 1 header row + 1 cell row
 *
 * Rows are flattened into one virtual scroll space with two heights
 * (TIMELINE_HEADER_ROW_PX for headers, cellPx + TIMELINE_ROW_VPAD_PX for
 * photo rows — the vpad buys the CSS 4px top padding, naslo-09in). Since
 * naslo-h0tb the windowing kernel is @tanstack/virtual-core behind
 * ui/virtual.ts (shared with apps/filesApp/virtualList): row heights are
 * fed as the authoritative estimateSize, so the core never re-measures the
 * DOM and the layout stays the deterministic math below — only the visible
 * window ± buffer rows renders, over an honest full-height sizer. Bucket
 * ASSETS load lazily: the app passes resolveCell, and buckets whose rows
 * enter the window are fetched through onBucketsVisible — the wire stays
 * per-bucket (GET /api/photos/timeline/bucket), never a client-side index.
 */

import { createVanillaVirtualizer, type VanillaVirtualFrame } from "../../ui/virtual.ts";

/** Height of one month/section header row in px (MUST match
 * photos.css .photos-timeline-header). */
export const TIMELINE_HEADER_ROW_PX = 32;

export interface TimelineBucketInput {
  timeBucket: string;
  count: number;
}

export interface TimelineBucketLayout {
  timeBucket: string;
  count: number;
  /** Global row index of the bucket's header row. */
  headerRow: number;
  /** Global row index of the bucket's first photo row. */
  firstCellRow: number;
  /** Photo rows this bucket occupies (ceil(count / columns)). */
  rowCount: number;
}

export interface TimelineLayout {
  entries: TimelineBucketLayout[];
  /** Total virtual rows (headers + photo rows). */
  rows: number;
}

/** Row kinds for the height lookup (plain union: no enums under
 * erasableSyntaxOnly). */
export type RowKind = "header" | "cell";

/** Horizontal chrome of one .photos-timeline-row (MUST match photos.css,
 * which lays it out with --naslo-space-1 = 4px): the row's left+right
 * padding (2 × 4px) and the gap between cell columns. */
export const TIMELINE_ROW_PAD_PX = 8;
export const TIMELINE_ROW_GAP_PX = 4;

/** Vertical chrome of one .photos-timeline-row (MUST match photos.css,
 * which pads the row's top with --naslo-space-1 = 4px; naslo-09in): the
 * row is border-box and its cells paint at cellPx, so the CELL row's
 * height is cellPx + this pad — the pad is the grid's vertical rhythm,
 * equal to the horizontal gap so the cell lattice is symmetric. A cell
 * row sized at bare cellPx left the 4px pad eating into the cells (each
 * row overflowed 4px into the next row's top; consecutive cell rows
 * touched with zero vertical gap). */
export const TIMELINE_ROW_VPAD_PX = 4;

/** Columns for a container width: never zero. The row's horizontal
 * padding and inter-column gap are subtracted/absorbed so the LAST
 * column never spills past the container edge — the plain
 * floor(width/cell) arithmetic answered c for every width in
 * [cellPx·c, (cellPx+gap)·c + padH − gap) and forced a horizontal
 * scrollbar there (naslo-fbsv ②). */
export function columnsFor(widthPx: number, cellPx: number, padPx = 0, gapPx = 0): number {
  if (widthPx <= 0 || cellPx <= 0) return 1;
  return Math.max(1, Math.floor((widthPx - padPx + gapPx) / (cellPx + gapPx)));
}

/** Flattens buckets into the virtual row space. Zero-count buckets still
 * get their header row (the month exists on the wire). Columns < 1 is
 * clamped to 1. */
export function layoutTimeline(buckets: readonly TimelineBucketInput[], columns: number): TimelineLayout {
  const cols = Math.max(1, columns);
  const entries: TimelineBucketLayout[] = [];
  let row = 0;
  for (const b of buckets) {
    const headerRow = row;
    row += 1;
    const firstCellRow = row;
    const rowCount = Math.ceil(b.count / cols);
    row += rowCount;
    entries.push({ timeBucket: b.timeBucket, count: b.count, headerRow, firstCellRow, rowCount });
  }
  return { entries, rows: row };
}

/** Row kind lookup for a global row index (undefined when out of range). */
export function rowKindAt(layout: TimelineLayout, row: number): RowKind | undefined {
  if (row < 0 || row >= layout.rows) return undefined;
  const entry = entryAtRow(layout, row);
  if (entry === undefined) return undefined;
  if (row === entry.headerRow) return "header";
  if (row >= entry.firstCellRow && row < entry.firstCellRow + entry.rowCount) return "cell";
  return undefined;
}

/** Binary-searches the contiguous row interval for a bucket. Timeline
 * painting invokes this for each visible row, so lookup cost stays
 * logarithmic as the number of server buckets grows. */
function entryAtRow(layout: TimelineLayout, row: number): TimelineBucketLayout | undefined {
  let low = 0;
  let high = layout.entries.length;
  while (low < high) {
    const mid = low + Math.floor((high - low) / 2);
    const entry = layout.entries[mid];
    if (entry === undefined || entry.headerRow > row) high = mid;
    else low = mid + 1;
  }
  const entry = layout.entries[low - 1];
  if (entry === undefined || row >= entry.firstCellRow + entry.rowCount) return undefined;
  return entry;
}

/** Height of one global row (undefined when out of range). A CELL row is
 * cellPx + TIMELINE_ROW_VPAD_PX (the CSS top pad — naslo-09in); a header
 * row is the fixed band height. */
export function rowHeightAt(layout: TimelineLayout, row: number, cellPx: number): number | undefined {
  const kind = rowKindAt(layout, row);
  if (kind === undefined) return undefined;
  return kind === "header" ? TIMELINE_HEADER_ROW_PX : cellPx + TIMELINE_ROW_VPAD_PX;
}

/** One resolved flat cell: which bucket, which index inside it. */
export interface LocatedCell {
  timeBucket: string;
  /** Asset index within the bucket (0-based, < bucket.count). */
  index: number;
}

/** Maps a flat cell ordinal (0..assetCount-1, bucket order preserved) to
 * its bucket + in-bucket index. The flat order IS the display order the
 * grid renders. */
export function locateCell(layout: TimelineLayout, flatIndex: number): LocatedCell | undefined {
  let remaining = flatIndex;
  for (const e of layout.entries) {
    if (remaining < e.count) return { timeBucket: e.timeBucket, index: remaining };
    remaining -= e.count;
  }
  return undefined;
}

/* --------------------------------------------------------------------- */
/* DOM half                                                              */
/* --------------------------------------------------------------------- */

export interface TimelineGridOptions {
  /** Square photo cell size in px (must match the CSS). */
  cellPx: number;
  /** Extra rows rendered above/below the viewport (default 2). */
  buffer?: number;
  /** Columns come from the container width × cellPx. The grid freezes
   * the value its row partition was built with and re-lays the timeline
   * out from the stored buckets whenever a repaint observes a drifted
   * live count (resize/refresh), so this stays consistent with the rows
   * actually painted. Tests can pin it via this override when jsdom has
   * no layout. When omitted the container's clientWidth is used. */
  columns?: () => number;
  /** Renders one bucket header (positioning is done here). */
  renderHeader: (timeBucket: string, count: number) => HTMLElement;
  /** Renders one photo cell; assets may not be loaded yet — the app
   * decides placeholder vs img. */
  renderCell: (cell: LocatedCell) => HTMLElement;
  /** Fired with every bucket whose header or cells are in the rendered
   * window (deduped per window recompute). */
  onBucketsVisible?: (timeBuckets: string[]) => void;
}

export interface TimelineGridHandle {
  /** Re-layouts from the given bucket list (counts are the wire's). */
  setBuckets: (buckets: readonly TimelineBucketInput[]) => void;
  /** Repaints after new assets arrived / a resize. */
  refresh: () => void;
  destroy: () => void;
}

/** Mounts a virtualized bucket timeline INTO `container` (the scroll
 * container). Layout/positioning only; data lives in the app. */
export function createTimelineGrid(container: HTMLElement, opts: TimelineGridOptions): TimelineGridHandle {
  const buffer = opts.buffer ?? 2;
  const sizer = document.createElement("div");
  sizer.className = "photos-timeline-sizer";
  sizer.style.position = "relative";
  sizer.style.width = "100%";
  container.append(sizer);

  let layout: TimelineLayout = { entries: [], rows: 0 };
  let lastVisible = new Set<string>();
  /** The bucket list the layout was built from (re-partition source when
   * the column count drifts). */
  let buckets: readonly TimelineBucketInput[] = [];
  /** Column count the CURRENT `layout` was partitioned with (naslo-bbs0):
   * the frozen truth paint() uses — never a live re-read against a stale
   * row partition. */
  let layoutColumns = columns();
  /** Guards the re-entrant paint configure() fires during a drift
   * re-layout (also terminates degenerate columns() stubs). */
  let relayouting = false;

  function columns(): number {
    if (opts.columns !== undefined) return opts.columns();
    return columnsFor(container.clientWidth, opts.cellPx, TIMELINE_ROW_PAD_PX, TIMELINE_ROW_GAP_PX);
  }

  const estimateRow = (row: number): number => rowHeightAt(layout, row, opts.cellPx) ?? 0;

  /** Re-partitions the stored buckets with the current column count and
   * reports one fresh frame (a re-layout, not a repaint: configure()
   * rebuilds the virtualizer, which paints synchronously). */
  function relayout(): void {
    layoutColumns = columns();
    layout = layoutTimeline(buckets, layoutColumns);
    lastVisible = new Set();
    virtualizer.configure({ count: layout.rows, estimateSize: estimateRow });
  }

  function paint(frame: VanillaVirtualFrame): void {
    if (!relayouting && columns() !== layoutColumns) {
      // The container resized without a setBuckets (the virtualizer's
      // rect path). The row partition above is frozen at the old column
      // count — repainting it with a fresh live count would orphan every
      // cell beyond rowCount×newColumns (photos silently vanish on
      // narrow-down) and show empty rows plus a wrong sizer on widen.
      // Re-layout instead and let configure()'s fresh frame paint.
      relayouting = true;
      try {
        relayout();
      } finally {
        relayouting = false;
      }
      return;
    }
    const rows: HTMLElement[] = [];
    const visibleBuckets = new Set<string>();
    for (const item of frame.items) {
      const entry = entryAtRow(layout, item.index);
      if (entry === undefined) continue;
      const kind = item.index === entry.headerRow ? "header" : "cell";
      if (kind === "header") {
        visibleBuckets.add(entry.timeBucket);
        const head = opts.renderHeader(entry.timeBucket, entry.count);
        head.style.position = "absolute";
        head.style.top = `${String(item.start)}px`;
        head.style.height = `${String(TIMELINE_HEADER_ROW_PX)}px`;
        head.style.left = "0";
        head.style.right = "0";
        rows.push(head);
      } else if (kind === "cell") {
        // One photo row: `layoutColumns` cells laid out horizontally — the
        // FROZEN count, the same value the row partition was built with
        // (a live re-read here is the naslo-bbs0 cell-drop bug). The
        // in-bucket index arithmetic NEVER crosses the bucket boundary —
        // a partially filled last row just renders fewer cells.
        const cols = layoutColumns;
        visibleBuckets.add(entry.timeBucket);
        const rowInBucket = item.index - entry.firstCellRow;
        const rowEl = document.createElement("div");
        rowEl.className = "photos-timeline-row";
        rowEl.style.position = "absolute";
        rowEl.style.top = `${String(item.start)}px`;
        rowEl.style.height = `${String(item.size)}px`;
        rowEl.style.left = "0";
        rowEl.style.right = "0";
        for (let c = 0; c < cols; c += 1) {
          const index = rowInBucket * cols + c;
          if (index >= entry.count) break;
          const node = opts.renderCell({ timeBucket: entry.timeBucket, index });
          node.style.width = `${String(opts.cellPx)}px`;
          node.style.height = `${String(opts.cellPx)}px`;
          rowEl.append(node);
        }
        rows.push(rowEl);
      }
    }
    sizer.style.height = `${String(frame.totalSize)}px`;
    sizer.replaceChildren(...rows);

    const changed = visibleBuckets.size !== lastVisible.size || [...visibleBuckets].some((b) => !lastVisible.has(b));
    if (changed && visibleBuckets.size > 0) {
      lastVisible = visibleBuckets;
      opts.onBucketsVisible?.([...visibleBuckets]);
    } else if (visibleBuckets.size === 0 && lastVisible.size > 0) {
      lastVisible = visibleBuckets;
    }
  }

  const virtualizer = createVanillaVirtualizer({
    container,
    count: 0,
    estimateSize: estimateRow,
    overscan: buffer,
    onChange: paint,
  });

  return {
    setBuckets(next) {
      buckets = next;
      relayout();
    },
    refresh() {
      // A drifted column count is repaired by paint()'s drift check, which
      // this configure() unconditionally re-reports into.
      virtualizer.configure({ count: layout.rows, estimateSize: estimateRow });
    },
    destroy() {
      virtualizer.destroy();
      sizer.remove();
    },
  };
}
