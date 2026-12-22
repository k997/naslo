/*
 * Media App component tests (naslo-6xx.6.1). Assertions bind
 * data-testid only; expected copy comes from the en catalog; item/library
 * names are product data asserted VERBATIM. Wire answers are scripted
 * per route against internal/api/media.go shapes (see api/media.test.ts
 * for the byte-level pins — these tests cover the component behavior on
 * top of that contract):
 *
 *   - registry: the media app is registered, singleton policy;
 *   - home: home+libraries aggregate → resume/latest rows + library
 *     sections grouped by collectionType (unknown types verbatim);
 *   - home refusal: in place through the layered face (mapped copy +
 *     verbatim formatRefusal line + folded record);
 *   - library browse: items query parentId+recursive+types; load-more off
 *     the upstream total; folder drill keeps the server's children shape
 *     (no types filter);
 *   - item detail: favorite/played toggles POST/DELETE and adopt the
 *     server's response state (never the request intent);
 *   - item detail phase-2 (6xx.6.2 consumption): the download button
 *     mints a ticket plan and hands the resourceUrl VERBATIM to an
 *     <a download>; add-to-playlist lists the user's playlists and the
 *     pick commits immediately (§11.1);
 *   - play navigation: leaf with resume position offers Resume +
 *     Start over and the player mounts (video src = ticket route, full
 *     chain pinned in player.test.ts);
 *   - search: debounced q= search renders results;
 *   - back stack navigation.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderMediaApp } from "./mediaApp.ts";
import { sessionStore } from "../../store/session.ts";
import { windowManager } from "../../wm/windowManager.ts";
import { ensureBuiltInAppsRegistered, mediaApp } from "../builtins.ts";
import { languageStore, t } from "../../i18n.ts";
import { formatRefusal } from "../../ui/refusal.ts";
import type { MediaItem } from "../../api/media.ts";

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

/** Routes scripted fetch answers by URL prefix (first match wins). An
 * answer MAY return a promise (a deferred/slow wire for race pins). */
function routeByURL(routes: Array<{ prefix: string; answer: (url: string, init: RequestInit) => Response | Promise<Response> }>): void {
  fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
    const url = String(input);
    for (const r of routes) {
      if (url.startsWith(r.prefix)) return r.answer(url, init ?? {});
    }
    throw new Error(`unexpected fetch ${url}`);
  });
}

async function until(cond: () => boolean, what: string): Promise<void> {
  const deadline = Date.now() + 5000;
  for (;;) {
    let ok = false;
    try {
      ok = cond();
    } catch {
      ok = false; // byTestId throws while the DOM is still settling
    }
    if (ok) return;
    if (Date.now() > deadline) throw new Error(`timeout waiting for ${what}`);
    await new Promise((r) => setTimeout(r, 5));
  }
}

function byTestId(id: string): HTMLElement {
  const node = document.querySelector(`[data-testid="${id}"]`);
  if (node === null) throw new Error(`no [data-testid="${id}"]`);
  return node as HTMLElement;
}

const HOME = {
  libraries: [
    { id: "lib1", name: "Movies", type: "CollectionFolder", isFolder: true, played: false, isFavorite: false },
  ],
  resume: [
    {
      id: "ep9", name: "Episode Nine", type: "Episode", mediaType: "Video", isFolder: false,
      played: false, isFavorite: false, playbackPositionTicks: 600_000_000, playedPercentage: 8.3,
      posterUrl: "/api/media/resources/resume-poster?tag=resume-v2",
    },
  ],
  latest: [
    { id: "mv1", name: "Feature", type: "Movie", mediaType: "Video", year: 2020, isFolder: false, played: false, isFavorite: false,
      posterUrl: "/api/media/resources/latest-poster?tag=latest-v3" },
  ],
};
const LIBS = {
  libraries: [
    {
      libraryUid: "lib1", name: "Movies", collectionType: "movies", mountPath: "/naslo/media/sf_movies",
      sharedFolders: ["sf_movies"], allowedPrincipals: ["p1"], refreshStatus: "Idle",
    },
    {
      libraryUid: "lib2", name: "TV", collectionType: "tvshows", mountPath: "/naslo/media/sf_tv",
      sharedFolders: ["sf_tv"], allowedPrincipals: ["p1"], refreshStatus: "Idle",
    },
    {
      libraryUid: "lib3", name: "Pictures", collectionType: "homevideos", mountPath: "/naslo/media/sf_p",
      sharedFolders: ["sf_p"], allowedPrincipals: ["p1"], refreshStatus: "Idle", drift: "paths edited upstream",
    },
  ],
};
const MOVIES_PAGE = {
  items: [
    { id: "mv1", name: "Feature", type: "Movie", mediaType: "Video", year: 2020, isFolder: false, played: false, isFavorite: false },
    { id: "col1", name: "Box Set", type: "BoxSet", isFolder: true, played: false, isFavorite: false },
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
  sessionStore.getState().reset();
  vi.unstubAllGlobals();
});

function mount(): HTMLElement {
  const record = windowManager.getState().windows.find((w) => w.id === winId);
  if (record === undefined) throw new Error("record missing");
  const container = document.getElementById("app");
  if (container === null) throw new Error("no #app");
  root = renderMediaApp(record);
  container.append(root);
  return root;
}

describe("registry", () => {
  it("registers the media app as a singleton with the catalog title", () => {
    const desc = mediaApp;
    expect(desc.id).toBe("media");
    expect(desc.policy).toBe("singleton");
    expect(desc.titleKey).toBe("app.media.title");
    expect(t(desc.titleKey)).toBe("Media");
  });
});

