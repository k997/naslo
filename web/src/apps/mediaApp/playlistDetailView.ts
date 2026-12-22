/*
 * Playlist detail view (§5.10 Playlists 基础管理; naslo-6xx.6.2
 * consumption): one playlist's entries + rename + delete + per-entry
 * remove.
 *
 * Wire facts (api/media.ts pins):
 *  - GET /api/media/playlists/{id}/items → {items,total} — the server's
 *    intrinsic order is the product data, rendered verbatim (the wire has
 *    NO reorder route; no client-side sorting is invented on top of a
 *    wire that cannot persist it — see playlistsView.ts).
 *  - DELETE .../items body {itemIds:[entry item id]} → 204; the server
 *    resolves the upstream entry ids and verifies absence by read-back
 *    (playlist.go RemovePlaylistItems). The UI re-observes the listing
 *    after the verb — the 204 alone is never rendered as the new state.
 *  - PATCH /api/media/playlists/{id} {name} → the read-back projection;
 *    the head adopts the SERVER's answer, never the typed intent.
 *  - DELETE /api/media/playlists/{id} → 204 (the upstream verb is the
 *    generic item delete; playlist.go). Destructive → strong-tier confirm.
 *
 * §11.1 discipline: rename is a simple setting and commits immediately on
 * change (Enter/blur) — no separate save step; removal/delete keep their
 * explicit buttons (delete additionally the strong confirm).
 */
import { t, languageStore } from "../../i18n.ts";
import { el } from "../../ui/dom.ts";
import { notify } from "../../ui/notify.ts";
import { errorBox } from "../../ui/refusal.ts";
import { confirmDialog } from "../../ui/confirm.ts";
import {
  deleteMediaPlaylist,
  fetchMediaPlaylistItems,
  removeMediaPlaylistItems,
  renameMediaPlaylist,
  type MediaItem,
} from "../../api/media.ts";
import { showMediaFailureOrRefusalLayered, openAdminSurface } from "./errorStates.ts";
import { formatRuntimeTicks } from "./format.ts";
import { skeleton, updateSkeletonLabel } from "../../ui/skeleton.ts";
import type { MediaViewContext } from "./mediaApp.ts";

export interface PlaylistDetailHandle {
  teardown: () => void;
}

