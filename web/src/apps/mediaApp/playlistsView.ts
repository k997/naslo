/*
 * Playlists view (§5.10 "Collections / Playlists 的浏览与基础管理"):
 * the user's playlists + the create form (naslo-6xx.6.2 consumption).
 *
 * Wire facts (api/media.ts pins):
 *  - The playlist LIST is the item read surface with the upstream
 *    IncludeItemTypes vocabulary: GET /api/media/items?types=Playlist&
 *    recursive=true (browse.go appends the mapped user's userId — the
 *    listing is the session user's, never a global one).
 *  - POST /api/media/playlists {name, itemIds} → 201 + the server's
 *    read-back projection (Type=Playlist verified upstream-side,
 *    playlist.go); the grid adopts the READ-BACK, not the request intent
 *    (写后必观察).
 *  - A blank name is the server's typed 422 (media.go servePlaylistCreate);
 *    the form echoes it client-side and sends no request that is already
 *    refused (adminView same discipline).
 *
 * Reorder honesty: the phase-2 wire has NO entry-reorder route
 * (create/rename/delete/items-read/add/remove only — media.go 二期增量).
 * The playlist detail view therefore offers create/add/remove/rename and
 * renders the server's intrinsic order verbatim; no client-side sorting
 * UI is invented on top of a wire that cannot persist it.
 */
import { t, languageStore } from "../../i18n.ts";
import { el } from "../../ui/dom.ts";
import { notify } from "../../ui/notify.ts";
import { errorBox } from "../../ui/refusal.ts";
import { pageHeader } from "../../ui/pageHeader.ts";
import { skeleton, updateSkeletonLabel } from "../../ui/skeleton.ts";
import { createMediaPlaylist, fetchMediaItems, type MediaItem } from "../../api/media.ts";
import { showMediaFailureOrRefusalLayered, openAdminSurface } from "./errorStates.ts";
import { createItemGrid } from "./itemGrid.ts";
import type { MediaViewContext } from "./mediaApp.ts";

export interface PlaylistsViewHandle {
  teardown: () => void;
}

export function renderPlaylistsView(ctx: MediaViewContext): PlaylistsViewHandle {
  const { winId, content, navigate } = ctx;

  const head = pageHeader("media.nav.playlists", {
    level: 1,
    headingClass: "media-view-head",
    testid: `media-playlists-title-${winId}`,
  });
  const headTitle = head.querySelector(".media-view-head") as HTMLElement;

  const loading = skeleton(`media-playlists-loading-${winId}`, { labelKey: "media.list.loading" });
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
    "data-testid": `media-playlists-empty-${winId}`,
    "data-i18n": "media.playlists.empty",
    hidden: "true",
  }, t("media.playlists.empty"));

  const grid = createItemGrid(winId, "media-playlists-grid", (item: MediaItem) => {
    // A playlist IS an item; its detail face is the playlist editor.
    navigate({ kind: "playlist", playlistId: item.id, name: item.name });
  });

  content.append(head, loading, errorSlot, empty, grid.root);

  /* --- create form -------------------------------------------------------- */
  const createHead = el("h2", {
    class: "media-row-head",
    "data-i18n": "media.playlists.create.title",
  }, t("media.playlists.create.title"));
  const nameInput = el("input", {
    type: "text",
    class: "media-admin-input",
    "data-testid": `media-playlists-create-name-${winId}`,
    "data-i18n-placeholder": "media.playlists.create.name",
    placeholder: t("media.playlists.create.name"),
    "aria-label": t("media.playlists.create.name"),
  }) as HTMLInputElement;
  const submit = el("button", {
    type: "button",
    class: "media-btn media-btn-primary",
    "data-testid": `media-playlists-create-submit-${winId}`,
    "data-i18n": "media.playlists.create.submit",
  }, t("media.playlists.create.submit"));
  const createForm = el("div", {
    class: "media-admin-create",
    "data-testid": `media-playlists-create-${winId}`,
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
    showMediaFailureOrRefusalLayered(err, errorSlot, `media-playlists-error-${winId}`, `playlists-${winId}`, {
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
      const page = await fetchMediaItems({ types: "Playlist", recursive: true }, { signal: ac.signal });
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
        // servePlaylistCreate): no request that is already refused —
        // rendered through the layered face, the verbatim alert line
        // keeping its pinned testid and bytes (naslo-lcmj).
        errorSlot.replaceChildren(errorBox(`media-playlists-error-${winId}`, {
          code: "SCHEMA_INVALID",
          message: t("media.playlists.create.missing"),
        }));
        errorSlot.hidden = false;
        return;
      }
      try {
        // The 201 body is the server's read-back projection — relist so
        // the grid renders the actual listing, not a local append.
        await createMediaPlaylist(name);
        nameInput.value = "";
        notify(t("media.playlists.created"), { kind: "info" });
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
    headTitle.textContent = t("media.nav.playlists");
    updateSkeletonLabel(loading, "media.list.loading");
    empty.textContent = t("media.playlists.empty");
    createHead.textContent = t("media.playlists.create.title");
    submit.textContent = t("media.playlists.create.submit");
    nameInput.placeholder = t("media.playlists.create.name");
    nameInput.setAttribute("aria-label", t("media.playlists.create.name"));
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
