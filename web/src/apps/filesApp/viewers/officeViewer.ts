/*
 * ONLYOFFICE Document Server adapter (naslo-wsgw7) — the engine adapter
 * behind the open-with registry (openwith.ts 头注的 Phase B 形状): the
 * Files business layers never import an Office SDK; this module owns the
 * engine's session lifecycle end to end.
 *
 * Mount flow (the backend owns every security-relevant fact):
 *   1. createOfficeSession → the backend stats the object, pins the
 *      version, signs the config JWT and answers {apiScriptUrl, editor,
 *      token} (internal/api/office.go — the refusals are typed and pass
 *      through verbatim: DEPENDENCY_BLOCKED when no DS is connected,
 *      UNSUPPORTED outside the edit vocabulary).
 *   2. Load api.js from the DS origin (once per origin, lazily — the
 *      script never enters the Files first-screen chunk).
 *   3. new DocsAPI.DocEditor(el, {...editor, token, type, width,
 *      height}) — `editor` and `token` pass through VERBATIM (前端不做
 *      再加工; document key and both server-to-server URLs are the
 *      backend's).
 *
 * Save model: the DS owns saving. On editor close DS posts the save
 * callback; the backend downloads the DS-cached file and lands it with
 * the conditional update (expect = the session's pinned version — a
 * concurrent edit makes the save fail honestly). This module only
 * surfaces DS events (state changes / errors) into the doc surface's
 * status line. destroyEditor() closes the session from our side; DS
 * still fires the save callback afterwards, so closing never loses the
 * edit (实测 DS 10.0.0.169: destroyEditor 触发 status 2 保存回调).
 */
import { createOfficeSession, type OfficeSessionResponse } from "../../../api/office.ts";
import { languageStore } from "../../../i18n.ts";

/** The minimal shape of the DS global (api.js defines DocsAPI). */
interface DocEditorInstance {
  destroyEditor(): void;
}

declare global {
  interface Window {
    DocsAPI?: new (elementId: string, config: Record<string, unknown>) => DocEditorInstance;
  }
}

/** One script load per DS origin; concurrent mounts share the promise. */
const apiScripts = new Map<string, Promise<void>>();

function loadApiScript(src: string): Promise<void> {
  const existing = apiScripts.get(src);
  if (existing !== undefined) return existing;
  const load = new Promise<void>((resolve, reject) => {
    const script = document.createElement("script");
    script.src = src;
    script.async = true;
    script.addEventListener("load", () => resolve());
    script.addEventListener("error", () => {
      apiScripts.delete(src);
      script.remove();
      reject(new Error("office: the document server script failed to load"));
    });
    document.head.append(script);
  });
  apiScripts.set(src, load);
  return load;
}

export interface OfficeViewerOptions {
  winId: string;
  rootId: string;
  /** Wire path (root-relative) — the session request's path. */
  wirePath: string;
  /** Status line updates from DS events (text, isError). */
  onStatus: (text: string, isError: boolean) => void;
}

export interface OfficeViewerHandle {
  destroy(): void;
  /** True while DS reports unsaved changes in the editor surface. */
  isDirty(): boolean;
}

export async function mountOfficeViewer(
  body: HTMLElement,
  opts: OfficeViewerOptions,
): Promise<OfficeViewerHandle> {
  const lang = languageStore.getState().locale === "zh" ? "zh-CN" : "en";
  // 1. The session (typed refusals propagate verbatim to the caller's
  // error box — the doc surface renders them as-is).
  const session: OfficeSessionResponse = await createOfficeSession({
    rootId: opts.rootId,
    path: opts.wirePath,
    lang,
  });

  // 2. api.js from the DS origin (cross-origin script; the DS base URL
  // is the connected instance's registered fact).
  await loadApiScript(session.apiScriptUrl);
  if (window.DocsAPI === undefined) {
    throw new Error("office: the document server api failed to initialize");
  }

  // 3. The editor. DS events drive the status line; dirty tracks the
  // DS-reported document state (close-time decisions may consult it).
  let dirty = false;
  let destroyed = false;
  const holder = document.createElement("div");
  holder.className = "files-doc-office";
  holder.setAttribute("data-testid", `files-doc-office-${opts.winId}`);
  body.replaceChildren(holder);
  const editorId = `office-editor-${opts.winId}`;
  const anchor = document.createElement("div");
  anchor.id = editorId;
  holder.append(anchor);

  const editor = new window.DocsAPI(editorId, {
    ...session.editor,
    token: session.token,
    type: "desktop",
    width: "100%",
    height: "100%",
    events: {
      onDocumentStateChange(event: { data?: boolean }): void {
        dirty = event.data === true;
        if (dirty) {
          opts.onStatus("", false);
        }
      },
      onError(event: { data?: unknown }): void {
        opts.onStatus(dsEventText(event.data), true);
      },
      onWarning(event: { data?: unknown }): void {
        opts.onStatus(dsEventText(event.data), false);
      },
      onInfo(event: { data?: unknown }): void {
        opts.onStatus(dsEventText(event.data), false);
      },
    },
  });

  return {
    destroy(): void {
      if (destroyed) return;
      destroyed = true;
      // destroyEditor closes the DS session; DS fires the save callback
      // server-side afterwards — closing never loses the edit.
      try {
        editor.destroyEditor();
      } catch {
        // A torn-down iframe must not mask the surface close itself.
      }
      holder.remove();
    },
    isDirty(): boolean {
      return dirty;
    },
  };
}

/** DS event payloads are the engine's own words (string or {message}) —
 * rendered verbatim, never translated (UIP 纪律: 上游词汇不出本模块的
 * 投影,不造第二套文案). */
function dsEventText(data: unknown): string {
  if (typeof data === "string") return data;
  if (typeof data === "object" && data !== null && "message" in data) {
    const m = (data as { message?: unknown }).message;
    if (typeof m === "string") return m;
  }
  return "";
}
