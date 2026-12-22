/*
 * Playlists surface tests (naslo-6xx.6.2 consumption, §5.10 Playlists
 * 基础管理). The wire pins live in api/media.test.ts; these pin the
 * COMPONENT behavior on that contract, mounted through the full app shell
 * (nav routing included):
 *
 *   - nav: the Playlists root lists the session user's playlists via the
 *     upstream IncludeItemTypes vocabulary (types=Playlist&recursive=true)
 *     and opens a playlist into its editor view;
 *   - create: the form POSTs {name,itemIds:[]} and relists (写后必观察);
 *     a blank name issues NO request (the server's 422 pre-echoed);
 *   - entries: rendered in the server's intrinsic order (the wire has no
 *     reorder route — nothing else is invented); remove DELETEs
 *     {itemIds:[entry id]} and RE-OBSERVES the listing;
 *   - rename: a simple setting that commits on change (§11.1) and adopts
 *     the server's read-back name; empty changes send nothing;
 *   - delete: strong-tier confirm (exact name) then DELETE and back().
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
const PLAYLIST = { id: "pl1", name: "Road trip", type: "Playlist", isFolder: true, played: false, isFavorite: false };
const PLAYLISTS_PAGE = { items: [PLAYLIST], total: 1 };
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

/** Routes the whole surface for one playlist with two entries. */
function routeStandard(): void {
  fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
    const url = String(input);
    const method = init?.method ?? "GET";
    if (url.startsWith("/api/media/home")) return jsonResponse(200, HOME);
    if (url.startsWith("/api/media/libraries")) return jsonResponse(200, LIBS);
    if (url.startsWith("/api/media/items?")) return jsonResponse(200, PLAYLISTS_PAGE);
    if (url === "/api/media/playlists" && method === "POST") {
      return jsonResponse(201, { ...PLAYLIST, id: "pl2", name: "New mix" });
    }
    if (url === "/api/media/playlists/pl1/items" && method === "GET") return jsonResponse(200, ENTRIES);
    if (url === "/api/media/playlists/pl1/items" && method === "POST") return new Response(null, { status: 204 });
    if (url === "/api/media/playlists/pl1/items" && method === "DELETE") return new Response(null, { status: 204 });
    if (url === "/api/media/playlists/pl1" && method === "PATCH") {
      return jsonResponse(200, { ...PLAYLIST, name: "Renamed mix" });
    }
    if (url === "/api/media/playlists/pl1" && method === "DELETE") return new Response(null, { status: 204 });
    throw new Error(`unexpected fetch ${url} ${method}`);
  });
}

async function openPlaylists(): Promise<void> {
  mount();
  byTestId(`media-nav-playlists-${winId}`).click();
  await until(() => byTestId(`media-playlists-title-${winId}`) !== null, "playlists view");
  await until(() => byTestId(`media-card-${winId}-0`) !== null, "playlist card");
}

describe("playlists list + nav", () => {
  it("lists the user's playlists via types=Playlist&recursive=true and opens the editor", async () => {
    routeStandard();
    await openPlaylists();
    const listing = calls().find((c) => c.url.startsWith("/api/media/items?"));
    // The upstream IncludeItemTypes vocabulary rides the items query
    // verbatim (itemsQueryString order: recursive before types).
    expect(listing?.url).toBe("/api/media/items?recursive=true&types=Playlist");
    expect(byTestId(`media-card-${winId}-0`).textContent).toContain("Road trip");
    byTestId(`media-card-${winId}-0`).click();
    await until(() => byTestId(`media-playlist-name-${winId}`) !== null, "playlist editor");
    expect(byTestId(`media-playlist-name-${winId}`).textContent).toBe("Road trip");
    // Entries render in the server's intrinsic order (no reorder wire, no
    // client-side sorting invented on top of it).
    await until(() => document.querySelector(`[data-testid="media-playlist-entry-${winId}-1"]`) !== null, "second entry");
    expect(byTestId(`media-playlist-entry-${winId}-0`).textContent).toContain("Feature");
    expect(byTestId(`media-playlist-entry-${winId}-1`).textContent).toContain("Second");
    // The nav root highlights the playlist editor (playlists | playlist).
    expect(byTestId(`media-nav-playlists-${winId}`).getAttribute("aria-current")).toBe("page");
  });

  it("renders the empty state when the user has no playlists", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url.startsWith("/api/media/home")) return jsonResponse(200, HOME);
      if (url.startsWith("/api/media/libraries")) return jsonResponse(200, LIBS);
      if (url.startsWith("/api/media/items?")) return jsonResponse(200, { items: [], total: 0 });
      throw new Error(`unexpected fetch ${url}`);
    });
    mount();
    byTestId(`media-nav-playlists-${winId}`).click();
    await until(() => byTestId(`media-playlists-empty-${winId}`).hidden === false, "empty state");
    expect(byTestId(`media-playlists-empty-${winId}`).textContent).toBe(t("media.playlists.empty"));
  });
});

