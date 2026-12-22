/*
 * In-directory instant filter (naslo-btdnk): a pure front-end narrowing of
 * the CURRENTLY LOADED listing — the same entries the virtual list and the
 * grid already render, never a second fetch. Matching is a case-insensitive
 * substring over the entry NAME only (the fork's ListingFilter behavior:
 * names, not content); an empty/whitespace query matches everything.
 *
 * Hidden (dot-prefixed) names are a second, independent axis so the
 * hidden-files switch (same ticket) rides the same pipeline: `showHidden`
 * false drops dotfiles before the query runs, so one filtered view serves
 * both switches and the selection semantics stay anchored to the visible
 * set.
 *
 * Honesty boundaries: the filter narrows what the listing HOLDS — entries
 * on unloaded server pages are invisible to it (the count line and the
 * no-match state say so); the pagination machinery keeps its own loaded-set
 * accounting and is never driven by the filtered count.
 */

export interface FilterableEntry {
  name: string;
}

/** Case-insensitive substring match on the raw name. The query is
 * trimmed once; an empty (or whitespace-only) query matches everything. */
export function nameMatchesQuery(name: string, query: string): boolean {
  const q = query.trim().toLowerCase();
  if (q === "") return true;
  return name.toLowerCase().includes(q);
}

/** Dotfile test: a leading dot on the LAST path segment. Listing entries
 * carry bare names (no directory prefix), so the simple leading-dot rule
 * is the whole protocol-independent surface (qna 02 B10 stays untouched —
 * the wire's `hidden` semantics are not consulted here). */
export function isHiddenName(name: string): boolean {
  return name.startsWith(".");
}

/** The visible subset of one loaded listing: hidden-axis first, then the
 * query. Order is preserved — the filter never re-sorts the listing (the
 * server's order is the listing's order). */
export function filterVisible<T extends FilterableEntry>(
  entries: readonly T[],
  query: string,
  showHidden: boolean,
): T[] {
  return entries.filter((entry) => {
    if (!showHidden && isHiddenName(entry.name)) return false;
    return nameMatchesQuery(entry.name, query);
  });
}
