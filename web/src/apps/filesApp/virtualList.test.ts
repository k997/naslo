/*
 * Virtual list tests (naslo-53j.3; kernel moved to @tanstack/virtual-core
 * in naslo-h0tb): the DOM half is pinned on the rendered-window contract —
 * only the visible window ± buffer exists as rows, sizer height tracks the
 * full count, scrolling recomputes, and onWindowChange drives cursor
 * pagination in the Files app. The window numbers below are the SAME the
 * retired handwritten range math produced (fixed heights: the core's
 * flat range walk is byte-identical to the old floor/ceil + buffer math).
 * (jsdom has no layout: clientHeight/scrollTop are stubbed/pushed directly,
 * exactly the inputs the adapter's observers read.)
 */
import { describe, expect, it } from "vitest";
import { createVirtualList, DEFAULT_ROW_BUFFER } from "./virtualList.ts";

describe("createVirtualList (DOM half)", () => {
  const rowHeight = 30;

  it("default buffer is 8 (exported for the Files app contract)", () => {
    expect(DEFAULT_ROW_BUFFER).toBe(8);
  });

  function mount(count: number, viewportHeight: number, buffer = DEFAULT_ROW_BUFFER) {
    const container = document.createElement("div");
    Object.defineProperty(container, "clientHeight", { configurable: true, value: viewportHeight });
    document.body.append(container);
    const windows: Array<{ start: number; end: number }> = [];
    const renderedIndexes: number[] = [];
    const handle = createVirtualList(container, {
      rowHeight,
      buffer,
      renderRow: (i) => {
        renderedIndexes.push(i);
        const row = document.createElement("div");
        row.textContent = `row-${String(i)}`;
        row.setAttribute("data-testid", `row-${String(i)}`);
        return row;
      },
      onWindowChange: (w) => windows.push({ ...w }),
    });
    handle.setCount(count);
    return { container, handle, windows, renderedIndexes };
  }

  it("reports the empty window at mount (pagination guard runs from row zero)", () => {
    // The retired implementation fired onWindowChange({0,0}) right at
    // createVirtualList; the Files app's tail check depends on the
    // callback existing from the first recompute.
    const { handle, windows } = mount(0, 300, 8);
    expect(windows[0]).toEqual({ start: 0, end: 0 });
    handle.destroy();
  });

  it("renders only the visible window ± buffer, absolutely positioned", () => {
    const { container, handle, renderedIndexes } = mount(1000, 300, 2);
    // viewport 300 / row 30 = 10 rows; at the top edge there is no room
    // for an above-viewport buffer, so 10 + 2 below-buffer = 12 rows.
    expect(renderedIndexes).toEqual([0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11]);
    const first = container.querySelector<HTMLElement>('[data-testid="row-0"]');
    expect(first?.style.top).toBe("0px");
    expect(first?.style.position).toBe("absolute");
    // The sizer keeps the scrollbar honest for the FULL count.
    const sizer = container.firstElementChild as HTMLElement | null;
    expect(sizer?.style.height).toBe(`${String(1000 * rowHeight)}px`);
    handle.destroy();
    expect(container.firstElementChild).toBeNull();
  });

  it("recomputes on scroll and positions rows at index * rowHeight", () => {
    const { container, handle, renderedIndexes } = mount(1000, 300, 2);
    renderedIndexes.length = 0;
    container.scrollTop = 500 * rowHeight; // row 500 at the top edge
    container.dispatchEvent(new Event("scroll"));
    // start = 500-2, end = 500 + 10 + 2
    expect(renderedIndexes[0]).toBe(498);
    expect(renderedIndexes).toHaveLength(14);
    const row = container.querySelector<HTMLElement>('[data-testid="row-498"]');
    expect(row?.style.top).toBe(`${String(498 * rowHeight)}px`);
    handle.destroy();
  });

  it("reports window changes for cursor pagination (bottom of loaded tail)", () => {
    const { container, handle, windows } = mount(100, 300, 8);
    // Push to the very bottom of the 100 loaded rows.
    container.scrollTop = 100 * rowHeight - 300;
    container.dispatchEvent(new Event("scroll"));
    const last = windows[windows.length - 1];
    expect(last?.end).toBe(100);
    expect(last?.start).toBeGreaterThan(0);
    handle.destroy();
  });

  it("setCount updates the sizer and re-renders the window", () => {
    const { container, handle, renderedIndexes } = mount(0, 300, 8);
    expect(renderedIndexes).toHaveLength(0);
    handle.setCount(1000);
    const sizer = container.firstElementChild as HTMLElement | null;
    expect(sizer?.style.height).toBe(`${String(1000 * rowHeight)}px`);
    // Top edge: 10 visible + 8 below-buffer (no above-buffer room at 0).
    expect(container.querySelectorAll('[data-testid^="row-"]').length).toBe(18);
    handle.destroy();
  });

  it("refresh re-reports the current window without changing it", () => {
    const { handle, windows } = mount(100, 300, 8);
    const before = windows.length;
    handle.refresh();
    expect(windows.length).toBe(before + 1);
    expect(windows[windows.length - 1]).toEqual(windows[before - 1]);
    handle.destroy();
  });
});
