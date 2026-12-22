/*
 * Photos App shell pins (naslo-6xx.5.1.1): root testid contract, view
 * tabs, timeline bucket loading (per-bucket wire face, never a client
 * index), favorites via favorite=true search, trash honest scope
 * (restore ids + strong-confirmed empty), uploads panel binding, and the
 * module's copy-key guard against both catalogs.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderPhotosApp, PHOTOS_COPY_KEYS, PHOTOS_VIEW_IDS, PHOTOS_CELL_PX } from "./photosApp.ts";
import { uploadQueueStore } from "./uploadQueue.ts";
import { translate, en } from "../../i18n.ts";
import { sessionStore } from "../../store/session.ts";
import { windowManager } from "../../wm/windowManager.ts";
import type { WindowRecord } from "../../wm/types.ts";

type FetchCall = { url: string; init: RequestInit };

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();

class FakeEventSource {
  static instances: FakeEventSource[] = [];
  readonly listeners = new Map<string, Set<(event: MessageEvent) => void>>();
  closed = false;

  constructor(_url: string) {
    FakeEventSource.instances.push(this);
  }

  addEventListener(type: string, listener: (event: MessageEvent) => void): void {
    const listeners = this.listeners.get(type) ?? new Set();
    listeners.add(listener);
    this.listeners.set(type, listeners);
  }

  close(): void {
    this.closed = true;
  }

  emit(type: string, data = "{}"): void {
    const event = new MessageEvent(type, { data });
    for (const listener of this.listeners.get(type) ?? []) listener(event);
  }
}

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function calls(): FetchCall[] {
  return fetchMock.mock.calls.map((c) => ({ url: String(c[0]), init: c[1] as RequestInit }));
}

function findCall(prefix: string): FetchCall {
  const call = calls().find((c) => c.url.startsWith(prefix));
  if (call === undefined) throw new Error(`no call to ${prefix}`);
  return call;
}

function bodyOf(call: FetchCall): Record<string, unknown> {
  const raw = call.init.body;
  return typeof raw === "string" ? (JSON.parse(raw) as Record<string, unknown>) : {};
}

async function waitFor(predicate: () => boolean): Promise<void> {
  await vi.waitFor(() => {
    if (!predicate()) throw new Error("condition not met yet");
  });
}

function record(): WindowRecord {
  return {
    id: "w1",
    appId: "photos",
    resourceKey: "",
    status: "normal" as const,
    geometry: { x: 0, y: 0, w: 800, h: 600 },
    restoreGeometry: null,
    z: 1,
  };
}

/** jsdom has no layout: feed the timeline scroller a viewport height
 * directly (the same discipline as virtualList.test.ts /
 * timelineGrid.test.ts — exactly the input the grid math consumes).
 * Call right after the app is mounted, BEFORE the buckets fetch lands,
 * so the grid's first recompute sees a real viewport. */
function giveTimelineAViewport(box: HTMLElement): void {
  const scroller = box.querySelector('[data-testid^="photos-timeline-"]');
  if (scroller === null) throw new Error("timeline scroller missing");
  Object.defineProperty(scroller, "clientHeight", { configurable: true, value: 2000 });
}

/** Happy wire: two buckets; per-bucket asset fetches; search legs. */
function happyWire(): void {
  fetchMock.mockImplementation(async (input) => {
    const url = String(input);
    if (url === "/api/photos/timeline/buckets") {
      return jsonResponse(200, { buckets: [{ timeBucket: "2026-08", count: 2 }, { timeBucket: "2026-09", count: 1 }] });
    }
    if (url === "/api/photos/timeline/bucket?timeBucket=2026-08") {
      return jsonResponse(200, { timeBucket: "2026-08", count: 2, assets: [{ id: "a1" }, { id: "a2" }] });
    }
    if (url === "/api/photos/timeline/bucket?timeBucket=2026-09") {
      return jsonResponse(200, { timeBucket: "2026-09", count: 1, assets: [{ id: "a3" }] });
    }
    if (url === "/api/photos/search") {
      return jsonResponse(200, { assets: [{ id: "a1", type: "IMAGE", isFavorite: true }] });
    }
    if (url === "/api/photos/assets/a1") {
      return jsonResponse(200, { id: "a1", type: "IMAGE", originalFileName: "a1.jpg", isFavorite: false });
    }
    return jsonResponse(500, { error: { code: "INTERNAL", message: "unexpected" } });
  });
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  vi.stubGlobal("EventSource", FakeEventSource);
  fetchMock.mockReset();
  FakeEventSource.instances = [];
  windowManager.getState().closeAll();
  document.cookie = "naslo_csrf=csrf-abc-123";
  uploadQueueStore.setState({ items: [] });
});

afterEach(() => {
  windowManager.getState().closeAll();
  vi.unstubAllGlobals();
  document.cookie = "naslo_csrf=; Max-Age=0";
  document.body.replaceChildren();
});

