/*
 * Content-search client (naslo-rvj) over internal/api/search.go (naslo-d9x.7)
 * — that Go file is the single source of truth; the wire-pin tests
 * (search.test.ts) go red by construction if either side drifts.
 *
 * Route (search.go Handler):
 *
 *   POST /api/v1/search/query → 200 + SearchResultView
 *
 * The other three routes of the face (PUT/DELETE policies, POST reindex)
 * are policy-management verbs projected in the Settings admin surface, not
 * the global-search consumption leg — this client carries ONLY the query
 * leg the desktop search menu consumes (naslo-rvj scope).
 *
 * Honesty boundaries pinned from search.go (mirrored here, never softened):
 *  - Authorization is SERVER-side, per candidate, for the SESSION principal
 *    (the wire never carries an identity; deniedCount counts what the
 *    current authorization refused and the client renders it, never hides
 *    or re-derives it).
 *  - The anchor fold (folderPath/anchored, naslo-rc2 ①) is the server's
 *    authoritative statement: anchored=false is an honest "no open target
 *    can be derived" — the client drops and counts, never guesses a path.
 *  - The index is an ASYNC DERIVED surface: results may be stale (lag =
 *    scan interval + scan duration) — no freshness claim anywhere.
 *  - `limited` reports that the candidate budget ran out (there may be
 *    further authorized hits beyond it) — surfaced, not swallowed.
 *
 * Snippets are the server's FTS snippet verbatim ('[', ']' highlight
 * markers, '…' ellipsis — internal/domain/content/index.go snippetFor);
 * they are product data rendered via textContent only, never HTML.
 */
import { request } from "./client.ts";

/** POST /api/v1/search/query (internal/api/search.go route literal). */
export const SEARCH_QUERY_PATH = "/api/v1/search/query";

/** POST /api/v1/search/query body (search.go searchQueryRequest,
 * field-for-field). folderUids narrows the scope to ENABLED policies —
 * an unknown/disabled uid answers typed SCHEMA_INVALID (the domain refuses
 * to shrink a query into a silent empty result); omitted = every enabled
 * folder. limit 0 = the server default (capped by MaxQueryResultsCap). */
export interface SearchQuery {
  query: string;
  folderUids?: string[];
  limit?: number;
}

/** One authorized hit (search.go SearchHitView, field-for-field). rel is
 * the hit's path relative to its folder's anchor; folderPath is the
 * SERVER-side fold of that anchor (the folder's view-root-relative path as
 * pinned at enable) — anchored=false means the fold was NOT available and
 * folderPath is unusable (the client drops the hit and counts it, never
 * fabricates a path). The open-target mapping to a Files window lives in
 * search/indexedFileSearch.ts (one boundary). */
export interface SearchHit {
  folderUid: string;
  rel: string;
  snippet: string;
  folderPath: string;
  anchored: boolean;
}

/** One query answer (search.go SearchResultView, field-for-field).
 * deniedCount is the honest count of candidates the current authorization
 * refused; candidatesExamined is the ranked-candidate budget actually read
 * (before authorization filtering); limited is the budget-exhausted flag. */
export interface SearchResultView {
  hits: SearchHit[];
  deniedCount: number;
  candidatesExamined: number;
  limited: boolean;
}

/** POST /api/v1/search/query — one authorization-filtered full-text query.
 * Pure read in the server's vocabulary (search.go: "纯读,无幂等键") — the
 * Idempotency-Key header client.ts stamps on unsafe methods is ignored by
 * this route. Typed refusals (SCHEMA_INVALID from the domain's query parse,
 * UNAUTHORIZED without a session) surface as ApiError verbatim — the caller
 * renders them, never retries blindly. */
export function searchContent(q: SearchQuery, opts: { signal?: AbortSignal } = {}): Promise<SearchResultView> {
  return request<SearchResultView>(SEARCH_QUERY_PATH, {
    method: "POST",
    // omitempty axes (search.go searchQueryRequest) stay absent when unset.
    jsonBody: {
      query: q.query,
      ...(q.folderUids !== undefined ? { folderUids: q.folderUids } : {}),
      ...(q.limit !== undefined ? { limit: q.limit } : {}),
    },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}
