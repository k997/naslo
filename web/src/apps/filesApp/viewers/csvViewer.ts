/*
 * CSV/TSV viewer (naslo-ajyh) — preview leg: Papa Parse into a bounded
 * table (in-memory discipline: a huge sheet renders its first rows with an
 * honest truncation notice, never an unbounded DOM). Edit leg stays
 * textual (the shared text viewer) — a spreadsheet UI is Office-service
 * territory, not a half-editor.
 */
import { el } from "../../../ui/dom.ts";
import { t } from "../../../i18n.ts";
import { mountTextViewer, type DocViewerHandle } from "./textViewer.ts";

/** Preview rows budget (the DOM bound; the full text stays editable). */
export const CSV_PREVIEW_ROWS = 2000;

export interface CsvViewerOptions {
  winId: string;
  text: string;
  ext: string;
  editable: boolean;
  onChange: () => void;
}

export async function mountCsvViewer(
  container: HTMLElement,
  o: CsvViewerOptions,
): Promise<DocViewerHandle> {
  if (!o.editable) {
    await renderCsvTable(container, o.winId, o.text, o.ext === "tsv" ? "\t" : undefined);
    return { destroy() { container.replaceChildren(); } };
  }
  return mountTextViewer(container, {
    winId: o.winId, text: o.text, ext: o.ext, editable: true, onChange: o.onChange,
  });
}

export async function renderCsvTable(container: HTMLElement, winId: string, text: string, delimiter?: string): Promise<void> {
  const { default: Papa } = await import("papaparse");
  const parsed = Papa.parse<string[]>(text.trim(), {
    delimiter,
    skipEmptyLines: "greedy",
  });
  const rows = (parsed.data ?? []).filter((r) => Array.isArray(r) && r.length > 0);
  const shown = rows.slice(0, CSV_PREVIEW_ROWS);
  const table = el("table", { class: "files-doc-csv", "data-testid": `files-doc-csv-${winId}` });
  if (shown.length > 0) {
    const head = el("thead");
    const headRow = el("tr");
    shown[0]!.forEach((cell) => headRow.append(el("th", {}, String(cell))));
    head.append(headRow);
    const tbody = el("tbody");
    for (const row of shown.slice(1)) {
      const tr = el("tr");
      row.forEach((cell) => tr.append(el("td", {}, String(cell))));
      tbody.append(tr);
    }
    table.append(head, tbody);
  }
  const parts: Array<Node> = [table];
  if (rows.length > CSV_PREVIEW_ROWS) {
    parts.push(el("p", {
      class: "files-doc-note",
      "data-i18n": "files.doc.csv.truncated",
    }, t("files.doc.csv.truncated").replace("{n}", String(CSV_PREVIEW_ROWS))));
  }
  const wrap = el("div", { class: "files-doc-csvwrap" });
  wrap.append(...parts);
  container.replaceChildren(wrap);
}
