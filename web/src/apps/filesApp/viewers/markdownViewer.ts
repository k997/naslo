/*
 * Markdown viewer (naslo-ajyh) — preview leg: markdown-it render, sanitized
 * through DOMPurify before it ever touches the DOM (files are untrusted
 * input: no raw HTML execution path exists — html:false at the parser AND
 * the sanitizer at the sink). Edit leg: CodeMirror with the markdown
 * language (mounted through the shared text viewer).
 */
import { el } from "../../../ui/dom.ts";
import { mountTextViewer, type DocViewerHandle } from "./textViewer.ts";

export interface MarkdownViewerOptions {
  winId: string;
  text: string;
  ext: string;
  editable: boolean;
  onChange: () => void;
}

export async function mountMarkdownViewer(
  container: HTMLElement,
  o: MarkdownViewerOptions,
): Promise<DocViewerHandle> {
  if (!o.editable) {
    renderMarkdown(container, o.winId, o.text);
    return { destroy() { container.replaceChildren(); } };
  }
  // Editable markdown mounts the CodeMirror editor directly (the preview
  // is a mode switch the surface drives via renderMarkdownInto).
  return mountTextViewer(container, {
    winId: o.winId, text: o.text, ext: o.ext, editable: true, onChange: o.onChange,
  });
}

/** Renders sanitized markdown HTML into a clean container (the preview
 * mode of the document surface). Never used with un-sanitized input. */
export async function renderMarkdownInto(container: HTMLElement, winId: string, text: string): Promise<void> {
  await renderMarkdown(container, winId, text);
}

async function renderMarkdown(container: HTMLElement, winId: string, text: string): Promise<void> {
  const [{ default: MarkdownIt }, { default: DOMPurify }] = await Promise.all([
    import("markdown-it"),
    import("dompurify"),
  ]);
  const md = new MarkdownIt({ html: false, linkify: true, breaks: false });
  const clean = DOMPurify.sanitize(md.render(text), { USE_PROFILES: { html: true } });
  const body = el("div", {
    class: "files-doc-markdown",
    "data-testid": `files-doc-markdown-${winId}`,
  });
  // The ONLY innerHTML on this surface — the assignment target was just
  // created empty and the payload passed DOMPurify (untrusted-input rule).
  body.innerHTML = clean;
  for (const a of Array.from(body.querySelectorAll("a"))) {
    a.setAttribute("rel", "noopener noreferrer nofollow");
  }
  container.replaceChildren(body);
}