describe("home", () => {
  it("renders resume/latest rows and library sections grouped by collectionType", async () => {
    routeByURL([
      { prefix: "/api/media/home", answer: () => jsonResponse(200, HOME) },
      { prefix: "/api/media/libraries", answer: () => jsonResponse(200, LIBS) },
    ]);
    mount();
    await until(() => byTestId(`media-home-${winId}`).children.length > 0, "home body");
    // Resume + latest rows: names are product data, verbatim.
    await until(() => byTestId(`media-card-${winId}-0`).textContent?.includes("Episode Nine") === true, "resume card");
    expect(byTestId(`media-home-latest-${winId}`).textContent).toContain("Feature");
    await until(() => {
      const resumeImage = document.querySelector(`[data-testid="media-home-resume-${winId}"] [data-testid="media-card-image-${winId}-0"]`) as HTMLImageElement | null;
      const latestImage = document.querySelector(`[data-testid="media-home-latest-${winId}"] [data-testid="media-card-image-${winId}-0"]`) as HTMLImageElement | null;
      return resumeImage?.src.includes("resume-v2") === true && latestImage?.src.includes("latest-v3") === true;
    }, "resume and latest poster URLs");
    // Sections: fixed keys for known types, verbatim type string otherwise.
    expect(byTestId(`media-home-section-${winId}-movies`).textContent).toContain("Movies");
    expect(byTestId(`media-home-section-${winId}-tvshows`).textContent).toContain("TV");
    // homevideos has no catalog key: the server vocabulary renders verbatim,
    // and its drift fact rides along (product data).
    const other = byTestId(`media-home-section-${winId}-homevideos`);
    expect(other.textContent).toContain("homevideos");
  });

  it("renders the empty-library face with the real Libraries entry for admins (naslo-qom4)", async () => {
    sessionStore.getState().setRole("ADMIN");
    routeByURL([
      { prefix: "/api/media/home", answer: () => jsonResponse(200, { libraries: [], resume: [], latest: [] }) },
      { prefix: "/api/media/libraries", answer: () => jsonResponse(200, { libraries: [] }) },
    ]);
    mount();
    await until(() =>
      byTestId(`media-home-nolibraries-${winId}`).textContent?.includes(t("media.home.libraries.empty")) === true,
    "empty message");
    // The empty face points at the REAL in-app entry (the Libraries admin
    // nav destination) — no invented copy.
    expect(byTestId(`media-home-nolibraries-open-${winId}`).textContent).toBe(t("media.nav.admin"));
    expect(byTestId(`media-nav-admin-${winId}`)).toBeTruthy();
  });

  it("hides the Libraries management entry from non-admins (naslo-qom4: 授权先决定可见集合)", async () => {
    sessionStore.getState().setRole("USER");
    routeByURL([
      { prefix: "/api/media/home", answer: () => jsonResponse(200, { libraries: [], resume: [], latest: [] }) },
      { prefix: "/api/media/libraries", answer: () => jsonResponse(200, { libraries: [] }) },
    ]);
    mount();
    await until(() =>
      byTestId(`media-home-nolibraries-${winId}`).textContent?.includes(t("media.home.libraries.empty")) === true,
    "empty message (non-admin)");
    // 诚实空文案仍在;管理入口(导航项与空面 CTA)都不可见——没有
    // 点击即 403 的死入口,也没有管理拓扑的侦察面。
    expect(document.querySelector(`[data-testid="media-home-nolibraries-open-${winId}"]`)).toBeNull();
    expect(document.querySelector(`[data-testid="media-nav-admin-${winId}"]`)).toBeNull();
  });

  it("renders a refusal in place (layered face, verbatim line kept) and stays alive", async () => {
    routeByURL([
      {
        prefix: "/api/media/home",
        answer: () => jsonResponse(403, { error: { code: "PERMISSION_DENIED", message: "jellyfin denied the request" } }),
      },
      { prefix: "/api/media/libraries", answer: () => jsonResponse(200, LIBS) },
    ]);
    mount();
    const expected = formatRefusal("PERMISSION_DENIED", "jellyfin denied the request");
    await until(() => byTestId(`media-home-error-${winId}`).hidden === false, "in-place refusal shown");
    // The verbatim refusal survives byte-for-byte as the raw alert line...
    expect(byTestId(`media-home-refusal-${winId}`).textContent).toBe(expected);
    // ...led by the mapped human message + suggested action, with the
    // technical record folded away by default (ui/refusal errorBox).
    expect(byTestId(`media-home-refusal-${winId}-message`).textContent).toBe(t("errmap.PERMISSION_DENIED.message"));
    expect(byTestId(`media-home-refusal-${winId}-action`).textContent).toBe(t("errmap.PERMISSION_DENIED.action"));
    expect((byTestId(`media-home-refusal-${winId}-details`) as HTMLDetailsElement).open).toBe(false);
    expect(byTestId(`media-nav-home-${winId}`).getAttribute("aria-current")).toBe("page");
  });
});

