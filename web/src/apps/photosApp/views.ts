/*
 * Photos phase-2 views (issue naslo-6xx.5.1.1): Albums, Search, People,
 * Memories, Map, External Libraries. Every view composes the kit
 * (kit.ts) and the wire client (api/photos.ts) — no second HTTP path, no
 * invented routes.
 *
 * Honest-scope notes rendered in place (scopeNote), each pinned to the
 * wire contract:
 *   - Albums: membership management (PUT albums/{id}/assets upstream) is
 *     NOT projected by this face — albums display their facts; content
 *     composes via search albumId; sharing state (shared/ownerName) is
 *     displayed, management is not projected.
 *   - Map: this design system carries no basemap/tiles; markers are
 *     grouped by their projected city fact — no fake map surface.
 *   - Libraries: creation takes the EXPLICIT owner + Shared Folder
 *     stable id (§6.2.2); the §6.12 drift limitation renders verbatim.
 */
import { t, type CatalogKey } from "../../i18n.ts";
import { el } from "../../ui/dom.ts";
import { confirmDialog } from "../../ui/confirm.ts";
import { notify } from "../../ui/notify.ts";
import { formatRefusal } from "../../ui/refusal.ts";
import {
  photosAlbums,
  photosCreateAlbum,
  photosAlbum,
  photosUpdateAlbum,
  photosDeleteAlbum,
  photosAddAlbumAssets,
  photosRemoveAlbumAssets,
  photosAlbumShareUsers,
  photosShareAlbum,
  photosUnshareAlbum,
  photosThumbnailUrl,
  photosSearch,
  photosPeople,
  photosMemories,
  photosMap,
  photosLibraries,
  photosCreateLibrary,
  photosDeleteLibrary,
  photosScanLibrary,
  photosErrorCode,
  photosErrorMessage,
  type PhotosAlbumView,
  type PhotosAssetView,
  type PhotosLibraryView,
  type PhotosScanState,
  type PhotosSearchFilter,
} from "../../api/photos.ts";
import { photosFailureOrRefusal, openAdminSurface, type PhotosFailureRecovery } from "./errorStates.ts";
import type { PhotosViewId } from "./photosApp.ts";
import { flatAssetGrid, loadingNote, emptyNote, scopeNote, formRow, refusalBox } from "./kit.ts";

/** naslo-9o28c: per-view empty copy — the kit's empty-state component is
 * reused as-is (art + centered copy); only the title's catalog key is
 * contextualized at the call site, so People/Memories/Map each say what
 * is actually absent instead of a generic "nothing here". */
function contextEmpty(idSuffix: string, emptyKey: CatalogKey): HTMLElement {
  const note = emptyNote(idSuffix);
  const title = note.querySelector<HTMLElement>(".photos-empty-title");
  if (title !== null) {
    title.setAttribute("data-i18n", emptyKey);
    title.replaceChildren(t(emptyKey));
  }
  return note;
}

/** What a view needs from its host app (the viewer open face + testid
 * suffix + the in-app view switch the recovery entries use). */
export interface ViewContext {
  winId: string;
  /** Opens the Asset Viewer for one asset id (the host owns the flat
   * context: the view reports its current list through this). */
  openAsset: (assetId: string, context: readonly { id: string }[]) => void;
  /** Switches the app to another view (the nine-state recovery entry for
   * library_unavailable: check the library binding in the Libraries
   * view). */
  openView: (view: PhotosViewId) => void;
  /** Management UI is role-pruned fail-closed (naslo-ecpcn ②; mediaApp
   * adminVisible 同款): the server-projected ADMIN role is the only fact
   * source, absent/unknown = non-admin. The Libraries view trims the
   * create/scan/delete verbs for non-admins — a button that always
   * answers 403 is a dead entry, not an affordance. */
  adminVisible: boolean;
}

/** The shared recovery face for this app's nine-state failures: retry
 * re-runs the failed read, library_unavailable opens the Libraries view,
 * mapping_missing opens the administration surface. */
function viewRecovery(ctx: ViewContext, retry: () => void): PhotosFailureRecovery {
  return {
    retry,
    openLibraries: () => ctx.openView("libraries"),
    openSettings: openAdminSurface,
  };
}

/** The frozen album-role vocabulary (photos.albums.role.*) → its catalog
 * label; a word OUTSIDE the vocabulary renders verbatim (§I.3 — the
 * sharingView statusLabel precedent: never masked, never a key path).
 * Record<string, …> is deliberate: the wire word is only trusted as far
 * as its membership here, so the t() key can never be string-built. */
const ALBUM_ROLE_KEYS: Record<string, CatalogKey> = {
  owner: "photos.albums.role.owner",
  editor: "photos.albums.role.editor",
  viewer: "photos.albums.role.viewer",
};

function roleLabel(word: string): string {
  const key = ALBUM_ROLE_KEYS[word];
  return key === undefined ? word : t(key);
}

/** The frozen asset-mutation result vocabulary (api/photos.ts
 * PhotosAlbumAssetResultView.status, exactly six words) → its catalog
 * label; a word OUTSIDE renders verbatim (§I.3, same discipline as
 * ALBUM_ROLE_KEYS). */
const ASSET_RESULT_STATUS_KEYS: Record<string, CatalogKey> = {
  success: "photos.albums.assetResult.success",
  duplicate: "photos.albums.assetResult.duplicate",
  permission_denied: "photos.albums.assetResult.permission_denied",
  not_found: "photos.albums.assetResult.not_found",
  invalid: "photos.albums.assetResult.invalid",
  failed: "photos.albums.assetResult.failed",
};

