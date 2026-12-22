/*
 * Shared item grid (naslo-6xx.6.1): one reusable renderer for lists of
 * MediaItemView (home rows, library browse, search results). Every card
 * binds data-testid media-card-{winId}-{index}; names/years are product
 * data rendered VERBATIM; played/favorite/resume badges come straight
 * off the wire fields (played, isFavorite, playedPercentage).
 *
 * The grid is intentionally dumb: it renders a snapshot and re-renders on
 * setItems(); pagination and loading state belong to the owning view.
 *
 * Layouts: "grid" (default) is the responsive poster grid used by browse
 * and search; "row" lays the SAME cards out as one horizontal scroll-snap
 * strip (the home rows). Missing posters get the image-off glyph (no
 * unicode placeholder); favorite/played render as icon chips with the
 * catalog copy as title + aria-label (an icon is never the only carrier
 * of the state).
 */
import { t } from "../../i18n.ts";
import { el } from "../../ui/dom.ts";
import { functionalIcon } from "../../ui/icons/functionalIcons.ts";
import { formatRuntimeTicks } from "./format.ts";
import { scaledMediaImageURL } from "./image.ts";
import type { MediaItem } from "../../api/media.ts";

export interface ItemGridHandle {
  root: HTMLElement;
  setItems: (items: MediaItem[]) => void;
}

export interface ItemGridOptions {
  /** "grid" (default) wraps cards in the responsive poster grid; "row"
   * lays them out as one horizontal scroll strip (home rows). */
  layout?: "grid" | "row";
}

/** Creates one grid bound to a window id (testid scoping) and an
 * onOpen(item) callback (folder drill / detail open — the caller owns
 * navigation semantics). */
export function createItemGrid(
  winId: string,
  testId: string,
  onOpen: (item: MediaItem) => void,
  opts: ItemGridOptions = {},
): ItemGridHandle {
  const root = el("div", {
    class: opts.layout === "row" ? "media-grid media-row" : "media-grid",
    "data-testid": `${testId}-${winId}`,
  });

  function renderCard(item: MediaItem, index: number, startImages: Array<() => void>): HTMLElement {
    const card = el("button", {
      type: "button",
      class: "media-card",
      "data-testid": `media-card-${winId}-${String(index)}`,
    });
    card.setAttribute("data-is-folder", String(item.isFolder));

    // The glyph sits under the image: while the poster loads (or when the
    // source has no ticket / 404s) it is the honest "no image" face.
    const poster = el("span", { class: "media-card-poster", "aria-hidden": "true" },
      functionalIcon("image-off", { size: 24 }));
    const posterURL = scaledMediaImageURL(item.posterUrl, 160, 240);
    if (posterURL !== null) {
      const image = el("img", {
        class: "media-card-poster-image",
        alt: "",
        loading: "lazy",
        decoding: "async",
        "data-testid": `media-card-image-${winId}-${String(index)}`,
      }) as HTMLImageElement;
      image.addEventListener("error", () => {
        image.hidden = true;
        poster.dataset["imageUnavailable"] = "true";
      });
      poster.append(image);
      startImages.push(() => {
        const rect = poster.getBoundingClientRect();
        const src = scaledMediaImageURL(item.posterUrl, rect.width || 160, rect.height || 240);
        if (src !== null) image.src = src;
      });
    }
    if (item.playedPercentage !== undefined && item.playedPercentage > 0) {
      const bar = el("span", { class: "media-card-progress" });
      const fill = el("span", { class: "media-card-progress-fill" });
      // Clamp: the wire percentage is the server's projection; the visual
      // bar never exceeds the card even on a drifted value.
      fill.style.width = `${Math.min(100, Math.max(0, item.playedPercentage))}%`;
      bar.append(fill);
      poster.append(bar);
    }
    const badges = el("span", { class: "media-card-badges" });
    if (item.isFavorite) {
      badges.append(
        el("span", {
          class: "media-card-badge media-card-badge-fav",
          "data-testid": `media-card-fav-${winId}-${String(index)}`,
          title: t("media.item.favorite"),
          role: "img",
          "aria-label": t("media.item.favorite"),
        }, functionalIcon("heart", { size: 12 })),
      );
    }
    if (item.played) {
      badges.append(
        el("span", {
          class: "media-card-badge media-card-badge-played",
          "data-testid": `media-card-played-${winId}-${String(index)}`,
          title: t("media.item.markPlayed"),
          role: "img",
          "aria-label": t("media.item.markPlayed"),
        }, functionalIcon("check", { size: 12 })),
      );
    }
    poster.append(badges);

    const name = el("span", { class: "media-card-name" }, item.name);
    const meta: string[] = [];
    if (item.year !== undefined) meta.push(String(item.year));
    const runtime = formatRuntimeTicks(item.runtimeTicks);
    if (runtime !== "") meta.push(runtime);
    const metaEl = el("span", { class: "media-card-meta" }, meta.join(" · "));

    card.append(poster, name, metaEl);
    card.addEventListener("click", () => onOpen(item));
    return card;
  }

  return {
    root,
    setItems(items: MediaItem[]): void {
      const startImages: Array<() => void> = [];
      root.replaceChildren(...items.map((item, index) => renderCard(item, index, startImages)));
      const start = (): void => startImages.forEach((load) => load());
      if (typeof window.requestAnimationFrame === "function") window.requestAnimationFrame(start);
      else start();
    },
  };
}