describe("browse", () => {
  beforeEach(() => {
    routeByURL([
      { prefix: "/api/media/home", answer: () => jsonResponse(200, HOME) },
      { prefix: "/api/media/libraries", answer: () => jsonResponse(200, LIBS) },
      { prefix: "/api/media/items/mv1", answer: () => jsonResponse(200, MOVIES_PAGE.items[0]) },
      { prefix: "/api/media/items/col1", answer: () => jsonResponse(200, MOVIES_PAGE.items[1]) },
      { prefix: "/api/media/items?", answer: () => jsonResponse(200, MOVIES_PAGE) },
    ]);
  });

  it("opens a library with parentId+recursive+types mapped from the collection type", async () => {
    mount();
    await until(() => byTestId(`media-library-card-${winId}-lib1`) !== null, "library card");
    byTestId(`media-library-card-${winId}-lib1`).click();
    await until(() => byTestId(`media-browse-title-${winId}`).textContent === "Movies", "browse title");
    const itemsCall = calls().find((c) => c.url.startsWith("/api/media/items?"));
    expect(itemsCall?.url).toBe("/api/media/items?parentId=lib1&recursive=true&types=Movie&startIndex=0&limit=100");
    await until(() => byTestId(`media-card-${winId}-0`).textContent?.includes("Feature") === true, "movie card");
    expect(byTestId(`media-browse-total-${winId}`).textContent).toBe("2 / 2");
    // Load-more hidden when everything is on the page.
    expect(byTestId(`media-browse-more-${winId}`).hidden).toBe(true);
  });

  // naslo-9o28c: an empty listing wears the .media-empty skin (art +
  // copy) with its own contextual line — not a bare status paragraph.
  it("renders an empty listing as the media-empty face with its own copy", async () => {
    routeByURL([
      { prefix: "/api/media/home", answer: () => jsonResponse(200, HOME) },
      { prefix: "/api/media/libraries", answer: () => jsonResponse(200, LIBS) },
      { prefix: "/api/media/items?", answer: () => jsonResponse(200, { items: [], total: 0 }) },
    ]);
    mount();
    await until(() => byTestId(`media-library-card-${winId}-lib1`) !== null, "library card");
    byTestId(`media-library-card-${winId}-lib1`).click();
    const empty = byTestId(`media-browse-empty-${winId}`);
    await until(() => empty.hidden === false, "empty face visible");
    expect(empty.classList.contains("media-empty")).toBe(true);
    expect(empty.querySelector(".media-empty-title")?.textContent).toBe(t("media.browse.empty"));
    expect(empty.querySelector(".media-empty-art")).not.toBeNull();
  });

  it("renders a listing refusal through the layered face with its own retry (naslo-lcmj)", async () => {
    routeByURL([
      { prefix: "/api/media/home", answer: () => jsonResponse(200, HOME) },
      { prefix: "/api/media/libraries", answer: () => jsonResponse(200, LIBS) },
      {
        prefix: "/api/media/items?",
        answer: () => jsonResponse(403, { error: { code: "PERMISSION_DENIED", message: "jellyfin denied the request" } }),
      },
    ]);
    mount();
    await until(() => byTestId(`media-library-card-${winId}-lib1`) !== null, "library card");
    byTestId(`media-library-card-${winId}-lib1`).click();
    const expected = formatRefusal("PERMISSION_DENIED", "jellyfin denied the request");
    // The verbatim alert line keeps its original testid and bytes...
    await until(() => byTestId(`media-browse-error-${winId}`).textContent === expected, "verbatim refusal");
    expect(byTestId(`media-browse-error-${winId}`).closest(".naslo-refusal")?.getAttribute("role")).toBe("alert");
    expect(byTestId(`media-browse-error-${winId}`).getAttribute("role")).toBeNull();
    // ...led by the mapped human message + suggested action, the
    // technical record folded away (ui/refusal errorBox).
    expect(byTestId(`media-browse-error-${winId}-message`).textContent).toBe(t("errmap.PERMISSION_DENIED.message"));
    expect(byTestId(`media-browse-error-${winId}-action`).textContent).toBe(t("errmap.PERMISSION_DENIED.action"));
    expect((byTestId(`media-browse-error-${winId}-details`) as HTMLDetailsElement).open).toBe(false);
    // The box carries its own retry: re-list from the head (a fresh
    // listing session, never a stale continuation).
    byTestId(`media-browse-error-${winId}-retry`).click();
    await until(() => calls().filter((c) => c.url.startsWith("/api/media/items?")).length >= 2, "relist on retry");
  });

  it("drills into a folder without a types filter (the server decides children)", async () => {
    mount();
    await until(() => byTestId(`media-library-card-${winId}-lib1`) !== null, "library card");
    byTestId(`media-library-card-${winId}-lib1`).click();
    await until(() => byTestId(`media-card-${winId}-1`) !== null, "folder card");
    byTestId(`media-card-${winId}-1`).click(); // Box Set (isFolder)
    await until(() => byTestId(`media-browse-title-${winId}`).textContent === "Box Set", "folder title");
    const folderCall = calls().filter((c) => c.url.startsWith("/api/media/items?")).pop();
    expect(folderCall?.url).toBe("/api/media/items?parentId=col1&startIndex=0&limit=100");
  });

  it("re-lists with the chosen sort and filter vocabulary (upstream enums, verbatim)", async () => {
    routeByURL([
      { prefix: "/api/media/home", answer: () => jsonResponse(200, HOME) },
      { prefix: "/api/media/libraries", answer: () => jsonResponse(200, LIBS) },
      { prefix: "/api/media/items/mv1", answer: () => jsonResponse(200, MOVIES_PAGE.items[0]) },
      {
        prefix: "/api/media/items?",
        answer: (url) => jsonResponse(200, url.includes("IsFavorite") ? { items: [MOVIES_PAGE.items[0]], total: 1 } : MOVIES_PAGE),
      },
    ]);
    mount();
    await until(() => byTestId(`media-library-card-${winId}-lib1`) !== null, "library card");
    byTestId(`media-library-card-${winId}-lib1`).click();
    await until(() => byTestId(`media-card-${winId}-0`) !== null, "first listing");

    // Sort: upstream ItemSortBy + SortOrder enums quoted verbatim
    // (browse.go maps sortBy/sortOrder straight through).
    const sort = byTestId(`media-browse-sort-${winId}`) as HTMLSelectElement;
    const order = byTestId(`media-browse-order-${winId}`) as HTMLSelectElement;
    sort.value = "DateCreated";
    sort.dispatchEvent(new Event("change"));
    await until(() => {
      const cs = calls().filter((c) => c.url.startsWith("/api/media/items?"));
      return cs.length >= 2 && cs[cs.length - 1]?.url.includes("sortBy=DateCreated") === true;
    }, "sort relist");
    order.value = "Descending";
    order.dispatchEvent(new Event("change"));
    await until(() => {
      const cs = calls().filter((c) => c.url.startsWith("/api/media/items?"));
      return cs[cs.length - 1]?.url.includes("sortBy=DateCreated&sortOrder=Descending") === true;
    }, "order relist");

    // Filters: the wire's comma-joined ItemFilter string.
    const fav = byTestId(`media-browse-filter-${winId}-IsFavorite`) as HTMLInputElement;
    const played = byTestId(`media-browse-filter-${winId}-IsPlayed`) as HTMLInputElement;
    fav.checked = true;
    fav.dispatchEvent(new Event("change"));
    await until(() => {
      const cs = calls().filter((c) => c.url.startsWith("/api/media/items?"));
      return cs[cs.length - 1]?.url.includes("filters=IsFavorite") === true;
    }, "filter relist");
    played.checked = true;
    played.dispatchEvent(new Event("change"));
    await until(() => {
      const cs = calls().filter((c) => c.url.startsWith("/api/media/items?"));
      // URLSearchParams percent-encodes the comma; the server decodes it
      // back to the browse.go "IsPlayed,IsUnPlayed,IsFavorite" shape.
      return cs[cs.length - 1]?.url.includes("filters=IsPlayed%2CIsFavorite") === true; // enum declaration order
    }, "joined filters");
    // A fresh listing session starts at the head (startIndex=0 again).
    const last = calls().filter((c) => c.url.startsWith("/api/media/items?")).pop();
    expect(last?.url).toContain("startIndex=0");
  });

  it("pages off the upstream total: load-more fetches the next startIndex", async () => {
    routeByURL([
      { prefix: "/api/media/home", answer: () => jsonResponse(200, HOME) },
      { prefix: "/api/media/libraries", answer: () => jsonResponse(200, LIBS) },
      {
        prefix: "/api/media/items/mv1",
        answer: () => jsonResponse(200, MOVIES_PAGE.items[0]),
      },
      {
        prefix: "/api/media/items?",
        answer: (url) => {
          if (url.includes("startIndex=100")) {
            // The tail page: one last item closes the gap to total=101.
            return jsonResponse(200, {
              items: [{ id: "m100", name: "Movie 100", type: "Movie", isFolder: false, played: false, isFavorite: false }],
              total: 101,
            });
          }
          return jsonResponse(200, {
            items: Array.from({ length: 100 }, (_, i) => ({
              id: `m${String(i)}`, name: `Movie ${String(i)}`, type: "Movie", isFolder: false, played: false, isFavorite: false,
            })),
            total: 101,
          });
        },
      },
    ]);
    mount();
    await until(() => byTestId(`media-library-card-${winId}-lib1`) !== null, "library card");
    byTestId(`media-library-card-${winId}-lib1`).click();
    await until(() => byTestId(`media-browse-total-${winId}`).textContent === "100 / 101", "first page");
    expect(byTestId(`media-browse-more-${winId}`).hidden).toBe(false);
    byTestId(`media-browse-more-${winId}`).click();
    await until(() => byTestId(`media-browse-total-${winId}`).textContent === "101 / 101", "second page");
    expect(byTestId(`media-browse-more-${winId}`).hidden).toBe(true);
    const secondCall = calls().filter((c) => c.url.startsWith("/api/media/items?")).pop();
    expect(secondCall?.url).toContain("startIndex=100");
  });
});

