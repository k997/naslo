/*
 * Indexed-file leg of the global search (naslo-rvj, architecture.md
 * §11.1「…和有权限的索引文件」): runs one content query against
 * /api/v1/search/query (api/search.ts) and maps the authorized hits onto
 * OPEN TARGETS the desktop menu can hand to the Files app — discovery and
 * opening only, never an action.
 *
 * The mapping (the single boundary between the two path vocabularies):
 *  - a hit is {folderUid, rel} plus the SERVER-side anchor fold (naslo-rc2
 *    ①): folderPath is the folder's view-root-relative path as pinned at
 *    enable, anchored=false means the fold was NOT available;
 *  - the Files app opens DIRECTORIES via "rootId:path"; the open target of
 *    a hit is therefore its CONTAINING directory:
 *      resourceKey = "data:" + folderPath + "/" + dirname(rel)
 *    (the path vocabulary is the same view-root-relative canonical form;
 *     root id pinned in sharedFolderSearch.ts).
 *
 * Open-target resolution order (honest at each rung):
 *  1. anchored=true → the server's folderPath is authoritative (the index
 *     and the folder list can no longer disagree about the open target);
 *  2. anchored=false → the caller's folder index is the FALLBACK (the
 *     pre-rc2 shape — a hit whose folder is still listed there opens);
 *  3. neither → the hit CANNOT be given an open target — it is dropped and
 *     COUNTED (unmappedCount), never silently merged and never fabricated
 *     a path. The count makes the gap visible instead of pretending the
 *     result set is complete.
 *
 * Honesty boundaries:
 *  - Authorization is server-side per candidate; this leg adds NO second
 *    permission filter. deniedCount/candidatesExamined/limited pass through
 *    for the menu to surface.
 *  - Snippets are the server's FTS output verbatim ('[',']','…' — product
 *    data); rendering stays textContent-only upstream (desktop menu).
 */
import { searchContent } from "../api/search.ts";

/** The menu-side cap handed to the server (the local legs cap at
 * globalSearch.MAX_RESULTS; the indexed leg caps its own page). */
export const INDEXED_QUERY_LIMIT = 8;

/** One openable indexed hit in the menu's unified result shape. */
export interface IndexedFileResult {
  /** Menu identity/testid key: `indexed:{folderUid}:{rel}` (unique per hit:
   * folderUid+rel is the index row's own address). */
  readonly id: string;
  /** basename(rel) — product data, verbatim. */
  readonly label: string;
  /** The server snippet verbatim ('[',']','…' markers included). */
  readonly snippet: string;
  readonly folderUid: string;
  readonly rel: string;
  readonly appId: "files";
  /** The containing directory, rooted: "data:<folderPath>[/<dir>]". */
  readonly resourceKey: string;
}

/** One leg outcome: the mapped results PLUS the honest counts. */
export interface IndexedFileSearchOutcome {
  readonly query: string;
  readonly results: IndexedFileResult[];
  /** Candidates the current server-side authorization refused (verbatim). */
  readonly deniedCount: number;
  /** Ranked-candidate budget actually read (verbatim). */
  readonly candidatesExamined: number;
  /** Budget exhausted — further authorized hits may exist (verbatim). */
  readonly limited: boolean;
  /** Hits dropped client-side: the folder index had no path for them. */
  readonly unmappedCount: number;
}

/** Minimal folder view the mapping needs (SharingFolder row suffices):
 * `path` is the fallback when the server's anchor fold is absent;
 * `spaceUid` is the Files open-target root (naslo-oivm.2 — the folder's
 * OWN Storage space, always needed to root the key). */
export interface FolderPathEntry {
  readonly uid: string;
  readonly path: string;
  readonly spaceUid: string;
}

/** dirname of a "/"-separated rel ("" = the folder root itself). */
export function indexedHitDir(rel: string): string {
  const idx = rel.lastIndexOf("/");
  return idx === -1 ? "" : rel.slice(0, idx);
}

/** hit → Files open target: the CONTAINING directory of
 * folderPath + rel, rooted at the folder's OWN Storage space
 * (naslo-oivm.2 root vocabulary: spc-*). */
export function indexedHitResourceKey(rootId: string, folderPath: string, rel: string): string {
  const dir = indexedHitDir(rel);
  const joined = dir === "" ? folderPath : `${folderPath}/${dir}`;
  return `${rootId}:${joined}`;
}

/** basename of a "/"-separated rel (the whole rel when it has no "/"). */
export function indexedHitLabel(rel: string): string {
  const idx = rel.lastIndexOf("/");
  return idx === -1 ? rel : rel.slice(idx + 1);
}

/** Runs one indexed-file query and maps the authorized hits onto open
 * targets. An empty (or whitespace-only) query resolves to an empty outcome
 * WITHOUT a network call — the menu stays closed upstream. */
export async function searchIndexedFiles(
  query: string,
  opts: { folders: ReadonlyMap<string, FolderPathEntry>; signal?: AbortSignal; limit?: number },
): Promise<IndexedFileSearchOutcome> {
  const trimmed = query.trim();
  const empty: IndexedFileSearchOutcome = {
    query: trimmed,
    results: [],
    deniedCount: 0,
    candidatesExamined: 0,
    limited: false,
    unmappedCount: 0,
  };
  if (trimmed === "") return empty;

  const res = await searchContent(
    { query: trimmed, limit: opts.limit ?? INDEXED_QUERY_LIMIT },
    opts.signal !== undefined ? { signal: opts.signal } : {},
  );

  const results: IndexedFileResult[] = [];
  let unmappedCount = 0;
  for (const hit of res.hits) {
    // The open target is rooted at the hit's OWN Storage space
    // (naslo-oivm.2): the folder row is needed for spaceUid on EVERY hit —
    // a folder missing from the index has no open target (counted, not
    // faked). Server anchor first (naslo-rc2 ①) for the path; the folder
    // index is the fallback for an unanchored hit. FolderPath is NEVER
    // merged when anchored=false (an empty string is not a path, it is the
    // absence of the fold).
    const folder = opts.folders.get(hit.folderUid);
    if (folder === undefined) {
      unmappedCount += 1; // no open target can be built — counted, not faked
      continue;
    }
    const folderPath = hit.anchored ? hit.folderPath : folder.path;
    results.push({
      id: `indexed:${hit.folderUid}:${hit.rel}`,
      label: indexedHitLabel(hit.rel),
      snippet: hit.snippet,
      folderUid: hit.folderUid,
      rel: hit.rel,
      appId: "files",
      resourceKey: indexedHitResourceKey(folder.spaceUid, folderPath, hit.rel),
    });
  }
  return {
    query: trimmed,
    results,
    deniedCount: res.deniedCount,
    candidatesExamined: res.candidatesExamined,
    limited: res.limited,
    unmappedCount,
  };
}
