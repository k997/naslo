/*
 * Browser view (§5.10 Movies / Series / Season / Episode / Music 浏览):
 * one paged item grid over GET /api/media/items with the jellyfin-web
 * core browsing affordances — sort + playback-state filters (功能查漏,
 * naslo-6xx.6.1): a SortMenu (SortName/DateCreated/DatePlayed/
 * ProductionYear/CommunityRating/Runtime) and a filter row (IsPlayed/
 * IsUnplayed/IsFavorite/IsResumable).
 *
 * VOCABULARY (pinned, not invented): the values match the upstream API
 * enums in reference/openapi/jellyfin-openapi-12.1.0.json — ItemSortBy /
 * ItemFilter / SortOrder. The integration validates comma-separated values
 * before mapping them to the upstream query; filters use one comma-joined
 * string. A wrong term gets a typed 422 before contacting Jellyfin.
 *
 * Two entry shapes:
 *  - library: {parentId=libraryUid, recursive=true, types=mapped from
 *    collectionType} — the §5.6 browse table (includeItemTypes upstream
 *    vocabulary Movie/Series/MusicAlbum mapped per library type);
 *  - folder:  {parentId=item id} — generic children navigation (a Series
 *    lists its Seasons, a Season its Episodes; the server decides the
 *    children, the client never guesses types for a folder it did not
 *    open as a library).
 *
 * Pagination: limit=100 pages accumulated client-side; the server's
 * `total` is the upstream count (media.go MediaItemsPage) and drives the
 * "load more" affordance — when items.length < total there is more. A
 * sort/filter change restarts the listing (new query = new listing
 * session).
 */
import { t, languageStore } from "../../i18n.ts";
import { el } from "../../ui/dom.ts";
import { functionalIcon } from "../../ui/icons/index.ts";
import { fetchMediaItems, type MediaItem } from "../../api/media.ts";
import { showMediaFailureOrRefusalLayered, openAdminSurface } from "./errorStates.ts";
import { skeleton, updateSkeletonLabel } from "../../ui/skeleton.ts";
import { createItemGrid } from "./itemGrid.ts";
import type { MediaView, MediaViewContext } from "./mediaApp.ts";

export interface BrowserViewHandle {
  teardown: () => void;
}

const PAGE_SIZE = 100;

/** collectionType → includeItemTypes (§5.6 upstream vocabulary, mapped by
 * the integration verbatim). Unknown types browse unfiltered. */
export function typesForCollectionType(collectionType: string): string | undefined {
  switch (collectionType) {
    case "movies":
      return "Movie";
    case "tvshows":
      return "Series";
    case "music":
      return "MusicAlbum";
    default:
      return undefined;
  }
}

/** One SortMenu option: catalog label + upstream ItemSortBy value. The
 * default ("", server ordering) is offered first — the client does not
 * impose a vocabulary term it was not asked to. */
export const SORT_OPTIONS: ReadonlyArray<{ key: Parameters<typeof t>[0]; value: string }> = [
  { key: "media.sort.default", value: "" },
  { key: "media.sort.name", value: "SortName" },
  { key: "media.sort.dateAdded", value: "DateCreated" },
  { key: "media.sort.datePlayed", value: "DatePlayed" },
  { key: "media.sort.year", value: "ProductionYear" },
  { key: "media.sort.rating", value: "CommunityRating" },
  { key: "media.sort.runtime", value: "Runtime" },
];

export const SORT_ORDERS: ReadonlyArray<{ key: Parameters<typeof t>[0]; value: string }> = [
  { key: "media.sort.ascending", value: "Ascending" },
  { key: "media.sort.descending", value: "Descending" },
];

/** The playback-state filters the wire carries (upstream ItemFilter
 * enum through browse.go's comma-joined string). */
export const FILTER_OPTIONS: ReadonlyArray<{ key: Parameters<typeof t>[0]; value: string }> = [
  { key: "media.filter.unplayed", value: "IsUnplayed" },
  { key: "media.filter.played", value: "IsPlayed" },
  { key: "media.filter.favorite", value: "IsFavorite" },
  { key: "media.filter.resumable", value: "IsResumable" },
];

/** `restoreScrollTop` (naslo-6xx.39): the offset the shell captured when
 * this browse view was left, re-applied once the remount's refetched page
 * is on screen (the shell's back() re-pulls the listing; before it lands
 * the content is too short and the UA would clamp the write to 0). */