function assetResultStatusLabel(word: string): string {
  const key = ASSET_RESULT_STATUS_KEYS[word];
  return key === undefined ? word : t(key);
}

/* --------------------------------------------------------------------- */
/* Albums                                                                */
/* --------------------------------------------------------------------- */

export function renderAlbumsView(container: HTMLElement, ctx: ViewContext): void {
  const suffix = `albums-${ctx.winId}`;
  container.append(scopeNote("photos.albums.scope", suffix));

  // Create form: name required server-side (422 verbatim otherwise).
  const nameInput = el("input", { type: "text", class: "photos-input", "data-testid": `photos-album-name-${ctx.winId}` });
  const descInput = el("input", { type: "text", class: "photos-input", "data-testid": `photos-album-desc-${ctx.winId}` });
  const createBtn = el("button", {
    type: "button",
    class: "photos-button",
    "data-testid": `photos-album-create-${ctx.winId}`,
    "data-i18n": "photos.albums.create",
  }, t("photos.albums.create"));
  const form = el("div", { class: "photos-form photos-form-card" });
  form.append(formRow("photos.albums.nameLabel", nameInput), formRow("photos.albums.descLabel", descInput), createBtn);
  container.append(form);

  const listBox = el("div", { class: "photos-list", "data-testid": `photos-albums-list-${ctx.winId}` });
  container.append(listBox);

  createBtn.addEventListener("click", () => {
    void photosCreateAlbum(nameInput.value, descInput.value).then(() => {
      nameInput.value = "";
      descInput.value = "";
      void refresh();
    }).catch((err: unknown) => {
      notify(formatRefusal(photosErrorCode(err), photosErrorMessage(err)), { kind: "error" });
    });
  });

  async function refresh(): Promise<void> {
    listBox.replaceChildren(loadingNote(suffix));
    try {
      const { albums } = await photosAlbums();
      if (albums.length === 0) {
        listBox.replaceChildren(emptyNote(suffix));
        return;
      }
      listBox.replaceChildren(...albums.map((a) => albumRow(a)));
    } catch (err: unknown) {
      // Nine-state word → reason + recovery entry; no word → the plain
      // verbatim refusal. A state word is never folded into the generic
      // surface (无吞态, naslo-6xx.10).
      listBox.replaceChildren(photosFailureOrRefusal(err, suffix, viewRecovery(ctx, () => void refresh())));
    }
  }

  function albumRow(album: PhotosAlbumView): HTMLElement {
    const row = el("div", { class: "photos-list-row", "data-testid": `photos-album-${album.id}` });
    const title = el("span", { class: "photos-list-title" }, album.name);
    const meta = el("span", { class: "photos-list-meta" }, albumMeta(album));
    const openBtn = el("button", {
      type: "button",
      class: "photos-button",
      "data-testid": `photos-album-open-${album.id}`,
      "data-i18n": "photos.albums.open",
    }, t("photos.albums.open"));
    const delBtn = el("button", {
      type: "button",
      class: "photos-button photos-button-danger",
      "data-testid": `photos-album-delete-${album.id}`,
      "data-i18n": "photos.albums.delete",
    }, t("photos.albums.delete"));
    row.append(title, meta, openBtn, delBtn);

    openBtn.addEventListener("click", () => {
      void openAlbumDetail(album);
    });
    delBtn.addEventListener("click", () => {
      void confirmDialog({
        tier: "strong",
        titleKey: "confirm.strong.title",
        message: t("photos.albums.deletePrompt"),
        resourceName: album.name,
      }).then((ok) => {
        if (!ok) return;
        void photosDeleteAlbum(album.id).then(() => void refresh()).catch((err: unknown) => {
          notify(formatRefusal(photosErrorCode(err), photosErrorMessage(err)), { kind: "error" });
        });
      });
    });
    return row;
  }

  async function openAlbumDetail(album: PhotosAlbumView): Promise<void> {
    const detail = el("div", { class: "photos-detail", "data-testid": `photos-album-detail-${album.id}` });
    const head = el("h3", { class: "photos-detail-title" }, album.name);
    const facts = el("p", { class: "photos-list-meta" }, albumMeta(album));
    const closeBtn = el("button", { type: "button", class: "photos-button", "data-i18n": "photos.common.back" }, t("photos.common.back"));

    // Rename: PATCH name (empty patch is a server-side 422 — the input
    // only fires when the value changed).
    const renameInput = el("input", { type: "text", class: "photos-input", "data-testid": `photos-album-rename-${album.id}` });
    renameInput.value = album.name;
    const renameBtn = el("button", {
      type: "button",
      class: "photos-button",
      "data-testid": `photos-album-rename-save-${album.id}`,
      "data-i18n": "photos.albums.rename",
    }, t("photos.albums.rename"));
    renameBtn.addEventListener("click", () => {
      if (renameInput.value === album.name) return; // no-op patch refused server-side anyway
      void photosUpdateAlbum(album.id, { name: renameInput.value }).then(() => {
        void refresh();
      }).catch((err: unknown) => {
        notify(formatRefusal(photosErrorCode(err), photosErrorMessage(err)), { kind: "error" });
      });
    });

    const content = el("div", { class: "photos-content" });
    // The content surface's continuation offer (naslo-ihh0): the album
    // content paginates like the Search view — an album longer than the
    // upstream page size must append through the cursor word, never
    // silently truncate to the first page.
    const contentMore = el("button", {
      type: "button",
      class: "photos-button",
      "data-testid": `photos-album-more-${album.id}`,
      "data-i18n": "photos.search.loadMore",
      hidden: "true",
    }, t("photos.search.loadMore"));
    const addTerm = el("input", { type: "text", class: "photos-input", "data-testid": `photos-album-search-${album.id}` });
    const addSearch = el("button", { type: "button", class: "photos-button", "data-testid": `photos-album-search-submit-${album.id}`, "data-i18n": "photos.albums.findAssets" }, t("photos.albums.findAssets"));
    const addResults = el("div", { class: "photos-content", "data-testid": `photos-album-search-results-${album.id}` });
    const membersBox = el("div", { class: "photos-list", "data-testid": `photos-album-members-${album.id}` });
    const shareControls = el("div", { class: "photos-form", "data-testid": `photos-album-share-controls-${album.id}` });
    // Persistent fold for asset-mutation results (naslo-3vfv ②): lives
    // OUTSIDE `content` so loadContent redraws never wipe the evidence.
    const resultDetails = el("div", { class: "photos-content", "data-testid": `photos-album-asset-result-details-${album.id}` });
    detail.append(head, facts, formRow("photos.albums.nameLabel", renameInput), renameBtn, closeBtn,
      el("h4", { class: "photos-detail-subtitle", "data-i18n": "photos.albums.contents" }, t("photos.albums.contents")), content, contentMore,
      el("h4", { class: "photos-detail-subtitle", "data-i18n": "photos.albums.findAssets" }, t("photos.albums.findAssets")),
      formRow("photos.search.termLabel", addTerm), addSearch, addResults,
      el("h4", { class: "photos-detail-subtitle", "data-i18n": "photos.albums.members" }, t("photos.albums.members")), membersBox, shareControls, resultDetails);
    container.prepend(detail);
    closeBtn.addEventListener("click", () => detail.remove());

    addSearch.addEventListener("click", () => {
      if (addTerm.value.trim() === "") {
        addResults.replaceChildren(refusalBox(album.id, "SCHEMA_INVALID", t("photos.albums.searchTermRequired")));
        return;
      }
      void photosSearch({ term: addTerm.value.trim() }).then(({ assets }) => {
        addResults.replaceChildren(...(assets.length === 0 ? [emptyNote(album.id)] : assets.map((asset) => addAssetRow(asset))));
      }).catch((err: unknown) => {
        addResults.replaceChildren(photosFailureOrRefusal(err, album.id, viewRecovery(ctx, () => addSearch.click())));
      });
    });

    /** The album content's pagination session (naslo-ihh0): the
     * accumulated hits + the upstream continuation word; nextCursor ===
     * undefined = end of pages (the Search view's naslo-6xx.38 honest
     * absence — no button, no invented "there is more"). */
    let contentHits: PhotosAssetView[] = [];
    let contentCursor: string | undefined = undefined;
    let contentPageLoading = false;
    /** seq+abort for the content surface (the searchView discipline,
     * naslo-6xx.28): a head reload supersedes an in-flight continuation —
     * the late page is aborted at the transport and writes nothing. */
    let contentSeq = 0;
    let contentAbort: AbortController | null = null;
    /** The album readback the grid composes against (canManageSharing);
     * refreshed by every head load, carried across page loads. */
    let currentAlbum: PhotosAlbumView | null = null;

    function renderAlbumContent(): void {
      const current = currentAlbum;
      if (current === null) return;
      contentMore.hidden = contentCursor === undefined || contentCursor === "" || contentHits.length === 0;
      content.replaceChildren(
        contentHits.length === 0 ? emptyNote(album.id) : albumAssetGrid(contentHits, current, album.id),
      );
    }

    async function loadContent(): Promise<void> {
      // A head reload supersedes any in-flight continuation (seq+abort):
      // the fresh head read decides the whole surface — a late page can
      // never stitch itself under it, and every post-mutation reload
      // re-reads the server's truth instead of paginating on (写后必观察).
      const mySeq = ++contentSeq;
      contentAbort?.abort();
      contentAbort = null;
      contentHits = [];
      contentCursor = undefined;
      contentPageLoading = false;
      contentMore.hidden = true;
      content.replaceChildren(loadingNote(album.id));
      try {
        // Album detail refreshes membership, role, and owner facts from the
        // upstream readback. Search composes the actual album content.
        const current = await photosAlbum(album.id);
        if (mySeq !== contentSeq) return;
        currentAlbum = current;
        facts.textContent = albumMeta(current);
        const ac = new AbortController();
        contentAbort = ac;
        const { assets, nextCursor: cursor } = await photosSearch({ albumId: album.id, withArchived: true }, { signal: ac.signal });
        if (mySeq !== contentSeq) return;
        contentHits = assets;
        contentCursor = cursor;
        renderAlbumContent();
        renderMembers(current);
        if (current.canManageSharing === true) {
          await loadShareCandidatesSafely();
        } else shareControls.replaceChildren();
      } catch (err: unknown) {
        if (mySeq !== contentSeq) return;
        content.replaceChildren(photosFailureOrRefusal(err, album.id, viewRecovery(ctx, () => void loadContent())));
      }
    }

    /** Load-more (the Search view posture): the continuation request
     * re-runs the SAME album filter with the cursor word and APPENDS to
     * the accumulated hits. It joins the seq+abort guard — a head reload
     * supersedes it, aborts it at the transport, and its late answer
     * writes nothing. */
    function loadMoreContent(): void {
      if (contentPageLoading || contentCursor === undefined || contentCursor === "" || currentAlbum === null) return;
      const mySeq = ++contentSeq;
      const ac = new AbortController();
      contentAbort = ac;
      contentPageLoading = true;
      void photosSearch({ albumId: album.id, withArchived: true, cursor: contentCursor }, { signal: ac.signal }).then(({ assets, nextCursor: cursor }) => {
        if (mySeq !== contentSeq) return;
        contentHits = contentHits.concat(assets);
        contentCursor = cursor;
        renderAlbumContent();
      }).catch((err: unknown) => {
        if (mySeq !== contentSeq) return;
        // The refusal replaces the content surface; the continuation offer
        // goes with it. Retry re-runs the head load — never a stale
        // continuation (the mediaApp relist posture).
        contentMore.hidden = true;
        content.replaceChildren(photosFailureOrRefusal(err, album.id, viewRecovery(ctx, () => void loadContent())));
      }).finally(() => {
        if (mySeq === contentSeq) contentPageLoading = false;
      });
    }
    contentMore.addEventListener("click", () => loadMoreContent());

    /** The share panel is a SECONDARY surface: its failure renders INTO
     * shareControls (retry re-runs the panel read alone) and never
     * reaches loadContent's catch — a rejected /share-users read must not
     * wipe the album grid and members already rendered (naslo-3vfv ③). */
    async function loadShareCandidatesSafely(): Promise<void> {
      try {
        await loadShareCandidates();
      } catch (err: unknown) {
        shareControls.replaceChildren(
          photosFailureOrRefusal(err, `${album.id}-share-users`, viewRecovery(ctx, () => void loadShareCandidatesSafely())),
        );
      }
    }

    function addAssetRow(asset: PhotosAssetView): HTMLElement {
      const row = el("div", { class: "photos-list-row", "data-testid": `photos-album-add-candidate-${asset.id}` });
      row.append(flatAssetGrid([asset], (id) => ctx.openAsset(id, [asset]), `candidate-${asset.id}`));
      const label = el("span", { class: "photos-list-title" }, asset.originalFileName ?? asset.id);
      const add = el("button", { type: "button", class: "photos-button", "data-testid": `photos-album-add-${asset.id}`, "data-i18n": "photos.albums.addAsset" }, t("photos.albums.addAsset"));
      add.addEventListener("click", () => {
        void photosAddAlbumAssets(album.id, [asset.id]).then(({ results }) => {
          showAssetResults(results);
          void loadContent();
        }).catch((err: unknown) => notify(formatRefusal(photosErrorCode(err), photosErrorMessage(err)), { kind: "error" }));
      });
      row.append(label, add);
      return row;
    }

    function albumAssetGrid(assets: readonly PhotosAssetView[], current: PhotosAlbumView, suffix: string): HTMLElement {
      const grid = el("div", { class: "photos-grid", "data-testid": `photos-grid-${suffix}` });
      for (const asset of assets) {
        const item = el("div", { class: "photos-album-grid-item" });
        const cell = el("button", { type: "button", class: "photos-cell", "data-testid": `photos-cell-${asset.id}`, "aria-label": asset.originalFileName ?? asset.id });
        const img = document.createElement("img");
        img.loading = "lazy";
        // naslo-6xx.30: c=<thumbhash> cache key rides along when the
        // search-projection asset carries the word (absent = honest).
        img.src = photosThumbnailUrl(asset.id, "thumbnail", asset.thumbhash);
        img.alt = "";
        cell.append(img);
        cell.addEventListener("click", () => ctx.openAsset(asset.id, assets));
        item.append(cell);
        if (current.canManageSharing === true) {
          const remove = el("button", { type: "button", class: "photos-button photos-button-danger", "data-testid": `photos-album-remove-${asset.id}`, "data-i18n": "photos.albums.removeAsset" }, t("photos.albums.removeAsset"));
          remove.addEventListener("click", () => {
            void photosRemoveAlbumAssets(album.id, [asset.id]).then(({ results }) => {
              showAssetResults(results);
              void loadContent();
            }).catch((err: unknown) => notify(formatRefusal(photosErrorCode(err), photosErrorMessage(err)), { kind: "error" }));
          });
          item.append(remove);
        }
        grid.append(item);
      }
      return grid;
    }

    function renderMembers(current: PhotosAlbumView): void {
      const members = current.members ?? [];
      if (members.length === 0) {
        membersBox.replaceChildren(emptyNote(`${album.id}-members`));
        return;
      }
      membersBox.replaceChildren(...members.map((member) => {
        const row = el("div", { class: "photos-list-row", "data-testid": `photos-album-member-${member.userId}` });
        row.append(el("span", { class: "photos-list-title" }, member.name), el("span", { class: "photos-list-meta" }, roleLabel(member.role)));
        if (current.canManageSharing === true && member.role !== "owner") {
          const remove = el("button", { type: "button", class: "photos-button photos-button-danger", "data-testid": `photos-album-unshare-${member.userId}`, "data-i18n": "photos.albums.unshare" }, t("photos.albums.unshare"));
          remove.addEventListener("click", () => {
            void photosUnshareAlbum(album.id, member.userId).then(() => void loadContent()).catch((err: unknown) => notify(formatRefusal(photosErrorCode(err), photosErrorMessage(err)), { kind: "error" }));
          });
          row.append(remove);
        }
        return row;
      }));
    }

    async function loadShareCandidates(): Promise<void> {
      const { users } = await photosAlbumShareUsers(album.id);
      shareControls.replaceChildren();
      if (users.length === 0) {
        shareControls.append(emptyNote(`${album.id}-share-users`));
        return;
      }
      const userSelect = el("select", { class: "photos-input", "data-testid": `photos-album-share-user-${album.id}` });
      for (const user of users) userSelect.append(el("option", { value: user.id }, user.name));
      const roleSelect = el("select", { class: "photos-input", "data-testid": `photos-album-share-role-${album.id}` });
      roleSelect.append(el("option", { value: "viewer" }, t("photos.albums.role.viewer")), el("option", { value: "editor" }, t("photos.albums.role.editor")));
      const share = el("button", { type: "button", class: "photos-button", "data-testid": `photos-album-share-${album.id}`, "data-i18n": "photos.albums.share" }, t("photos.albums.share"));
      share.addEventListener("click", () => {
        void photosShareAlbum(album.id, userSelect.value, roleSelect.value as "editor" | "viewer").then(() => void loadContent()).catch((err: unknown) => notify(formatRefusal(photosErrorCode(err), photosErrorMessage(err)), { kind: "error" }));
      });
      shareControls.append(formRow("photos.albums.shareUser", userSelect), formRow("photos.albums.shareRole", roleSelect), share);
    }

    function showAssetResults(results: readonly { assetId: string; status: string }[]): void {
      // §I.3 (naslo-3vfv ②): the toast is the glanceable face — localized
      // six-state counts only; the per-asset internal ids + raw wire
      // statuses move to the in-place fold (kept queryable, never
      // dropped, never masked). An unknown status word renders verbatim
      // in both faces.
      const counts = new Map<string, number>();
      for (const result of results) {
        const label = assetResultStatusLabel(result.status);
        counts.set(label, (counts.get(label) ?? 0) + 1);
      }
      const summary = [...counts].map(([label, n]) => `${label} ×${String(n)}`).join(" · ");
      notify(`${t("photos.albums.assetResult.summary")} ${summary}`, { kind: "info" });
      const fold = el("details", { class: "photos-asset-result-details" });
      fold.append(
        el("summary", {}, t("photos.albums.assetResult.details")),
        ...results.map((result) => el("div", {
          class: "photos-list-meta",
          "data-testid": `photos-asset-result-${result.assetId}`,
          "data-status": result.status,
        }, `${result.assetId}: ${assetResultStatusLabel(result.status)}`)),
      );
      resultDetails.replaceChildren(fold);
    }

    void loadContent();
  }

  void refresh();
}