describe("shell contract", () => {
  // naslo-ecpcn ②:库管理按钮按服务器投影角色裁剪(非管理不渲染恒 403 的
  // 入口);视图拿到的是 app 装配的 adminVisible 事实,不是视图自己猜的。
  it("passes the session role into the Libraries view: management verbs only for ADMIN", async () => {
    sessionStore.getState().reset();
    fetchMock.mockImplementation(async (input) => {
      const url = String(input);
      if (url === "/api/photos/timeline/buckets") return jsonResponse(200, { buckets: [] });
      if (url === "/api/photos/libraries") {
        return jsonResponse(200, {
          libraries: [{ id: "lib-1", name: "Archive", ownerId: "naslo-user-2", importPaths: ["/naslo/photos/external/sf-1"], assetCount: 1 }],
        });
      }
      return jsonResponse(500, { error: { code: "INTERNAL", message: "unexpected" } });
    });
    const box = renderPhotosApp(record());
    document.body.append(box);
    box.querySelector<HTMLElement>('[data-testid="photos-tab-libraries-w1"]')?.click();
    await waitFor(() => box.querySelector('[data-testid="photos-library-lib-1"]') !== null);
    expect(box.querySelector('[data-testid="photos-library-create-w1"]')).toBeNull();
    expect(box.querySelector('[data-testid="photos-library-scan-lib-1"]')).toBeNull();
    expect(box.querySelector('[data-testid="photos-library-delete-lib-1"]')).toBeNull();
    sessionStore.getState().setRole("ADMIN");
    const adminBox = renderPhotosApp({ ...record(), id: "w2" });
    document.body.append(adminBox);
    adminBox.querySelector<HTMLElement>('[data-testid="photos-tab-libraries-w2"]')?.click();
    await waitFor(() => adminBox.querySelector('[data-testid="photos-library-lib-1"]') !== null);
    expect(adminBox.querySelector('[data-testid="photos-library-create-w2"]')).not.toBeNull();
    expect(adminBox.querySelector('[data-testid="photos-library-scan-lib-1"]')).not.toBeNull();
    sessionStore.getState().reset();
  });

  it("root testid + one tab per view; timeline is the initial view", async () => {
    happyWire();
    const box = renderPhotosApp(record());
    document.body.append(box);
    giveTimelineAViewport(box);
    expect(box.getAttribute("data-testid")).toBe("app-photos-w1");
    for (const view of PHOTOS_VIEW_IDS) {
      expect(box.querySelector(`[data-testid="photos-tab-${view}-w1"]`)).not.toBeNull();
    }
    await waitFor(() => box.querySelector('[data-testid="photos-cell-2026-08-0"]') !== null);
    expect(box.querySelector('[data-testid="photos-tab-timeline-w1"]')?.className).toContain("photos-tab-active");
  });

  it("toolbar splits tabs (left) from verbs (right); upload is the filled verb, the queue switch is an aria toggle", () => {
    happyWire();
    const box = renderPhotosApp(record());
    document.body.append(box);
    // Two groups: the tablist wraps ONLY tabs; the verbs cluster is its own block.
    const tabs = box.querySelector('[role="tablist"]');
    expect(tabs?.className).toContain("photos-tabs");
    expect(tabs?.querySelectorAll('[role="tab"]')).toHaveLength(PHOTOS_VIEW_IDS.length);
    expect(tabs?.querySelector(".photos-button")).toBeNull();

    const upload = box.querySelector<HTMLElement>('[data-testid="photos-upload-w1"]');
    expect(upload?.className).toContain("photos-button-primary");
    expect(upload?.getAttribute("aria-label")).toBe(translate("en", "photos.upload.aria"));

    const toggle = box.querySelector<HTMLElement>('[data-testid="photos-uploads-toggle-w1"]');
    // Icon-only: the queue word lives in the aria label, not the text.
    expect(toggle?.textContent?.trim()).toBe("");
    expect(toggle?.getAttribute("aria-label")).toBe(translate("en", "photos.upload.queueTitle"));
    expect(toggle?.getAttribute("aria-expanded")).toBe("false");
    expect(toggle?.getAttribute("aria-controls")).toBe("photos-uploads-w1");
    toggle?.click();
    expect(toggle?.getAttribute("aria-expanded")).toBe("true");
    expect(box.querySelector('[data-testid="photos-uploads-w1"]')?.getAttribute("style")).not.toBe("display: none");
    toggle?.click();
    expect(toggle?.getAttribute("aria-expanded")).toBe("false");
  });

  it("module copy keys all resolve in both locales (zh differs from en)", () => {
    expect(PHOTOS_COPY_KEYS.length).toBeGreaterThan(50);
    for (const key of PHOTOS_COPY_KEYS) {
      expect(translate("en", key), `en ${key}`).toBeTypeOf("string");
      expect(translate("zh", key), `zh ${key}`).toBeTypeOf("string");
      expect(translate("zh", key), `zh ${key}`).not.toBe(en[key]);
    }
  });
});

