/*
 * Asset Viewer pins (naslo-6xx.5.1.1): preview rides the streaming
 * thumbnail route (size=preview), VIDEO assets ride /video with native
 * controls (Range/206 is the server's business), zoom clamps to
 * [ZOOM_MIN, ZOOM_MAX], details render the wire projection verbatim,
 * favorite is displayed read-only (no mutation route on this face),
 * restore goes through the injected trash leg, Escape closes.
 */
import { describe, expect, it, vi } from "vitest";
import {
  createAssetViewer,
  ZOOM_MIN,
  ZOOM_MAX,
  ZOOM_STEP,
  type AssetViewerDeps,
} from "./assetViewer.ts";
import type { PhotosAssetView } from "../../api/photos.ts";
import { ApiError } from "../../api/client.ts";
import { SHORTCUTS_ENABLED_STORAGE_KEY, shortcutsEnabledStore } from "../../shortcuts/shortcuts.ts";
import { translate } from "../../i18n.ts";

function detail(overrides: Partial<PhotosAssetView> = {}): PhotosAssetView {
  return {
    id: "a1",
    type: "IMAGE",
    originalFileName: "beach.jpg",
    fileCreatedAt: "2026-01-02T03:04:05Z",
    fileModifiedAt: "2026-01-03T03:04:05Z",
    duration: "",
    isFavorite: true,
    city: "Somewhere",
    country: "CN",
    description: "a day out",
    ocr: "SIGN TEXT",
    people: [{ id: "p1", name: "Alice" }],
    ...overrides,
  };
}

function harness(asset: PhotosAssetView, overrides: Partial<AssetViewerDeps> = {}) {
  const host = document.createElement("div");
  document.body.append(host);
  const fetchDetail = vi.fn(async (_id: string): Promise<PhotosAssetView> => asset);
  const onRestore = vi.fn(async () => {});
  const deps: AssetViewerDeps = {
    id: "w1",
    fetchDetail,
    neighbors: () => [{ id: "a0" }, { id: "a1" }, { id: "a2" }],
    onRestore,
    ...overrides,
  };
  const viewer = createAssetViewer(host, deps);
  return { host, viewer, fetchDetail, onRestore, deps };
}

async function opened(asset: PhotosAssetView = detail(), overrides: Partial<AssetViewerDeps> = {}) {
  const h = harness(asset, overrides);
  h.viewer.open("a1");
  await vi.waitFor(() => {
    // Detail projection replaces the loading note.
    if (h.host.querySelectorAll(".photos-viewer-row").length === 0) {
      throw new Error("detail not loaded yet");
    }
  });
  return h;
}

describe("open/close and streaming vocabulary", () => {
  it("opens visibly with the preview thumbnail as the media face", async () => {
    const { viewer, host } = await opened();
    expect(viewer.isOpen()).toBe(true);
    const img = host.querySelector<HTMLImageElement>('[data-testid="photos-viewer-img-w1"]');
    expect(img).not.toBeNull();
    expect(img?.getAttribute("src")).toBe("/api/photos/assets/a1/thumbnail?size=preview");
    expect(img?.getAttribute("alt")).toBe("beach.jpg");
    viewer.close();
    expect(viewer.isOpen()).toBe(false);
  });

  it("VIDEO assets ride /video with controls (native range requests untouched)", async () => {
    const { host } = await opened(detail({ id: "v1", type: "VIDEO", duration: "00:01:30" }));
    const video = host.querySelector<HTMLVideoElement>('[data-testid="photos-viewer-video-w1"]');
    expect(video).not.toBeNull();
    expect(video?.getAttribute("src")).toBe("/api/photos/assets/v1/video");
    expect(video?.controls).toBe(true);
  });

  it("preview URL carries the c=<thumbhash> cache key when the detail projection has it (naslo-6xx.30)", async () => {
    const { host, viewer } = await opened(detail({ thumbhash: "QUJD" }));
    const img = host.querySelector<HTMLImageElement>('[data-testid="photos-viewer-img-w1"]');
    expect(img?.getAttribute("src")).toBe("/api/photos/assets/a1/thumbnail?size=preview&c=QUJD");
    viewer.close();
  });

  it("preview URL honestly omits the cache key when the projection has no thumbhash", async () => {
    const { host, viewer } = await opened();
    const img = host.querySelector<HTMLImageElement>('[data-testid="photos-viewer-img-w1"]');
    expect(img?.getAttribute("src")).toBe("/api/photos/assets/a1/thumbnail?size=preview");
    viewer.close();
  });
});

