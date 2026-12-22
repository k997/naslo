/*
 * Collections view (§5.10 "Collections / Playlists 的浏览与基础管理"):
 * the user's BoxSet collections + the create form (naslo-6xx.6.2
 * consumption; playlistsView.ts is the shape's twin).
 *
 * Wire facts (api/media.ts pins):
 *  - The collection LIST is the item read surface with the upstream
 *    IncludeItemTypes vocabulary: GET /api/media/items?types=BoxSet&
 *    recursive=true (a collection IS a BoxSet item — media.go
 *    "collection(BoxSet)"; browse.go appends the mapped user's userId).
 *  - POST /api/media/collections {name, itemIds} → 201 + the server's
 *    read-back projection (Type=BoxSet verified upstream-side,
 *    playlist.go CreateCollection); the grid relists — the read-back, not
 *    the request intent (写后必观察). Collection creation is a MANAGEMENT
 *    verb upstream (a plain user's POST /Collections is 403): the typed
 *    refusal renders verbatim.
 *  - A blank name is the server's typed 422 (media.go
 *    serveCollectionCreate); the form echoes it client-side and sends no
 *    request that is already refused (adminView/playlistsView discipline).
 *
 * Contract honesty: the wire has NO collection rename route (playlists
 * have PATCH; collections do not) and NO /collections/{id}/items read
 * route — the editor opens over the ParentId browse face
 * (collectionDetailView.ts). Nothing is invented for the missing verbs.
 */
import { t, languageStore } from "../../i18n.ts";
import { el } from "../../ui/dom.ts";
import { notify } from "../../ui/notify.ts";
import { errorBox } from "../../ui/refusal.ts";
import { pageHeader } from "../../ui/pageHeader.ts";
import { skeleton, updateSkeletonLabel } from "../../ui/skeleton.ts";
import { createMediaCollection, fetchMediaItems, type MediaItem } from "../../api/media.ts";
import { showMediaFailureOrRefusalLayered, openAdminSurface } from "./errorStates.ts";
import { createItemGrid } from "./itemGrid.ts";
import type { MediaViewContext } from "./mediaApp.ts";

export interface CollectionsViewHandle {
  teardown: () => void;
}

