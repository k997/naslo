/*
 * Collections surface tests (naslo-6xx.6.2 consumption, §5.10 Collections
 * 基础管理). The wire pins live in api/media.test.ts; these pin the
 * COMPONENT behavior on that contract, mounted through the full app shell
 * (nav routing included) — playlistsView.test.ts is the shape's twin:
 *
 *   - nav: the Collections root lists the session user's BoxSets via the
 *     upstream IncludeItemTypes vocabulary (types=BoxSet&recursive=true)
 *     and opens a collection into its editor view;
 *   - create: the form POSTs {name,itemIds:[]} and relists (写后必观察);
 *     a blank name issues NO request (the server's 422 pre-echoed);
 *   - entries: read through the ParentId browse face (the upstream-pinned
 *     read for collection content — GET /Items/{collId}/Items is 404),
 *     rendered in the server's intrinsic order; remove DELETEs
 *     {itemIds:[entry id]} and RE-OBSERVES by relisting;
 *   - delete: strong-tier confirm (exact name) then DELETE and back();
 *   - contract honesty: no rename control anywhere (the wire has no
 *     collection PATCH route).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderMediaApp } from "./mediaApp.ts";
import { windowManager } from "../../wm/windowManager.ts";
import { ensureBuiltInAppsRegistered } from "../builtins.ts";
import { languageStore, t } from "../../i18n.ts";
import { formatRefusal } from "../../ui/refusal.ts";

const fetchMock = vi.fn<(input: unknown, init?: RequestInit) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

type FetchCall = { url: string; init: RequestInit };
function calls(): FetchCall[] {
  return fetchMock.mock.calls.map((c) => ({ url: String(c[0]), init: (c[1] ?? {}) as RequestInit }));
}
function bodies(url: string, method?: string): Array<Record<string, unknown>> {
  return calls()
    .filter((c) => c.url === url && (method === undefined || c.init.method === method))
    .map((c) => JSON.parse(String(c.init.body)) as Record<string, unknown>);
}

function byTestId(id: string): HTMLElement {
  const node = document.querySelector(`[data-testid="${id}"]`);
  if (node === null) throw new Error(`no [data-testid="${id}"]`);
  return node as HTMLElement;
}

async function until(cond: () => boolean, what: string): Promise<void> {
  const deadline = Date.now() + 5000;
  for (;;) {
    let ok = false;
    try {
      ok = cond();
    } catch {
      ok = false;
    }
    if (ok) return;
    if (Date.now() > deadline) throw new Error(`timeout waiting for ${what}`);
    await new Promise((r) => setTimeout(r, 5));
  }
}

const HOME = { libraries: [], resume: [], latest: [] };
const LIBS = { libraries: [] };
const COLLECTION = { id: "col1", name: "Space trilogy", type: "BoxSet", isFolder: true, played: false, isFavorite: false };
const COLLECTIONS_PAGE = { items: [COLLECTION], total: 1 };
const ENTRIES = {
  items: [
    { id: "mv1", name: "Feature", type: "Movie", mediaType: "Video", year: 2020, isFolder: false, played: false, isFavorite: false },
    { id: "mv2", name: "Second", type: "Movie", mediaType: "Video", isFolder: false, played: false, isFavorite: false },
  ],
  total: 2,
};

let winId = "";
let root: HTMLElement | null = null;

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  localStorage.clear();
  windowManager.getState().closeAll();
  languageStore.getState().setLocale("en");
  document.body.innerHTML = '<div id="app"></div>';
  ensureBuiltInAppsRegistered();
  winId = windowManager.getState().open("media") ?? "";
  if (winId === "") throw new Error("media window not opened");
});

afterEach(() => {
  if (root !== null) {
    windowManager.getState().close(winId);
    root = null;
  }
  vi.unstubAllGlobals();
});

function mount(): void {
  const record = windowManager.getState().windows.find((w) => w.id === winId);
  if (record === undefined) throw new Error("record missing");
  const container = document.getElementById("app");
  if (container === null) throw new Error("no #app");
  root = renderMediaApp(record);
  container.append(root);
}

/** Routes the whole surface for one collection with two entries. */
function routeStandard(): void {
  fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
    const url = String(input);
    const method = init?.method ?? "GET";
    if (url.startsWith("/api/media/home")) return jsonResponse(200, HOME);
    if (url.startsWith("/api/media/libraries")) return jsonResponse(200, LIBS);
    if (url.startsWith("/api/media/items?")) {
      if (url.includes("parentId=col1")) return jsonResponse(200, ENTRIES);
      return jsonResponse(200, COLLECTIONS_PAGE); // the types=BoxSet listing
    }
    if (url === "/api/media/collections" && method === "POST") {
      return jsonResponse(201, { ...COLLECTION, id: "col2", name: "New set" });
    }
    if (url === "/api/media/collections/col1/items" && method === "POST") return new Response(null, { status: 204 });
    if (url === "/api/media/collections/col1/items" && method === "DELETE") return new Response(null, { status: 204 });
    if (url === "/api/media/collections/col1" && method === "DELETE") return new Response(null, { status: 204 });
    throw new Error(`unexpected fetch ${url} ${method}`);
  });
}

