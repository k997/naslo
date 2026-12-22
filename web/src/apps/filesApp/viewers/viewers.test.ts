/*
 * Markdown/CSV viewer leg tests (naslo-ajyh). The markdown leg's security
 * contract: files are untrusted input — raw HTML never executes (parser
 * html:false) AND the sink is DOMPurify-sanitized (defense in depth).
 * The CSV leg renders a bounded table with an honest truncation notice.
 * The DOCX leg (naslo-2teo4) pins the same sink discipline: whatever the
 * renderer leaves in the container is sanitized before mount returns
 * (docx-preview is mocked to emit hostile markup — the pinned behavior is
 * OUR sink, not the library's renderer).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderMarkdownInto } from "./markdownViewer.ts";
import { CSV_PREVIEW_ROWS, renderCsvTable } from "./csvViewer.ts";
import { mountDocxViewer } from "./docxViewer.ts";

const { renderAsyncMock } = vi.hoisted(() => ({ renderAsyncMock: vi.fn() }));
vi.mock("docx-preview", () => ({ renderAsync: renderAsyncMock }));

describe("markdown rendering", () => {
  it("renders formatting and sanitizes active content", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    try {
      await renderMarkdownInto(
        host,
        "w1",
        [
          "# Title",
          "",
          "**bold** and [a link](https://example.com)",
          "",
          "<script>window.__pwned = true;</script>",
          "<img src=x onerror=\"window.__pwned = true\">",
          "<iframe src=\"https://evil.example\"></iframe>",
        ].join("\n"),
      );
      const body = host.querySelector(".files-doc-markdown")!;
      expect(body).not.toBeNull();
      expect(body.querySelector("h1")?.textContent).toBe("Title");
      expect(body.querySelector("strong")?.textContent).toBe("bold");
      // No script/iframe/onerror survives the sink.
      expect(body.querySelector("script")).toBeNull();
      expect(body.querySelector("iframe")).toBeNull();
      expect(body.querySelector("[onerror]")).toBeNull();
      expect((window as unknown as { __pwned?: boolean }).__pwned).toBeUndefined();
      const link = body.querySelector("a");
      expect(link?.getAttribute("rel")).toContain("noopener");
    } finally {
      host.remove();
    }
  });
});

describe("csv table rendering", () => {
  it("renders headers, rows and cells verbatim", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    try {
      await renderCsvTable(host, "w1", "name,age\nalice,3\nbob,4\n");
      const table = host.querySelector<HTMLTableElement>('[data-testid="files-doc-csv-w1"]')!;
      expect(table.querySelectorAll("thead th")).toHaveLength(2);
      expect(table.querySelectorAll("tbody tr")).toHaveLength(2);
      expect(table.querySelector("tbody tr td")?.textContent).toBe("alice");
    } finally {
      host.remove();
    }
  });

  it("truncates honestly past the preview budget", async () => {
    const lines = ["i,v"];
    for (let i = 0; i < CSV_PREVIEW_ROWS + 50; i += 1) lines.push(`${i},x`);
    const host = document.createElement("div");
    document.body.append(host);
    try {
      await renderCsvTable(host, "w1", lines.join("\n"));
      const table = host.querySelector('[data-testid="files-doc-csv-w1"]')!;
      expect(table.querySelectorAll("tbody tr")).toHaveLength(CSV_PREVIEW_ROWS - 1);
      expect(host.querySelector(".files-doc-note")).not.toBeNull();
    } finally {
      host.remove();
    }
  });

  it("honors an explicit tab delimiter for tsv", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    try {
      await renderCsvTable(host, "w1", "a\tb\n1\t2\n", "\t");
      const table = host.querySelector('[data-testid="files-doc-csv-w1"]')!;
      expect(table.querySelectorAll("thead th")).toHaveLength(2);
    } finally {
      host.remove();
    }
  });
});

describe("docx rendering sink (naslo-2teo4)", () => {
  beforeEach(() => {
    renderAsyncMock.mockReset();
  });

  afterEach(() => {
    document.body.replaceChildren();
    delete (window as unknown as { __docxPwned?: boolean }).__docxPwned;
  });

  it("sanitizes active content the renderer leaves behind (script/event attributes)", async () => {
    // The mock plays a hostile (or compromised) renderer: its DOM output
    // carries script nodes and event-handler attributes. The mount's sink
    // must strip them before the content stays in the app DOM.
    renderAsyncMock.mockImplementation(async (_data: ArrayBuffer, body: HTMLElement) => {
      body.innerHTML = [
        '<p class="docx">legit paragraph</p>',
        "<script>window.__docxPwned = true;</script>",
        '<img src=x onerror="window.__docxPwned = true">',
        '<div onclick="window.__docxPwned = true">click</div>',
        '<iframe src="https://evil.example"></iframe>',
      ].join("");
    });
    const host = document.createElement("div");
    document.body.append(host);
    const handle = await mountDocxViewer(host, { winId: "w1", bytes: new ArrayBuffer(0) });
    try {
      const body = host.querySelector('[data-testid="files-doc-docx-w1"]')!;
      expect(body).not.toBeNull();
      // Legit content survives; no script/iframe/event attribute does.
      expect(body.querySelector("p.docx")?.textContent).toBe("legit paragraph");
      expect(body.querySelector("script")).toBeNull();
      expect(body.querySelector("iframe")).toBeNull();
      expect(body.querySelector("[onerror]")).toBeNull();
      expect(body.querySelector("[onclick]")).toBeNull();
      expect((window as unknown as { __docxPwned?: boolean }).__docxPwned).toBeUndefined();
    } finally {
      handle.destroy();
    }
  });

  it("keeps a docx-like projection intact through the sanitize (no preview regression)", async () => {
    // What a normal render emits — section wrapper with layout style,
    // table cells with colspan, data-URI images — must survive the sink
    // unchanged (the sanitize adds a gate, not a fidelity loss).
    renderAsyncMock.mockImplementation(async (_data: ArrayBuffer, body: HTMLElement) => {
      body.innerHTML = '<section class="docx" style="width: 595.3pt"><p style="text-align: center">kept</p>'
        + '<table><tbody><tr><td colspan="2">cell</td></tr></tbody></table>'
        + '<img src="data:image/png;base64,iVBORw0KGgo=" alt="pic"></section>';
    });
    const host = document.createElement("div");
    document.body.append(host);
    const handle = await mountDocxViewer(host, { winId: "w2", bytes: new ArrayBuffer(0) });
    try {
      const body = host.querySelector('[data-testid="files-doc-docx-w2"]')!;
      const section = body.querySelector("section.docx") as HTMLElement;
      expect(section).not.toBeNull();
      expect(section.getAttribute("style")).toContain("595.3pt");
      expect(section.querySelector('p[style*="text-align"]')?.textContent).toBe("kept");
      expect(section.querySelector("td")?.getAttribute("colspan")).toBe("2");
      const img = section.querySelector("img");
      expect(img?.getAttribute("src")).toBe("data:image/png;base64,iVBORw0KGgo=");
      expect(img?.getAttribute("alt")).toBe("pic");
    } finally {
      handle.destroy();
    }
  });
});