describe("timeline", () => {
  it("refreshes the active timeline on SSE and local done/duplicate without switching views", async () => {
    let bucketRequests = 0;
    let uploadChecks = 0;
    fetchMock.mockImplementation(async (input, init) => {
      const url = String(input);
      if (url === "/api/photos/timeline/buckets") {
        bucketRequests += 1;
        const month = ["2026-08", "2026-09", "2026-10", "2026-11"][bucketRequests - 1] ?? "2026-12";
        return jsonResponse(200, { buckets: [{ timeBucket: month, count: 1 }] });
      }
      if (url.startsWith("/api/photos/timeline/bucket?")) {
        const month = new URL(url, "https://x.local").searchParams.get("timeBucket") ?? "unknown";
        return jsonResponse(200, { timeBucket: month, count: 1, assets: [{ id: `asset-${month}` }] });
      }
      if (url.startsWith("/api/photos/uploads/check")) {
        uploadChecks += 1;
        const requestBody = (init as RequestInit | undefined)?.body;
        const body = JSON.parse(typeof requestBody === "string" ? requestBody : "{}") as {
          assets?: Array<{ id?: string }>;
        };
        // Wire key is `id` (photos.go PhotosUploadCheckEntry.ID — the
        // queue correlates on it; naslo-kjrfj).
        return jsonResponse(200, {
          results: (body.assets ?? []).map((asset) => ({ id: asset.id ?? "", duplicate: uploadChecks > 1 })),
        });
      }
      if (url.startsWith("/api/photos/uploads?")) return jsonResponse(201, { id: "uploaded-asset", status: "created" });
      return jsonResponse(500, { error: { code: "INTERNAL", message: `unexpected ${url}` } });
    });

    const box = renderPhotosApp(record());
    document.body.append(box);
    giveTimelineAViewport(box);
    const scroller = box.querySelector('[data-testid="photos-timeline-w1"]');
    if (scroller === null) throw new Error("timeline scroller missing");
    await waitFor(() => box.querySelector('[data-testid="photos-cell-2026-08-0"]') !== null);

    const source = FakeEventSource.instances[0];
    if (source === undefined) throw new Error("Photos SSE source missing");
    source.emit("photos.changed");
    await waitFor(() => bucketRequests === 2 && box.querySelector('[data-testid="photos-cell-2026-09-0"]') !== null);
    expect(box.querySelector('[data-testid="photos-timeline-w1"]')).toBe(scroller);
    expect(box.querySelector('[data-testid="photos-tab-timeline-w1"]')?.className).toContain("photos-tab-active");

    uploadQueueStore.getState().enqueue([new File(["done bytes"], "done.txt", { type: "text/plain" })]);
    await waitFor(() => uploadQueueStore.getState().list()[0]?.state === "done");
    await waitFor(() => bucketRequests === 3 && box.querySelector('[data-testid="photos-cell-2026-10-0"]') !== null);
    expect(box.querySelector('[data-testid="photos-timeline-w1"]')).toBe(scroller);
    expect(box.querySelector('[data-testid="photos-tab-timeline-w1"]')?.className).toContain("photos-tab-active");

    uploadQueueStore.getState().enqueue([new File(["duplicate bytes"], "duplicate.txt", { type: "text/plain" })]);
    await waitFor(() => uploadQueueStore.getState().list()[1]?.state === "duplicate");
    await waitFor(() => bucketRequests === 4 && box.querySelector('[data-testid="photos-cell-2026-11-0"]') !== null);
    expect(box.querySelector('[data-testid="photos-timeline-w1"]')).toBe(scroller);
    expect(box.querySelector('[data-testid="photos-tab-timeline-w1"]')?.className).toContain("photos-tab-active");
  });

  it("loads buckets once, then fetches each visible bucket's assets and renders cells", async () => {
    happyWire();
    const box = renderPhotosApp(record());
    document.body.append(box);
    giveTimelineAViewport(box);
    await waitFor(() => box.querySelector('[data-testid="photos-cell-2026-08-0"]') !== null);
    // Bucket 2026-08 loaded → cells carry the real asset ids.
    expect(box.querySelector('[data-asset-id="a1"]')).not.toBeNull();
    await waitFor(() => box.querySelector('[data-testid="photos-cell-2026-09-0"] img') !== null);
    // Exact per-bucket calls ("/buckets" shares the prefix — the ? guards it).
    const bucketCalls = calls().filter((c) => c.url.startsWith("/api/photos/timeline/bucket?"));
    expect(bucketCalls.length).toBe(2);
    expect(findCall("/api/photos/timeline/bucket?timeBucket=2026-08")).toBeDefined();
    expect(findCall("/api/photos/timeline/bucket?timeBucket=2026-09")).toBeDefined();

    // A cell click opens the viewer with the flat bucket context.
    const cell = box.querySelector<HTMLElement>('[data-testid="photos-cell-2026-08-0"]');
    cell?.click();
    await waitFor(() => box.querySelector('[data-testid="photos-viewer-w1"]')?.getAttribute("style") !== "display: none");
    // The viewer fetches the detail projection.
    await waitFor(() => calls().some((c) => c.url === "/api/photos/assets/a1") === true);
  });

  it("timeline cells attach c=<thumbhash> when the bucket projection carries the word; bare refs stay bare (naslo-p72a)", async () => {
    // The upstream thumbnail answer is hard-cached (max-age=86400 + SWR,
    // live-pinned v3.2.4): c=<thumbhash> is the only staleness guard on
    // this face. Attach exactly when the ref carries the word; absence is
    // honesty, never an invented key.
    fetchMock.mockImplementation(async (input) => {
      const url = String(input);
      if (url === "/api/photos/timeline/buckets") {
        return jsonResponse(200, { buckets: [{ timeBucket: "2026-08", count: 2 }] });
      }
      if (url === "/api/photos/timeline/bucket?timeBucket=2026-08") {
        return jsonResponse(200, {
          timeBucket: "2026-08",
          count: 2,
          assets: [{ id: "a1", thumbhash: "QUJD" }, { id: "a2" }],
        });
      }
      return jsonResponse(500, { error: { code: "INTERNAL", message: "unexpected" } });
    });
    const box = renderPhotosApp(record());
    document.body.append(box);
    giveTimelineAViewport(box);
    await waitFor(() => box.querySelector('[data-testid="photos-cell-2026-08-0"] img') !== null);
    expect(box.querySelector('[data-testid="photos-cell-2026-08-0"] img')?.getAttribute("src")).toBe(
      "/api/photos/assets/a1/thumbnail?size=thumbnail&c=QUJD",
    );
    await waitFor(() => box.querySelector('[data-testid="photos-cell-2026-08-1"] img') !== null);
    expect(box.querySelector('[data-testid="photos-cell-2026-08-1"] img')?.getAttribute("src")).toBe(
      "/api/photos/assets/a2/thumbnail?size=thumbnail",
    );
  });

  it("a bucket refusal renders the verbatim answer without killing the grid", async () => {
    fetchMock.mockImplementation(async (input) => {
      const url = String(input);
      if (url === "/api/photos/timeline/buckets") {
        return jsonResponse(200, { buckets: [{ timeBucket: "2026-08", count: 2 }] });
      }
      if (url.startsWith("/api/photos/timeline/bucket")) {
        return jsonResponse(403, { error: { code: "PERMISSION_DENIED", message: "immich denied the request" } });
      }
      return jsonResponse(500, { error: { code: "INTERNAL", message: "unexpected" } });
    });
    const box = renderPhotosApp(record());
    document.body.append(box);
    giveTimelineAViewport(box);
    await waitFor(() => (box.querySelector('[data-testid="photos-timeline-note-w1"]')?.textContent ?? "").length > 0);
    const note = box.querySelector('[data-testid="photos-timeline-note-w1"]')?.textContent ?? "";
    expect(note).toContain("2026-08");
    expect(note).toContain("PERMISSION_DENIED");
    expect(note).toContain("immich denied the request");
    // The scroller itself stays (honest degradation, not a dead view).
    expect(box.querySelector('[data-testid="photos-timeline-w1"]')).not.toBeNull();
  });

  it("timeline constants match the CSS geometry contract", () => {
    // PHOTOS_CELL_PX feeds inline cell sizing; the header height lives in
    // timelineGrid (pinned there). Here: the cell size is a sane square.
    expect(PHOTOS_CELL_PX).toBeGreaterThan(0);
  });

  it("a failed thumbnail flips the cell to data-thumb-state=failed (naslo-fbsv ④)", async () => {
    // A 404/401 thumbnail answer renders as a marked failure — never the
    // same empty box as the unloaded placeholder (no retry confusion).
    happyWire();
    const box = renderPhotosApp(record());
    document.body.append(box);
    giveTimelineAViewport(box);
    await waitFor(() => box.querySelector('[data-testid="photos-cell-2026-08-0"] img') !== null);
    const cell = box.querySelector<HTMLElement>('[data-testid="photos-cell-2026-08-0"]');
    if (cell === null) throw new Error("cell missing");
    const img = cell.querySelector("img");
    if (img === null) throw new Error("img missing");
    expect(cell.getAttribute("data-thumb-state")).toBeNull();
    img.dispatchEvent(new Event("error"));
    expect(cell.getAttribute("data-thumb-state")).toBe("failed");
  });

  it("unloaded assets render empty placeholders; the arriving bucket paints the imgs (naslo-fbsv ③)", async () => {
    // The placeholder/loaded fork in renderCell: the grid paints as soon
    // as the buckets list lands, so a cell whose bucket fetch is still in
    // flight must be an EMPTY placeholder (no img) — and the same flat
    // cell re-renders with the img once the assets arrive.
    // (Object-held resolve: TS control flow would narrow a bare `let`
    // assigned inside a closure to never at the call site.)
    const pendingBucket: { release: ((response: Response) => void) | null } = { release: null };
    fetchMock.mockImplementation(async (input) => {
      const url = String(input);
      if (url === "/api/photos/timeline/buckets") {
        return jsonResponse(200, { buckets: [{ timeBucket: "2026-08", count: 2 }] });
      }
      if (url === "/api/photos/timeline/bucket?timeBucket=2026-08") {
        return new Promise<Response>((resolve) => {
          pendingBucket.release = resolve;
        });
      }
      return jsonResponse(500, { error: { code: "INTERNAL", message: "unexpected" } });
    });
    const box = renderPhotosApp(record());
    document.body.append(box);
    giveTimelineAViewport(box);
    // Cells painted while the bucket fetch is pending: bare placeholders.
    await waitFor(() => box.querySelector('[data-testid="photos-cell-2026-08-1"]') !== null);
    expect(box.querySelector('[data-testid="photos-cell-2026-08-0"] img')).toBeNull();
    expect(box.querySelector('[data-testid="photos-cell-2026-08-1"] img')).toBeNull();
    // Assets arrive → the same cells re-render with imgs.
    pendingBucket.release?.(jsonResponse(200, { timeBucket: "2026-08", count: 2, assets: [{ id: "a1" }, { id: "a2" }] }));
    await waitFor(() => box.querySelector('[data-testid="photos-cell-2026-08-0"] img') !== null);
    await waitFor(() => box.querySelector('[data-testid="photos-cell-2026-08-1"] img') !== null);
  });

  it("an empty library renders the honest empty state, never a bare grid rectangle (naslo-ihh0)", async () => {
    // buckets:[] is the wire's "no photos at all": the view must answer
    // with the shared centered empty face — not a 0-row scroll rectangle
    // that reads as loading-forever.
    fetchMock.mockImplementation(async (input) => {
      if (String(input) === "/api/photos/timeline/buckets") return jsonResponse(200, { buckets: [] });
      return jsonResponse(500, { error: { code: "INTERNAL", message: "unexpected" } });
    });
    const box = renderPhotosApp(record());
    document.body.append(box);
    giveTimelineAViewport(box);
    await waitFor(() => box.querySelector('[data-testid="photos-empty-timeline-w1"]') !== null);
    expect(box.querySelector('[data-testid="photos-empty-timeline-w1"]')?.querySelector(".photos-empty-art")).not.toBeNull();
    // No cell ever renders: the empty answer does not paint a grid.
    expect(box.querySelector('[data-testid^="photos-cell-"]')).toBeNull();
  });
});

