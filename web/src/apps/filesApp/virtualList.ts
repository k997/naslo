/*
 * Virtual list (issue naslo-53j.3; windowing kernel moved to
 * @tanstack/virtual-core behind ui/virtual.ts in naslo-h0tb): directories
 * can hold thousands of entries, so the Files list renders only the
 * visible window ± a fixed buffer of rows — a scroll container (overflow
 * auto) with a sizer of the FULL row count keeps the native scrollbar
 * honest, and rows are absolutely positioned at the core's item offsets.
 *
 * Pagination is the caller's business: onWindowChange reports the rendered
 * window after every range recompute (mount, scroll, setCount, refresh, —
 * where ResizeObserver exists — container resize) so the Files app can
 * append the next server page (cursor continuation) when the window
 * reaches the loaded tail.
 */

import { createVanillaVirtualizer, type VanillaVirtualFrame } from "../../ui/virtual.ts";

export interface VisibleWindow {
  /** First rendered row index (inclusive, clamped to 0). */
  start: number;
  /** One past the last rendered row index (clamped to count). */
  end: number;
}

export const DEFAULT_ROW_BUFFER = 8;

/** Files list row height in px — the single source of truth for the app
 * (rowHeight option), files.css (MUST match its row rule) and the e2e
 * geometry gate (e2e/files-virtual-stress.spec.ts imports this constant
 * instead of pinning a literal, naslo-nnn0). Defined here, not in
 * filesApp.ts, because filesApp.ts imports CSS and playwright specs must
 * not drag the CSS chain into the transpiler — same reason the Photos
 * geometry constants live in timelineGrid.ts rather than photosApp.ts
 * (see the PHOTOS_CELL_PX note in e2e/photos.spec.ts). */
export const FILE_ROW_HEIGHT_PX = 48;

export interface VirtualListOptions {
  /** Fixed row height in px (must match the CSS). */
  rowHeight: number;
  /** Extra rows rendered above/below the viewport (default 8). */
  buffer?: number;
  /** Builds one row element for index i; positioning is done here. */
  renderRow: (index: number) => HTMLElement;
  /** Fired after each range recompute (scroll, setCount, refresh). */
  onWindowChange?: (w: VisibleWindow) => void;
}

export interface VirtualListHandle {
  setCount: (count: number) => void;
  /** Recomputes the visible window now (also after programmatic scrolls). */
  refresh: () => void;
  destroy: () => void;
}

/** Mounts a virtual list INTO `container` (the scroll container). The
 * container's own box is the caller's layout concern; this module only
 * manages its children. */
export function createVirtualList(
  container: HTMLElement,
  opts: VirtualListOptions,
): VirtualListHandle {
  const buffer = opts.buffer ?? DEFAULT_ROW_BUFFER;
  const sizer = document.createElement("div");
  sizer.className = "files-list-sizer";
  sizer.style.position = "relative";
  sizer.style.width = "100%";
  container.append(sizer);

  let count = 0;
  const estimateSize = (): number => opts.rowHeight;

  function paint(frame: VanillaVirtualFrame): void {
    const rows: HTMLElement[] = [];
    for (const item of frame.items) {
      const row = opts.renderRow(item.index);
      row.style.position = "absolute";
      row.style.top = `${String(item.start)}px`;
      row.style.height = `${String(item.size)}px`;
      row.style.left = "0";
      row.style.right = "0";
      rows.push(row);
    }
    sizer.style.height = `${String(frame.totalSize)}px`;
    sizer.replaceChildren(...rows);
    const first = frame.items[0];
    const last = frame.items[frame.items.length - 1];
    const w: VisibleWindow =
      first === undefined || last === undefined
        ? { start: 0, end: 0 }
        : { start: first.index, end: last.index + 1 };
    opts.onWindowChange?.(w);
  }

  const virtualizer = createVanillaVirtualizer({
    container,
    count: 0,
    estimateSize,
    overscan: buffer,
    onChange: paint,
  });

  return {
    setCount(next: number) {
      count = next;
      virtualizer.update({ count: next, estimateSize });
    },
    refresh() {
      virtualizer.configure({ count, estimateSize });
    },
    destroy() {
      virtualizer.destroy();
      sizer.remove();
    },
  };
}
