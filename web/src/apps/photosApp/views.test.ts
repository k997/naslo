/*
 * Phase-2 view pins (naslo-6xx.5.1.1): each view composes ONLY the
 * pinned wire client — album creation body, album content via search
 * albumId, library creation with folderId (NEVER a path), scan state
 * verbatim, map grouped by the projected city fact, refusals in place.
 * Fetch is mocked at the client boundary (the client's own wire pins
 * live in api/photos.test.ts; here the views' composition is the subject).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { t } from "../../i18n.ts";
import {
  renderAlbumsView,
  renderSearchView,
  renderPeopleView,
  renderMemoriesView,
  renderMapView,
  renderLibrariesView,
  type ViewContext,
} from "./views.ts";

type FetchCall = { url: string; init: RequestInit };

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function calls(): FetchCall[] {
  return fetchMock.mock.calls.map((c) => ({ url: String(c[0]), init: c[1] as RequestInit }));
}

function bodyOf(call: FetchCall | undefined): Record<string, unknown> {
  const raw = call?.init.body;
  return typeof raw === "string" ? (JSON.parse(raw) as Record<string, unknown>) : {};
}

function findCall(prefix: string): FetchCall {
  const call = calls().find((c) => c.url.startsWith(prefix));
  if (call === undefined) throw new Error(`no call to ${prefix}`);
  return call;
}

async function waitFor(predicate: () => boolean): Promise<void> {
  await vi.waitFor(() => {
    if (!predicate()) throw new Error("condition not met yet");
  });
}

const openedAssets: Array<{ id: string; context: readonly { id: string }[] }> = [];
const viewSwitches: string[] = [];
const ctx: ViewContext = {
  winId: "w1",
  openAsset: (id, context) => {
    openedAssets.push({ id, context });
  },
  openView: (view) => {
    viewSwitches.push(view);
  },
  adminVisible: true,
};

function viewRoot(): HTMLElement {
  const root = document.createElement("div");
  document.body.append(root);
  return root;
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.cookie = "naslo_csrf=csrf-abc-123";
  openedAssets.length = 0;
  viewSwitches.length = 0;
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = "naslo_csrf=; Max-Age=0";
  document.body.replaceChildren();
});

describe("albums view", () => {
  it("create posts {name, description}; list renders facts; open composes content via search albumId", async () => {
    fetchMock.mockImplementation(async (input) => {
      const url = String(input);
      if (url === "/api/photos/albums" && calls().at(-1)?.init.method === "POST") {
        return jsonResponse(201, { id: "album-1", name: "Family", assetCount: 0, shared: false });
      }
      if (url === "/api/photos/albums") {
        return jsonResponse(200, { albums: [{ id: "album-1", name: "Family", assetCount: 3, ownerName: "admin", shared: true }] });
      }
      if (url === "/api/photos/search") {
        return jsonResponse(200, { assets: [{ id: "a1", type: "IMAGE", isFavorite: false }] });
      }
      if (url === "/api/photos/albums/album-1") {
        return jsonResponse(200, { id: "album-1", name: "Family", assetCount: 3, ownerName: "admin", shared: true });
      }
      return jsonResponse(500, { error: { code: "INTERNAL", message: "unexpected" } });
    });

    const root = viewRoot();
    renderAlbumsView(root, ctx);
    await waitFor(() => root.querySelector('[data-testid="photos-album-album-1"]') !== null);
    const row = root.querySelector('[data-testid="photos-album-album-1"]');
    // Facts verbatim: count · owner · shared flag (product data + the
    // wire's shared fact).
    expect(row?.textContent).toContain("Family");
    expect(row?.textContent).toContain("3");
    expect(row?.textContent).toContain("admin");

    root.querySelector<HTMLElement>('[data-testid="photos-album-open-album-1"]')?.click();
    await waitFor(() => root.querySelector('[data-testid^="photos-grid-album-1"]') !== null);
    const search = findCall("/api/photos/search");
    expect(bodyOf(search)).toEqual({ albumId: "album-1", withArchived: true });
    expect(root.querySelector('[data-testid="photos-cell-a1"]')).not.toBeNull();

    // Detail chrome: section headings ride the shared subtitle face (no
    // bare UA h4 layout), and the create form presents as a form card.
    const detail = root.querySelector('[data-testid="photos-album-detail-album-1"]');
    expect(detail?.querySelectorAll(".photos-detail-subtitle").length).toBe(3);
    expect(root.querySelector(".photos-form-card")).not.toBeNull();

    // Create form posts exactly the two declared fields.
    const nameInput = root.querySelector<HTMLInputElement>('[data-testid="photos-album-name-w1"]');
    const descInput = root.querySelector<HTMLInputElement>('[data-testid="photos-album-desc-w1"]');
    if (nameInput === null || descInput === null) throw new Error("create form missing");
    nameInput.value = "Trip";
    descInput.value = "2026";
    root.querySelector<HTMLElement>('[data-testid="photos-album-create-w1"]')?.click();
    await waitFor(() => calls().some((c) => c.url === "/api/photos/albums" && c.init.method === "POST"));
    const create = calls().find((c) => c.url === "/api/photos/albums" && c.init.method === "POST");
    expect(bodyOf(create)).toEqual({ name: "Trip", description: "2026" });
  });

  it("adds and removes album assets and manages mapped Naslo members", async () => {
    let assets = [
      { id: "a1", type: "IMAGE", isFavorite: false },
      { id: "a2", type: "IMAGE", isFavorite: false },
      { id: "a3", type: "IMAGE", isFavorite: false },
    ];
    let members = [{ userId: "usr-owner", name: "Alice", role: "owner" }];
    const album = () => ({
      id: "album-share",
      name: "Family",
      assetCount: assets.length,
      shared: members.length > 1,
      canManageSharing: true,
      members,
    });
    const candidate = { id: "a4", type: "IMAGE", isFavorite: false, originalFileName: "beach.jpg" };
    fetchMock.mockImplementation(async (input, init) => {
      const url = String(input);
      const method = (init as RequestInit | undefined)?.method ?? "GET";
      const body = bodyOf({ url, init: (init ?? {}) as RequestInit });
      if (url === "/api/photos/albums") return jsonResponse(200, { albums: [album()] });
      if (url === "/api/photos/albums/album-share") return jsonResponse(200, album());
      if (url === "/api/photos/albums/album-share/share-users") {
        return jsonResponse(200, { users: members.some((member) => member.userId === "usr-bob") ? [] : [{ id: "usr-bob", name: "Bob Naslo" }] });
      }
      if (url === "/api/photos/search") {
        const filter = body;
        return jsonResponse(200, { assets: filter["albumId"] === "album-share" ? assets : filter["term"] === "beach" ? [candidate] : [] });
      }
      if (url === "/api/photos/albums/album-share/assets" && method === "PUT") {
        const ids = body["assetIds"] as string[];
        const results = ids.map((id) => {
          if (assets.some((asset) => asset.id === id)) return { assetId: id, status: "duplicate" };
          assets = [...assets, candidate];
          return { assetId: id, status: "success" };
        });
        return jsonResponse(200, { album: album(), results });
      }
      if (url === "/api/photos/albums/album-share/assets" && method === "DELETE") {
        const ids = body["assetIds"] as string[];
        assets = assets.filter((asset) => !ids.includes(asset.id));
        return jsonResponse(200, { album: album(), results: ids.map((assetId) => ({ assetId, status: "success" })) });
      }
      if (url === "/api/photos/albums/album-share/users" && method === "PUT") {
        members = [...members, { userId: String(body["userId"]), name: "Bob Naslo", role: String(body["role"]) }];
        return jsonResponse(200, { album: album(), status: "success" });
      }
      if (url === "/api/photos/albums/album-share/users/usr-bob" && method === "DELETE") {
        members = members.filter((member) => member.userId !== "usr-bob");
        return jsonResponse(200, { album: album(), status: "success" });
      }
      return jsonResponse(500, { error: { code: "INTERNAL", message: `unexpected ${method} ${url}` } });
    });

    const root = viewRoot();
    renderAlbumsView(root, ctx);
    await waitFor(() => root.querySelector('[data-testid="photos-album-album-share"]') !== null);
    root.querySelector<HTMLElement>('[data-testid="photos-album-open-album-share"]')?.click();
    await waitFor(() => root.querySelector('[data-testid="photos-album-share-user-album-share"]') !== null);

    const term = root.querySelector<HTMLInputElement>('[data-testid="photos-album-search-album-share"]');
    if (term === null) throw new Error("album asset search missing");
    term.value = "beach";
    root.querySelector<HTMLElement>('[data-testid="photos-album-search-submit-album-share"]')?.click();
    await waitFor(() => root.querySelector('[data-testid="photos-album-add-a4"]') !== null);
    root.querySelector<HTMLElement>('[data-testid="photos-album-add-a4"]')?.click();
    await waitFor(() => root.querySelector('[data-testid="photos-cell-a4"]') !== null);
    expect(bodyOf(findCall("/api/photos/albums/album-share/assets"))).toEqual({ assetIds: ["a4"] });

    root.querySelector<HTMLElement>('[data-testid="photos-album-remove-a1"]')?.click();
    await waitFor(() => root.querySelector('[data-testid="photos-cell-a1"]') === null);
    const removeCall = calls().find((call) => call.url === "/api/photos/albums/album-share/assets" && call.init.method === "DELETE");
    expect(bodyOf(removeCall)).toEqual({ assetIds: ["a1"] });

    const role = root.querySelector<HTMLSelectElement>('[data-testid="photos-album-share-role-album-share"]');
    if (role === null) throw new Error("share role selector missing");
    role.value = "editor";
    root.querySelector<HTMLElement>('[data-testid="photos-album-share-album-share"]')?.click();
    await waitFor(() => root.querySelector('[data-testid="photos-album-member-usr-bob"]') !== null);
    const shareCall = calls().find((call) => call.url === "/api/photos/albums/album-share/users" && call.init.method === "PUT");
    expect(bodyOf(shareCall)).toEqual({ userId: "usr-bob", role: "editor" });

    root.querySelector<HTMLElement>('[data-testid="photos-album-unshare-usr-bob"]')?.click();
    await waitFor(() => root.querySelector('[data-testid="photos-album-member-usr-bob"]') === null);
    expect(calls().some((call) => call.url === "/api/photos/albums/album-share/users/usr-bob" && call.init.method === "DELETE")).toBe(true);
  });

  it("renders member roles from the frozen vocabulary, verbatim outside it (naslo-3vfv ①)", async () => {
    fetchMock.mockImplementation(async (input) => {
      const url = String(input);
      if (url === "/api/photos/albums") {
        return jsonResponse(200, { albums: [{ id: "album-role", name: "Roles", assetCount: 0, shared: true }] });
      }
      if (url === "/api/photos/albums/album-role") {
        return jsonResponse(200, {
          id: "album-role", name: "Roles", assetCount: 0, shared: true,
          members: [
            { userId: "u1", name: "Alice", role: "owner" },
            // A word OUTSIDE the frozen role vocabulary arrives on the wire
            // (the server grew a role; the client type lags). §I.3: it
            // renders verbatim — never as a catalog key path.
            { userId: "u2", name: "Bob", role: "curator" },
          ],
        });
      }
      if (url === "/api/photos/search") return jsonResponse(200, { assets: [] });
      throw new Error(`unexpected fetch ${url}`);
    });
    const root = viewRoot();
    renderAlbumsView(root, ctx);
    await waitFor(() => root.querySelector('[data-testid="photos-album-open-album-role"]') !== null);
    root.querySelector<HTMLElement>('[data-testid="photos-album-open-album-role"]')?.click();
    await waitFor(() => root.querySelector('[data-testid="photos-album-member-u2"]') !== null);
    const roleOf = (uid: string): string | undefined =>
      root.querySelector(`[data-testid="photos-album-member-${uid}"] .photos-list-meta`)?.textContent;
    expect(roleOf("u1")).toBe(t("photos.albums.role.owner"));
    expect(roleOf("u2")).toBe("curator");
  });

  it("toast summarizes asset results as localized counts; ids fold verbatim into details (naslo-3vfv ②)", async () => {
    const candidate = { id: "a-new", type: "IMAGE", isFavorite: false, originalFileName: "new.jpg" };
    fetchMock.mockImplementation(async (input, init) => {
      const url = String(input);
      if (url === "/api/photos/albums") {
        return jsonResponse(200, { albums: [{ id: "album-res", name: "Res", assetCount: 0, shared: true }] });
      }
      if (url === "/api/photos/albums/album-res") {
        return jsonResponse(200, { id: "album-res", name: "Res", assetCount: 0, shared: true, canManageSharing: false });
      }
      if (url === "/api/photos/search") {
        const filter = bodyOf({ url, init: (init ?? {}) as RequestInit });
        return jsonResponse(200, { assets: typeof filter["term"] === "string" ? [candidate] : [] });
      }
      if (url === "/api/photos/albums/album-res/assets") {
        // The frozen six-state wire vocabulary plus one word outside it.
        return jsonResponse(200, {
          album: { id: "album-res", name: "Res", assetCount: 1, shared: true },
          results: [
            { assetId: "r1", status: "success" },
            { assetId: "r2", status: "success" },
            { assetId: "r3", status: "duplicate" },
            { assetId: "r4", status: "permission_denied" },
            { assetId: "r5", status: "not_found" },
            { assetId: "r6", status: "invalid" },
            { assetId: "r7", status: "failed" },
            { assetId: "r8", status: "exploded" },
          ],
        });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    const root = viewRoot();
    renderAlbumsView(root, ctx);
    await waitFor(() => root.querySelector('[data-testid="photos-album-open-album-res"]') !== null);
    root.querySelector<HTMLElement>('[data-testid="photos-album-open-album-res"]')?.click();
    await waitFor(() => root.querySelector('[data-testid="photos-album-search-album-res"]') !== null);
    const term = root.querySelector<HTMLInputElement>('[data-testid="photos-album-search-album-res"]');
    if (term === null) throw new Error("search term input missing");
    term.value = "new";
    root.querySelector<HTMLElement>('[data-testid="photos-album-search-submit-album-res"]')?.click();
    await waitFor(() => root.querySelector('[data-testid="photos-album-add-a-new"]') !== null);
    root.querySelector<HTMLElement>('[data-testid="photos-album-add-a-new"]')?.click();
    await waitFor(() => document.querySelector('[data-testid="notify-item"]') !== null);

    const toast = [...document.querySelectorAll('[data-testid="notify-item"]')].at(-1)?.textContent ?? "";
    // The default view carries localized counts — no internal asset ids,
    // no raw wire words (§I.3).
    for (const id of ["r1", "r2", "r3", "r4", "r5", "r6", "r7", "r8"]) {
      expect(toast).not.toContain(id);
    }
    expect(toast).toContain(t("photos.albums.assetResult.summary"));
    expect(toast).toContain(`${t("photos.albums.assetResult.success")} ×2`);
    expect(toast).toContain(`${t("photos.albums.assetResult.duplicate")} ×1`);
    expect(toast).toContain(t("photos.albums.assetResult.permission_denied"));
    expect(toast).toContain(t("photos.albums.assetResult.not_found"));
    expect(toast).toContain(t("photos.albums.assetResult.invalid"));
    expect(toast).toContain(t("photos.albums.assetResult.failed"));
    expect(toast).toContain("exploded ×1");

    // The ids + raw statuses stay queryable in the in-place fold.
    const fold = root.querySelector('[data-testid="photos-album-asset-result-details-album-res"] details');
    if (fold === null) throw new Error("asset-result details fold missing");
    for (const id of ["r1", "r2", "r3", "r4", "r5", "r6", "r7", "r8"]) {
      expect(fold.querySelector(`[data-testid="photos-asset-result-${id}"]`)?.getAttribute("data-status")).not.toBeNull();
    }
    expect(fold.querySelector('[data-testid="photos-asset-result-r1"]')?.textContent).toBe(`r1: ${t("photos.albums.assetResult.success")}`);
    expect(fold.querySelector('[data-testid="photos-asset-result-r8"]')?.textContent).toBe("r8: exploded");
  });

  it("keeps the album grid and members when the share-candidates read fails (naslo-3vfv ③)", async () => {
    fetchMock.mockImplementation(async (input) => {
      const url = String(input);
      if (url === "/api/photos/albums") {
        return jsonResponse(200, { albums: [{ id: "album-sf", name: "SF", assetCount: 1, shared: true }] });
      }
      if (url === "/api/photos/albums/album-sf") {
        return jsonResponse(200, {
          id: "album-sf", name: "SF", assetCount: 1, shared: true, canManageSharing: true,
          members: [{ userId: "u1", name: "Alice", role: "owner" }],
        });
      }
      if (url === "/api/photos/search") {
        return jsonResponse(200, { assets: [{ id: "asset-x", type: "IMAGE", isFavorite: false, originalFileName: "x.jpg" }] });
      }
      if (url === "/api/photos/albums/album-sf/share-users") {
        return jsonResponse(500, { error: { code: "INTERNAL", message: "boom" } });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    const root = viewRoot();
    renderAlbumsView(root, ctx);
    await waitFor(() => root.querySelector('[data-testid="photos-album-open-album-sf"]') !== null);
    root.querySelector<HTMLElement>('[data-testid="photos-album-open-album-sf"]')?.click();
    await waitFor(() => root.querySelector('[data-testid="photos-album-member-u1"]') !== null);
    await waitFor(() => calls().some((c) => c.url === "/api/photos/albums/album-sf/share-users"));
    await new Promise((r) => setTimeout(r, 0));
    // The share panel's refusal renders INTO shareControls…
    expect(root.querySelector('[data-testid="photos-refusal-album-sf-share-users"]') !== null).toBe(true);
    // …and the main content survives: the grid and the member rows are
    // still rendered (a secondary panel's failure never wipes them).
    expect(root.querySelector('[data-testid="photos-grid-album-sf"]') !== null).toBe(true);
    expect(root.querySelector('[data-testid="photos-cell-asset-x"]') !== null).toBe(true);
    expect(root.querySelector('[data-testid="photos-album-member-u1"]') !== null).toBe(true);
  });

  it("album content paginates via the cursor word and the accumulated hits stay (naslo-ihh0)", async () => {
    // The detail's single-page load silently dropped album assets beyond
    // the upstream page size; the continuation must append via the SAME
    // filter + cursor until the wire answers without nextCursor.
    const asset = (id: string) => ({ id, type: "IMAGE", isFavorite: false });
    fetchMock.mockImplementation(async (input, init) => {
      const url = String(input);
      if (url === "/api/photos/albums") {
        return jsonResponse(200, { albums: [{ id: "album-pages", name: "Pages", assetCount: 3, shared: false }] });
      }
      if (url === "/api/photos/albums/album-pages") {
        return jsonResponse(200, { id: "album-pages", name: "Pages", assetCount: 3, shared: false });
      }
      if (url === "/api/photos/search") {
        const body = bodyOf({ url, init: (init ?? {}) as RequestInit });
        if (body["albumId"] !== "album-pages") throw new Error(`unexpected search filter ${JSON.stringify(body)}`);
        if (body["cursor"] === undefined) return jsonResponse(200, { assets: [asset("p1"), asset("p2")], nextCursor: "c2" });
        if (body["cursor"] === "c2") return jsonResponse(200, { assets: [asset("p3")] });
        return jsonResponse(200, { assets: [] });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    const root = viewRoot();
    renderAlbumsView(root, ctx);
    await waitFor(() => root.querySelector('[data-testid="photos-album-open-album-pages"]') !== null);
    root.querySelector<HTMLElement>('[data-testid="photos-album-open-album-pages"]')?.click();
    await waitFor(() => root.querySelector('[data-testid="photos-cell-p2"]') !== null);
    const more = root.querySelector<HTMLElement>('[data-testid="photos-album-more-album-pages"]');
    if (more === null) throw new Error("album load-more missing");
    expect(more.hidden).toBe(false);

    more.click();
    await waitFor(() => root.querySelector('[data-testid="photos-cell-p3"]') !== null);
    // The continuation re-runs the SAME album filter with the cursor word.
    const albumSearches = calls().filter((c) => c.url === "/api/photos/search");
    expect(albumSearches).toHaveLength(2);
    expect(bodyOf(albumSearches[1])).toEqual({ albumId: "album-pages", withArchived: true, cursor: "c2" });
    // 截断钉: page 1's hits stay beside page 2's.
    for (const id of ["p1", "p2", "p3"]) {
      expect(root.querySelector(`[data-testid="photos-cell-${id}"]`)).not.toBeNull();
    }
    // End of pages → the offer hides.
    expect(more.hidden).toBe(true);
  });
});

describe("search view", () => {
  it("sends exactly what the user gave; results compose the flat grid", async () => {
    fetchMock.mockImplementation(async (input) => {
      if (String(input) === "/api/photos/search") {
        return jsonResponse(200, { assets: [{ id: "a9", type: "VIDEO", isFavorite: false }] });
      }
      return jsonResponse(500, { error: { code: "INTERNAL", message: "unexpected" } });
    });
    const root = viewRoot();
    renderSearchView(root, ctx);
    const term = root.querySelector<HTMLInputElement>('[data-testid="photos-search-term-w1"]');
    const type = root.querySelector<HTMLSelectElement>('[data-testid="photos-search-type-w1"]');
    if (term === null || type === null) throw new Error("search form missing");
    term.value = "beach";
    type.value = "VIDEO";
    root.querySelector<HTMLElement>('[data-testid="photos-search-submit-w1"]')?.click();
    await waitFor(() => root.querySelector('[data-testid="photos-grid-search-w1"]') !== null);
    expect(bodyOf(findCall("/api/photos/search"))).toEqual({ term: "beach", type: "VIDEO" });
  });

  it("an empty filter renders the server's typed 422 verbatim in place", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(422, { error: { code: "SCHEMA_INVALID", message: "photos: search needs at least one criterion", details: { field: "term" } } }),
    );
    const root = viewRoot();
    renderSearchView(root, ctx);
    root.querySelector<HTMLElement>('[data-testid="photos-search-submit-w1"]')?.click();
    await waitFor(() => root.querySelector('[data-testid="photos-refusal-search-w1"]') !== null);
    const text = root.querySelector('[data-testid="photos-refusal-search-w1"]')?.textContent ?? "";
    expect(text).toContain("SCHEMA_INVALID");
    expect(text).toContain("photos: search needs at least one criterion");
  });

  it("load more accumulates pages via the cursor word until it empties, then disappears (naslo-6xx.38)", async () => {
    const asset = (id: string) => ({ id, type: "IMAGE", isFavorite: false });
    fetchMock.mockImplementation(async (input, init) => {
      if (String(input) === "/api/photos/search") {
        const body = JSON.parse(String((init as RequestInit | undefined)?.body ?? "{}")) as Record<string, unknown>;
        if (body["cursor"] === undefined) {
          return jsonResponse(200, { assets: [asset("a1"), asset("a2")], nextCursor: "c2" });
        }
        if (body["cursor"] === "c2") {
          return jsonResponse(200, { assets: [asset("a3")] });
        }
        return jsonResponse(200, { assets: [] });
      }
      return jsonResponse(500, { error: { code: "INTERNAL", message: "unexpected" } });
    });
    const root = viewRoot();
    renderSearchView(root, ctx);
    const term = root.querySelector<HTMLInputElement>('[data-testid="photos-search-term-w1"]');
    if (term === null) throw new Error("search form missing");
    term.value = "beach";
    root.querySelector<HTMLElement>('[data-testid="photos-search-submit-w1"]')?.click();
    await waitFor(() => root.querySelector('[data-testid="photos-cell-a2"]') !== null);
    const more = root.querySelector<HTMLElement>('[data-testid="photos-search-more-w1"]');
    if (more === null) throw new Error("load-more button missing");
    expect(more.hidden).toBe(false);

    more.click();
    await waitFor(() => root.querySelector('[data-testid="photos-cell-a3"]') !== null);
    // The continuation re-runs the SAME filter with the cursor word…
    expect(calls().filter((c) => c.url === "/api/photos/search")).toHaveLength(2);
    expect(bodyOf(calls().filter((c) => c.url === "/api/photos/search")[1])).toEqual({ term: "beach", cursor: "c2" });
    // …and the accumulated hits stay on screen.
    expect(root.querySelector('[data-testid="photos-cell-a1"]')).not.toBeNull();
    expect(root.querySelector('[data-testid="photos-cell-a2"]')).not.toBeNull();
    // Page 2 answered without nextCursor (end of pages) → the button hides.
    const moreAfter = root.querySelector<HTMLElement>('[data-testid="photos-search-more-w1"]');
    expect(moreAfter?.hidden).toBe(true);
  });

  it("without nextCursor (single-page upstream face) no load-more is offered (naslo-6xx.38)", async () => {
    fetchMock.mockImplementation(async (input) => {
      if (String(input) === "/api/photos/search") {
        return jsonResponse(200, { assets: [{ id: "a1", type: "IMAGE", isFavorite: false }] });
      }
      return jsonResponse(500, { error: { code: "INTERNAL", message: "unexpected" } });
    });
    const root = viewRoot();
    renderSearchView(root, ctx);
    root.querySelector<HTMLElement>('[data-testid="photos-search-submit-w1"]')?.click();
    await waitFor(() => root.querySelector('[data-testid="photos-cell-a1"]') !== null);
    const more = root.querySelector<HTMLElement>('[data-testid="photos-search-more-w1"]');
    expect(more?.hidden).toBe(true);
  });
});

describe("people + memories views", () => {
  it("person detail composes via search personId; memories open their asset context", async () => {
    fetchMock.mockImplementation(async (input) => {
      const url = String(input);
      if (url === "/api/photos/people") {
        return jsonResponse(200, { people: [{ id: "p1", name: "Alice", assetCount: 2 }] });
      }
      if (url === "/api/photos/memories") {
        return jsonResponse(200, { memories: [{ id: "m1", title: "On this day", assets: [{ id: "a1" }, { id: "a2" }] }] });
      }
      if (url === "/api/photos/search") {
        return jsonResponse(200, { assets: [{ id: "a1", type: "IMAGE", isFavorite: false }] });
      }
      return jsonResponse(500, { error: { code: "INTERNAL", message: "unexpected" } });
    });

    const peopleRoot = viewRoot();
    renderPeopleView(peopleRoot, ctx);
    await waitFor(() => peopleRoot.querySelector('[data-testid="photos-person-p1"]') !== null);
    peopleRoot.querySelector<HTMLElement>('[data-testid="photos-person-open-p1"]')?.click();
    await waitFor(() => peopleRoot.querySelector('[data-testid="photos-cell-a1"]') !== null);
    expect(bodyOf(findCall("/api/photos/search"))).toEqual({ personId: "p1" });

    const memRoot = viewRoot();
    renderMemoriesView(memRoot, ctx);
    await waitFor(() => memRoot.querySelector('[data-testid="photos-memory-m1"]') !== null);
    memRoot.querySelector<HTMLElement>('[data-testid="photos-memory-open-m1"]')?.click();
    expect(openedAssets.at(-1)?.id).toBe("a1");
    expect(openedAssets.at(-1)?.context.map((a) => a.id)).toEqual(["a1", "a2"]);
  });

  // naslo-9o28c: each view's empty state names its subject instead of the
  // generic "nothing here yet" word.
  it("renders per-view empty copy for people, memories and map", async () => {
    fetchMock.mockImplementation(async (input) => {
      const url = String(input);
      if (url === "/api/photos/people") return jsonResponse(200, { people: [] });
      if (url === "/api/photos/memories") return jsonResponse(200, { memories: [] });
      if (url === "/api/photos/map") return jsonResponse(200, { markers: [] });
      return jsonResponse(500, { error: { code: "INTERNAL", message: "unexpected" } });
    });

    const peopleRoot = viewRoot();
    renderPeopleView(peopleRoot, ctx);
    await waitFor(() => peopleRoot.querySelector('[data-testid="photos-empty-people-w1"]') !== null);
    expect(peopleRoot.querySelector(".photos-empty-title")?.textContent).toBe(t("photos.people.empty"));
    expect(peopleRoot.querySelector(".photos-empty-title")?.getAttribute("data-i18n")).toBe("photos.people.empty");

    const memRoot = viewRoot();
    renderMemoriesView(memRoot, ctx);
    await waitFor(() => memRoot.querySelector('[data-testid="photos-empty-memories-w1"]') !== null);
    expect(memRoot.querySelector(".photos-empty-title")?.textContent).toBe(t("photos.memories.empty"));

    const mapRoot = viewRoot();
    renderMapView(mapRoot, ctx);
    await waitFor(() => mapRoot.querySelector('[data-testid="photos-empty-map-w1"]') !== null);
    expect(mapRoot.querySelector(".photos-empty-title")?.textContent).toBe(t("photos.map.empty"));
  });
});

describe("map view", () => {
  it("groups markers by the projected city fact; coordinates render verbatim", async () => {
    fetchMock.mockImplementation(async (input) => {
      if (String(input) === "/api/photos/map") {
        return jsonResponse(200, {
          markers: [
            { assetId: "a1", lat: 31.2, lng: 121.5, city: "Shanghai" },
            { assetId: "a2", lat: 31.3, lng: 121.6, city: "Shanghai" },
            { assetId: "a3", lat: 39.9, lng: 116.4 },
          ],
        });
      }
      return jsonResponse(500, { error: { code: "INTERNAL", message: "unexpected" } });
    });
    const root = viewRoot();
    renderMapView(root, ctx);
    await waitFor(() => root.querySelector('[data-testid="photos-grid-Shanghai"]') !== null);
    const text = root.querySelector('[data-testid="photos-map-list-map-w1"]')?.textContent ?? "";
    expect(text).toContain("Shanghai");
    expect(text).toContain("31.2,121.5");
    // The no-city marker is its own group (honest label, no invented
    // geography).
    expect(text).toContain("(no city)");
    root.querySelector<HTMLElement>('[data-testid="photos-cell-a1"]')?.click();
    expect(openedAssets.at(-1)?.id).toBe("a1");
  });
});

describe("search race pins (naslo-6xx.28)", () => {
  /** Registers a fetch mock whose FIRST /api/photos/search call hangs on
   * a manually-resolved promise (a slow wire) and whose later calls
   * answer at once. Returns the recorded signals and the resolvers for
   * the slow call (an array: the resolver is assigned by the mock's
   * promise executor, after this helper returns). */
  function slowFirstSearchWire(assetForFast: string): {
    signals: Array<AbortSignal | null | undefined>;
    resolvers: Array<(assets: Array<Record<string, unknown>>) => void>;
  } {
    const signals: Array<AbortSignal | null | undefined> = [];
    const resolvers: Array<(assets: Array<Record<string, unknown>>) => void> = [];
    fetchMock.mockImplementation(async (input, init) => {
      const url = String(input);
      const signal = (init as RequestInit | undefined)?.signal;
      if (url === "/api/photos/search") {
        signals.push(signal);
        if (signals.length === 1) {
          return new Promise<Response>((resolve, reject) => {
            resolvers.push((assets) => resolve(jsonResponse(200, { assets })));
            signal?.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")));
          });
        }
        return jsonResponse(200, { assets: [{ id: assetForFast, type: "IMAGE", isFavorite: false }] });
      }
      if (url === "/api/photos/people") {
        return jsonResponse(200, { people: [{ id: "p1", name: "Alice", assetCount: 2 }] });
      }
      return jsonResponse(500, { error: { code: "INTERNAL", message: "unexpected" } });
    });
    return { signals, resolvers };
  }

  async function settle(): Promise<void> {
    await new Promise((r) => setTimeout(r, 20));
  }

  it("a slow search answer cannot overwrite a newer search (seq + abort)", async () => {
    const { signals, resolvers } = slowFirstSearchWire("fast");
    const root = viewRoot();
    renderSearchView(root, ctx);
    const term = root.querySelector<HTMLInputElement>('[data-testid="photos-search-term-w1"]');
    if (term === null) throw new Error("search form missing");
    term.value = "slow";
    root.querySelector<HTMLElement>('[data-testid="photos-search-submit-w1"]')?.click();
    await waitFor(() => signals.length >= 1);
    term.value = "fast";
    root.querySelector<HTMLElement>('[data-testid="photos-search-submit-w1"]')?.click();
    await waitFor(() => root.querySelector('[data-testid="photos-cell-fast"]') !== null);
    // The superseded request is aborted at the transport…
    expect(signals[0]?.aborted).toBe(true);
    // …and its late answer never touches the results surface.
    resolvers[0]?.([{ id: "slow", type: "IMAGE", isFavorite: false }]);
    await settle();
    expect(root.querySelector('[data-testid="photos-cell-slow"]')).toBeNull();
    expect(root.querySelector('[data-testid="photos-cell-fast"]')).not.toBeNull();
  });

  it("a slow person-search answer cannot overwrite a newer one (seq + abort)", async () => {
    const { signals, resolvers } = slowFirstSearchWire("fast");
    const root = viewRoot();
    renderPeopleView(root, ctx);
    await waitFor(() => root.querySelector('[data-testid="photos-person-p1"]') !== null);
    const open = root.querySelector<HTMLElement>('[data-testid="photos-person-open-p1"]');
    if (open === null) throw new Error("person open button missing");
    open.click(); // 1st: slow
    await waitFor(() => signals.length >= 1);
    open.click(); // 2nd: fast
    await waitFor(() => root.querySelector('[data-testid="photos-cell-fast"]') !== null);
    expect(signals[0]?.aborted).toBe(true);
    resolvers[0]?.([{ id: "slow", type: "IMAGE", isFavorite: false }]);
    await settle();
    expect(root.querySelector('[data-testid="photos-cell-slow"]')).toBeNull();
    expect(root.querySelector('[data-testid="photos-cell-fast"]')).not.toBeNull();
  });

  it("a slow load-more is aborted by a newer search and its late page never appends (naslo-6xx.38 on the 6xx.28 guard)", async () => {
    const signals: Array<AbortSignal | null | undefined> = [];
    /** Call 1 (the search) answers at once WITH a continuation; call 2
     * (the load-more) hangs on a manual promise; call 3 (the newer search)
     * answers at once without a continuation. */
    const resolveHang: { current: ((body: unknown) => void) | null } = { current: null };
    fetchMock.mockImplementation(async (input, init) => {
      const url = String(input);
      if (url === "/api/photos/search") {
        const signal = (init as RequestInit | undefined)?.signal;
        signals.push(signal);
        if (signals.length === 1) {
          return jsonResponse(200, { assets: [{ id: "p1", type: "IMAGE", isFavorite: false }], nextCursor: "c2" });
        }
        if (signals.length === 2) {
          return new Promise<Response>((resolve, reject) => {
            resolveHang.current = (respBody: unknown) => resolve(jsonResponse(200, respBody));
            signal?.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")));
          });
        }
        return jsonResponse(200, { assets: [{ id: "q1", type: "IMAGE", isFavorite: false }] });
      }
      return jsonResponse(500, { error: { code: "INTERNAL", message: "unexpected" } });
    });
    const root = viewRoot();
    renderSearchView(root, ctx);
    const term = root.querySelector<HTMLInputElement>('[data-testid="photos-search-term-w1"]');
    if (term === null) throw new Error("search form missing");
    term.value = "first";
    root.querySelector<HTMLElement>('[data-testid="photos-search-submit-w1"]')?.click();
    await waitFor(() => root.querySelector('[data-testid="photos-cell-p1"]') !== null);
    root.querySelector<HTMLElement>('[data-testid="photos-search-more-w1"]')?.click();
    await waitFor(() => signals.length >= 2);
    // A newer search during pagination supersedes the in-flight page…
    term.value = "second";
    root.querySelector<HTMLElement>('[data-testid="photos-search-submit-w1"]')?.click();
    await waitFor(() => root.querySelector('[data-testid="photos-cell-q1"]') !== null);
    // …aborted at the transport…
    expect(signals[1]?.aborted).toBe(true);
    // …and its late answer never appends (the results surface stays the
    // new search's, verbatim — no stitched continuation, NX-0388).
    resolveHang.current?.({ assets: [{ id: "late", type: "IMAGE", isFavorite: false }], nextCursor: "" });
    await settle();
    expect(root.querySelector('[data-testid="photos-cell-late"]')).toBeNull();
    expect(root.querySelector('[data-testid="photos-cell-p1"]')).toBeNull();
    expect(root.querySelector('[data-testid="photos-cell-q1"]')).not.toBeNull();
    // The superseded page left no continuation offer behind.
    expect(root.querySelector<HTMLElement>('[data-testid="photos-search-more-w1"]')?.hidden).toBe(true);
  });
});