describe("viewer flat context order (naslo-jatf)", () => {
  it("flatContext walks the SERVER bucket order, not per-bucket fetch completion order", async () => {
    // Wire: server buckets [2026-08 (A: a1,a2), 2026-09 (B: a3)]; bucket
    // B's asset fetch resolves immediately while A's is HELD — the exact
    // completion order a mid-scroll refresh or a drag-to-bottom mount
    // produces. bucketAssets' Map insertion order becomes B,A; the
    // viewer's prev/next must still cross bucket boundaries in the
    // server's display order [a1, a2, a3].
    const pendingA: { release: ((response: Response) => void) | null } = { release: null };
    const asset = (id: string) => jsonResponse(200, { id, type: "IMAGE", originalFileName: `${id}.jpg`, isFavorite: false });
    fetchMock.mockImplementation(async (input) => {
      const url = String(input);
      if (url === "/api/photos/timeline/buckets") {
        return jsonResponse(200, { buckets: [{ timeBucket: "2026-08", count: 2 }, { timeBucket: "2026-09", count: 1 }] });
      }
      if (url === "/api/photos/timeline/bucket?timeBucket=2026-08") {
        return new Promise<Response>((resolve) => {
          pendingA.release = resolve;
        });
      }
      if (url === "/api/photos/timeline/bucket?timeBucket=2026-09") {
        return jsonResponse(200, { timeBucket: "2026-09", count: 1, assets: [{ id: "a3" }] });
      }
      if (url.startsWith("/api/photos/assets/")) return asset(url.split("/")[4] ?? "x");
      return jsonResponse(500, { error: { code: "INTERNAL", message: `unexpected ${url}` } });
    });

    const box = renderPhotosApp(record());
    document.body.append(box);
    giveTimelineAViewport(box);
    // Both bucket fetches issued (the whole layout is visible); B lands
    // now, A stays pending — the Map's insertion order is B before A.
    await waitFor((): boolean => {
      if (pendingA.release === null) throw new Error("bucket A fetch not issued");
      return true;
    });
    await waitFor((): boolean => {
      if (box.querySelector('[data-asset-id="a3"]') === null) throw new Error("bucket B assets not painted");
      return true;
    });
    pendingA.release?.(jsonResponse(200, { timeBucket: "2026-08", count: 2, assets: [{ id: "a1" }, { id: "a2" }] }));
    await waitFor((): boolean => {
      if (box.querySelector('[data-asset-id="a2"]') === null) throw new Error("bucket A assets not painted");
      return true;
    });

    // Open the LAST asset of bucket A: next must cross into bucket B's
    // first asset a3. With the completion-order context [a3, a1, a2] the
    // same click sat at the END of the list and next was an honest stop.
    box.querySelector<HTMLElement>('[data-testid="photos-cell-2026-08-1"]')?.click();
    await waitFor((): boolean => {
      const style = (box.querySelector('[data-testid="photos-viewer-w1"]')?.getAttribute("style") ?? "").replace(/;\s*$/, "");
      if (style === "display: none") throw new Error("viewer did not open");
      return true;
    });
    box.querySelector<HTMLElement>('[data-testid="photos-viewer-next-w1"]')?.click();
    await waitFor((): boolean => {
      const src = box.querySelector('[data-testid="photos-viewer-img-w1"]')?.getAttribute("src") ?? "";
      if (src !== "/api/photos/assets/a3/thumbnail?size=preview") {
        throw new Error(`next did not cross into bucket B (src=${src})`);
      }
      return true;
    });
  });
});