export function renderCollectionsView(ctx: MediaViewContext): CollectionsViewHandle {
  const { winId, content, navigate } = ctx;

  const head = pageHeader("media.nav.collections", {
    level: 1,
    headingClass: "media-view-head",
    testid: `media-collections-title-${winId}`,
  });
  const headTitle = head.querySelector(".media-view-head") as HTMLElement;

  const loading = skeleton(`media-collections-loading-${winId}`, { labelKey: "media.list.loading" });
  loading.hidden = true;
  // The failure slot keeps the testid/hidden contract; its face is either
  // the layered naslo-refusal box (plain refusals + the create form's
  // client-side 422 pre-echo) or the nine-state media-error paragraph
  // (errorStates.ts) — media.css dresses both.
  const errorSlot = el("div", {
    class: "media-error-slot",
    hidden: "true",
  });
  const empty = el("p", {
    class: "media-status",
    "data-testid": `media-collections-empty-${winId}`,
    "data-i18n": "media.collections.empty",
    hidden: "true",
  }, t("media.collections.empty"));

  const grid = createItemGrid(winId, "media-collections-grid", (item: MediaItem) => {
    // A collection IS an item; its editor opens over the ParentId browse
    // face (collectionDetailView.ts).
    navigate({ kind: "collection", collectionId: item.id, name: item.name });
  });

  content.append(head, loading, errorSlot, empty, grid.root);

  /* --- create form -------------------------------------------------------- */
  const createHead = el("h2", {
    class: "media-row-head",
    "data-i18n": "media.collections.create.title",
  }, t("media.collections.create.title"));
  const nameInput = el("input", {
    type: "text",
    class: "media-admin-input",
    "data-testid": `media-collections-create-name-${winId}`,
    "data-i18n-placeholder": "media.collections.create.name",
    placeholder: t("media.collections.create.name"),
    "aria-label": t("media.collections.create.name"),
  }) as HTMLInputElement;
  const submit = el("button", {
    type: "button",
    class: "media-btn media-btn-primary",
    "data-testid": `media-collections-create-submit-${winId}`,
    "data-i18n": "media.collections.create.submit",
  }, t("media.collections.create.submit"));
  const createForm = el("div", {
    class: "media-admin-create",
    "data-testid": `media-collections-create-${winId}`,
  });
  createForm.append(createHead, nameInput, submit);
  content.append(createForm);

  let items: MediaItem[] = [];
  let seq = 0;
  let abort: AbortController | null = null;

  function showRefusal(err: unknown, notifyFailure = false): void {
    // Nine-state word present → actionable reason + recovery entry in
    // place (naslo-6xx.10); a plain refusal gets the layered errorBox
    // face with its own re-list entry (naslo-lcmj).
    showMediaFailureOrRefusalLayered(err, errorSlot, `media-collections-error-${winId}`, `collections-${winId}`, {
      retry: () => void load(),
      openLibraries: () => navigate({ kind: "admin" }),
      openSettings: openAdminSurface,
    }, { notifyFailure });
    errorSlot.hidden = false;
  }

  function renderState(): void {
    grid.setItems(items);
    empty.hidden = items.length !== 0;
    grid.root.hidden = items.length === 0;
  }

  async function load(): Promise<void> {
    const mySeq = ++seq;
    abort?.abort();
    const ac = new AbortController();
    abort = ac;
    loading.hidden = false;
    errorSlot.hidden = true;
    try {
      // The upstream IncludeItemTypes vocabulary, quoted verbatim (§5.6).
      const page = await fetchMediaItems({ types: "BoxSet", recursive: true }, { signal: ac.signal });
      if (mySeq !== seq) return;
      items = page.items;
      renderState();
      loading.hidden = true;
    } catch (err: unknown) {
      if (mySeq !== seq) return;
      showRefusal(err);
      loading.hidden = true;
    }
  }

  submit.addEventListener("click", () => {
    void (async () => {
      errorSlot.hidden = true;
      const name = nameInput.value.trim();
      if (name === "") {
        // Client-side echo of the server's 422 (media.go
        // serveCollectionCreate): no request that is already refused —
        // rendered through the layered face, the verbatim alert line
        // keeping its pinned testid and bytes (naslo-lcmj).
        errorSlot.replaceChildren(errorBox(`media-collections-error-${winId}`, {
          code: "SCHEMA_INVALID",
          message: t("media.collections.create.missing"),
        }));
        errorSlot.hidden = false;
        return;
      }
      try {
        // The 201 body is the server's read-back projection — relist so
        // the grid renders the actual listing, not a local append.
        await createMediaCollection(name);
        nameInput.value = "";
        notify(t("media.collections.created"), { kind: "info" });
        await load();
      } catch (err: unknown) {
        showRefusal(err, true);
      }
    })();
  });
  nameInput.addEventListener("keydown", (ev: KeyboardEvent) => {
    if (ev.key === "Enter") {
      ev.preventDefault();
      submit.click();
    }
  });

  const unsubLocale = languageStore.subscribe(() => {
    headTitle.textContent = t("media.nav.collections");
    updateSkeletonLabel(loading, "media.list.loading");
    empty.textContent = t("media.collections.empty");
    createHead.textContent = t("media.collections.create.title");
    submit.textContent = t("media.collections.create.submit");
    nameInput.placeholder = t("media.collections.create.name");
    nameInput.setAttribute("aria-label", t("media.collections.create.name"));
  });

  void load();

  return {
    teardown: () => {
      seq += 1;
      abort?.abort();
      unsubLocale();
    },
  };
}
