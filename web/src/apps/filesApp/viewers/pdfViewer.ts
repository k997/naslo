/*
 * PDF viewer (naslo-ajyh, search/fullscreen naslo-kid8) — pdf.js, lazily
 * imported (the worker asset is imported with Vite's ?url so the build
 * emits it and the main chunk pays nothing). Zoom + page navigation and a
 * text search ride the document toolbar.
 *
 * Search contract (honest scope): page text is indexed per page through
 * getTextContent; every match is the bounding box of its text ITEM
 * (pdf.js text items never cross items), with the matched span located
 * proportionally inside the item's advance width — a highlight is exact
 * for monospace-consistent runs and approximate where kerning compresses
 * characters. Matches navigate across pages; the current match renders
 * emphasized. A failed text extraction answers "no matches" for that
 * page's leg — never a fabricated count.
 */
import { el } from "../../../ui/dom.ts";
import { t } from "../../../i18n.ts";
import { functionalIcon } from "../../../ui/icons/index.ts";
import type { DocViewerHandle } from "./textViewer.ts";

const ZOOM_STEPS = [0.5, 0.75, 1, 1.25, 1.5, 2, 3];

export interface PdfViewerOptions {
  winId: string;
  bytes: ArrayBuffer;
}

/** One located occurrence: the page, its text item, and the matched span
 * as fractions of the item's string (see header: item-bounded highlight). */
interface PdfMatch {
  page: number; // 0-based
  item: number; // index into the page's text items
  startFrac: number;
  endFrac: number;
}

interface TextItemBox {
  str: string;
  transform: number[];
  width: number;
  height: number;
}

