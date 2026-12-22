/*
 * Open-with registry (naslo-ajyh) — the single decision point for "打开
 * 这个文件". The Files UI never guesses a handler by extension inline:
 * every open action goes through planOpen, which returns ONE verdict from
 * the file type, size and the server capability report.
 *
 * Verdicts:
 *   quickPreview  — the existing in-window side pane (image / video quick
 *                   look; unchanged naslo-d9x.8 behavior; audio joins it
 *                   in naslo-btdnk with its own read-face byte source and
 *                   front-end budget).
 *   document      — the in-window document surface; `viewer` picks the
 *                   renderer, `editable` marks the text-family viewers
 *                   whose 保存 uses the conditional update face
 *                   (naslo-98xy). Renderers are LAZY: the document surface
 *                   module is dynamically imported by filesApp, and each
 *                   heavy library (CodeMirror, pdf.js, markdown-it,
 *                   Papa Parse, docx-preview, SheetJS) is dynamically
 *                   imported by its own viewer module — nothing here may
 *                   enter the Files first-screen chunk.
 *   officeMissing — an Office-format file with no Office engine configured
 *                   and no lightweight fallback renderer in this build:
 *                   friendly notice + download action (§Office 回退,不假装
 *                   能编辑).
 *   download      — no inline handling (unknown type / oversize): the
 *                   honest fallback is the existing download transfer.
 *
 * Office integration boundary (Phase B, naslo-wsgw7 — the ONLYOFFICE
 * Document Server adapter): planOpen gains the engine leg — when the
 * capability report answers office.available and the extension is in
 * the server's editable vocabulary, the entry routes to viewer "office"
 * (the document surface hosts it; viewers/officeViewer.ts is the
 * adapter owning the engine's session lifecycle — session request,
 * api.js load, DS events). planOpen is where "已配置的完整 Office 引擎
 * 优先于轻量只读预览" is enforced; Files pages never import an Office
 * SDK, so the adapter lives behind this registry, not in the Files
 * business layer. With no engine configured the verdicts stay as they
 * were: doc/ppt/pptx/xls/doc/rtf on officeMissing (honest fallback),
 * docx/xlsx on the lightweight read-only renderers below. The engine
 * leg carries NO size budget — the document surface has no in-memory
 * decode on this path, and the server enforces its own save budget at
 * session time (typed PAYLOAD_TOO_LARGE).
 */

import type { PreviewCapabilities } from "../../api/files.ts";

/** The document-surface renderer ids (one lazy viewer module each).
 * "office" is the ONLYOFFICE DS engine leg (naslo-wsgw7) — the adapter
 * in viewers/officeViewer.ts mounts the DS editor in the document
 * surface; saving is the DS's (callbacks), not the surface's buffer. */
export type DocumentViewerId = "text" | "markdown" | "csv" | "pdf" | "docx" | "xlsx" | "office";

export type OpenPlan =
  | { action: "quickPreview" }
  | { action: "document"; viewer: DocumentViewerId; editable: boolean }
  | { action: "officeMissing"; ext: string }
  | { action: "download" };

/* --- extension vocabulary (ENTRY hints; content authority stays
 * server-side exactly like preview.ts) ------------------------------- */

const IMAGE_EXTS = new Set(["png", "jpg", "jpeg", "gif", "webp", "bmp", "ico"]);
const VIDEO_EXTS = new Set(["mp4", "webm", "mkv", "mov", "avi"]);
/** Audio (naslo-btdnk): the browser-decodable common set (preview.ts
 * AUDIO_EXTS is the entry-affordance twin; the two files already keep
 * parallel IMAGE/VIDEO vocabularies for the same reason). */
const AUDIO_EXTS = new Set(["mp3", "m4a", "aac", "flac", "wav", "ogg", "oga", "opus", "weba"]);

/** Editable text family (the preview.ts TEXT_EXTS shape — the same server
 * text-sniffer vocabulary; anything here previews as text server-side). */
const TEXT_EXTS = new Set([
  "txt", "md", "markdown", "log", "json", "yaml", "yml", "toml",
  "ini", "conf", "cfg", "xml", "html", "htm", "js", "mjs", "cjs", "ts", "tsx",
  "jsx", "css", "sh", "bash", "zsh", "py", "rb", "go", "rs", "java", "c", "h",
  "cpp", "hpp", "sql", "env", "properties", "service", "desktop", "plist",
]);
/** Tabular text: preview renders a parsed table; edit stays textual. */
const CSV_EXTS = new Set(["csv", "tsv"]);
const MARKDOWN_EXTS = new Set(["md", "markdown"]);

const PDF_EXTS = new Set(["pdf"]);
const DOCX_EXTS = new Set(["docx"]);
const XLSX_EXTS = new Set(["xlsx", "xlsm", "ods"]);
/** Office formats with NO lightweight fallback renderer in this build. */
const OFFICE_NO_FALLBACK_EXTS = new Set(["doc", "ppt", "pptx", "xls", "rtf"]);

