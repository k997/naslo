/*
 * Document surface (naslo-ajyh) — the Files window's in-window "打开文件"
 * view. One surface, per-format viewers behind it (openwith.ts decides);
 * all heavy libraries load lazily through the viewer modules.
 *
 * Save flow (naslo-98xy contract — 保存绝不冒险覆盖):
 *   1. On open the surface stats the object FIRST (fresh non-expired
 *      objectToken + modTime) and then reads content with that token —
 *      the editor's base version is one server observation.
 *   2. 保存 posts the whole buffer to /files/update with the base token
 *      as the ifMatch precondition. 409 RESOURCE_VERSION_CONFLICT (or a
 *      drift 410) opens the IN-PLACE conflict panel — 加载新版本 (discard
 *      local edits, reload), 另存为副本 (TUS upload under a new name),
 *      覆盖保存 (explicit overwrite: re-observe, then update against the
 *      fresh version — the user's documented "以本次修改覆盖" decision).
 *   3. OBJECT_TOKEN_EXPIRED mid-session (edits longer than the token TTL)
 *      re-observes: same modTime → the file is untouched, retry once with
 *      the fresh token; any other answer → the honest conflict path.
 *   4. 404 on save (file deleted elsewhere) → gone panel (另存为副本 /
 *      关闭). Every other refusal renders verbatim (UIP).
 */
import { el } from "../../ui/dom.ts";
import { functionalIcon } from "../../ui/icons/index.ts";
import { t } from "../../i18n.ts";
import {
  readFile,
  statFile,
  updateFileContent,
  fileErrorCode,
  fileErrorMessage,
  type FileUpdateResult,
} from "../../api/files.ts";
import { errorBox, type Refusal } from "../../ui/refusal.ts";
import { skeleton } from "../../ui/skeleton.ts";
import { confirmDialog } from "../../ui/confirm.ts";
import { promptDialog } from "../../ui/prompt.ts";
import { enqueueUpload } from "./transferRunner.ts";
import { notify } from "../../ui/notify.ts";
import type { DocumentViewerId } from "./openwith.ts";
import type { DocViewerHandle } from "./viewers/textViewer.ts";

export interface DocContext {
  winId: string;
  rootId: string;
  /** Display path ("/dir/name.ext") — parent dir of a save-as-copy upload. */
  displayPath: string;
  /** Wire path (root-relative) for every API call. */
  wirePath: string;
  name: string;
  size: number;
  viewer: DocumentViewerId;
  editable: boolean;
  /** Host callbacks: refresh the listing row / reuse the download transfer. */
  onSaved: (res: FileUpdateResult) => void;
  onDownload: () => void;
  /** Host tears the surface down (back to the listing). */
  onClose: () => void;
}

export interface DocController {
  el: HTMLElement;
  destroy(): void;
  /** Escape leg: always consumed while the surface is open (a dirty close
   * asks in-place first). */
  handleClose(): boolean;
}

/** The text-family viewers that edit a UTF-8 buffer. */
const TEXTISH = new Set<DocumentViewerId>(["text", "markdown", "csv"]);

