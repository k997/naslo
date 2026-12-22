/*
 * Collection detail view (§5.10 Collections 基础管理; naslo-6xx.6.2
 * consumption): one BoxSet's entries + per-entry remove + delete
 * collection (playlistDetailView.ts is the interaction twin).
 *
 * Wire facts (api/media.ts pins):
 *  - The collection's content read face is the generic items query with
 *    parentId (the upstream ParentId browse; GET /Items/{collId}/Items is
 *    404 upstream — playlist.go AddCollectionItems reads back through it).
 *    The read IS paged (MediaItemsPage {items,total}): entries accumulate
 *    with load-more off the upstream total — a silent 100-row truncation
 *    would be a dishonest list.
 *  - DELETE /api/media/collections/{id}/items body {itemIds:[entry item
 *    id]} → 204; the server verifies absence by read-back
 *    (playlist.go RemoveCollectionItems). The UI re-observes by relisting
 *    from the head — the 204 alone is never rendered as the new state.
 *  - DELETE /api/media/collections/{id} → 204. Destructive → strong-tier
 *    confirm (name retyped byte-exactly).
 *
 * Contract honesty: the wire has NO collection rename route — no rename
 * control is rendered (playlists have one; collections do not). Entries
 * render in the server's intrinsic order; there is no reorder verb to
 * persist any other ordering.
 */
import { t, languageStore } from "../../i18n.ts";
import { el } from "../../ui/dom.ts";
import { notify } from "../../ui/notify.ts";
import { confirmDialog } from "../../ui/confirm.ts";
import {
  deleteMediaCollection,
  fetchMediaItems,
  removeMediaCollectionItems,
  type MediaItem,
} from "../../api/media.ts";
import { showMediaFailureOrRefusalLayered, openAdminSurface } from "./errorStates.ts";
import { formatRuntimeTicks } from "./format.ts";
import { skeleton, updateSkeletonLabel } from "../../ui/skeleton.ts";
import type { MediaViewContext } from "./mediaApp.ts";

export interface CollectionDetailHandle {
  teardown: () => void;
}

const PAGE_SIZE = 100;