export function renderBrowserView(
  ctx: MediaViewContext,
  view: MediaView,
  restoreScrollTop?: number,
): BrowserViewHandle {
  const { winId, content, navigate } = ctx;
  if (view.kind !== "library" && view.kind !== "folder") {
    // Programming error: the shell only routes these two kinds here.
    throw new RangeError(`browserView: unroutable view kind "${view.kind}"`);
  }
  const parentId = view.kind === "folder" ? view.parentId : view.libraryUid;
  const title = view.name;
  const types = view.kind === "library" ? typesForCollectionType(view.collectionType) : undefined;
  const isLibrary = view.kind === "library";

  const headRow = el("div", { class: "media-browse-head" });
  headRow.append(el("h1", {
    class: "media-view-head",
    "data-testid": `media-browse-title-${winId}`,
  }, title)); // product data, verbatim

  /* --- sort + filter controls (jellyfin-web SortMenu/FilterMenu parity) --- */
  const controls = el("div", {
    class: "media-browse-controls",
    "data-testid": `media-browse-controls-${winId}`,
  });

  const sortSelect = el("select", {
    class: "media-select",
    "data-testid": `media-browse-sort-${winId}`,
    "aria-label": t("media.sort.label"),
  }) as HTMLSelectElement;
  for (const opt of SORT_OPTIONS) {
    const o = el("option", { value: opt.value, "data-i18n": opt.key }, t(opt.key));
    sortSelect.append(o);
  }
  sortSelect.value = "";

  const orderSelect = el("select", {
    class: "media-select",
    "data-testid": `media-browse-order-${winId}`,
    "aria-label": t("media.sort.order"),
  }) as HTMLSelectElement;
  for (const opt of SORT_ORDERS) {
    const o = el("option", { value: opt.value, "data-i18n": opt.key }, t(opt.key));
    orderSelect.append(o);
  }
  orderSelect.value = "Ascending";

  const filtersBox = el("div", {
    class: "media-browse-filters",
    "data-testid": `media-browse-filters-${winId}`,
  });
  const filterChecks = new Map<string, HTMLInputElement>();
  for (const opt of FILTER_OPTIONS) {
    const cb = el("input", {
      type: "checkbox",
      class: "media-filter-check",
      "data-testid": `media-browse-filter-${winId}-${opt.value}`,
      value: opt.value,
    }) as HTMLInputElement;
    const label = el("label", { class: "media-filter-label" }, t(opt.key));
    label.prepend(cb);
    filtersBox.append(label);
    filterChecks.set(opt.value, cb);
  }

  controls.append(sortSelect, orderSelect, filtersBox);
  headRow.append(controls);
  content.append(headRow);

  const loading = skeleton(`media-browse-loading-${winId}`, { labelKey: "media.list.loading" });
  loading.hidden = true;
  // naslo-9o28c: the empty listing wears the .media-empty skin (the home
  // face's art + copy) with this view's own line — not a bare status
  // paragraph. The testid/hidden contract is unchanged (the carrier is
  // the empty-state root now).
  const empty = el("div", {
    class: "media-empty",
    "data-testid": `media-browse-empty-${winId}`,
    hidden: "true",
  });
  const emptyTitle = el("p", {
    class: "media-empty-title",
    "data-i18n": "media.browse.empty",
  }, t("media.browse.empty"));
  empty.append(
    el("span", { class: "media-empty-art", "aria-hidden": "true" }, functionalIcon("folder-open", { size: 40 })),
    emptyTitle,
  );
  // The failure slot keeps the testid/hidden contract; its face is either
  // the layered naslo-refusal box (plain refusals) or the nine-state
  // media-error paragraph (errorStates.ts) — media.css dresses both.
  const errorSlot = el("div", {
    class: "media-error-slot",
    hidden: "true",
  });
  const totalEl = el("p", {
    class: "media-total",
    "data-testid": `media-browse-total-${winId}`,
    hidden: "true",
  });

  const grid = createItemGrid(winId, "media-browse-grid", (item: MediaItem) => {
    if (item.isFolder) {
      navigate({ kind: "folder", parentId: item.id, name: item.name });
    } else {
      navigate({ kind: "item", itemId: item.id });
    }
  });

  const moreBtn = el("button", {
    type: "button",
    class: "media-more",
    "data-testid": `media-browse-more-${winId}`,
    "data-i18n": "media.list.loadMore",
    hidden: "true",
  }, t("media.list.loadMore"));

  content.append(loading, errorSlot, empty, totalEl, grid.root, moreBtn);

  let items: MediaItem[] = [];
  let total = 0;
  let loadedAll = false;
  let seq = 0;
  let abort: AbortController | null = null;
  let loadingPage = false;
  let scrollRestored = false;

  /** The active filters as the wire's comma-joined string (browse.go
   * "IsPlayed,IsUnPlayed,IsFavorite" shape), in enum declaration order
   * so the query is deterministic. */
  function activeFilters(): string {
    const picked: string[] = [];
    for (const opt of FILTER_OPTIONS) {
      if (filterChecks.get(opt.value)?.checked === true) picked.push(opt.value);
    }
    return picked.join(",");
  }

  function renderState(): void {
    grid.setItems(items);
    const showEmpty = !loadingPage && items.length === 0;
    empty.hidden = !showEmpty;
    grid.root.hidden = items.length === 0;
    totalEl.hidden = items.length === 0;
    totalEl.textContent = `${String(items.length)} / ${String(total)}`;
    moreBtn.hidden = loadedAll || items.length === 0;
    // naslo-6xx.39: apply the shell's captured offset once, after the
    // refetched listing is on screen (an empty/short listing leaves the
    // clamp to the UA). Later relists are new sessions — no re-apply.
    if (!scrollRestored && restoreScrollTop !== undefined && restoreScrollTop > 0 && items.length > 0) {
      scrollRestored = true;
      content.scrollTop = restoreScrollTop;
    }
  }

  async function loadMore(): Promise<void> {
    if (loadingPage || loadedAll) return;
    const mySeq = ++seq;
    abort?.abort();
    const ac = new AbortController();
    abort = ac;
    loadingPage = true;
    loading.hidden = items.length > 0 ? true : false;
    const sortBy = sortSelect.value;
    const sortOrder = sortSelect.value === "" ? undefined : orderSelect.value;
    const filters = activeFilters();
    try {
      const page = await fetchMediaItems(
        {
          parentId,
          ...(isLibrary ? { recursive: true, ...(types !== undefined ? { types } : {}) } : {}),
          ...(sortBy !== "" ? { sortBy, ...(sortOrder !== undefined ? { sortOrder } : {}) } : {}),
          ...(filters !== "" ? { filters } : {}),
          startIndex: items.length,
          limit: PAGE_SIZE,
        },
        { signal: ac.signal },
      );
      if (mySeq !== seq) return;
      items = items.concat(page.items);
      total = page.total;
      loadedAll = items.length >= total;
      errorSlot.hidden = true;
    } catch (err: unknown) {
      if (mySeq !== seq) return;
      // Nine-state word present → actionable reason + recovery entry in
      // place (naslo-6xx.10); a plain refusal gets the layered errorBox
      // face with its own retry (naslo-lcmj). The retry entry relists
      // from the head (a fresh listing session, never a stale
      // continuation). Read-path failures render IN PLACE only and never
      // duplicate the refusal in a toast.
      showMediaFailureOrRefusalLayered(err, errorSlot, `media-browse-error-${winId}`, `browse-${winId}`, {
        retry: () => relist(),
        openLibraries: () => navigate({ kind: "admin" }),
        openSettings: openAdminSurface,
      });
      errorSlot.hidden = false;
    } finally {
      if (mySeq === seq) {
        loadingPage = false;
        loading.hidden = true;
        renderState();
      }
    }
  }

  /** A sort/filter change is a NEW listing session: supersede any
   * in-flight page (abort + seq bump — the stale continuation is dropped,
   * never stitched across queries, NX-0388 discipline) and reload from
   * the head. */
  function relist(): void {
    seq += 1;
    abort?.abort();
    loadingPage = false;
    items = [];
    total = 0;
    loadedAll = false;
    void loadMore();
  }
  sortSelect.addEventListener("change", relist);
  orderSelect.addEventListener("change", relist);
  for (const cb of filterChecks.values()) cb.addEventListener("change", relist);

  moreBtn.addEventListener("click", () => void loadMore());
  const unsubLocale = languageStore.subscribe(() => {
    // The grid re-renders via its own copy lookups on next state change;
    // static copy nodes here:
    updateSkeletonLabel(loading, "media.list.loading");
    emptyTitle.textContent = t("media.browse.empty");
    moreBtn.textContent = t("media.list.loadMore");
    sortSelect.setAttribute("aria-label", t("media.sort.label"));
    orderSelect.setAttribute("aria-label", t("media.sort.order"));
    for (const opt of SORT_OPTIONS) {
      const o = sortSelect.querySelector<HTMLElement>(`option[value="${opt.value}"]`);
      if (o !== null) o.textContent = t(opt.key);
    }
    for (const opt of SORT_ORDERS) {
      const o = orderSelect.querySelector<HTMLElement>(`option[value="${opt.value}"]`);
      if (o !== null) o.textContent = t(opt.key);
    }
    for (const opt of FILTER_OPTIONS) {
      const label = filterChecks.get(opt.value)?.parentElement;
      if (label !== undefined && label !== null) label.textContent = "";
      // Rebuild label text (checkbox + localized copy).
      const cb2 = filterChecks.get(opt.value);
      if (label !== undefined && label !== null && cb2 !== undefined) {
        label.append(cb2);
        label.append(document.createTextNode(t(opt.key)));
      }
    }
  });

  void loadMore();

  return {
    teardown: () => {
      seq += 1;
      abort?.abort();
      unsubLocale();
    },
  };
}
