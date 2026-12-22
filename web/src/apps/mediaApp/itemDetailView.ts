/*
 * Item Detail view (§5.10): one item's metadata + user-data actions.
 *
 * Wire facts (api/media.ts pins): GET /api/media/items/{id} — the DETAIL
 * face is where the optional streams projection rides (consumed by the
 * player's track pickers); the toggle actions POST/DELETE favorite|played
 * and the RESPONSE body is the authoritative state ({id,isFavorite}|
 * {id,played}) — the button state updates from the server's answer, never
 * from the request's intent (三态纪律: a refusal leaves the state
 * untouched and renders verbatim).
 *
 * Play affordances: a leaf (isFolder=false) offers Play; when the wire
 * carries a resume position (playbackPositionTicks > 0) the detail offers
 * BOTH "Resume" (start at the server's position) and "Start over"
 * (startTimeTicks=0) — the resume source of truth is the server's
 * UserData projection (§5.9), never a client-side memory. A folder offers
 * Open (drill into children).
 *
 * Phase-2 consumption (naslo-6xx.6.2):
 *  - Add to playlist: the picker lists the session user's playlists
 *    (GET /api/media/items?types=Playlist&recursive=true — the upstream
 *    IncludeItemTypes vocabulary) and the PICK COMMITS IMMEDIATELY
 *    (§11.1 简单设置即时提交; POST .../playlists/{id}/items {itemIds} →
 *    204, the server verifies presence by read-back, playlist.go). A
 *    successful read with zero playlists renders the hint — a FAILED read
 *    renders its refusal verbatim instead, never the hint (诚实降级).
 *  - Add to collection: the same picker shape over the user's BoxSets
 *    (types=BoxSet) and the collection add verb (POST
 *    .../collections/{id}/items — also read-back-verified server-side).
 *  - Download: POST /api/media/items/{id}/download → MediaDownloadPlan;
 *    the plan's resourceUrl (a ticket route, §5.8) is handed to the
 *    browser verbatim via an <a download> click. Button visibility is NOT
 *    authorization — an upstream refusal at the byte fetch is the
 *    browser's surface; a prepare refusal renders verbatim here.
 *  - Version selection (naslo-w2uw): multi-version items (the detail
 *    wire's mediaSources inventory, >1 source) render a version picker;
 *    a pick navigates to the player with the picked mediaSourceId and the
 *    server's resume position. An upstream answer lacking the picked
 *    source is a typed refusal in the player — never a silent fallback
 *    to the default-order source (integration face pin, playback_test.go).
 *  - Shows family (naslo-6xx.35):
 *    - Similar row over GET /api/media/items/{id}/similar (page length is
 *      pinned server-side; cards reuse the shared grid; a refusal renders
 *      in place without taking the detail down);
 *    - Season/episode structure for Series (GET .../seasons — each season
 *      renders its episode count / unplayed count / progress verbatim off
 *      the childCount/unplayedItemCount/playedPercentage projections) and
 *      Season details (episodes read directly). Opening a season lazily
 *      fetches ITS episodes (?seasonId= on the wire); an episode click
 *      plays it at the server's resume position (UserData, §5.9).
 */
import { t, languageStore } from "../../i18n.ts";
import { el } from "../../ui/dom.ts";
import { notify } from "../../ui/notify.ts";
import {
  addMediaCollectionItems,
  addMediaPlaylistItems,
  downloadMediaItem,
  fetchMediaEpisodes,
  fetchMediaItem,
  fetchMediaItems,
  fetchMediaSeasons,
  fetchMediaSimilar,
  setMediaFavorite,
  setMediaPlayed,
  type MediaItem,
  type MediaSource,
} from "../../api/media.ts";
import { showMediaFailureOrRefusalLayered, openAdminSurface, type MediaFailureRecovery } from "./errorStates.ts";
import { formatRuntimeTicks } from "./format.ts";
import { scaledMediaImageURL } from "./image.ts";
import { skeleton } from "../../ui/skeleton.ts";
import { createItemGrid } from "./itemGrid.ts";
import type { MediaViewContext } from "./mediaApp.ts";
// Season open/close mechanics (naslo-3zgw): a single-open @zag-js/accordion
// machine owns the season rows' expanded-state aria and the one-open-at-a-time
// rule; rows keep their classes, data-testids and lazy episode loads.
import * as accordion from "@zag-js/accordion";
import { normalizeProps, VanillaMachine, spreadProps } from "@zag-js/vanilla";