export function renderCollectionDetailView(
  ctx: MediaViewContext,
  collectionId: string,
  name: string,
): CollectionDetailHandle {
  const { winId, content, navigate, back } = ctx;

  const head = el("h1", {
    class: "media-view-head",
    "data-testid": `media-collection-name-${winId}`,
  }, name); // product data, verbatim

  const loading = skeleton(`media-collection-loading-${winId}`, { labelKey: "media.list.loading" });
  loading.hidden = true;
  // The failure slot keeps the hidden contract; its face is either the
  // layered naslo-refusal box (plain refusals — the verbatim alert line
  // keeps the media-collection-error testid) or the nine-state
  // media-error paragraph (errorStates.ts) — media.css dresses both.
  const errorSlot = el("div", {
    class: "media-error-slot",
    hidden: "true",
  });
  const empty = el("p", {
    class: "media-status",
    "data-testid": `media-collection-empty-${winId}`,
    "data-i18n": "media.collection.empty",
    hidden: "true",
  }, t("media.collection.empty"));
  const listBox = el("div", {
    class: "media-admin-list",
    "data-testid": `media-collection-entries-${winId}`,
  });
  const totalEl = el("p", {
    class: "media-total",
    "data-testid": `media-collection-total-${winId}`,
    hidden: "true",
  });
  const moreBtn = el("button", {
    type: "button",
    class: "media-more",
    "data-testid": `media-collection-more-${winId}`,
    "data-i18n": "media.list.loadMore",
    hidden: "true",
  }, t("media.list.loadMore"));

  const deleteBtn = el("button", {
    type: "button",
    class: "media-btn media-btn-danger",
    "data-testid": `media-collection-delete-${winId}`,
    "data-i18n": "media.collection.delete",
  }, t("media.collection.delete"));
  const headTools = el("div", {
    class: "media-detail-actions",
    "data-testid": `media-collection-tools-${winId}`,
  });
  headTools.append(deleteBtn);

  content.append(head, headTools, loading, errorSlot, empty, listBox, totalEl, moreBtn);

  let entries: MediaItem[] = [];
  let total = 0;
  let loadedAll = false;
  let seq = 0;
  let abort: AbortController | null = null;

  function showRefusal(err: unknown, notifyFailure = false): void {
    // Nine-state word present → actionable reason + recovery entry in
    // place (naslo-6xx.10); a plain refusal gets the layered errorBox
    // face with its own re-list entry (naslo-0wfp).
    showMediaFailureOrRefusalLayered(err, errorSlot, `media-collection-error-${winId}`, `collection-${winId}`, {
      retry: () => void relist(),
      openLibraries: () => navigate({ kind: "admin" }),
      openSettings: openAdminSurface,
    }, { notifyFailure });
    errorSlot.hidden = false;
  }

  function renderEntryRow(entry: MediaItem, index: number): HTMLElement {
    const row = el("div", {
      class: "media-admin-row",
      "data-testid": `media-collection-entry-${winId}-${String(index)}`,
    });
    const open = el("button", {
      type: "button",
      class: "media-admin-info",
      "data-testid": `media-collection-entry-open-${winId}-${String(index)}`,
    });
    open.append(
      el("span", { class: "media-admin-name" }, entry.name),
      el("span", { class: "media-card-meta" }, [
        entry.type,
        entry.year !== undefined ? String(entry.year) : "",
        formatRuntimeTicks(entry.runtimeTicks),
      ].filter((s) => s !== "").join(" · ")),
    );
    open.addEventListener("click", () => {
      navigate({ kind: "item", itemId: entry.id });
    });
    const remove = el("button", {
      type: "button",
      class: "media-btn",
      "data-testid": `media-collection-entry-remove-${winId}-${String(index)}`,
      "data-i18n": "media.collection.remove",
    }, t("media.collection.remove"));
    remove.addEventListener("click", () => {
      void (async () => {
        try {
          // The server verifies absence by read-back (playlist.go); the
          // UI re-observes by relisting — the 204 alone is never the
          // rendered state.
          await removeMediaCollectionItems(collectionId, [entry.id]);
          notify(t("media.collection.removed"), { kind: "info" });
          await relist();
        } catch (err: unknown) {
          showRefusal(err, true);
        }
      })();
    });
    row.append(open, remove);
    return row;
  }

  function renderEntries(): void {
    listBox.replaceChildren(...entries.map(renderEntryRow));
    listBox.hidden = entries.length === 0;
    empty.hidden = entries.length !== 0 || loading.hidden === false;
    totalEl.hidden = entries.length === 0;
    totalEl.textContent = `${String(entries.length)} / ${String(total)}`;
    moreBtn.hidden = loadedAll || entries.length === 0;
  }

  async function loadMore(): Promise<void> {
    if (loadedAll) return;
    const mySeq = ++seq;
    abort?.abort();
    const ac = new AbortController();
    abort = ac;
    loading.hidden = false;
    errorSlot.hidden = true;
    try {
      // The ParentId browse face (upstream-pinned read for collection
      // content); paged off the upstream total.
      const page = await fetchMediaItems(
        { parentId: collectionId, startIndex: entries.length, limit: PAGE_SIZE },
        { signal: ac.signal },
      );
      if (mySeq !== seq) return;
      entries = entries.concat(page.items);
      total = page.total;
      loadedAll = entries.length >= total;
      renderEntries();
      loading.hidden = true;
    } catch (err: unknown) {
      if (mySeq !== seq) return;
      showRefusal(err);
      loading.hidden = true;
    }
  }

  /** A fresh listing session from the head (the retry/remove re-observe —
   * never a stale continuation). */
  function relist(): void {
    seq += 1;
    abort?.abort();
    entries = [];
    total = 0;
    loadedAll = false;
    void loadMore();
  }
  moreBtn.addEventListener("click", () => void loadMore());

  deleteBtn.addEventListener("click", () => {
    void (async () => {
      const ok = await confirmDialog({
        tier: "strong",
        titleKey: "confirm.strong.title",
        message: `${t("media.collection.delete.confirm")} ${name}`,
        resourceName: name,
      });
      if (!ok) return;
      try {
        await deleteMediaCollection(collectionId);
        // Gone is observed by the collections list relisting on mount; the
        // back() hop is the navigation fact, not a state claim.
        back();
      } catch (err: unknown) {
        showRefusal(err, true);
      }
    })();
  });

  const unsubLocale = languageStore.subscribe(() => {
    updateSkeletonLabel(loading, "media.list.loading");
    empty.textContent = t("media.collection.empty");
    moreBtn.textContent = t("media.list.loadMore");
    deleteBtn.textContent = t("media.collection.delete");
    renderEntries();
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