describe("favorites + trash", () => {
  it("favorites view searches favorite=true and renders the results", async () => {
    happyWire();
    const box = renderPhotosApp(record());
    document.body.append(box);
    giveTimelineAViewport(box);
    await waitFor(() => box.querySelector('[data-testid="photos-cell-2026-08-0"]') !== null);
    box.querySelector<HTMLElement>('[data-testid="photos-tab-favorites-w1"]')?.click();
    await waitFor(() => box.querySelector('[data-testid="photos-grid-favorites-w1"]') !== null);
    expect(bodyOf(findCall("/api/photos/search"))).toEqual({ favorite: true });
    expect(box.querySelector('[data-testid="photos-cell-a1"]')).not.toBeNull();
    // Single-page upstream face (no nextCursor): no load-more is offered
    // (honest absence, the search view's naslo-6xx.38 posture).
    expect(box.querySelector<HTMLElement>('[data-testid="photos-favorites-more-w1"]')?.hidden).toBe(true);
  });

  it("favorites paginate via the cursor word and the accumulated hits stay (naslo-ihh0)", async () => {
    // The old single-page render silently dropped favorites beyond the
    // upstream page size — the continuation must append until the wire
    // answers without nextCursor, then the offer hides (end of pages).
    const asset = (id: string) => ({ id, type: "IMAGE", isFavorite: true });
    fetchMock.mockImplementation(async (input, init) => {
      const url = String(input);
      if (url === "/api/photos/timeline/buckets") return jsonResponse(200, { buckets: [] });
      if (url === "/api/photos/search") {
        const body = JSON.parse(String((init as RequestInit | undefined)?.body ?? "{}")) as Record<string, unknown>;
        if (body["cursor"] === undefined) return jsonResponse(200, { assets: [asset("f1"), asset("f2")], nextCursor: "c2" });
        if (body["cursor"] === "c2") return jsonResponse(200, { assets: [asset("f3")] });
        return jsonResponse(200, { assets: [] });
      }
      return jsonResponse(500, { error: { code: "INTERNAL", message: `unexpected ${url}` } });
    });
    const box = renderPhotosApp(record());
    document.body.append(box);
    box.querySelector<HTMLElement>('[data-testid="photos-tab-favorites-w1"]')?.click();
    await waitFor(() => box.querySelector('[data-testid="photos-cell-f2"]') !== null);
    const more = box.querySelector<HTMLElement>('[data-testid="photos-favorites-more-w1"]');
    if (more === null) throw new Error("favorites load-more missing");
    expect(more.hidden).toBe(false);

    more.click();
    await waitFor(() => box.querySelector('[data-testid="photos-cell-f3"]') !== null);
    // The continuation re-runs the SAME filter with the cursor word.
    const searches = calls().filter((c) => c.url === "/api/photos/search");
    expect(searches).toHaveLength(2);
    expect(bodyOf(searches[1]!)).toEqual({ favorite: true, cursor: "c2" });
    // 截断钉: page 1's hits stay beside page 2's — the view carries all
    // three favorites, not just the last upstream page.
    for (const id of ["f1", "f2", "f3"]) {
      expect(box.querySelector(`[data-testid="photos-cell-${id}"]`)).not.toBeNull();
    }
    // Page 2 answered without nextCursor (end of pages) → the offer hides.
    expect(more.hidden).toBe(true);
  });

  it("trash view states the honest scope; restore posts parsed ids; empty is strong-confirmed", async () => {
    // 谓词化 settle(naslo-7a2k):原先空点击后盲睡真实 20ms,而 restore
    // 成功路径的 notify/弹层尾流让该真实钟睡眠独跑即 ~250ms,12 核饱和
    // 下被调度放大越过 5s 测试预算(修前红:120 busy-loop 下 "Test timed
    // out in 5000ms" @7.6s)。现改为等待强确认弹层在场——它就是空点击的
    // 可观测后果,在场即点击链路已落地;“弹层在场”由盲检升格为等待
    // 谓词(更强),其后断言 trash/empty 未发出(强阶守卫,负断言原样);
    // waitFor 的 50ms 轮询保持让出调度,不再引入对 CPU 饥饿敏感的
    // 连续同步段。
    happyWire();
    const box = renderPhotosApp(record());
    document.body.append(box);
    box.querySelector<HTMLElement>('[data-testid="photos-tab-trash-w1"]')?.click();
    // The empty state leads (art + copy) and carries the honest scope note:
    // no trash listing exists on this face.
    const state = box.querySelector('[data-testid="photos-trash-state-w1"]');
    expect(state).not.toBeNull();
    expect(state?.querySelector(".photos-empty-art")).not.toBeNull();
    const scope = box.querySelector('[data-testid="photos-scope-trash-w1"]')?.textContent ?? "";
    expect(scope).toContain("no trash listing");

    // Restore-by-id is a SECONDARY disclosure: the wire leg is intact, but
    // it never reads as the view's main move.
    const advanced = box.querySelector('[data-testid="photos-trash-advanced-w1"]');
    expect(advanced?.tagName).toBe("DETAILS");
    const ids = advanced?.querySelector<HTMLInputElement>('[data-testid="photos-trash-ids-w1"]');
    if (ids === null || ids === undefined) throw new Error("restore input missing");
    ids.value = "a1, a2  a3";
    advanced?.querySelector<HTMLElement>('[data-testid="photos-trash-restore-w1"]')?.click();
    await waitFor(() => calls().some((c) => c.url === "/api/photos/trash/restore") === true);
    expect(bodyOf(findCall("/api/photos/trash/restore"))).toEqual({ assetIds: ["a1", "a2", "a3"] });

    // Empty-trash WITHOUT confirm does not fire (strong tier).
    box.querySelector<HTMLElement>('[data-testid="photos-trash-empty-w1"]')?.click();
    await waitFor(() => document.querySelector('[data-testid="confirm-dialog"]') !== null);
    expect(calls().some((c) => c.url === "/api/photos/trash/empty")).toBe(false);
    document.querySelector('[data-testid="confirm-dialog"]')?.remove();
  });
});