export interface ItemDetailHandle {
  teardown: () => void;
}

/** Per-view machine ids (unique across views; element lookups and the
 * accordion scope key on them). */
let seasonsSeq = 0;

/** Hands a resource ticket route to the browser's download pipeline (an
 * <a download> click — same-origin, session cookie rides, Content-
 * Disposition names the file; gateway.go:281 passes it through). Exported
 * for tests (jsdom has no download pipeline). */
export function triggerBrowserDownload(resourceUrl: string): void {
  const a = el("a", { href: resourceUrl, download: "" });
  document.body.append(a);
  a.click();
  a.remove();
}

export function renderItemDetailView(ctx: MediaViewContext, itemId: string): ItemDetailHandle {
  const { winId, content, navigate } = ctx;

  const loading = skeleton(`media-detail-loading-${winId}`, { labelKey: "media.list.loading" });
  loading.hidden = true;
  // The failure slot keeps the hidden contract; its face is either the
  // layered naslo-refusal box (plain refusals — the verbatim alert line
  // keeps the media-detail-error testid) or the nine-state media-error
  // paragraph (errorStates.ts) — media.css dresses both.
  const errorSlot = el("div", {
    class: "media-error-slot",
    hidden: "true",
  });
  const body = el("div", { class: "media-detail", "data-testid": `media-detail-${winId}` });
  content.append(loading, errorSlot, body);

  let item: MediaItem | null = null;
  let playlists: MediaItem[] = [];
  let playlistsRead = false;
  let userCollections: MediaItem[] = [];
  let collectionsRead = false;
  // Shows family state (naslo-6xx.35): null = the read is in flight or
  // failed (the block then renders nothing but its own error surface);
  // [] = a successful read with zero rows (block stays hidden).
  let similarItems: MediaItem[] | null = null;
  let seasons: MediaItem[] | null = null;
  /** Lazily-fetched episode lists per season (Season details key ""). */
  const episodesBySeason = new Map<string, MediaItem[]>();
  let openSeason = "";

  // --- seasons accordion machine (naslo-3zgw) ----------------------------
  // Single-open, collapsible-to-none: exactly the old openSeason string
  // semantics. The machine owns the rows' expanded-state aria and the toggle
  // clicks; this view keeps the lazy episode fetch + render on top of its
  // onValueChange. The persistent box below is created once and
  // re-appended by render() (the seasonsError precedent).
  const seasonsN = ++seasonsSeq;
  const seasonsBox = el("div", {
    class: "media-detail-seasons",
    "data-testid": `media-detail-seasons-${winId}`,
  });
  seasonsBox.id = `naslo-media-seasons-${seasonsN}`;
  const seasonsMachine = new VanillaMachine(accordion.machine, {
    id: `naslo-media-seasons-${seasonsN}`,
    ids: { root: `naslo-media-seasons-${seasonsN}` },
    multiple: false,
    collapsible: true,
    onValueChange(details) {
      const next = details.value[0] ?? "";
      if (next === openSeason) return;
      openSeason = next;
      // Opening a season lazily fetches ITS episodes (unchanged contract).
      if (next !== "" && !episodesBySeason.has(next)) void loadEpisodes(next);
      render();
    },
  });
  seasonsMachine.start();
  let seq = 0;
  let abort: AbortController | null = null;
  /** Pending gates for the user-data toggles (naslo-6xx.28): while a
   * toggle is on the wire its button is disabled, so a double-click
   * converges to ONE request. render() seeds the disabled state too, so
   * a mid-flight re-render (pickers landing) keeps the gate visible. */
  let favoritePending = false;
  let playedPending = false;

  // Shows family block-local refusal surfaces (naslo-6xx.35): created
  // once and re-appended by render() — the layered helper writes into the
  // live slot, so a re-render never orphans a rendered refusal. The
  // verbatim alert line keeps each slot's original testid (naslo-0wfp).
  const similarError = el("div", {
    class: "media-error-slot",
    hidden: "true",
  });
  const seasonsError = el("div", {
    class: "media-error-slot",
    hidden: "true",
  });

  /** Reflects the pending gates on whichever action buttons are live in
   * the DOM right now (render() replaces the row on adopt). */
  function syncToggleDisabled(): void {
    const fav = document.querySelector<HTMLButtonElement>(`[data-testid="media-detail-favorite-${winId}"]`);
    if (fav !== null) fav.disabled = favoritePending;
    const played = document.querySelector<HTMLButtonElement>(`[data-testid="media-detail-played-${winId}"]`);
    if (played !== null) played.disabled = playedPending;
  }

  function metaLine(it: MediaItem): string {
    const parts: string[] = [it.type];
    if (it.year !== undefined) parts.push(String(it.year));
    const runtime = formatRuntimeTicks(it.runtimeTicks);
    if (runtime !== "") parts.push(runtime);
    if (it.container !== undefined && it.container !== "") parts.push(it.container);
    return parts.join(" · ");
  }

  /** One version option's label: the upstream version name is product
   * data (verbatim); container/id are the bare-projection fallback. */
  function versionLabel(src: MediaSource): string {
    if (src.name !== undefined && src.name !== "") return src.name;
    if (src.container !== undefined && src.container !== "") return src.container;
    return src.id;
  }

  /** The version picker for multi-version items (naslo-w2uw; rendered
   * only when the wire carries MORE than one source — a single version
   * has no choice to make, so the default face stays unchanged). A pick
   * STARTS PLAYBACK narrowed to that source: navigate to the player with
   * the picked mediaSourceId and the server's resume position (the
   * UserData projection is the resume source of truth, §5.9 — same
   * semantics as the Resume button). The player's every prepare of that
   * session narrows to the picked source; an upstream answer lacking it
   * is a typed refusal, never a silent fallback. */
  function renderVersionPicker(): HTMLElement | null {
    if (item === null || item.isFolder) return null;
    const sources = item.mediaSources ?? [];
    if (sources.length <= 1) return null;
    const select = el("select", {
      class: "media-select",
      "data-testid": `media-detail-version-${winId}`,
      "aria-label": t("media.item.version"),
    }) as HTMLSelectElement;
    for (const src of sources) {
      select.append(el("option", { value: src.id }, versionLabel(src)));
    }
    select.addEventListener("change", () => {
      const current = item;
      if (current === null || select.value === "") return;
      navigate({
        kind: "player",
        itemId: current.id,
        startTicks: current.playbackPositionTicks ?? 0,
        mediaSourceId: select.value,
      });
    });
    return select;
  }

  function renderBackdrop(it: MediaItem): HTMLElement {
    const hero = el("div", {
      class: "media-detail-backdrop",
      "data-testid": `media-detail-backdrop-${winId}`,
      "aria-hidden": "true",
    });
    hero.append(el("span", { class: "media-detail-backdrop-placeholder" }, "▤"));
    const ticketURL = it.backdropUrls?.find((candidate) => candidate !== "");
    if (scaledMediaImageURL(ticketURL, 1, 1) !== null) {
      const image = el("img", {
        class: "media-detail-backdrop-image",
        alt: "",
        loading: "lazy",
        decoding: "async",
        "data-testid": `media-detail-backdrop-image-${winId}`,
      }) as HTMLImageElement;
      image.addEventListener("error", () => {
        image.hidden = true;
        hero.dataset["imageUnavailable"] = "true";
      });
      hero.append(image);
      const load = (): void => {
        const rect = hero.getBoundingClientRect();
        const width = rect.width || Math.max(320, typeof window === "undefined" ? 1280 : window.innerWidth);
        const height = rect.height || width * 9 / 16;
        const imageURL = scaledMediaImageURL(ticketURL, width, height);
        if (imageURL !== null) image.src = imageURL;
      };
      if (typeof window.requestAnimationFrame === "function") window.requestAnimationFrame(load);
      else load();
    }
    return hero;
  }

  function render(): void {
    if (item === null) return;
    body.replaceChildren();

    body.append(renderBackdrop(item));
    body.append(el("h1", {
      class: "media-view-head",
      "data-testid": `media-detail-name-${winId}`,
    }, item.name));
    body.append(el("p", {
      class: "media-detail-meta",
      "data-testid": `media-detail-meta-${winId}`,
    }, metaLine(item)));

    const versionPicker = renderVersionPicker();
    if (versionPicker !== null) body.append(versionPicker);

    const actions = el("div", { class: "media-detail-actions", "data-testid": `media-detail-actions-${winId}` });

    if (!item.isFolder) {
      if ((item.playbackPositionTicks ?? 0) > 0) {
        const resumeBtn = el("button", {
          type: "button",
          class: "media-btn media-btn-primary",
          "data-testid": `media-detail-resume-${winId}`,
          "data-i18n": "media.item.resume",
        }, t("media.item.resume"));
        resumeBtn.addEventListener("click", () => {
          navigate({ kind: "player", itemId: item?.id ?? "", startTicks: item?.playbackPositionTicks ?? 0 });
        });
        actions.append(resumeBtn);

        const startOverBtn = el("button", {
          type: "button",
          class: "media-btn",
          "data-testid": `media-detail-startover-${winId}`,
          "data-i18n": "media.item.startOver",
        }, t("media.item.startOver"));
        startOverBtn.addEventListener("click", () => {
          navigate({ kind: "player", itemId: item?.id ?? "", startTicks: 0 });
        });
        actions.append(startOverBtn);
      } else {
        const playBtn = el("button", {
          type: "button",
          class: "media-btn media-btn-primary",
          "data-testid": `media-detail-play-${winId}`,
          "data-i18n": "media.item.play",
        }, t("media.item.play"));
        playBtn.addEventListener("click", () => {
          navigate({ kind: "player", itemId: item?.id ?? "", startTicks: 0 });
        });
        actions.append(playBtn);
      }
    } else {
      const openBtn = el("button", {
        type: "button",
        class: "media-btn media-btn-primary",
        "data-testid": `media-detail-open-${winId}`,
        "data-i18n": "media.item.open",
      }, t("media.item.open"));
      openBtn.addEventListener("click", () => {
        navigate({ kind: "folder", parentId: item?.id ?? "", name: item?.name ?? "" });
      });
      actions.append(openBtn);
    }

    const favLabel = item.isFavorite ? "media.item.unfavorite" : "media.item.favorite";
    const favBtn = el("button", {
      type: "button",
      class: "media-btn",
      "data-testid": `media-detail-favorite-${winId}`,
      "data-i18n": favLabel,
    }, t(favLabel));
    favBtn.disabled = favoritePending; // naslo-6xx.28 pending gate
    favBtn.addEventListener("click", () => void toggleFavorite());
    actions.append(favBtn);

    const playedLabel = item.played ? "media.item.markUnplayed" : "media.item.markPlayed";
    const playedBtn = el("button", {
      type: "button",
      class: "media-btn",
      "data-testid": `media-detail-played-${winId}`,
      "data-i18n": playedLabel,
    }, t(playedLabel));
    playedBtn.disabled = playedPending; // naslo-6xx.28 pending gate
    playedBtn.addEventListener("click", () => void togglePlayed());
    actions.append(playedBtn);

    if (!item.isFolder) {
      const downloadBtn = el("button", {
        type: "button",
        class: "media-btn",
        "data-testid": `media-detail-download-${winId}`,
        "data-i18n": "media.item.download",
      }, t("media.item.download"));
      downloadBtn.addEventListener("click", () => {
        const current = item;
        if (current === null) return;
        void (async () => {
          try {
            const plan = await downloadMediaItem(current.id);
            // The ticket route rides VERBATIM (§5.8); the browser owns the
            // byte fetch (Range, 206, Content-Disposition naming).
            triggerBrowserDownload(plan.resourceUrl);
            notify(t("media.item.download.started"), { kind: "info" });
          } catch (err: unknown) {
            showMediaFailureOrRefusalLayered(err, errorSlot, `media-detail-error-${winId}`, `detail-${winId}`, failureRecovery(), { notifyFailure: true });
            errorSlot.hidden = false;
          }
        })();
      });
      actions.append(downloadBtn);
    }

    body.append(actions);

    if (!item.isFolder) {
      body.append(renderPlaylistPicker());
      body.append(renderCollectionPicker());
    }

    // Shows family (naslo-6xx.35): the related-content row and the
    // season/episode structure ride below the actions, each an
    // independent read with its own in-place refusal surface.
    body.append(renderSimilarBlock());
    if (item.type === "Series" || item.type === "Season") {
      body.append(renderSeasonsBlock());
    }
  }

  /** The related-content row (similar): the shared grid over the server's
   * answer; zero items keep the block collapsed; a failed read renders
   * its refusal in place (never the empty state — 诚实降级). */
  function renderSimilarBlock(): HTMLElement {
    const box = el("div", {
      class: "media-detail-similar",
      "data-testid": `media-detail-similar-block-${winId}`,
    });
    const grid = createItemGrid(winId, "media-detail-similar", (similar) => {
      navigate({ kind: "item", itemId: similar.id });
    });
    box.append(similarError, grid.root);
    if (similarItems === null || similarItems.length === 0) {
      grid.root.hidden = true; // read in flight, failed, or honestly empty
      return box;
    }
    box.prepend(el("h2", {
      class: "media-row-head",
      "data-i18n": "media.detail.similar",
    }, t("media.detail.similar")));
    grid.setItems(similarItems);
    return box;
  }

  /** One season's row: name + the counts/progress projections verbatim
   * (childCount = episode count, unplayedItemCount = unplayed,
   * playedPercentage = progress bar and %) — upstream-absent words are
   * omitted, never invented. Clicking toggles the season open and lazily
   * fetches its episodes. */
  function renderSeasonRow(s: MediaItem, api: ReturnType<typeof accordion.connect>): HTMLElement {
    const row = el("button", {
      type: "button",
      class: "media-card media-card-library",
      "data-testid": `media-detail-season-${winId}-${s.id}`,
    });
    const poster = el("span", { class: "media-card-poster", "aria-hidden": "true" }, "▤");
    if (s.playedPercentage !== undefined && s.playedPercentage > 0) {
      const bar = el("span", { class: "media-card-progress" });
      const fill = el("span", { class: "media-card-progress-fill" });
      fill.style.width = `${Math.min(100, Math.max(0, s.playedPercentage))}%`;
      bar.append(fill);
      poster.append(bar);
    }
    row.append(poster, el("span", { class: "media-card-name" }, s.name));
    const meta: string[] = [];
    if (s.childCount !== undefined) {
      meta.push(t("media.season.episodes").replace("{count}", String(s.childCount)));
    }
    if (s.unplayedItemCount !== undefined) {
      meta.push(t("media.season.unplayed").replace("{count}", String(s.unplayedItemCount)));
    }
    if (s.playedPercentage !== undefined) meta.push(`${s.playedPercentage}%`);
    row.append(el("span", { class: "media-card-meta" }, meta.join(" · ")));
    // The expanded/collapsed aria, the content wiring and the toggle click
    // (onValueChange above drives the lazy load + re-render).
    spreadProps(row, api.getItemTriggerProps({ value: s.id }));
    return row;
  }

  /** The season/episode structure. A Series lists its seasons (episodes
   * lazy per season); a Season detail renders its own episode list
   * directly (no seasonId on the wire). A failed seasons read renders
   * its refusal in place — the detail itself is untouched. The box is
   * persistent (created once at view init, re-appended here) because it
   * anchors the accordion machine's scope. */
  function renderSeasonsBlock(): HTMLElement {
    const box = seasonsBox;
    box.replaceChildren();
    box.append(seasonsError);
    const current = item;
    if (current === null) return box;

    // A Season's own episodes (key "" = the whole season, no seasonId).
    if (current.type === "Season") {
      const own = episodesBySeason.get("");
      if (own !== undefined && own.length > 0) {
        const grid = createItemGrid(winId, "media-detail-episodes", (ep) => playEpisode(ep));
        grid.setItems(own);
        box.append(grid.root);
      }
      return box;
    }

    if (seasons === null) return box; // read in flight or failed
    if (seasons.length === 0) return box;
    box.append(el("h2", {
      class: "media-row-head",
      "data-i18n": "media.detail.seasons",
    }, t("media.detail.seasons")));
    const api = accordion.connect(seasonsMachine.service, normalizeProps);
    for (const s of seasons) {
      // One accordion item per season: the row (machine trigger) + a
      // transparent content wrapper carrying the machine's hidden
      // projection; the lazy episodes ride inside it, as before.
      const itemEl = el("div", {});
      const row = renderSeasonRow(s, api);
      const content = el("div", {});
      if (openSeason === s.id) {
        const eps = episodesBySeason.get(s.id);
        if (eps === undefined) {
          content.append(el("p", {
            class: "media-status",
            "data-testid": `media-detail-episodes-loading-${winId}-${s.id}`,
            "data-i18n": "media.list.loading",
          }, t("media.list.loading")));
        } else if (eps.length > 0) {
          const grid = createItemGrid(winId, `media-detail-episodes-${s.id}`, (ep) => playEpisode(ep));
          grid.setItems(eps);
          content.append(grid.root);
        } else {
          content.append(el("p", {
            class: "media-status",
            "data-testid": `media-detail-noepisodes-${winId}-${s.id}`,
            "data-i18n": "media.list.empty",
          }, t("media.list.empty")));
        }
      }
      itemEl.append(row, content);
      spreadProps(itemEl, api.getItemProps({ value: s.id }));
      spreadProps(content, api.getItemContentProps({ value: s.id }));
      box.append(itemEl);
    }
    return box;
  }

  /** An episode click plays it at the server's resume position (the
   * UserData projection is the resume source of truth, §5.9). */
  function playEpisode(ep: MediaItem): void {
    navigate({ kind: "player", itemId: ep.id, startTicks: ep.playbackPositionTicks ?? 0 });
  }

  /** The add-to-playlist picker: a successful playlists read with zero
   * rows renders the hint; a FAILED read renders its refusal verbatim
   * (never folded into the hint — 诚实降级). */
  function renderPlaylistPicker(): HTMLElement {
    const box = el("div", {
      class: "media-detail-playlist",
      "data-testid": `media-detail-playlist-${winId}`,
    });
    if (!playlistsRead) return box; // the read is still in flight
    if (playlists.length === 0) {
      box.append(el("span", {
        class: "media-status",
        "data-testid": `media-detail-noplaylists-${winId}`,
        "data-i18n": "media.item.noPlaylists",
      }, t("media.item.noPlaylists")));
      return box;
    }
    const select = el("select", {
      class: "media-select",
      "data-testid": `media-detail-add-to-playlist-${winId}`,
      "aria-label": t("media.item.addToPlaylist"),
    }) as HTMLSelectElement;
    select.append(el("option", {
      value: "",
      "data-i18n": "media.item.addToPlaylist",
    }, t("media.item.addToPlaylist")));
    for (const pl of playlists) {
      select.append(el("option", { value: pl.id }, pl.name)); // product data, verbatim
    }
    select.addEventListener("change", () => {
      const pid = select.value;
      select.value = ""; // the picker never holds a selection
      const current = item;
      if (pid === "" || current === null) return;
      void (async () => {
        try {
          // 204 = the server verified the entry's presence by read-back
          // (playlist.go AddPlaylistItems); the notify states that fact.
          await addMediaPlaylistItems(pid, [current.id]);
          notify(t("media.item.addedToPlaylist"), { kind: "info" });
        } catch (err: unknown) {
          showMediaFailureOrRefusalLayered(err, errorSlot, `media-detail-error-${winId}`, `detail-${winId}`, failureRecovery(), { notifyFailure: true });
          errorSlot.hidden = false;
        }
      })();
    });
    box.append(select);
    return box;
  }

  /** The add-to-collection picker: the playlist picker's twin over the
   * user's BoxSets and the collection add verb. */
  function renderCollectionPicker(): HTMLElement {
    const box = el("div", {
      class: "media-detail-playlist",
      "data-testid": `media-detail-collection-${winId}`,
    });
    if (!collectionsRead) return box; // the read is still in flight
    if (userCollections.length === 0) {
      box.append(el("span", {
        class: "media-status",
        "data-testid": `media-detail-nocollections-${winId}`,
        "data-i18n": "media.item.noCollections",
      }, t("media.item.noCollections")));
      return box;
    }
    const select = el("select", {
      class: "media-select",
      "data-testid": `media-detail-add-to-collection-${winId}`,
      "aria-label": t("media.item.addToCollection"),
    }) as HTMLSelectElement;
    select.append(el("option", {
      value: "",
      "data-i18n": "media.item.addToCollection",
    }, t("media.item.addToCollection")));
    for (const col of userCollections) {
      select.append(el("option", { value: col.id }, col.name)); // product data, verbatim
    }
    select.addEventListener("change", () => {
      const cid = select.value;
      select.value = ""; // the picker never holds a selection
      const current = item;
      if (cid === "" || current === null) return;
      void (async () => {
        try {
          // 204 = the server verified the entry's presence by read-back
          // through the ParentId browse face (playlist.go
          // AddCollectionItems); the notify states that fact.
          await addMediaCollectionItems(cid, [current.id]);
          notify(t("media.item.addedToCollection"), { kind: "info" });
        } catch (err: unknown) {
          showMediaFailureOrRefusalLayered(err, errorSlot, `media-detail-error-${winId}`, `detail-${winId}`, failureRecovery(), { notifyFailure: true });
          errorSlot.hidden = false;
        }
      })();
    });
    box.append(select);
    return box;
  }

  /** The shared recovery face for every refusal in this view: retry
   * re-observes (after an uncertain toggle the READ-BACK is the honest
   * recovery — three-state discipline); library_unavailable goes to the
   * in-app Libraries admin; mapping_missing to the administration
   * surface. */
  function failureRecovery(): MediaFailureRecovery {
    return {
      retry: () => void load(),
      openLibraries: () => navigate({ kind: "admin" }),
      openSettings: openAdminSurface,
    };
  }

  async function toggleFavorite(): Promise<void> {
    if (item === null || favoritePending) return; // naslo-6xx.28: one wire toggle at a time
    favoritePending = true;
    syncToggleDisabled();
    const target = item.isFavorite ? false : true;
    try {
      const state = await setMediaFavorite(item.id, target);
      // Server authoritative: adopt the response, not the request intent.
      if (item !== null) item = { ...item, isFavorite: state };
      render(); // label re-derives from the adopted state
    } catch (err: unknown) {
      showMediaFailureOrRefusalLayered(err, errorSlot, `media-detail-error-${winId}`, `detail-${winId}`, failureRecovery(), { notifyFailure: true });
      errorSlot.hidden = false;
    } finally {
      favoritePending = false;
      syncToggleDisabled();
    }
  }

  async function togglePlayed(): Promise<void> {
    if (item === null || playedPending) return; // naslo-6xx.28: one wire toggle at a time
    playedPending = true;
    syncToggleDisabled();
    const target = item.played ? false : true;
    try {
      const state = await setMediaPlayed(item.id, target);
      if (item !== null) item = { ...item, played: state };
      render(); // label re-derives from the adopted state
    } catch (err: unknown) {
      showMediaFailureOrRefusalLayered(err, errorSlot, `media-detail-error-${winId}`, `detail-${winId}`, failureRecovery(), { notifyFailure: true });
      errorSlot.hidden = false;
    } finally {
      playedPending = false;
      syncToggleDisabled();
    }
  }

  async function load(): Promise<void> {
    const mySeq = ++seq;
    abort?.abort();
    const ac = new AbortController();
    abort = ac;
    loading.hidden = false;
    errorSlot.hidden = true;
    try {
      const it = await fetchMediaItem(itemId, { signal: ac.signal });
      if (mySeq !== seq) return;
      item = it;
      render();
      loading.hidden = true;
      if (!it.isFolder) {
        void loadPlaylists(mySeq);
        void loadCollections(mySeq);
      }
      // Shows family (naslo-6xx.35): the related row rides every detail;
      // the season structure rides Series (lazy episodes) and Season
      // (direct episode list).
      void loadSimilar(mySeq);
      if (it.type === "Series") void loadSeasons(mySeq);
      if (it.type === "Season") void loadEpisodes("");
    } catch (err: unknown) {
      if (mySeq !== seq) return;
      showMediaFailureOrRefusalLayered(err, errorSlot, `media-detail-error-${winId}`, `detail-${winId}`, failureRecovery());
      errorSlot.hidden = false;
      loading.hidden = true;
    }
  }

  /** The related-content read (similar): independent of the detail — a
   * refusal fills the block-local box and the detail stays. */
  async function loadSimilar(mySeq: number): Promise<void> {
    try {
      const page = await fetchMediaSimilar(itemId);
      if (mySeq !== seq) return;
      similarItems = page.items;
      render();
    } catch (err: unknown) {
      if (mySeq !== seq) return;
      similarItems = null;
      showMediaFailureOrRefusalLayered(err, similarError, `media-detail-similar-error-${winId}`, `similar-${winId}`, failureRecovery());
      similarError.hidden = false;
      render();
    }
  }

  /** The seasons read for a Series (counts ride the projection). */
  async function loadSeasons(mySeq: number): Promise<void> {
    try {
      const page = await fetchMediaSeasons(itemId);
      if (mySeq !== seq) return;
      seasons = page.items;
      render();
    } catch (err: unknown) {
      if (mySeq !== seq) return;
      seasons = null;
      showMediaFailureOrRefusalLayered(err, seasonsError, `media-detail-seasons-error-${winId}`, `seasons-${winId}`, failureRecovery());
      seasonsError.hidden = false;
      render();
    }
  }

  /** One season's episodes (seasonID "" = a Season detail's own list,
   * no seasonId on the wire). Cached per season; the grid re-renders. */
  async function loadEpisodes(seasonID: string): Promise<void> {
    const current = item;
    if (current === null) return;
    try {
      const page = await fetchMediaEpisodes(current.id, seasonID === "" ? undefined : seasonID);
      episodesBySeason.set(seasonID, page.items);
      render();
    } catch (err: unknown) {
      episodesBySeason.set(seasonID, []);
      showMediaFailureOrRefusalLayered(err, seasonsError, `media-detail-seasons-error-${winId}`, `episodes-${winId}`, failureRecovery());
      seasonsError.hidden = false;
      render();
    }
  }

  /** The session user's playlists for the add-to-playlist picker. A
   * failure renders its refusal verbatim (never the zero-rows hint). */
  async function loadPlaylists(mySeq: number): Promise<void> {
    try {
      const page = await fetchMediaItems({ types: "Playlist", recursive: true });
      if (mySeq !== seq) return;
      playlists = page.items;
      playlistsRead = true;
      if (item !== null && !item.isFolder) render();
    } catch (err: unknown) {
      if (mySeq !== seq) return;
      playlistsRead = true;
      playlists = [];
      showMediaFailureOrRefusalLayered(err, errorSlot, `media-detail-error-${winId}`, `detail-${winId}`, failureRecovery());
      errorSlot.hidden = false;
    }
  }

  /** The session user's BoxSet collections — the add-to-collection
   * picker's inventory (same honesty as the playlists read). */
  async function loadCollections(mySeq: number): Promise<void> {
    try {
      const page = await fetchMediaItems({ types: "BoxSet", recursive: true });
      if (mySeq !== seq) return;
      userCollections = page.items;
      collectionsRead = true;
      if (item !== null && !item.isFolder) render();
    } catch (err: unknown) {
      if (mySeq !== seq) return;
      collectionsRead = true;
      userCollections = [];
      showMediaFailureOrRefusalLayered(err, errorSlot, `media-detail-error-${winId}`, `detail-${winId}`, failureRecovery());
      errorSlot.hidden = false;
    }
  }

  const unsubLocale = languageStore.subscribe(() => {
    if (item !== null) render();
  });

  void load();

  return {
    teardown: () => {
      seq += 1;
      abort?.abort();
      seasonsMachine.stop();
      unsubLocale();
    },
  };
}