describe("detail projection verbatim", () => {
  it("renders the wire facts byte-for-byte; favorite is displayed read-only", async () => {
    const { host } = await opened();
    const text = host.querySelector('[data-testid="photos-viewer-details-w1"]')?.textContent ?? "";
    expect(text).toContain("beach.jpg");
    expect(text).toContain("2026-01-02T03:04:05Z");
    expect(text).toContain("2026-01-03T03:04:05Z");
    expect(text).toContain("Somewhere, CN");
    expect(text).toContain("a day out");
    expect(text).toContain("SIGN TEXT");
    expect(text).toContain("Alice");
    expect(text).toContain("Favorite");
    // The read-only note is present (honest: no invented control); the
    // assertion reads the catalog so copy rewords never stale the pin.
    expect(text).toContain(translate("en", "photos.viewer.readonlyNote"));
  });

  it("a refusal from the detail fetch renders the server's verbatim answer in place", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    const viewer = createAssetViewer(host, {
      id: "w2",
      fetchDetail: async () => {
        // The real fetchDetail is api.photosAsset — its refusals are
        // typed ApiError (client.ts envelope decode). Throw the real
        // thing, not a lookalike.
        throw new ApiError(404, { code: "NOT_FOUND", message: "photos: asset refused" });
      },
      neighbors: () => [],
    });
    viewer.open("missing");
    await vi.waitFor(() => {
      if ((host.querySelector('[data-testid="photos-viewer-error-w2"]')?.textContent ?? "") === "") {
        throw new Error("error not rendered yet");
      }
    });
    expect(host.querySelector('[data-testid="photos-viewer-error-w2"]')?.textContent).toContain("NOT_FOUND");
    expect(host.querySelector('[data-testid="photos-viewer-error-w2"]')?.textContent).toContain("photos: asset refused");
  });
});

describe("zoom", () => {
  it("clamps to [ZOOM_MIN, ZOOM_MAX]; reset returns to 1", async () => {
    const { host, viewer } = await opened();
    const scaleOf = (): number => {
      const media = host.querySelector<HTMLElement>(".photos-viewer-media");
      const m = media?.style.transform.match(/scale\(([\d.]+)\)/);
      return m === null || m === undefined ? NaN : Number(m[1]);
    };
    expect(scaleOf()).toBe(ZOOM_MIN);

    const zoomIn = host.querySelector<HTMLElement>('[data-testid="photos-viewer-zoom-in-w1"]');
    zoomIn?.click();
    expect(scaleOf()).toBeCloseTo(ZOOM_STEP);
    for (let i = 0; i < 10; i += 1) zoomIn?.click();
    expect(scaleOf()).toBe(ZOOM_MAX);

    const zoomOut = host.querySelector<HTMLElement>('[data-testid="photos-viewer-zoom-out-w1"]');
    for (let i = 0; i < 20; i += 1) zoomOut?.click();
    expect(scaleOf()).toBe(ZOOM_MIN);

    zoomIn?.click();
    host.querySelector<HTMLElement>('[data-testid="photos-viewer-zoom-reset-w1"]')?.click();
    expect(scaleOf()).toBe(1);
    viewer.close();
  });

  it("zoomed media pans by pointer drag; double-click resets; the details panel toggles (naslo-g30og)", async () => {
    const { host, viewer } = await opened();
    const media = host.querySelector<HTMLElement>(".photos-viewer-media");
    const stage = host.querySelector<HTMLElement>(".photos-viewer-stage");
    if (media === null || stage === null) throw new Error("stage/media missing");
    // 1:1 = centered origin, no pan affordance.
    expect(media.style.transform).toBe("translate(0px, 0px) scale(1)");
    expect(stage.classList.contains("is-pannable")).toBe(false);

    // Zoom arms panning; a pointer drag on the media translates it.
    host.querySelector<HTMLElement>('[data-testid="photos-viewer-zoom-in-w1"]')?.click();
    expect(stage.classList.contains("is-pannable")).toBe(true);
    media.dispatchEvent(new PointerEvent("pointerdown", { pointerId: 7, clientX: 100, clientY: 80, bubbles: true }));
    stage.dispatchEvent(new PointerEvent("pointermove", { pointerId: 7, clientX: 140, clientY: 95, bubbles: true }));
    expect(media.style.transform).toBe("translate(40px, 15px) scale(1.5)");
    stage.dispatchEvent(new PointerEvent("pointerup", { pointerId: 7, bubbles: true }));

    // Double-click = the desktop reset convention: back to 1:1, centered.
    stage.dispatchEvent(new MouseEvent("dblclick", { bubbles: true }));
    expect(media.style.transform).toBe("translate(0px, 0px) scale(1)");
    expect(stage.classList.contains("is-pannable")).toBe(false);

    // The details column collapses and comes back (aria-pressed carries it).
    const details = host.querySelector<HTMLElement>('[data-testid="photos-viewer-details-w1"]');
    const toggle = host.querySelector<HTMLElement>('[data-testid="photos-viewer-details-toggle-w1"]');
    if (details === null || toggle === null) throw new Error("details/toggle missing");
    toggle.click();
    expect(details.style.display).toBe("none");
    expect(toggle.getAttribute("aria-pressed")).toBe("false");
    toggle.click();
    expect(details.style.display).not.toBe("none");
    expect(toggle.getAttribute("aria-pressed")).toBe("true");
    viewer.close();
  });
});

