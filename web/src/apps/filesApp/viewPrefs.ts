/*
 * Files view preference persistence (naslo-btdnk): the per-browser UI
 * choices that survive a reload — view mode (list/grid) and the hidden
 * files (dotfile) switch — over localStorage, following the established
 * user-preference precedent (naslo.theme / naslo.locale /
 * naslo.shortcuts.enabled; the transferStore naslo.transferRecords.v1 key
 * shape). Versioned keys: a future shape change gets a fresh suffix
 * instead of being half-understood.
 *
 * Persistence is a courtesy, never an authority (theme.ts posture): a
 * storage failure (jsdom, private mode, quota) degrades to the DEFAULT
 * value and the session keeps running. Reads are tolerant parsers — the
 * stored literal must be EXACTLY the canonical spelling; anything absent
 * or malformed falls back to the default, never guessed into a near miss.
 */

export const FILES_VIEW_MODE_STORAGE_KEY = "naslo.files.viewMode.v1";
export const FILES_SHOW_HIDDEN_STORAGE_KEY = "naslo.files.showHidden.v1";
/** Listing sort (naslo-nub6p): key + direction in one versioned key, stored
 * as a JSON object (two fields need more than a bare literal). */
export const FILES_SORT_STORAGE_KEY = "naslo.files.sort.v1";

export type FilesViewMode = "list" | "grid";
export type FileSortKey = "name" | "size" | "mtime";
export type FileSortOrder = "asc" | "desc";

export interface FileSortPrefs {
  key: FileSortKey;
  order: FileSortOrder;
}

/** Pure parse: only the exact canonical literals are honored. */
export function parseViewMode(raw: string | null): FilesViewMode {
  return raw === "grid" ? "grid" : "list";
}

export function parseShowHidden(raw: string | null): boolean {
  return raw === "true";
}

/** Field-wise tolerant parses (naslo-nub6p): only the exact canonical words
 * are honored; anything else degrades to that field's default — the same
 * posture as parseViewMode, applied per field of the stored object. */
export function parseSortKey(raw: unknown): FileSortKey {
  return raw === "size" || raw === "mtime" ? raw : "name";
}

export function parseSortOrder(raw: unknown): FileSortOrder {
  return raw === "desc" ? "desc" : "asc";
}

/** The stored literal must parse to a plain object; anything absent,
 * malformed or non-object answers the default as a WHOLE. Fields inside a
 * parsed object degrade field-wise (unknown word → that field's default). */
export function parseSortPrefs(raw: string | null): FileSortPrefs {
  if (raw === null) return { key: "name", order: "asc" };
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return { key: "name", order: "asc" };
  }
  if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) {
    return { key: "name", order: "asc" };
  }
  const obj = parsed as Record<string, unknown>;
  return { key: parseSortKey(obj["key"]), order: parseSortOrder(obj["order"]) };
}

function readKey(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null; // storage unavailable: the default is the honest answer
  }
}

export function loadViewMode(): FilesViewMode {
  return parseViewMode(readKey(FILES_VIEW_MODE_STORAGE_KEY));
}

export function saveViewMode(mode: FilesViewMode): void {
  try {
    localStorage.setItem(FILES_VIEW_MODE_STORAGE_KEY, mode);
  } catch {
    // persistence failure never blocks the switch itself.
  }
}

export function loadShowHidden(): boolean {
  return parseShowHidden(readKey(FILES_SHOW_HIDDEN_STORAGE_KEY));
}

export function saveShowHidden(show: boolean): void {
  try {
    localStorage.setItem(FILES_SHOW_HIDDEN_STORAGE_KEY, show ? "true" : "false");
  } catch {
    // persistence failure never blocks the switch itself.
  }
}

export function loadSortPrefs(): FileSortPrefs {
  return parseSortPrefs(readKey(FILES_SORT_STORAGE_KEY));
}

export function saveSortPrefs(prefs: FileSortPrefs): void {
  try {
    // Canonical shape only: exactly the two fields, exactly their words.
    localStorage.setItem(FILES_SORT_STORAGE_KEY, JSON.stringify({ key: prefs.key, order: prefs.order }));
  } catch {
    // persistence failure never blocks the switch itself.
  }
}
