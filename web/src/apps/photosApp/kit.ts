/*
 * Shared Photos view kit (issue naslo-6xx.5.1.1): the small pieces every
 * Photos view composes — flat asset grids (search results, albums,
 * people, memories, map), in-place refusals, loading/empty notes.
 *
 * UIP discipline: server refusals render IN PLACE as
 * `${error.inPlace.prefix} ${code} — ${message}` verbatim (the shared
 * formatRefusal); asset names/timestamps/places are product data and
 * render verbatim — the catalog never rewrites them.
 */
import { t, type CatalogKey } from "../../i18n.ts";
import { el } from "../../ui/dom.ts";
import { errorBox, formatRefusal } from "../../ui/refusal.ts";
import { functionalIcon, type FunctionalIconName } from "../../ui/icons/functionalIcons.ts";
import { skeleton } from "../../ui/skeleton.ts";
import { photosThumbnailUrl, type PhotosAssetRef, type PhotosAssetView } from "../../api/photos.ts";

/** Builds a flat asset grid (square cells, CSS wraps them): assets with a
 * known projection render their thumbnail; bare refs render thumbnail
 * placeholders (the streaming route is the latency face). Clicks call
 * onOpen with the asset id. Returns the grid root. */
export function flatAssetGrid(
  assets: readonly (PhotosAssetView | PhotosAssetRef)[],
  onOpen: (assetId: string) => void,
  idSuffix: string,
): HTMLElement {
  const grid = el("div", { class: "photos-grid", "data-testid": `photos-grid-${idSuffix}` });
  for (const a of assets) {
    const isView = "isFavorite" in a;
    // naslo-6xx.30 + naslo-p72a: c=<thumbhash> is the thumbnail cache key;
    // attach it exactly when the item carries the word (asset views from
    // detail/search projections, and refs once the timeline bucket/memory
    // faces project it). Wordless items honestly omit it — the upstream
    // thumbnail answer is hard-cached, so an invented key would be worse
    // than none.
    const cacheKey = isView ? (a as PhotosAssetView).thumbhash : (a as PhotosAssetRef).thumbhash;
    const cell = el("button", {
      type: "button",
      class: "photos-cell",
      "data-testid": `photos-cell-${a.id}`,
      "aria-label": isView && (a as PhotosAssetView).originalFileName !== undefined
        ? ((a as PhotosAssetView).originalFileName ?? a.id)
        : a.id,
    });
    const img = document.createElement("img");
    img.loading = "lazy";
    img.src = photosThumbnailUrl(a.id, "thumbnail", cacheKey);
    img.alt = "";
    cell.append(img);
    cell.addEventListener("click", () => onOpen(a.id));
    grid.append(cell);
  }
  return grid;
}

/** In-place refusal box: the server's verbatim answer, nothing invented.
 * SHAPE FROZEN for every code except NOT_FOUND (do not "upgrade" to
 * errorBox there): errorStates.ts's no-word leg routes through this
 * builder and kit.test.ts pins the non-NOT_FOUND surface to EXACTLY the
 * verbatim line (textContent equality) — 无吞态 discipline. NOT_FOUND on
 * an integration face means the service is not mounted on this NAS at
 * all, so it takes the layered face (mapped human message leads, the
 * verbatim answer stays on the anchor testid, the record folds) — the
 * mapped copy is the capability-absent guidance, never a replacement of
 * the server's answer. */
export function inPlaceRefusal(code: string, message: string, idSuffix: string): HTMLElement {
  if (code === "NOT_FOUND") {
    // The capability-absent guidance leads; the generic errmap copy would
    // mislead (nothing is "deleted" — the service was never mounted).
    return refusalBox(idSuffix, code, message, {
      messageKey: "photos.capability.absent",
      rootClass: "photos-capability-unavailable",
      rootRole: "status",
    });
  }
  return el("div", { class: "photos-refusal", "data-testid": `photos-refusal-${idSuffix}` }, formatRefusal(code, message));
}

/** The LAYERED refusal presentation for the app's OWN refusal surfaces
 * (client-side validation verdicts and other non-nine-state refusals):
 * ui/refusal.ts errorBox — the mapped human message + suggested action
 * lead, the VERBATIM wire line follows on the original
 * `photos-refusal-${idSuffix}` testid (byte-identical formatRefusal
 * text), and the technical record folds away by default. Nine-state
 * failures must NOT route through here: their word + reason + recovery
 * entries ride photosFailureOrRefusal (errorStates.ts). */
export function refusalBox(
  idSuffix: string,
  code: string,
  message: string,
  opts: { messageKey?: CatalogKey; rootClass?: string; rootRole?: "alert" | "status" } = {},
): HTMLElement {
  return errorBox(`photos-refusal-${idSuffix}`, { code, message }, {
    rootClass: `photos-refusal${opts.rootClass === undefined ? "" : ` ${opts.rootClass}`}`,
    ...(opts.rootRole !== undefined ? { rootRole: opts.rootRole } : {}),
    ...(opts.messageKey !== undefined ? { messageKey: opts.messageKey } : {}),
  });
}

/** Loading note (catalog copy; never a server answer). The shared
 * skeleton primitive is the ONE loading face; the testid and the catalog
 * key keep their historical shape so every call site is unchanged. */
export function loadingNote(idSuffix: string): HTMLElement {
  return skeleton(`photos-loading-${idSuffix}`, { labelKey: "photos.common.loading" });
}

/** Empty note (catalog copy): the centered art + copy empty state (the
 * filesApp empty-state presentation). The glyph is decoration beside the
 * copy — aria-hidden, never the sole carrier of meaning; "info" is the
 * honest neutral default (no invented per-subject artwork). */
export function emptyNote(idSuffix: string, opts?: { icon?: FunctionalIconName }): HTMLElement {
  const box = el("div", { class: "photos-empty", "data-testid": `photos-empty-${idSuffix}` });
  const art = el("div", { class: "photos-empty-art", "aria-hidden": "true" });
  art.append(functionalIcon(opts?.icon ?? "info", { size: 40 }));
  box.append(art);
  box.append(el("p", { class: "photos-empty-title", "data-i18n": "photos.common.empty" }, t("photos.common.empty")));
  return box;
}

/** Honest-scope note: a fact about what this wire face does and does not
 * project (each call site states its own limitation; never a fake
 * control). */
export function scopeNote(key: CatalogKey, idSuffix: string): HTMLElement {
  return el("p", { class: "photos-scope-note", "data-testid": `photos-scope-${idSuffix}`, "data-i18n": key }, t(key));
}

/** One labeled form row (label + control). */
export function formRow(labelKey: CatalogKey, control: HTMLElement): HTMLElement {
  const row = el("label", { class: "photos-form-row" });
  const label = el("span", { class: "photos-form-label", "data-i18n": labelKey }, t(labelKey));
  row.append(label, control);
  return row;
}

import { photosErrorCode, photosErrorMessage } from "../../api/photos.ts";

/** Turns a caught error into {code, message} with the server's verbatim
 * answer (or the transport fallback "INTERNAL" — never an invented
 * reason). */
export function refusalOf(err: unknown): { code: string; message: string } {
  return { code: photosErrorCode(err), message: photosErrorMessage(err) };
}