describe("viewer restore sync (naslo-6xx.31)", () => {
  /** Wire for the restore-sync story: buckets 2026-08 [a1,a2] + 2026-09
   * [a3]; the FIRST 2026-08 bucket fetch carries a2, the re-sync fetch
   * (after the restore) does not — that is the server's truth the grid
   * must follow. */
  function restoreWire(): { bucket08Fetches: () => number; a3DetailFetches: () => number } {
    let bucket08 = 0;
    let a3Detail = 0;
    fetchMock.mockImplementation(async (input) => {
      const url = String(input);
      if (url === "/api/photos/timeline/buckets") {
        return jsonResponse(200, { buckets: [{ timeBucket: "2026-08", count: 2 }, { timeBucket: "2026-09", count: 1 }] });
      }
      if (url === "/api/photos/timeline/bucket?timeBucket=2026-08") {
        bucket08 += 1;
        return jsonResponse(200, {
          timeBucket: "2026-08",
          count: 2,
          assets: bucket08 === 1 ? [{ id: "a1" }, { id: "a2" }] : [{ id: "a1" }],
        });
      }
      if (url === "/api/photos/timeline/bucket?timeBucket=2026-09") {
        return jsonResponse(200, { timeBucket: "2026-09", count: 1, assets: [{ id: "a3" }] });
      }
      if (url === "/api/photos/assets/a1") return jsonResponse(200, { id: "a1", type: "IMAGE", originalFileName: "a1.jpg", isFavorite: false });
      if (url === "/api/photos/assets/a2") return jsonResponse(200, { id: "a2", type: "IMAGE", originalFileName: "a2.jpg", isFavorite: false });
      if (url === "/api/photos/assets/a3") {
        a3Detail += 1;
        return jsonResponse(200, { id: "a3", type: "IMAGE", originalFileName: "a3.jpg", isFavorite: false });
      }
      if (url === "/api/photos/trash/restore") return jsonResponse(200, {});
      return jsonResponse(500, { error: { code: "INTERNAL", message: `unexpected ${url}` } });
    });
    return { bucket08Fetches: () => bucket08, a3DetailFetches: () => a3Detail };
  }

  it("restore closes the viewer, invalidates the affected bucket, and the re-sync drops the asset from grid and context", async () => {
    const wire = restoreWire();
    const box = renderPhotosApp(record());
    document.body.append(box);
    giveTimelineAViewport(box);
    await waitFor(() => box.querySelector('[data-asset-id="a2"]') !== null);

    // Open the middle of the flat context [a1, a2, a3].
    box.querySelector<HTMLElement>('[data-testid="photos-cell-2026-08-1"]')?.click();
    await waitFor(() => box.querySelector('[data-testid="photos-viewer-details-w1"]')?.textContent?.includes("a2.jpg") ?? false);
    // jsdom serializes a trailing ";" on inline styles — normalize first.
    const styleOf = (): string => (box.querySelector('[data-testid="photos-viewer-w1"]')?.getAttribute("style") ?? "").replace(/;\s*$/, "");
    expect(styleOf()).not.toBe("display: none");

    // Restore through the viewer leg.
    box.querySelector<HTMLElement>('[data-testid="photos-viewer-restore-w1"]')?.click();
    await waitFor(() => calls().some((c) => c.url === "/api/photos/trash/restore") === true);
    // 关闭钉: the restore closed the viewer.
    await waitFor(() => styleOf() === "display: none");

    // 桶缓存作废钉: the affected bucket's cache was invalidated → re-fetch.
    await waitFor(() => wire.bucket08Fetches() === 2);

    // 剔除钉 (grid face): the re-synced bucket no longer renders a2; a1 stays.
    await waitFor(() => box.querySelector('[data-asset-id="a2"]') === null);
    expect(box.querySelector('[data-asset-id="a1"]')).not.toBeNull();

    // 剔除钉 (nav context) + prefetch cache hit: the rebuilt context walks
    // a1 → a3 (never a2); a3's detail was prefetched exactly once and the
    // navigation is a cache hit — no second wire GET (相邻导航无感知延迟).
    box.querySelector<HTMLElement>('[data-testid="photos-cell-2026-08-0"]')?.click();
    await waitFor(() => box.querySelector('[data-testid="photos-viewer-details-w1"]')?.textContent?.includes("a1.jpg") ?? false);
    expect(wire.a3DetailFetches()).toBe(1); // the prefetch primed it
    box.querySelector<HTMLElement>('[data-testid="photos-viewer-next-w1"]')?.click();
    await waitFor(() => box.querySelector('[data-testid="photos-viewer-details-w1"]')?.textContent?.includes("a3.jpg") ?? false);
    expect(wire.a3DetailFetches()).toBe(1); // still one: navigation hit the cache
  });
});

