/*
 * Files drag & drop core (naslo-w8r0v): the PURE half of the drag-drop
 * feature — everything that can be pinned by unit tests without a DOM
 * drag session. The DOM glue (event listeners, highlight classes) lives
 * in filesApp.ts and is deliberately thin: it reads the verdicts from
 * here and never re-derives them.
 *
 * Wire facts this file is written against (前置核查, ticket notes carry
 * file:line evidence):
 *  - tus creation carries Upload-Metadata {rootId, path, sha256}; `path`
 *    is the DESTINATION FILE path relative to the view root, slash
 *    form (internal/api/upload_tus.go tusMeta* constants + gateway
 *    CreateUpload; the domain normalizes it as DestRel).
 *  - A tus session may be CREATED for a nested path whose parent does
 *    not exist yet (the domain Create probes neither destination nor
 *    parents), but Commit refuses the publish with a typed
 *    SCHEMA_INVALID ("the destination parent directory is not
 *    reachable") when the parent directory is absent
 *    (internal/domain/files/upload_service.go rootDirProbe leg). Zero
 *    -byte sessions publish inline in the creation POST — same refusal.
 *    → mkdir FIRST, level by level, before each file's tus upload.
 *  - POST /api/v1/files/mkdir creates ONE directory level: the parent
 *    must exist (NOT_FOUND otherwise) and an occupied target refuses
 *    ALREADY_EXISTS (internal/domain/files/write_ops.go Mkdir). So the
 *    "already exists → skip" judgment is exactly
 *    fileErrorCode(err) === "ALREADY_EXISTS"; every other refusal is
 *    terminal for that file and surfaces verbatim.
 */

/* --------------------------------------------------------------------- */
/* Internal drag (entry moves)                                            */
/* --------------------------------------------------------------------- */

/** The custom MIME that marks an intra-app entry drag. An external OS
 * drag never carries it, and our internal drags never set "Files", so
 * the two flows are mutually exclusive by dataTransfer.types. */
export const NASLO_INTERNAL_DRAG_MIME = "application/x-naslo-files-drag";

/** One dragged entry: its WIRE path (root-relative) in the source
 * window's root, its verbatim name, and its kind. */
export interface InternalDragItem {
  path: string;
  name: string;
  isDir: boolean;
}

export interface InternalDragPayload {
  rootId: string;
  items: InternalDragItem[];
}

/** Wire shape of the payload carried on the drag's dataTransfer (JSON).
 * During dragover the DATA is unreadable (protected mode) — only the
 * type list is — so the live payload also rides the module state below;
 * this encoding is the honest copy the drop may re-read. */
export function encodeInternalDragPayload(payload: InternalDragPayload): string {
  return JSON.stringify(payload);
}

/** Inverse of encodeInternalDragPayload. Any malformed or foreign
 * payload decodes to null — the glue refuses the drag instead of
 * guessing fields. */
export function decodeInternalDragPayload(raw: string): InternalDragPayload | null {
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return null;
  }
  if (parsed === null || typeof parsed !== "object") return null;
  const p = parsed as { rootId?: unknown; items?: unknown };
  if (typeof p.rootId !== "string" || p.rootId === "" || !Array.isArray(p.items)) return null;
  const items: InternalDragItem[] = [];
  for (const it of p.items) {
    if (it === null || typeof it !== "object") return null;
    const item = it as { path?: unknown; name?: unknown; isDir?: unknown };
    if (typeof item.path !== "string" || item.path === "") return null;
    if (typeof item.name !== "string" || item.name === "") return null;
    if (typeof item.isDir !== "boolean") return null;
    items.push({ path: item.path, name: item.name, isDir: item.isDir });
  }
  if (items.length === 0) return null;
  return { rootId: p.rootId, items };
}

/* The live drag's payload. dataTransfer.getData() is blocked while the
 * drag is in flight (the protected-mode rule), but a desktop drag is
 * single-origin (one JS context), so the module-level hand-off is the
 * sanctioned channel between dragstart and drop. Cleared on dragend —
 * a finished drag must never answer a later dragover. */
let activeInternalDrag: InternalDragPayload | null = null;

export function setActiveInternalDrag(payload: InternalDragPayload | null): void {
  activeInternalDrag = payload;
}

export function activeInternalDragPayload(): InternalDragPayload | null {
  return activeInternalDrag;
}

/** True when the drag type list identifies OUR internal drag. */
export function hasInternalDragType(types: readonly string[]): boolean {
  return types.includes(NASLO_INTERNAL_DRAG_MIME);
}