describe("browse scroll memory (naslo-6xx.39)", () => {
  // The acceptance shape: a hundred-card grid, scrolled to the middle,
  // detail opened, back — the offset survives and the data is fresh.
  const HUNDRED = {
    items: Array.from({ length: 100 }, (_, i) => ({
      id: `m${String(i)}`, name: `Movie ${String(i)}`, type: "Movie", mediaType: "Video",
      isFolder: false, played: false, isFavorite: false,
    })),
    total: 100,
  };

  beforeEach(() => {
    routeByURL([
      { prefix: "/api/media/home", answer: () => jsonResponse(200, HOME) },
      { prefix: "/api/media/libraries", answer: () => jsonResponse(200, LIBS) },
      { prefix: "/api/media/items/m0", answer: () => jsonResponse(200, HUNDRED.items[0]) },
      { prefix: "/api/media/items?", answer: () => jsonResponse(200, HUNDRED) },
    ]);
  });

  /** Installs the scroll seam on the shell's content box (jsdom has no
   * layout, so reads/writes are captured in a local store) and emulates
   * the UA remount clamp on it: replaceChildren drops the old content's
   * height, the UA snaps scrollTop to 0 — the exact behavior the ticket
   * fixes against. mediaApp.render() clears only this node. */
  function installScrollSeam(): HTMLElement {
    const content = byTestId(`media-content-${winId}`);
    let offset = 0;
    Object.defineProperty(content, "scrollTop", {
      configurable: true,
      get: () => offset,
      set: (v: number) => { offset = v; },
    });
    const native = content.replaceChildren.bind(content);
    content.replaceChildren = (...nodes: Node[]) => {
      native(...nodes);
      offset = 0; // UA clamp: no children → no height → top
    };
    return content;
  }

  async function openBrowseScrolledToMiddle(): Promise<HTMLElement> {
    mount();
    await until(() => byTestId(`media-library-card-${winId}-lib1`) !== null, "library card");
    byTestId(`media-library-card-${winId}-lib1`).click();
    await until(() => byTestId(`media-card-${winId}-0`) !== null, "browse cards");
    const content = installScrollSeam();
    content.scrollTop = 500; // middle of the hundred-card grid
    return content;
  }

  it("restores the browse scroll offset when returning from detail", async () => {
    const content = await openBrowseScrolledToMiddle();
    byTestId(`media-card-${winId}-0`).click(); // leaf → detail (remount clamps to 0)
    await until(() => byTestId(`media-detail-name-${winId}`) !== null, "detail");
    expect(content.scrollTop).toBe(0); // the clamp the fix works against

    byTestId(`media-nav-back-${winId}`).click();
    await until(() => byTestId(`media-browse-title-${winId}`) !== null, "browse again");
    // The restore rides the refetched listing (the mount alone is too
    // early — the grid is empty until the page lands), not the mount:
    await until(() => byTestId(`media-card-${winId}-0`) !== null, "cards re-rendered");
    expect(content.scrollTop).toBe(500);
  });

  it("re-pulls the listing when returning so detail-page edits stay visible", async () => {
    const content = await openBrowseScrolledToMiddle();
    // Count only the lib1 listing session (the detail face's playlist/
    // collection pickers also query /api/media/items? — not the browse).
    const listingCalls = (): FetchCall[] =>
      calls().filter((c) => c.url.startsWith("/api/media/items?") && c.url.includes("parentId=lib1"));
    const before = listingCalls().length;
    byTestId(`media-card-${winId}-0`).click();
    await until(() => byTestId(`media-detail-name-${winId}`) !== null, "detail");
    byTestId(`media-nav-back-${winId}`).click();
    await until(() => listingCalls().length === before + 1, "refetch on back");
    // A fresh listing session starts at the head (never a stale
    // continuation of the pre-detail pages).
    expect(listingCalls()[before]?.url).toBe("/api/media/items?parentId=lib1&recursive=true&types=Movie&startIndex=0&limit=100");
    await until(() => byTestId(`media-card-${winId}-0`) !== null, "cards back");
    expect(content.scrollTop).toBe(500);
  });
});