async function openCollections(): Promise<void> {
  mount();
  byTestId(`media-nav-collections-${winId}`).click();
  await until(() => byTestId(`media-collections-title-${winId}`) !== null, "collections view");
  await until(() => byTestId(`media-card-${winId}-0`) !== null, "collection card");
}

describe("collections list + nav", () => {
  it("lists the user's BoxSets via types=BoxSet&recursive=true and opens the editor", async () => {
    routeStandard();
    await openCollections();
    const listing = calls().find((c) => c.url.includes("types=BoxSet"));
    expect(listing?.url).toBe("/api/media/items?recursive=true&types=BoxSet");
    expect(byTestId(`media-card-${winId}-0`).textContent).toContain("Space trilogy");
    byTestId(`media-card-${winId}-0`).click();
    await until(() => byTestId(`media-collection-name-${winId}`) !== null, "collection editor");
    expect(byTestId(`media-collection-name-${winId}`).textContent).toBe("Space trilogy");
    // Entries ride the ParentId browse face (the upstream-pinned read for
    // collection content), in the server's intrinsic order.
    await until(() => {
      const cs = calls().filter((c) => c.url.includes("parentId=col1"));
      return cs.length > 0;
    }, "parentId listing");
    const entriesCall = calls().find((c) => c.url.includes("parentId=col1"));
    expect(entriesCall?.url).toBe("/api/media/items?parentId=col1&startIndex=0&limit=100");
    await until(() => document.querySelector(`[data-testid="media-collection-entry-${winId}-1"]`) !== null, "second entry");
    expect(byTestId(`media-collection-entry-${winId}-0`).textContent).toContain("Feature");
    expect(byTestId(`media-collection-entry-${winId}-1`).textContent).toContain("Second");
    // The nav root highlights the collection editor (collections|collection).
    expect(byTestId(`media-nav-collections-${winId}`).getAttribute("aria-current")).toBe("page");
    // Contract honesty: NO rename control (the wire has no collection PATCH).
    expect(document.querySelector(`[data-testid="media-collection-rename-${winId}"]`)).toBeNull();
  });

  it("renders the empty state when the user has no collections", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url.startsWith("/api/media/home")) return jsonResponse(200, HOME);
      if (url.startsWith("/api/media/libraries")) return jsonResponse(200, LIBS);
      if (url.startsWith("/api/media/items?")) return jsonResponse(200, { items: [], total: 0 });
      throw new Error(`unexpected fetch ${url}`);
    });
    mount();
    byTestId(`media-nav-collections-${winId}`).click();
    await until(() => byTestId(`media-collections-empty-${winId}`).hidden === false, "empty state");
    expect(byTestId(`media-collections-empty-${winId}`).textContent).toBe(t("media.collections.empty"));
  });
});

describe("create", () => {
  it("POSTs {name,itemIds:[]} and relists (写后必观察)", async () => {
    routeStandard();
    await openCollections();
    (byTestId(`media-collections-create-name-${winId}`) as HTMLInputElement).value = "New set";
    byTestId(`media-collections-create-submit-${winId}`).click();
    expect(bodies("/api/media/collections", "POST")).toEqual([{ name: "New set", itemIds: [] }]);
    // The relist follows the creation (a fresh listing session).
    await until(() => {
      const listings = calls().filter((c) => c.url.includes("types=BoxSet"));
      return listings.length >= 2;
    }, "relist after create");
  });

  it("sends NO request for a blank name (the server's 422 pre-echoed)", async () => {
    routeStandard();
    await openCollections();
    byTestId(`media-collections-create-submit-${winId}`).click();
    const expected = formatRefusal("SCHEMA_INVALID", t("media.collections.create.missing"));
    await until(() => byTestId(`media-collections-error-${winId}`).textContent === expected, "pre-echoed refusal");
    // The pre-echo rides the layered face too (naslo-lcmj): mapped lead +
    // folded technical record around the verbatim alert line.
    expect(byTestId(`media-collections-error-${winId}-message`).textContent).toBe(t("errmap.SCHEMA_INVALID.message"));
    expect(byTestId(`media-collections-error-${winId}-action`).textContent).toBe(t("errmap.SCHEMA_INVALID.action"));
    expect((byTestId(`media-collections-error-${winId}-details`) as HTMLDetailsElement).open).toBe(false);
    expect(calls().some((c) => c.url === "/api/media/collections" && c.init.method === "POST")).toBe(false);
  });
});