describe("viewer detail cache (naslo-6xx.31)", () => {
  it("re-opening the same asset hits the detail cache; the SSE refresh clears it", async () => {
    let a1Detail = 0;
    let bucketsFetches = 0;
    fetchMock.mockImplementation(async (input) => {
      const url = String(input);
      if (url === "/api/photos/timeline/buckets") {
        bucketsFetches += 1;
        return jsonResponse(200, { buckets: [{ timeBucket: "2026-08", count: 1 }] });
      }
      if (url === "/api/photos/timeline/bucket?timeBucket=2026-08") {
        return jsonResponse(200, { timeBucket: "2026-08", count: 1, assets: [{ id: "a1" }] });
      }
      if (url === "/api/photos/assets/a1") {
        a1Detail += 1;
        return jsonResponse(200, { id: "a1", type: "IMAGE", originalFileName: "a1.jpg", isFavorite: false });
      }
      return jsonResponse(500, { error: { code: "INTERNAL", message: `unexpected ${url}` } });
    });
    const box = renderPhotosApp(record());
    document.body.append(box);
    giveTimelineAViewport(box);
    await waitFor(() => box.querySelector('[data-asset-id="a1"]') !== null);

    box.querySelector<HTMLElement>('[data-testid="photos-cell-2026-08-0"]')?.click();
    await waitFor(() => a1Detail === 1);
    await waitFor(() => box.querySelector('[data-testid="photos-viewer-details-w1"]')?.textContent?.includes("a1.jpg") ?? false);

    // Close and re-open: the cached projection answers — no second GET.
    box.querySelector<HTMLElement>('[data-testid="photos-viewer-close-w1"]')?.click();
    box.querySelector<HTMLElement>('[data-testid="photos-cell-2026-08-0"]')?.click();
    await waitFor(() => box.querySelector('[data-testid="photos-viewer-details-w1"]')?.textContent?.includes("a1.jpg") ?? false);
    expect(a1Detail).toBe(1);

    // An SSE refresh clears the detail cache with the view data: the next
    // open re-fetches (facts cannot outlive the server's answer).
    const source = FakeEventSource.instances[0];
    if (source === undefined) throw new Error("Photos SSE source missing");
    source.emit("photos.changed");
    await waitFor(() => bucketsFetches === 2);
    box.querySelector<HTMLElement>('[data-testid="photos-viewer-close-w1"]')?.click();
    box.querySelector<HTMLElement>('[data-testid="photos-cell-2026-08-0"]')?.click();
    await waitFor(() => a1Detail === 2);
  });
});

describe("view-switch abort pins (naslo-6xx.28)", () => {
  async function settle(): Promise<void> {
    await new Promise((r) => setTimeout(r, 20));
  }

  it("switching views aborts an in-flight bucket load; the late answer writes nothing", async () => {
    const bucketSignals: Array<AbortSignal | null | undefined> = [];
    let resolveBucket!: (response: Response) => void;
    fetchMock.mockImplementation(async (input, init) => {
      const url = String(input);
      const signal = (init as RequestInit | undefined)?.signal;
      if (url === "/api/photos/timeline/buckets") {
        return jsonResponse(200, { buckets: [{ timeBucket: "2026-08", count: 2 }] });
      }
      if (url.startsWith("/api/photos/timeline/bucket?")) {
        bucketSignals.push(signal);
        return new Promise<Response>((resolve, reject) => {
          resolveBucket = resolve;
          signal?.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")));
        });
      }
      if (url === "/api/photos/search") {
        return jsonResponse(200, { assets: [{ id: "fav1", type: "IMAGE", isFavorite: true }] });
      }
      return jsonResponse(500, { error: { code: "INTERNAL", message: "unexpected" } });
    });

    const box = renderPhotosApp(record());
    document.body.append(box);
    giveTimelineAViewport(box);
    await waitFor(() => bucketSignals.length >= 1); // bucket fetch in flight
    box.querySelector<HTMLElement>('[data-testid="photos-tab-favorites-w1"]')?.click();
    await waitFor(() => box.querySelector('[data-testid="photos-cell-fav1"]') !== null);
    // The view switch aborted the bucket request at the transport…
    expect(bucketSignals[0]?.aborted).toBe(true);
    // …so its late answer cannot resurrect cells under the new view.
    resolveBucket(jsonResponse(200, { timeBucket: "2026-08", count: 1, assets: [{ id: "late-asset" }] }));
    await settle();
    expect(box.querySelector('[data-testid="photos-cell-2026-08-0"]')).toBeNull();
    expect(box.querySelector('[data-asset-id="late-asset"]')).toBeNull();
  });

  it("a favorites answer from a previous render cannot write into the re-entered view (seq + abort)", async () => {
    const searchSignals: Array<AbortSignal | null | undefined> = [];
    let resolveSlow!: (response: Response) => void;
    fetchMock.mockImplementation(async (input, init) => {
      const url = String(input);
      const signal = (init as RequestInit | undefined)?.signal;
      if (url === "/api/photos/timeline/buckets") {
        return jsonResponse(200, { buckets: [] });
      }
      if (url === "/api/photos/search") {
        searchSignals.push(signal);
        if (searchSignals.length === 1) {
          return new Promise<Response>((resolve, reject) => {
            resolveSlow = resolve;
            signal?.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")));
          });
        }
        return jsonResponse(200, { assets: [{ id: "new", type: "IMAGE", isFavorite: true }] });
      }
      return jsonResponse(500, { error: { code: "INTERNAL", message: "unexpected" } });
    });

    const box = renderPhotosApp(record());
    document.body.append(box);
    box.querySelector<HTMLElement>('[data-testid="photos-tab-favorites-w1"]')?.click();
    await waitFor(() => searchSignals.length >= 1); // 1st favorites load in flight (slow)
    box.querySelector<HTMLElement>('[data-testid="photos-tab-timeline-w1"]')?.click();
    box.querySelector<HTMLElement>('[data-testid="photos-tab-favorites-w1"]')?.click(); // re-enter → 2nd load
    await waitFor(() => searchSignals.length >= 2);
    await waitFor(() => box.querySelector('[data-testid="photos-cell-new"]') !== null);
    // The 1st load was aborted on the view switch…
    expect(searchSignals[0]?.aborted).toBe(true);
    // …so its late answer must not write into the RE-ENTERED favorites
    // view (the old currentView guard alone cannot catch this path).
    resolveSlow(jsonResponse(200, { assets: [{ id: "stale", type: "IMAGE", isFavorite: true }] }));
    await settle();
    expect(box.querySelector('[data-testid="photos-cell-stale"]')).toBeNull();
    expect(box.querySelector('[data-testid="photos-cell-new"]')).not.toBeNull();
  });
});

