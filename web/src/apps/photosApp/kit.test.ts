/*
 * Kit pins (naslo-6xx.5.1.1 + the visual restyle): flatAssetGrid
 * cache-key pins (naslo-6xx.30 + naslo-p72a) — the upstream thumbnail
 * answer is hard-cached (Cache-Control max-age=86400 + stale-while-
 * revalidate, live-pinned against v3.2.4), so c=<thumbhash> is the only
 * staleness guard; grid cells attach the key exactly when the item
 * carries the word (asset views from detail/search projections, and refs
 * once the bucket/memory faces project it — naslo-p72a); items without
 * the word honestly omit it — no invented version word.
 *
 * Plus the refusal/empty presentation contracts: inPlaceRefusal stays
 * the byte-exact verbatim surface (errorStates.ts's no-word leg routes
 * through it and errorStates.test.ts pins its textContent), refusalBox
 * is the layered errorBox presentation on the same testid anchor, and
 * emptyNote renders the art + copy empty state.
 */
import { describe, expect, it } from "vitest";
import { flatAssetGrid, inPlaceRefusal, refusalBox, emptyNote } from "./kit.ts";
import { formatRefusal } from "../../ui/refusal.ts";
import { t } from "../../i18n.ts";
import type { PhotosAssetRef, PhotosAssetView } from "../../api/photos.ts";

describe("flatAssetGrid thumbnail cache key", () => {
  it("attaches c=<thumbhash> when the view carries the word; wordless refs honestly omit it", () => {
    const view: PhotosAssetView = { id: "a1", type: "IMAGE", isFavorite: false, thumbhash: "QUJD" };
    const ref: PhotosAssetRef = { id: "a2" };
    const grid = flatAssetGrid([view, ref], () => {}, "cachekey");
    const imgs = grid.querySelectorAll("img");
    expect(imgs.length).toBe(2);
    expect(imgs[0]?.getAttribute("src")).toBe("/api/photos/assets/a1/thumbnail?size=thumbnail&c=QUJD");
    expect(imgs[1]?.getAttribute("src")).toBe("/api/photos/assets/a2/thumbnail?size=thumbnail");
  });

  it("a view without the word rides the bare URL (upstream absence stays absence)", () => {
    const view: PhotosAssetView = { id: "a3", type: "IMAGE", isFavorite: false };
    const grid = flatAssetGrid([view], () => {}, "cachekey-empty");
    const img = grid.querySelector("img");
    expect(img?.getAttribute("src")).toBe("/api/photos/assets/a3/thumbnail?size=thumbnail");
  });

  it("a ref carrying the projected word (timeline bucket / memory faces) attaches c=<thumbhash>", () => {
    const ref: PhotosAssetRef = { id: "a4", thumbhash: "REVG" };
    const grid = flatAssetGrid([ref], () => {}, "cachekey-ref");
    const img = grid.querySelector("img");
    expect(img?.getAttribute("src")).toBe("/api/photos/assets/a4/thumbnail?size=thumbnail&c=REVG");
  });
});

describe("refusal presentation", () => {
  it("inPlaceRefusal stays the byte-exact verbatim surface (the frozen errorStates no-word leg)", () => {
    const node = inPlaceRefusal("SCHEMA_INVALID", "photos: search needs at least one criterion", "sfx");
    expect(node.getAttribute("data-testid")).toBe("photos-refusal-sfx");
    expect(node.textContent).toBe(formatRefusal("SCHEMA_INVALID", "photos: search needs at least one criterion"));
  });

  it("inPlaceRefusal gives NOT_FOUND (service not mounted) the layered face; verbatim stays on the anchor", () => {
    const node = inPlaceRefusal("NOT_FOUND", "naslo: no route is mounted under this prefix", "sfx");
    expect(node.querySelector('[data-testid="photos-refusal-sfx"]')?.textContent).toBe(
      formatRefusal("NOT_FOUND", "naslo: no route is mounted under this prefix"),
    );
    // Mapped human message leads; the technical record folds.
    expect(node.querySelector('[data-testid="photos-refusal-sfx-message"]')).not.toBeNull();
    expect(node.querySelector('[data-testid="photos-refusal-sfx-details"]')).not.toBeNull();
  });

  it("refusalBox layers the mapped message over the verbatim line on the same testid anchor", () => {
    const node = refusalBox("sfx", "SCHEMA_INVALID", "photos: search needs at least one criterion");
    // Same anchor testid, now on the raw verbatim line INSIDE the box.
    const raw = node.querySelector('[data-testid="photos-refusal-sfx"]');
    expect(raw?.textContent).toBe(formatRefusal("SCHEMA_INVALID", "photos: search needs at least one criterion"));
    // The mapped layer leads (a human message), the technical record folds.
    expect(node.querySelector('[data-testid="photos-refusal-sfx-message"]')).not.toBeNull();
    expect(node.querySelector('[data-testid="photos-refusal-sfx-action"]')).not.toBeNull();
    expect(node.querySelector('[data-testid="photos-refusal-sfx-details"]')).not.toBeNull();
  });
});

describe("emptyNote", () => {
  it("renders the art + copy empty state; the art is decorative (aria-hidden)", () => {
    const node = emptyNote("sfx");
    expect(node.getAttribute("data-testid")).toBe("photos-empty-sfx");
    expect(node.querySelector(".photos-empty-art")?.getAttribute("aria-hidden")).toBe("true");
    expect(node.querySelector("svg")).not.toBeNull();
    expect(node.querySelector(".photos-empty-title")?.textContent).toBe(t("photos.common.empty"));
  });
});