/** True when the drag carries OS file references (the external-upload
 * flow's marker — browsers expose the synthetic "Files" type). */
export function hasExternalFilesType(types: readonly string[]): boolean {
  return types.includes("Files");
}

/** The one mutual-exclusion verdict for a dragover/drop: an internal
 * entry drag wins (external OS drags never carry our MIME), then OS
 * files, anything else is no target. */
export function dropFlowOf(types: readonly string[]): "internal" | "external" | null {
  if (hasInternalDragType(types)) return "internal";
  if (hasExternalFilesType(types)) return "external";
  return null;
}

/* --------------------------------------------------------------------- */
/* Move planning (cycle guard + same-root/cross-root split)               */
/* --------------------------------------------------------------------- */

/** Wire-path guard: is `target` `source` itself or anywhere inside its
 * subtree? Both are root-relative slash paths ("" = the root). Moving a
 * directory into its own subtree would loop the tree — refused BEFORE
 * any wire verb (front-end half of the double guard; the server refuses
 * the same move independently). */
export function isSelfOrDescendant(target: string, source: string): boolean {
  return target === source || target.startsWith(`${source}/`);
}

/** The directory containing a wire path ("" for root-level names). */
export function parentDirWire(wirePath: string): string {
  const idx = wirePath.lastIndexOf("/");
  return idx <= 0 ? "" : wirePath.slice(0, idx);
}

export type InternalMovePlan =
  | { action: "move"; items: Array<{ src: string; dst: string }> }
  | { action: "crossRoot"; rootId: string; dirWire: string; items: Array<{ src: string; dst: string }> }
  | { action: "refused"; code: "SAME_DIR" | "INTO_SUBTREE" }
  | { action: "none" };

/** Where the entries landed: a specific directory (dir row, breadcrumb
 * level, root-nav entry — always carrying its root), or the listing
 * background (the currently browsed directory's own surface). */
export type DropTargetRef =
  | { kind: "dir"; rootId: string; dirWire: string }
  | { kind: "background" };

/** THE drop verdict for an internal drag. Semantics (ticket naslo-w8r0v):
 *  - listing background = the current directory itself → "none": the
 *    drop is swallowed without a submission and without a refusal (the
 *    user simply let go over the folder they are in);
 *  - an explicit target that equals the entries' containing directory
 *    → refused SAME_DIR (typed, surfaced verbatim — fork behavior);
 *  - a target inside (or equal to) any dragged directory's subtree →
 *    refused INTO_SUBTREE (cycle guard, pure prefix comparison);
 *  - a different root → "crossRoot": the glue submits through the SAME
 *    existing move verbs the move dialog drives (single moveFileEntry /
 *    files.move batch → 202 Operation face, with dstRootId) — never a
 *    second pipeline, and never the DIALOG ITSELF: a drag can cross
 *    windows, and the dialog always moves its OWN window's selection,
 *    which would move the wrong entries;
 *  - otherwise → "move" with one {src,dst} pair per dragged entry
 *    (dst = target dir + "/" + verbatim name), riding the SAME move
 *    verbs the write bar uses.
 * Items are always children of the browsed directory (they were dragged
 * from this window's listing), so parentDirWire(item.path) is the same
 * directory for every item; the check stays per-item on purpose — it
 * reads the payload's own facts, never the caller's assumption (which is
 * also why this function takes no current-directory argument: two windows
 * on the same root must reach identical verdicts). */
export function planInternalDrop(
  payload: InternalDragPayload,
  target: DropTargetRef,
): InternalMovePlan {
  if (target.kind === "background") return { action: "none" };
  const items = payload.items.map((item) => ({
    src: item.path,
    dst: target.dirWire === "" ? item.name : `${target.dirWire}/${item.name}`,
  }));
  if (target.rootId !== payload.rootId) {
    return { action: "crossRoot", rootId: target.rootId, dirWire: target.dirWire, items };
  }
  for (const item of payload.items) {
    if (item.isDir && isSelfOrDescendant(target.dirWire, item.path)) {
      return { action: "refused", code: "INTO_SUBTREE" };
    }
  }
  if (payload.items.every((item) => parentDirWire(item.path) === target.dirWire)) {
    return { action: "refused", code: "SAME_DIR" };
  }
  return { action: "move", items };
}

/* --------------------------------------------------------------------- */
/* Upload rename-retry suffix selector                                    */
/* --------------------------------------------------------------------- */