function albumMeta(album: PhotosAlbumView): string {
  // Product data composed verbatim: counts are numbers, owner name is
  // the server's string; shared is the wire fact, not an interpretation.
  const parts = [String(album.assetCount)];
  if (album.ownerName !== undefined && album.ownerName !== "") parts.push(album.ownerName);
  if (album.shared) parts.push(t("photos.albums.shared"));
  return parts.join(" · ");
}

/* --------------------------------------------------------------------- */
/* Search                                                                */
/* --------------------------------------------------------------------- */

export function renderSearchView(container: HTMLElement, ctx: ViewContext): void {
  const suffix = `search-${ctx.winId}`;
  const termInput = el("input", { type: "text", class: "photos-input", "data-testid": `photos-search-term-${ctx.winId}` });
  const typeSelect = el("select", { class: "photos-input", "data-testid": `photos-search-type-${ctx.winId}` });
  const typeOptions: readonly [CatalogKey, string][] = [
    ["photos.search.typeAny", ""],
    ["photos.search.typeImage", "IMAGE"],
    ["photos.search.typeVideo", "VIDEO"],
  ];
  for (const [labelKey, value] of typeOptions) {
    const opt = el("option", { value }, t(labelKey));
    typeSelect.append(opt);
  }
  const submit = el("button", {
    type: "button",
    class: "photos-button",
    "data-testid": `photos-search-submit-${ctx.winId}`,
    "data-i18n": "photos.search.submit",
  }, t("photos.search.submit"));
  const form = el("div", { class: "photos-form photos-form-card" });
  form.append(formRow("photos.search.termLabel", termInput), formRow("photos.search.typeLabel", typeSelect), submit);
  const results = el("div", { class: "photos-content", "data-testid": `photos-search-results-${ctx.winId}` });
  const moreBtn = el("button", {
    type: "button",
    class: "photos-button",
    "data-testid": `photos-search-more-${ctx.winId}`,
    "data-i18n": "photos.search.loadMore",
    hidden: "true",
  }, t("photos.search.loadMore"));
  container.append(form, results, moreBtn);

  /** The accumulated hits of the CURRENT search session plus the
   * upstream continuation word (naslo-6xx.38). nextCursor === undefined
   * = end of pages — including the smart search face, which answers a
   * single page upstream and never offers a continuation (honest
   * absence: no button, no invented "there is more"). */
  let hits: PhotosAssetView[] = [];
  let nextCursor: string | undefined = undefined;

  /** One search execution (kept named so the nine-state retry entry can
   * re-run the SAME filter). seq+abort per the mediaApp searchView
   * discipline (naslo-6xx.28): a superseded search aborts its request at
   * the transport and its late answer can never overwrite the newer
   * results. Load-more rides the SAME guard (naslo-6xx.38): a newer
   * search during pagination aborts the in-flight page and its late
   * answer writes nothing. */
  let seq = 0;
  let abort: AbortController | null = null;
  let loadingPage = false;
  let lastFilter: PhotosSearchFilter | null = null;

  function renderGrid(): void {
    moreBtn.hidden = nextCursor === undefined || nextCursor === "" || hits.length === 0;
    results.replaceChildren(hits.length === 0 ? emptyNote(suffix) : flatAssetGrid(hits, (id) => ctx.openAsset(id, hits), suffix));
  }

  /** The shared in-place failure face: retry re-runs the whole search
   * from the head (never a stale continuation, mediaApp relist posture).
   * The refusal replaces the results surface, so the continuation offer
   * goes with it. */
  function renderFailure(err: unknown): void {
    results.replaceChildren(photosFailureOrRefusal(err, suffix, viewRecovery(ctx, () => {
      if (lastFilter !== null) runSearch(lastFilter);
    })));
    moreBtn.hidden = true;
  }

  function runSearch(filter: PhotosSearchFilter): void {
    lastFilter = filter;
    const mySeq = ++seq;
    abort?.abort();
    loadingPage = false;
    const ac = new AbortController();
    abort = ac;
    void photosSearch(filter, { signal: ac.signal }).then(({ assets, nextCursor: cursor }) => {
      if (mySeq !== seq) return;
      hits = assets;
      nextCursor = cursor;
      renderGrid();
    }).catch((err: unknown) => {
      if (mySeq !== seq) return;
      renderFailure(err);
    });
  }

  /** Load-more (mediaApp browserView posture): the continuation request
   * re-runs the SAME filter with the cursor word and APPENDS to the
   * accumulated hits. It joins the seq+abort guard — a newer search (or
   * a newer page) supersedes it, aborts it at the transport, and its
   * late answer writes nothing. */
  function loadMore(): void {
    if (loadingPage || lastFilter === null || nextCursor === undefined || nextCursor === "") return;
    const mySeq = ++seq;
    abort?.abort();
    const ac = new AbortController();
    abort = ac;
    loadingPage = true;
    void photosSearch({ ...lastFilter, cursor: nextCursor }, { signal: ac.signal }).then(({ assets, nextCursor: cursor }) => {
      if (mySeq !== seq) return;
      hits = hits.concat(assets);
      nextCursor = cursor;
      renderGrid();
    }).catch((err: unknown) => {
      if (mySeq !== seq) return;
      renderFailure(err);
    }).finally(() => {
      if (mySeq === seq) loadingPage = false;
    });
  }

  moreBtn.addEventListener("click", () => loadMore());

  submit.addEventListener("click", () => {
    // The server owns criterion validation (an empty filter is a typed
    // 422): send what the user gave, render the verdict verbatim.
    const type = typeSelect.value;
    runSearch({
      ...(termInput.value !== "" ? { term: termInput.value } : {}),
      ...(type !== "" ? { type } : {}),
    });
  });
}