describe("item detail", () => {
  // The home resume row's first card is ep9 (HOME.resume[0]) — detail
  // tests navigate from there.
  const DETAIL_ITEM = {
    id: "ep9", name: "Episode Nine", type: "Episode", mediaType: "Video",
    runtimeTicks: 30 * 60 * 10_000_000, container: "mp4", isFolder: false, played: false,
    isFavorite: false, playbackPositionTicks: 600_000_000,
    posterUrl: "/api/media/resources/poster-ticket?tag=poster-v2",
    backdropUrls: ["/api/media/resources/backdrop-ticket?tag=backdrop-v4"],
  };
  const PLAYLIST_ITEM = {
    id: "pl9", name: "Road trip", type: "Playlist", isFolder: true, played: false, isFavorite: false,
  };
  const COLLECTION_ITEM = {
    id: "col9", name: "Space trilogy", type: "BoxSet", isFolder: true, played: false, isFavorite: false,
  };

  beforeEach(() => {
    routeByURL([
      { prefix: "/api/media/home", answer: () => jsonResponse(200, HOME) },
      { prefix: "/api/media/libraries", answer: () => jsonResponse(200, LIBS) },
      { prefix: "/api/media/items/ep9/favorite", answer: () => jsonResponse(200, { id: "ep9", isFavorite: true }) },
      // Longer prefixes FIRST: routeByURL is first-match-wins, and
      // /api/media/items/ep9 would otherwise swallow the download route.
      { prefix: "/api/media/items/ep9/download", answer: () => jsonResponse(200, {
        id: "ep9", resourceUrl: "/api/media/resources/tkt-dl",
      }) },
      { prefix: "/api/media/items/ep9", answer: () => jsonResponse(200, DETAIL_ITEM) },
      { prefix: "/api/media/playback/ep9/prepare", answer: () => jsonResponse(200, {
        playSessionId: "ps-1", method: "DirectPlay", resourceUrl: "/api/media/resources/tkt-1",
      }) },
      { prefix: "/api/media/items?", answer: (url) => {
        // The pickers' inventories (playlists + BoxSet collections), keyed
        // on the upstream IncludeItemTypes vocabulary.
        if (url.includes("types=BoxSet")) return jsonResponse(200, { items: [COLLECTION_ITEM], total: 1 });
        if (url.includes("types=Playlist")) return jsonResponse(200, { items: [PLAYLIST_ITEM], total: 1 });
        return jsonResponse(200, { items: [], total: 0 });
      } },
      { prefix: "/api/media/playlists/pl9/items", answer: (_url, init) => {
        // add-to-playlist: POST {itemIds:[...]} → 204.
        if ((init.method ?? "GET") === "POST") return new Response(null, { status: 204 });
        return jsonResponse(200, { items: [DETAIL_ITEM], total: 1 });
      } },
      { prefix: "/api/media/collections/col9/items", answer: () => new Response(null, { status: 204 }) },
    ]);
  });

  async function openDetail(): Promise<void> {
    mount();
    await until(() => byTestId(`media-card-${winId}-0`) !== null, "resume card");
    byTestId(`media-card-${winId}-0`).click(); // resume row card → detail
    await until(() => byTestId(`media-detail-name-${winId}`) !== null, "detail name");
  }

  it("renders metadata and offers Resume + Start over when the server holds a position", async () => {
    await openDetail();
    expect(byTestId(`media-detail-meta-${winId}`).textContent).toBe("Episode · 30:00 · mp4");
    expect(byTestId(`media-detail-resume-${winId}`).textContent).toBe(t("media.item.resume"));
    expect(byTestId(`media-detail-startover-${winId}`).textContent).toBe(t("media.item.startOver"));
  });

  it("renders the tagged detail backdrop and keeps its layout when the image is missing", async () => {
    await openDetail();
    const hero = byTestId(`media-detail-backdrop-${winId}`);
    const image = byTestId(`media-detail-backdrop-image-${winId}`) as HTMLImageElement;
    await until(() => image.src.includes("backdrop-v4"), "backdrop ticket URL");
    const imageURL = new URL(image.src);
    expect(imageURL.pathname).toBe("/api/media/resources/backdrop-ticket");
    expect(imageURL.searchParams.get("tag")).toBe("backdrop-v4");
    expect(imageURL.searchParams.get("fillWidth")).toBeTruthy();
    expect(imageURL.searchParams.get("quality")).toBe("96");
    image.dispatchEvent(new Event("error"));
    expect(image.hidden).toBe(true);
    expect(hero.querySelector(".media-detail-backdrop-placeholder")).not.toBeNull();
  });

  it("toggles favorite and adopts the SERVER's response state", async () => {
    await openDetail();
    await until(() => byTestId(`media-detail-favorite-${winId}`) !== null, "favorite button");
    expect(byTestId(`media-detail-favorite-${winId}`).textContent).toBe(t("media.item.favorite"));
    byTestId(`media-detail-favorite-${winId}`).click();
    // The scripted response says isFavorite:true — the button must flip to
    // "Remove favorite" even though that happens to match the request.
    await until(() => byTestId(`media-detail-favorite-${winId}`).textContent === t("media.item.unfavorite"), "favorite flipped");
    const fav = calls().find((c) => c.url === "/api/media/items/ep9/favorite");
    expect(fav?.init.method).toBe("POST");
  });

  it("mounts the player on Resume and points the video at the ticket route", async () => {
    await openDetail();
    await until(() => byTestId(`media-detail-resume-${winId}`) !== null, "resume button");
    byTestId(`media-detail-resume-${winId}`).click();
    const video = await new Promise<HTMLVideoElement>((resolve) => {
      const check = (): void => {
        const node = document.querySelector(`[data-testid="media-player-video-${winId}"]`) as HTMLVideoElement | null;
        if (node !== null && node.getAttribute("src") === "/api/media/resources/tkt-1") resolve(node);
        else setTimeout(check, 5);
      };
      check();
    });
    expect(video.getAttribute("controls")).toBe("true");
    // The prepare body reported THIS player's capabilities (asserted
    // byte-level in player.test.ts); here pin the navigation fact.
    const prepare = calls().find((c) => c.url === "/api/media/playback/ep9/prepare");
    expect(prepare).toBeDefined();
  });

  it("downloads: mints the ticket plan and hands the resourceUrl VERBATIM to an <a download>", async () => {
    await openDetail();
    await until(() => byTestId(`media-detail-download-${winId}`) !== null, "download button");
    let clickedHref: string | null = null;
    let clickedDownload: string | null = null;
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(
      function (this: HTMLAnchorElement) {
        clickedHref = this.getAttribute("href");
        clickedDownload = this.getAttribute("download");
      },
    );
    byTestId(`media-detail-download-${winId}`).click();
    await until(() => clickedHref !== null, "anchor click");
    expect(clickedHref).toBe("/api/media/resources/tkt-dl"); // §5.8 ticket route, verbatim
    expect(clickedDownload).toBe("");
    const prepare = calls().find((c) => c.url === "/api/media/items/ep9/download");
    expect(prepare?.init.method).toBe("POST");
    clickSpy.mockRestore();
  });

  it("add-to-playlist: the picker lists the user's playlists and the pick commits immediately", async () => {
    await openDetail();
    await until(() => byTestId(`media-detail-add-to-playlist-${winId}`) !== null, "picker");
    const picker = byTestId(`media-detail-add-to-playlist-${winId}`) as HTMLSelectElement;
    expect(picker.options).toHaveLength(2); // placeholder + Road trip
    expect(picker.options[1]?.textContent).toBe("Road trip"); // product data, verbatim
    picker.value = "pl9";
    picker.dispatchEvent(new Event("change"));
    await until(() => {
      const c = calls().find((c) => c.url === "/api/media/playlists/pl9/items" && c.init.method === "POST");
      return c !== undefined;
    }, "add POST");
    const add = calls().find((c) => c.url === "/api/media/playlists/pl9/items" && c.init.method === "POST");
    expect(JSON.parse(String(add?.init.body))).toEqual({ itemIds: ["ep9"] });
    // §11.1: the pick committed immediately; the picker never holds it.
    expect((byTestId(`media-detail-add-to-playlist-${winId}`) as HTMLSelectElement).value).toBe("");
  });

  it("add-to-collection: the picker lists the user's BoxSets and the pick commits immediately", async () => {
    await openDetail();
    await until(() => byTestId(`media-detail-add-to-collection-${winId}`) !== null, "collection picker");
    const picker = byTestId(`media-detail-add-to-collection-${winId}`) as HTMLSelectElement;
    expect(picker.options).toHaveLength(2); // placeholder + Space trilogy
    expect(picker.options[1]?.textContent).toBe("Space trilogy"); // product data, verbatim
    picker.value = "col9";
    picker.dispatchEvent(new Event("change"));
    await until(() => {
      const c = calls().find((c) => c.url === "/api/media/collections/col9/items" && c.init.method === "POST");
      return c !== undefined;
    }, "add POST");
    const add = calls().find((c) => c.url === "/api/media/collections/col9/items" && c.init.method === "POST");
    expect(JSON.parse(String(add?.init.body))).toEqual({ itemIds: ["ep9"] });
    // §11.1: the pick committed immediately; the picker never holds it.
    expect((byTestId(`media-detail-add-to-collection-${winId}`) as HTMLSelectElement).value).toBe("");
  });

  it("double-clicking favorite sends ONE request (pending gate + disabled state, naslo-6xx.28)", async () => {
    let resolveFavorite!: (response: Response) => void;
    routeByURL([
      { prefix: "/api/media/home", answer: () => jsonResponse(200, HOME) },
      { prefix: "/api/media/libraries", answer: () => jsonResponse(200, LIBS) },
      // The favorite POST hangs until the test resolves it (a slow wire).
      { prefix: "/api/media/items/ep9/favorite", answer: () => new Promise<Response>((resolve) => { resolveFavorite = resolve; }) },
      { prefix: "/api/media/items/ep9", answer: () => jsonResponse(200, DETAIL_ITEM) },
      { prefix: "/api/media/items?", answer: () => jsonResponse(200, { items: [], total: 0 }) },
    ]);
    await openDetail();
    await until(() => byTestId(`media-detail-favorite-${winId}`) !== null, "favorite button");
    const favoriteCalls = (): number => calls().filter((c) => c.url === "/api/media/items/ep9/favorite").length;
    byTestId(`media-detail-favorite-${winId}`).click();
    await until(() => favoriteCalls() === 1, "first favorite POST");
    // While the toggle is in flight the button is disabled (the pending
    // gate is also visible to a mid-flight re-render).
    expect((byTestId(`media-detail-favorite-${winId}`) as HTMLButtonElement).disabled).toBe(true);
    byTestId(`media-detail-favorite-${winId}`).click();
    byTestId(`media-detail-favorite-${winId}`).click();
    expect(favoriteCalls()).toBe(1); // ← the double-click converged to one POST
    resolveFavorite(jsonResponse(200, { id: "ep9", isFavorite: true }));
    await until(() => byTestId(`media-detail-favorite-${winId}`).textContent === t("media.item.unfavorite"), "favorite flipped");
    // The gate releases after the server's answer (state adopted).
    expect((byTestId(`media-detail-favorite-${winId}`) as HTMLButtonElement).disabled).toBe(false);
  });

  it("renders the zero-read hints from a successful empty read (playlists and collections)", async () => {
    routeByURL([
      { prefix: "/api/media/home", answer: () => jsonResponse(200, HOME) },
      { prefix: "/api/media/libraries", answer: () => jsonResponse(200, LIBS) },
      { prefix: "/api/media/items/ep9", answer: () => jsonResponse(200, DETAIL_ITEM) },
      { prefix: "/api/media/items?", answer: () => jsonResponse(200, { items: [], total: 0 }) },
    ]);
    await openDetail();
    await until(() => byTestId(`media-detail-noplaylists-${winId}`) !== null, "playlists hint");
    expect(byTestId(`media-detail-noplaylists-${winId}`).textContent).toBe(t("media.item.noPlaylists"));
    await until(() => byTestId(`media-detail-nocollections-${winId}`) !== null, "collections hint");
    expect(byTestId(`media-detail-nocollections-${winId}`).textContent).toBe(t("media.item.noCollections"));
  });
});