describe("navigation", () => {
  it("prev/next walk the neighbors context and stop honestly at the ends", async () => {
    const h = await opened();
    // a1 is index 1 of [a0, a1, a2]. open() also prefetches the adjacent
    // ids (naslo-6xx.31), so navigation is pinned by call DELTA, not by
    // "last call".
    const before = h.fetchDetail.mock.calls.length;
    h.host.querySelector<HTMLElement>('[data-testid="photos-viewer-next-w1"]')?.click();
    await vi.waitFor(() => {
      if (!h.fetchDetail.mock.calls.slice(before).some((c) => c[0] === "a2")) {
        throw new Error("next did not open a2 yet");
      }
    });
    // End of context: another next is an honest stop (no new detail GETs).
    const atEnd = h.fetchDetail.mock.calls.length;
    h.host.querySelector<HTMLElement>('[data-testid="photos-viewer-next-w1"]')?.click();
    await new Promise((r) => setTimeout(r, 20));
    expect(h.fetchDetail.mock.calls.length).toBe(atEnd);
    // prev walks back to a1.
    const beforePrev = h.fetchDetail.mock.calls.length;
    h.host.querySelector<HTMLElement>('[data-testid="photos-viewer-prev-w1"]')?.click();
    await vi.waitFor(() => {
      if (!h.fetchDetail.mock.calls.slice(beforePrev).some((c) => c[0] === "a1")) {
        throw new Error("prev did not open a1 yet");
      }
    });
  });
});

describe("neighbor prefetch (naslo-6xx.31)", () => {
  it("open fires exactly one detail GET per adjacent id (cache-priming)", async () => {
    const h = harness(detail());
    h.viewer.open("a1"); // neighbors [a0, a1, a2]
    await vi.waitFor(() => {
      if (!h.fetchDetail.mock.calls.some((c) => c[0] === "a0")) throw new Error("prev neighbor not prefetched");
      if (!h.fetchDetail.mock.calls.some((c) => c[0] === "a2")) throw new Error("next neighbor not prefetched");
    });
    // Exactly ONE prefetch GET per neighbor — not a cascade.
    expect(h.fetchDetail.mock.calls.filter((c) => c[0] === "a0").length).toBe(1);
    expect(h.fetchDetail.mock.calls.filter((c) => c[0] === "a2").length).toBe(1);
    h.viewer.destroy();
  });

  it("a refused neighbor prefetch stays silent; navigating there re-fetches and surfaces in place", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    const fetchDetail = vi.fn(async (id: string): Promise<PhotosAssetView> => {
      if (id === "a0") throw new ApiError(404, { code: "NOT_FOUND", message: "photos: neighbor refused" });
      return detail({ id });
    });
    const viewer = createAssetViewer(host, {
      id: "w5",
      fetchDetail,
      neighbors: () => [{ id: "a0" }, { id: "a1" }, { id: "a2" }],
    });
    viewer.open("a1");
    await vi.waitFor(() => {
      if (host.querySelectorAll(".photos-viewer-row").length === 0) {
        throw new Error("detail not loaded yet");
      }
    });
    // The failed prefetch produced NO error surface — the neighbor was
    // never opened; the current asset's face is intact.
    expect(host.querySelector('[data-testid="photos-viewer-error-w5"]')?.textContent).toBe("");
    // Navigating to the failed neighbor re-fetches and its refusal
    // surfaces in place (no swallowed state).
    host.querySelector<HTMLElement>('[data-testid="photos-viewer-prev-w5"]')?.click();
    await vi.waitFor(() => {
      if ((host.querySelector('[data-testid="photos-viewer-error-w5"]')?.textContent ?? "") === "") {
        throw new Error("refusal not rendered yet");
      }
    });
    expect(host.querySelector('[data-testid="photos-viewer-error-w5"]')?.textContent).toContain("NOT_FOUND");
    expect(host.querySelector('[data-testid="photos-viewer-error-w5"]')?.textContent).toContain("photos: neighbor refused");
    viewer.destroy();
  });
});