/** Upper bound of the stat pre-check loop: a bounded, honest ceiling —
 * every candidate beyond it is not probed and the retry refuses with the
 * typed client answer instead of looping forever. */
export const RENAME_RETRY_MAX_CANDIDATES = 100;

/** Splits "name.ext" at the FIRST dot that is not a leading dot, so
 * multi-suffix names keep their whole extension ("a.tar.gz" → base "a",
 * ext "tar.gz") and dotfiles stay whole (".hidden" → base ".hidden",
 * ext ""). No dot → ext "". */
export function splitCandidateBase(name: string): { base: string; ext: string } {
  const idx = name.indexOf(".");
  if (idx <= 0) return { base: name, ext: "" };
  return { base: name.slice(0, idx), ext: name.slice(idx + 1) };
}

/** The n-th candidate for `name`: the fork's name(n).ext shape (no
 * space — the ticket pins the literal word form). n starts at 1. */
export function candidateName(name: string, n: number): string {
  const { base, ext } = splitCandidateBase(name);
  return ext === "" ? `${base}(${String(n)})` : `${base}(${String(n)}).${ext}`;
}

/** Candidates in probe order: name(1).ext, name(2).ext, … up to `max`. */
export function candidateNames(name: string, max: number = RENAME_RETRY_MAX_CANDIDATES): string[] {
  const out: string[] = [];
  for (let n = 1; n <= max; n += 1) out.push(candidateName(name, n));
  return out;
}

/* --------------------------------------------------------------------- */
/* Directory-tree collection (external drops)                             */
/* --------------------------------------------------------------------- */

/** The structural subset of FileSystemEntry / FileSystemDirectoryReader
 * the walker needs. Tests mock this shape directly; the browser's real
 * entries satisfy it structurally (webkitGetAsEntry's return value). */
export interface FsDirectoryReaderLike {
  readEntries: (
    success: (entries: FsEntryLike[]) => void,
    error?: (err: DOMException) => void,
  ) => void;
}

export interface FsEntryLike {
  readonly name: string;
  readonly isFile: boolean;
  readonly isDirectory: boolean;
  file?: (success: (file: File) => void, error?: (err: DOMException) => void) => void;
  createReader?: () => FsDirectoryReaderLike;
}

/** One collected upload candidate: the browser File and its path
 * relative to the drop root (slash form, e.g. "docs/sub/a.txt"). */
export interface DroppedFile {
  file: File;
  relPath: string;
}

export interface DropTreeResult {
  files: DroppedFile[];
  /** Every directory seen, relative form — empty directories INCLUDED
   * (an empty folder must still be mkdir'd to survive the drop). */
  dirs: string[];
  /** Entries that could not be read, one honest record each — never
   * silently swallowed. `path` is the relative path attempted. */
  errors: Array<{ path: string; message: string }>;
}

/** Recursion ceiling. The browser cannot hand out a cyclic tree, but a
 * pathological nesting depth must not walk the stack to its limit — a
 * bounded refusal is the honest answer. */
export const DROP_TREE_MAX_DEPTH = 64;

/** readEntries may return a TRUNCATED batch (Chrome caps ~100 entries
 * per call); the contract is "call again until it returns an empty
 * array". One wrapper, the loop pinned here. A readEntries error
 * rejects — the caller records it per-directory (逐条诚实报错). */
export function readAllDirectoryEntries(reader: FsDirectoryReaderLike): Promise<FsEntryLike[]> {
  return new Promise((resolve, reject) => {
    const all: FsEntryLike[] = [];
    const readNextBatch = (): void => {
      reader.readEntries((batch) => {
        if (batch.length === 0) {
          resolve(all);
          return;
        }
        all.push(...batch);
        readNextBatch();
      }, (err) => {
        reject(err);
      });
    };
    readNextBatch();
  });
}

/** The honest message of an unknown rejection shape: DOMException carries
 * `.message` in every engine even where it is not an `Error` subclass
 * (jsdom). Preference order: Error.message → any `.message` string →
 * String(err). Never invented. */
function errorMessageOf(err: unknown): string {
  if (err instanceof Error) return err.message;
  if (typeof err === "object" && err !== null) {
    const message = (err as { message?: unknown }).message;
    if (typeof message === "string" && message !== "") return message;
  }
  return String(err);
}

/** Promisified entry.file(). */
function entryFile(entry: FsEntryLike): Promise<File> {
  return new Promise((resolve, reject) => {
    if (typeof entry.file !== "function") {
      reject(new Error(`entry ${entry.name} exposes no file accessor`));
      return;
    }
    entry.file(resolve, (err) => {
      reject(err instanceof Error ? err : new Error(errorMessageOf(err)));
    });
  });
}