describe("item detail versions (naslo-w2uw)", () => {
  // A multi-version movie: the detail wire carries the mediaSources
  // inventory (api.MediaSourceView; name is the version label).
  const VERSIONED_ITEM = {
    id: "mv9", name: "Feature", type: "Movie", mediaType: "Video",
    runtimeTicks: 120 * 60 * 10_000_000, container: "mp4", isFolder: false, played: false,
    isFavorite: false, playbackPositionTicks: 60_000_000,
    mediaSources: [
      { id: "src-1", name: "1080p", container: "mp4", runtimeTicks: 120 * 60 * 10_000_000 },
      { id: "src-2", name: "4K REMUX", container: "mkv" },
    ],
  };
  // A single-version movie renders the default face (no version choice).
  const SINGLE_ITEM = {
    id: "mv9", name: "Feature", type: "Movie", mediaType: "Video",
    isFolder: false, played: false, isFavorite: false,
    mediaSources: [{ id: "src-1", name: "1080p", container: "mp4" }],
  };
  const VERSIONED_HOME = {
    libraries: [],
    resume: [
      {
        id: "mv9", name: "Feature", type: "Movie", mediaType: "Video", isFolder: false,
        played: false, isFavorite: false, playbackPositionTicks: 60_000_000,
      },
    ],
    latest: [],
  };

  function routeVersioned(item: MediaItem): void {
    routeByURL([
      { prefix: "/api/media/home", answer: () => jsonResponse(200, VERSIONED_HOME) },
      { prefix: "/api/media/libraries", answer: () => jsonResponse(200, LIBS) },
      { prefix: "/api/media/items/mv9", answer: () => jsonResponse(200, item) },
      { prefix: "/api/media/items?", answer: () => jsonResponse(200, { items: [], total: 0 }) },
      { prefix: "/api/media/playback/mv9/prepare", answer: () => jsonResponse(200, {
        playSessionId: "ps-v", method: "DirectPlay", resourceUrl: "/api/media/resources/tkt-v",
      }) },
      { prefix: "/api/media/playback/mv9/", answer: () => new Response(null, { status: 204 }) },
    ]);
  }

  async function openVersionedDetail(): Promise<void> {
    mount();
    await until(() => byTestId(`media-card-${winId}-0`) !== null, "resume card");
    byTestId(`media-card-${winId}-0`).click();
    await until(() => byTestId(`media-detail-name-${winId}`) !== null, "detail name");
  }

  it("renders the version picker for multi-version items and prepares with the picked source", async () => {
    routeVersioned(VERSIONED_ITEM);
    await openVersionedDetail();
    // Option labels are product data (the version names), verbatim.
    await until(() => byTestId(`media-detail-version-${winId}`) !== null, "version picker");
    const picker = byTestId(`media-detail-version-${winId}`) as HTMLSelectElement;
    expect(picker.options).toHaveLength(2);
    expect(picker.options[0]?.textContent).toBe("1080p");
    expect(picker.options[1]?.textContent).toBe("4K REMUX");

    // Picking a version starts playback narrowed to that source: the
    // prepare body carries the picked mediaSourceId (upstream answers
    // without it → typed refusal, never a silent fallback to the default
    // source — integration face pin, playback_test.go).
    picker.value = "src-2";
    picker.dispatchEvent(new Event("change"));
    await until(() => byTestId(`media-player-video-${winId}`) !== null, "player mounts");
    await until(() => {
      const prep = calls().find((c) => c.url === "/api/media/playback/mv9/prepare");
      return prep !== undefined;
    }, "prepare call");
    const prepareCall = calls().find((c) => c.url === "/api/media/playback/mv9/prepare");
    if (prepareCall === undefined) throw new Error("no prepare call");
    const body = JSON.parse(String(prepareCall.init.body)) as Record<string, unknown>;
    expect(body["mediaSourceId"]).toBe("src-2");
    // The resume position rides (the server's UserData projection is the
    // resume source of truth — same semantics as the Resume button).
    expect(body["startTimeTicks"]).toBe(60_000_000);
    expect(body).not.toHaveProperty("audioStreamIndex");
    expect(body).not.toHaveProperty("subtitleStreamIndex");
  });

  it("offers no version picker without a multi-version inventory (default face)", async () => {
    routeVersioned(SINGLE_ITEM);
    await openVersionedDetail();
    await until(() => byTestId(`media-detail-play-${winId}`) !== null, "action row");
    expect(document.querySelector(`[data-testid="media-detail-version-${winId}"]`)).toBeNull();
  });
});