export function renderDocView(container: HTMLElement, ctx: DocContext): DocController {
  const abort = new AbortController();
  let destroyed = false;
  let loadSeq = 0;

  /* --- version base (the ifMatch carrier) ------------------------------- */
  let baseToken = "";
  let baseModTime = "";
  /** The edited buffer state for textish viewers. */
  let dirty = false;
  let saving = false;
  let mode: "preview" | "edit" = ctx.viewer === "text" ? "edit" : "preview";
  /** Conflict / gone panel: set while an alternative-action choice is open. */
  let panel: "none" | "conflict" | "gone" = "none";
  let pendingBytes: Uint8Array | null = null;
  let loadFailure: Refusal | null = null;
  let statusText = "";
  let statusIsError = false;
  let viewer: DocViewerHandle | null = null;
  /** The text the current viewer leg holds (mode switches pass it along). */
  let docText = "";

  /* --- static skeleton ---------------------------------------------------- */
  const root = el("section", { class: "files-doc", "data-testid": `files-doc-${ctx.winId}` });
  const toolbar = el("div", { class: "files-doc-toolbar" });
  const backBtn = el("button", {
    type: "button",
    class: "files-doc-back",
    "data-testid": `files-doc-back-${ctx.winId}`,
    "aria-label": t("files.doc.back"),
    // naslo-9o28c: 文本字形(‹/⭳)与全站 Lucide 功能图标双轨,回归统一集。
  }, functionalIcon("chevron-left", { size: 16 }));
  backBtn.addEventListener("click", () => requestClose());
  const title = el("span", { class: "files-doc-title" }, ctx.name); // product data, verbatim
  const extras = el("div", { class: "files-doc-extras" });
  const modeBtn = el("button", {
    type: "button",
    class: "files-doc-tool",
    "data-testid": `files-doc-mode-${ctx.winId}`,
  });
  modeBtn.addEventListener("click", () => void toggleMode());
  const saveBtn = el("button", {
    type: "button",
    class: "files-doc-save",
    "data-testid": `files-doc-save-${ctx.winId}`,
  });
  saveBtn.addEventListener("click", () => void save());
  const downloadBtn = el("button", {
    type: "button",
    class: "files-doc-tool",
    "data-testid": `files-doc-download-${ctx.winId}`,
    "aria-label": t("files.entry.action.download"),
  }, functionalIcon("download", { size: 16 }));
  downloadBtn.addEventListener("click", () => ctx.onDownload());
  const dirtyBadge = el("span", {
    class: "files-doc-dirty",
    "data-testid": `files-doc-dirty-${ctx.winId}`,
    "data-i18n": "files.doc.dirty",
  }, t("files.doc.dirty"));
  const status = el("span", {
    class: "files-doc-status",
    role: "status",
    "aria-live": "polite",
    "data-testid": `files-doc-status-${ctx.winId}`,
  });
  const body = el("div", { class: "files-doc-body", "data-testid": `files-doc-body-${ctx.winId}` });
  const panelHost = el("div", { class: "files-doc-panelhost" });
  toolbar.append(backBtn, title, extras, dirtyBadge, modeBtn, saveBtn, downloadBtn);
  root.append(toolbar, status, panelHost, body);
  container.append(root);

  renderToolbar();

  void load();

  /* --- loading ------------------------------------------------------------ */
  async function load(): Promise<void> {
    const seq = ++loadSeq;
    loadFailure = null;
    panel = "none";
    pendingBytes = null;
    dirty = false;
    docText = "";
    body.replaceChildren(skeleton(`files-doc-loading-${ctx.winId}`, { labelKey: "files.doc.loading" }));
    renderToolbar();
    try {
      if (ctx.viewer === "office") {
        // Engine leg (naslo-wsgw7): no local stat/read — the adapter's
        // session request IS the server-side observation (version-pinned
        // token, signed config); the bytes never pass through this
        // surface (§ office.go 会话语义).
        await mountViewer(new ArrayBuffer(0));
        return;
      }
      // Stat FIRST: a fresh non-expired token + the authoritative mtime.
      const st = await statFile({ rootId: ctx.rootId, path: ctx.wirePath }, { signal: abort.signal });
      if (seq !== loadSeq) return;
      baseToken = st.objectToken;
      baseModTime = st.modTime;
      const res = await readFile(
        { rootId: ctx.rootId, path: ctx.wirePath, objectToken: st.objectToken },
        { signal: abort.signal },
      );
      const buf = await res.arrayBuffer();
      if (seq !== loadSeq) return;
      await mountViewer(buf);
    } catch (err: unknown) {
      if (seq !== loadSeq || destroyed) return;
      loadFailure = refusalOf(err);
      body.replaceChildren(errorBox(`files-doc-load-error-${ctx.winId}`, loadFailure, {
        rootClass: "files-refusal",
        rootRole: "alert",
        retry: () => void load(),
      }));
    }
  }

  async function mountViewer(buf: ArrayBuffer): Promise<void> {
    if (viewer !== null) {
      viewer.destroy();
      viewer = null;
    }
    const seq = loadSeq;
    if (TEXTISH.has(ctx.viewer)) {
      docText = new TextDecoder().decode(buf);
      await mountCurrentTextLeg();
    } else if (ctx.viewer === "office") {
      const { mountOfficeViewer } = await import("./viewers/officeViewer.ts");
      if (seq !== loadSeq || destroyed) return;
      const handle = await mountOfficeViewer(body, {
        winId: ctx.winId,
        rootId: ctx.rootId,
        wirePath: ctx.wirePath,
        onStatus: (text, isError) => {
          statusIsError = isError;
          statusText = text;
          renderToolbar();
        },
      });
      if (seq !== loadSeq || destroyed) {
        handle.destroy();
        return;
      }
      viewer = { destroy: () => handle.destroy() };
    } else if (ctx.viewer === "pdf") {
      const { mountPdfViewer } = await import("./viewers/pdfViewer.ts");
      if (seq !== loadSeq || destroyed) return;
      viewer = await mountPdfViewer(body, { winId: ctx.winId, bytes: buf });
      viewer.fillToolbar?.(extras);
    } else if (ctx.viewer === "docx") {
      const { mountDocxViewer } = await import("./viewers/docxViewer.ts");
      if (seq !== loadSeq || destroyed) return;
      viewer = await mountDocxViewer(body, { winId: ctx.winId, bytes: buf });
    } else if (ctx.viewer === "xlsx") {
      const { mountXlsxViewer } = await import("./viewers/xlsxViewer.ts");
      if (seq !== loadSeq || destroyed) return;
      viewer = await mountXlsxViewer(body, { winId: ctx.winId, bytes: buf });
    }
    renderToolbar();
  }

  /** Mounts the current mode's text leg (editor or formatted preview). */
  async function mountCurrentTextLeg(): Promise<void> {
    const seq = loadSeq;
    if (ctx.viewer === "markdown") {
      const { mountMarkdownViewer, renderMarkdownInto } = await import("./viewers/markdownViewer.ts");
      if (seq !== loadSeq || destroyed) return;
      if (mode === "edit") {
        viewer = await mountMarkdownViewer(body, {
          winId: ctx.winId, text: docText, ext: extOf(ctx.name), editable: true,
          onChange: markDirty,
        });
      } else {
        body.replaceChildren();
        await renderMarkdownInto(body, ctx.winId, docText);
        viewer = { destroy() { body.replaceChildren(); } };
      }
    } else if (ctx.viewer === "csv") {
      const { mountCsvViewer, renderCsvTable } = await import("./viewers/csvViewer.ts");
      if (seq !== loadSeq || destroyed) return;
      if (mode === "edit") {
        viewer = await mountCsvViewer(body, {
          winId: ctx.winId, text: docText, ext: extOf(ctx.name), editable: true,
          onChange: markDirty,
        });
      } else {
        body.replaceChildren();
        await renderCsvTable(body, ctx.winId, docText, extOf(ctx.name) === "tsv" ? "\t" : undefined);
        viewer = { destroy() { body.replaceChildren(); } };
      }
    } else {
      const { mountTextViewer } = await import("./viewers/textViewer.ts");
      if (seq !== loadSeq || destroyed) return;
      viewer = await mountTextViewer(body, {
        winId: ctx.winId, text: docText, ext: extOf(ctx.name), editable: true,
        onChange: markDirty,
      });
    }
  }

  function markDirty(): void {
    if (!dirty) {
      dirty = true;
      renderToolbar();
    }
  }

  async function toggleMode(): Promise<void> {
    if (!ctx.editable || saving) return;
    // Capture the editor leg's buffer before tearing it down.
    if (mode === "edit" && viewer?.getContent !== undefined) {
      docText = new TextDecoder().decode(viewer.getContent());
    }
    mode = mode === "edit" ? "preview" : "edit";
    await mountCurrentTextLeg();
    renderToolbar();
  }

  /* --- saving --------------------------------------------------------------- */
  async function save(): Promise<void> {
    if (!ctx.editable || saving || dirty === false || viewer?.getContent === undefined) return;
    const bytes = viewer.getContent();
    saving = true;
    statusIsError = false;
    statusText = t("files.doc.saving");
    renderToolbar();
    await postUpdate(bytes, baseToken, false);
    saving = false;
    renderToolbar();
  }

  /** One conditional update attempt. retryOnRefresh: the OBJECT_TOKEN_EXPIRED
   * leg may re-observe and retry exactly once (same modTime = untouched). */
  async function postUpdate(bytes: Uint8Array, token: string, isRetry: boolean): Promise<void> {
    try {
      const res = await updateFileContent(
        { rootId: ctx.rootId, path: ctx.wirePath, objectToken: token, content: bytes },
        { signal: abort.signal },
      );
      baseToken = res.objectToken;
      baseModTime = res.modTime;
      dirty = false;
      pendingBytes = null;
      panel = "none";
      renderPanel(); // a visible conflict/gone panel comes down on success
      statusIsError = false;
      statusText = t("files.doc.saved").replace("{time}", clockOf(res.modTime));
      ctx.onSaved(res);
    } catch (err: unknown) {
      const code = fileErrorCode(err);
      const http = httpStatusOf(err);
      if (code === "OBJECT_TOKEN_EXPIRED" && !isRetry) {
        // Token outlived its TTL. Re-observe WITHOUT a token and compare
        // mtimes: unchanged → safe single retry with the fresh token;
        // changed → the conflict path (an expired token proves nothing).
        try {
          const st = await statFile({ rootId: ctx.rootId, path: ctx.wirePath }, { signal: abort.signal });
          if (st.modTime === baseModTime) {
            baseToken = st.objectToken;
            await postUpdate(bytes, st.objectToken, true);
            return;
          }
          showConflict(bytes);
        } catch {
          showConflict(bytes);
        }
        return;
      }
      if (http === 409 || code === "OBJECT_DRIFTED" || code === "OBJECT_GONE" || code === "RESCAN_REQUIRED") {
        showConflict(bytes);
        return;
      }
      if (http === 404) {
        pendingBytes = bytes;
        panel = "gone";
        statusIsError = true;
        statusText = "";
        renderPanel();
        renderToolbar();
        return;
      }
      statusIsError = true;
      statusText = `${fileErrorCode(err)} — ${fileErrorMessage(err)}`;
    }
  }

  /* --- conflict / gone panels ------------------------------------------------ */
  function showConflict(bytes: Uint8Array): void {
    pendingBytes = bytes;
    panel = "conflict";
    statusIsError = false;
    statusText = "";
    renderPanel();
    renderToolbar();
  }

  function renderPanel(): void {
    panelHost.replaceChildren();
    if (panel === "none" || pendingBytes === null) return;
    if (panel === "conflict") {
      const box = el("div", {
        class: "files-doc-conflict",
        role: "alert",
        "data-testid": `files-doc-conflict-${ctx.winId}`,
      });
      box.append(el("p", { class: "files-doc-conflict-title" }, t("files.doc.conflict.title")));
      box.append(el("p", { class: "files-doc-conflict-text" }, t("files.doc.conflict.message")));
      const reloadBtn = el("button", {
        type: "button", class: "files-doc-conflict-btn",
        "data-testid": `files-doc-conflict-reload-${ctx.winId}`,
      }, t("files.doc.conflict.reload"));
      reloadBtn.addEventListener("click", () => void load());
      const copyBtn = el("button", {
        type: "button", class: "files-doc-conflict-btn",
        "data-testid": `files-doc-conflict-copy-${ctx.winId}`,
      }, t("files.doc.conflict.copy"));
      copyBtn.addEventListener("click", () => void saveAsCopy(pendingBytes!));
      const overwriteBtn = el("button", {
        type: "button", class: "files-doc-conflict-btn is-strong",
        "data-testid": `files-doc-conflict-overwrite-${ctx.winId}`,
      }, t("files.doc.conflict.overwrite"));
      overwriteBtn.addEventListener("click", () => void overwrite(pendingBytes!));
      box.append(reloadBtn, copyBtn, overwriteBtn);
      panelHost.append(box);
      return;
    }
    // gone: the file was deleted while being edited — a copy upload is the
    // only data-preserving move; closing loses the buffer behind a confirm.
    const box = el("div", {
      class: "files-doc-conflict",
      role: "alert",
      "data-testid": `files-doc-gone-${ctx.winId}`,
    });
    box.append(el("p", { class: "files-doc-conflict-title" }, t("files.doc.gone.title")));
    box.append(el("p", { class: "files-doc-conflict-text" }, t("files.doc.gone.message")));
    const copyBtn = el("button", {
      type: "button", class: "files-doc-conflict-btn",
      "data-testid": `files-doc-gone-copy-${ctx.winId}`,
    }, t("files.doc.conflict.copy"));
    copyBtn.addEventListener("click", () => void saveAsCopy(pendingBytes!));
    const closeBtn = el("button", {
      type: "button", class: "files-doc-conflict-btn",
      "data-testid": `files-doc-gone-close-${ctx.winId}`,
    }, t("files.doc.close"));
    closeBtn.addEventListener("click", () => requestClose());
    box.append(copyBtn, closeBtn);
    panelHost.append(box);
  }

  async function saveAsCopy(bytes: Uint8Array): Promise<void> {
    const suggestion = copyName(ctx.name);
    const name = await promptDialog({
      titleKey: "files.doc.conflict.copy",
      message: t("files.doc.copy.message"),
      labelKey: "files.doc.copy.label",
      initialValue: suggestion,
    });
    if (name === null || name === "" || name === "/" || name.includes("/")) return;
    // Duplicate pre-check (naslo-kid8): the upload face would honestly
    // refuse TARGET_OCCUPIED, but the check belongs BEFORE the transfer
    // starts — the user picks a different name in the same dialog flow
    // instead of discovering the collision in the transfer panel.
    const parentWire = parentWirePath(ctx.wirePath);
    const candidate = parentWire === "" ? name : `${parentWire}/${name}`;
    try {
      await statFile({ rootId: ctx.rootId, path: candidate }, { signal: abort.signal });
      notify(t("files.doc.copy.exists").replace("{name}", name));
      return;
    } catch {
      // NOT_FOUND (or a transient refusal): fall through to the upload,
      // whose own NOREPLACE publish stays the final authority.
    }
    const dir = parentDisplayDir(ctx.displayPath);
    const file = new File([new Uint8Array(bytes)], name);
    enqueueUpload(file, ctx.rootId, dir);
    panel = "none";
    pendingBytes = null;
    renderPanel();
    notify(t("files.doc.copy.started").replace("{name}", name));
  }

  /** The explicit overwrite decision: re-observe the CURRENT version and
   * update against it (§6.2 覆盖已有文件必须重新检查目标版本 — the check
   * happens; the user just chose to base the write on the fresh version). */
  async function overwrite(bytes: Uint8Array): Promise<void> {
    saving = true;
    renderToolbar();
    try {
      const st = await statFile({ rootId: ctx.rootId, path: ctx.wirePath }, { signal: abort.signal });
      await postUpdate(bytes, st.objectToken, true);
    } catch (err: unknown) {
      statusIsError = true;
      statusText = `${fileErrorCode(err)} — ${fileErrorMessage(err)}`;
    } finally {
      saving = false;
      renderToolbar();
    }
  }

  /* --- toolbar / status ---------------------------------------------------- */
  function renderToolbar(): void {
    if (ctx.viewer === "office") {
      // Engine leg: saving is the DS's (callbacks land server-side); the
      // buffer-save machinery stays out of the toolbar entirely.
      dirtyBadge.hidden = true;
      modeBtn.hidden = true;
      saveBtn.hidden = true;
      status.textContent = statusText;
      status.setAttribute("data-kind", statusIsError ? "error" : "info");
      backBtn.disabled = saving;
      return;
    }
    dirtyBadge.hidden = !dirty || !ctx.editable;
    status.textContent = statusText;
    status.setAttribute("data-kind", statusIsError ? "error" : "info");
    const modeVisible = ctx.editable && (ctx.viewer === "markdown" || ctx.viewer === "csv");
    modeBtn.hidden = !modeVisible;
    if (modeVisible) {
      modeBtn.textContent = mode === "edit" ? t("files.doc.preview") : t("files.doc.edit");
      modeBtn.setAttribute("data-mode", mode);
    }
    saveBtn.hidden = !ctx.editable;
    saveBtn.disabled = !dirty || saving || viewer?.getContent === undefined;
    saveBtn.textContent = saving ? t("files.doc.saving") : t("files.doc.save");
    backBtn.disabled = saving;
  }

  /* --- close ------------------------------------------------------------------ */
  function requestClose(): boolean {
    if (saving) return true; // a save in flight: the surface stays until it settles
    if (ctx.viewer === "office") {
      // Engine leg: destroyEditor closes the DS session and DS lands the
      // save callback server-side afterwards (实测钉死) — closing is safe
      // without a buffer confirm.
      ctx.onClose();
      return true;
    }
    if (dirty && viewer?.getContent !== undefined) {
      void confirmDialog({
        tier: "normal",
        titleKey: "files.doc.close.dirty.title",
        message: t("files.doc.close.dirty.message"),
      }).then((ok) => {
        if (ok) ctx.onClose();
      });
      return true;
    }
    ctx.onClose();
    return true;
  }

  function destroy(): void {
    destroyed = true;
    loadSeq += 1;
    abort.abort();
    viewer?.destroy();
    viewer = null;
    root.remove();
  }

  return {
    el: root,
    destroy,
    handleClose: requestClose,
  };
}