/* --------------------------------------------------------------------- */
/* People                                                                */
/* --------------------------------------------------------------------- */

export function renderPeopleView(container: HTMLElement, ctx: ViewContext): void {
  const suffix = `people-${ctx.winId}`;
  const listBox = el("div", { class: "photos-list", "data-testid": `photos-people-list-${suffix}` });
  container.append(listBox);

  async function loadPeople(): Promise<void> {
    listBox.replaceChildren(loadingNote(suffix));
    try {
      const { people } = await photosPeople();
      if (people.length === 0) {
        // naslo-9o28c: the empty state names its subject (people).
        listBox.replaceChildren(contextEmpty(suffix, "photos.people.empty"));
        return;
      }
      listBox.replaceChildren(...people.map((p) => {
        const row = el("div", { class: "photos-list-row", "data-testid": `photos-person-${p.id}` });
        const name = el("span", { class: "photos-list-title" }, p.name);
        const meta = el("span", { class: "photos-list-meta" }, String(p.assetCount));
        const openBtn = el("button", {
          type: "button",
          class: "photos-button",
          "data-testid": `photos-person-open-${p.id}`,
          "data-i18n": "photos.people.open",
        }, t("photos.people.open"));
        const results = el("div", { class: "photos-content" });
        /** One person-search execution (named so the nine-state retry
         * entry re-runs the SAME query). seq+abort (naslo-6xx.28): the
         * same person clicked again supersedes the in-flight search and
         * its late answer writes nothing. */
        let personSeq = 0;
        let personAbort: AbortController | null = null;
        function runPersonSearch(): void {
          const mySeq = ++personSeq;
          personAbort?.abort();
          const ac = new AbortController();
          personAbort = ac;
          void photosSearch({ personId: p.id }, { signal: ac.signal }).then(({ assets }) => {
            if (mySeq !== personSeq) return;
            results.replaceChildren(
              assets.length === 0 ? emptyNote(p.id) : flatAssetGrid(assets, (id) => ctx.openAsset(id, assets), p.id),
            );
          }).catch((err: unknown) => {
            if (mySeq !== personSeq) return;
            results.replaceChildren(photosFailureOrRefusal(err, p.id, viewRecovery(ctx, runPersonSearch)));
          });
        }
        openBtn.addEventListener("click", runPersonSearch);
        row.append(name, meta, openBtn);
        const wrap = el("div", { class: "photos-list-group" });
        wrap.append(row, results);
        return wrap;
      }));
    } catch (err: unknown) {
      listBox.replaceChildren(photosFailureOrRefusal(err, suffix, viewRecovery(ctx, () => void loadPeople())));
    }
  }
  void loadPeople();
}

