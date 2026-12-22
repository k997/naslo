/*
 * Search view (§5.10 Search): debounced server-side search over
 * GET /api/media/search?q=. The request only fires on a trimmed
 * non-empty term (the server refuses blank q with 422 — media.go
 * serveSearch; the UI never issues a request it knows is refused).
 * Results open the item detail.
 */
import { t, languageStore } from "../../i18n.ts";
import { el } from "../../ui/dom.ts";
import { functionalIcon } from "../../ui/icons/index.ts";
import { searchMediaItems, type MediaItem } from "../../api/media.ts";
import { showMediaFailureOrRefusalLayered, openAdminSurface } from "./errorStates.ts";
import { createItemGrid } from "./itemGrid.ts";
import type { MediaViewContext } from "./mediaApp.ts";

export interface SearchViewHandle {
  teardown: () => void;
}

const DEBOUNCE_MS = 300;

export function renderSearchView(ctx: MediaViewContext): SearchViewHandle {
  const { winId, content, navigate } = ctx;

  const input = el("input", {
    type: "search",
    class: "media-search-input",
    "data-testid": `media-search-input-${winId}`,
    "data-i18n-placeholder": "media.search.placeholder",
    placeholder: t("media.search.placeholder"),
    "aria-label": t("media.nav.search"),
  });

  // naslo-9o28c: a search that answers nothing wears the .media-empty
  // skin (the home face's art + copy) with its own "no matches" line —
  // not a bare status paragraph. The testid/hidden contract is unchanged
  // (the carrier is the empty-state root now).
  const status = el("div", {
    class: "media-empty",
    "data-testid": `media-search-status-${winId}`,
    hidden: "true",
  });
  const statusTitle = el("p", {
    class: "media-empty-title",
    "data-i18n": "media.search.empty",
  }, t("media.search.empty"));
  status.append(
    el("span", { class: "media-empty-art", "aria-hidden": "true" }, functionalIcon("search", { size: 40 })),
    statusTitle,
  );
  // The failure slot keeps the testid/hidden contract; its face is either
  // the layered naslo-refusal box (plain refusals) or the nine-state
  // media-error paragraph (errorStates.ts) — media.css dresses both.
  const errorSlot = el("div", {
    class: "media-error-slot",
    hidden: "true",
  });

  const grid = createItemGrid(winId, "media-search-grid", (item: MediaItem) => {
    navigate({ kind: "item", itemId: item.id });
  });
  grid.root.hidden = true;

  content.append(input, errorSlot, status, grid.root);

  let seq = 0;
  let abort: AbortController | null = null;
  let timer: number | null = null;

  async function run(term: string): Promise<void> {
    const mySeq = ++seq;
    abort?.abort();
    const ac = new AbortController();
    abort = ac;
    errorSlot.hidden = true;
    status.hidden = true;
    try {
      const items = await searchMediaItems(term, { signal: ac.signal });
      if (mySeq !== seq) return;
      grid.setItems(items);
      grid.root.hidden = items.length === 0;
      status.hidden = items.length !== 0;
    } catch (err: unknown) {
      if (mySeq !== seq) return;
      // Nine-state word present → actionable reason + recovery entry in
      // place (naslo-6xx.10); a plain refusal gets the layered errorBox
      // face with its own retry (naslo-lcmj). The retry entry re-runs
      // THIS term's search. Read-path failures render IN PLACE only and
      // never duplicate the refusal in a toast.
      showMediaFailureOrRefusalLayered(err, errorSlot, `media-search-error-${winId}`, `search-${winId}`, {
        retry: () => void run(term),
        openLibraries: () => navigate({ kind: "admin" }),
        openSettings: openAdminSurface,
      });
      errorSlot.hidden = false;
      grid.root.hidden = true;
    }
  }

  input.addEventListener("input", () => {
    const term = input.value.trim();
    if (timer !== null) {
      clearTimeout(timer);
      timer = null;
    }
    if (term === "") {
      seq += 1; // invalidate in-flight searches
      abort?.abort();
      grid.setItems([]);
      grid.root.hidden = true;
      status.hidden = true;
      errorSlot.hidden = true;
      return;
    }
    timer = window.setTimeout(() => void run(term), DEBOUNCE_MS);
  });

  const unsubLocale = languageStore.subscribe(() => {
    input.placeholder = t("media.search.placeholder");
    input.setAttribute("aria-label", t("media.nav.search"));
    statusTitle.textContent = t("media.search.empty");
  });

  return {
    teardown: () => {
      seq += 1;
      if (timer !== null) clearTimeout(timer);
      abort?.abort();
      unsubLocale();
    },
  };
}