describe("libraries view (§6.12)", () => {
  it("create sends folderId (owner is server-derived, naslo-6xx.33); a 204 acknowledgement stays accepted and duplicate clicks are ignored", async () => {
    let resolveScan!: (response: Response) => void;
    const scanResponse = new Promise<Response>((resolve) => { resolveScan = resolve; });
    fetchMock.mockImplementation(async (input) => {
      const url = String(input);
      if (url === "/api/photos/libraries" && calls().at(-1)?.init.method === "POST") {
        return jsonResponse(201, { id: "lib-1", name: "Archive", ownerId: "uuid-1", importPaths: ["/naslo/photos/external/sf-photos"], assetCount: 12 });
      }
      if (url === "/api/photos/libraries") {
        return jsonResponse(200, {
          libraries: [{ id: "lib-1", name: "Archive", ownerId: "uuid-1", importPaths: ["/naslo/photos/external/sf-photos"], exclusionPatterns: ["**/@eaDir/**"], assetCount: 12 }],
        });
      }
      if (url === "/api/photos/libraries/lib-1/scan") {
        return scanResponse;
      }
      return jsonResponse(500, { error: { code: "INTERNAL", message: "unexpected" } });
    });

    const root = viewRoot();
    renderLibrariesView(root, ctx);
    await waitFor(() => root.querySelector('[data-testid="photos-library-lib-1"]') !== null);
    // Observable facts verbatim (§6.12): paths, rules, owner, count.
    const text = root.querySelector('[data-testid="photos-library-lib-1"]')?.textContent ?? "";
    expect(text).toContain("Archive");
    expect(text).toContain("uuid-1");
    expect(text).toContain("/naslo/photos/external/sf-photos");
    expect(text).toContain("**/@eaDir/**");

    root.querySelector<HTMLElement>('[data-testid="photos-library-scan-lib-1"]')?.click();
    root.querySelector<HTMLElement>('[data-testid="photos-library-scan-lib-1"]')?.click();
    expect(fetchMock.mock.calls.filter(([url]) => String(url) === "/api/photos/libraries/lib-1/scan")).toHaveLength(1);
    resolveScan(jsonResponse(200, { status: "accepted" }));
    await waitFor(() => (root.querySelector('[data-testid="photos-library-scanstate-lib-1"]')?.textContent ?? "").includes("accepted"));
    expect(root.querySelector('[data-testid="photos-library-scanstate-lib-1"]')?.textContent).toContain("Scan accepted");
    expect((root.querySelector('[data-testid="photos-library-scan-lib-1"]') as HTMLButtonElement).disabled).toBe(true);

    const name = root.querySelector<HTMLInputElement>('[data-testid="photos-library-name-w1"]');
    const folder = root.querySelector<HTMLInputElement>('[data-testid="photos-library-folder-w1"]');
    const excl = root.querySelector<HTMLInputElement>('[data-testid="photos-library-excl-w1"]');
    if (name === null || folder === null || excl === null) throw new Error("create form missing");
    name.value = "Archive2";
    folder.value = "sf-photos-2";
    excl.value = " **/@eaDir/** , **/lost+found/** ";
    root.querySelector<HTMLElement>('[data-testid="photos-library-create-w1"]')?.click();
    await waitFor(() => calls().some((c) => c.url === "/api/photos/libraries" && c.init.method === "POST"));
    const create = calls().find((c) => c.url === "/api/photos/libraries" && c.init.method === "POST");
    expect(bodyOf(create)).toEqual({
      name: "Archive2",
      folderId: "sf-photos-2",
      exclusionPatterns: ["**/@eaDir/**", "**/lost+found/**"],
    });
  });

  // naslo-ecpcn ②:库管理按钮对非管理主体恒 403——按角色裁剪(授权先
  // 决定可见集合,media 面 naslo-qom4 同款 fail-closed);只读事实列表
  // 与使用权门仍对非管理开放。
  it("trims the management controls for non-admins and keeps the fact list", async () => {
    fetchMock.mockImplementation(async (input) => {
      const url = String(input);
      if (url === "/api/photos/libraries") {
        return jsonResponse(200, {
          libraries: [{ id: "lib-1", name: "Archive", ownerId: "naslo-user-2", importPaths: ["/naslo/photos/external/sf-photos"], assetCount: 12 }],
        });
      }
      return jsonResponse(500, { error: { code: "INTERNAL", message: "unexpected" } });
    });
    const root = viewRoot();
    renderLibrariesView(root, { ...ctx, adminVisible: false });
    await waitFor(() => root.querySelector('[data-testid="photos-library-lib-1"]') !== null);
    expect(root.querySelector('[data-testid="photos-library-lib-1"]')?.textContent).toContain("Archive");
    // 无点击即 403 的死入口:建库表、扫描、删除都不渲染。
    expect(root.querySelector('[data-testid="photos-library-create-w1"]')).toBeNull();
    expect(root.querySelector('[data-testid="photos-library-scan-lib-1"]')).toBeNull();
    expect(root.querySelector('[data-testid="photos-library-delete-lib-1"]')).toBeNull();
    // 管理主体对照:同一视图照旧给出全部管理动词。
    const adminRoot = viewRoot();
    renderLibrariesView(adminRoot, ctx);
    await waitFor(() => adminRoot.querySelector('[data-testid="photos-library-lib-1"]') !== null);
    expect(adminRoot.querySelector('[data-testid="photos-library-create-w1"]')).not.toBeNull();
    expect(adminRoot.querySelector('[data-testid="photos-library-scan-lib-1"]')).not.toBeNull();
    expect(adminRoot.querySelector('[data-testid="photos-library-delete-lib-1"]')).not.toBeNull();
  });
});