describe("search", () => {
  it("fires a debounced q= search and renders results", async () => {
    routeByURL([
      { prefix: "/api/media/home", answer: () => jsonResponse(200, HOME) },
      { prefix: "/api/media/libraries", answer: () => jsonResponse(200, LIBS) },
      {
        prefix: "/api/media/search?",
        answer: () => jsonResponse(200, { items: [MOVIES_PAGE.items[0]] }),
      },
    ]);
    mount();
    byTestId(`media-nav-search-${winId}`).click();
    const input = byTestId(`media-search-input-${winId}`) as HTMLInputElement;
    input.value = "feat";
    input.dispatchEvent(new Event("input"));
    await until(() => {
      const c = calls().find((c) => c.url.startsWith("/api/media/search?"));
      return c !== undefined;
    }, "search call");
    const search = calls().find((c) => c.url.startsWith("/api/media/search?"));
    expect(search?.url).toBe("/api/media/search?q=feat");
    await until(() => byTestId(`media-search-grid-${winId}`).textContent?.includes("Feature") === true, "search result");
  });

  // naslo-9o28c: a no-match search wears the .media-empty skin with its
  // own "no results" line — not a bare status paragraph.
  it("renders a no-match search as the media-empty face with its own copy", async () => {
    routeByURL([
      { prefix: "/api/media/home", answer: () => jsonResponse(200, HOME) },
      { prefix: "/api/media/libraries", answer: () => jsonResponse(200, LIBS) },
      { prefix: "/api/media/search?", answer: () => jsonResponse(200, { items: [] }) },
    ]);
    mount();
    byTestId(`media-nav-search-${winId}`).click();
    const input = byTestId(`media-search-input-${winId}`) as HTMLInputElement;
    input.value = "nothing-matches";
    input.dispatchEvent(new Event("input"));
    const status = byTestId(`media-search-status-${winId}`);
    await until(() => status.hidden === false, "no-match face visible");
    expect(status.classList.contains("media-empty")).toBe(true);
    expect(status.querySelector(".media-empty-title")?.textContent).toBe(t("media.search.empty"));
    expect(status.querySelector(".media-empty-art")).not.toBeNull();
  });

  it("renders a search refusal through the layered face (naslo-lcmj)", async () => {
    routeByURL([
      { prefix: "/api/media/home", answer: () => jsonResponse(200, HOME) },
      { prefix: "/api/media/libraries", answer: () => jsonResponse(200, LIBS) },
      {
        prefix: "/api/media/search?",
        answer: () => jsonResponse(403, { error: { code: "PERMISSION_DENIED", message: "jellyfin denied the request" } }),
      },
    ]);
    mount();
    byTestId(`media-nav-search-${winId}`).click();
    const input = byTestId(`media-search-input-${winId}`) as HTMLInputElement;
    input.value = "feat";
    input.dispatchEvent(new Event("input"));
    const expected = formatRefusal("PERMISSION_DENIED", "jellyfin denied the request");
    await until(() => byTestId(`media-search-error-${winId}`).textContent === expected, "verbatim refusal");
    expect(byTestId(`media-search-error-${winId}-message`).textContent).toBe(t("errmap.PERMISSION_DENIED.message"));
    expect(byTestId(`media-search-error-${winId}-action`).textContent).toBe(t("errmap.PERMISSION_DENIED.action"));
    expect((byTestId(`media-search-error-${winId}-details`) as HTMLDetailsElement).open).toBe(false);
  });

  it("never requests a blank term (the server would refuse 422)", async () => {
    routeByURL([
      { prefix: "/api/media/home", answer: () => jsonResponse(200, HOME) },
      { prefix: "/api/media/libraries", answer: () => jsonResponse(200, LIBS) },
    ]);
    mount();
    byTestId(`media-nav-search-${winId}`).click();
    const input = byTestId(`media-search-input-${winId}`) as HTMLInputElement;
    input.value = "   ";
    input.dispatchEvent(new Event("input"));
    await new Promise((r) => setTimeout(r, 400)); // past the debounce window
    expect(calls().find((c) => c.url.startsWith("/api/media/search?"))).toBeUndefined();
  });
});

