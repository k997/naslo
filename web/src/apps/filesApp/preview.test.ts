/*
 * preview.ts unit pins (naslo-d9x.8). The server's capability report is
 * the ONLY source for which preview entries render (无能力不显示入口) and
 * the server's typed refusals are the ONLY source for failure states —
 * these pins hold the module to both:
 *   - previewFormatOf gates every entry on the capability report (video
 *     off in this build → no video entry), narrows thumbnails to the
 *     server-decodable set (png/jpeg/gif), and renders nothing without a
 *     capability answer;
 *   - loadPreviewCapabilities caches ONE fetch per page load and never
 *     caches a failed fetch (failed evidence is not cached evidence);
 *   - the thumbnail queue runs at the server's generation budget (2), a
 *     settled failure is cached verbatim (no auto-retry), and the bounded
 *     FIFO evicts the oldest object URLs.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  THUMBNAIL_CACHE_LIMIT,
  THUMBNAIL_CONCURRENCY,
  invalidateThumbnails,
  loadPreviewCapabilities,
  previewFormatOf,
  requestThumbnail,
  resetPreviewCapabilitiesForTest,
  resetThumbnailsForTest,
  thumbnailKey,
  thumbnailState,
  type ThumbnailState,
} from "./preview.ts";
import { GRID_MAX_ITEMS } from "./filesApp.ts";
import type { PreviewCapabilities } from "../../api/files.ts";

const fetchMock = vi.fn<(input: unknown, init?: RequestInit) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function caps(over: Partial<PreviewCapabilities> = {}): PreviewCapabilities {
  return {
    preview: { image: true, text: true, video: false },
    thumbnail: { image: true },
    limits: { maxPreviewBytes: 64 << 20, maxTextSampleBytes: 256 << 10, maxThumbnailSourceBytes: 32 << 20 },
    office: { available: false, formats: [] },
    extract: false,
    ...over,
  };
}

beforeEach(() => {
  resetPreviewCapabilitiesForTest();
  resetThumbnailsForTest();
  vi.stubGlobal("fetch", fetchMock);
});

afterEach(() => {
  resetThumbnailsForTest();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("previewFormatOf (capability-gated entries)", () => {
  it("answers null without a capability report (no entry, no guess)", () => {
    expect(previewFormatOf("a.png", null)).toBeNull();
  });

  it("gates each kind on the report's flags", () => {
    expect(previewFormatOf("a.png", caps())).toEqual({ kind: "image", thumbnail: true });
    expect(previewFormatOf("notes.md", caps())).toEqual({ kind: "text", thumbnail: false });
    // 本构建 video:false → no video entry (无能力不显示入口).
    expect(previewFormatOf("clip.mp4", caps())).toBeNull();
    expect(previewFormatOf("clip.mp4", caps({ preview: { image: true, text: true, video: true } })))
      .toEqual({ kind: "video", thumbnail: false });
    // Capability off per kind: the entry disappears, not a disabled button.
    expect(previewFormatOf("a.png", caps({ preview: { image: false, text: true, video: false } }))).toBeNull();
    expect(previewFormatOf("a.png", caps({ thumbnail: { image: false } })))
      .toEqual({ kind: "image", thumbnail: false });
  });

  it("narrows thumbnails to the server-decodable set (png/jpeg/gif)", () => {
    // webp/bmp/ico preview as bytes (the browser decodes) but never get a
    // server thumbnail — firing requests the server must refuse would
    // manufacture fake failure states for every row.
    expect(previewFormatOf("a.webp", caps())).toEqual({ kind: "image", thumbnail: false });
    expect(previewFormatOf("a.bmp", caps())).toEqual({ kind: "image", thumbnail: false });
    expect(previewFormatOf("a.jpg", caps())).toEqual({ kind: "image", thumbnail: true });
    expect(previewFormatOf("a.JPEG", caps())).toEqual({ kind: "image", thumbnail: true });
    expect(previewFormatOf("a.gif", caps())).toEqual({ kind: "image", thumbnail: true });
  });

  it("answers null for non-preview names (no ext, dotfile, unknown ext)", () => {
    expect(previewFormatOf("Makefile", caps())).toBeNull();
    expect(previewFormatOf(".hidden", caps())).toBeNull();
    expect(previewFormatOf("archive.tar.gz", caps())).toBeNull();
    expect(previewFormatOf("blob.", caps())).toBeNull();
  });

  it("answers audio extension-driven, without any capability flag (naslo-btdnk)", () => {
    // No report yet → the audio entry still renders (the report has no
    // audio axis; the entry is the extension itself).
    expect(previewFormatOf("track.mp3", null)).toEqual({ kind: "audio", thumbnail: false });
    expect(previewFormatOf("track.FLAC", caps())).toEqual({ kind: "audio", thumbnail: false });
    expect(previewFormatOf("voice-memo.m4a", caps())).toEqual({ kind: "audio", thumbnail: false });
    // Never a server thumbnail: firing thumbnail requests for audio would
    // manufacture fake failure states (the server refuses non-images).
    expect(previewFormatOf("track.mp3", caps({ thumbnail: { image: true } }))?.thumbnail).toBe(false);
    // Dotfiles and extension-less names stay outside (the ext gate runs
    // first — ".mp3" as a whole NAME has no extension).
    expect(previewFormatOf(".mp3", caps())).toBeNull();
    expect(previewFormatOf("vinyl", caps())).toBeNull();
  });
});

describe("loadPreviewCapabilities (one fetch per page load)", () => {
  it("caches the report across calls and obeys video:false as product data", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, caps()),
    );
    const first = await loadPreviewCapabilities();
    const second = await loadPreviewCapabilities();
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(second).toBe(first);
    expect(second.preview.video).toBe(false);
    expect(String(fetchMock.mock.calls[0]?.[0])).toBe("/api/v1/files/preview/capabilities");
  });

  it("never caches a failed fetch — the next call retries", async () => {
    fetchMock.mockImplementationOnce(async () => jsonResponse(503, { error: { code: "SERVER_BUSY", message: "busy" } }));
    await expect(loadPreviewCapabilities()).rejects.toMatchObject({ code: "SERVER_BUSY" });
    fetchMock.mockImplementation(async () => jsonResponse(200, caps()));
    const report = await loadPreviewCapabilities();
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(report.preview.image).toBe(true);
  });
});

describe("thumbnail queue + cache", () => {
  /** A fetch mock that parks each call until released; in-flight calls are
   * observable through `parked` and resolved via release(). */
  function parkableFetch(): {
    parked: Array<() => void>;
    release: (n?: number) => void;
  } {
    const parked: Array<() => void> = [];
    fetchMock.mockImplementation(
      () =>
        new Promise<Response>((resolve) => {
          parked.push(() => resolve(new Response(new Uint8Array([1]), { status: 200 })));
        }),
    );
    return {
      parked,
      release: (n = 1) => {
        for (let i = 0; i < n; i++) parked.shift()?.();
      },
    };
  }

  it("runs at most THUMBNAIL_CONCURRENCY in flight and dedups queued keys", async () => {
    const { parked } = parkableFetch();
    const k1 = requestThumbnail("main", "pics/a.png", "m1", undefined);
    const k2 = requestThumbnail("main", "pics/b.png", "m1", undefined);
    const k1again = requestThumbnail("main", "pics/a.png", "m1", undefined);
    expect(k1again).toBe(k1);
    await Promise.resolve();
    expect(parked).toHaveLength(THUMBNAIL_CONCURRENCY);
    expect(fetchMock).toHaveBeenCalledTimes(2); // dedup: a,b not a,a
    expect(thumbnailState(k1)).toEqual({ state: "loading" });
    expect(k2).toBe(thumbnailKey("main", "pics/b.png", "m1"));
  });

  it("settles ok with an object URL and notifies the listener", async () => {
    const { release } = parkableFetch();
    const urls: string[] = [];
    class StubURL extends URL {}
    Object.assign(StubURL, {
      createObjectURL: (blob: Blob) => `blob:${String(blob.size)}`,
      revokeObjectURL: (url: string) => urls.push(`revoke:${url}`),
    });
    vi.stubGlobal("URL", StubURL);
    const seen: string[] = [];
    const key = requestThumbnail("main", "pics/ok.png", "m1", "tok-1", (changed) => seen.push(changed));
    release(1);
    await vi.waitFor(() => expect(seen).toEqual([key]));
    const state = thumbnailState(key);
    expect(state).toMatchObject({ state: "ok", url: "blob:1" });
    // The token rides the request body (drift check is the server's).
    const body = JSON.parse(String(fetchMock.mock.calls[0]?.[1]?.body)) as Record<string, unknown>;
    expect(body).toEqual({ rootId: "main", path: "pics/ok.png", objectToken: "tok-1" });
    // A settled key never refires (the cache answers).
    requestThumbnail("main", "pics/ok.png", "m1", "tok-1");
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(urls).toEqual([]); // nothing revoked yet
  });

  it("caches a failure verbatim — no auto-retry, the marker stays", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(503, { error: { code: "SERVER_BUSY", message: "content: budget in use" } }),
    );
    const seen: string[] = [];
    const key = requestThumbnail("main", "pics/busy.png", "m1", undefined, (changed) => seen.push(changed));
    await vi.waitFor(() => expect(seen).toEqual([key]));
    const state: ThumbnailState | undefined = thumbnailState(key);
    expect(state).toMatchObject({
      state: "failed",
      code: "SERVER_BUSY",
      message: "content: budget in use",
    });
    // The failed state IS the cache entry: a re-request answers from it
    // instead of silently refiring (visible failure, not a spinning row).
    requestThumbnail("main", "pics/busy.png", "m1", undefined);
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it("evicts the oldest entries FIFO past the cache bound, revoking URLs", async () => {
    const released: string[] = [];
    class StubURL extends URL {}
    Object.assign(StubURL, {
      createObjectURL: (blob: Blob) => `blob:${String(blob.size)}`,
      revokeObjectURL: (url: string) => released.push(url),
    });
    vi.stubGlobal("URL", StubURL);
    fetchMock.mockImplementation(async () => new Response(new Uint8Array([1]), { status: 200 }));
    const keys: string[] = [];
    for (let i = 0; i <= THUMBNAIL_CACHE_LIMIT; i++) {
      keys.push(requestThumbnail("main", `pics/${String(i)}.png`, "m1", undefined));
    }
    const firstKey = keys[0] ?? "";
    const lastKey = keys[keys.length - 1] ?? "";
    await vi.waitFor(() => expect(thumbnailState(lastKey)?.state).toBe("ok"));
    // The first key was evicted (2 entries over: limit+1 pushes while the
    // bound holds the newest THUMBNAIL_CACHE_LIMIT); its URL was revoked,
    // not leaked. This pins the FIFO eviction DECISION (naslo-2f3p): past
    // the bound the oldest settled entry still leaves, URL revoked.
    expect(thumbnailState(firstKey)).toBeUndefined();
    expect(released).toContain("blob:1");
    expect(thumbnailState(lastKey)).toMatchObject({ state: "ok" });
  });

  it("notifies EVERY live listener of a shared in-flight key (two windows, one directory)", async () => {
    class StubURL extends URL {}
    Object.assign(StubURL, {
      createObjectURL: () => "blob:shared",
      revokeObjectURL: () => undefined,
    });
    vi.stubGlobal("URL", StubURL);
    // naslo-2f3p defect 1: a second Files window rendering the SAME entry
    // while its thumbnail is in flight registered its completion callback on
    // an already-queued key — the single-slot listener map dropped it, so the
    // second (or first, by render order) window's cell stayed "loading" until
    // an unrelated repaint. Both windows must hear the settle.
    const { release } = parkableFetch();
    const seenA: string[] = [];
    const seenB: string[] = [];
    const key = requestThumbnail("main", "pics/shared.png", "m1", undefined, (changed) => seenA.push(changed));
    // The second window renders while the fetch is still parked.
    requestThumbnail("main", "pics/shared.png", "m1", undefined, (changed) => seenB.push(changed));
    release(1);
    await vi.waitFor(() => expect(seenA).toEqual([key]));
    await vi.waitFor(() => expect(seenB).toEqual([key]));
    expect(thumbnailState(key)).toMatchObject({ state: "ok" });
    // One fetch serves both windows (dedup is per content key).
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it("a full files-grid burst never evicts its own head (grid cap, no scroll-refetch churn)", async () => {
    // naslo-2f3p defect 2, the measured evidence: the grid enqueues up to
    // GRID_MAX_ITEMS (500) thumbnail requests at once; at a bound below that,
    // the burst's own settling tail evicted the head rows, so scrolling back
    // to the top was a per-row cache miss — refetch churn against the
    // server's 2-slot generation budget.
    class StubURL extends URL {}
    Object.assign(StubURL, {
      createObjectURL: (blob: Blob) => `blob:${String(blob.size)}`,
      revokeObjectURL: () => undefined,
    });
    vi.stubGlobal("URL", StubURL);
    fetchMock.mockImplementation(async () => new Response(new Uint8Array([1]), { status: 200 }));
    const keys: string[] = [];
    for (let i = 0; i < GRID_MAX_ITEMS; i++) {
      keys.push(requestThumbnail("main", `pics/${String(i)}.png`, "m1", undefined));
    }
    const headKey = keys[0] ?? "";
    const tailKey = keys[keys.length - 1] ?? "";
    await vi.waitFor(() => expect(thumbnailState(tailKey)?.state).toBe("ok"), { timeout: 5000 });
    // The bound must cover the grid's honest cap: the head rows the user
    // scrolls back to stay cached (settled, no refetch on re-request).
    expect(THUMBNAIL_CACHE_LIMIT).toBeGreaterThanOrEqual(GRID_MAX_ITEMS);
    expect(thumbnailState(headKey)).toMatchObject({ state: "ok" });
    requestThumbnail("main", "pics/0.png", "m1", undefined);
    expect(fetchMock).toHaveBeenCalledTimes(GRID_MAX_ITEMS);
  });
});