export function renderPlaylistDetailView(
  ctx: MediaViewContext,
  playlistId: string,
  name: string,
): PlaylistDetailHandle {
  const { winId, content, navigate, back } = ctx;

  const head = el("h1", {
    class: "media-view-head",
    "data-testid": `media-playlist-name-${winId}`,
  }, name); // product data, verbatim

  const loading = skeleton(`media-playlist-loading-${winId}`, { labelKey: "media.list.loading" });
  loading.hidden = true;
  // The failure slot keeps the hidden contract; its face is either the
  // layered naslo-refusal box (plain refusals + the rename form's
  // client-side 422 pre-echo — the verbatim alert line keeps the
  // media-playlist-error testid) or the nine-state media-error paragraph
  // (errorStates.ts) — media.css dresses both.
  const errorSlot = el("div", {
    class: "media-error-slot",
    hidden: "true",
  });
  const empty = el("p", {
    class: "media-status",
    "data-testid": `media-playlist-empty-${winId}`,
    "data-i18n": "media.playlist.empty",
    hidden: "true",
  }, t("media.playlist.empty"));
  const listBox = el("div", {
    class: "media-admin-list",
    "data-testid": `media-playlist-entries-${winId}`,
  });

  /* --- rename (simple setting: commits on change, §11.1) ------------------ */
  const renameInput = el("input", {
    type: "text",
    class: "media-admin-input",
    "data-testid": `media-playlist-rename-${winId}`,
    "aria-label": t("media.playlists.create.name"),
    value: name,
  }) as HTMLInputElement;

  /* --- delete playlist ----------------------------------------------------- */
  const deleteBtn = el("button", {
    type: "button",
    class: "media-btn media-btn-danger",
    "data-testid": `media-playlist-delete-${winId}`,
    "data-i18n": "media.playlist.delete",
  }, t("media.playlist.delete"));
  const headTools = el("div", {
    class: "media-detail-actions",
    "data-testid": `media-playlist-tools-${winId}`,
  });
  headTools.append(renameInput, deleteBtn);

  content.append(head, headTools, loading, errorSlot, empty, listBox);

  let currentName = name;
  let entries: MediaItem[] = [];
  let seq = 0;
  let abort: AbortController | null = null;

  function showRefusal(err: unknown, notifyFailure = false): void {
    // Nine-state word present → actionable reason + recovery entry in
    // place (naslo-6xx.10); a plain refusal gets the layered errorBox
    // face with its own re-list entry (naslo-0wfp).
    showMediaFailureOrRefusalLayered(err, errorSlot, `media-playlist-error-${winId}`, `playlist-${winId}`, {
      retry: () => void load(),
      openLibraries: () => navigate({ kind: "admin" }),
      openSettings: openAdminSurface,
    }, { notifyFailure });
    errorSlot.hidden = false;
  }

  function renderEntryRow(entry: MediaItem, index: number): HTMLElement {
    const row = el("div", {
      class: "media-admin-row",
      "data-testid": `media-playlist-entry-${winId}-${String(index)}`,
    });
    const open = el("button", {
      type: "button",
      class: "media-admin-info",
      "data-testid": `media-playlist-entry-open-${winId}-${String(index)}`,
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
      "data-testid": `media-playlist-entry-remove-${winId}-${String(index)}`,
      "data-i18n": "media.playlist.remove",
    }, t("media.playlist.remove"));
    remove.addEventListener("click", () => {
      void (async () => {
        try {
          // The server resolves the entry ids and verifies absence by
          // read-back (playlist.go); the UI re-observes the listing —
          // the 204 alone is never rendered as the new state.
          await removeMediaPlaylistItems(playlistId, [entry.id]);
          notify(t("media.playlist.removed"), { kind: "info" });
          await load();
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
    empty.hidden = entries.length !== 0;
  }

  async function load(): Promise<void> {
    const mySeq = ++seq;
    abort?.abort();
    const ac = new AbortController();
    abort = ac;
    loading.hidden = false;
    errorSlot.hidden = true;
    try {
      const page = await fetchMediaPlaylistItems(playlistId, { signal: ac.signal });
      if (mySeq !== seq) return;
      entries = page.items;
      renderEntries();
      loading.hidden = true;
    } catch (err: unknown) {
      if (mySeq !== seq) return;
      showRefusal(err);
      loading.hidden = true;
    }
  }

  renameInput.addEventListener("change", () => {
    void (async () => {
      const next = renameInput.value.trim();
      if (next === "" || next === currentName) {
        // Empty is the server's 422 (media.go servePlaylistPatch) — echo
        // without the request; unchanged sends nothing. The pre-echo rides
        // the layered face, the verbatim alert line keeping its pinned
        // testid and bytes (naslo-0wfp; the create-form precedent).
        if (next === "") {
          errorSlot.replaceChildren(errorBox(`media-playlist-error-${winId}`, {
            code: "SCHEMA_INVALID",
            message: t("media.playlists.create.missing"),
          }));
          errorSlot.hidden = false;
        }
        renameInput.value = currentName;
        return;
      }
      try {
        // The read-back projection is authoritative (server-verified
        // rename upstream-side, playlist.go RenamePlaylist).
        const updated = await renameMediaPlaylist(playlistId, next);
        currentName = updated.name;
        head.textContent = currentName;
        renameInput.value = currentName;
        errorSlot.hidden = true;
        notify(t("media.playlist.renamed"), { kind: "info" });
      } catch (err: unknown) {
        showRefusal(err, true);
        renameInput.value = currentName; // the state never moved
      }
    })();
  });

  deleteBtn.addEventListener("click", () => {
    void (async () => {
      const ok = await confirmDialog({
        tier: "strong",
        titleKey: "confirm.strong.title",
        message: `${t("media.playlist.delete.confirm")} ${currentName}`,
        resourceName: currentName,
      });
      if (!ok) return;
      try {
        await deleteMediaPlaylist(playlistId);
        // Gone is observed by the playlists list relisting on mount; the
        // back() hop is the navigation fact, not a state claim.
        back();
      } catch (err: unknown) {
        showRefusal(err, true);
      }
    })();
  });

  const unsubLocale = languageStore.subscribe(() => {
    updateSkeletonLabel(loading, "media.list.loading");
    empty.textContent = t("media.playlist.empty");
    renameInput.setAttribute("aria-label", t("media.playlists.create.name"));
    deleteBtn.textContent = t("media.playlist.delete");
    renderEntries();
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