/* --- helpers ---------------------------------------------------------------- */

function extOf(name: string): string {
  const idx = name.lastIndexOf(".");
  if (idx <= 0 || idx === name.length - 1) return "";
  return name.slice(idx + 1).toLowerCase();
}

function parentDisplayDir(displayPath: string): string {
  const idx = displayPath.lastIndexOf("/");
  return idx <= 0 ? "/" : displayPath.slice(0, idx);
}

/** Wire-path parent ("" when the path sits directly under the root). */
function parentWirePath(wirePath: string): string {
  const idx = wirePath.lastIndexOf("/");
  return idx <= 0 ? "" : wirePath.slice(0, idx);
}

function copyName(name: string): string {
  const idx = name.lastIndexOf(".");
  if (idx <= 0) return `${name} (${t("files.doc.copy.suffix")})`;
  return `${name.slice(0, idx)} (${t("files.doc.copy.suffix")})${name.slice(idx)}`;
}

function clockOf(rfc3339: string): string {
  const d = new Date(rfc3339);
  if (Number.isNaN(d.getTime())) return rfc3339;
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function refusalOf(err: unknown): Refusal {
  return { code: fileErrorCode(err), message: fileErrorMessage(err) };
}

/** The HTTP status behind an ApiError (the envelope keeps it; non-API
 * errors have none). Avoids importing the client internals here. */
function httpStatusOf(err: unknown): number {
  if (typeof err === "object" && err !== null && "status" in err) {
    const s = (err as { status?: unknown }).status;
    if (typeof s === "number") return s;
  }
  return 0;
}