describe("restore leg", () => {
  it("calls the injected onRestore with the open asset's id", async () => {
    const { host, onRestore } = await opened();
    host.querySelector<HTMLElement>('[data-testid="photos-viewer-restore-w1"]')?.click();
    await vi.waitFor(() => expect(onRestore).toHaveBeenCalledWith("a1"));
  });

  it("a successful restore reports the id to the host and closes the viewer (naslo-6xx.31)", async () => {
    const onRestored = vi.fn();
    const { host, viewer, onRestore } = await opened(detail(), { onRestored });
    host.querySelector<HTMLElement>('[data-testid="photos-viewer-restore-w1"]')?.click();
    await vi.waitFor(() => expect(onRestore).toHaveBeenCalledWith("a1"));
    await vi.waitFor(() => {
      if (onRestored.mock.calls.length === 0) throw new Error("host not told about the restore yet");
    });
    expect(onRestored).toHaveBeenCalledWith("a1");
    expect(viewer.isOpen()).toBe(false);
    // The close clears the media face — no ghost asset left behind.
    expect(host.querySelector(".photos-viewer-media")).toBeNull();
  });

  it("a refused restore keeps the viewer open (the asset is still here)", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    const viewer = createAssetViewer(host, {
      id: "w4",
      fetchDetail: async () => detail(),
      neighbors: () => [{ id: "a1" }],
      onRestore: async () => {
        throw new ApiError(409, { code: "PERMISSION_DENIED", message: "photos: restore refused" });
      },
    });
    viewer.open("a1");
    await vi.waitFor(() => {
      if (host.querySelectorAll(".photos-viewer-row").length === 0) {
        throw new Error("detail not loaded yet");
      }
    });
    host.querySelector<HTMLElement>('[data-testid="photos-viewer-restore-w4"]')?.click();
    await new Promise((r) => setTimeout(r, 20));
    expect(viewer.isOpen()).toBe(true);
    viewer.destroy();
  });

  it("download leg rides the streaming original route from open, filename refined by the detail projection", async () => {
    const { host } = await opened();
    const a = host.querySelector<HTMLAnchorElement>('[data-testid="photos-viewer-download-w1"]');
    expect(a).not.toBeNull();
    // Available from open (the streaming route needs only the id).
    expect(a?.getAttribute("href")).toBe("/api/photos/assets/a1/original");
    expect(a?.getAttribute("download")).toBe("beach.jpg");
    // A VIDEO asset downloads its /video route, not the original route.
    const v = await opened(detail({ id: "v1", type: "VIDEO", originalFileName: "clip.mp4" }));
    const va = v.host.querySelector<HTMLAnchorElement>('[data-testid="photos-viewer-download-w1"]');
    // href is the ORIGINAL route for every asset type (the video
    // playback leg is the <video> element's; download is the file leg).
    expect(va?.getAttribute("download")).toBe("clip.mp4");
  });

  it("no injected restore leg → no restore control (never an invented action)", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    const viewer = createAssetViewer(host, {
      id: "w3",
      fetchDetail: async () => detail(),
      neighbors: () => [{ id: "a1" }],
      // No onRestore: the restore leg simply does not exist.
    });
    viewer.open("a1");
    await vi.waitFor(() => {
      if (host.querySelectorAll(".photos-viewer-row").length === 0) {
        throw new Error("detail not loaded yet");
      }
    });
    expect(host.querySelector('[data-testid="photos-viewer-restore-w3"]')).toBeNull();
    viewer.destroy();
  });
});

describe("close paths", () => {
  it("Escape closes; destroy removes the overlay", async () => {
    const { viewer, host } = await opened();
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    expect(viewer.isOpen()).toBe(false);
    viewer.destroy();
    expect(host.querySelector('[data-testid="photos-viewer-w1"]')).toBeNull();
  });
});

