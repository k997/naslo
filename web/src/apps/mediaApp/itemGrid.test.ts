import { afterEach, describe, expect, it } from "vitest";
import { createItemGrid } from "./itemGrid.ts";
import { t } from "../../i18n.ts";

afterEach(() => {
  document.body.replaceChildren();
});

describe("createItemGrid poster image", () => {
  it("renders the ticket image with its tag and keeps a placeholder after 404", async () => {
    const grid = createItemGrid("win-1", "media-test", () => {});
    document.body.append(grid.root);
    grid.setItems([{
      id: "movie-1", name: "Film", type: "Movie", isFolder: false, played: false, isFavorite: false,
      posterUrl: "/api/media/resources/ticket-1?tag=poster-v2",
    }]);
    await new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));

    const image = document.querySelector('[data-testid="media-card-image-win-1-0"]') as HTMLImageElement | null;
    expect(image).not.toBeNull();
    const imageURL = new URL(image?.src ?? "");
    expect(imageURL.pathname).toBe("/api/media/resources/ticket-1");
    expect(imageURL.searchParams.get("tag")).toBe("poster-v2");
    expect(Number(imageURL.searchParams.get("fillWidth"))).toBeGreaterThan(0);
    expect(Number(imageURL.searchParams.get("fillHeight"))).toBeGreaterThan(0);
    expect(imageURL.searchParams.get("quality")).toBe("96");

    image?.dispatchEvent(new Event("error"));
    expect(image?.hidden).toBe(true);
    expect(image?.parentElement?.dataset["imageUnavailable"]).toBe("true");
    expect(document.querySelector('[data-testid="media-card-win-1-0"] .media-card-name')?.textContent).toBe("Film");
  });

  it("does not add an image element for a tagless source", () => {
    const grid = createItemGrid("win-2", "media-test", () => {});
    document.body.append(grid.root);
    grid.setItems([{
      id: "movie-2", name: "No poster", type: "Movie", isFolder: false, played: false, isFavorite: false,
      posterUrl: "/api/media/resources/ticket-2",
    }]);
    expect(grid.root.querySelector("img")).toBeNull();
    // The placeholder is the image-off glyph (no unicode stand-ins).
    expect(grid.root.querySelector(".media-card-poster svg")).not.toBeNull();
  });

  it("renders favorite/played as icon chips carrying the catalog copy", () => {
    const grid = createItemGrid("win-3", "media-test", () => {});
    document.body.append(grid.root);
    grid.setItems([{
      id: "movie-3", name: "Picked", type: "Movie", isFolder: false, played: true, isFavorite: true,
    }]);
    const fav = document.querySelector('[data-testid="media-card-fav-win-3-0"]');
    expect(fav?.querySelector("svg")).not.toBeNull();
    expect(fav?.getAttribute("aria-label")).toBe(t("media.item.favorite"));
    const played = document.querySelector('[data-testid="media-card-played-win-3-0"]');
    expect(played?.querySelector("svg")).not.toBeNull();
    expect(played?.getAttribute("aria-label")).toBe(t("media.item.markPlayed"));
  });

  it("lays cards out as a horizontal row when layout row is picked", () => {
    const grid = createItemGrid("win-4", "media-test", () => {}, { layout: "row" });
    document.body.append(grid.root);
    expect(grid.root.classList.contains("media-row")).toBe(true);
    grid.setItems([{
      id: "movie-4", name: "Row item", type: "Movie", isFolder: false, played: false, isFavorite: false,
    }]);
    expect(grid.root.querySelector('[data-testid="media-card-win-4-0"]')).not.toBeNull();
  });
});