describe("navigation", () => {
  it("walks the back stack: library → detail → back → back", async () => {
    routeByURL([
      { prefix: "/api/media/home", answer: () => jsonResponse(200, HOME) },
      { prefix: "/api/media/libraries", answer: () => jsonResponse(200, LIBS) },
      { prefix: "/api/media/items/mv1", answer: () => jsonResponse(200, MOVIES_PAGE.items[0]) },
      { prefix: "/api/media/items?", answer: () => jsonResponse(200, MOVIES_PAGE) },
    ]);
    mount();
    await until(() => byTestId(`media-library-card-${winId}-lib1`) !== null, "library card");
    byTestId(`media-library-card-${winId}-lib1`).click();
    await until(() => byTestId(`media-browse-title-${winId}`) !== null, "browse");
    expect(byTestId(`media-nav-back-${winId}`).hidden).toBe(false);
    await until(() => byTestId(`media-card-${winId}-0`) !== null, "browse card");
    byTestId(`media-card-${winId}-0`).click(); // leaf → detail
    await until(() => byTestId(`media-detail-name-${winId}`) !== null, "detail");
    byTestId(`media-nav-back-${winId}`).click();
    await until(() => byTestId(`media-browse-title-${winId}`) !== null, "browse again");
    byTestId(`media-nav-back-${winId}`).click();
    await until(() => byTestId(`media-home-${winId}`) !== null, "home again");
    // An empty stack hides the back affordance on the fixed nav roots.
    expect(byTestId(`media-nav-back-${winId}`).hidden).toBe(true);
  });

  it("cleans up on window close without throwing (player teardown reports stop)", async () => {
    routeByURL([
      { prefix: "/api/media/home", answer: () => jsonResponse(200, HOME) },
      { prefix: "/api/media/libraries", answer: () => jsonResponse(200, LIBS) },
      { prefix: "/api/media/items/mv1", answer: () => jsonResponse(200, MOVIES_PAGE.items[0]) },
      { prefix: "/api/media/items?", answer: () => jsonResponse(200, MOVIES_PAGE) },
      { prefix: "/api/media/playback/mv1/prepare", answer: () => jsonResponse(200, {
        playSessionId: "ps-1", method: "DirectPlay", resourceUrl: "/api/media/resources/tkt-1",
      }) },
    ]);
    mount();
    await until(() => byTestId(`media-library-card-${winId}-lib1`) !== null, "library card");
    byTestId(`media-library-card-${winId}-lib1`).click();
    await until(() => byTestId(`media-card-${winId}-0`) !== null, "movie card");
    byTestId(`media-card-${winId}-0`).click();
    await until(() => byTestId(`media-detail-play-${winId}`) !== null, "play button");
    byTestId(`media-detail-play-${winId}`).click();
    await until(() => byTestId(`media-player-video-${winId}`) !== null, "player");
    // Window close → the shell tears the active view down (stop report is
    // pinned in player.test.ts); here: no throw, DOM is desktop's business.
    expect(() => windowManager.getState().close(winId)).not.toThrow();
    root = null;
  });
});
