/*
 * XLSX/XLS/ODS viewer (naslo-ajyh) — SheetJS CE, lazily imported. Read-only
 * fallback renderer: sheet tabs + a bounded cell grid (honest truncation
 * notice for huge sheets). Editing spreadsheets is Office-service territory
 * (Phase B); this face never re-serializes workbooks.
 */
import { el } from "../../../ui/dom.ts";
import { t } from "../../../i18n.ts";
import type { DocViewerHandle } from "./textViewer.ts";

/** Cell budget per sheet (the DOM bound; the workbook stays untouched). */
const XLSX_PREVIEW_ROWS = 500;
const XLSX_PREVIEW_COLS = 60;

export interface XlsxViewerOptions {
  winId: string;
  bytes: ArrayBuffer;
}

export async function mountXlsxViewer(
  container: HTMLElement,
  o: XlsxViewerOptions,
): Promise<DocViewerHandle> {
  const XLSX = await import("xlsx");
  const wb = XLSX.read(o.bytes, { type: "array" });
  const root = el("div", { class: "files-doc-xlsx", "data-testid": `files-doc-xlsx-${o.winId}` });
  const tabs = el("div", { class: "files-doc-xlsx-tabs", role: "tablist", "aria-label": t("files.doc.sheets.aria") });
  const sheetHost = el("div", { class: "files-doc-xlsx-body" });
  root.append(tabs, sheetHost);
  container.append(root);

  const renderSheet = (name: string): void => {
    const ws = wb.Sheets[name];
    if (ws === undefined) {
      sheetHost.replaceChildren();
      return;
    }
    const grid = XLSX.utils.sheet_to_json<string[]>(ws, {
      header: 1,
      raw: false,
      defval: "",
      blankrows: false,
    });
    const rows = grid.slice(0, XLSX_PREVIEW_ROWS);
    const table = el("table", {
      class: "files-doc-csv",
      "data-testid": `files-doc-xlsx-sheet-${o.winId}`,
    });
    if (rows.length > 0) {
      const head = el("thead");
      const headRow = el("tr");
      for (const cell of rows[0]!.slice(0, XLSX_PREVIEW_COLS)) {
        headRow.append(el("th", {}, String(cell)));
      }
      head.append(headRow);
      const tbody = el("tbody");
      for (const row of rows.slice(1)) {
        const tr = el("tr");
        for (const cell of row.slice(0, XLSX_PREVIEW_COLS)) {
          tr.append(el("td", {}, String(cell)));
        }
        tbody.append(tr);
      }
      table.append(head, tbody);
    }
    const parts: Node[] = [table];
    if (grid.length > XLSX_PREVIEW_ROWS) {
      parts.push(el("p", { class: "files-doc-note", "data-i18n": "files.doc.csv.truncated" },
        t("files.doc.csv.truncated").replace("{n}", String(XLSX_PREVIEW_ROWS))));
    }
    sheetHost.replaceChildren(el("div", { class: "files-doc-csvwrap" }, ...parts));
  };

  wb.SheetNames.forEach((name, idx) => {
    const tab = el("button", {
      type: "button",
      class: "files-doc-xlsx-tab",
      role: "tab",
      "data-testid": `files-doc-xlsx-tab-${o.winId}-${String(idx)}`,
    }, name);
    tab.addEventListener("click", () => {
      for (const other of Array.from(tabs.children)) other.classList.remove("is-active");
      tab.classList.add("is-active");
      renderSheet(name);
    });
    tabs.append(tab);
  });
  const first = wb.SheetNames[0];
  if (first !== undefined) {
    tabs.children[0]?.classList.add("is-active");
    renderSheet(first);
  }

  return {
    destroy() {
      root.remove();
    },
  };
}