/* --------------------------------------------------------------------- */
/* Memories                                                              */
/* --------------------------------------------------------------------- */

export function renderMemoriesView(container: HTMLElement, ctx: ViewContext): void {
  const suffix = `memories-${ctx.winId}`;
  const listBox = el("div", { class: "photos-list", "data-testid": `photos-memories-list-${suffix}` });
  container.append(listBox);

  async function loadMemories(): Promise<void> {
    listBox.replaceChildren(loadingNote(suffix));
    try {
      const { memories } = await photosMemories();
      if (memories.length === 0) {
        // naslo-9o28c: the empty state names its subject (memories).
        listBox.replaceChildren(contextEmpty(suffix, "photos.memories.empty"));
        return;
      }
      listBox.replaceChildren(...memories.map((m) => {
        const row = el("div", { class: "photos-list-row", "data-testid": `photos-memory-${m.id}` });
        const title = el("span", { class: "photos-list-title" }, m.title ?? m.id);
        const meta = el("span", { class: "photos-list-meta" }, String(m.assets.length));
        const openBtn = el("button", {
          type: "button",
          class: "photos-button",
          "data-testid": `photos-memory-open-${m.id}`,
          "data-i18n": "photos.memories.open",
        }, t("photos.memories.open"));
        openBtn.addEventListener("click", () => {
          if (m.assets.length > 0) ctx.openAsset(m.assets[0]?.id ?? "", m.assets);
        });
        row.append(title, meta, openBtn);
        return row;
      }));
    } catch (err: unknown) {
      listBox.replaceChildren(photosFailureOrRefusal(err, suffix, viewRecovery(ctx, () => void loadMemories())));
    }
  }
  void loadMemories();
}

