/*
 * DOCX viewer (naslo-ajyh) — docx-preview, lazily imported. Strictly a
 * read-only FALLBACK renderer (无完整 Office 服务时的轻量回退): fidelity is
 * the library's, edits are never offered here — DOCX editing is Office
 * service territory (Phase B), and a save of re-serialized docx from this
 * renderer would corrupt real documents.
 *
 * Untrusted-file dual-gate twin of the markdown viewer (naslo-2teo4): the
 * file is attacker-controllable OOXML, so whatever the library renders is
 * passed through DOMPurify at the sink before it stays in the app DOM —
 * the renderer's own output surface (embedded styles/relations/images)
 * never becomes a raw-HTML execution path.
 */
import type { DocViewerHandle } from "./textViewer.ts";

export interface DocxViewerOptions {
  winId: string;
  bytes: ArrayBuffer;
}

export async function mountDocxViewer(
  container: HTMLElement,
  o: DocxViewerOptions,
): Promise<DocViewerHandle> {
  const [{ renderAsync }, { default: DOMPurify }] = await Promise.all([
    import("docx-preview"),
    import("dompurify"),
  ]);
  const body = document.createElement("div");
  body.className = "files-doc-docx";
  body.dataset["testid"] = `files-doc-docx-${o.winId}`;
  container.append(body);
  await renderAsync(o.bytes, body, undefined, {
    inWrapper: true,
    ignoreWidth: false,
    breakPages: true,
    experimental: false,
  });
  // Sink sanitize (markdownViewer's shape): the write target's content was
  // just produced by the library from untrusted bytes, not by us — the
  // only innerHTML here re-writes the sanitized projection of itself.
  body.innerHTML = DOMPurify.sanitize(body.innerHTML, { USE_PROFILES: { html: true } });
  return {
    destroy() {
      body.remove();
    },
  };
}