describe("create", () => {
  it("POSTs {name,itemIds:[]} and relists (写后必观察)", async () => {
    routeStandard();
    await openPlaylists();
    (byTestId(`media-playlists-create-name-${winId}`) as HTMLInputElement).value = "New mix";
    byTestId(`media-playlists-create-submit-${winId}`).click();
    expect(bodies("/api/media/playlists", "POST")).toEqual([{ name: "New mix", itemIds: [] }]);
    // The relist follows the creation (a fresh listing session).
    await until(() => {
      const listings = calls().filter((c) => c.url.startsWith("/api/media/items?"));
      return listings.length >= 2;
    }, "relist after create");
  });

  it("sends NO request for a blank name (the server's 422 pre-echoed)", async () => {
    routeStandard();
    await openPlaylists();
    byTestId(`media-playlists-create-submit-${winId}`).click();
    const expected = formatRefusal("SCHEMA_INVALID", t("media.playlists.create.missing"));
    await until(() => byTestId(`media-playlists-error-${winId}`).textContent === expected, "pre-echoed refusal");
    // The pre-echo rides the layered face too (naslo-lcmj): mapped lead +
    // folded technical record around the verbatim alert line.
    expect(byTestId(`media-playlists-error-${winId}-message`).textContent).toBe(t("errmap.SCHEMA_INVALID.message"));
    expect(byTestId(`media-playlists-error-${winId}-action`).textContent).toBe(t("errmap.SCHEMA_INVALID.action"));
    expect((byTestId(`media-playlists-error-${winId}-details`) as HTMLDetailsElement).open).toBe(false);
    expect(calls().some((c) => c.url === "/api/media/playlists" && c.init.method === "POST")).toBe(false);
  });
});