describe("collection editor", () => {
  it("removes an entry: DELETE body {itemIds:[entry id]} then re-observes by relisting", async () => {
    routeStandard();
    await openCollections();
    byTestId(`media-card-${winId}-0`).click();
    await until(() => document.querySelector(`[data-testid="media-collection-entry-remove-${winId}-0"]`) !== null, "entries");
    byTestId(`media-collection-entry-remove-${winId}-0`).click();
    expect(bodies("/api/media/collections/col1/items", "DELETE")).toEqual([{ itemIds: ["mv1"] }]);
    // The 204 is never rendered as the new state: a fresh relist follows.
    await until(() => {
      const relists = calls().filter((c) => c.url === "/api/media/items?parentId=col1&startIndex=0&limit=100");
      return relists.length >= 2;
    }, "relist after remove");
  });

  it("pages off the upstream total: load-more fetches the next startIndex", async () => {
    routeStandard();
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url.startsWith("/api/media/home")) return jsonResponse(200, HOME);
      if (url.startsWith("/api/media/libraries")) return jsonResponse(200, LIBS);
      if (url.includes("types=BoxSet")) return jsonResponse(200, COLLECTIONS_PAGE);
      if (url.includes("startIndex=100")) {
        return jsonResponse(200, {
          items: [{ id: "m100", name: "Movie 100", type: "Movie", isFolder: false, played: false, isFavorite: false }],
          total: 101,
        });
      }
      if (url.includes("parentId=col1")) {
        return jsonResponse(200, {
          items: Array.from({ length: 100 }, (_, i) => ({
            id: `m${String(i)}`, name: `Movie ${String(i)}`, type: "Movie", isFolder: false, played: false, isFavorite: false,
          })),
          total: 101,
        });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    await openCollections();
    byTestId(`media-card-${winId}-0`).click();
    await until(() => byTestId(`media-collection-total-${winId}`).textContent === "100 / 101", "first page");
    expect(byTestId(`media-collection-more-${winId}`).hidden).toBe(false);
    byTestId(`media-collection-more-${winId}`).click();
    await until(() => byTestId(`media-collection-total-${winId}`).textContent === "101 / 101", "second page");
    expect(byTestId(`media-collection-more-${winId}`).hidden).toBe(true);
    const second = calls().filter((c) => c.url.includes("parentId=col1")).pop();
    expect(second?.url).toContain("startIndex=100");
  });

  it("deletes through the strong confirm (exact name) then walks back", async () => {
    routeStandard();
    await openCollections();
    byTestId(`media-card-${winId}-0`).click();
    await until(() => byTestId(`media-collection-delete-${winId}`) !== null, "delete button");

    // Leg 1: the confirm stays unarmed until the name is retyped exactly.
    byTestId(`media-collection-delete-${winId}`).click();
    await until(() => byTestId("confirm-dialog") !== null, "confirm dialog");
    const okBtn = byTestId("confirm-ok") as HTMLButtonElement;
    expect(okBtn.disabled).toBe(true);
    byTestId("confirm-cancel").click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') === null, "dialog closed");
    expect(calls().some((c) => c.url === "/api/media/collections/col1" && c.init.method === "DELETE")).toBe(false);

    // Leg 2: exact name arms it; DELETE runs and the shell walks back.
    byTestId(`media-collection-delete-${winId}`).click();
    await until(() => byTestId("confirm-dialog") !== null, "confirm dialog again");
    const okBtn2 = byTestId("confirm-ok") as HTMLButtonElement;
    const input2 = byTestId("confirm-input") as HTMLInputElement;
    input2.value = "Space trilogy";
    input2.dispatchEvent(new Event("input"));
    await until(() => okBtn2.disabled === false, "confirm armed");
    okBtn2.click();
    await until(() => byTestId(`media-collections-title-${winId}`) !== null, "back on collections");
    expect(calls().some((c) => c.url === "/api/media/collections/col1" && c.init.method === "DELETE")).toBe(true);
  });

  it("renders a refusal verbatim in place", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url.startsWith("/api/media/home")) return jsonResponse(200, HOME);
      if (url.startsWith("/api/media/libraries")) return jsonResponse(200, LIBS);
      // The parentId branch MUST come first: the entries query also
      // starts with /api/media/items?.
      if (url.includes("parentId=col1")) {
        return jsonResponse(403, { error: { code: "PERMISSION_DENIED", message: "jellyfin denied the request" } });
      }
      if (url.startsWith("/api/media/items?")) return jsonResponse(200, COLLECTIONS_PAGE);
      throw new Error(`unexpected fetch ${url}`);
    });
    await openCollections();
    byTestId(`media-card-${winId}-0`).click();
    const expected = formatRefusal("PERMISSION_DENIED", "jellyfin denied the request");
    await until(() => byTestId(`media-collection-error-${winId}`).textContent === expected, "verbatim refusal");
  });
});