describe("thumbnail content identity (naslo-lh0b)", () => {
  it("keys an entry by (root, wire path, modTime)", () => {
    expect(thumbnailKey("main", "pics/a.png", "2026-01-01T00:00:00Z")).toBe(
      "main\u0000pics/a.png\u00002026-01-01T00:00:00Z",
    );
  });

  it("refires the fetch when a same-name relist carries a new modTime", async () => {
    // The wire's modTime is the content-identity word (the photosApp
    // thumbhash version key is the precedent): a same-name replacement
    // lands on a fresh key, so the row re-render fetches the REPLACED
    // file's thumbnail instead of serving the old blob until FIFO
    // eviction.
    class StubURL extends URL {}
    Object.assign(StubURL, {
      createObjectURL: () => "blob:1",
      revokeObjectURL: () => undefined,
    });
    vi.stubGlobal("URL", StubURL);
    fetchMock.mockImplementation(async () => new Response(new Uint8Array([1]), { status: 200 }));
    const oldKey = requestThumbnail("main", "pics/a.png", "2026-01-01T00:00:00Z", undefined);
    await vi.waitFor(() => expect(thumbnailState(oldKey)?.state).toBe("ok"));
    expect(fetchMock).toHaveBeenCalledTimes(1);
    // The relist arrives: same path, new modTime.
    const newKey = requestThumbnail("main", "pics/a.png", "2026-01-02T00:00:00Z", undefined);
    expect(newKey).not.toBe(oldKey);
    expect(fetchMock).toHaveBeenCalledTimes(2);
    await vi.waitFor(() => expect(thumbnailState(newKey)?.state).toBe("ok"));
    // The identical (root, path, modTime) still dedups.
    requestThumbnail("main", "pics/a.png", "2026-01-02T00:00:00Z", undefined);
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it("invalidateThumbnails drops and revokes what the fresh listing does not confirm, sparing other directories", async () => {
    class StubURL extends URL {}
    const revoked: string[] = [];
    let n = 0;
    Object.assign(StubURL, {
      createObjectURL: () => `blob:gen-${String(++n)}`,
      revokeObjectURL: (url: string) => revoked.push(url),
    });
    vi.stubGlobal("URL", StubURL);
    fetchMock.mockImplementation(async () => new Response(new Uint8Array([1]), { status: 200 }));
    const staleKey = requestThumbnail("main", "pics/old.png", "m1", undefined);
    const keepKey = requestThumbnail("main", "pics/keep.png", "m1", undefined);
    const otherKey = requestThumbnail("main", "other/x.png", "m1", undefined);
    await vi.waitFor(() => expect(thumbnailState(otherKey)?.state).toBe("ok"));
    // The relist of pics/ confirms only keep.png@m1; old.png is gone.
    const dropped = invalidateThumbnails(
      "main",
      (path, modTime) => path === "pics/old.png" && modTime === "m1",
    );
    expect(dropped).toBe(1);
    expect(thumbnailState(staleKey)).toBeUndefined();
    expect(revoked).toContain("blob:gen-1");
    expect(thumbnailState(keepKey)).toMatchObject({ state: "ok" });
    // Another directory's entries are not this listing's evidence to judge.
    expect(thumbnailState(otherKey)).toMatchObject({ state: "ok" });
    // Another root is untouched even at the same path.
    const otherRootKey = requestThumbnail("spare", "pics/old.png", "m1", undefined);
    await vi.waitFor(() => expect(thumbnailState(otherRootKey)?.state).toBe("ok"));
    invalidateThumbnails("spare", () => true);
    expect(thumbnailState(otherRootKey)).toBeUndefined();
    expect(thumbnailState(keepKey)).toMatchObject({ state: "ok" });
  });
});
