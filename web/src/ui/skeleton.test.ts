/*
 * Skeleton primitive tests (naslo-ajge): DOM structure (testid, status
 * role, bars, the loading word as caption/aria fallback).
 *
 * Stylesheet-contract note: styles/skeleton.css carries the motion and
 * token discipline (@media prefers-reduced-motion: reduce → static
 * placeholder; colors ONLY via --naslo-* aliases, zero raw colors) and
 * the `.naslo-skeleton[hidden]` override that keeps the hidden-attribute
 * loading toggle effective against the author `display: block`
 * (naslo-7m82: media/files drive the toggle via `el.hidden`). They are
 * NOT pinned here: vitest runs with css stubbing (config outside this
 * ticket's write set), which makes .css content untestable from jsdom;
 * the contract lives as the stylesheet's header comment and is covered by
 * review.
 */
import { describe, expect, it } from "vitest";
import { skeleton, updateSkeletonLabel } from "./skeleton.ts";
import { en } from "../i18n.ts";

describe("skeleton (naslo-ajge)", () => {
  it("renders bars with a status role, the loading word as caption and aria label", () => {
    const node = skeleton("my-loading", { rows: 4 });
    document.body.append(node);
    expect(node.getAttribute("data-testid")).toBe("my-loading");
    expect(node.getAttribute("role")).toBe("status");
    expect(node.getAttribute("aria-busy")).toBe("true");
    expect(node.getAttribute("aria-label")).toBe(en["settings.common.loading"]);
    expect(node.querySelectorAll(".naslo-skeleton-bar")).toHaveLength(4);
    expect(node.querySelector(".naslo-skeleton-label")?.textContent).toBe(en["settings.common.loading"]);
    expect(node.querySelector(".naslo-skeleton-label")?.getAttribute("data-i18n"))
      .toBe("settings.common.loading");
  });

  it("defaults to three bars and supports a custom label key", () => {
    const node = skeleton("other-loading", { labelKey: "protection.pick.loading" });
    document.body.append(node);
    expect(node.querySelectorAll(".naslo-skeleton-bar")).toHaveLength(3);
    expect(node.querySelector(".naslo-skeleton-label")?.textContent).toBe(en["protection.pick.loading"]);
  });

  it("bars carry deterministic widths (placeholder, not noise)", () => {
    const node = skeleton("w-loading", { rows: 3 });
    const bars = node.querySelectorAll<HTMLElement>(".naslo-skeleton-bar");
    expect(bars[0]!.style.width).toBe("88%");
    expect(bars[1]!.style.width).toBe("100%");
    expect(bars[2]!.style.width).toBe("72%");
  });

  it("keeps the hidden-attribute toggle working on the skeleton root (naslo-7m82)", () => {
    // The media/files views toggle the loading state with `el.hidden`.
    // The load-bearing CSS is `.naslo-skeleton[hidden] { display: none }`
    // in styles/skeleton.css: without it the author `display: block`
    // wins the cascade over the UA's `[hidden]` rule and the attribute
    // becomes a no-op. That stylesheet byte content is NOT assertable
    // from vitest (css stubbing, config outside this write set — the
    // `?raw` import comes back empty; see the header note), so the
    // deterministic pin here is the class/hidden combination the views
    // drive: the primitive must keep the skeleton class AND reflect the
    // hidden property/attribute instead of stripping it.
    const node = skeleton("hidden-loading");
    document.body.append(node);
    expect(node.hidden).toBe(false);
    node.hidden = true;
    expect(node.hidden).toBe(true);
    expect(node.getAttribute("hidden")).not.toBeNull();
    expect(node.classList.contains("naslo-skeleton")).toBe(true);
    // Hidden is a visibility toggle, not a teardown: structure survives.
    expect(node.querySelectorAll(".naslo-skeleton-bar")).toHaveLength(3);
    expect(node.querySelector(".naslo-skeleton-label")).not.toBeNull();
  });

  it("updateSkeletonLabel re-resolves the caption and aria label in place", () => {
    const node = skeleton("relabel-loading", { rows: 2 });
    document.body.append(node);
    updateSkeletonLabel(node, "media.list.loading");
    expect(node.getAttribute("aria-label")).toBe(en["media.list.loading"]);
    const label = node.querySelector(".naslo-skeleton-label")!;
    expect(label.getAttribute("data-i18n")).toBe("media.list.loading");
    expect(label.textContent).toBe(en["media.list.loading"]);
    // The skeleton structure is untouched: same bars, same status role,
    // same testid.
    expect(node.querySelectorAll(".naslo-skeleton-bar")).toHaveLength(2);
    expect(node.getAttribute("role")).toBe("status");
    expect(node.getAttribute("data-testid")).toBe("relabel-loading");
  });
});