describe("uploads panel", () => {
  it("binds the queue store: states, verbatim refusal, retry/stop/dismiss controls", async () => {
    happyWire();
    const box = renderPhotosApp(record());
    document.body.append(box);
    box.querySelector<HTMLElement>('[data-testid="photos-uploads-toggle-w1"]')?.click();
    expect(box.querySelector('[data-testid="photos-uploads-w1"]')?.getAttribute("style")).not.toBe("display: none");

    // Seed a failed + a duplicate + a running item directly (the queue
    // executor's own tests pin the transitions; here: the panel's view).
    uploadQueueStore.setState({
      items: [
        { id: "u1", fileName: "f1.jpg", size: 1, state: "failed", errorCode: "PERMISSION_DENIED", errorMessage: "immich denied the request" },
        { id: "u2", fileName: "f2.jpg", size: 2, state: "duplicate" },
        { id: "u3", fileName: "f3.jpg", size: 3, state: "uploading" },
      ],
    });
    const panel = box.querySelector('[data-testid="photos-uploads-w1"]');
    expect(panel?.textContent).toContain("f1.jpg");
    expect(panel?.textContent).toContain("PERMISSION_DENIED");
    expect(panel?.textContent).toContain("immich denied the request");
    expect(panel?.querySelector('[data-testid="photos-upload-retry-u1"]')).not.toBeNull();
    expect(panel?.querySelector('[data-testid="photos-upload-dismiss-u2"]')).not.toBeNull();
    expect(panel?.querySelector('[data-testid="photos-upload-stop-u3"]')).not.toBeNull();
    // A running item is never dismissable.
    expect(panel?.querySelector('[data-testid="photos-upload-dismiss-u3"]')).toBeNull();
  });

  it("renders the nine-state word's actionable reason on failed rows (naslo-6xx.10)", () => {
    happyWire();
    const box = renderPhotosApp(record());
    document.body.append(box);
    box.querySelector<HTMLElement>('[data-testid="photos-uploads-toggle-w1"]')?.click();

    // backend_auth_invalid: the reason renders, and the retry button is
    // WITHHELD (credentials are dead until an administrator re-takes
    // over — a retry would be a fake recovery).
    // operation_uncertain: the row state is NOT "failed" — it says the
    // result is unconfirmed, and retry (later) stays available.
    // mapping_missing: the recovery entry navigates to the admin surface.
    uploadQueueStore.setState({
      items: [
        {
          id: "u10", fileName: "dead-creds.jpg", size: 10, state: "failed",
          errorCode: "DEPENDENCY_BLOCKED", errorMessage: "photos: upstream auth rejected",
          errorState: "backend_auth_invalid",
        },
        {
          id: "u11", fileName: "unproven.jpg", size: 11, state: "failed",
          errorCode: "OPERATION_UNCERTAIN", errorMessage: "photos: upload outcome unproven",
          errorState: "operation_uncertain",
        },
        {
          id: "u12", fileName: "unmapped.jpg", size: 12, state: "failed",
          errorCode: "NOT_FOUND", errorMessage: "photos: no user mapping",
          errorState: "mapping_missing",
        },
      ],
    });
    const panel = box.querySelector('[data-testid="photos-uploads-w1"]');
    expect(panel?.querySelector('[data-testid="photos-upload-stateword-u10"]')?.textContent).toBe(
      translate("en", "photos.state.backend_auth_invalid"),
    );
    expect(panel?.querySelector('[data-testid="photos-upload-retry-u10"]')).toBeNull();
    expect(panel?.querySelector('[data-testid="photos-upload-state-u11"]')?.textContent).toBe(
      translate("en", "photos.upload.state.uncertain"),
    );
    expect(panel?.querySelector('[data-testid="photos-upload-retry-u11"]')).not.toBeNull();
    expect(panel?.querySelector('[data-testid="photos-upload-stateword-u12"]')?.textContent).toBe(
      translate("en", "photos.state.mapping_missing"),
    );
    const nav = panel?.querySelector<HTMLElement>('[data-testid="photos-upload-recovery-u12"]');
    expect(nav?.getAttribute("data-recovery")).toBe("openSettings");
  });
});