/** Walks one dropped entry tree into flat upload candidates, preserving
 * the relative structure. Errors are COLLECTED per entry (a file that
 * refuses to open, a directory whose listing fails): the drop continues
 * with what it could read and every failure is reported honestly —
 * nothing is silently skipped, nothing is invented. */
export async function walkDropTree(
  entry: FsEntryLike,
  relPath: string,
  out: DropTreeResult,
  depth: number = 1,
): Promise<void> {
  if (depth > DROP_TREE_MAX_DEPTH) {
    out.errors.push({ path: relPath, message: `nesting exceeds ${String(DROP_TREE_MAX_DEPTH)} levels` });
    return;
  }
  if (entry.isFile) {
    try {
      const file = await entryFile(entry);
      out.files.push({ file, relPath });
    } catch (err: unknown) {
      out.errors.push({ path: relPath, message: errorMessageOf(err) });
    }
    return;
  }
  if (entry.isDirectory) {
    out.dirs.push(relPath);
    if (typeof entry.createReader !== "function") {
      out.errors.push({ path: relPath, message: "directory exposes no reader" });
      return;
    }
    let children: FsEntryLike[];
    try {
      children = await readAllDirectoryEntries(entry.createReader());
    } catch (err: unknown) {
      out.errors.push({ path: relPath, message: errorMessageOf(err) });
      return;
    }
    for (const child of children) {
      await walkDropTree(child, relPath === "" ? child.name : `${relPath}/${child.name}`, out, depth + 1);
    }
    return;
  }
  // Neither file nor directory (synchronizable entries etc.): honest
  // per-entry refusal, never a guessed upload.
  out.errors.push({ path: relPath, message: "unsupported dropped entry kind" });
}

/** Empty result factory (one shape for the glue). */
export function emptyDropTree(): DropTreeResult {
  return { files: [], dirs: [], errors: [] };
}

/** The synchronous harvest of a drop event: webkitGetAsEntry() is only
 * valid DURING the event (the entries die with it), so this runs first
 * in the drop handler and hands the async walker its snapshots. Returns
 * null when the entries API is unavailable (no DataTransferItemList, no
 * webkitGetAsEntry, or not a single file-backed item) — the caller's
 * signal to fall back to the flat dataTransfer.files list. The DOM type
 * is structural here on purpose: this module stays the one home of the
 * drag-drop wire shapes, and the glue passes the event through. */
export function harvestDropEntries(items: DataTransferItemList | null | undefined): FsEntryLike[] | null {
  if (items === undefined || items === null || items.length === 0) return null;
  const out: FsEntryLike[] = [];
  let sawEntryAPI = false;
  for (let i = 0; i < items.length; i += 1) {
    const item = items[i];
    if (item === undefined || item.kind !== "file") continue;
    const entry = typeof item.webkitGetAsEntry === "function" ? item.webkitGetAsEntry() : null;
    if (entry !== null) {
      sawEntryAPI = true;
      out.push(entry as unknown as FsEntryLike);
    }
  }
  return sawEntryAPI ? out : null;
}

/** The mkdir plan for a drop: every ancestor directory (target-relative)
 * that must exist before any file uploads, plus each collected directory
 * itself (empty dirs included). Ordered parents-before-children
 * (segment count, then lexicographic — a parent always has strictly
 * fewer segments than its descendant), deduplicated. The target
 * directory itself is never in the plan: it exists (the user is looking
 * at it). Root-level names contribute nothing ("" is not mkdir'd). */
export function collectMkdirDirs(targetDirWire: string, fileRelPaths: readonly string[], dirRelPaths: readonly string[]): string[] {
  const set = new Set<string>();
  const addAncestors = (relPath: string): void => {
    const segs = relPath.split("/").filter((s) => s !== "");
    // Every proper prefix of the file path is a directory to ensure.
    for (let i = 1; i < segs.length; i += 1) {
      set.add(segs.slice(0, i).join("/"));
    }
  };
  for (const rel of fileRelPaths) addAncestors(rel);
  for (const rel of dirRelPaths) {
    // The directory itself AND its ancestors both need mkdir legs.
    if (rel !== "") set.add(rel);
    addAncestors(rel);
  }
  // Target-relative → target-rooted wire paths (targetDirWire "" = root).
  const rooted = Array.from(set).map((rel) =>
    targetDirWire === "" ? rel : `${targetDirWire}/${rel}`,
  );
  rooted.sort((a, b) => {
    const depthA = a.split("/").length;
    const depthB = b.split("/").length;
    if (depthA !== depthB) return depthA - depthB;
    return a < b ? -1 : a > b ? 1 : 0;
  });
  return rooted;
}

