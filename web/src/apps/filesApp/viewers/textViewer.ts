/*
 * Text document viewer/editor (naslo-ajyh) — CodeMirror 6 over the read
 * face's full content. LAZY: every CodeMirror import in this module is
 * dynamic, so the editor never enters the Files first-screen chunk.
 *
 * Editing discipline (naslo-98xy contract): the viewer owns NO save logic —
 * it reports edits through onChange and hands bytes back via getContent;
 * the document surface (docView.ts) owns the conditional update flow.
 * The document is a plain UTF-8 buffer here: Naslo does not guess
 * encodings — the read face serves bytes, the browser decodes UTF-8, and
 * a save re-encodes UTF-8 (a legacy-encoding file round-trips as UTF-8;
 * the preview pane's server text sample has the same property).
 */
import { el } from "../../../ui/dom.ts";

/** The handle the document surface drives (shared shape for all viewers). */
export interface DocViewerHandle {
  destroy(): void;
  /** Editable viewers only: the current document as UTF-8 bytes. */
  getContent?: () => Uint8Array;
  /** Whether the document has changes the handle has not reported. */
  fillToolbar?: (bar: HTMLElement) => void;
}

export interface TextViewerOptions {
  winId: string;
  text: string;
  /** Entry extension — picks the CodeMirror language (empty = plain). */
  ext: string;
  editable: boolean;
  /** Fired on every document change (the surface marks the dirty badge). */
  onChange: () => void;
}

const JSON_EXTS = new Set(["json"]);
const YAML_EXTS = new Set(["yaml", "yml"]);

export async function mountTextViewer(
  container: HTMLElement,
  o: TextViewerOptions,
): Promise<DocViewerHandle> {
  const [{ EditorState }, { EditorView, basicSetup }, lang] = await Promise.all([
    import("@codemirror/state"),
    import("codemirror"),
    importLanguage(o.ext),
  ]);
  const view = new EditorView({
    state: EditorState.create({
      doc: o.text,
      extensions: [
        basicSetup,
        ...lang,
        EditorView.editable.of(o.editable),
        EditorState.readOnly.of(!o.editable),
        EditorView.updateListener.of((u) => {
          if (u.docChanged) o.onChange();
        }),
        EditorView.theme({
          "&": { height: "100%", fontSize: "13px" },
          ".cm-scroller": { overflow: "auto", fontFamily: "var(--naslo-font-mono, ui-monospace, monospace)" },
        }),
      ],
    }),
    parent: container,
  });
  const wrap = el("div", { class: "files-doc-editor", "data-testid": `files-doc-editor-${o.winId}` });
  // EditorView created with parent=container appended directly; wrap for
  // the CSS surface (height chain) by re-parenting.
  while (container.firstChild) wrap.append(container.firstChild);
  container.append(wrap);
  return {
    destroy() {
      view.destroy();
      wrap.remove();
    },
    getContent() {
      return new TextEncoder().encode(view.state.doc.toString());
    },
  };
}

/** Language package per extension — each dynamically imported so a code
 * path that never opens a given language pays nothing. */
async function importLanguage(ext: string): Promise<Array<import("@codemirror/state").Extension>> {
  if (JSON_EXTS.has(ext)) {
    const { json } = await import("@codemirror/lang-json");
    return [json()];
  }
  if (YAML_EXTS.has(ext)) {
    const { yaml } = await import("@codemirror/lang-yaml");
    return [yaml()];
  }
  return [];
}

/** Markdown edit mode language (imported by the markdown viewer's edit
 * leg; exported so both legs share one extension vocabulary). */
export async function markdownLanguage(): Promise<Array<import("@codemirror/state").Extension>> {
  const { markdown } = await import("@codemirror/lang-markdown");
  return [markdown()];
}
