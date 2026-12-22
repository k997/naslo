/*
 * Home NextUp row tests (naslo-6xx.35). The wire pins live in
 * api/mediaShows.test.ts; these pin the HOME row's behavior on that
 * contract:
 *
 *  - the row is an INDEPENDENT read leg: a nextup refusal renders in
 *    place (verbatim) and never takes resume/latest/libraries down with
 *    it (诚实降级 — the aggregate face's required-read discipline does
 *    not extend to the binge row);
 *  - a successful read with items renders the row via the shared grid;
 *  - a successful read with zero items keeps the row hidden;
 *  - cards navigate to the item detail.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderHomeView } from "./homeView.ts";
import { formatRefusal } from "../../ui/refusal.ts";
import { en } from "../../i18n.ts";

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function byTestId(id: string): HTMLElement {
  const node = document.querySelector(`[data-testid="${id}"]`);
  if (node === null) throw new Error(`no [data-testid="${id}"]`);
  return node as HTMLElement;
}

function tryTestId(id: string): HTMLElement | null {
  return document.querySelector(`[data-testid="${id}"]`);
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

const HOME = {
  libraries: [{ id: "lib-1", name: "Movies", type: "CollectionFolder", isFolder: true, played: false, isFavorite: false }],
  resume: [],
  latest: [],
};

const EPISODE = {
  id: "ep-2",
  name: "The Next One",
  type: "Episode",
  seriesId: "ser-1",
  seriesName: "Battlestar",
  indexNumber: 2,
  isFolder: false,
  played: false,
  isFavorite: false,
};

function routeFetch(nextUpStatus: number, nextUpBody: unknown): void {
  fetchMock.mockImplementation(async (input: unknown) => {
    const url = String(input);
    if (url === "/api/media/nextup") return jsonResponse(nextUpStatus, nextUpBody);
    if (url === "/api/media/home") return jsonResponse(200, HOME);
    if (url === "/api/media/libraries") return jsonResponse(200, { libraries: [] });
    throw new Error(`unexpected fetch ${url}`);
  });
}

let content: HTMLElement;
let teardown: (() => void) | null = null;
const navigations: unknown[] = [];

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.body.innerHTML = '<div id="app"></div>';
  const app = document.getElementById("app");
  if (app === null) throw new Error("no #app");
  content = document.createElement("div");
  app.append(content);
  teardown = null;
  navigations.length = 0;
});

afterEach(() => {
  teardown?.();
  teardown = null;
  vi.unstubAllGlobals();
});

function mount(): void {
  const handle = renderHomeView({
    winId: "w1",
    content,
    navigate: (view) => {
      navigations.push(view);
    },
    back: () => {},
  adminVisible: true,
  });
  teardown = handle.teardown;
}

describe("home nextUp row", () => {
  it("renders the NextUp row with the returned episodes and navigates on click", async () => {
    routeFetch(200, { items: [EPISODE], total: 1 });
    mount();
    await until(() => tryTestId("media-card-w1-0") !== null, "nextup card");
    const head = tryTestId("media-home-nextup-head-w1");
    expect(head).not.toBeNull();
    expect(head?.textContent).toContain("Next up");
    const grid = byTestId("media-home-nextup-w1");
    expect(grid.hidden).toBe(false);
    const card = byTestId("media-card-w1-0");
    expect(card.textContent).toContain("The Next One");
    card.click();
    expect(navigations).toEqual([{ kind: "item", itemId: "ep-2" }]);
  });

  it("keeps the row hidden on a zero-item answer", async () => {
    routeFetch(200, { items: [], total: 0 });
    mount();
    await until(() => {
      const grid = tryTestId("media-home-nextup-w1");
      return grid !== null && !grid.hidden === false;
    }, "nextup grid to stay hidden");
    const grid = byTestId("media-home-nextup-w1");
    expect(grid.hidden).toBe(true);
    expect(tryTestId("media-card-w1-0")).toBeNull();
  });

  it("renders a nextup refusal in place without taking the other rows down", async () => {
    routeFetch(503, { error: { code: "DEPENDENCY_BLOCKED", message: "jellyfin is restarting" } });
    mount();
    await until(() => {
      const box = tryTestId("media-home-nextup-error-w1");
      return box !== null && box.hidden === false;
    }, "nextup error box to unhide");
    const box = byTestId("media-home-nextup-error-w1");
    // The refusal renders verbatim (formatRefusal shape), never folded
    // into a fake empty row.
    expect(box.textContent).toContain("DEPENDENCY_BLOCKED");
    expect(box.textContent).toContain(formatRefusal("DEPENDENCY_BLOCKED", "jellyfin is restarting").slice(0, 8));
    // Plain (non-state) refusals get the layered face: mapped message +
    // action lead, the verbatim line, and the technical record fold.
    expect(tryTestId("media-home-nextup-refusal-w1-message")).not.toBeNull();
    expect(tryTestId("media-home-nextup-refusal-w1-action")).not.toBeNull();
    expect(tryTestId("media-home-nextup-refusal-w1")).not.toBeNull();
    expect(tryTestId("media-home-nextup-refusal-w1-details")).not.toBeNull();
    // The required aggregate face still came through.
    expect(tryTestId("media-home-libraries-w1")).not.toBeNull();
  });

  it("shows one capability state when the required and next-up reads share an unwired API", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (["/api/media/home", "/api/media/libraries", "/api/media/nextup"].includes(url)) {
        return jsonResponse(404, {
          error: { code: "NOT_FOUND", message: "naslo: no route is mounted under this prefix" },
        });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    mount();

    await until(() => tryTestId("media-home-nextup-refusal-w1") !== null, "both reads settle");
    expect(byTestId("media-home-error-w1").hidden).toBe(false);
    expect(byTestId("media-home-nextup-error-w1").hidden).toBe(true);
    // The independent NextUp error node is prepared in the DOM but remains
    // hidden while its refusal matches the aggregate failure. Count visible
    // capability states rather than inert, hidden render slots.
    const visibleCapabilityStates = Array.from(
      document.querySelectorAll<HTMLElement>(".media-capability-unavailable"),
    ).filter((node) => node.closest("[hidden]") === null);
    expect(visibleCapabilityStates).toHaveLength(1);
    expect(tryTestId("media-home-refusal-w1-message")?.textContent)
      .toBe(en["media.capability.absent"]);
    expect(tryTestId("media-home-refusal-w1-details")?.getAttribute("open")).toBeNull();
    expect(tryTestId("media-state-recovery-home-w1")?.textContent)
      .toBe(en["media.state.action.openSettings"]);
    expect(tryTestId("media-home-refusal-w1-retry")).toBeNull();
  });
});