/* --------------------------------------------------------------------- */
/* Folder-picker collection (webkitdirectory, naslo-398yo)                */
/* --------------------------------------------------------------------- */

/** Normalizes one `File.webkitRelativePath` into the wire-vocabulary
 * relative path (slash form, no "." segments, no trailing slash), or null
 * when the value cannot be a path INSIDE the picked folder. The browser
 * never hands out absolute or escaping paths, but the value is client
 * input all the same — an unusable one is refused honestly instead of
 * being silently rewritten into a destination. */
export function normalizeFolderRelPath(raw: string): string | null {
  const slashed = raw.replace(/\\/g, "/");
  if (slashed.startsWith("/")) return null; // absolute
  const segs: string[] = [];
  for (const seg of slashed.split("/")) {
    if (seg === "" || seg === ".") continue;
    if (seg === "..") return null; // escapes the picked folder
    segs.push(seg);
  }
  if (segs.length === 0) return null;
  if (/^[A-Za-z]:$/.test(segs[0] ?? "")) return null; // Windows drive root
  return segs.join("/");
}

/** Collects a `<input webkitdirectory>` selection into the SAME shape the
 * drop walker produces, so the upload glue (mkdir-first plan + per-file
 * tus queue) is shared verbatim — one directory-creation timing facility,
 * not a second one. The flat FileList carries no empty directories (the
 * picker cannot observe them); every ancestor of every file enters `dirs`
 * so a nested pick recreates its tree. Unusable relative paths make the
 * per-entry honest error list, exactly like a failed drop read. */
export function folderUploadTree(files: readonly File[]): DropTreeResult {
  const out = emptyDropTree();
  const dirs = new Set<string>();
  for (const file of files) {
    const raw = typeof file.webkitRelativePath === "string" ? file.webkitRelativePath : "";
    let relPath: string;
    if (raw === "") {
      // Engines without webkitRelativePath fall back to the bare name —
      // the flat upload vocabulary (structure is not invented).
      if (file.name === "") {
        out.errors.push({ path: raw, message: "unusable relative path" });
        continue;
      }
      relPath = file.name;
    } else {
      const normalized = normalizeFolderRelPath(raw);
      if (normalized === null) {
        out.errors.push({ path: raw, message: "unusable relative path" });
        continue;
      }
      relPath = normalized;
    }
    out.files.push({ file, relPath });
    const segs = relPath.split("/");
    for (let i = 1; i < segs.length; i += 1) dirs.add(segs.slice(0, i).join("/"));
  }
  out.dirs = Array.from(dirs);
  return out;
}

/* --------------------------------------------------------------------- */
/* Clipboard file harvest (paste upload, naslo-398yo)                     */
/* --------------------------------------------------------------------- */

/** The structural subset of DataTransfer/ClipboardData the harvest reads;
 * tests pass plain objects (jsdom has no ClipboardEvent). */
export interface ClipboardItemLike {
  readonly kind?: string;
  getAsFile?: () => File | null;
}

export interface ClipboardDataLike {
  readonly files?: ArrayLike<File> | null;
  readonly items?: ArrayLike<ClipboardItemLike> | null;
}

/** Every FILE the clipboard carries, in clipboard order: `files` first
 * (the flat list every engine provides), then file-backed `items`
 * entries — deduplicated by identity because the same file appears in
 * both views. `items` with kind "string" (text/HTML) are not uploads and
 * never enter. Empty result = this paste is not a file paste; the caller
 * leaves the event alone. */
export function clipboardFilesOf(data: ClipboardDataLike | null | undefined): File[] {
  if (data === null || data === undefined) return [];
  const out: File[] = [];
  const seen = new Set<File>();
  const push = (file: File | null | undefined): void => {
    if (file === null || file === undefined || seen.has(file)) return;
    seen.add(file);
    out.push(file);
  };
  const files = data.files;
  if (files !== null && files !== undefined) {
    for (let i = 0; i < files.length; i += 1) push(files[i]);
  }
  const items = data.items;
  if (items !== null && items !== undefined) {
    for (let i = 0; i < items.length; i += 1) {
      const item = items[i];
      if (item === undefined || item.kind !== "file") continue;
      if (typeof item.getAsFile !== "function") continue;
      push(item.getAsFile());
    }
  }
  return out;
}