/* --- budgets. The edit budget must stay below the server's inline
 * update budget (internal/api MaxFilesUpdateContentBytes = 32 MiB) with
 * editor headroom; the renderer budgets bound in-memory decode cost. */
export const EDIT_MAX_BYTES = 8 << 20;
export const PDF_INLINE_MAX_BYTES = 100 << 20;
export const DOCX_INLINE_MAX_BYTES = 50 << 20;
export const XLSX_INLINE_MAX_BYTES = 50 << 20;
/** The audio pane's front-end budget (naslo-btdnk): the pane decodes the
 * WHOLE file into a blob (the browser <audio> decoder has no range
 * protocol over an object URL), so the budget bounds the heap exactly
 * like the PDF inline decode — over-budget audio stays a download. */
export const AUDIO_INLINE_MAX_BYTES = 100 << 20;
/** Client-owned refusal code for an over-budget audio pane leg. Never a
 * wire code: the budget lives in this client (the DOWNLOAD_TOO_LARGE
 * discipline) and renders verbatim as the client's own typed answer. */
export const AUDIO_TOO_LARGE_CODE = "AUDIO_TOO_LARGE";

export function extensionOf(name: string): string {
  const idx = name.lastIndexOf(".");
  if (idx <= 0 || idx === name.length - 1) return "";
  return name.slice(idx + 1).toLowerCase();
}

/** The open verdict for one entry. caps === null (capability report still
 * in flight) means no verdict yet for every family EXCEPT audio
 * (naslo-btdnk): the report carries no audio axis, so audio is decided by
 * extension + the front-end size budget alone (无能力不显示入口, the
 * ticket's letter for audio: the extension IS the capability). Everything
 * else keeps the affordance-less wait (the preview.ts discipline; text
 * needs caps.preview.text, media need their flags). */
export function planOpen(
  entry: { name: string; size: number },
  caps: PreviewCapabilities | null,
): OpenPlan {
  const ext = extensionOf(entry.name);
  if (ext === "") return { action: "download" };
  // Audio leg (naslo-btdnk): extension-driven, no capability flag — the
  // browser's <audio> decoder is the playback engine and the pane's bytes
  // ride the same authorized read face a download uses (the preview face
  // would refuse audio content with a typed UNSUPPORTED, so routing it
  // there would manufacture fake failure states). Over budget → download.
  if (AUDIO_EXTS.has(ext)) {
    if (entry.size > AUDIO_INLINE_MAX_BYTES) return { action: "download" };
    return { action: "quickPreview" };
  }
  if (caps === null) return { action: "download" };
  // Phase B engine leg (naslo-wsgw7): the connected Office engine
  // outranks every lightweight verdict for its own vocabulary (the
  // server's formats list is the authority — text/md/csv stay outside
  // it by the engine's own contract, so the lightweight EDITABLE
  // surfaces are not dethroned).
  if (caps.office.available && caps.office.formats.includes(ext)) {
    return { action: "document", viewer: "office", editable: true };
  }
  if (PDF_EXTS.has(ext)) {
    if (entry.size > PDF_INLINE_MAX_BYTES) return { action: "download" };
    return { action: "document", viewer: "pdf", editable: false };
  }
  if (DOCX_EXTS.has(ext)) {
    if (entry.size > DOCX_INLINE_MAX_BYTES) return { action: "download" };
    return { action: "document", viewer: "docx", editable: false };
  }
  if (XLSX_EXTS.has(ext)) {
    if (entry.size > XLSX_INLINE_MAX_BYTES) return { action: "download" };
    return { action: "document", viewer: "xlsx", editable: false };
  }
  if (OFFICE_NO_FALLBACK_EXTS.has(ext)) return { action: "officeMissing", ext };
  const textish = TEXT_EXTS.has(ext) || CSV_EXTS.has(ext);
  if (!textish) {
    if (IMAGE_EXTS.has(ext) && caps.preview.image) return { action: "quickPreview" };
    if (VIDEO_EXTS.has(ext) && caps.preview.video) return { action: "quickPreview" };
    return { action: "download" };
  }
  // The text family needs the server's text capability answer before the
  // entry renders an affordance; oversize stays download (inline editors
  // are bounded — the server budget is stricter anyway, 413 stays truth).
  if (!caps.preview.text) return { action: "download" };
  if (entry.size > EDIT_MAX_BYTES) return { action: "download" };
  if (MARKDOWN_EXTS.has(ext)) return { action: "document", viewer: "markdown", editable: true };
  if (CSV_EXTS.has(ext)) return { action: "document", viewer: "csv", editable: true };
  return { action: "document", viewer: "text", editable: true };
}