/* --------------------------------------------------------------------- */
/* Map                                                                   */
/* --------------------------------------------------------------------- */

export function renderMapView(container: HTMLElement, ctx: ViewContext): void {
  const suffix = `map-${ctx.winId}`;
  container.append(scopeNote("photos.map.scope", suffix));
  const listBox = el("div", { class: "photos-list", "data-testid": `photos-map-list-${suffix}` });
  container.append(listBox);

  async function loadMap(): Promise<void> {
    listBox.replaceChildren(loadingNote(suffix));
    try {
      const { markers } = await photosMap();
      if (markers.length === 0) {
        // naslo-9o28c: the empty state names its subject (geotagged photos).
        listBox.replaceChildren(contextEmpty(suffix, "photos.map.empty"));
        return;
      }
      // Group by the projected city fact (no city → the no-city label;
      // coordinates render verbatim as product data).
      const groups = new Map<string, typeof markers>();
      for (const m of markers) {
        const key = m.city ?? "";
        const list = groups.get(key) ?? [];
        list.push(m);
        groups.set(key, list);
      }
      const sections: HTMLElement[] = [];
      for (const [city, list] of groups) {
        const head = el("h3", { class: "photos-detail-title" }, city === "" ? t("photos.map.noCity") : city);
        const coords = list.map((m) => `${String(m.lat)},${String(m.lng)}`).join(" · ");
        const coordLine = el("p", { class: "photos-list-meta" }, coords);
        const grid = flatAssetGrid(list.map((m) => ({ id: m.assetId })), (id) => ctx.openAsset(id, list.map((x) => ({ id: x.assetId }))), city || "nocity");
        const section = el("div", { class: "photos-list-group" });
        section.append(head, coordLine, grid);
        sections.push(section);
      }
      listBox.replaceChildren(...sections);
    } catch (err: unknown) {
      listBox.replaceChildren(photosFailureOrRefusal(err, suffix, viewRecovery(ctx, () => void loadMap())));
    }
  }
  void loadMap();
}