describe("playlist editor", () => {
  it("removes an entry: DELETE body {itemIds:[entry id]} then re-observes the listing", async () => {
    routeStandard();
    await openPlaylists();
    byTestId(`media-card-${winId}-0`).click();
    await until(() => document.querySelector(`[data-testid="media-playlist-entry-remove-${winId}-0"]`) !== null, "entries");
    byTestId(`media-playlist-entry-remove-${winId}-0`).click();
    expect(bodies("/api/media/playlists/pl1/items", "DELETE")).toEqual([{ itemIds: ["mv1"] }]);
    // The 204 is never rendered as the new state: a fresh GET follows.
    await until(() => {
      const gets = calls().filter((c) => c.url === "/api/media/playlists/pl1/items" && c.init.method === "GET");
      return gets.length >= 2;
    }, "re-observe after remove");
  });

  it("renames on change (§11.1 immediate commit) and adopts the server's read-back name", async () => {
    routeStandard();
    await openPlaylists();
    byTestId(`media-card-${winId}-0`).click();
    await until(() => byTestId(`media-playlist-rename-${winId}`) !== null, "rename input");
    const input = byTestId(`media-playlist-rename-${winId}`) as HTMLInputElement;
    input.value = "Renamed mix";
    input.dispatchEvent(new Event("change"));
    expect(bodies("/api/media/playlists/pl1", "PATCH")).toEqual([{ name: "Renamed mix" }]);
    await until(() => byTestId(`media-playlist-name-${winId}`).textContent === "Renamed mix", "read-back name");
    expect(input.value).toBe("Renamed mix");
  });

  it("sends nothing for an empty or unchanged rename", async () => {
    routeStandard();
    await openPlaylists();
    byTestId(`media-card-${winId}-0`).click();
    await until(() => byTestId(`media-playlist-rename-${winId}`) !== null, "rename input");
    const input = byTestId(`media-playlist-rename-${winId}`) as HTMLInputElement;
    input.value = "";
    input.dispatchEvent(new Event("change"));
    await until(() => byTestId(`media-playlist-error-${winId}`).textContent !== "", "blank refusal");
    // The client-side 422 pre-echo rides the layered face (naslo-0wfp):
    // mapped lead + action around the verbatim line, technical record
    // folded away — and still no request that is already refused.
    expect(byTestId(`media-playlist-error-${winId}-message`).textContent).toBe(t("errmap.SCHEMA_INVALID.message"));
    expect(byTestId(`media-playlist-error-${winId}-action`).textContent).toBe(t("errmap.SCHEMA_INVALID.action"));
    expect((byTestId(`media-playlist-error-${winId}-details`) as HTMLDetailsElement).open).toBe(false);
    expect(calls().some((c) => c.url === "/api/media/playlists/pl1" && c.init.method === "PATCH")).toBe(false);
    const patches = calls().filter((c) => c.url === "/api/media/playlists/pl1" && c.init.method === "PATCH");
    expect(patches).toEqual([]);
  });

  it("deletes through the strong confirm (exact name) then walks back", async () => {
    routeStandard();
    await openPlaylists();
    byTestId(`media-card-${winId}-0`).click();
    await until(() => byTestId(`media-playlist-delete-${winId}`) !== null, "delete button");

    // Leg 1: the confirm stays unarmed until the name is retyped exactly.
    byTestId(`media-playlist-delete-${winId}`).click();
    await until(() => byTestId("confirm-dialog") !== null, "confirm dialog");
    const okBtn = byTestId("confirm-ok") as HTMLButtonElement;
    expect(okBtn.disabled).toBe(true);
    byTestId("confirm-cancel").click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') === null, "dialog closed");
    expect(calls().some((c) => c.url === "/api/media/playlists/pl1" && c.init.method === "DELETE")).toBe(false);

    // Leg 2: exact name arms it; DELETE runs and the shell walks back.
    byTestId(`media-playlist-delete-${winId}`).click();
    await until(() => byTestId("confirm-dialog") !== null, "confirm dialog again");
    const okBtn2 = byTestId("confirm-ok") as HTMLButtonElement;
    const input2 = byTestId("confirm-input") as HTMLInputElement;
    input2.value = "Road trip";
    input2.dispatchEvent(new Event("input"));
    await until(() => okBtn2.disabled === false, "confirm armed");
    okBtn2.click();
    await until(() => byTestId(`media-playlists-title-${winId}`) !== null, "back on playlists");
    expect(calls().some((c) => c.url === "/api/media/playlists/pl1" && c.init.method === "DELETE")).toBe(true);
  });

  it("renders a refusal verbatim in place", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url.startsWith("/api/media/home")) return jsonResponse(200, HOME);
      if (url.startsWith("/api/media/libraries")) return jsonResponse(200, LIBS);
      if (url.startsWith("/api/media/items?")) return jsonResponse(200, PLAYLISTS_PAGE);
      if (url === "/api/media/playlists/pl1/items") {
        return jsonResponse(403, { error: { code: "PERMISSION_DENIED", message: "jellyfin denied the request" } });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    await openPlaylists();
    byTestId(`media-card-${winId}-0`).click();
    const expected = formatRefusal("PERMISSION_DENIED", "jellyfin denied the request");
    await until(() => byTestId(`media-playlist-error-${winId}`).textContent === expected, "verbatim refusal");
    // The wordless refusal leg rides the layered face (naslo-0wfp): the
    // verbatim alert line keeps its original testid and bytes, led by the
    // mapped human message + suggested action, technical record folded.
    expect(byTestId(`media-playlist-error-${winId}-message`).textContent).toBe(t("errmap.PERMISSION_DENIED.message"));
    expect(byTestId(`media-playlist-error-${winId}-action`).textContent).toBe(t("errmap.PERMISSION_DENIED.action"));
    expect((byTestId(`media-playlist-error-${winId}-details`) as HTMLDetailsElement).open).toBe(false);
  });
});