describe("dialog focus management (naslo-tmao)", () => {
  /** The element that opened the viewer — the restore target. */
  function openerIn(host: HTMLElement): HTMLButtonElement {
    const opener = document.createElement("button");
    host.append(opener);
    opener.focus();
    return opener;
  }

  function viewerRoot(host: HTMLElement): HTMLElement {
    const root = host.querySelector<HTMLElement>('[data-testid="photos-viewer-w1"]');
    if (root === null) throw new Error("viewer root missing");
    return root;
  }

  it("open moves focus onto the viewer's own affordance (the close button)", async () => {
    const h = harness(detail());
    const opener = openerIn(h.host);
    h.viewer.open("a1");
    const root = viewerRoot(h.host);
    expect(root.contains(document.activeElement)).toBe(true);
    expect(document.activeElement).toBe(h.host.querySelector('[data-testid="photos-viewer-close-w1"]'));
    h.viewer.destroy();
    opener.remove();
  });

  it("close restores focus to the element that held it when the viewer opened", async () => {
    const h = harness(detail());
    const opener = openerIn(h.host);
    h.viewer.open("a1");
    // Focus sits inside the viewer (open() put it there; the manual call
    // keeps this test's red deterministic even against pre-fix code that
    // never moved focus in).
    h.host.querySelector<HTMLElement>('[data-testid="photos-viewer-close-w1"]')?.focus();
    h.viewer.close();
    expect(document.activeElement).toBe(opener);
    h.viewer.destroy();
    opener.remove();
  });

  it("Tab cycles inside the viewer and wraps; focus never leaves the dialog", async () => {
    const h = await opened(); // detail rendered → the restore button joins the cycle
    const root = viewerRoot(h.host);
    const seen: Element[] = [];
    for (let i = 0; i < 24; i += 1) {
      document.dispatchEvent(new KeyboardEvent("keydown", { key: "Tab", cancelable: true }));
      if (!root.contains(document.activeElement)) {
        throw new Error(`Tab escaped the viewer at step ${String(i)} (focused ${document.activeElement?.tagName ?? "none"})`);
      }
      seen.push(document.activeElement as Element);
    }
    const unique = [...new Set(seen)];
    // The cycle actually moves (pre-fix, no trap: focus never left the
    // close button and the "cycle" was one element 24 times).
    expect(unique.length).toBeGreaterThan(1);
    // The walk wrapped back to the first stop.
    expect(seen[unique.length]).toBe(seen[0]);
    // Shift+Tab undoes the last forward step (and stays contained).
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Tab", shiftKey: true, cancelable: true }));
    expect(root.contains(document.activeElement)).toBe(true);
    expect(document.activeElement).toBe(seen[seen.length - 2]);
    h.viewer.destroy();
  });

  it("a closed viewer no longer owns Tab (native browser order resumes)", async () => {
    const h = await opened();
    h.viewer.close();
    const before = document.activeElement;
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Tab", cancelable: true }));
    expect(document.activeElement).toBe(before);
    h.viewer.destroy();
  });

  it("destroy while open removes the trap — focus is not routed into the removed viewer", async () => {
    const h = await opened();
    const root = viewerRoot(h.host);
    h.viewer.destroy();
    expect(root.isConnected).toBe(false);
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Tab", cancelable: true }));
    expect(root.contains(document.activeElement)).toBe(false);
  });
});

describe("keyboard legs via the shortcut registry (naslo-53j.5)", () => {
  it("ArrowLeft/ArrowRight walk the neighbors; a closed viewer never navigates", async () => {
    const { viewer, fetchDetail } = await opened();
    let before = fetchDetail.mock.calls.length;
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowRight", cancelable: true }));
    await vi.waitFor(() => {
      if (!fetchDetail.mock.calls.slice(before).some((c) => c[0] === "a2")) {
        throw new Error("ArrowRight did not open a2 yet");
      }
    });
    before = fetchDetail.mock.calls.length;
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowLeft", cancelable: true }));
    await vi.waitFor(() => {
      if (!fetchDetail.mock.calls.slice(before).some((c) => c[0] === "a1")) {
        throw new Error("ArrowLeft did not open a1 yet");
      }
    });
    viewer.destroy();

    // A viewer that was never opened: its registrations sit behind the
    // active() gate (shortcuts.test.ts pins the gate mechanics; here the
    // observable outcome — no navigation through THIS viewer's deps).
    const fresh = harness(detail());
    expect(fresh.viewer.isOpen()).toBe(false);
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowLeft", cancelable: true }));
    expect(fresh.fetchDetail).not.toHaveBeenCalled();
    fresh.viewer.destroy();
  });

  it("the master switch off silences Escape and arrows; the close button remains", async () => {
    shortcutsEnabledStore.getState().setEnabled(false);
    const { viewer } = await opened();
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", cancelable: true }));
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowRight", cancelable: true }));
    expect(viewer.isOpen()).toBe(true);
    viewer.close(); // pointer path unaffected by the switch
    expect(viewer.isOpen()).toBe(false);
    viewer.destroy();
    shortcutsEnabledStore.getState().setEnabled(true);
    localStorage.removeItem(SHORTCUTS_ENABLED_STORAGE_KEY);
  });
});