export async function mountPdfViewer(
  container: HTMLElement,
  o: PdfViewerOptions,
): Promise<DocViewerHandle> {
  const pdfjs = await import("pdfjs-dist");
  const workerUrl = (await import("pdfjs-dist/build/pdf.worker.min.mjs?url")).default;
  pdfjs.GlobalWorkerOptions.workerSrc = workerUrl;
  const doc = await pdfjs.getDocument({ data: new Uint8Array(o.bytes) }).promise;

  let pageIndex = 0;
  let zoomIdx = Math.max(0, ZOOM_STEPS.indexOf(1));
  let renderSeq = 0;
  let destroyed = false;
  /** Toolbar-owned document listeners (fullscreenchange), torn down by
   * destroy. Per-instance by construction: the closure owns it. */
  let toolbarCleanup: (() => void) | null = null;

  /** Lazily extracted text items per page (search leg). */
  const pageItems = new Map<number, TextItemBox[]>();

  const viewportEl = el("div", { class: "files-doc-pdf", "data-testid": `files-doc-pdf-${o.winId}` });
  const pageFrame = el("div", { class: "files-doc-pdf-frame" });
  const pageCanvas = document.createElement("canvas");
  const highlightCanvas = document.createElement("canvas");
  pageCanvas.className = "files-doc-pdf-page";
  pageCanvas.dataset["testid"] = `files-doc-pdf-page-${o.winId}`;
  highlightCanvas.className = "files-doc-pdf-highlights";
  pageFrame.append(pageCanvas, highlightCanvas);
  viewportEl.append(pageFrame);
  container.append(viewportEl);

  /* --- search state ----------------------------------------------------- */
  let query = "";
  let matches: PdfMatch[] = [];
  let matchIdx = -1; // -1 = no matches / not searched

  async function itemsFor(page: number): Promise<TextItemBox[]> {
    const cached = pageItems.get(page);
    if (cached !== undefined) return cached;
    try {
      const p = await doc.getPage(page + 1);
      const content = await p.getTextContent();
      const items: TextItemBox[] = [];
      for (const item of content.items) {
        if (!("str" in item)) continue;
        const ti = item as { str: string; transform: number[]; width: number; height: number };
        if (ti.str === "") continue;
        items.push({ str: ti.str, transform: ti.transform, width: ti.width, height: ti.height });
      }
      pageItems.set(page, items);
      return items;
    } catch {
      pageItems.set(page, []); // extraction failed: this page answers "no matches"
      return [];
    }
  }

  async function runSearch(): Promise<void> {
    const needle = query.trim().toLowerCase();
    matches = [];
    matchIdx = -1;
    if (needle !== "") {
      // 命中即定位第一处(当前高亮与计数从 1/n 起步,不留在"未定位"态)。
      for (let p = 0; p < doc.numPages; p += 1) {
        const items = await itemsFor(p);
        for (let i = 0; i < items.length; i += 1) {
          const haystack = items[i]!.str.toLowerCase();
          let from = 0;
          for (;;) {
            const at = haystack.indexOf(needle, from);
            if (at === -1) break;
            matches.push({ page: p, item: i, startFrac: at / haystack.length, endFrac: (at + needle.length) / haystack.length });
            from = at + needle.length;
          }
        }
      }
    }
    if (matches.length > 0) matchIdx = 0;
    updateMatchLabel();
    await drawHighlights();
  }

  function stepMatch(delta: number): void {
    if (matches.length === 0) return;
    matchIdx = (matchIdx + delta + matches.length) % matches.length;
    const target = matches[matchIdx]!;
    updateMatchLabel();
    if (target.page !== pageIndex) {
      pageIndex = target.page;
      void render();
      return;
    }
    void drawHighlights();
  }

  let matchLabel = el("span", { class: "files-doc-zoom-label", "data-testid": `files-doc-pdf-matches-${o.winId}` });
  function updateMatchLabel(): void {
    if (query.trim() === "") {
      matchLabel.textContent = "";
    } else if (matches.length === 0) {
      matchLabel.textContent = t("files.doc.pdf.match.none");
    } else {
      matchLabel.textContent = t("files.doc.pdf.matches")
        .replace("{i}", String(matchIdx + 1))
        .replace("{n}", String(matches.length));
    }
  }

  /** Draws the current page's match boxes onto the highlight overlay using
   * the text-item transform mapped through the viewport (pdf.js standard
   * text-layer math, proportional span inside the item). */
  async function drawHighlights(): Promise<void> {
    const ctx = highlightCanvas.getContext("2d");
    if (ctx === null) return;
    ctx.clearRect(0, 0, highlightCanvas.width, highlightCanvas.height);
    if (matches.length === 0) return;
    const page = await doc.getPage(pageIndex + 1);
    const viewport = page.getViewport({ scale: ZOOM_STEPS[zoomIdx] ?? 1 });
    const items = await itemsFor(pageIndex);
    for (let i = 0; i < matches.length; i += 1) {
      const m = matches[i]!;
      if (m.page !== pageIndex) continue;
      const item = items[m.item];
      if (item === undefined) continue;
      const tx = pdfjs.Util.transform(viewport.transform, item.transform);
      const fontHeight = Math.hypot(tx[2], tx[3]);
      const itemWidth = item.width * viewport.scale;
      const left = tx[4] + itemWidth * m.startFrac;
      const width = Math.max(2, itemWidth * (m.endFrac - m.startFrac));
      const top = tx[5] - fontHeight;
      const current = i === matchIdx;
      ctx.fillStyle = current ? "rgba(255, 170, 0, 0.55)" : "rgba(255, 210, 0, 0.3)";
      ctx.fillRect(left, top, width, fontHeight * 1.15);
    }
  }

  async function render(): Promise<void> {
    const seq = ++renderSeq;
    const page = await doc.getPage(pageIndex + 1);
    if (seq !== renderSeq || destroyed) return;
    const viewport = page.getViewport({ scale: ZOOM_STEPS[zoomIdx] ?? 1 });
    for (const canvas of [pageCanvas, highlightCanvas]) {
      canvas.width = Math.floor(viewport.width);
      canvas.height = Math.floor(viewport.height);
    }
    const ctx = pageCanvas.getContext("2d");
    if (ctx !== null) {
      await page.render({ canvas: pageCanvas, viewport }).promise;
    }
    updatePageLabel();
    await drawHighlights();
  }

  let pageLabel = el("span", { class: "files-doc-zoom-label", "data-testid": `files-doc-pdf-pageinfo-${o.winId}` });
  function updatePageLabel(): void {
    pageLabel.textContent = t("files.doc.page").replace("{n}", String(pageIndex + 1)).replace("{m}", String(doc.numPages));
  }

  function nav(delta: number): void {
    pageIndex = Math.min(doc.numPages - 1, Math.max(0, pageIndex + delta));
    void render();
  }
  function zoom(delta: number): void {
    zoomIdx = Math.min(ZOOM_STEPS.length - 1, Math.max(0, zoomIdx + delta));
    void render();
  }

  await render();

  return {
    destroy() {
      destroyed = true;
      renderSeq += 1;
      toolbarCleanup?.();
      toolbarCleanup = null;
      void doc.cleanup();
      viewportEl.remove();
    },
    fillToolbar(bar: HTMLElement) {
      // Search: input + match count + prev/next (naslo-kid8).
      const search = el("input", {
        type: "search",
        class: "files-doc-pdf-search",
        "data-testid": `files-doc-pdf-search-${o.winId}`,
        placeholder: t("files.doc.pdf.search.placeholder"),
        "aria-label": t("files.doc.pdf.search.aria"),
      });
      let searchSeq = 0;
      search.addEventListener("input", () => {
        const seq = ++searchSeq;
        const value = search.value;
        window.setTimeout(() => {
          if (seq !== searchSeq || destroyed) return;
          query = value;
          void runSearch();
        }, 250);
      });
      search.addEventListener("keydown", (ev) => {
        if ((ev as KeyboardEvent).key === "Enter") {
          ev.preventDefault();
          stepMatch(ev.shiftKey ? -1 : 1);
        }
      });
      // naslo-s5747 (viewer 残留文本字形 → Lucide):the ‹ › − + text
      // glyphs become real Lucide glyphs at 16px; every aria-label is
      // unchanged (the catalog name was and stays the accessible name).
      const matchPrev = el("button", {
        type: "button", class: "files-doc-tool", "data-testid": `files-doc-pdf-match-prev-${o.winId}`,
        "aria-label": t("files.doc.pdf.match.prev"),
      }, functionalIcon("chevron-left", { size: 16 }));
      matchPrev.addEventListener("click", () => stepMatch(-1));
      const matchNext = el("button", {
        type: "button", class: "files-doc-tool", "data-testid": `files-doc-pdf-match-next-${o.winId}`,
        "aria-label": t("files.doc.pdf.match.next"),
      }, functionalIcon("chevron-right", { size: 16 }));
      matchNext.addEventListener("click", () => stepMatch(1));
      matchLabel = el("span", { class: "files-doc-zoom-label", "data-testid": `files-doc-pdf-matches-${o.winId}` });
      updateMatchLabel();

      // Fullscreen on the scroll viewport (naslo-kid8). The toggle rides
      // the fullscreenchange event so Esc-exit keeps the label honest.
      const fullscreenBtn = el("button", {
        type: "button", class: "files-doc-tool", "data-testid": `files-doc-pdf-fullscreen-${o.winId}`,
        "aria-label": t("files.doc.fullscreen"),
      }, "⛶");
      const syncFullscreenLabel = (): void => {
        const active = document.fullscreenElement === viewportEl;
        fullscreenBtn.setAttribute("aria-label", t(active ? "files.doc.fullscreen.exit" : "files.doc.fullscreen"));
        fullscreenBtn.classList.toggle("is-active", active);
      };
      document.addEventListener("fullscreenchange", syncFullscreenLabel);
      fullscreenBtn.addEventListener("click", () => {
        if (document.fullscreenElement === viewportEl) {
          void document.exitFullscreen();
        } else {
          void viewportEl.requestFullscreen();
        }
      });
      toolbarCleanup = () => document.removeEventListener("fullscreenchange", syncFullscreenLabel);

      const prev = el("button", {
        type: "button", class: "files-doc-tool", "data-testid": `files-doc-pdf-prev-${o.winId}`,
        "aria-label": t("files.doc.page.prev"),
      }, functionalIcon("chevron-left", { size: 16 }));
      prev.addEventListener("click", () => nav(-1));
      const next = el("button", {
        type: "button", class: "files-doc-tool", "data-testid": `files-doc-pdf-next-${o.winId}`,
        "aria-label": t("files.doc.page.next"),
      }, functionalIcon("chevron-right", { size: 16 }));
      next.addEventListener("click", () => nav(1));
      pageLabel = el("span", { class: "files-doc-zoom-label", "data-testid": `files-doc-pdf-pageinfo-${o.winId}` });
      updatePageLabel();
      const out = el("button", {
        type: "button", class: "files-doc-tool", "data-testid": `files-doc-zoom-out-${o.winId}`,
        "aria-label": t("files.doc.zoom.out"),
      }, functionalIcon("zoom-out", { size: 16 }));
      out.addEventListener("click", () => zoom(-1));
      const inp = el("button", {
        type: "button", class: "files-doc-tool", "data-testid": `files-doc-zoom-in-${o.winId}`,
        "aria-label": t("files.doc.zoom.in"),
      }, functionalIcon("zoom-in", { size: 16 }));
      inp.addEventListener("click", () => zoom(1));
      bar.append(search, matchPrev, matchLabel, matchNext, fullscreenBtn, prev, next, pageLabel, out, inp);
    },
  };
}