/* --------------------------------------------------------------------- */
/* External Libraries (§6.12)                                            */
/* --------------------------------------------------------------------- */

export function renderLibrariesView(container: HTMLElement, ctx: ViewContext): void {
  const suffix = `libraries-${ctx.winId}`;
  container.append(scopeNote("photos.libraries.scope", suffix));
  // naslo-ecpcn ②:库管理动词(建库/扫描/删除)在服务端恒为管理门,非管理
  // 主体的按钮点下去只有 403——按角色裁剪(mediaApp adminVisible 同款
  // fail-closed);只读事实列表保留。
  const canManage = ctx.adminVisible;

  // Create form: owner is server-derived from the session's §6.9 stable
  // mapping (naslo-6xx.33 — cross-principal library creation is refused
  // by design); the form sends the Shared Folder stable id only (§6.2.2;
  // a raw path is a server-side 422 by contract — the form never sends
  // one).
  const nameInput = el("input", { type: "text", class: "photos-input", "data-testid": `photos-library-name-${ctx.winId}` });
  const folderInput = el("input", { type: "text", class: "photos-input", "data-testid": `photos-library-folder-${ctx.winId}` });
  const exclInput = el("input", { type: "text", class: "photos-input", "data-testid": `photos-library-excl-${ctx.winId}` });
  const createBtn = el("button", {
    type: "button",
    class: "photos-button",
    "data-testid": `photos-library-create-${ctx.winId}`,
    "data-i18n": "photos.libraries.create",
  }, t("photos.libraries.create"));
  if (canManage) {
    const form = el("div", { class: "photos-form photos-form-card" });
    form.append(
      formRow("photos.libraries.nameLabel", nameInput),
      formRow("photos.libraries.folderLabel", folderInput),
      formRow("photos.libraries.exclLabel", exclInput),
      createBtn,
    );
    container.append(form);
  }

  const listBox = el("div", { class: "photos-list", "data-testid": `photos-libraries-list-${suffix}` });
  container.append(listBox);
  const acceptedScans = new Set<string>();
  const pendingScans = new Set<string>();

  createBtn.addEventListener("click", () => {
    const patterns = exclInput.value.split(",").map((p) => p.trim()).filter((p) => p !== "");
    void photosCreateLibrary({
      name: nameInput.value,
      folderId: folderInput.value,
      ...(patterns.length > 0 ? { exclusionPatterns: patterns } : {}),
    }).then(() => {
      nameInput.value = "";
      folderInput.value = "";
      exclInput.value = "";
      void refresh();
    }).catch((err: unknown) => {
      notify(formatRefusal(photosErrorCode(err), photosErrorMessage(err)), { kind: "error" });
    });
  });

  async function refresh(): Promise<void> {
    listBox.replaceChildren(loadingNote(suffix));
    try {
      const { libraries } = await photosLibraries();
      if (libraries.length === 0) {
        listBox.replaceChildren(emptyNote(suffix));
        return;
      }
      listBox.replaceChildren(...libraries.map((lib) => libraryRow(lib)));
    } catch (err: unknown) {
      // Nine-state word → reason + recovery entry (library_unavailable is
      // exactly this view's subject); no word → the plain verbatim
      // refusal (无吞态, naslo-6xx.10).
      listBox.replaceChildren(photosFailureOrRefusal(err, suffix, viewRecovery(ctx, () => void refresh())));
    }
  }

  function libraryRow(lib: PhotosLibraryView): HTMLElement {
    const wrap = el("div", { class: "photos-list-group", "data-testid": `photos-library-${lib.id}` });
    const row = el("div", { class: "photos-list-row" });
    const title = el("span", { class: "photos-list-title" }, lib.name);
    const scanBtn = el("button", {
      type: "button",
      class: "photos-button",
      "data-testid": `photos-library-scan-${lib.id}`,
      "data-i18n": "photos.libraries.scan",
    }, t("photos.libraries.scan"));
    const delBtn = el("button", {
      type: "button",
      class: "photos-button photos-button-danger",
      "data-testid": `photos-library-delete-${lib.id}`,
      "data-i18n": "photos.libraries.delete",
    }, t("photos.libraries.delete"));
    row.append(title);
    if (canManage) row.append(scanBtn, delBtn);

    // Observable facts, verbatim (§6.12): paths, exclusion rules, owner,
    // count. The owner is an Immich user — unrelated to file ACLs.
    const facts = el("p", { class: "photos-list-meta" });
    const lines = [
      `owner ${lib.ownerId}`,
      String(lib.assetCount),
      ...lib.importPaths,
      ...(lib.exclusionPatterns ?? []),
    ];
    facts.textContent = lines.join(" · ");
    const scanState = el("div", { class: "photos-list-meta", "data-testid": `photos-library-scanstate-${lib.id}` });
    if (acceptedScans.has(lib.id)) scanState.textContent = t("photos.libraries.scanAccepted");
    scanBtn.disabled = acceptedScans.has(lib.id) || pendingScans.has(lib.id);

    /** Immich returns only an accepted queue acknowledgement, not running
     * or idle observation. Keep the button disabled for this view lifetime
     * so another click cannot enqueue a duplicate while state is unknown. */
    function runScan(): void {
      if (acceptedScans.has(lib.id) || pendingScans.has(lib.id)) return;
      pendingScans.add(lib.id);
      scanBtn.disabled = true;
      void photosScanLibrary(lib.id).then((st: PhotosScanState) => {
        pendingScans.delete(lib.id);
        if (st.status === "accepted") acceptedScans.add(lib.id);
        scanBtn.disabled = acceptedScans.has(lib.id);
        scanState.replaceChildren(document.createTextNode(scanStateText(st)));
      }).catch((err: unknown) => {
        pendingScans.delete(lib.id);
        scanBtn.disabled = false;
        // The scan endpoint only acknowledges queue acceptance and has no
        // per-library status read. An operation_uncertain warning therefore
        // stays visible without a recovery button; do not enqueue again.
        scanState.replaceChildren(photosFailureOrRefusal(err, `scan-${lib.id}`, viewRecovery(ctx, runScan)));
      });
    }

    scanBtn.addEventListener("click", runScan);
    delBtn.addEventListener("click", () => {
      void confirmDialog({
        tier: "strong",
        titleKey: "confirm.strong.title",
        message: t("photos.libraries.deletePrompt"),
        resourceName: lib.name,
      }).then((ok) => {
        if (!ok) return;
        void photosDeleteLibrary(lib.id).then(() => void refresh()).catch((err: unknown) => {
          notify(formatRefusal(photosErrorCode(err), photosErrorMessage(err)), { kind: "error" });
        });
      });
    });

    wrap.append(row, facts, scanState);
    return wrap;
  }

  void refresh();
}

function scanStateText(st: PhotosScanState): string {
  if (st.status === "accepted") {
    return t("photos.libraries.scanAccepted");
  }
  if (st.status === "running") return t("photos.libraries.scanRunning");
  return t("photos.libraries.scanIdle");
}
