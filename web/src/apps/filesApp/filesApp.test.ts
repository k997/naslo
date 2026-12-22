/*
 * Files App component tests (naslo-53j.3, C 流). Assertions bind
 * data-testid only; expected copy comes from the en catalog; resource
 * names (paths, file names) are product data and are asserted VERBATIM.
 * Covered: testid skeleton, verbatim path + parse of the window
 * resourceKey, listing render (names/sizes/dirs verbatim), empty vs
 * loading vs in-place error (catalog prefix + server answer verbatim),
 * breadcrumb navigation, cursor pagination through the virtual list,
 * SSE-driven relisting (files.changed + RESYNC), the naslo-7rxz
 * stale-while-revalidate relist (rows and sizer stay on screen until the
 * fresh head page lands, then are replaced atomically) plus its
 * empty-page auto-pagination spin guard, download as a transfer,
 * the window-close teardown of the component's own subscriptions, the
 * list/grid view toggle over the same entries data, and the unified
 * no-storage empty state (art + copy + Settings CTA).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderFilesApp, resetFileClipboardForTest } from "./filesApp.ts";
import { destroyTransferPanel } from "./transferPanel.ts";
import { transferStore } from "./transferStore.ts";
import { windowManager } from "../../wm/windowManager.ts";
import { ensureBuiltInAppsRegistered } from "../builtins.ts";
import { languageStore, translate, en } from "../../i18n.ts";
import { GRID_MAX_ITEMS, GRID_PARTIAL_NOTICE, formatMtime, gridLimitNotice, createSseRelistCoalescer } from "./filesApp.ts";
import { FILE_ROW_HEIGHT_PX } from "./virtualList.ts";
import { resetPreviewCapabilitiesForTest, resetThumbnailsForTest } from "./preview.ts";
import { loadViewMode } from "./viewPrefs.ts";
import { sessionStore } from "../../store/session.ts";
import { AUDIO_INLINE_MAX_BYTES } from "./openwith.ts";
import { SHORTCUTS_ENABLED_STORAGE_KEY, shortcutsEnabledStore } from "../../shortcuts/shortcuts.ts";
import type { FileListResult } from "../../api/files.ts";
import { on401 } from "../../api/client.ts";
import { stubTusXHR } from "../../testSupport/tusXhr.ts";

// naslo-fbsv ⑤: record the virtual list handles (real implementation
// wrapped, never replaced) so the teardown pin can observe destroy().
const virtualDestroySpies = vi.hoisted(() => [] as Array<ReturnType<typeof vi.fn>>);
vi.mock("./virtualList.ts", async (importOriginal) => {
  const actual = await importOriginal<typeof import("./virtualList.ts")>();
  return {
    ...actual,
    createVirtualList: (...args: Parameters<typeof actual.createVirtualList>) => {
      const handle = actual.createVirtualList(...args);
      const spy = vi.fn(handle.destroy.bind(handle));
      handle.destroy = spy;
      virtualDestroySpies.push(spy);
      return handle;
    },
  };
});

const fetchMock = vi.fn<(input: unknown, init?: RequestInit) => Promise<Response>>();

// --- fake EventSource (the window component subscribes via the ambient
// constructor; the panel does NOT subscribe — naslo-3gf — so the window's
// source is the only instance, instances[0]). Carries the fatal-close
// surface (a numeric readyState) since naslo-z1mu, so the sse client's
// probe observes it like the browser's EventSource.
class FakeEventSource {
  static instances: FakeEventSource[] = [];
  closed = false;
  readyState = 0;
  listeners = new Map<string, Array<(ev: MessageEvent) => void>>();
  constructor() {
    FakeEventSource.instances.push(this);
  }
  addEventListener(type: string, cb: (ev: MessageEvent) => void): void {
    const list = this.listeners.get(type) ?? [];
    list.push(cb);
    this.listeners.set(type, list);
  }
  close(): void {
    this.closed = true;
    this.readyState = 2;
  }
  emit(type: string, data: string): void {
    for (const cb of this.listeners.get(type) ?? []) cb(new MessageEvent(type, { data }));
  }
  /** The WHATWG retryable shape: readyState stays CONNECTING. */
  failRetrying(): void {
    this.readyState = 0;
    for (const cb of this.listeners.get("error") ?? []) {
      (cb as unknown as (ev: Event) => void)(new Event("error"));
    }
  }
  /** The WHATWG fatal shape: readyState=CLOSED + the error event. */
  failFatally(): void {
    this.readyState = 2;
    for (const cb of this.listeners.get("error") ?? []) {
      (cb as unknown as (ev: Event) => void)(new Event("error"));
    }
  }
}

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
function listCalls(): Array<Record<string, unknown>> {
  return calls()
    .filter((c) => c.url === "/api/v1/files/list")
    .map((c) => JSON.parse(String(c.init.body)) as Record<string, unknown>);
}

/** The window's storage root (naslo-oivm.2: rootId is a spc-* space UID;
 * the unrooted launcher key enters the FIRST enumerated storage). */
const STORAGE_ROOT_ID = "spc-main";
const ROOTS_BODY = { roots: [{ id: STORAGE_ROOT_ID, name: "Main" }], virtualRootId: "vroot:aggregate" };

/** Routes list calls by (path|cursor) — pages keyed "path|cursor". */
function routeList(pages: Record<string, FileListResult>): void {
  fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
    const url = String(input);
    if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
    if (url === "/api/v1/files/list") {
      const body = JSON.parse(String(init?.body ?? "{}")) as { path?: string; cursor?: string };
      const key = `${body.path ?? ""}|${body.cursor ?? ""}`;
      const page = pages[key];
      if (page === undefined) throw new Error(`no scripted page for ${key}`);
      return jsonResponse(200, page);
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

let winId = "";
let root: HTMLElement | null = null;

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  vi.stubGlobal("EventSource", FakeEventSource);
  fetchMock.mockReset();
  FakeEventSource.instances = [];
  transferStore.setState({ transfers: [] });
  localStorage.clear();
  resetFileClipboardForTest();
  windowManager.getState().closeAll();
  languageStore.getState().setLocale("en");
  document.body.innerHTML = '<div id="app"></div>';
  ensureBuiltInAppsRegistered();
  winId = windowManager.getState().open("files") ?? "";
  if (winId === "") throw new Error("files window not opened");
});

afterEach(() => {
  if (root !== null) {
    windowManager.getState().close(winId);
    root = null;
  }
  destroyTransferPanel();
  vi.unstubAllGlobals();
});

function openFilesWindow(resourceKey = ""): HTMLElement {
  // Close the auto-opened window and open one with the wanted key.
  windowManager.getState().close(winId);
  winId = windowManager.getState().open("files", { resourceKey, allowDuplicate: true }) ?? "";
  const record = windowManager.getState().windows.find((w) => w.id === winId);
  if (record === undefined) throw new Error("record missing");
  const container = document.getElementById("app");
  if (container === null) throw new Error("no #app");
  root = renderFilesApp(record);
  container.append(root);
  // jsdom has no layout: give the virtual list a 300px viewport so the
  // visible-window math renders real rows (ceil(300/48)+2*8 = 23 rows).
  const listEl = root.querySelector<HTMLElement>(`[data-testid="files-list-${winId}"]`);
  if (listEl !== null) {
    Object.defineProperty(listEl, "clientHeight", { configurable: true, value: 300 });
  }
  return root;
}

function byTestId(testid: string): HTMLElement {
  const node = document.querySelector<HTMLElement>(`[data-testid="${testid}"]`);
  if (node === null) throw new Error(`missing [data-testid="${testid}"]`);
  return node;
}

function configureArchive(): void {
  byTestId(`files-archive-configure-${winId}`).click();
}

describe("skeleton and path display", () => {
  it("binds the testid contract; the unrooted window enters the first enumerated storage at /", async () => {
    routeList({ "|": { entries: [], complete: true } });
    openFilesWindow();
    expect(byTestId(`app-files-${winId}`)).toBeDefined();
    expect(byTestId(`files-crumbs-${winId}`)).toBeDefined();
    // Resource names are product data, rendered verbatim on the path node
    // (sr-only: the crumbs are the single visible path surface) — the code
    // node is the 53j.2 legacy alias, still byte-pinned.
    expect(byTestId(`files-path-${winId}`).textContent).toBe("/");
    expect(byTestId(`app-files-path-${winId}`).textContent).toBe("/");
    // The unrooted key resolves through the roots endpoint first: the root
    // crumb shows the ENTERED storage's FRIENDLY name (naslo-9o28c — the
    // sidebar carries the same name; a bare uid was system vocabulary).
    // The name comes from the roots enumeration (ROOTS_BODY), the id stays
    // on the path node verbatim.
    await until(
      () => byTestId(`files-crumb-${winId}-0`).textContent === ROOTS_BODY.roots[0]?.name,
      "root crumb",
    );
    expect(byTestId(`files-reload-${winId}`)).toBeDefined();
    const uploadBtn = byTestId(`files-upload-${winId}`);
    expect(uploadBtn.textContent).toBe(translate("en", "files.upload.button"));
    // View toggle: icon buttons carrying the catalog label as aria/title.
    expect(byTestId(`files-view-list-${winId}`).getAttribute("aria-label")).toBe(translate("en", "files.view.list.aria"));
    expect(byTestId(`files-view-grid-${winId}`).getAttribute("aria-label")).toBe(translate("en", "files.view.grid.aria"));
    expect(byTestId(`files-view-list-${winId}`).querySelector("svg")).not.toBeNull();
    expect(byTestId(`files-view-grid-${winId}`).querySelector("svg")).not.toBeNull();
    const input = byTestId(`files-upload-input-${winId}`) as HTMLInputElement;
    expect(input.hidden).toBe(true);
    expect(input.multiple).toBe(true);
    // A rooted key's path portion renders verbatim (desktop.test.ts pins
    // app-files-path === the key's path portion, byte for byte).
    openFilesWindow(`${STORAGE_ROOT_ID}:vault/docs`);
    await until(() => byTestId(`app-files-path-${winId}`).textContent === "vault/docs", "path verbatim");
    expect(byTestId(`files-path-${winId}`).textContent).toBe("vault/docs");
  });
});

describe("listing", () => {
  it("renders the page verbatim: dirs enter, files download", async () => {
    routeList({
      "|": {
        entries: [
          { name: "docs", isDir: true, size: 0, modTime: "2026-10-05T00:00:00Z" },
          { name: "notes.txt", isDir: false, size: 12, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-1" },
        ],
        complete: true,
      },
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-1`) !== undefined, "entries");
    // First list call at the root: wire path omitted ("" = root).
    expect(listCalls()[0]).toEqual({ rootId: STORAGE_ROOT_ID });
    const row0 = byTestId(`files-entry-${winId}-0`);
    expect(row0.getAttribute("data-is-dir")).toBe("true");
    expect(row0.textContent).toContain("docs");
    expect(row0.querySelector('[data-testid^="files-entry-download-"]')).toBeNull();
    // Dirs reserve the empty actions slot so the modTime column stays
    // aligned with files' rows.
    expect(row0.querySelector(".files-entry-actions")).not.toBeNull();
    const row1 = byTestId(`files-entry-${winId}-1`);
    expect(row1.getAttribute("data-is-dir")).toBe("false");
    expect(row1.textContent).toContain("notes.txt"); // verbatim
    expect(row1.textContent).toContain("12 B"); // size through the binary-unit formatter
    // modTime is the wire instant through the short formatter (the
    // nanosecond ISO stamp was acceptance-failed, naslo-l0be); the raw
    // string stays the fallback for unparseable values.
    expect(row1.textContent).toContain(formatMtime("2026-10-05T01:00:00Z", "en"));
    // Row actions are icon buttons (Lucide glyph + catalog aria), not text.
    const dl = byTestId(`files-entry-download-${winId}-1`);
    expect(dl.querySelector("svg")).not.toBeNull();
    expect(dl.getAttribute("aria-label")).toBe(translate("en", "files.entry.action.download"));
  });

  it("shows the catalog empty state for an empty directory", async () => {
    routeList({ "|": { entries: [], complete: true } });
    openFilesWindow();
    await until(() => byTestId(`files-empty-${winId}`).hidden === false, "empty visible");
    expect(byTestId(`files-empty-${winId}`).textContent).toBe(translate("en", "files.list.empty"));
    expect(byTestId(`files-list-${winId}`).hidden).toBe(true);
  });

  it("shows the honest no-storage state when the roots enumeration is empty (naslo-oivm.2)", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") {
        return jsonResponse(200, { roots: [], virtualRootId: "vroot:aggregate" });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    openFilesWindow();
    await until(() => byTestId(`files-nostorage-${winId}`).hidden === false, "no-storage visible");
    expect(byTestId(`files-nostorage-${winId}`).textContent).toBe(translate("en", "files.roots.empty"));
    // Same grammar as the empty directory: artwork wrapper + copy + CTA.
    expect(byTestId(`files-nostorage-state-${winId}`).hidden).toBe(false);
    const cta = byTestId(`files-nostorage-settings-${winId}`);
    expect(cta.textContent).toBe(translate("en", "app.settings.title"));
    // No listing was attempted: there is NO default root to fall back to.
    expect(listCalls()).toHaveLength(0);
    expect(byTestId(`files-list-${winId}`).hidden).toBe(true);
    // The CTA hands the user the next step: Settings opens through the
    // window manager (dashboard jumpButton precedent).
    cta.click();
    expect(windowManager.getState().windows.some((w) => w.appId === "settings")).toBe(true);
  });

  it("loadRoots is single-flight: a trigger while in flight is a no-op and cannot overwrite the parse (naslo-byqj)", async () => {
    let rootsCalls = 0;
    let failFirst = true;
    const gate: { release: ((r: Response) => void) | null } = { release: null };
    const SECOND_ROOTS = { roots: [{ id: "spc-second", name: "Second" }], virtualRootId: "vroot:aggregate" };
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") {
        rootsCalls += 1;
        if (failFirst) {
          failFirst = false;
          return jsonResponse(500, { error: { code: "INTERNAL", message: "roots down" } });
        }
        // The retried enumeration parks until the test releases it: the
        // window is observably in-flight (loading state, box withdrawn).
        return new Promise<Response>((resolve) => {
          gate.release = resolve;
        });
      }
      if (url === "/api/v1/files/list") {
        return jsonResponse(200, { entries: [], complete: true });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    openFilesWindow();
    // The failed enumeration renders the roots refusal with its retry. The
    // retry flying at all also proves the gate REOPENED after the first
    // leg's failure (finally resets it on every terminal).
    await until(() => byTestId(`files-list-refusal-${winId}-retry`) !== undefined, "roots refusal with retry");
    const retryBtn = byTestId(`files-list-refusal-${winId}-retry`);
    retryBtn.click();
    await until(() => rootsCalls === 2, "retried enumeration in flight");
    // Double-fire on the same node (the loading render detached it, but a
    // queued second click still dispatches): the reentry gate must swallow
    // it — exactly one enumeration leg per window, so no out-of-order
    // resolve can ever overwrite the newer parse.
    retryBtn.click();
    await new Promise((r) => setTimeout(r, 20));
    expect(rootsCalls).toBe(2);
    // The in-flight leg's answer is the one that renders.
    (gate.release as ((r: Response) => void) | null)?.(jsonResponse(200, SECOND_ROOTS));
    await until(() => document.querySelector('[data-testid^="files-root-"][data-root-id="spc-second"]') !== null, "second enumeration's root rendered");
    expect(rootsCalls).toBe(2);
  });

  it("holds the skeleton while the roots enumeration is pending — no empty-state flash (naslo-87xa)", async () => {
    // The unrooted key (launcher default entry) resolves through the roots
    // endpoint FIRST. Until that answer lands the directory state is not
    // KNOWN — neither "empty" nor its upload CTA may flash; the honest
    // order is loading 先于 empty (§11). Red pins the first paint plus a
    // settle tick with the roots fetch still pending.
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") {
        return await new Promise<Response>(() => {}); // pending for this test
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    openFilesWindow();
    await new Promise((r) => setTimeout(r, 20)); // let the first paint + microtasks settle
    expect(byTestId(`files-empty-${winId}`).hidden).toBe(true);
    expect(byTestId(`files-empty-state-${winId}`).hidden).toBe(true);
    expect(byTestId(`files-loading-${winId}`).hidden).toBe(false);
    expect(byTestId(`files-loading-${winId}`).textContent).toBe(translate("en", "files.list.loading"));
  });

  it("shows the catalog loading state until the first page lands", async () => {
    const gate: { release?: (v: Response) => void } = {};
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      return await new Promise<Response>((resolve) => {
        gate.release = resolve;
      });
    });
    openFilesWindow();
    await until(() => byTestId(`files-loading-${winId}`).hidden === false, "loading visible");
    // The skeleton may show from the very first paint (naslo-87xa: it also
    // covers the roots enumeration) — release the gate only once the FIRST
    // PAGE's fetch is actually the one in flight, otherwise the held
    // response would be consumed by the capability report.
    await until(() => calls().some((c) => c.url === "/api/v1/files/list"), "first page fetch in flight");
    expect(byTestId(`files-loading-${winId}`).textContent).toBe(translate("en", "files.list.loading"));
    gate.release?.(jsonResponse(200, { entries: [], complete: true }));
    await until(() => byTestId(`files-empty-${winId}`).hidden === false, "settled");
    expect(byTestId(`files-loading-${winId}`).hidden).toBe(true);
  });

  it("renders permission guidance with technical detail folded and locks file actions", async () => {
    let denied = false;
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") {
        if (denied) return jsonResponse(403, { error: { code: "PERMISSION_DENIED", message: "files: no access" } });
        return jsonResponse(200, {
          entries: [{ name: "private-notes.txt", isDir: false, size: 12, modTime: "t" }], complete: true,
        });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "authorized file row");
    expect(byTestId(`files-entry-${winId}-0`).textContent).toContain("private-notes.txt");
    denied = true;
    (byTestId(`files-reload-${winId}`) as HTMLButtonElement).click();
    const errBox = await until2(() => document.querySelector<HTMLElement>(`[data-testid="files-error-${winId}"]`));
    await until(() => errBox.hidden === false, "error visible");
    expect(errBox.getAttribute("role")).toBe("alert");
    expect(errBox.querySelector(".naslo-refusal-message")?.textContent).toBe(
      translate("en", "errmap.PERMISSION_DENIED.message"),
    );
    expect(errBox.querySelector(".naslo-refusal-details")?.hasAttribute("open")).toBe(false);
    expect(errBox.querySelector('[data-testid$="details-code"]')?.textContent).toContain("PERMISSION_DENIED");
    expect(errBox.querySelector('[data-testid$="details-message"]')?.textContent).toContain("files: no access");
    expect(errBox.textContent).not.toContain("private-notes.txt");
    expect((byTestId(`files-upload-${winId}`) as HTMLButtonElement).disabled).toBe(true);
    expect(byTestId(`files-list-${winId}`).hidden).toBe(true);
    expect(document.querySelector(`[data-testid="files-entry-${winId}-0"]`)).toBeNull();
  });

  it("distinguishes a removed resource from denied access and drops its stale row", async () => {
    let missing = false;
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") {
        if (missing) return jsonResponse(404, { error: { code: "NOT_FOUND", message: "files: root removed" } });
        return jsonResponse(200, {
          entries: [{ name: "moved-folder.txt", isDir: false, size: 12, modTime: "t" }], complete: true,
        });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "resource before removal");
    missing = true;
    (byTestId(`files-reload-${winId}`) as HTMLButtonElement).click();
    const errBox = await until2(() => document.querySelector<HTMLElement>(`[data-testid="files-error-${winId}"]`));
    await until(() => errBox.hidden === false, "missing-resource state");
    expect(errBox.querySelector(".naslo-refusal-message")?.textContent).toBe(
      translate("en", "errmap.NOT_FOUND.message"),
    );
    expect(errBox.querySelector(".naslo-refusal-message")?.textContent).not.toBe(
      translate("en", "errmap.PERMISSION_DENIED.message"),
    );
    expect(errBox.querySelector(".naslo-refusal-details")?.hasAttribute("open")).toBe(false);
    expect(errBox.textContent).not.toContain("moved-folder.txt");
    expect(byTestId(`files-list-${winId}`).hidden).toBe(true);
    expect(document.querySelector(`[data-testid="files-entry-${winId}-0"]`)).toBeNull();
  });

  it("maps a 410 cursor-continuation refusal to a head relist (no page stitching)", async () => {
    let listCount = 0;
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") {
        listCount += 1;
        const body = JSON.parse(String(init?.body ?? "{}")) as { cursor?: string };
        if (body.cursor !== undefined && body.cursor !== "") {
          return jsonResponse(410, { error: { code: "RESCAN_REQUIRED", message: "files: cursor expired" } });
        }
        return jsonResponse(200, {
          entries: [{ name: "a.txt", isDir: false, size: 1, modTime: "t" }],
          nextCursor: "c1",
          complete: false,
        });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    openFilesWindow();
    await until(() => listCount >= 2, "relist after 410");
    // The relist went back to the head: no cursor in the last call.
    const last = listCalls()[listCalls().length - 1];
    expect(last !== undefined && last["cursor"] === undefined).toBe(true);
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "entries after relist");
  });
});

describe("archive creation", () => {
  it("keeps archive options out of the selection bar until the configuration sheet opens", async () => {
    routeList({ "|": { entries: [
      { name: "notes.txt", isDir: false, size: 12, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-notes" },
    ], complete: true } });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "archive candidate");
    const selected = byTestId(`files-archive-select-${winId}-0`) as HTMLInputElement;
    selected.checked = true;
    selected.dispatchEvent(new Event("change", { bubbles: true }));
    const toolbar = byTestId(`files-archive-toolbar-${winId}`);
    const dialog = byTestId(`files-archive-dialog-${winId}`) as HTMLDialogElement;
    expect(toolbar.textContent).toContain(translate("en", "files.selection.count").replace("{count}", "1"));
    expect(toolbar.querySelector("select")).toBeNull();
    expect(dialog.open).toBe(false);

    configureArchive();
    expect(dialog.open).toBe(true);
    expect(dialog.querySelector("select")).not.toBeNull();
    byTestId(`files-archive-dismiss-${winId}`).click();
    expect(dialog.open).toBe(false);
    expect(selected.checked).toBe(true);
  });

  it("replays an uncertain submission with the same frozen body and idempotency key", async () => {
    const submissions: Array<{ body: string; key: string }> = [];
    let acceptedOperation: { uid: string; operationId: string; state: string; progressDone: number; progressTotal: number } | null = null;
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") return jsonResponse(200, {
        entries: [{ name: "notes.txt", isDir: false, size: 12, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-notes" }], complete: true,
      });
      if (url === "/api/v1/files/archive-create") {
        const headers = init?.headers as Record<string, string>;
        submissions.push({ body: String(init?.body), key: headers["Idempotency-Key"] ?? "" });
        if (submissions.length === 1) {
          acceptedOperation = { uid: "arc-replay-1", operationId: "op-replay-1", state: "queued", progressDone: 0, progressTotal: 0 };
          throw new TypeError("response lost after server accepted submission");
        }
        return jsonResponse(202, acceptedOperation);
      }
      if (url === "/api/v1/files/archives/arc-replay-1") return new Response(null, {
        status: 202, headers: { "X-Archive-State": "running", "X-Archive-Output-Mode": "download" },
      });
      throw new Error(`unexpected fetch ${url}`);
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "archive candidate");
    const selected = byTestId(`files-archive-select-${winId}-0`) as HTMLInputElement;
    selected.checked = true;
    selected.dispatchEvent(new Event("change", { bubbles: true }));
    configureArchive();
    const create = byTestId(`files-archive-create-${winId}`) as HTMLButtonElement;
    expect(create.disabled).toBe(false);
    create.click();
    await until(() => byTestId(`files-archive-status-${winId}`).textContent?.includes(translate("en", "files.archive.status.uncertain")) === true, "uncertain submission state");
    expect(create.textContent).toBe(translate("en", "files.archive.retry-submission"));
    expect((byTestId(`files-archive-format-${winId}`) as HTMLSelectElement).disabled).toBe(true);
    const dialog = byTestId(`files-archive-dialog-${winId}`) as HTMLDialogElement;
    byTestId(`files-archive-dismiss-${winId}`).click();
    expect(dialog.open).toBe(false);
    expect(byTestId(`files-archive-status-${winId}`).hidden).toBe(false);
    expect(byTestId(`files-archive-status-${winId}`).textContent)
      .toContain(translate("en", "files.archive.status.uncertain"));
    configureArchive();
    expect(dialog.open).toBe(true);
    byTestId(`files-archive-create-${winId}`).click();
    await until(() => submissions.length === 2, "idempotent replay request");
    await until(() => calls().some((call) => call.url === "/api/v1/files/archives/arc-replay-1"), "archive observation after replay");
    expect(submissions).toHaveLength(2);
    expect(submissions[0]?.key).not.toBe("");
    expect(submissions[1]).toEqual(submissions[0]);
  });

  it("selects tokenized entries, polls the operation, and delivers the archive bytes through the client boundary (naslo-twfx)", async () => {
    const created: Array<Record<string, unknown>> = [];
    const heads: Array<RequestInit> = [];
    let headCount = 0;
    const zipBytes = new Uint8Array([0x50, 0x4b, 0x05, 0x06, 0x00, 0x01]);
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") {
        return jsonResponse(200, { entries: [
          { name: "notes.txt", isDir: false, size: 12, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-notes" },
          { name: "legacy.txt", isDir: false, size: 4, modTime: "2026-10-05T01:00:00Z" },
        ], complete: true });
      }
      if (url === "/api/v1/files/archive-create") {
        created.push(JSON.parse(String(init?.body)) as Record<string, unknown>);
        return jsonResponse(202, { uid: "arc-download-1", operationId: "op-download-1", state: "queued", progressDone: 0, progressTotal: 0 });
      }
      if (url === "/api/v1/files/archives/arc-download-1" && (init?.method ?? "GET") === "HEAD") {
        heads.push(init ?? {});
        headCount += 1;
        const done = headCount > 1;
        return new Response(null, { status: done ? 200 : 202, headers: {
          "X-Archive-State": done ? "succeeded" : "running",
          "X-Archive-Output-Mode": "download",
        } });
      }
      if (url === "/api/v1/files/archives/arc-download-1") {
        // The byte leg's GET (naslo-twfx): rides fetch through requestRaw,
        // Content-Length is the server's declared size for the commit gate.
        return new Response(zipBytes, { status: 200, headers: {
          "Content-Type": "application/zip",
          "Content-Length": String(zipBytes.byteLength),
        } });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    // jsdom engine shape: no save picker (blob fallback), no object URLs,
    // anchor click stubbed (the transferRunner test seams, local copies).
    vi.stubGlobal("showSaveFilePicker", undefined);
    const urlStatics = URL as unknown as Record<string, unknown>;
    const createdBlobs: Blob[] = [];
    urlStatics["createObjectURL"] = (blob: Blob) => {
      createdBlobs.push(blob);
      return `blob:mock-${String(createdBlobs.length)}`;
    };
    urlStatics["revokeObjectURL"] = () => undefined;
    const clicked: Array<{ href: string; download: string }> = [];
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
      clicked.push({ href: this.getAttribute("href") ?? "", download: this.download });
    });
    try {
      openFilesWindow();
      await until(() => byTestId(`files-entry-${winId}-1`) !== undefined, "archive candidates");
      const unavailable = byTestId(`files-archive-select-${winId}-1`) as HTMLInputElement;
      expect(unavailable.disabled).toBe(true);
      const selected = byTestId(`files-archive-select-${winId}-0`) as HTMLInputElement;
      selected.checked = true;
      selected.dispatchEvent(new Event("change", { bubbles: true }));
      configureArchive();
      const create = byTestId(`files-archive-create-${winId}`) as HTMLButtonElement;
      expect(create.disabled).toBe(false);
      create.click();
      await until(() => byTestId(`files-archive-status-${winId}`).textContent?.includes(translate("en", "files.archive.status.download-started")) === true, "download-started terminal copy");
      expect(created).toHaveLength(1);
      expect(created[0]).toMatchObject({
        rootId: STORAGE_ROOT_ID,
        items: [{ path: "notes.txt", objectToken: "tok-notes" }],
        format: "zip",
        output: { mode: "download" },
      });
      expect(heads.length).toBeGreaterThanOrEqual(2);
      expect(heads.every((init) => init.method === "HEAD")).toBe(true);
      // The byte leg is a real GET through the client boundary…
      const gets = calls().filter((c) => c.url === "/api/v1/files/archives/arc-download-1" && (c.init.method ?? "GET") === "GET");
      expect(gets).toHaveLength(1);
      // …and its exact byte count reached the save flow under the archive
      // name (jsdom's Blob has no arrayBuffer(); the per-chunk byte-exact
      // write pins live in transferRunner.test.ts).
      expect(clicked).toHaveLength(1);
      expect(clicked[0]?.download).toBe("archive-arc-download-1.zip");
      expect(createdBlobs).toHaveLength(1);
      expect(createdBlobs[0]?.size).toBe(zipBytes.byteLength);
    } finally {
      clickSpy.mockRestore();
      delete urlStatics["createObjectURL"];
      delete urlStatics["revokeObjectURL"];
      vi.unstubAllGlobals();
    }
  });

  it("keeps archive progress out of the live region and announces only terminal copy there (naslo-ndr9.c)", async () => {
    let headCount = 0;
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") return jsonResponse(200, {
        entries: [{ name: "notes.txt", isDir: false, size: 12, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-notes" }], complete: true,
      });
      if (url === "/api/v1/files/archive-create") return jsonResponse(202, {
        uid: "arc-live-1", operationId: "op-live-1", state: "queued", progressDone: 0, progressTotal: 0,
      });
      if (url === "/api/v1/files/archives/arc-live-1" && init?.method === "HEAD") {
        headCount += 1;
        const done = headCount > 1;
        return new Response(null, { status: done ? 200 : 202, headers: {
          "X-Archive-State": done ? "succeeded" : "running",
          "X-Archive-Output-Mode": "download",
          "X-Operation-Progress-Done": done ? "3" : "1",
          "X-Operation-Progress-Total": "3",
        } });
      }
      if (url === "/api/v1/files/archives/arc-live-1") {
        const bytes = new Uint8Array([1, 2, 3]);
        return new Response(bytes, { status: 200, headers: {
          "Content-Type": "application/zip",
          "Content-Length": "3",
        } });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    vi.stubGlobal("showSaveFilePicker", undefined);
    const urlStatics = URL as unknown as Record<string, unknown>;
    urlStatics["createObjectURL"] = () => "blob:mock-live";
    urlStatics["revokeObjectURL"] = () => undefined;
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
    try {
      openFilesWindow();
      await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "archive candidate");
      const selected = byTestId(`files-archive-select-${winId}-0`) as HTMLInputElement;
      selected.checked = true;
      selected.dispatchEvent(new Event("change", { bubbles: true }));
      configureArchive();
      byTestId(`files-archive-create-${winId}`).click();
      // Mid-poll: the in-flight progress copy is VISIBLE in the status
      // surface (sighted users watch it tick every 750ms)…
      const progressCopy = translate("en", "files.archive.status.progress")
        .replace("{state}", "running")
        .replace("{done}", "1")
        .replace("{total}", "3");
      await until(() => byTestId(`files-archive-status-${winId}`).textContent === progressCopy, "running progress copy");
      const status = byTestId(`files-archive-status-${winId}`);
      // …but it must live OUTSIDE every live region: the 750ms monitor
      // poll rewrites this copy on every tick, and inside a polite live
      // region screen readers announce the whole status nonstop for the
      // entire operation (naslo-ndr9.c).
      const progressNode = Array.from(status.querySelectorAll<HTMLElement>("p"))
        .find((p) => p.textContent === progressCopy);
      expect(progressNode, "progress copy is painted as a node in the status surface").toBeDefined();
      expect(
        progressNode?.closest('[aria-live], [role="status"], [role="alert"]'),
        "progress copy has no live-region ancestor",
      ).toBeNull();
      // The persistent polite surface (role=status, aria-live=polite) stays
      // mounted in the same container and stays SILENT while progress ticks
      // — announcements are reserved for terminal states and errors.
      const liveSurface = (testid: string): HTMLElement => {
        const container = byTestId(testid);
        const live = container.matches(`[aria-live], [role="status"]`)
          ? container
          : container.querySelector<HTMLElement>(`[aria-live], [role="status"]`);
        if (live === null) throw new Error(`no polite live surface inside ${testid}`);
        return live;
      };
      const live = liveSurface(`files-archive-status-${winId}`);
      expect(live.getAttribute("aria-live")).toBe("polite");
      expect(live.getAttribute("role")).toBe("status");
      expect(live.textContent).toBe("");
      // Terminal: the download-started announcement lands in that polite
      // surface (asserted by containment so the surface may nest) — only
      // after the byte leg actually delivered (naslo-twfx).
      await until(() => liveSurface(`files-archive-status-${winId}`).textContent?.includes(translate("en", "files.archive.status.download-started")) === true, "terminal download-started copy in the live region");
      const terminal = liveSurface(`files-archive-status-${winId}`);
      expect(terminal.getAttribute("aria-live")).toBe("polite");
      expect(terminal.textContent).toContain(translate("en", "files.archive.status.download-started"));
    } finally {
      clickSpy.mockRestore();
      delete urlStatics["createObjectURL"];
      delete urlStatics["revokeObjectURL"];
    }
  });

  it("renders a refused archive byte leg in place with a retry verb, never as download-started (naslo-twfx)", async () => {
    let headCount = 0;
    let getRefuses = true;
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") return jsonResponse(200, {
        entries: [{ name: "notes.txt", isDir: false, size: 12, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-notes" }], complete: true,
      });
      if (url === "/api/v1/files/archive-create") return jsonResponse(202, {
        uid: "arc-refused-1", operationId: "op-refused-1", state: "queued", progressDone: 0, progressTotal: 0,
      });
      if (url === "/api/v1/files/archives/arc-refused-1" && init?.method === "HEAD") {
        headCount += 1;
        return new Response(null, { status: 200, headers: {
          "X-Archive-State": "succeeded",
          "X-Archive-Output-Mode": "download",
        } });
      }
      if (url === "/api/v1/files/archives/arc-refused-1") {
        // HEAD answered succeeded, then the GET refuses typed (snapshot
        // GC'd / session revoked mid-flight): the wire evidence the bare
        // <a download> leg used to hand to the browser as a fake .zip.
        if (getRefuses) {
          return jsonResponse(409, { error: {
            code: "DEPENDENCY_BLOCKED",
            message: "files: archive operation ended in cancelled",
          } });
        }
        const bytes = new Uint8Array([9, 9]);
        return new Response(bytes, { status: 200, headers: {
          "Content-Type": "application/zip",
          "Content-Length": "2",
        } });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    vi.stubGlobal("showSaveFilePicker", undefined);
    const urlStatics = URL as unknown as Record<string, unknown>;
    urlStatics["createObjectURL"] = () => "blob:mock-refused";
    urlStatics["revokeObjectURL"] = () => undefined;
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
    try {
      openFilesWindow();
      await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "archive candidate");
      const selected = byTestId(`files-archive-select-${winId}-0`) as HTMLInputElement;
      selected.checked = true;
      selected.dispatchEvent(new Event("change", { bubbles: true }));
      configureArchive();
      byTestId(`files-archive-create-${winId}`).click();
      // The refusal renders IN PLACE, verbatim — never download-started.
      await until(() => byTestId(`files-archive-error-${winId}`).textContent?.includes("DEPENDENCY_BLOCKED — files: archive operation ended in cancelled") === true, "verbatim typed refusal");
      const live = byTestId(`files-archive-live-${winId}`);
      expect(live.textContent ?? "").not.toContain(translate("en", "files.archive.status.download-started"));
      // Nothing was saved (no blob reached the browser save flow).
      expect(clickSpy).not.toHaveBeenCalled();
      // The box carries its own retry; the second attempt (GET now
      // answers bytes) delivers and lands the terminal copy.
      getRefuses = false;
      byTestId(`files-archive-error-${winId}-retry`).click();
      await until(() => live.textContent?.includes(translate("en", "files.archive.status.download-started")) === true, "retry delivers the archive");
      expect(clickSpy).toHaveBeenCalledOnce();
    } finally {
      clickSpy.mockRestore();
      delete urlStatics["createObjectURL"];
      delete urlStatics["revokeObjectURL"];
      vi.unstubAllGlobals();
    }
  });

  it("a 401 on the archive byte leg raises the session-death event and renders UNAUTHORIZED in place (naslo-twfx)", async () => {
    const events: number[] = [];
    const off = on401((status) => events.push(status));
    let headCount = 0;
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") return jsonResponse(200, {
        entries: [{ name: "notes.txt", isDir: false, size: 12, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-notes" }], complete: true,
      });
      if (url === "/api/v1/files/archive-create") return jsonResponse(202, {
        uid: "arc-401-1", operationId: "op-401-1", state: "queued", progressDone: 0, progressTotal: 0,
      });
      if (url === "/api/v1/files/archives/arc-401-1" && init?.method === "HEAD") {
        headCount += 1;
        return new Response(null, { status: 200, headers: {
          "X-Archive-State": "succeeded",
          "X-Archive-Output-Mode": "download",
        } });
      }
      if (url === "/api/v1/files/archives/arc-401-1") {
        return jsonResponse(401, { error: { code: "UNAUTHORIZED", message: "files: session required" } });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    vi.stubGlobal("showSaveFilePicker", undefined);
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
    try {
      openFilesWindow();
      await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "archive candidate");
      const selected = byTestId(`files-archive-select-${winId}-0`) as HTMLInputElement;
      selected.checked = true;
      selected.dispatchEvent(new Event("change", { bubbles: true }));
      configureArchive();
      byTestId(`files-archive-create-${winId}`).click();
      await until(() => byTestId(`files-archive-error-${winId}`).textContent?.includes("UNAUTHORIZED — files: session required") === true, "in-place UNAUTHORIZED refusal");
      // The 401 rode requestRaw: the session-death event fired (the
      // router tears the shell down to login — same channel as every
      // other call, naslo-4gmm parity for the archive channel).
      expect(events).toEqual([401]);
      const live = byTestId(`files-archive-live-${winId}`);
      expect(live.textContent ?? "").not.toContain(translate("en", "files.archive.status.download-started"));
      expect(clickSpy).not.toHaveBeenCalled();
    } finally {
      clickSpy.mockRestore();
      off();
      vi.unstubAllGlobals();
    }
  });

  it("supports saving to the current storage and reports the server path", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") return jsonResponse(200, {
        entries: [{ name: "notes.txt", isDir: false, size: 12, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-notes" }], complete: true,
      });
      if (url === "/api/v1/files/archive-create") return jsonResponse(202, {
        uid: "arc-save-1", operationId: "op-save-1", state: "queued", progressDone: 0, progressTotal: 0,
      });
      if (url === "/api/v1/files/archives/arc-save-1" && init?.method === "HEAD") return new Response(null, {
        status: 200, headers: { "X-Archive-State": "succeeded", "X-Archive-Output-Mode": "save", "X-Archive-Saved-Path": "backup/snapshot.zip" },
      });
      throw new Error(`unexpected fetch ${url}`);
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "archive candidate");
    const selected = byTestId(`files-archive-select-${winId}-0`) as HTMLInputElement;
    selected.checked = true;
    selected.dispatchEvent(new Event("change", { bubbles: true }));
    configureArchive();
    const mode = byTestId(`files-archive-mode-${winId}`) as HTMLSelectElement;
    mode.value = "save";
    mode.dispatchEvent(new Event("change", { bubbles: true }));
    const path = byTestId(`files-archive-save-path-${winId}`) as HTMLInputElement;
    path.value = "backup/snapshot.zip";
    const create = byTestId(`files-archive-create-${winId}`) as HTMLButtonElement;
    create.click();
    await until(() => byTestId(`files-archive-status-${winId}`).textContent?.includes("backup/snapshot.zip") === true, "saved archive status");
    const submit = calls().find((c) => c.url === "/api/v1/files/archive-create");
    expect(submit?.init.body).toContain('"output":{"mode":"save","rootId":"spc-main","path":"backup/snapshot.zip"}');
    expect(byTestId(`files-archive-status-${winId}`).textContent).toContain("backup/snapshot.zip");
  });

  it("cancels the accepted operation and displays the observed terminal state", async () => {
    let cancelled = false;
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") return jsonResponse(200, {
        entries: [{ name: "notes.txt", isDir: false, size: 12, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-notes" }], complete: true,
      });
      if (url === "/api/v1/files/archive-create") return jsonResponse(202, {
        uid: "arc-cancel-1", operationId: "op-cancel-1", state: "queued", progressDone: 0, progressTotal: 0,
      });
      if (url === "/api/v1/files/archives/arc-cancel-1") return new Response(null, {
        status: 202, headers: { "X-Archive-State": cancelled ? "cancelled" : "running", "X-Archive-Output-Mode": "download" },
      });
      if (url === "/api/v1/operations/op-cancel-1/cancel") {
        expect(init?.method).toBe("POST");
        cancelled = true;
        // The cancel route returns the observed OperationView directly, not
        // a nested { cancel: ... } envelope.
        return jsonResponse(200, { uid: "op-cancel-1", state: "cancelled" });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "archive candidate");
    const selected = byTestId(`files-archive-select-${winId}-0`) as HTMLInputElement;
    selected.checked = true;
    selected.dispatchEvent(new Event("change", { bubbles: true }));
    configureArchive();
    byTestId(`files-archive-create-${winId}`).click();
    await until(() => byTestId(`files-archive-cancel-${winId}`).hidden === false, "cancel action");
    byTestId(`files-archive-cancel-${winId}`).click();
    await until(() => cancelled, "cancel endpoint response");
    await until(() => byTestId(`files-archive-status-${winId}`).textContent === translate("en", "files.archive.state.cancelled"), "cancelled state");
    expect(calls().some((c) => c.url === "/api/v1/operations/op-cancel-1/cancel" && c.init.method === "POST")).toBe(true);
  });

  it("rides out transient HEAD observation failures instead of abandoning the poll (naslo-rrlf)", async () => {
    let headCount = 0;
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") return jsonResponse(200, {
        entries: [{ name: "notes.txt", isDir: false, size: 12, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-notes" }], complete: true,
      });
      if (url === "/api/v1/files/archive-create") return jsonResponse(202, {
        uid: "arc-blip-1", operationId: "op-blip-1", state: "queued", progressDone: 0, progressTotal: 0,
      });
      if (url === "/api/v1/files/archives/arc-blip-1" && init?.method !== "GET") {
        headCount += 1;
        // Two network-layer blips, then the terminal answer.
        if (headCount <= 2) throw new TypeError("network blip");
        return new Response(null, { status: 200, headers: { "X-Archive-State": "succeeded", "X-Archive-Output-Mode": "download" } });
      }
      if (url === "/api/v1/files/archives/arc-blip-1") {
        const bytes = new Uint8Array([1, 2]);
        return new Response(bytes, { status: 200, headers: {
          "Content-Type": "application/zip",
          "Content-Length": String(bytes.byteLength),
        } });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    vi.stubGlobal("showSaveFilePicker", undefined);
    const urlStatics = URL as unknown as Record<string, unknown>;
    urlStatics["createObjectURL"] = () => "blob:mock-blip";
    urlStatics["revokeObjectURL"] = () => undefined;
    const clicked: Array<{ href: string; download: string }> = [];
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
      clicked.push({ href: this.getAttribute("href") ?? "", download: this.download });
    });
    try {
      openFilesWindow();
      await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "archive candidate");
      const selected = byTestId(`files-archive-select-${winId}-0`) as HTMLInputElement;
      selected.checked = true;
      selected.dispatchEvent(new Event("change", { bubbles: true }));
      configureArchive();
      byTestId(`files-archive-create-${winId}`).click();
      // The blip surfaces as a bounded retry, not a refusal: the poll keeps
      // running and the window stays busy (the cancel entry survives).
      await until(() => byTestId(`files-archive-status-${winId}`).textContent === translate("en", "files.archive.status.observe-retry")
        .replace("{n}", "1")
        .replace("{max}", "3"), "first retry status");
      expect((byTestId(`files-archive-create-${winId}`) as HTMLButtonElement).disabled).toBe(true);
      expect(byTestId(`files-archive-cancel-${winId}`).hidden).toBe(false);
      // The poll was never terminated: the third observation lands the
      // terminal state and the byte leg delivers as before (naslo-twfx).
      await until(() => clicked.length === 1, "archive delivery after blips");
      expect(headCount).toBeGreaterThanOrEqual(3);
      expect(byTestId(`files-archive-status-${winId}`).textContent).toBe(translate("en", "files.archive.status.download-started"));
    } finally {
      clickSpy.mockRestore();
      delete urlStatics["createObjectURL"];
      delete urlStatics["revokeObjectURL"];
      vi.unstubAllGlobals();
    }
  });

  it("treats an empty X-Archive-State header as transient observation loss, not a verdict (naslo-rrlf)", async () => {
    let headCount = 0;
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") return jsonResponse(200, {
        entries: [{ name: "notes.txt", isDir: false, size: 12, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-notes" }], complete: true,
      });
      if (url === "/api/v1/files/archive-create") return jsonResponse(202, {
        uid: "arc-empty-1", operationId: "op-empty-1", state: "queued", progressDone: 0, progressTotal: 0,
      });
      if (url === "/api/v1/files/archives/arc-empty-1" && init?.method !== "GET") {
        headCount += 1;
        // First answer lost its state header (e.g. a proxy stripping it);
        // the observation retries instead of declaring the poll dead.
        if (headCount === 1) return new Response(null, { status: 202, headers: { "X-Archive-Output-Mode": "download" } });
        return new Response(null, { status: 200, headers: { "X-Archive-State": "succeeded", "X-Archive-Output-Mode": "download" } });
      }
      if (url === "/api/v1/files/archives/arc-empty-1") {
        const bytes = new Uint8Array([5]);
        return new Response(bytes, { status: 200, headers: {
          "Content-Type": "application/zip",
          "Content-Length": "1",
        } });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    vi.stubGlobal("showSaveFilePicker", undefined);
    const urlStatics = URL as unknown as Record<string, unknown>;
    urlStatics["createObjectURL"] = () => "blob:mock-empty";
    urlStatics["revokeObjectURL"] = () => undefined;
    const clicked: Array<{ href: string; download: string }> = [];
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
      clicked.push({ href: this.getAttribute("href") ?? "", download: this.download });
    });
    try {
      openFilesWindow();
      await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "archive candidate");
      const selected = byTestId(`files-archive-select-${winId}-0`) as HTMLInputElement;
      selected.checked = true;
      selected.dispatchEvent(new Event("change", { bubbles: true }));
      configureArchive();
      byTestId(`files-archive-create-${winId}`).click();
      await until(() => clicked.length === 1, "archive delivery after header loss");
      expect(headCount).toBeGreaterThanOrEqual(2);
      expect(byTestId(`files-archive-status-${winId}`).textContent).toBe(translate("en", "files.archive.status.download-started"));
      // The old code declared the observation unavailable on the first
      // header-less answer; that verdict must not have been the final one.
      expect(byTestId(`files-archive-status-${winId}`).textContent).not.toBe(translate("en", "files.archive.status.unavailable"));
    } finally {
      clickSpy.mockRestore();
      delete urlStatics["createObjectURL"];
      delete urlStatics["revokeObjectURL"];
      vi.unstubAllGlobals();
    }
  });

  it("gives up typed with a Dashboard pointer after the bounded retry budget is spent (naslo-rrlf)", async () => {
    let headCount = 0;
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") return jsonResponse(200, {
        entries: [{ name: "notes.txt", isDir: false, size: 12, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-notes" }], complete: true,
      });
      if (url === "/api/v1/files/archive-create") return jsonResponse(202, {
        uid: "arc-lost-1", operationId: "op-lost-1", state: "queued", progressDone: 0, progressTotal: 0,
      });
      if (url === "/api/v1/files/archives/arc-lost-1") {
        headCount += 1;
        throw new TypeError("network down");
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "archive candidate");
    const selected = byTestId(`files-archive-select-${winId}-0`) as HTMLInputElement;
    selected.checked = true;
    selected.dispatchEvent(new Event("change", { bubbles: true }));
    configureArchive();
    byTestId(`files-archive-create-${winId}`).click();
    // The give-up copy shares the status container with the typed refusal
    // box, so the assertion is containment, not byte equality.
    await until(() => byTestId(`files-archive-status-${winId}`).textContent?.includes(translate("en", "files.archive.status.observe-lost")) === true, "typed give-up copy");
    // The budget was spent, not exceeded: 1 initial observation + 3 retries.
    expect(headCount).toBe(4);
    // Typed give-up: the transport failure renders in the refusal box and
    // the window leaves the busy state (no dead cancel entry left behind).
    expect(byTestId(`files-archive-error-${winId}`).textContent).toContain("INTERNAL");
    // The archive refusal box is an alert (assertive announcement of the
    // typed evidence — naslo-ndr9.c announcement vocabulary). The reviewed
    // refusal shell (ui/refusal.ts) puts the single alert on the wrapper:
    // the verbatim raw line keeps the original testid but no role of its
    // own — nested live regions would double-announce.
    const refusalAlert = byTestId(`files-archive-error-${winId}`).closest("[role=alert]");
    expect(refusalAlert?.classList.contains("naslo-refusal")).toBe(true);
    expect(byTestId(`files-archive-error-${winId}`).hasAttribute("role")).toBe(false);
    expect((byTestId(`files-archive-create-${winId}`) as HTMLButtonElement).disabled).toBe(false);
    expect(byTestId(`files-archive-cancel-${winId}`).hidden).toBe(true);
  });

  it("terminates immediately on a deterministic observation refusal — no retry budget spent (naslo-rrlf)", async () => {
    let headCount = 0;
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") return jsonResponse(200, {
        entries: [{ name: "notes.txt", isDir: false, size: 12, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-notes" }], complete: true,
      });
      if (url === "/api/v1/files/archive-create") return jsonResponse(202, {
        uid: "arc-gone-1", operationId: "op-gone-1", state: "queued", progressDone: 0, progressTotal: 0,
      });
      if (url === "/api/v1/files/archives/arc-gone-1") {
        headCount += 1;
        // 404 NOT_FOUND: the archive uid is not observable and waiting
        // cannot make it observable — deterministic, outside the retry
        // budget.
        return jsonResponse(404, { error: { code: "NOT_FOUND", message: "files: archive not found" } });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "archive candidate");
    const selected = byTestId(`files-archive-select-${winId}-0`) as HTMLInputElement;
    selected.checked = true;
    selected.dispatchEvent(new Event("change", { bubbles: true }));
    configureArchive();
    byTestId(`files-archive-create-${winId}`).click();
    await until(() => byTestId(`files-archive-error-${winId}`) !== null, "typed refusal box");
    // Verbatim server answer, exactly one observation, no retries.
    expect(byTestId(`files-archive-error-${winId}`).textContent).toContain("NOT_FOUND");
    await new Promise((r) => setTimeout(r, 1200));
    expect(headCount).toBe(1);
    expect((byTestId(`files-archive-create-${winId}`) as HTMLButtonElement).disabled).toBe(false);
  });

  it("aborts the in-flight archive submission when the window closes (naslo-rrlf)", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") return jsonResponse(200, {
        entries: [{ name: "notes.txt", isDir: false, size: 12, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-notes" }], complete: true,
      });
      if (url === "/api/v1/files/archive-create") {
        // The submission never settles on its own; like a real fetch it
        // rejects when its AbortSignal fires.
        return await new Promise<Response>((_resolve, reject) => {
          const signal = init?.signal;
          if (signal !== undefined && signal !== null) {
            const s = signal as AbortSignal;
            if (s.aborted) {
              reject(new DOMException("Aborted", "AbortError"));
              return;
            }
            s.addEventListener("abort", () => reject(new DOMException("Aborted", "AbortError")), { once: true });
          }
        });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "archive candidate");
    const selected = byTestId(`files-archive-select-${winId}-0`) as HTMLInputElement;
    selected.checked = true;
    selected.dispatchEvent(new Event("change", { bubbles: true }));
    configureArchive();
    byTestId(`files-archive-create-${winId}`).click();
    await until(() => calls().some((c) => c.url === "/api/v1/files/archive-create"), "submission in flight");
    const submitCall = calls().find((c) => c.url === "/api/v1/files/archive-create");
    const signal = submitCall?.init.signal as AbortSignal | undefined;
    expect(signal).toBeDefined();
    expect(signal?.aborted).toBe(false);
    windowManager.getState().close(winId);
    await until(() => signal?.aborted === true, "submission aborted on teardown");
  });
});

describe("navigation and pagination", () => {
  it("dir rows navigate deeper; crumbs navigate back; wire paths stay root-relative", async () => {
    routeList({
      "|": { entries: [{ name: "docs", isDir: true, size: 0, modTime: "t" }], complete: true },
      "docs|": { entries: [{ name: "notes.txt", isDir: false, size: 3, modTime: "t" }], complete: true },
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "root page");
    byTestId(`files-entry-${winId}-0`).click();
    await until(() => byTestId(`files-path-${winId}`).textContent === "/docs", "navigated");
    expect(byTestId(`app-files-path-${winId}`).textContent).toBe("/docs");
    expect(byTestId(`files-crumb-${winId}-1`).textContent).toBe("docs");
    await until(() => listCalls().some((b) => b["path"] === "docs"), "docs fetch");
    await until(() => byTestId(`files-entry-${winId}-0`) !== null, "docs rows");
    expect(byTestId(`files-entry-${winId}-0`).textContent).toContain("notes.txt");

    byTestId(`files-crumb-${winId}-0`).click();
    await until(() => byTestId(`files-path-${winId}`).textContent === "/", "back to root");
    await until(() => listCalls().some((b) => b["path"] === undefined || b["path"] === ""), "root refetch");
  });

  it("loads the next cursor page when the virtual window reaches the tail", async () => {
    const mk = (n: number, prefix: string): FileListResult["entries"] =>
      Array.from({ length: n }, (_, i) => ({
        name: `${prefix}-${String(i)}.txt`,
        isDir: false,
        size: i,
        modTime: "t",
      }));
    routeList({
      "|": { entries: mk(100, "first"), nextCursor: "c1", complete: false },
      "|c1": { entries: mk(100, "second"), complete: true },
    });
    openFilesWindow();
    const listEl = byTestId(`files-list-${winId}`);
    Object.defineProperty(listEl, "clientHeight", { configurable: true, value: 300 });
    await until(() => listCalls().length === 1, "page 1");
    // Jump the native scrollbar to the bottom of the 100 loaded rows.
    listEl.scrollTop = 100 * FILE_ROW_HEIGHT_PX - 300;
    listEl.dispatchEvent(new Event("scroll"));
    await until(() => listCalls().length === 2, "page 2");
    expect(listCalls()[1]).toEqual({ rootId: STORAGE_ROOT_ID, cursor: "c1" }); // cursor verbatim
    await until(
      () => (listEl.firstElementChild as HTMLElement | null)?.style.height === `${String(200 * FILE_ROW_HEIGHT_PX)}px`,
      "sizer",
    );
    // Visible window only: 300px at 48px/row plus the 8-row buffer on both
    // ends renders 23 rows, never
    // the full 200-entry set. (Count .files-row, not the testid prefix —
    // download buttons share the files-entry-* prefix.)
    const renderedRows = listEl.querySelectorAll(".files-row").length;
    expect(renderedRows).toBe(23);
  });
});

describe("view toggle and grid view", () => {
  it("defaults to list; grid renders the SAME loaded entries; the toggle state flips", async () => {
    routeList({
      "|": {
        entries: [
          { name: "docs", isDir: true, size: 0, modTime: "t" },
          { name: "notes.txt", isDir: false, size: 12, modTime: "t" },
        ],
        complete: true,
      },
      "docs|": { entries: [{ name: "deep.txt", isDir: false, size: 5, modTime: "t" }], complete: true },
    });
    openFilesWindow();
    const listEl = byTestId(`files-list-${winId}`);
    const gridEl = byTestId(`files-grid-${winId}`);
    await until(() => listEl.hidden === false, "list visible");
    expect(gridEl.hidden).toBe(true);
    const listBtn = byTestId(`files-view-list-${winId}`);
    const gridBtn = byTestId(`files-view-grid-${winId}`);
    expect(listBtn.getAttribute("aria-pressed")).toBe("true");
    expect(gridBtn.getAttribute("aria-pressed")).toBe("false");

    gridBtn.click();
    await until(() => gridEl.hidden === false, "grid visible");
    expect(listEl.hidden).toBe(true);
    expect(gridBtn.getAttribute("aria-pressed")).toBe("true");
    expect(listBtn.getAttribute("aria-pressed")).toBe("false");
    // Same data as the rows, verbatim: dirs marked, files carry download.
    const card0 = byTestId(`files-grid-entry-${winId}-0`);
    expect(card0.getAttribute("data-is-dir")).toBe("true");
    expect(card0.textContent).toContain("docs");
    const card1 = byTestId(`files-grid-entry-${winId}-1`);
    expect(card1.getAttribute("data-is-dir")).toBe("false");
    expect(card1.textContent).toContain("notes.txt");
    expect(byTestId(`files-grid-download-${winId}-1`)).toBeDefined();

    // A dir card navigates through the same path join as the rows.
    card0.click();
    await until(() => byTestId(`files-crumb-${winId}-1`).textContent === "docs", "navigated in grid");
    // Back to list: the rows render the new directory.
    listBtn.click();
    await until(() => listEl.hidden === false, "list again");
    await until(() => (listEl.querySelector(".files-row")?.textContent ?? "").includes("deep.txt"), "docs rows");
  });

  it("switching list→grid→list restores the list scroll offset (naslo-2edo)", async () => {
    const many: FileListResult["entries"] = Array.from({ length: 200 }, (_, i) => ({
      name: `f-${String(i).padStart(3, "0")}.txt`,
      isDir: false,
      size: i,
      modTime: "t",
    }));
    routeList({ "|": { entries: many, complete: true } });
    openFilesWindow();
    const listEl = byTestId(`files-list-${winId}`);
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "entries");
    // Scroll into the loaded set (200 rows × FILE_ROW_HEIGHT_PX sizer,
    // 300px viewport) and let the virtual window recompute around the offset.
    const midScroll = 40 * FILE_ROW_HEIGHT_PX;
    listEl.scrollTop = midScroll;
    listEl.dispatchEvent(new Event("scroll"));
    await until(() => (listEl.textContent ?? "").includes("f-040"), "rows at the scrolled offset");
    byTestId(`files-view-grid-${winId}`).click();
    await until(() => listEl.hidden === true, "grid visible, list hidden");
    // jsdom lays out nothing: hiding the list does NOT zero scrollTop the
    // way a real browser's display:none box destruction does — simulate
    // the browser's zeroed scroll box before switching back (the exact
    // mechanism naslo-2edo pins: the [hidden] swap destroys the box).
    listEl.scrollTop = 0;
    byTestId(`files-view-list-${winId}`).click();
    await until(() => listEl.hidden === false, "list visible again");
    // The offset captured when leaving the list comes back (a real browser
    // clamps to the content length — midScroll = 40 × FILE_ROW_HEIGHT_PX
    // sits well inside the 200 × FILE_ROW_HEIGHT_PX sizer), and the window
    // re-renders around the restored offset.
    expect(listEl.scrollTop, "the list scroll offset survives the grid round-trip").toBe(midScroll);
    await until(() => (listEl.textContent ?? "").includes("f-040"), "rows at the restored offset");
  });

  // 修前红(naslo-l0co,负载形态 3 处逐字红 "Test timed out in 5000ms",
  // 6358/5425/8514ms;空闲单测绿 ~2.2-2.5s):该腿钉的是真实 renderGrid
  // 在 GRID_MAX_ITEMS+20 规模下的 DOM 行为——500 张卡(每卡 ~6 元素+2
  // SVG,jsdom 构造 ~1.2-1.4s 空闲,逐相插桩:toggle 渲染是唯一大项)
  // 是被测事实本身,无可削减的夹具旋钮(目录卡仅省 ~17%)。无竞态(空
  // 闲恒绿、各相同步渲染),失败机制=确定性重负载把构建膨胀 2-4× 撞穿
  // vitest 缺省 5000ms 固定窗。裁决:按实测成本显式给该腿预算(20s >
  // 观测最差 8.5s 的 2×),不是掩盖竞态——机制已归因,断言语义不变。
  it("caps the grid at GRID_MAX_ITEMS with the honest notice (no fabricated completeness)", async () => {
    const many: FileListResult["entries"] = Array.from({ length: GRID_MAX_ITEMS + 20 }, (_, i) => ({
      name: `f-${String(i)}.txt`,
      isDir: false,
      size: i,
      modTime: "t",
    }));
    routeList({ "|": { entries: many, complete: true } });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "entries");
    byTestId(`files-view-grid-${winId}`).click();
    const gridEl = byTestId(`files-grid-${winId}`);
    await until(() => gridEl.hidden === false, "grid visible");
    await until(() => gridEl.querySelectorAll(".files-grid-card").length === GRID_MAX_ITEMS, "capped cards");
    const note = byTestId(`files-grid-note-${winId}`);
    expect(note.hidden).toBe(false);
    expect(note.textContent).toBe(gridLimitNotice(GRID_MAX_ITEMS));
  }, 20000);

  it("notes a partial load: the grid shows loaded entries only until the listing completes", async () => {
    const gate: { release?: (v: Response) => void } = {};
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") {
        const body = JSON.parse(String(init?.body ?? "{}")) as { cursor?: string };
        if (body.cursor === "c1") {
          return await new Promise<Response>((resolve) => {
            gate.release = resolve;
          });
        }
        return jsonResponse(200, {
          entries: [
            { name: "a.txt", isDir: false, size: 1, modTime: "t" },
            { name: "b.txt", isDir: false, size: 2, modTime: "t" },
          ],
          nextCursor: "c1",
          complete: false,
        });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-1`) !== undefined, "page 1");
    await until(() => gate.release !== undefined, "auto-page in flight");
    byTestId(`files-view-grid-${winId}`).click();
    const gridEl = byTestId(`files-grid-${winId}`);
    await until(() => gridEl.hidden === false, "grid visible");
    const note = byTestId(`files-grid-note-${winId}`);
    expect(note.hidden).toBe(false);
    expect(note.textContent).toBe(GRID_PARTIAL_NOTICE);
    // Completing the listing retires the notice — no stale "partial".
    gate.release?.(jsonResponse(200, { entries: [], complete: true }));
    await until(() => note.hidden === true, "notice retired");
  });
});

describe("SSE relisting", () => {
  it("relists from the head when the current directory (or an ancestor) changes", async () => {
    routeList({
      "|": { entries: [{ name: "a.txt", isDir: false, size: 1, modTime: "t" }], complete: true },
    });
    openFilesWindow();
    await until(() => listCalls().length === 1, "initial load");
    // The window's subscription is the only EventSource in this document.
    const windowSource = FakeEventSource.instances[0];
    if (windowSource === undefined) throw new Error("no window EventSource");
    // Event paths are WIRE form (root-relative; "" = the root).
    windowSource.emit("files.changed", JSON.stringify({ rootId: STORAGE_ROOT_ID, path: "" }));
    await until(() => listCalls().length === 2, "relist on change");
    expect(listCalls()[1]).toEqual({ rootId: STORAGE_ROOT_ID }); // cursor dropped

    // Another root's change does not touch this window.
    windowSource.emit("files.changed", JSON.stringify({ rootId: "other", path: "" }));
    await new Promise((r) => setTimeout(r, 15));
    expect(listCalls().length).toBe(2);

    // The terminal `resync` frame always relists from the head.
    windowSource.emit("resync", JSON.stringify({ reason: "history-gap" }));
    await until(() => listCalls().length === 3, "relist on resync");
  });

  it("a fatally closed stream relists once; a retrying error does not (naslo-z1mu)", async () => {
    routeList({ "|": { entries: [], complete: true } });
    openFilesWindow();
    await until(() => listCalls().length === 1, "initial load");
    const windowSource = FakeEventSource.instances[0];
    if (windowSource === undefined) throw new Error("no window EventSource");
    // CONNECTING after an error = the browser's own reconnect — the
    // window must not treat it as death.
    windowSource.failRetrying();
    await new Promise((r) => setTimeout(r, 15));
    expect(listCalls().length).toBe(1);
    // CLOSED + error = fatal: one honest relist from the head (the wire
    // keeps no invented reason), and the hint does not repeat.
    windowSource.failFatally();
    await until(() => listCalls().length === 2, "relist on stream death");
    windowSource.failFatally();
    await new Promise((r) => setTimeout(r, 15));
    expect(listCalls().length).toBe(2);
  });

  it("converts the event's wire path before subtree matching", async () => {
    routeList({
      "docs|": { entries: [{ name: "a.txt", isDir: false, size: 1, modTime: "t" }], complete: true },
    });
    openFilesWindow(`${STORAGE_ROOT_ID}:/docs`);
    await until(() => listCalls().length === 1, "initial load");
    const windowSource = FakeEventSource.instances[0];
    if (windowSource === undefined) throw new Error("no window EventSource");
    // Change event for the browsed dir arrives as wire path "docs".
    windowSource.emit("files.changed", JSON.stringify({ rootId: STORAGE_ROOT_ID, path: "docs" }));
    await until(() => listCalls().length === 2, "relist on change");
    // Change event for an ANCESTOR also relists (current dir in subtree).
    windowSource.emit("files.changed", JSON.stringify({ rootId: STORAGE_ROOT_ID, path: "" }));
    await until(() => listCalls().length === 3, "relist on ancestor change");
    // A sibling subtree does not.
    windowSource.emit("files.changed", JSON.stringify({ rootId: STORAGE_ROOT_ID, path: "photos" }));
    await new Promise((r) => setTimeout(r, 15));
    expect(listCalls().length).toBe(3);
  });

  it("coalesces a same-turn frame burst into one relist (naslo-nro6f)", async () => {
    routeList({
      "|": { entries: [{ name: "a.txt", isDir: false, size: 1, modTime: "t" }], complete: true },
    });
    openFilesWindow();
    await until(() => listCalls().length === 1, "initial load");
    const windowSource = FakeEventSource.instances[0];
    if (windowSource === undefined) throw new Error("no window EventSource");
    // An Operation terminal publishes one frame per directory: two frames
    // for the browsed dir parsed from one chunk arrive in ONE event-loop
    // turn — they must collapse into ONE relist (burst merge, no timed
    // debounce; concurrent-relist exclusion stays load()'s seq + abort).
    windowSource.emit("files.changed", JSON.stringify({ rootId: STORAGE_ROOT_ID, path: "" }));
    windowSource.emit("files.changed", JSON.stringify({ rootId: STORAGE_ROOT_ID, path: "" }));
    await until(() => listCalls().length === 2, "one coalesced relist");
    expect(listCalls().length).toBe(2);
    expect(listCalls()[1]).toEqual({ rootId: STORAGE_ROOT_ID }); // cursor dropped
    // A frame in a LATER turn relists again.
    windowSource.emit("files.changed", JSON.stringify({ rootId: STORAGE_ROOT_ID, path: "" }));
    await until(() => listCalls().length === 3, "later turn relists");
  });

  it("drops the SSE subscription when the window closes (transfers continue)", async () => {
    routeList({ "|": { entries: [], complete: true } });
    openFilesWindow();
    // The panel holds no subscription (naslo-3gf): the window owns the
    // only EventSource of this document.
    expect(FakeEventSource.instances).toHaveLength(1);
    const windowSource = FakeEventSource.instances[0];
    if (windowSource === undefined) throw new Error("no window EventSource");
    expect(windowSource.closed).toBe(false);
    windowManager.getState().close(winId);
    expect(windowSource.closed).toBe(true);
  });

  it("teardown calls virtual.destroy() when the window closes (naslo-fbsv ⑤)", async () => {
    // desktop.ts removes the closed window's whole DOM tree, but that is
    // NOT the virtual list's destroy path — the component's own teardown
    // must drop the tanstack virtualizer itself (photosApp's
    // clearViewContent calls grid?.destroy(); the files window did not).
    routeList({ "|": { entries: [], complete: true } });
    openFilesWindow();
    await until(() => listCalls().length > 0, "first page");
    const destroy = virtualDestroySpies[virtualDestroySpies.length - 1];
    if (destroy === undefined) throw new Error("no virtual list handle recorded");
    expect(destroy).not.toHaveBeenCalled();
    windowManager.getState().close(winId);
    await until(() => destroy.mock.calls.length > 0, "virtual destroy on teardown");
  });
});

describe("SSE relist coalescer (naslo-nro6f)", () => {
  it("merges same-turn affecting frames into one drain, later frames relist again", () => {
    const relists: number[] = [];
    let seq = 0;
    const drains: Array<() => void> = [];
    const coalesce = createSseRelistCoalescer(() => relists.push(++seq), (fn) => drains.push(fn));

    coalesce(true); // first affecting frame schedules the drain
    coalesce(true); // same-turn burst: the pending schedule covers it
    coalesce(false); // non-affecting frame never schedules
    expect(drains).toHaveLength(1);
    expect(relists).toHaveLength(0);

    drains[0]!();
    expect(relists).toEqual([1]);
    expect(drains).toHaveLength(1);

    coalesce(true); // a frame in a LATER turn schedules a fresh drain
    expect(drains).toHaveLength(2);
    drains[1]!();
    expect(relists).toEqual([1, 2]);
  });

  it("re-arms after a non-affecting frame and never schedules one alone", () => {
    const relists: number[] = [];
    const drains: Array<() => void> = [];
    const coalesce = createSseRelistCoalescer(() => relists.push(relists.length + 1), (fn) => drains.push(fn));

    coalesce(false);
    expect(drains).toHaveLength(0);
    coalesce(true);
    expect(drains).toHaveLength(1);
    drains[0]!();
    coalesce(false);
    expect(drains).toHaveLength(1); // a lone non-affecting frame stays silent
    expect(relists).toEqual([1]);
  });

  it("uses queueMicrotask by default (real drain timing)", async () => {
    const relists: number[] = [];
    const coalesce = createSseRelistCoalescer(() => relists.push(relists.length + 1));
    coalesce(true);
    coalesce(true);
    expect(relists).toHaveLength(0); // not yet drained
    await Promise.resolve(); // let the microtask run
    expect(relists).toEqual([1]);
  });
});

/*
 * naslo-7rxz: a relist of the CURRENT location (files.changed / resync /
 * reload) is stale-while-revalidate — the loaded rows and the virtual
 * list's sizer stay on screen while the fresh head page is in flight,
 * then are replaced ATOMICALLY. jsdom has no layout, so the browser's
 * scrollTop clamping itself is not observable here; the pinned proxies
 * are exactly the mechanisms that yanked the viewport (skeleton over the
 * list, listEl display:none, setCount(0) collapsing the sizer).
 */
describe("relist keeps the loaded list on screen (naslo-7rxz)", () => {
  const mk = (n: number, prefix: string): FileListResult["entries"] =>
    Array.from({ length: n }, (_, i) => ({
      name: `${prefix}-${String(i)}.txt`,
      isDir: false,
      size: i,
      modTime: "t",
    }));

  it("an SSE relist keeps the rows and the sizer until the fresh page lands, then replaces atomically", async () => {
    let listCount = 0;
    const gate: { release?: (v: Response) => void } = {};
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") {
        listCount += 1;
        if (listCount === 1) {
          return jsonResponse(200, { entries: mk(100, "first"), nextCursor: "c1", complete: false });
        }
        // The SSE-triggered relist: held until the test opens the gate.
        return await new Promise<Response>((resolve) => {
          gate.release = resolve;
        });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    openFilesWindow();
    await until(() => listCalls().length === 1, "page 1");
    const listEl = byTestId(`files-list-${winId}`);
    // Scroll into the loaded set (row ~40 at the viewport top; no
    // continuation: the rendered window ends well before row 100).
    listEl.scrollTop = 40 * FILE_ROW_HEIGHT_PX;
    listEl.dispatchEvent(new Event("scroll"));
    const sizer = listEl.querySelector<HTMLElement>(".files-list-sizer");
    expect(sizer).not.toBeNull();
    await until(() => (listEl.textContent ?? "").includes("first-40"), "scrolled rows");

    const windowSource = FakeEventSource.instances[0];
    if (windowSource === undefined) throw new Error("no window EventSource");
    windowSource.emit("files.changed", JSON.stringify({ rootId: STORAGE_ROOT_ID, path: "" }));
    await until(() => listCalls().length === 2, "relist in flight");

    // Mid-reload the loaded rows stay on screen: no skeleton, the list is
    // not hidden, the sizer never collapses (a collapsed sizer is what
    // lets the browser clamp scrollTop to 0), the stale rows still render.
    expect(byTestId(`files-loading-${winId}`).hidden).toBe(true);
    expect(listEl.hidden).toBe(false);
    expect(sizer?.style.height).toBe(`${String(100 * FILE_ROW_HEIGHT_PX)}px`);
    expect(listEl.querySelectorAll(".files-row").length).toBeGreaterThan(0);
    expect(listEl.textContent).toContain("first-40");

    // The fresh head page REPLACES the stale set (never concatenates onto
    // it): the window around the preserved scroll offset re-renders from
    // the new data, and the sizer says 100 rows, not 200.
    gate.release?.(jsonResponse(200, { entries: mk(100, "second"), complete: true }));
    await until(() => (listEl.textContent ?? "").includes("second-40"), "fresh rows at the scroll offset");
    expect(listEl.textContent).not.toContain("first-40");
    expect(sizer?.style.height).toBe(`${String(100 * FILE_ROW_HEIGHT_PX)}px`);
  });

  it("an empty page that still claims more blocks auto-pagination instead of spinning", async () => {
    routeList({
      "|": { entries: mk(100, "first"), nextCursor: "c1", complete: false },
      // c1 is the pathological shape (EMPTY page + complete=false +
      // nextCursor). c2 is scripted WITHOUT a cursor so the unguarded
      // client's chase is bounded in this suite — the truly unguarded
      // client re-posts the cursor forever (observed red: the loop
      // starves the microtask queue and hangs the runner); the guard
      // stops it at c1.
      "|c1": { entries: [], nextCursor: "c2", complete: false },
      "|c2": { entries: [], complete: false },
    });
    openFilesWindow();
    const listEl = byTestId(`files-list-${winId}`);
    Object.defineProperty(listEl, "clientHeight", { configurable: true, value: 300 });
    await until(() => listCalls().length === 1, "page 1");
    listEl.scrollTop = 100 * FILE_ROW_HEIGHT_PX - 300;
    listEl.dispatchEvent(new Event("scroll"));
    await until(() => listCalls().length === 2, "c1 continuation");
    // c1 answered EMPTY while still claiming more (complete=false +
    // nextCursor): chasing c2, c3… can never terminate. Background
    // auto-pagination must stop here — pure defense against a backend
    // regression (today's backend answers complete=true past the tail).
    await new Promise((r) => setTimeout(r, 50));
    expect(listCalls().length).toBe(2);
    expect(byTestId(`files-error-${winId}`).hidden).toBe(true);
    // The block is auto-pagination only: an explicit SSE relist re-arms
    // and refetches from the head. The coalescer (naslo-nro6f) moves the
    // relist onto a microtask, so the re-armed tail continuation can land
    // within one poll window — the count await is >= (never an exact
    // transient), and the RESET call's shape is the contract.
    const windowSource = FakeEventSource.instances[0];
    if (windowSource === undefined) throw new Error("no window EventSource");
    windowSource.emit("files.changed", JSON.stringify({ rootId: STORAGE_ROOT_ID, path: "" }));
    await until(() => listCalls().length >= 3, "relist after the guard");
    expect(listCalls()[2]?.["cursor"]).toBeUndefined();
  });

  it("a failed continuation is refused once in place, never re-posted by the auto-paginator", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") {
        const body = JSON.parse(String(init?.body ?? "{}")) as { cursor?: string };
        if (body.cursor === "c1") {
          // Reject on a TIMER: the unguarded client re-posts the poisoned
          // cursor from onWindowChange the moment the failure renders, and
          // with instantly-resolving promises that loop starves the
          // microtask queue (the observed red hang). The timer lets the
          // test observe the retry policy instead of hanging inside it.
          return await new Promise<Response>((_resolve, reject) => {
            setTimeout(() => reject(new TypeError("network gone")), 20);
          });
        }
        return jsonResponse(200, { entries: mk(100, "first"), nextCursor: "c1", complete: false });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    openFilesWindow();
    const listEl = byTestId(`files-list-${winId}`);
    Object.defineProperty(listEl, "clientHeight", { configurable: true, value: 300 });
    await until(() => listCalls().length === 1, "page 1");
    listEl.scrollTop = 100 * FILE_ROW_HEIGHT_PX - 300;
    listEl.dispatchEvent(new Event("scroll"));
    await until(() => listCalls().length === 2, "continuation attempted once");
    await new Promise((r) => setTimeout(r, 60));
    // One refusal, rendered verbatim in place — no re-post loop of the
    // same poisoned cursor (确定性失败不重试; explicit reload/SSE re-arm).
    expect(listCalls().length).toBe(2);
    await until(() => byTestId(`files-error-${winId}`).hidden === false, "verbatim refusal");
    const windowSource = FakeEventSource.instances[0];
    if (windowSource === undefined) throw new Error("no window EventSource");
    // The coalescer (naslo-nro6f) moves the relist onto a microtask, so the
    // re-armed tail continuation can land within one poll window — the
    // count await is >= (never an exact transient), and the RESET call's
    // shape is the contract.
    windowSource.emit("files.changed", JSON.stringify({ rootId: STORAGE_ROOT_ID, path: "" }));
    await until(() => listCalls().length >= 3, "relist after the failure");
    expect(listCalls()[2]?.["cursor"]).toBeUndefined();
  });

  it("a failed continuation keeps the loaded rows and the scroll box — the refusal renders in place, not as the full surface (naslo-buf8)", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") {
        const body = JSON.parse(String(init?.body ?? "{}")) as { cursor?: string };
        if (body.cursor === "c1") {
          return await new Promise<Response>((_resolve, reject) => {
            setTimeout(() => reject(new TypeError("network gone")), 20);
          });
        }
        return jsonResponse(200, { entries: mk(100, "first"), nextCursor: "c1", complete: false });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    openFilesWindow();
    const listEl = byTestId(`files-list-${winId}`);
    Object.defineProperty(listEl, "clientHeight", { configurable: true, value: 300 });
    await until(() => listCalls().length === 1, "page 1");
    listEl.scrollTop = 100 * FILE_ROW_HEIGHT_PX - 300;
    listEl.dispatchEvent(new Event("scroll"));
    await until(() => listCalls().length === 2, "continuation attempted once");
    await until(() => byTestId(`files-error-${winId}`).hidden === false, "refusal rendered");
    // naslo-buf8: the 100 loaded rows are still the honest data — the
    // continuation failure must render as the in-place strip, NOT hide the
    // list. Hiding destroys the scroll box ([hidden] → display:none), which
    // in a real browser zeroes scrollTop and wipes the virtual rows; the
    // jsdom pin is the surface contract (not hidden), the rows/DOM pins
    // below catch a fix that repaints nothing.
    expect(listEl.hidden, "the loaded list must stay visible").toBe(false);
    expect(listEl.querySelectorAll(".files-row").length).toBeGreaterThan(0);
    // The window stays around the preserved scroll offset (the tail of the
    // loaded page), not clamped back to the top.
    expect(listEl.textContent).toContain("first-95");
    // The verbatim refusal is the visible error surface.
    expect(byTestId(`files-error-${winId}`).hidden).toBe(false);
    // No re-post loop of the poisoned cursor (确定性失败不重试).
    expect(listCalls().length).toBe(2);
  });

  it("navigation drops the previous directory's rows for the new location's skeleton", async () => {
    const gate: { release?: (v: Response) => void } = {};
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") {
        const body = JSON.parse(String(init?.body ?? "{}")) as { path?: string };
        if (body.path === "docs") {
          return await new Promise<Response>((resolve) => {
            gate.release = resolve;
          });
        }
        return jsonResponse(200, { entries: [{ name: "docs", isDir: true, size: 0, modTime: "t" }], complete: true });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "root rows");
    byTestId(`files-entry-${winId}-0`).click(); // navigateTo("/docs")
    await until(() => listCalls().some((c) => c["path"] === "docs"), "docs fetch in flight");
    // Rows of the PREVIOUS directory are not stale-while-revalidate data
    // for the new one: the skeleton shows until the new head page lands.
    expect(byTestId(`files-loading-${winId}`).hidden).toBe(false);
    expect(byTestId(`files-list-${winId}`).hidden).toBe(true);
    expect(byTestId(`files-list-${winId}`).querySelectorAll(".files-row")).toHaveLength(0);
    gate.release?.(
      jsonResponse(200, { entries: [{ name: "notes.txt", isDir: false, size: 3, modTime: "t" }], complete: true }),
    );
    await until(() => (byTestId(`files-list-${winId}`).textContent ?? "").includes("notes.txt"), "docs rows");
  });
});

describe("download as a transfer", () => {
  it("streams through files/read into a committed transfer (no shortcuts)", async () => {
    const createdUrls: string[] = [];
    // Node's URL lacks createObjectURL; augment a SUBCLASS (keeps the
    // constructor intact — jsdom internals call new URL(...) while
    // resolving the anchor href).
    class StubURL extends URL {}
    Object.assign(StubURL, {
      createObjectURL: (blob: Blob) => {
        createdUrls.push(`blob:${String(blob.size)}`);
        return `blob:${String(blob.size)}`;
      },
      revokeObjectURL: () => undefined,
    });
    vi.stubGlobal("URL", StubURL);
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") {
        return jsonResponse(200, {
          entries: [{ name: "notes.txt", isDir: false, size: 3, modTime: "t", objectToken: "tok-7" }],
          complete: true,
        });
      }
      if (url === "/api/v1/files/read") {
        return new Response(new Uint8Array([1, 2, 3]), {
          status: 200,
          headers: { "Content-Type": "application/octet-stream" },
        });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-download-${winId}-0`) !== null, "row");
    byTestId(`files-entry-download-${winId}-0`).click();
    await until(() => transferStore.getState().list().some((r) => r.kind === "download"), "transfer");
    const readCall = calls().find((c) => c.url === "/api/v1/files/read");
    expect(JSON.parse(String(readCall?.init.body))).toEqual({
      rootId: STORAGE_ROOT_ID,
      path: "notes.txt", // wire path: root-relative
      objectToken: "tok-7",
    });
    const rec = () => transferStore.getState().list().find((r) => r.kind === "download");
    await until(() => rec()?.state === "committed", "download committed");
    expect(rec()?.fileName).toBe("notes.txt"); // verbatim
    expect(rec()?.path).toBe("/notes.txt");
    expect(rec()?.sent).toBe(3);
    expect(createdUrls.length).toBe(1);
  });
});

describe("list thumbnails patch through the live-cell registry", () => {
  const CAPS = {
    preview: { image: true, text: true, video: true },
    thumbnail: { image: true },
    limits: {
      maxPreviewBytes: 10485760,
      maxTextSampleBytes: 65536,
      maxThumbnailSourceBytes: 10485760,
    },
  };
  const PNG_1X1 = Uint8Array.from(
    atob("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="),
    (c) => c.charCodeAt(0),
  );

  beforeEach(() => {
    resetPreviewCapabilitiesForTest();
  });

  afterEach(() => {
    resetPreviewCapabilitiesForTest();
  });

  it("patches the row cell when the thumbnail settles (NUL-key selector regression)", async () => {
    class StubURL extends URL {}
    Object.assign(StubURL, {
      createObjectURL: () => "blob:thumb-1",
      revokeObjectURL: () => undefined,
    });
    vi.stubGlobal("URL", StubURL);
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") {
        return jsonResponse(200, {
          entries: [{ name: "pic.png", isDir: false, size: 3, modTime: "t", objectToken: "tok-9" }],
          complete: true,
        });
      }
      if (url === "/api/v1/files/preview/capabilities") return jsonResponse(200, CAPS);
      if (url === "/api/v1/files/thumbnail") {
        return new Response(PNG_1X1, { status: 200, headers: { "Content-Type": "image/png" } });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    openFilesWindow();
    // The cell renders only once the capability report lands.
    await until(() => document.querySelector(".files-list [data-thumb-key]") !== null, "thumb cell");
    const cell = document.querySelector<HTMLElement>(".files-list [data-thumb-key]");
    // loading → ok with a blob img. The old patch path matched the cell by
    // a CSS attribute selector over the cache key (which embeds a NUL);
    // CSS.escape maps NUL to U+FFFD, the selector never matched, and the
    // cell stayed "loading" forever even with the image in the cache.
    await until(() => cell?.getAttribute("data-thumb-state") === "ok", "thumb patched to ok");
    expect(cell?.querySelector("img")).not.toBeNull();
    expect(cell?.querySelector("img")?.getAttribute("alt")).toBe("pic.png");
  });

  it("a same-name replacement refetches the thumbnail and swaps the img on relist (naslo-lh0b)", async () => {
    // The cache key previously had no content identity: the relist pulled
    // the replaced entry but the row re-render hit the old (path)-keyed
    // blob and kept showing the replaced file's image until FIFO eviction.
    // The wire's modTime is the version word: the fresh entry lands on a
    // new key, the stale entry is invalidated, and the cell shows the new
    // blob (the photosApp thumbhash URL version key is the precedent).
    class StubURL extends URL {}
    let blobN = 0;
    const revoked: string[] = [];
    Object.assign(StubURL, {
      createObjectURL: () => `blob:thumb-${String(++blobN)}`,
      revokeObjectURL: (url: string) => revoked.push(url),
    });
    vi.stubGlobal("URL", StubURL);
    resetThumbnailsForTest();
    const thumbBodies: Array<Record<string, unknown>> = [];
    let listGen = 0;
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") {
        // Generation 1: the original file. Every later listing (the SSE
        // relist): the same name REPLACED — new modTime, fresh objectToken.
        listGen += 1;
        return jsonResponse(200, {
          entries: [listGen >= 2
            ? { name: "photo.png", isDir: false, size: 9, modTime: "2026-01-02T00:00:00Z", objectToken: "tok-2" }
            : { name: "photo.png", isDir: false, size: 3, modTime: "2026-01-01T00:00:00Z", objectToken: "tok-1" }],
          complete: true,
        });
      }
      if (url === "/api/v1/files/preview/capabilities") return jsonResponse(200, CAPS);
      if (url === "/api/v1/files/thumbnail") {
        thumbBodies.push(JSON.parse(String(init?.body ?? "{}")) as Record<string, unknown>);
        return new Response(PNG_1X1, { status: 200, headers: { "Content-Type": "image/png" } });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    openFilesWindow();
    await until(() => thumbBodies.length === 1, "first thumbnail fetch");
    const liveCell = (): HTMLElement | null =>
      document.querySelector<HTMLElement>(".files-list [data-thumb-key]");
    await until(() => liveCell()?.getAttribute("data-thumb-state") === "ok", "first thumb patched");
    expect(liveCell()?.querySelector("img")?.getAttribute("src")).toBe("blob:thumb-1");

    // The replacement commits elsewhere → files.changed → relist.
    const windowSource = FakeEventSource.instances[0];
    if (windowSource === undefined) throw new Error("no window EventSource");
    windowSource.emit("files.changed", JSON.stringify({ rootId: STORAGE_ROOT_ID, path: "" }));

    // A SECOND thumbnail fetch must fire for the fresh entry (old code:
    // the (root,path)-keyed cache answered and the fetch never happened).
    await until(() => thumbBodies.length === 2, "refetch for the replaced file");
    expect(thumbBodies[1]).toEqual({ rootId: STORAGE_ROOT_ID, path: "photo.png", objectToken: "tok-2" });
    // The cell swaps to the new blob — the replaced file is visible.
    await until(() => liveCell()?.querySelector("img")?.getAttribute("src") === "blob:thumb-2", "img src swapped");
    // The stale generation's blob URL was revoked, not left to the FIFO.
    expect(revoked).toContain("blob:thumb-1");
    resetThumbnailsForTest();
  });
});

/** until() that returns the value once the predicate yields non-null. */
function until2<T>(probe: () => T | null | undefined): Promise<T> {
  return new Promise<T>((resolve, reject) => {
    const deadline = Date.now() + 5000;
    const tick = (): void => {
      const v = probe();
      if (v !== null && v !== undefined) {
        resolve(v);
        return;
      }
      if (Date.now() > deadline) {
        reject(new Error("timeout"));
        return;
      }
      setTimeout(tick, 5);
    };
    tick();
  });
}

describe("catalog guard", () => {
  it("files app copy keys resolve in the en catalog", () => {
    const used: Array<keyof typeof en> = [
      "files.list.empty",
      "files.list.loading",
      "files.entry.action.download",
      "files.upload.button",
      "files.upload.aria",
      "files.archive.format.aria",
      "files.archive.mode.aria",
      "files.archive.mode.download",
      "files.archive.mode.save",
      "files.archive.save-path.aria",
      "files.archive.save-path.placeholder",
      "files.archive.select.aria",
      "files.archive.create",
      "files.archive.retry-submission",
      "files.archive.retry-cancel",
      "files.archive.cancel",
      "files.archive.status.progress",
      "files.archive.status.uncertain",
      "files.archive.status.retrying",
      "files.archive.status.cancel-uncertain",
      "files.archive.status.observe-retry",
      "files.archive.status.observe-lost",
      "files.archive.status.saved",
      "files.archive.state.failed",
      "files.archive.state.interrupted",
      "files.view.list",
      "files.view.grid",
      "files.view.list.aria",
      "files.view.grid.aria",
      "app.settings.title",
      "error.inPlace.prefix",
      "transfer.title",
      // naslo-s5747 faces.
      "files.menu.properties",
      "files.write.dest-browser.aria",
      "files.write.dest-browser.empty",
      "files.write.advanced.summary",
      "files.write.move.target.one",
      "files.write.move.target.many",
      "files.write.copy.target.one",
      "files.write.copy.target.many",
      "files.properties.title",
      "files.properties.name",
      "files.properties.type",
      "files.properties.type.file",
      "files.properties.type.dir",
      "files.properties.size",
      "files.properties.modified",
      "files.properties.path",
      "files.properties.close",
      "transfer.state.moving",
      "transfer.state.copying",
      "transfer.action.operationConfirm",
      "transfer.action.operationAbandon",
      "transfer.operation.uncertain.hint",
    ];
    for (const k of used) expect(en[k]).toBeTypeOf("string");
  });
});

describe("preview pane Escape via the shortcut registry (naslo-53j.5)", () => {
  const CAPS = {
    preview: { image: true, text: true, video: true },
    thumbnail: { image: true },
    limits: {
      maxPreviewBytes: 10485760,
      maxTextSampleBytes: 65536,
      maxThumbnailSourceBytes: 10485760,
    },
  };

  beforeEach(() => {
    resetPreviewCapabilitiesForTest();
    localStorage.removeItem(SHORTCUTS_ENABLED_STORAGE_KEY);
    shortcutsEnabledStore.getState().setEnabled(true);
  });

  afterEach(() => {
    resetPreviewCapabilitiesForTest();
    localStorage.removeItem(SHORTCUTS_ENABLED_STORAGE_KEY);
    shortcutsEnabledStore.getState().setEnabled(true);
  });

  /** Mounts a window over a one-file directory with text capabilities
   * granted, and opens the preview pane for notes.txt. */
  async function openPreviewPane(): Promise<void> {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") {
        return jsonResponse(200, {
          entries: [
            { name: "notes.txt", isDir: false, size: 12, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-1" },
          ],
          complete: true,
        });
      }
      if (url === "/api/v1/files/preview/capabilities") {
        return jsonResponse(200, CAPS);
      }
      if (url === "/api/v1/files/preview") {
        return new Response("hello preview", { status: 200 });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-preview-${winId}-0`) !== null, "preview entry");
    byTestId(`files-entry-preview-${winId}-0`).click();
    await until(() => byTestId(`files-preview-${winId}`).hidden === false, "preview pane open");
  }

  it("Escape closes the open pane; with no pane open Escape is a no-op", async () => {
    await openPreviewPane();
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", cancelable: true }));
    await until(() => byTestId(`files-preview-${winId}`).hidden === true, "preview pane closed");

    // No pane → the registration's active() gate is false: a second
    // Escape is swallowed by no one (not prevented, nothing to close).
    const ev = new KeyboardEvent("keydown", { key: "Escape", cancelable: true });
    document.dispatchEvent(ev);
    expect(ev.defaultPrevented).toBe(false);
  });

  it("the master switch off keeps the pane open on Escape; the close button still works", async () => {
    shortcutsEnabledStore.getState().setEnabled(false);
    await openPreviewPane();
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", cancelable: true }));
    await new Promise((r) => setTimeout(r, 10));
    expect(byTestId(`files-preview-${winId}`).hidden).toBe(false);

    // The pane's own button is the non-keyboard path (never key-only).
    byTestId(`files-preview-close-${winId}`).click();
    await until(() => byTestId(`files-preview-${winId}`).hidden === true, "closed by button");
  });
});

/* --- preview blob URL lifecycle (naslo-y6lj ②) ----------------------------- */

describe("preview blob URL switch revokes the previous URL (naslo-y6lj)", () => {
  const CAPS = {
    preview: { image: true, text: true, video: true },
    // Thumbnails OFF: the row cells would mint their own blob URLs and
    // pollute the recording this test reasons about.
    thumbnail: { image: false },
    limits: {
      maxPreviewBytes: 10485760,
      maxTextSampleBytes: 65536,
      maxThumbnailSourceBytes: 10485760,
    },
  };

  let created: string[] = [];
  let revoked: string[] = [];

  beforeEach(() => {
    resetPreviewCapabilitiesForTest();
    created = [];
    revoked = [];
    // Node's URL lacks createObjectURL; augment a SUBCLASS that records
    // both directions (keeps the constructor intact — jsdom internals call
    // new URL(...) while resolving the anchor href).
    class RecordingURL extends URL {}
    Object.assign(RecordingURL, {
      createObjectURL: () => {
        const u = `blob:preview-${String(created.length)}`;
        created.push(u);
        return u;
      },
      revokeObjectURL: (u: string) => {
        revoked.push(u);
      },
    });
    vi.stubGlobal("URL", RecordingURL);
  });

  afterEach(() => {
    resetPreviewCapabilitiesForTest();
  });

  function stubTwoImages(): void {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") {
        return jsonResponse(200, {
          entries: [
            { name: "a.png", isDir: false, size: 5, modTime: "t", objectToken: "tok-a" },
            { name: "b.png", isDir: false, size: 6, modTime: "t", objectToken: "tok-b" },
          ],
          complete: true,
        });
      }
      if (url === "/api/v1/files/preview/capabilities") return jsonResponse(200, CAPS);
      if (url === "/api/v1/files/preview") {
        return new Response(new Uint8Array([1, 2, 3]), {
          status: 200,
          headers: { "Content-Type": "image/png" },
        });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
  }

  it("opening a second preview revokes the first URL; close still revokes the last one", async () => {
    stubTwoImages();
    openFilesWindow();
    await until(() => byTestId(`files-entry-preview-${winId}-0`) !== null, "preview entries");

    byTestId(`files-entry-preview-${winId}-0`).click();
    await until(
      () => byTestId(`files-preview-body-${winId}`).querySelector("img") !== null,
      "first preview ready",
    );
    const firstUrl = created[0];
    expect(firstUrl).toBeDefined();
    expect(revoked).not.toContain(firstUrl);

    // Switch straight to the second entry: the pane leaves the first media
    // behind (loading skeleton), so its blob URL is dead from that moment.
    byTestId(`files-entry-preview-${winId}-1`).click();
    await until(
      () =>
        (byTestId(`files-preview-body-${winId}`).querySelector("img")?.getAttribute("src") ?? "") ===
        created[1],
      "second preview shown",
    );
    expect(revoked).toContain(firstUrl);

    // closePreview keeps its full-clear semantics.
    byTestId(`files-preview-close-${winId}`).click();
    await until(() => byTestId(`files-preview-${winId}`).hidden === true, "pane closed");
    expect(revoked).toContain(created[1]);
  });
});

// ---------------------------------------------------------------------------
// naslo-tijz write plane: real verbs against the real HTTP face (fetch
// mocked at the wire), status copy that never upgrades an accepted
// operation to done, and the DANGEROUS confirm gate.
describe("files write plane", () => {
  const ENTRY = { name: "notes.txt", isDir: false, size: 12, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-notes" };

  function routeListing(entries: unknown[] = [ENTRY]): void {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") return jsonResponse(200, { entries, complete: true });
      throw new Error(`unexpected fetch ${url}`);
    });
  }

  /** Drives the shared prompt dialog: type a value, confirm. (Presence is
   * probed with querySelector — byTestId throws on absence, which the
   * until catch would read as "not yet" forever.) */
  async function answerPrompt(value: string): Promise<void> {
    await until(() => document.querySelector("[data-testid='prompt-dialog']") !== null, "prompt dialog");
    const input = byTestId("prompt-input") as HTMLInputElement;
    input.value = value;
    byTestId("prompt-ok").click();
    await until(() => document.querySelector("[data-testid='prompt-dialog']") === null, "prompt dismissed");
  }

  it("creates a folder through the synchronous verb and reloads the listing", async () => {
    const posts: Array<{ url: string; body: unknown }> = [];
    routeListing();
    const original = fetchMock.getMockImplementation();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/mkdir") {
        posts.push({ url, body: JSON.parse(String(init?.body)) });
        return jsonResponse(200, { rootId: STORAGE_ROOT_ID, path: "docs", isDir: true, size: 0 });
      }
      return original?.(input, init) as Promise<Response>;
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    (byTestId(`files-new-folder-${winId}`) as HTMLButtonElement).click();
    await answerPrompt("docs");
    await until(() => posts.length === 1, "mkdir request");
    expect(posts[0]?.body).toEqual({ rootId: STORAGE_ROOT_ID, path: "docs" });
    // The listing reloads after the synchronous effect (a fresh head page).
    await until(() => calls().filter((c) => c.url === "/api/v1/files/list").length >= 2, "relist after mkdir");
    const status = byTestId(`files-write-status-${winId}`);
    expect(status.hidden).toBe(false);
    expect(status.textContent).toContain(translate("en", "files.write.status.done").replace("{verb}", translate("en", "files.write.new-folder")));
  });

  it("renames a selected entry with its object token as the cache guard", async () => {
    const posts: Array<{ url: string; body: Record<string, unknown> }> = [];
    routeListing();
    const original = fetchMock.getMockImplementation();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/rename") {
        posts.push({ url, body: JSON.parse(String(init?.body)) as Record<string, unknown> });
        return jsonResponse(200, { rootId: STORAGE_ROOT_ID, path: "renamed.txt", srcPath: "notes.txt", isDir: false, size: 12 });
      }
      return original?.(input, init) as Promise<Response>;
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    const checkbox = byTestId(`files-archive-select-${winId}-0`) as HTMLInputElement;
    checkbox.checked = true;
    checkbox.dispatchEvent(new Event("change", { bubbles: true }));
    (byTestId(`files-rename-${winId}`) as HTMLButtonElement).click();
    await answerPrompt("renamed.txt");
    await until(() => posts.length === 1, "rename request");
    expect(posts[0]?.body).toEqual({ rootId: STORAGE_ROOT_ID, src: "notes.txt", dst: "renamed.txt", objectToken: "tok-notes" });
    await until(() => calls().filter((c) => c.url === "/api/v1/files/list").length >= 2, "relist after rename");
  });

  it("permanently deletes one selected entry through the strong-tier typed name (35lga 票C: 次级动词)", async () => {
    const posts: Array<{ url: string; body: unknown }> = [];
    routeListing();
    const original = fetchMock.getMockImplementation();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/delete") {
        posts.push({ url, body: JSON.parse(String(init?.body)) });
        return jsonResponse(200, { rootId: STORAGE_ROOT_ID, path: "notes.txt", isDir: false, size: 0 });
      }
      return original?.(input, init) as Promise<Response>;
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    const checkbox = byTestId(`files-archive-select-${winId}-0`) as HTMLInputElement;
    checkbox.checked = true;
    checkbox.dispatchEvent(new Event("change", { bubbles: true }));
    (byTestId(`files-delete-forever-${winId}`) as HTMLButtonElement).click();
    // strong 档:重输对象名才能点亮确认(runTrashPurge 样板)。
    await until(() => byTestId("confirm-dialog") !== undefined, "strong confirmation");
    expect(byTestId("confirm-resource-name").textContent).toBe("notes.txt");
    expect((byTestId("confirm-ok") as HTMLButtonElement).disabled).toBe(true);
    const input = byTestId("confirm-input") as HTMLInputElement;
    input.value = "notes.txt";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    byTestId("confirm-ok").click();
    await until(() => posts.length === 1, "delete request");
    expect(posts[0]?.body).toEqual({ rootId: STORAGE_ROOT_ID, path: "notes.txt", objectToken: "tok-notes" });
    await until(() => calls().filter((c) => c.url === "/api/v1/files/list").length >= 2, "relist after delete");
  });

  it("permanently deletes a multi-select through the typed product word, confirms the DANGEROUS row, and observes it to succeeded", async () => {
    const entries = [
      { name: "a.txt", isDir: false, size: 1, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-a" },
      { name: "b.txt", isDir: false, size: 2, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-b" },
    ];
    const posts: Array<{ url: string; body: Record<string, unknown>; key: string }> = [];
    let operationPolls = 0;
    routeListing(entries);
    const original = fetchMock.getMockImplementation();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/batch") {
        const headers = (init?.headers ?? {}) as Record<string, string>;
        posts.push({ url, body: JSON.parse(String(init?.body)) as Record<string, unknown>, key: headers["Idempotency-Key"] ?? "" });
        return jsonResponse(202, {
          uid: "op-del-1", kind: "files.delete", target: "files/batch/fbatch-1",
          state: "queued", danger: "DANGEROUS", confirm: "PENDING",
          progressDone: 0, progressTotal: 0, createdAt: "2026-10-05T01:00:00.000000000Z", updatedAt: "2026-10-05T01:00:00.000000000Z",
        });
      }
      if (url === "/api/v1/operations/op-del-1/confirm") {
        return jsonResponse(200, {
          uid: "op-del-1", kind: "files.delete", target: "files/batch/fbatch-1",
          state: "queued", danger: "DANGEROUS", confirm: "CONFIRMED",
          progressDone: 0, progressTotal: 0, createdAt: "2026-10-05T01:00:00.000000000Z", updatedAt: "2026-10-05T01:00:00.000000000Z",
        });
      }
      if (url === "/api/v1/operations/op-del-1") {
        operationPolls += 1;
        const state = operationPolls > 1 ? "succeeded" : "running";
        return jsonResponse(200, {
          uid: "op-del-1", kind: "files.delete", target: "files/batch/fbatch-1",
          state, danger: "DANGEROUS", confirm: "CONFIRMED",
          progressDone: state === "succeeded" ? 2 : 1, progressTotal: 2,
          createdAt: "2026-10-05T01:00:00.000000000Z", updatedAt: "2026-10-05T01:00:00.000000000Z",
        });
      }
      return original?.(input, init) as Promise<Response>;
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    for (const index of [0, 1]) {
      const checkbox = byTestId(`files-archive-select-${winId}-${index}`) as HTMLInputElement;
      checkbox.checked = true;
      checkbox.dispatchEvent(new Event("change", { bubbles: true }));
    }
    (byTestId(`files-delete-forever-${winId}`) as HTMLButtonElement).click();
    await until(() => byTestId("confirm-dialog") !== undefined, "strong confirmation");
    expect(byTestId("confirm-message").textContent).toContain("2");
    // 多选无单一对象名——产品词 naslo(清空回收站同款)。
    const input = byTestId("confirm-input") as HTMLInputElement;
    input.value = "naslo";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    byTestId("confirm-ok").click();
    await until(() => posts.length === 1, "batch submission");
    expect(posts[0]?.body).toEqual({
      kind: "files.delete", rootId: STORAGE_ROOT_ID,
      items: [{ src: "a.txt" }, { src: "b.txt" }],
    });
    expect(posts[0]?.key).not.toBe("");
    // The DANGEROUS row is confirmed before observation — a parked row
    // never executes on acceptance alone.
    await until(() => calls().some((c) => c.url === "/api/v1/operations/op-del-1/confirm"), "confirm act");
    await until(() => operationPolls >= 2, "operation observation");
    const status = byTestId(`files-write-status-${winId}`);
    expect(status.textContent).toContain(translate("en", "files.write.status.done").replace("{verb}", translate("en", "files.write.deleteForever")));
    await until(() => calls().filter((c) => c.url === "/api/v1/files/list").length >= 2, "relist after batch");
  });

  it("moves within the root synchronously through the browsed destination dialog", async () => {
    const posts: Array<{ url: string; body: Record<string, unknown> }> = [];
    routeListing();
    const original = fetchMock.getMockImplementation();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/move") {
        posts.push({ url, body: JSON.parse(String(init?.body)) as Record<string, unknown> });
        return jsonResponse(200, { rootId: STORAGE_ROOT_ID, path: "moved/notes.txt", srcPath: "notes.txt", isDir: false, size: 12 });
      }
      return original?.(input, init) as Promise<Response>;
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    const checkbox = byTestId(`files-archive-select-${winId}-0`) as HTMLInputElement;
    checkbox.checked = true;
    checkbox.dispatchEvent(new Event("change", { bubbles: true }));
    (byTestId(`files-move-${winId}`) as HTMLButtonElement).click();
    const dialog = byTestId(`files-write-dialog-${winId}`) as HTMLDialogElement;
    await until(() => dialog.open === true, "move dialog");
    // The destination dialog (naslo-s5747) browses the CURRENT directory
    // as the default target — the semantics line names it, the browser
    // lists it (no subdirs in this directory → honest empty note), and
    // the Advanced input mirrors the browsed wire path.
    await until(() => byTestId(`files-write-dest-empty-${winId}`) !== undefined, "browser listing settled");
    expect(byTestId(`files-write-target-${winId}`).textContent)
      .toBe(`${translate("en", "files.write.move.target.one")} /`);
    expect(byTestId(`files-write-dest-browser-${winId}`)).toBeDefined();
    const destPath = byTestId(`files-write-dest-path-${winId}`) as HTMLInputElement;
    expect(destPath.value).toBe("");
    // The Advanced fallback carries the destination DIRECTORY; the client
    // assembles dst = destDir + "/" + source name (single-selection too).
    destPath.value = "moved";
    byTestId(`files-write-dialog-submit-${winId}`).click();
    await until(() => posts.length === 1, "move request");
    expect(posts[0]?.body).toEqual({ rootId: STORAGE_ROOT_ID, src: "notes.txt", dst: "moved/notes.txt" });
    // The dialog's own browser listing rides the same endpoint with
    // limit:500 — the move relist is the WINDOW listing (no limit).
    await until(() => listCalls().filter((b) => b["limit"] === undefined).length >= 2, "relist after move");
    const status = byTestId(`files-write-status-${winId}`);
    await until(() => (status.textContent ?? "").includes(translate("en", "files.write.status.done").replace("{verb}", translate("en", "files.write.move"))), "move done status");
  });

  it("copies through the accepted operation and reports the row's own terminal state", async () => {
    const posts: Array<{ url: string; body: Record<string, unknown> }> = [];
    let operationPolls = 0;
    routeListing();
    const original = fetchMock.getMockImplementation();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/copy") {
        posts.push({ url, body: JSON.parse(String(init?.body)) as Record<string, unknown> });
        return jsonResponse(202, {
          uid: "op-copy-1", kind: "files.copy", target: "files/batch/fbatch-2",
          state: "queued", danger: "NORMAL", confirm: "NOT_REQUIRED",
          progressDone: 0, progressTotal: 1, createdAt: "2026-10-05T01:00:00.000000000Z", updatedAt: "2026-10-05T01:00:00.000000000Z",
        });
      }
      if (url === "/api/v1/operations/op-copy-1") {
        operationPolls += 1;
        return jsonResponse(200, {
          uid: "op-copy-1", kind: "files.copy", target: "files/batch/fbatch-2",
          state: "failed", danger: "NORMAL", confirm: "NOT_REQUIRED",
          progressDone: 0, progressTotal: 1,
          errorMessage: "files: the destination exists; overwrite requires a re-authorized current target version",
          createdAt: "2026-10-05T01:00:00.000000000Z", updatedAt: "2026-10-05T01:00:00.000000000Z",
        });
      }
      return original?.(input, init) as Promise<Response>;
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    const checkbox = byTestId(`files-archive-select-${winId}-0`) as HTMLInputElement;
    checkbox.checked = true;
    checkbox.dispatchEvent(new Event("change", { bubbles: true }));
    (byTestId(`files-copy-${winId}`) as HTMLButtonElement).click();
    const dialog = byTestId(`files-write-dialog-${winId}`) as HTMLDialogElement;
    await until(() => dialog.open === true, "copy dialog");
    await until(() => byTestId(`files-write-dest-empty-${winId}`) !== undefined, "browser listing settled");
    const destPath = byTestId(`files-write-dest-path-${winId}`) as HTMLInputElement;
    destPath.value = "copies";
    byTestId(`files-write-dialog-submit-${winId}`).click();
    await until(() => posts.length === 1, "copy request");
    expect(posts[0]?.body).toEqual({ rootId: STORAGE_ROOT_ID, src: "notes.txt", dst: "copies/notes.txt" });
    await until(() => operationPolls >= 1, "operation observation");
    // A failed row renders as the failure it is — the accepted state is
    // never dressed up as success.
    const status = byTestId(`files-write-status-${winId}`);
    expect(status.textContent).toContain(translate("en", "files.write.status.failed").replace("{verb}", translate("en", "files.write.copy")));
    // The server's verbatim errorMessage rides the terminal status line
    // (原文透传) — a failed row is never dressed up as success.
    expect(status.textContent).toContain("the destination exists");
    // The Operation mirror in the transfer panel landed on the same
    // terminal verdict (naslo-s5747) — failed with the verbatim message.
    await until(() => {
      const rec = transferStore.getState().list().find((r) => r.operationUid === "op-copy-1");
      return rec !== undefined && rec.state === "failed";
    }, "mirror failed");
    const mirror = transferStore.getState().list().find((r) => r.operationUid === "op-copy-1");
    expect(mirror?.errorMessage).toContain("the destination exists");
  });

  it("mirrors an accepted copy Operation into the panel; closing the window mid-flight lands uncertain and the panel CONFIRM re-observes to committed (naslo-s5747)", async () => {
    let windowClosed = false;
    routeListing();
    const original = fetchMock.getMockImplementation();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/copy") {
        return jsonResponse(202, {
          uid: "op-bridge-1", kind: "files.copy", target: "files/copy/copy-1",
          state: "running", danger: "NORMAL", confirm: "NOT_REQUIRED",
          progressDone: 0, progressTotal: 1,
          createdAt: "2026-10-05T01:00:00.000000000Z", updatedAt: "2026-10-05T01:00:00.000000000Z",
        });
      }
      if (url === "/api/v1/operations/op-bridge-1") {
        const state = windowClosed ? "succeeded" : "running";
        return jsonResponse(200, {
          uid: "op-bridge-1", kind: "files.copy", target: "files/copy/copy-1",
          state, danger: "NORMAL", confirm: "NOT_REQUIRED",
          progressDone: state === "succeeded" ? 1 : 0, progressTotal: 1,
          createdAt: "2026-10-05T01:00:00.000000000Z", updatedAt: "2026-10-05T01:00:00.000000000Z",
        });
      }
      return original?.(input, init) as Promise<Response>;
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    const checkbox = byTestId(`files-archive-select-${winId}-0`) as HTMLInputElement;
    checkbox.checked = true;
    checkbox.dispatchEvent(new Event("change", { bubbles: true }));
    (byTestId(`files-copy-${winId}`) as HTMLButtonElement).click();
    const dialog = byTestId(`files-write-dialog-${winId}`) as HTMLDialogElement;
    await until(() => dialog.open === true, "copy dialog");
    await until(() => byTestId(`files-write-dest-empty-${winId}`) !== undefined, "browser listing settled");
    (byTestId(`files-write-dest-path-${winId}`) as HTMLInputElement).value = "copies";
    byTestId(`files-write-dialog-submit-${winId}`).click();
    // The mirror exists from ACCEPTANCE on — the panel row is never
    // orphaned by this window's lifecycle (naslo-s5747).
    await until(() => transferStore.getState().list().some((r) => r.operationUid === "op-bridge-1"), "mirror record");
    const rec = transferStore.getState().list().find((r) => r.operationUid === "op-bridge-1");
    if (rec === undefined) throw new Error("mirror record missing");
    expect(rec.kind).toBe("copy");
    expect(rec.fileName).toBe("notes.txt"); // single source: its own name
    expect(rec.path).toBe("/copies");
    await until(() => {
      const current = transferStore.getState().list().find((r) => r.operationUid === "op-bridge-1");
      return current?.state === "active" && current.sent === 0 && current.totalSize === 1;
    }, "mirror tracks the poll tick");
    // 关窗:the window was the only observer — the unsettled mirror lands
    // on the panel's uncertain terminal; the server Operation continues.
    windowClosed = true;
    windowManager.getState().close(winId);
    root = null;
    await until(() => transferStore.getState().list().find((r) => r.id === rec.id)?.state === "uncertain", "uncertain after close");
    expect(transferStore.getState().list().find((r) => r.id === rec.id)?.state).toBe("uncertain");
    // The panel re-observes: CONFIRM = one getOperation observation that
    // renders the server's terminal answer (succeeded → committed).
    await until(() => document.querySelector(`[data-testid="files-transfer-adjudicate-confirm-${rec.id}"]`) !== null, "panel verbs");
    expect(byTestId(`files-transfer-adjudicate-confirm-${rec.id}`).textContent)
      .toBe(translate("en", "transfer.action.operationConfirm"));
    expect(byTestId(`files-transfer-adjudicate-abandon-${rec.id}`).textContent)
      .toBe(translate("en", "transfer.action.operationAbandon"));
    byTestId(`files-transfer-adjudicate-confirm-${rec.id}`).click();
    await until(() => transferStore.getState().list().find((r) => r.id === rec.id)?.state === "committed", "committed after CONFIRM");
    const settled = transferStore.getState().list().find((r) => r.id === rec.id);
    expect(settled?.sent).toBe(1);
    expect(byTestId(`transfer-state-${rec.id}`).textContent).toBe(translate("en", "transfer.state.committed"));
    expect(document.querySelector(`[data-testid="files-transfer-adjudicate-confirm-${rec.id}"]`)).toBeNull();
  });

  it("shows the stat face for a selected file in the properties dialog, query pinned to the entry (naslo-s5747)", async () => {
    const posts: Array<Record<string, unknown>> = [];
    routeListing();
    const original = fetchMock.getMockImplementation();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/stat") {
        posts.push(JSON.parse(String(init?.body)) as Record<string, unknown>);
        return jsonResponse(200, { name: "notes.txt", path: "notes.txt", isDir: false, size: 12, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-fresh" });
      }
      return original?.(input, init) as Promise<Response>;
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    byTestId(`files-entry-${winId}-0`).dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true }));
    await until(() => (document.querySelector('[data-testid="files-context-menu"]') as HTMLElement | null)?.hidden === false, "context menu open");
    const items = [...document.querySelectorAll<HTMLButtonElement>(".files-context-item")];
    const props = items.find((b) => b.textContent?.includes(translate("en", "files.menu.properties")));
    if (props === undefined) throw new Error("properties item missing");
    props.click();
    const dialog = byTestId(`files-properties-dialog-${winId}`) as HTMLDialogElement;
    await until(() => dialog.open === true, "properties dialog");
    await until(() => byTestId(`files-properties-name-${winId}`) !== undefined, "stat fields");
    // The stat query pins the entry's wire path + object token.
    expect(posts[0]).toEqual({ rootId: STORAGE_ROOT_ID, path: "notes.txt", objectToken: "tok-notes" });
    // Only the wire's own fields render — name verbatim, catalog type
    // word, binary-unit size, full local timestamp, verbatim wire path.
    expect(byTestId(`files-properties-name-${winId}`).textContent).toBe("notes.txt");
    expect(byTestId(`files-properties-type-${winId}`).textContent).toBe(translate("en", "files.properties.type.file"));
    expect(byTestId(`files-properties-size-${winId}`).textContent).toBe("12 B");
    expect((byTestId(`files-properties-modtime-${winId}`).textContent ?? "").length).toBeGreaterThan(0);
    expect(byTestId(`files-properties-path-${winId}`).textContent).toBe("notes.txt");
    // Close button dismisses; the dialog vocabulary stays the write
    // dialog's (Escape rides the same cancel channel).
    byTestId(`files-properties-close-${winId}`).click();
    await until(() => dialog.open === false, "properties closed");
  });

  it("clipboard: Ctrl+X dims the cut rows; Ctrl+V in the same folder answers already-here and clears (no write, naslo-g30og)", async () => {
    const writes: unknown[] = [];
    routeListing();
    const original = fetchMock.getMockImplementation();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/move" || url === "/api/v1/files/batch") {
        writes.push(url);
      }
      return original?.(input, init) as Promise<Response>;
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    const checkbox = byTestId(`files-archive-select-${winId}-0`) as HTMLInputElement;
    checkbox.checked = true;
    checkbox.dispatchEvent(new Event("change", { bubbles: true }));

    // Cut: the row dims (the desktop "leaving" cue) and a toast confirms.
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "x", ctrlKey: true, cancelable: true }));
    const row = byTestId(`files-entry-${winId}-0`);
    expect(row.classList.contains("files-row-cut")).toBe(true);

    // Paste into the SAME directory: the honest no-op answer, no write leg,
    // and the clipboard empties (the dim lifts).
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "v", ctrlKey: true, cancelable: true }));
    await until(() => {
      const items = [...document.querySelectorAll('[data-testid="notify-item"]')];
      return items.some((n) => n.textContent === en["files.clipboard.alreadyHere"]);
    }, "already-here notice");
    expect(writes).toHaveLength(0);
    await until(() => !byTestId(`files-entry-${winId}-0`).classList.contains("files-row-cut"), "dim lifted");
  });

  it("clipboard: Ctrl+C then navigating into a folder and pressing Ctrl+V posts the copy leg (naslo-g30og)", async () => {
    const entries = [
      { name: "docs", isDir: true, size: 0, modTime: "2026-10-05T01:00:00Z" },
      { name: "notes.txt", isDir: false, size: 12, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-notes" },
    ];
    const copies: Array<Record<string, unknown>> = [];
    let operationPolls = 0;
    routeListing(entries);
    const original = fetchMock.getMockImplementation();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/copy") {
        copies.push(JSON.parse(String(init?.body)) as Record<string, unknown>);
        return jsonResponse(202, {
          uid: "op-copy-1", kind: "files.copy", target: "files/copy/copy-1",
          state: "queued", danger: "NORMAL", confirm: "NOT_REQUIRED",
          progressDone: 0, progressTotal: 1, createdAt: "2026-10-05T01:00:00.000000000Z", updatedAt: "2026-10-05T01:00:00.000000000Z",
        });
      }
      if (url === "/api/v1/operations/op-copy-1") {
        operationPolls += 1;
        return jsonResponse(200, {
          uid: "op-copy-1", kind: "files.copy", target: "files/copy/copy-1",
          state: operationPolls > 1 ? "succeeded" : "running", danger: "NORMAL", confirm: "NOT_REQUIRED",
          progressDone: operationPolls > 1 ? 1 : 0, progressTotal: 1,
          createdAt: "2026-10-05T01:00:00.000000000Z", updatedAt: "2026-10-05T01:00:00.000000000Z",
        });
      }
      return original?.(input, init) as Promise<Response>;
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-1`) !== undefined, "listing");
    // Order is the server's (dirs first is common but not assumed): select
    // the FILE row by its testid, not by index.
    const fileRow = [...root!.querySelectorAll('[data-testid^="files-entry-"]')]
      .find((n) => n.getAttribute("data-is-dir") === "false");
    if (fileRow === undefined) throw new Error("file row missing");
    const fileIndex = fileRow.getAttribute("data-testid")?.split("-").at(-1) ?? "";
    const checkbox = byTestId(`files-archive-select-${winId}-${fileIndex}`) as HTMLInputElement;
    checkbox.checked = true;
    checkbox.dispatchEvent(new Event("change", { bubbles: true }));
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "c", ctrlKey: true, cancelable: true }));

    // Navigate into docs (a plain click on the dir row), then paste.
    const dirRow = [...root!.querySelectorAll('[data-testid^="files-entry-"]')]
      .find((n) => n.getAttribute("data-is-dir") === "true");
    dirRow?.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true }));
    await until(() => (byTestId(`files-path-${winId}`).textContent ?? "").includes("docs"), "entered docs");
    // The paste verb rides the directory-action gate — wait for the new
    // listing to settle before pressing it (as a user naturally would).
    await until(() => root!.querySelector('[data-testid^="files-entry-"]') !== null, "docs listing");
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "v", ctrlKey: true, cancelable: true }));
    await until(() => copies.length === 1, "copy POST");
    expect(copies[0]).toEqual({ rootId: STORAGE_ROOT_ID, src: "notes.txt", dst: "docs/notes.txt" });
    await until(() => operationPolls >= 2, "observed to terminal");
  });

  it("blank-area context menu offers paste/new/upload/refresh (naslo-g30og); a row's own menu wins on rows", async () => {
    routeListing();
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    byTestId(`files-list-${winId}`).dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true }));
    const menu = byTestId("files-context-menu") as HTMLElement;
    await until(() => menu.hidden === false, "blank menu open");
    const labels = [...menu.querySelectorAll(".files-context-item")].map((b) => b.textContent ?? "");
    expect(labels).toContain(en["files.menu.clipboardPaste"]);
    expect(labels).toContain(en["files.write.new-folder"]);
    expect(labels).toContain(en["files.upload.button"]);
    // No clipboard → paste is honestly disabled.
    const paste = [...menu.querySelectorAll<HTMLButtonElement>(".files-context-item")]
      .find((b) => b.textContent === en["files.menu.clipboardPaste"]);
    expect(paste?.hasAttribute("disabled")).toBe(true);
    // The row's own menu (with Cut/Copy) still opens on the row.
    byTestId(`files-entry-${winId}-0`).dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true }));
    await until(() => {
      const open = !(byTestId("files-context-menu") as HTMLElement).hidden;
      if (!open) return false;
      return [...document.querySelectorAll(".files-context-item")]
        .some((b) => b.textContent === en["files.menu.clipboardCut"]);
    }, "row menu with cut verb");
  });

  it("column headers own the sort: clicking size posts sort=size desc; clicking the active header flips it (naslo-g30og)", async () => {
    const listBodies: Array<Record<string, unknown>> = [];
    routeListing();
    const original = fetchMock.getMockImplementation();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/list") {
        listBodies.push(JSON.parse(String(init?.body)) as Record<string, unknown>);
      }
      return original?.(input, init) as Promise<Response>;
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    // The header row is present and the toolbar sort pair stepped aside.
    expect(byTestId(`files-list-header-${winId}`).hidden).toBe(false);
    expect(byTestId(`files-sort-key-${winId}`).hidden).toBe(true);
    expect(byTestId(`files-sort-header-mtime-${winId}`).getAttribute("aria-sort")).toBe("none");

    // First click on size: the sensible default is largest-first (desc).
    byTestId(`files-sort-header-size-${winId}`).click();
    await until(() => {
      const last = listBodies.at(-1);
      return last !== undefined && last["sort"] === "size" && last["order"] === "desc";
    }, "size desc listing");
    expect(byTestId(`files-sort-header-size-${winId}`).getAttribute("aria-sort")).toBe("descending");
    // Clicking the active header flips the direction.
    byTestId(`files-sort-header-size-${winId}`).click();
    await until(() => {
      // asc is the wire default — the request body omits the order key
      // (pre-sort requests stay byte-identical, listFiles contract).
      const last = listBodies.at(-1);
      return last !== undefined && last["sort"] === "size" && last["order"] === undefined;
    }, "size asc listing");
    expect(byTestId(`files-sort-header-size-${winId}`).getAttribute("aria-sort")).toBe("ascending");
  });

  it("Backspace goes up one level; Ctrl+F focuses the filter box (naslo-g30og)", async () => {
    const entries = [
      { name: "docs", isDir: true, size: 0, modTime: "2026-10-05T01:00:00Z" },
    ];
    routeListing(entries);
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    byTestId(`files-entry-${winId}-0`).dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true }));
    await until(() => (byTestId(`files-path-${winId}`).textContent ?? "").includes("docs"), "entered docs");
    // The verbs ride the directory-action gate: wait for the new listing
    // to settle before the key (a user's natural rhythm).
    await until(() => root!.querySelector('[data-testid^="files-entry-"]') !== null, "docs listing");
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Backspace", cancelable: true }));
    await until(() => (byTestId(`files-path-${winId}`).textContent ?? "") === "/", "back to root");
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "f", ctrlKey: true, cancelable: true }));
    await until(() => document.activeElement === byTestId(`files-filter-${winId}`), "filter focused");
  });

  it("offers Properties for an unselected directory (no token needed) and renders its stat refusal in place (naslo-s5747)", async () => {
    const DIRS = [{ name: "docs", isDir: true, size: 0, modTime: "2026-10-05T01:00:00Z" }];
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") return jsonResponse(200, { entries: DIRS, complete: true });
      if (url === "/api/v1/files/stat") {
        return jsonResponse(403, { error: { code: "PERMISSION_DENIED", message: "files: stat refused for this principal" } });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    // The tokenless dir cannot join the selection model — right-clicking
    // it still targets Properties at the entry itself.
    byTestId(`files-entry-${winId}-0`).dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true }));
    await until(() => (document.querySelector('[data-testid="files-context-menu"]') as HTMLElement | null)?.hidden === false, "context menu open");
    const items = [...document.querySelectorAll<HTMLButtonElement>(".files-context-item")];
    const props = items.find((b) => b.textContent?.includes(translate("en", "files.menu.properties")));
    if (props === undefined) throw new Error("properties item missing");
    expect((props as HTMLButtonElement).disabled).toBe(false);
    props.click();
    const dialog = byTestId(`files-properties-dialog-${winId}`) as HTMLDialogElement;
    await until(() => dialog.open === true, "properties dialog");
    // The skeleton holds until the answer lands; the refusal renders in
    // place with its retry verb — never a fabricated field row.
    await until(() => document.querySelector(`[data-testid="files-properties-error-${winId}"]`) !== null, "refusal box");
    expect(document.querySelector(`[data-testid="files-properties-name-${winId}"]`)).toBeNull();
  });
});


// ---------------------------------------------------------------------------
// naslo-atbqu trash submit resolution face (35lga 裁决票 A): the submit
// flow's folderUid resolution walks the trash face's own session-gated
// enumeration (GET /api/v1/files/trash/folders) — per-subject filtered,
// NO role gate on the entry points, NO manager-plane fallback. A refusal
// renders verbatim; the verb never fakes success.
describe("trash submit resolution face (naslo-atbqu)", () => {
  const ENTRY = { name: "notes.txt", isDir: false, size: 12, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-notes" };
  const FOLDER_BODY = {
    folders: [
      {
        uid: "shf-cov", rootUid: STORAGE_ROOT_ID, name: "docs", path: "",
        readOnly: false, protocolHidden: false, uiHidden: false,
        entityVersion: 1,
        createdAt: "2026-10-05T08:00:00.000000000Z",
        updatedAt: "2026-10-05T08:00:00.000000000Z",
      },
    ],
  };

  function routeWithTrashFaces(foldersStatus: number, foldersBody: unknown, submitImpl?: (init: RequestInit) => Response): void {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") return jsonResponse(200, { entries: [ENTRY], complete: true });
      if (url === "/api/v1/files/trash/folders?rootId=spc-main") {
        return jsonResponse(foldersStatus, foldersBody);
      }
      if (url === "/api/v1/files/trash/submit") {
        if (submitImpl === undefined) throw new Error("submit must not be reached");
        return submitImpl(init ?? {});
      }
      // The manager-plane fallback leg is retired (naslo-atbqu): any hit
      // here is a regression the test must see.
      throw new Error(`unexpected fetch ${url}`);
    });
  }

  async function selectFirstEntry(): Promise<void> {
    const checkbox = byTestId(`files-archive-select-${winId}-0`) as HTMLInputElement;
    checkbox.checked = true;
    checkbox.dispatchEvent(new Event("change", { bubbles: true }));
  }

  it("a non-admin submits through the trash face's own enumeration (entry points role-gate free)", async () => {
    sessionStore.getState().setRole("USER");
    const submits: Array<Record<string, unknown>> = [];
    routeWithTrashFaces(200, FOLDER_BODY, () => {
      return jsonResponse(200, {
        uid: "tr-new", folderUid: "shf-cov", rootId: STORAGE_ROOT_ID,
        principal: "usr-bob", originRel: "notes.txt", state: "ACTIVE",
      });
    });
    // Pin the submit body before the click drives the flow.
    const original = fetchMock.getMockImplementation();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/trash/submit") {
        submits.push(JSON.parse(String(init?.body)) as Record<string, unknown>);
      }
      return original?.(input, init) as Promise<Response>;
    });
    // The delete verb's write-bar entry is visible for a non-admin (the
    // admin gate is gone; 35lga 票C 后删除=回收站流,同一入口)。
    openFilesWindow();
    const btn = byTestId(`files-delete-${winId}`) as HTMLButtonElement;
    expect(btn.hidden).toBe(false);
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    await selectFirstEntry();
    btn.click();
    await until(() => submits.length === 1, "trash submit request");
    expect(submits[0]).toEqual({ folderUid: "shf-cov", rootId: STORAGE_ROOT_ID, path: "notes.txt" });
    expect(calls().some((c) => c.url === "/api/v1/files/trash/folders?rootId=spc-main")).toBe(true);
    await until(() => calls().filter((c) => c.url === "/api/v1/files/list").length >= 2, "relist after submit");
    const status = byTestId(`files-write-status-${winId}`);
    expect(status.textContent).toContain(translate("en", "files.write.status.done").replace("{verb}", translate("en", "files.write.delete")));
    sessionStore.getState().reset();
  });

  it("an unauthorized space answers the typed 403 verbatim — no manager fallback, no submit", async () => {
    sessionStore.getState().setRole("USER");
    routeWithTrashFaces(403, {
      error: {
        code: "PERMISSION_DENIED",
        message: "principal usr-bob holds no storage grant covering space spc-main",
      },
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    await selectFirstEntry();
    (byTestId(`files-delete-${winId}`) as HTMLButtonElement).click();
    await until(() => document.querySelector(`[data-testid="files-write-error-${winId}"]`) !== null, "refusal box");
    const errBox = document.querySelector(`[data-testid="files-write-error-${winId}"]`)!;
    expect(errBox.closest("[role=alert]")).not.toBeNull();
    expect(errBox.textContent).toContain("PERMISSION_DENIED");
    expect(errBox.textContent).toContain("holds no storage grant covering space spc-main");
    // The resolution refused once: no manager-plane leg, no submit.
    expect(calls().some((c) => c.url.startsWith("/api/v1/manager/"))).toBe(false);
    expect(calls().some((c) => c.url === "/api/v1/files/trash/submit")).toBe(false);
    sessionStore.getState().reset();
  });

  it("keeps the write-bar and context-menu delete entries visible for every role", async () => {
    // Default (role "" = fact not established) must stay non-admin
    // fail-closed — and VISIBLE: the resolution face no longer gates the
    // entry by role (35lga 票C:删除=回收站流,入口动词是删除)。
    routeWithTrashFaces(200, { folders: [] });
    openFilesWindow();
    const btn = byTestId(`files-delete-${winId}`) as HTMLButtonElement;
    expect(btn.hidden).toBe(false);
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    byTestId(`files-entry-${winId}-0`).dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true }));
    await until(() => (document.querySelector('[data-testid="files-context-menu"]') as HTMLElement | null)?.hidden === false, "context menu open");
    const items = [...document.querySelectorAll<HTMLButtonElement>(".files-context-item")];
    expect(items.some((b) => b.textContent?.includes(translate("en", "files.menu.delete")))).toBe(true);
    sessionStore.getState().setRole("USER");
    expect((byTestId(`files-delete-${winId}`) as HTMLButtonElement).hidden).toBe(false);
    sessionStore.getState().reset();
  });
});

// ---------------------------------------------------------------------------
// naslo-7wqby trash batch verb + directory submit entry: the multi-select
// submit rides the Operation ledger verb (kind files.trash.batch — 202 +
// per-item evidence rows server-side, observed through the operations face),
// and a right-clicked directory (no token → the selection model cannot hold
// it) submits through the same face as the properties target ruling.
describe("trash batch verb and directory submit entry (naslo-7wqby)", () => {
  function routeListing(entries: unknown[]): void {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") return jsonResponse(200, { entries, complete: true });
      throw new Error(`unexpected fetch ${url}`);
    });
  }
  const FOLDER_BODY = {
    folders: [
      {
        uid: "shf-cov", rootUid: STORAGE_ROOT_ID, name: "docs", path: "",
        readOnly: false, protocolHidden: false, uiHidden: false,
        entityVersion: 1,
        createdAt: "2026-10-05T08:00:00.000000000Z",
        updatedAt: "2026-10-05T08:00:00.000000000Z",
      },
    ],
  };
  const TRASH_OPERATION_ROW = {
    uid: "op-trash-1", kind: "files.trash.batch", target: "files/trash/batch",
    state: "queued", danger: "NORMAL", confirm: "NOT_REQUIRED",
  };

  function trashOpRow(state: string): Record<string, unknown> {
    return { ...TRASH_OPERATION_ROW, state };
  }

  it("submits a multi-select through the Operation ledger verb and observes the accepted row (never the per-item loop)", async () => {
    const entries = [
      { name: "a.txt", isDir: false, size: 1, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-a" },
      { name: "b.txt", isDir: false, size: 2, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-b" },
    ];
    const batchPosts: Array<{ body: Record<string, unknown>; key: string }> = [];
    let operationPolls = 0;
    routeListing(entries);
    const original = fetchMock.getMockImplementation();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/trash/folders?rootId=spc-main") {
        return jsonResponse(200, FOLDER_BODY);
      }
      if (url === "/api/v1/files/trash/batch") {
        const headers = (init?.headers ?? {}) as Record<string, string>;
        batchPosts.push({
          body: JSON.parse(String(init?.body)) as Record<string, unknown>,
          key: headers["Idempotency-Key"] ?? "",
        });
        return jsonResponse(202, trashOpRow("queued"));
      }
      if (url === "/api/v1/operations/op-trash-1") {
        operationPolls += 1;
        return jsonResponse(200, trashOpRow(operationPolls > 1 ? "succeeded" : "running"));
      }
      if (url === "/api/v1/files/trash/submit") {
        throw new Error("the per-item sync loop must not run for a multi-select");
      }
      return original?.(input, init) as Promise<Response>;
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    for (const index of [0, 1]) {
      const checkbox = byTestId(`files-archive-select-${winId}-${index}`) as HTMLInputElement;
      checkbox.checked = true;
      checkbox.dispatchEvent(new Event("change", { bubbles: true }));
    }
    (byTestId(`files-delete-${winId}`) as HTMLButtonElement).click();
    await until(() => batchPosts.length === 1, "batch submission");
    expect(batchPosts[0]?.body).toEqual({
      folderUid: "shf-cov",
      rootId: STORAGE_ROOT_ID,
      items: [{ path: "a.txt" }, { path: "b.txt" }],
    });
    expect(batchPosts[0]?.key).not.toBe("");
    await until(() => operationPolls >= 2, "operation observation");
    const status = byTestId(`files-write-status-${winId}`);
    expect(status.textContent).toContain(translate("en", "files.write.status.done").replace("{verb}", translate("en", "files.write.delete")));
    await until(() => calls().filter((c) => c.url === "/api/v1/files/list").length >= 2, "relist after batch");
  });

  it("renders a batch refusal verbatim and never observes a refused submission", async () => {
    const entries = [
      { name: "a.txt", isDir: false, size: 1, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-a" },
      { name: "b.txt", isDir: false, size: 2, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-b" },
    ];
    routeListing(entries);
    const original = fetchMock.getMockImplementation();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/trash/folders?rootId=spc-main") {
        return jsonResponse(200, FOLDER_BODY);
      }
      if (url === "/api/v1/files/trash/batch") {
        return jsonResponse(409, {
          error: { code: "TRASH_DISABLED", message: "trash: the shared folder does not have the trash enabled" },
        });
      }
      return original?.(input, init) as Promise<Response>;
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    for (const index of [0, 1]) {
      const checkbox = byTestId(`files-archive-select-${winId}-${index}`) as HTMLInputElement;
      checkbox.checked = true;
      checkbox.dispatchEvent(new Event("change", { bubbles: true }));
    }
    (byTestId(`files-delete-${winId}`) as HTMLButtonElement).click();
    await until(() => document.querySelector(`[data-testid="files-write-error-${winId}"]`) !== null, "refusal box");
    const errBox = document.querySelector(`[data-testid="files-write-error-${winId}"]`)!;
    expect(errBox.textContent).toContain("TRASH_DISABLED");
    expect(calls().some((c) => c.url === "/api/v1/operations/op-trash-1")).toBe(false);
    sessionStore.getState().reset();
  });

  it("submits a right-clicked directory through the sync verb (the selection model cannot hold it)", async () => {
    const entries = [
      { name: "docs", isDir: true, size: 0, modTime: "2026-10-05T01:00:00Z" },
    ];
    const submits: Array<Record<string, unknown>> = [];
    routeListing(entries);
    const original = fetchMock.getMockImplementation();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/trash/folders?rootId=spc-main") {
        return jsonResponse(200, FOLDER_BODY);
      }
      if (url === "/api/v1/files/trash/submit") {
        submits.push(JSON.parse(String(init?.body)) as Record<string, unknown>);
        return jsonResponse(200, {
          uid: "tr-dir", folderUid: "shf-cov", rootId: STORAGE_ROOT_ID,
          principal: "usr-bob", originRel: "docs", state: "ACTIVE",
        });
      }
      return original?.(input, init) as Promise<Response>;
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    byTestId(`files-entry-${winId}-0`).dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true }));
    await until(() => (document.querySelector('[data-testid="files-context-menu"]') as HTMLElement | null)?.hidden === false, "context menu open");
    const items = [...document.querySelectorAll<HTMLButtonElement>(".files-context-item")];
    // 35lga 票C:菜单里的回收站入口就是删除动词本身(移入回收站已并入)。
    const trash = items.find((b) => b.textContent?.includes(translate("en", "files.menu.delete")));
    if (trash === undefined) throw new Error("delete item missing");
    expect((trash as HTMLButtonElement).disabled).toBe(false);
    trash.click();
    await until(() => submits.length === 1, "directory submit");
    expect(submits[0]).toEqual({ folderUid: "shf-cov", rootId: STORAGE_ROOT_ID, path: "docs" });
    await until(() => calls().filter((c) => c.url === "/api/v1/files/list").length >= 2, "relist after submit");
    const status = byTestId(`files-write-status-${winId}`);
    expect(status.textContent).toContain(translate("en", "files.write.status.done").replace("{verb}", translate("en", "files.write.delete")));
    sessionStore.getState().reset();
  });
});

describe("share entry on directories (naslo-svh14)", () => {
  const SHARE_DIR_PAGES: Record<string, FileListResult> = {
    "|": {
      entries: [
        { name: "media", isDir: true, size: 0, modTime: "2026-10-05T00:00:00Z" },
        { name: "notes.txt", isDir: false, size: 12, modTime: "2026-10-05T01:00:00Z" },
      ],
      complete: true,
    },
  };

  function routeForShare(): void {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") {
        const body = JSON.parse(String(init?.body ?? "{}")) as { path?: string };
        const page = SHARE_DIR_PAGES[body.path ?? "|"];
        if (page === undefined) throw new Error(`no scripted page for ${body.path ?? ""}`);
        return jsonResponse(200, page);
      }
      // The dialog's directory loads (naslo-0jxys/8rwsk faces).
      if (url === "/api/v1/identity/accounts") {
        return jsonResponse(200, { accounts: [
          { uid: "usr-alice", source: "LOCAL", type: "USER", name: "alice", state: "ACTIVE",
            createdAt: "2026-11-12T00:00:00Z", credentialEstablished: true, smbSupplied: false },
        ] });
      }
      if (url === "/api/v1/identity/groups") return jsonResponse(200, { groups: [] });
      if (url === "/api/v1/manager/sharing/instances") {
        return jsonResponse(200, { instances: [
          { instanceUid: "pin-smb000000000000000001", provider: "smb",
            creation: "NASCreated", identityState: "Confirmed", creationMarker: "",
            createdAt: "2026-11-12T00:00:00Z", updatedAt: "2026-11-12T00:00:00Z" },
        ] });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
  }

  it("carries the share entry on dir rows (list + grid) and files only; opening prefills the all-in-one dialog", async () => {
    routeForShare();
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-1`) !== undefined, "entries");

    // List: the DIR row carries the share button; the file row does not.
    const dirShare = byTestId(`files-entry-share-${winId}-0`);
    expect(dirShare.getAttribute("aria-label")).toBe(translate("en", "files.entry.action.share"));
    expect(document.querySelector(`[data-testid="files-entry-share-${winId}-1"]`)).toBeNull();

    // Grid: the dir card carries it too.
    byTestId(`files-view-grid-${winId}`).click();
    await until(() => byTestId(`files-grid-entry-${winId}-0`) !== undefined, "grid cards");
    expect(byTestId(`files-grid-share-${winId}-0`)).toBeDefined();
    expect(document.querySelector(`[data-testid="files-grid-share-${winId}-1"]`)).toBeNull();

    // Opening: the all-in-one dialog, prefilled from the row's own path.
    byTestId(`files-grid-share-${winId}-0`).click();
    await until(() => document.querySelector('[data-testid="formdialog-dialog"]') !== null, "share dialog");
    expect(document.querySelector('[data-testid="formdialog-title"]')?.textContent).toBe(
      translate("en", "files.share.title"),
    );
    await until(() => document.querySelector('[data-testid="files-share-path"]') !== null, "folder area");
    expect(byTestId("files-share-space").textContent).toContain(STORAGE_ROOT_ID);
    expect(byTestId("files-share-path").textContent).toContain("media");
    expect((byTestId("files-share-name") as HTMLInputElement).value).toBe("media");

    // Close the dialog before ending: an open formdialog keeps its MODAL
    // layer Escape registration armed (the registry is module-level, not
    // DOM-bound), which would silently eat the NEXT test's first Escape
    // press. The cancel verb is the dialog's own dismiss path.
    document.querySelector<HTMLElement>('[data-testid="formdialog-cancel"]')?.click();
    await until(() => document.querySelector('[data-testid="formdialog-dialog"]') === null, "share dialog closed");
  });
});

/* --- direct selection & context menu (naslo-9o28c) ----------------------- */
describe("direct selection", () => {
  const ENTRIES = [
    { name: "a.txt", isDir: false, size: 1, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-a" },
    { name: "b.txt", isDir: false, size: 2, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-b" },
    { name: "c.txt", isDir: false, size: 3, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-c" },
    { name: "docs", isDir: true, size: 0, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-dir" },
  ];

  function routeForSelection(): void {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") return jsonResponse(200, { entries: ENTRIES, complete: true });
      if (url === "/api/v1/files/preview/capabilities") {
        return jsonResponse(200, { preview: { image: false, text: false, video: false }, thumbnail: { image: false }, limits: { maxPreviewBytes: 1, maxTextSampleBytes: 1, maxThumbnailSourceBytes: 1 }, office: { available: false, formats: [] }, extract: false });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
  }

  function selectionCount(): number {
    const bar = byTestId(`files-write-toolbar-${winId}`);
    return bar.hidden ? 0 : Number((byTestId(`files-write-selection-count-${winId}`).textContent ?? "0").match(/\d+/)?.[0] ?? 0);
  }

  it("a plain row click selects exclusively; ctrl toggles; shift takes the range", async () => {
    routeForSelection();
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-2`) !== undefined, "entries");

    const row0 = byTestId(`files-entry-${winId}-0`);
    const row1 = byTestId(`files-entry-${winId}-1`);
    const row2 = byTestId(`files-entry-${winId}-2`);

    // Plain click: exclusive selection (the write bar counts it).
    row0.click();
    await until(() => selectionCount() === 1, "single selection");
    expect(row0.dataset["selected"]).toBe("true");

    // Ctrl click toggles a second row in.
    row2.dispatchEvent(new MouseEvent("click", { bubbles: true, ctrlKey: true }));
    await until(() => selectionCount() === 2, "ctrl adds");

    // Shift click spans anchor..clicked without moving the anchor (Finder
    // semantics): the ctrl-click made row2 the anchor, so the range is
    // rows 1..2.
    row1.dispatchEvent(new MouseEvent("click", { bubbles: true, shiftKey: true }));
    await until(() => selectionCount() === 2, "shift range keeps rows 1..2");

    // The checkbox mirrors the gesture (same store, one selection).
    expect((byTestId(`files-archive-select-${winId}-2`) as HTMLInputElement).checked).toBe(true);
  });

  it("the toolbar select-all switch selects every selectable entry and clears again", async () => {
    routeForSelection();
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-3`) !== undefined, "entries");
    const all = byTestId(`files-select-all-${winId}`) as HTMLButtonElement;
    all.click();
    // All four entries carry tokens — the dir is selectable too.
    await until(() => selectionCount() === 4, "all selectable selected");
    expect(all.getAttribute("aria-pressed")).toBe("true");
    // Second click clears.
    all.click();
    await until(() => selectionCount() === 0, "cleared");
    expect(all.getAttribute("aria-pressed")).toBe("false");
  });

  it("right-click opens the verb menu over the entry; the delete verb rides the trash flow (35lga 票C)", async () => {
    routeForSelection();
    const submits: Array<Record<string, unknown>> = [];
    const original = fetchMock.getMockImplementation();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/trash/folders?rootId=spc-main") {
        return jsonResponse(200, { folders: [
          {
            uid: "shf-cov", rootUid: STORAGE_ROOT_ID, name: "docs", path: "",
            readOnly: false, protocolHidden: false, uiHidden: false,
            entityVersion: 1,
            createdAt: "2026-10-05T08:00:00.000000000Z",
            updatedAt: "2026-10-05T08:00:00.000000000Z",
          },
        ] });
      }
      if (url === "/api/v1/files/trash/submit") {
        submits.push(JSON.parse(String(init?.body)) as Record<string, unknown>);
        return jsonResponse(200, {
          uid: "tr-new", folderUid: "shf-cov", rootId: STORAGE_ROOT_ID,
          principal: "usr-bob", originRel: "a.txt", state: "ACTIVE",
        });
      }
      return original?.(input, init) as Promise<Response>;
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "entries");

    byTestId(`files-entry-${winId}-0`).dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true }));
    await until(() => (document.querySelector('[data-testid="files-context-menu"]') as HTMLElement | null)?.hidden === false, "context menu open");
    // The right-clicked entry joined the selection (Finder convention) and
    // the menu lists the row verbs.
    expect(byTestId(`files-write-toolbar-${winId}`).hidden).toBe(false);
    const menuText = (document.querySelector('[data-testid="files-context-menu"]') as HTMLElement).textContent ?? "";
    expect(menuText).toContain(translate("en", "files.menu.delete"));
    expect(menuText).toContain(translate("en", "files.menu.download"));
    // The delete item routes through runDelete — the trash flow: no
    // confirm leg, the sync submit lands (recoverable by default).
    const items = [...document.querySelectorAll<HTMLButtonElement>(".files-context-item")];
    const deleteItem = items.find((b) => b.textContent?.includes(translate("en", "files.menu.delete")));
    deleteItem?.click();
    await until(() => submits.length === 1, "trash submit posted");
    expect(submits[0]).toEqual({ folderUid: "shf-cov", rootId: STORAGE_ROOT_ID, path: "a.txt" });
    // Outside click closes the menu (the listing reload already replaced
    // the pointer path; assert the closed state afterwards).
    await until(() => (document.querySelector('[data-testid="files-context-menu"]') as HTMLElement | null)?.hidden !== false, "menu closed");
    (original as unknown as { mockRestore: () => void });
  });
});

describe("breadcrumb parent navigation", () => {
  it("the parent button navigates one level up and hides at the root", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") return jsonResponse(200, { entries: [], complete: true });
      if (url === "/api/v1/files/preview/capabilities") {
        return jsonResponse(200, { preview: { image: false, text: false, video: false }, thumbnail: { image: false }, limits: { maxPreviewBytes: 1, maxTextSampleBytes: 1, maxThumbnailSourceBytes: 1 }, office: { available: false, formats: [] }, extract: false });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    openFilesWindow(`${STORAGE_ROOT_ID}:vault/docs`);
    const parent = byTestId(`files-parent-${winId}`) as HTMLButtonElement;
    await until(() => parent.hidden === false, "parent visible in subdir");
    parent.click();
    await until(() => byTestId(`files-crumb-${winId}-1`)?.textContent === "vault", "navigated up");
    // The root has no parent: the button goes away.
    byTestId(`files-crumb-${winId}-0`).click();
    await until(() => byTestId(`files-parent-${winId}`).hidden === true, "parent hidden at root");
  });
});

/* --- in-directory instant filter (naslo-btdnk) ---------------------------- */

describe("in-directory instant filter", () => {
  beforeEach(() => {
    resetPreviewCapabilitiesForTest();
  });
  afterEach(() => {
    resetPreviewCapabilitiesForTest();
  });
  const FILTER_ENTRIES = [
    { name: "Report.pdf", isDir: false, size: 3, modTime: "2026-01-01T00:00:00Z", objectToken: "t1" },
    { name: "notes.txt", isDir: false, size: 1, modTime: "2026-01-01T00:00:00Z", objectToken: "t2" },
    { name: ".gitignore", isDir: false, size: 1, modTime: "2026-01-01T00:00:00Z", objectToken: "t3" },
    { name: "vault", isDir: true, size: 0, modTime: "2026-01-01T00:00:00Z" },
  ];

  function routeFilterListing(): void {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") return jsonResponse(200, { entries: FILTER_ENTRIES, complete: true });
      if (url === "/api/v1/files/preview/capabilities") {
        return jsonResponse(200, { preview: { image: false, text: false, video: false }, thumbnail: { image: false }, limits: { maxPreviewBytes: 1, maxTextSampleBytes: 1, maxThumbnailSourceBytes: 1 }, office: { available: false, formats: [] }, extract: false });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
  }

  it("narrows the listing live per keystroke; the count line follows the visible set", async () => {
    routeFilterListing();
    openFilesWindow(`${STORAGE_ROOT_ID}:docs`);
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "entries");

    const input = byTestId(`files-filter-${winId}`) as HTMLInputElement;
    input.value = "report";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    await until(() => byTestId(`files-list-${winId}`).querySelectorAll(".files-row").length === 1, "filtered to one row");
    // The match is case-insensitive on the name (product data stays verbatim).
    expect(byTestId(`files-entry-${winId}-0`).textContent).toContain("Report.pdf");
    // The count line is the visible set's count, not the loaded count.
    expect(byTestId(`files-count-${winId}`).textContent).toBe(
      translate("en", "files.list.count").replace("{count}", "1"),
    );

    // Clearing restores the full VISIBLE listing (the hidden-files switch
    // defaults to off, so .gitignore stays out of the projection — the
    // dotfile's visibility restore is pinned by the hidden-switch test).
    input.value = "";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    await until(() => byTestId(`files-list-${winId}`).querySelectorAll(".files-row").length === 3, "filter cleared");
  });

  it("a filter with no matches renders the honest no-match state, never the empty-directory copy", async () => {
    routeFilterListing();
    openFilesWindow(`${STORAGE_ROOT_ID}:docs`);
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "entries");

    const input = byTestId(`files-filter-${winId}`) as HTMLInputElement;
    input.value = "zzz-nothing";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    await until(() => byTestId(`files-filter-empty-${winId}`).hidden === false, "no-match state");
    expect(byTestId(`files-filter-empty-${winId}`).textContent).toBe(translate("en", "files.list.filter-empty"));
    // The empty-DIRECTORY copy (upload CTA surface) stays hidden: the
    // directory is not empty — the filter just matched nothing.
    expect(byTestId(`files-empty-state-${winId}`).hidden).toBe(true);

    input.value = "";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    await until(() => byTestId(`files-filter-empty-${winId}`).hidden === true, "no-match state cleared");
  });

  it("selection semantics follow the filtered set: select-all picks visible entries only", async () => {
    routeFilterListing();
    openFilesWindow(`${STORAGE_ROOT_ID}:docs`);
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "entries");

    const input = byTestId(`files-filter-${winId}`) as HTMLInputElement;
    input.value = "notes";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    await until(() => byTestId(`files-list-${winId}`).querySelectorAll(".files-row").length === 1, "filtered to notes.txt");

    byTestId(`files-select-all-${winId}`).click();
    await until(() => byTestId(`files-write-selection-count-${winId}`).textContent === translate("en", "files.selection.count").replace("{count}", "1"), "one selected");
    // The filtered-out file never entered the selection map.
    expect(byTestId(`files-write-selection-count-${winId}`).textContent).toBe(
      translate("en", "files.selection.count").replace("{count}", "1"),
    );
    // Only the visible row carries the checked box.
    const checked = byTestId(`files-list-${winId}`).querySelectorAll<HTMLInputElement>("input[data-archive-select]:checked");
    expect(checked).toHaveLength(1);
    expect(checked[0]?.getAttribute("data-archive-path")).toBe("docs/notes.txt");
  });

  it("navigation resets the filter: a fresh directory starts unfiltered", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") {
        const body = JSON.parse(String(init?.body ?? "{}")) as { path?: string };
        const entries = body.path === "docs" ? FILTER_ENTRIES : [
          { name: "docs", isDir: true, size: 0, modTime: "2026-01-01T00:00:00Z" },
        ];
        return jsonResponse(200, { entries, complete: true });
      }
      if (url === "/api/v1/files/preview/capabilities") {
        return jsonResponse(200, { preview: { image: false, text: false, video: false }, thumbnail: { image: false }, limits: { maxPreviewBytes: 1, maxTextSampleBytes: 1, maxThumbnailSourceBytes: 1 }, office: { available: false, formats: [] }, extract: false });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    openFilesWindow(`${STORAGE_ROOT_ID}:`);
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "root entries");

    // Into docs (directory rows keep single-click navigation), then filter.
    byTestId(`files-entry-${winId}-0`).click();
    await until(() => byTestId(`files-entry-${winId}-0`)?.textContent?.includes("Report.pdf") === true, "docs listed");
    const input = byTestId(`files-filter-${winId}`) as HTMLInputElement;
    input.value = "report";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    await until(() => byTestId(`files-list-${winId}`).querySelectorAll(".files-row").length === 1, "filtered to Report.pdf");

    // Back to the root: the stale query must not survive the location
    // change — the new directory renders unfiltered.
    byTestId(`files-crumb-${winId}-0`).click();
    await until(() => byTestId(`files-entry-${winId}-0`)?.textContent?.includes("docs") === true, "root listed unfiltered");
    expect((byTestId(`files-filter-${winId}`) as HTMLInputElement).value).toBe("");
  });
});

/* --- view persistence + hidden-files switch (naslo-btdnk) ------------------ */

describe("view persistence + hidden-files switch", () => {
  beforeEach(() => {
    resetPreviewCapabilitiesForTest();
  });
  afterEach(() => {
    resetPreviewCapabilitiesForTest();
  });
  const PERSIST_ENTRIES = [
    { name: "visible.txt", isDir: false, size: 1, modTime: "2026-01-01T00:00:00Z", objectToken: "t1" },
    { name: ".hidden-file", isDir: false, size: 1, modTime: "2026-01-01T00:00:00Z", objectToken: "t2" },
  ];

  function routePersistListing(): void {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") return jsonResponse(200, { entries: PERSIST_ENTRIES, complete: true });
      if (url === "/api/v1/files/preview/capabilities") {
        return jsonResponse(200, { preview: { image: false, text: false, video: false }, thumbnail: { image: false }, limits: { maxPreviewBytes: 1, maxTextSampleBytes: 1, maxThumbnailSourceBytes: 1 }, office: { available: false, formats: [] }, extract: false });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
  }

  /** The reload simulation: closes the current window and mounts a fresh
   * one on the same resource key (same layout hack as openFilesWindow —
   * jsdom has no layout, so the virtual list needs an explicit viewport
   * height to render real rows). */
  function remountWindow(resourceKey: string): void {
    windowManager.getState().close(winId);
    winId = windowManager.getState().open("files", { resourceKey, allowDuplicate: true }) ?? "";
    const record = windowManager.getState().windows.find((w) => w.id === winId);
    if (record === undefined) throw new Error("record missing");
    root = renderFilesApp(record);
    document.getElementById("app")?.append(root);
    const listEl = root.querySelector<HTMLElement>(`[data-testid="files-list-${winId}"]`);
    if (listEl !== null) {
      Object.defineProperty(listEl, "clientHeight", { configurable: true, value: 300 });
    }
  }

  it("the view mode persists across a reload (naslo.files.viewMode.v1)", async () => {
    routePersistListing();
    openFilesWindow(`${STORAGE_ROOT_ID}:docs`);
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "entries");

    // Default is list; switch to grid and observe the persisted literal.
    expect((byTestId(`files-view-list-${winId}`).getAttribute("aria-pressed")) === "true").toBe(true);
    byTestId(`files-view-grid-${winId}`).click();
    await until(() => byTestId(`files-grid-${winId}`).hidden === false, "grid shown");
    expect(localStorage.getItem("naslo.files.viewMode.v1")).toBe("grid");

    // A fresh window mount (the reload simulation) starts in grid.
    remountWindow(`${STORAGE_ROOT_ID}:docs`);
    await until(() => byTestId(`files-grid-${winId}`).hidden === false, "restored grid shown");
    expect(byTestId(`files-view-grid-${winId}`).getAttribute("aria-pressed")).toBe("true");
    // The card data is the same loaded listing (never a second fetch).
    await until(() => byTestId(`files-grid-entry-${winId}-0`) !== undefined, "grid card");
    expect(byTestId(`files-grid-entry-${winId}-0`).textContent).toContain("visible.txt");

    localStorage.clear();
  });

  it("the hidden-files switch filters dotfiles client-side and persists (naslo.files.showHidden.v1)", async () => {
    routePersistListing();
    openFilesWindow(`${STORAGE_ROOT_ID}:docs`);
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "entries");

    // Default: dotfiles hidden — only the visible file renders.
    const toggle = byTestId(`files-hidden-toggle-${winId}`);
    expect(toggle.getAttribute("aria-pressed")).toBe("false");
    await until(() => byTestId(`files-list-${winId}`).querySelectorAll(".files-row").length === 1, "dotfile hidden by default");
    expect(byTestId(`files-entry-${winId}-0`).textContent).toContain("visible.txt");
    // The loaded count did not change — the filter is a view projection.
    expect(byTestId(`files-count-${winId}`).textContent).toBe(
      translate("en", "files.list.count").replace("{count}", "1"),
    );

    // Toggle on: the dotfile row appears, the literal persists.
    toggle.click();
    await until(() => byTestId(`files-list-${winId}`).querySelectorAll(".files-row").length === 2, "dotfile shown");
    expect(toggle.getAttribute("aria-pressed")).toBe("true");
    expect(localStorage.getItem("naslo.files.showHidden.v1")).toBe("true");
    await until(() => byTestId(`files-entry-${winId}-1`) !== undefined, "second row");
    expect(byTestId(`files-entry-${winId}-1`).textContent).toContain(".hidden-file");

    // The action label flips with the state (visible title carries it).
    expect(toggle.title).toBe(translate("en", "files.hidden.hide.aria"));

    // A fresh mount restores the switch from storage.
    remountWindow(`${STORAGE_ROOT_ID}:docs`);
    await until(() => byTestId(`files-hidden-toggle-${winId}`).getAttribute("aria-pressed") === "true", "switch restored");
    await until(() => byTestId(`files-list-${winId}`).querySelectorAll(".files-row").length === 2, "dotfile restored visible");

    localStorage.clear();
  });

  it("a malformed stored view mode falls back to list (tolerant parse)", () => {
    // Pure-parse pin at the component boundary: viewPrefs owns the
    // tolerance; this assertion documents the default the window uses.
    localStorage.setItem("naslo.files.viewMode.v1", "SPREADSHEET");
    expect(loadViewMode()).toBe("list");
    localStorage.clear();
  });
});

/* --- audio quick pane (naslo-btdnk) ---------------------------------------- */

describe("audio quick pane", () => {
  beforeEach(() => {
    resetPreviewCapabilitiesForTest();
  });
  afterEach(() => {
    resetPreviewCapabilitiesForTest();
  });
  const MINIMAL_CAPS = {
    preview: { image: false, text: false, video: false },
    thumbnail: { image: false },
    limits: { maxPreviewBytes: 1, maxTextSampleBytes: 1, maxThumbnailSourceBytes: 1 },
    office: { available: false, formats: [] },
    extract: false,
  };

  it("opens the pane through the read face and renders an in-window audio player", async () => {
    // jsdom's URL lacks createObjectURL: the pane parks the read face's
    // blob behind one (the recording stub the blob-lifecycle tests use).
    class StubURL extends URL {}
    Object.assign(StubURL, {
      createObjectURL: () => "blob:audio-preview",
      revokeObjectURL: () => undefined,
    });
    vi.stubGlobal("URL", StubURL);
    const reads: Array<Record<string, unknown>> = [];
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") {
        return jsonResponse(200, {
          entries: [
            { name: "track.mp3", isDir: false, size: 42, modTime: "2026-01-01T00:00:00Z", objectToken: "tok-audio" },
          ],
          complete: true,
        });
      }
      if (url === "/api/v1/files/preview/capabilities") return jsonResponse(200, MINIMAL_CAPS);
      if (url === "/api/v1/files/read") {
        reads.push(JSON.parse(String(init?.body ?? "{}")) as Record<string, unknown>);
        return new Response(new Uint8Array([1, 2, 3]), { status: 200, headers: { "Content-Type": "audio/mpeg" } });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    openFilesWindow(`${STORAGE_ROOT_ID}:music`);
    await until(() => byTestId(`files-entry-preview-${winId}-0`) !== undefined, "audio preview entry");
    // The entry affordance is extension-driven: every capability flag is
    // off in this deployment and the eye button still renders (the ticket's
    // letter: the extension IS the audio capability).
    byTestId(`files-entry-preview-${winId}-0`).click();
    await until(() => byTestId(`files-preview-${winId}`).hidden === false, "pane open");
    await until(() => byTestId(`files-preview-audio-${winId}`) !== undefined, "audio element");
    const audio = document.querySelector<HTMLAudioElement>(`[data-testid="files-preview-audio-${winId}"]`);
    expect(audio?.getAttribute("controls")).toBe("controls");
    // The bytes came over the READ face (the preview face refuses audio
    // content with a typed UNSUPPORTED — it would fake a failure for
    // every playable file), with the object token passed through.
    expect(reads).toHaveLength(1);
    expect(reads[0]).toEqual({ rootId: STORAGE_ROOT_ID, path: "music/track.mp3", objectToken: "tok-audio" });

    // Escape still closes the audio pane (the same pane contract).
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", cancelable: true }));
    await until(() => byTestId(`files-preview-${winId}`).hidden === true, "pane closed");
  });

  it("an over-budget audio file is refused in the pane with the client-owned typed code", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") {
        return jsonResponse(200, {
          entries: [
            { name: "concert.flac", isDir: false, size: AUDIO_INLINE_MAX_BYTES + 1, modTime: "2026-01-01T00:00:00Z", objectToken: "tok-big" },
          ],
          complete: true,
        });
      }
      if (url === "/api/v1/files/preview/capabilities") return jsonResponse(200, MINIMAL_CAPS);
      throw new Error(`unexpected fetch ${url}`);
    });
    openFilesWindow(`${STORAGE_ROOT_ID}:music`);
    await until(() => byTestId(`files-entry-preview-${winId}-0`) !== undefined, "preview entry");
    byTestId(`files-entry-preview-${winId}-0`).click();
    await until(() => byTestId(`files-preview-${winId}`).hidden === false, "pane open");
    await until(() => byTestId(`files-preview-error-${winId}`) !== undefined, "pane refusal");
    // The refusal is the CLIENT's own typed answer (budget never a wire
    // code), with the limit filled from the same constant the guard uses.
    const text = byTestId(`files-preview-error-${winId}`).textContent ?? "";
    expect(text).toContain("AUDIO_TOO_LARGE");
    expect(text).toContain(translate("en", "files.preview.audio.tooLarge").replace("{limit}", "100 MiB"));
    // No read was fired: the budget gates BEFORE any byte moves.
    const readCalled = fetchMock.mock.calls.some((c) => String(c[0]) === "/api/v1/files/read");
    expect(readCalled).toBe(false);
  });
});

/* --- image gallery in the quick pane (naslo-btdnk) -------------------------- */

describe("image gallery in the quick pane", () => {
  // The capability report is a MODULE-level cache: without this reset the
  // previous describe's answer (e.g. the audio suite's minimal caps with
  // image:false) is what these windows render with — the entries never
  // grow their preview affordances and the gallery stays empty.
  beforeEach(() => {
    resetPreviewCapabilitiesForTest();
  });
  afterEach(() => {
    resetPreviewCapabilitiesForTest();
  });
  const GALLERY_CAPS = {
    preview: { image: true, text: true, video: false },
    // Thumbnails OFF: rows mint no thumbnail fetches; the pane's preview
    // fetch stays the only image request this suite reasons about.
    thumbnail: { image: false },
    limits: { maxPreviewBytes: 1 << 20, maxTextSampleBytes: 1 << 20, maxThumbnailSourceBytes: 1 << 20 },
    office: { available: false, formats: [] },
    extract: false,
  };
  const GALLERY_ENTRIES = [
    { name: "a.png", isDir: false, size: 5, modTime: "t", objectToken: "tok-a" },
    { name: "notes.txt", isDir: false, size: 2, modTime: "t", objectToken: "tok-n" },
    { name: "b.png", isDir: false, size: 6, modTime: "t", objectToken: "tok-b" },
    { name: "docs", isDir: true, size: 0, modTime: "t" },
    { name: "c.png", isDir: false, size: 7, modTime: "t", objectToken: "tok-c" },
  ];

  function routeGallery(): void {
    class StubURL extends URL {}
    Object.assign(StubURL, {
      createObjectURL: () => "blob:gallery",
      revokeObjectURL: () => undefined,
    });
    vi.stubGlobal("URL", StubURL);
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") return jsonResponse(200, { entries: GALLERY_ENTRIES, complete: true });
      if (url === "/api/v1/files/preview/capabilities") return jsonResponse(200, GALLERY_CAPS);
      if (url === "/api/v1/files/preview") {
        return new Response(new Uint8Array([1, 2, 3]), { status: 200, headers: { "Content-Type": "image/png" } });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
  }

  async function openPaneOn(name: string): Promise<void> {
    const idx = GALLERY_ENTRIES.findIndex((e) => e.name === name);
    byTestId(`files-entry-preview-${winId}-${String(idx)}`).click();
    await until(() => byTestId(`files-preview-${winId}`).hidden === false, "pane open");
    await until(() => byTestId(`files-preview-stage-${winId}`) !== undefined, "stage mounted");
    await until(() => (byTestId(`files-preview-name-${winId}`).textContent ?? "") === name, "pane title");
  }

  it("navigates the image siblings of the visible set: buttons, n/N indicator, end dead-ends", async () => {
    routeGallery();
    openFilesWindow(`${STORAGE_ROOT_ID}:pics`);
    await until(() => byTestId(`files-entry-preview-${winId}-0`) !== undefined, "entries");
    await openPaneOn("b.png");

    // The gallery counts IMAGE entries only (notes.txt and docs are out),
    // in listing order: a.png, b.png, c.png — b.png sits at 2 / 3.
    expect(byTestId(`files-preview-gallery-pos-${winId}`).textContent).toBe("2 / 3");
    expect((byTestId(`files-preview-gallery-prev-${winId}`) as HTMLButtonElement).disabled).toBe(false);
    expect((byTestId(`files-preview-gallery-next-${winId}`) as HTMLButtonElement).disabled).toBe(false);

    byTestId(`files-preview-gallery-next-${winId}`).click();
    await until(() => (byTestId(`files-preview-name-${winId}`).textContent ?? "") === "c.png", "next image");
    expect(byTestId(`files-preview-gallery-pos-${winId}`).textContent).toBe("3 / 3");
    // The tail is an honest dead end: no fabricated wrap-around.
    expect((byTestId(`files-preview-gallery-next-${winId}`) as HTMLButtonElement).disabled).toBe(true);

    byTestId(`files-preview-gallery-prev-${winId}`).click();
    await until(() => (byTestId(`files-preview-name-${winId}`).textContent ?? "") === "b.png", "previous image");
    expect(byTestId(`files-preview-gallery-pos-${winId}`).textContent).toBe("2 / 3");

    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", cancelable: true }));
    await until(() => byTestId(`files-preview-${winId}`).hidden === true, "pane closed");
    // The gallery chrome goes away with the pane's preview state.
    expect(byTestId(`files-preview-gallery-${winId}`).hidden).toBe(true);
  });

  it("ArrowLeft/ArrowRight flip the gallery while the pane is open; a single image has no gallery", async () => {
    routeGallery();
    openFilesWindow(`${STORAGE_ROOT_ID}:pics`);
    await until(() => byTestId(`files-entry-preview-${winId}-0`) !== undefined, "entries");
    await openPaneOn("a.png");

    expect(byTestId(`files-preview-gallery-pos-${winId}`).textContent).toBe("1 / 3");
    // Head dead-end on the left.
    expect((byTestId(`files-preview-gallery-prev-${winId}`) as HTMLButtonElement).disabled).toBe(true);
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowLeft", cancelable: true }));
    await until(() => (byTestId(`files-preview-name-${winId}`).textContent ?? "") === "a.png", "left at head is a no-op");
    expect(byTestId(`files-preview-gallery-pos-${winId}`).textContent).toBe("1 / 3");

    document.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowRight", cancelable: true }));
    await until(() => (byTestId(`files-preview-name-${winId}`).textContent ?? "") === "b.png", "right moves to b.png");
    expect(byTestId(`files-preview-gallery-pos-${winId}`).textContent).toBe("2 / 3");

    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", cancelable: true }));
    await until(() => byTestId(`files-preview-${winId}`).hidden === true, "pane closed");
    // With no pane open the arrows are nobody's: nothing re-opens a pane.
    const ev = new KeyboardEvent("keydown", { key: "ArrowRight", cancelable: true });
    document.dispatchEvent(ev);
    expect(ev.defaultPrevented).toBe(false);
    expect(byTestId(`files-preview-${winId}`).hidden).toBe(true);

    // Single-image directory: no gallery chrome at all (nothing to walk).
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") {
        return jsonResponse(200, { entries: [GALLERY_ENTRIES[0]], complete: true });
      }
      if (url === "/api/v1/files/preview/capabilities") return jsonResponse(200, GALLERY_CAPS);
      if (url === "/api/v1/files/preview") {
        return new Response(new Uint8Array([1]), { status: 200, headers: { "Content-Type": "image/png" } });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    openFilesWindow(`${STORAGE_ROOT_ID}:solo`);
    await until(() => byTestId(`files-entry-preview-${winId}-0`) !== undefined, "solo entries");
    byTestId(`files-entry-preview-${winId}-0`).click();
    await until(() => byTestId(`files-preview-stage-${winId}`) !== undefined, "solo stage");
    expect(byTestId(`files-preview-gallery-${winId}`).hidden).toBe(true);
  });

  it("the stage renders the image with the object URL; zoom state is per-pane (fresh mount resets)", async () => {
    routeGallery();
    openFilesWindow(`${STORAGE_ROOT_ID}:pics`);
    await until(() => byTestId(`files-entry-preview-${winId}-0`) !== undefined, "entries");
    await openPaneOn("b.png");
    const img = document.querySelector<HTMLImageElement>(`[data-testid="files-preview-img-${winId}"]`);
    expect(img?.src).toBe("blob:gallery");
    expect(img?.alt).toBe("b.png");

    // Zoom in twice (wheel), then navigate: the next pane render mounts a
    // FRESH stage — the zoom reset is the open-time state, never inherited.
    const stage = byTestId(`files-preview-stage-${winId}`);
    stage.dispatchEvent(new WheelEvent("wheel", { deltaY: -1, cancelable: true, bubbles: true }));
    stage.dispatchEvent(new WheelEvent("wheel", { deltaY: -1, cancelable: true, bubbles: true }));
    // The wheel zoom landed on THIS pane's image (1 → 1.25 → 1.5).
    const zoomedImg = document.querySelector<HTMLImageElement>(`[data-testid="files-preview-img-${winId}"]`);
    expect(zoomedImg?.style.transform).toContain("scale(1.5)");
    byTestId(`files-preview-gallery-next-${winId}`).click();
    await until(() => (byTestId(`files-preview-name-${winId}`).textContent ?? "") === "c.png", "moved to c.png");
    // The neighbor pane mounts a FRESH stage once its own fetch lands.
    await until(() => document.querySelector(`[data-testid="files-preview-img-${winId}"]`) !== null, "next stage mounted");
    const nextImg = document.querySelector<HTMLImageElement>(`[data-testid="files-preview-img-${winId}"]`);
    expect(nextImg?.alt).toBe("c.png");
    // The zoom did not cross the navigation: a fresh mount has never
    // interacted, so its transform is untouched.
    expect(nextImg?.style.transform).toBe("");
  });
});

/* --- listing sort (naslo-nub6p) ------------------------------------------- */

describe("listing sort", () => {
  it("the default request stays byte-identical (no sort/order keys); a non-default key rides page 1 and its continuation with the key-value echo", async () => {
    // size 键第 1 页:60 条(窗口未到尾不自动续页),nextCursorValue=42。
    const mk = (n: number, prefix: string): FileListResult["entries"] =>
      Array.from({ length: n }, (_, i) => ({
        name: `${prefix}-${String(i)}.txt`,
        isDir: false,
        size: n - i,
        modTime: "2026-01-01T00:00:00Z",
        objectToken: `t-${prefix}-${String(i)}`,
      }));
    routeList({
      "docs|": {
        entries: mk(60, "s"),
        nextCursor: "cur-1",
        nextCursorValue: 42,
        complete: false,
      },
      "docs|cur-1": {
        entries: [{ name: "z-last.txt", isDir: false, size: 1, modTime: "2026-01-01T00:00:00Z", objectToken: "t2" }],
        complete: true,
      },
    });
    openFilesWindow(`${STORAGE_ROOT_ID}:docs`);
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "first page");
    // 缺省请求逐字节兼容:请求体不得出现 sort/order 键。
    expect(listCalls().length).toBeGreaterThanOrEqual(1);
    expect(listCalls()[0]).toEqual({ rootId: STORAGE_ROOT_ID, path: "docs" });
    expect(listCalls().every((b) => b["sort"] === undefined && b["order"] === undefined)).toBe(true);

    // 切到 size:回第 1 页重列,sort 随行(order 缺省省略)。
    const select = byTestId(`files-sort-key-${winId}`) as HTMLSelectElement;
    select.value = "size";
    select.dispatchEvent(new Event("change", { bubbles: true }));
    await until(() => listCalls().some((b) => b["sort"] === "size"), "size page 1");
    const sizePage1 = listCalls().find((b) => b["sort"] === "size" && b["cursor"] === undefined);
    expect(sizePage1).toEqual({ rootId: STORAGE_ROOT_ID, path: "docs", sort: "size" });
    // 续页三件套逐字回传:cursor + sort + afterValue(键值 42 是服务端签发
    // 的锚一半;虚拟窗口滚到已装载尾部触发续页,与既有分页测试同一手势)。
    const listEl = byTestId(`files-list-${winId}`);
    listEl.scrollTop = 60 * FILE_ROW_HEIGHT_PX - 300;
    listEl.dispatchEvent(new Event("scroll"));
    await until(() => listCalls().some((b) => b["cursor"] === "cur-1" && b["sort"] === "size"), "size continuation");
    expect(listCalls()).toContainEqual({
      rootId: STORAGE_ROOT_ID,
      path: "docs",
      sort: "size",
      cursor: "cur-1",
      afterValue: 42,
    });
  });

  it("the direction toggle flips the order word, refetches page 1, and persists both fields; a fresh window inherits the persisted sort", async () => {
    routeList({
      "docs|": {
        entries: [{ name: "a.txt", isDir: false, size: 3, modTime: "2026-01-01T00:00:00Z", objectToken: "t1" }],
        complete: true,
      },
      "persisted|": {
        entries: [{ name: "b.txt", isDir: false, size: 2, modTime: "2026-01-01T00:00:00Z", objectToken: "t9" }],
        complete: true,
      },
    });
    openFilesWindow(`${STORAGE_ROOT_ID}:docs`);
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "first page");

    const dirBtn = byTestId(`files-sort-dir-${winId}`);
    // 状态词与 aria 随方向翻转(初始 asc)。
    expect(dirBtn.textContent).toBe(translate("en", "files.sort.dir.asc"));
    expect(dirBtn.getAttribute("aria-pressed")).toBe("false");
    // 键 + 方向一次落位:选 mtime 再点方向(先选键,再翻方向)。
    const select = byTestId(`files-sort-key-${winId}`) as HTMLSelectElement;
    select.value = "mtime";
    select.dispatchEvent(new Event("change", { bubbles: true }));
    await until(() => listCalls().some((b) => b["sort"] === "mtime"), "mtime page 1");
    dirBtn.click();
    await until(() => listCalls().some((b) => b["order"] === "desc"), "desc page 1");
    // 回第 1 页:方向变更的请求不带 cursor。
    const descCall = listCalls().find((b) => b["order"] === "desc");
    expect(descCall).toEqual({ rootId: STORAGE_ROOT_ID, path: "docs", sort: "mtime", order: "desc" });
    // 持久化:两个词都进版本化键,方向按钮状态词翻转。
    expect(localStorage.getItem("naslo.files.sort.v1")).toBe(JSON.stringify({ key: "mtime", order: "desc" }));
    expect(byTestId(`files-sort-dir-${winId}`).textContent).toBe(translate("en", "files.sort.dir.desc"));
    expect(byTestId(`files-sort-dir-${winId}`).getAttribute("aria-pressed")).toBe("true");

    // 新窗口继承持久化排序:首请求带 sort+order。
    const before = listCalls().length;
    openFilesWindow(`${STORAGE_ROOT_ID}:persisted`);
    await until(() => listCalls().length > before, "fresh window listing");
    const first = listCalls()[before];
    expect(first).toEqual({ rootId: STORAGE_ROOT_ID, path: "persisted", sort: "mtime", order: "desc" });
    // 控件初始状态投影持久化值(选择与方向词)。
    expect((byTestId(`files-sort-key-${winId}`) as HTMLSelectElement).value).toBe("mtime");
    expect(byTestId(`files-sort-dir-${winId}`).getAttribute("aria-pressed")).toBe("true");
  });

  it("a stored malformed payload degrades to the default and the request stays pre-sort byte-identical", async () => {
    localStorage.setItem("naslo.files.sort.v1", "not-json{");
    routeList({
      "docs|": { entries: [{ name: "a.txt", isDir: false, size: 3, modTime: "2026-01-01T00:00:00Z", objectToken: "t1" }], complete: true },
    });
    openFilesWindow(`${STORAGE_ROOT_ID}:docs`);
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "first page");
    expect(listCalls()[0]).toEqual({ rootId: STORAGE_ROOT_ID, path: "docs" });
  });
});

// ---------------------------------------------------------------------------
// 35lga 裁决票 C(web 收口):删除默认语义=回收站流(DSM/QTS 惯例——删除
// 默认进回收站,永久删是显式次要动词)。单选(含右键目录,naslo-7wqby 的
// 目录裁决)走同步 submit,多选走批动词 files.trash.batch(票 B 的
// Operation 接线复用:202 已接纳行观察、响应丢失呈 uncertain 行);
// 「永久删除」降级次级动词,confirm.ts strong 档逐字重 typing
// (runTrashPurge 样板)是它的唯一门;显式「移入回收站」动词随翻转并入
// 删除——回收站不再是「另一动词」。入口全角色(票 A 的解析面解锁)。
describe("delete default = trash flow, permanent delete is the strong secondary verb (naslo-s4qkq)", () => {
  const SINGLE_ENTRY = { name: "notes.txt", isDir: false, size: 12, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-notes" };
  const MULTI_ENTRIES = [
    { name: "a.txt", isDir: false, size: 1, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-a" },
    { name: "b.txt", isDir: false, size: 2, modTime: "2026-10-05T01:00:00Z", objectToken: "tok-b" },
  ];
  const DIR_ENTRY = { name: "docs", isDir: true, size: 0, modTime: "2026-10-05T01:00:00Z" };
  const FOLDER_BODY = {
    folders: [
      {
        uid: "shf-cov", rootUid: STORAGE_ROOT_ID, name: "docs", path: "",
        readOnly: false, protocolHidden: false, uiHidden: false,
        entityVersion: 1,
        createdAt: "2026-10-05T08:00:00.000000000Z",
        updatedAt: "2026-10-05T08:00:00.000000000Z",
      },
    ],
  };
  const TRASH_ROW = {
    uid: "tr-new", folderUid: "shf-cov", rootId: STORAGE_ROOT_ID,
    principal: "usr-bob", originRel: "notes.txt", state: "ACTIVE",
  };

  /** Routes the listing + both trash faces (folders resolution + sync
   * submit); the batch verb and the destructive faces answer through the
   * per-test overrides' `original` tail. */
  function routeFlip(entries: unknown[]): void {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/files/roots") return jsonResponse(200, ROOTS_BODY);
      if (url === "/api/v1/files/list") return jsonResponse(200, { entries, complete: true });
      if (url === "/api/v1/files/trash/folders?rootId=spc-main") return jsonResponse(200, FOLDER_BODY);
      if (url === "/api/v1/files/trash/submit") return jsonResponse(200, TRASH_ROW);
      throw new Error(`unexpected fetch ${url}`);
    });
  }

  async function selectIndexes(indexes: number[]): Promise<void> {
    for (const index of indexes) {
      const checkbox = byTestId(`files-archive-select-${winId}-${index}`) as HTMLInputElement;
      checkbox.checked = true;
      checkbox.dispatchEvent(new Event("change", { bubbles: true }));
    }
  }

  function submitPosts(url: string): Array<Record<string, unknown>> {
    return calls()
      .filter((c) => c.url === url)
      .map((c) => JSON.parse(String(c.init.body)) as Record<string, unknown>);
  }

  function menuItems(): HTMLButtonElement[] {
    return [...document.querySelectorAll<HTMLButtonElement>(".files-context-item")];
  }

  async function openMenu(): Promise<void> {
    byTestId(`files-entry-${winId}-0`).dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true }));
    await until(() => (document.querySelector('[data-testid="files-context-menu"]') as HTMLElement | null)?.hidden === false, "context menu open");
  }

  it("default delete (write bar) moves a single selected entry into the trash — no confirm leg, USER role", async () => {
    sessionStore.getState().setRole("USER");
    routeFlip([SINGLE_ENTRY]);
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    await selectIndexes([0]);
    (byTestId(`files-delete-${winId}`) as HTMLButtonElement).click();
    // 默认删除是可恢复动词:无 confirm 腿,submit 直接落。
    await until(() => submitPosts("/api/v1/files/trash/submit").length === 1, "trash submit request");
    expect(submitPosts("/api/v1/files/trash/submit")[0]).toEqual({ folderUid: "shf-cov", rootId: STORAGE_ROOT_ID, path: "notes.txt" });
    expect(calls().some((c) => c.url === "/api/v1/files/trash/folders?rootId=spc-main")).toBe(true);
    expect(document.querySelector("[data-testid='confirm-dialog']")).toBeNull();
    await until(() => calls().filter((c) => c.url === "/api/v1/files/list").length >= 2, "relist after submit");
    const status = byTestId(`files-write-status-${winId}`);
    expect(status.textContent).toContain(translate("en", "files.write.status.done").replace("{verb}", translate("en", "files.write.delete")));
    sessionStore.getState().reset();
  }, 15000);

  it("default delete (write bar) moves a single selected entry into the trash — ADMIN role, same face", async () => {
    sessionStore.getState().setRole("ADMIN");
    routeFlip([SINGLE_ENTRY]);
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    await selectIndexes([0]);
    (byTestId(`files-delete-${winId}`) as HTMLButtonElement).click();
    await until(() => submitPosts("/api/v1/files/trash/submit").length === 1, "trash submit request");
    expect(submitPosts("/api/v1/files/trash/submit")[0]).toEqual({ folderUid: "shf-cov", rootId: STORAGE_ROOT_ID, path: "notes.txt" });
    expect(document.querySelector("[data-testid='confirm-dialog']")).toBeNull();
    sessionStore.getState().reset();
  }, 15000);

  it("default delete rides the trash batch Operation verb for a multi-select — ADMIN role", async () => {
    sessionStore.getState().setRole("ADMIN");
    let operationPolls = 0;
    routeFlip(MULTI_ENTRIES);
    const original = fetchMock.getMockImplementation();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/trash/batch") {
        return jsonResponse(202, {
          uid: "op-trash-1", kind: "files.trash.batch", target: "files/trash/batch",
          state: "queued", danger: "NORMAL", confirm: "NOT_REQUIRED",
        });
      }
      if (url === "/api/v1/operations/op-trash-1") {
        operationPolls += 1;
        return jsonResponse(200, {
          uid: "op-trash-1", kind: "files.trash.batch", target: "files/trash/batch",
          state: operationPolls > 1 ? "succeeded" : "running", danger: "NORMAL", confirm: "NOT_REQUIRED",
        });
      }
      return original?.(input, init) as Promise<Response>;
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    await selectIndexes([0, 1]);
    (byTestId(`files-delete-${winId}`) as HTMLButtonElement).click();
    await until(() => calls().filter((c) => c.url === "/api/v1/files/trash/batch").length === 1, "trash batch submission");
    const batchCall = calls().find((c) => c.url === "/api/v1/files/trash/batch");
    if (batchCall === undefined) throw new Error("trash batch call missing");
    const headers = (batchCall.init.headers ?? {}) as Record<string, string>;
    expect(JSON.parse(String(batchCall.init.body))).toEqual({
      folderUid: "shf-cov",
      rootId: STORAGE_ROOT_ID,
      items: [{ path: "a.txt" }, { path: "b.txt" }],
    });
    expect(headers["Idempotency-Key"] ?? "").not.toBe("");
    // 票 B 接线复用:Operation 观察到终态,永不伪装完成。
    await until(() => operationPolls >= 2, "operation observation");
    expect(calls().some((c) => c.url === "/api/v1/files/batch")).toBe(false);
    expect(document.querySelector("[data-testid='confirm-dialog']")).toBeNull();
    const status = byTestId(`files-write-status-${winId}`);
    expect(status.textContent).toContain(translate("en", "files.write.status.done").replace("{verb}", translate("en", "files.write.delete")));
    sessionStore.getState().reset();
  }, 15000);

  it("default delete rides the trash batch Operation verb for a multi-select — USER role", async () => {
    sessionStore.getState().setRole("USER");
    routeFlip(MULTI_ENTRIES);
    const original = fetchMock.getMockImplementation();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/trash/batch") {
        return jsonResponse(202, {
          uid: "op-trash-1", kind: "files.trash.batch", target: "files/trash/batch",
          state: "queued", danger: "NORMAL", confirm: "NOT_REQUIRED",
        });
      }
      if (url === "/api/v1/operations/op-trash-1") {
        return jsonResponse(200, {
          uid: "op-trash-1", kind: "files.trash.batch", target: "files/trash/batch",
          state: "succeeded", danger: "NORMAL", confirm: "NOT_REQUIRED",
        });
      }
      return original?.(input, init) as Promise<Response>;
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    await selectIndexes([0, 1]);
    (byTestId(`files-delete-${winId}`) as HTMLButtonElement).click();
    await until(() => calls().filter((c) => c.url === "/api/v1/files/trash/batch").length === 1, "trash batch submission");
    expect(calls().some((c) => c.url === "/api/v1/files/batch")).toBe(false);
    sessionStore.getState().reset();
  }, 15000);

  it("permanent delete is the strong-tier secondary verb: the typed name gates the destructive submit (USER role)", async () => {
    sessionStore.getState().setRole("USER");
    routeFlip([SINGLE_ENTRY]);
    const deletes: Array<Record<string, unknown>> = [];
    const original = fetchMock.getMockImplementation();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/delete") {
        deletes.push(JSON.parse(String(init?.body)) as Record<string, unknown>);
        return jsonResponse(200, { rootId: STORAGE_ROOT_ID, path: "notes.txt", isDir: false, size: 0 });
      }
      return original?.(input, init) as Promise<Response>;
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    await selectIndexes([0]);
    (byTestId(`files-delete-forever-${winId}`) as HTMLButtonElement).click();
    // strong 档:对象名逐字重 typing(runTrashPurge 样板)。
    await until(() => document.querySelector("[data-testid='confirm-dialog']") !== null, "strong confirm dialog");
    expect(byTestId("confirm-resource-name").textContent).toBe("notes.txt");
    const input = byTestId("confirm-input") as HTMLInputElement;
    const ok = byTestId("confirm-ok") as HTMLButtonElement;
    expect(ok.disabled).toBe(true);
    input.value = "notes.txt2";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    expect(ok.disabled).toBe(true);
    expect(deletes.length).toBe(0);
    input.value = "notes.txt";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    expect(ok.disabled).toBe(false);
    ok.click();
    await until(() => deletes.length === 1, "permanent delete request");
    expect(deletes[0]).toEqual({ rootId: STORAGE_ROOT_ID, path: "notes.txt", objectToken: "tok-notes" });
    await until(() => calls().filter((c) => c.url === "/api/v1/files/list").length >= 2, "relist after delete");
    sessionStore.getState().reset();
  }, 15000);

  it("permanent delete is the strong-tier secondary verb: the typed name gates the destructive submit (ADMIN role)", async () => {
    sessionStore.getState().setRole("ADMIN");
    routeFlip([SINGLE_ENTRY]);
    const deletes: Array<Record<string, unknown>> = [];
    const original = fetchMock.getMockImplementation();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/delete") {
        deletes.push(JSON.parse(String(init?.body)) as Record<string, unknown>);
        return jsonResponse(200, { rootId: STORAGE_ROOT_ID, path: "notes.txt", isDir: false, size: 0 });
      }
      return original?.(input, init) as Promise<Response>;
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    await selectIndexes([0]);
    (byTestId(`files-delete-forever-${winId}`) as HTMLButtonElement).click();
    await until(() => document.querySelector("[data-testid='confirm-dialog']") !== null, "strong confirm dialog");
    const input = byTestId("confirm-input") as HTMLInputElement;
    input.value = "notes.txt";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    byTestId("confirm-ok").click();
    await until(() => deletes.length === 1, "permanent delete request");
    sessionStore.getState().reset();
  }, 15000);

  it("permanent delete for a multi-select: the strong gate is the product word, the DANGEROUS batch parks until confirmed", async () => {
    routeFlip(MULTI_ENTRIES);
    const batchPosts: Array<{ body: Record<string, unknown>; key: string }> = [];
    let operationPolls = 0;
    const original = fetchMock.getMockImplementation();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/batch") {
        const headers = (init?.headers ?? {}) as Record<string, string>;
        batchPosts.push({ body: JSON.parse(String(init?.body)) as Record<string, unknown>, key: headers["Idempotency-Key"] ?? "" });
        return jsonResponse(202, {
          uid: "op-del-1", kind: "files.delete", target: "files/batch/fbatch-1",
          state: "queued", danger: "DANGEROUS", confirm: "PENDING",
          progressDone: 0, progressTotal: 0, createdAt: "2026-10-05T01:00:00.000000000Z", updatedAt: "2026-10-05T01:00:00.000000000Z",
        });
      }
      if (url === "/api/v1/operations/op-del-1/confirm") {
        return jsonResponse(200, {
          uid: "op-del-1", kind: "files.delete", target: "files/batch/fbatch-1",
          state: "queued", danger: "DANGEROUS", confirm: "CONFIRMED",
          progressDone: 0, progressTotal: 0, createdAt: "2026-10-05T01:00:00.000000000Z", updatedAt: "2026-10-05T01:00:00.000000000Z",
        });
      }
      if (url === "/api/v1/operations/op-del-1") {
        operationPolls += 1;
        const state = operationPolls > 1 ? "succeeded" : "running";
        return jsonResponse(200, {
          uid: "op-del-1", kind: "files.delete", target: "files/batch/fbatch-1",
          state, danger: "DANGEROUS", confirm: "CONFIRMED",
          progressDone: state === "succeeded" ? 2 : 1, progressTotal: 2,
          createdAt: "2026-10-05T01:00:00.000000000Z", updatedAt: "2026-10-05T01:00:00.000000000Z",
        });
      }
      return original?.(input, init) as Promise<Response>;
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    await selectIndexes([0, 1]);
    (byTestId(`files-delete-forever-${winId}`) as HTMLButtonElement).click();
    await until(() => document.querySelector("[data-testid='confirm-dialog']") !== null, "strong confirm dialog");
    // 多选无单一对象名可输——沿用清空回收站的产品词 naslo。
    expect(byTestId("confirm-message").textContent).toContain("2");
    const input = byTestId("confirm-input") as HTMLInputElement;
    input.value = "naslo";
    input.dispatchEvent(new Event("input", { bubbles: true }));
    byTestId("confirm-ok").click();
    await until(() => batchPosts.length === 1, "batch submission");
    expect(batchPosts[0]?.body).toEqual({
      kind: "files.delete", rootId: STORAGE_ROOT_ID,
      items: [{ src: "a.txt" }, { src: "b.txt" }],
    });
    expect(batchPosts[0]?.key).not.toBe("");
    // DANGEROUS 行先确认再观察——接纳本身从不执行。
    await until(() => calls().some((c) => c.url === "/api/v1/operations/op-del-1/confirm"), "confirm act");
    await until(() => operationPolls >= 2, "operation observation");
    const status = byTestId(`files-write-status-${winId}`);
    expect(status.textContent).toContain(translate("en", "files.write.status.done").replace("{verb}", translate("en", "files.write.deleteForever")));
    sessionStore.getState().reset();
  }, 15000);

  it("the menu delete verb routes a right-clicked directory into the trash; the permanent verb stays selection-driven", async () => {
    routeFlip([DIR_ENTRY]);
    const original = fetchMock.getMockImplementation();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/trash/submit") {
        return jsonResponse(200, { ...TRASH_ROW, originRel: "docs" });
      }
      return original?.(input, init) as Promise<Response>;
    });
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    await openMenu();
    const deleteItem = menuItems().find((b) => b.textContent?.includes(translate("en", "files.menu.delete")));
    if (deleteItem === undefined) throw new Error("delete menu item missing");
    const foreverItem = menuItems().find((b) => b.textContent?.includes(translate("en", "files.menu.deleteForever")));
    if (foreverItem === undefined) throw new Error("permanent delete menu item missing");
    // 目录无 token 选择模型装不下它:删除以右键目录为目标(票 B 裁决),
    // 永久删保持选择集驱动(禁用)。
    expect(deleteItem.disabled).toBe(false);
    expect(foreverItem.disabled).toBe(true);
    deleteItem.click();
    await until(() => submitPosts("/api/v1/files/trash/submit").length === 1, "directory trash submit");
    expect(submitPosts("/api/v1/files/trash/submit")[0]).toEqual({ folderUid: "shf-cov", rootId: STORAGE_ROOT_ID, path: "docs" });
    await until(() => calls().filter((c) => c.url === "/api/v1/files/list").length >= 2, "relist after submit");
    sessionStore.getState().reset();
  }, 15000);

  it("the verb set collapses: the explicit move-to-trash verb is gone, delete and the strong permanent verb remain", async () => {
    routeFlip([SINGLE_ENTRY]);
    openFilesWindow();
    await until(() => byTestId(`files-entry-${winId}-0`) !== undefined, "listing");
    // write bar:显式回收站动词消失,删除与永久删除并存。
    expect(document.querySelector(`[data-testid^="files-trash-submit-"]`)).toBeNull();
    expect(byTestId(`files-delete-${winId}`)).toBeDefined();
    expect(byTestId(`files-delete-forever-${winId}`)).toBeDefined();
    // 右键菜单:回收站不再是「另一动词」;删除 + 永久删除(danger)在册。
    await openMenu();
    const items = menuItems();
    // 旧「移入回收站」独立动词词面不得存在(35lga 票 C 翻转后的负向回归腿)。
    expect(items.some((b) => b.textContent?.includes("Move to trash"))).toBe(false);
    expect(items.some((b) => b.textContent?.includes(translate("en", "files.menu.delete")))).toBe(true);
    expect(items.some((b) => b.textContent?.includes(translate("en", "files.menu.deleteForever")))).toBe(true);
    // 默认删除不再是 danger 着色(可恢复);永久删是(破坏性)。
    const deleteItem = items.find((b) => b.textContent?.includes(translate("en", "files.menu.delete")));
    const foreverItem = items.find((b) => b.textContent?.includes(translate("en", "files.menu.deleteForever")));
    expect(deleteItem?.classList.contains("files-context-item-danger")).toBe(false);
    expect(foreverItem?.classList.contains("files-context-item-danger")).toBe(true);
  }, 15000);
});

// ---------------------------------------------------------------------------
// naslo-398yo: the remaining upload entries — folder picking (webkitdirectory)
// through the SAME mkdir-first tree pipeline as external drops, and clipboard
// file paste into the existing upload queue. Row-to-row drag stays a MOVE and
// is deliberately not driven from either entry.
describe("folder picker and clipboard paste uploads (naslo-398yo)", () => {
  function pickedFile(name: string, relPath: string): File {
    const file = new File([new TextEncoder().encode("bytes") as unknown as BlobPart], name);
    Object.defineProperty(file, "webkitRelativePath", { configurable: true, value: relPath });
    return file;
  }

  function setPickerFiles(input: HTMLInputElement, files: File[]): void {
    Object.defineProperty(input, "files", { configurable: true, value: files });
    input.dispatchEvent(new Event("change", { bubbles: true }));
  }

  function pasteEvent(files: File[]): Event {
    const ev = new Event("paste", { bubbles: true, cancelable: true });
    Object.defineProperty(ev, "clipboardData", {
      configurable: true,
      value: {
        files,
        items: files.map((file) => ({ kind: "file", getAsFile: () => file })),
      },
    });
    return ev;
  }

  it("offers the folder entry as a webkitdirectory input beside the flat upload", async () => {
    routeList({ "|": { entries: [], complete: true } });
    openFilesWindow();
    await until(() => byTestId(`files-empty-${winId}`).hidden === false, "empty state");
    const folderBtn = byTestId(`files-upload-folder-${winId}`) as HTMLButtonElement;
    expect(folderBtn.textContent).toBe(translate("en", "files.upload.folder.button"));
    const folderInput = byTestId(`files-upload-folder-input-${winId}`) as HTMLInputElement;
    expect(folderInput.hidden).toBe(true);
    expect(folderInput.hasAttribute("webkitdirectory")).toBe(true);
    expect(folderInput.multiple).toBe(true);
  });

  it("expands a picked folder into relative paths, mkdirs parents first, then enqueues every file", async () => {
    const tusCalls = stubTusXHR((request) => {
      if (request.method === "POST") return { status: 201, headers: { Location: "/api/v1/uploads/u-folder" } };
      if (request.method === "PATCH") return { status: 204, headers: { "Upload-Offset": "5" } };
      return null;
    });
    const mkdirPosts: Array<Record<string, unknown>> = [];
    routeList({ "|": { entries: [], complete: true } });
    const original = fetchMock.getMockImplementation();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/files/mkdir") {
        const body = JSON.parse(String(init?.body)) as Record<string, unknown>;
        mkdirPosts.push(body);
        return jsonResponse(200, { rootId: STORAGE_ROOT_ID, path: String(body["path"]), isDir: true, size: 0 });
      }
      return original?.(input, init) as Promise<Response>;
    });
    openFilesWindow();
    await until(() => byTestId(`files-empty-${winId}`).hidden === false, "empty state");
    const folderInput = byTestId(`files-upload-folder-input-${winId}`) as HTMLInputElement;
    setPickerFiles(folderInput, [
      pickedFile("a.txt", "trips/day1/a.txt"),
      pickedFile("b.txt", "trips/b.txt"),
    ]);
    // mkdir-first, parents before children (the drop pipeline's timing).
    await until(() => mkdirPosts.length === 2, "two mkdir levels");
    expect(mkdirPosts.map((p) => p["path"])).toEqual(["trips", "trips/day1"]);
    await until(() => transferStore.getState().list().filter((r) => r.kind === "upload").length === 2, "queued uploads");
    const names = transferStore.getState().list().map((r) => r.fileName).sort();
    expect(names).toEqual(["trips/b.txt", "trips/day1/a.txt"]);
    const paths = transferStore.getState().list().map((r) => r.path).sort();
    expect(paths).toEqual(["/trips/b.txt", "/trips/day1/a.txt"]);
    // The tus creation carries the same nested destination path
    // (Upload-Metadata is base64 key/value fields; header names are
    // compared case-insensitively — the tus client owns their casing).
    await until(() => tusCalls.filter((c) => c.method === "POST").length === 2, "two tus creations");
    const metas = tusCalls.filter((c) => c.method === "POST").map((c) => {
      const key = Object.keys(c.headers).find((h) => h.toLowerCase() === "upload-metadata");
      return key === undefined ? "" : (c.headers[key] ?? "");
    });
    expect(metas.some((m) => m.includes("path " + btoa("trips/day1/a.txt")))).toBe(true);
  });

  it("pastes clipboard files into the same upload queue, and leaves a text-only paste alone", async () => {
    stubTusXHR((request) => {
      if (request.method === "POST") return { status: 201, headers: { Location: "/api/v1/uploads/u-paste" } };
      if (request.method === "PATCH") return { status: 204, headers: { "Upload-Offset": "5" } };
      return null;
    });
    routeList({ "|": { entries: [], complete: true } });
    openFilesWindow();
    await until(() => byTestId(`files-empty-${winId}`).hidden === false, "empty state");
    windowManager.getState().focus(winId);
    document.dispatchEvent(pasteEvent([new File(["x"], "shot.png")]));
    await until(() => transferStore.getState().list().some((r) => r.fileName === "shot.png"), "pasted upload queued");
    expect(transferStore.getState().list().find((r) => r.fileName === "shot.png")?.path).toBe("/shot.png");
    // A text-only clipboard paste is not an upload and stays unclaimed.
    const textPaste = new Event("paste", { bubbles: true, cancelable: true });
    Object.defineProperty(textPaste, "clipboardData", {
      configurable: true,
      value: { files: [], items: [{ kind: "string", getAsFile: () => null }] },
    });
    document.dispatchEvent(textPaste);
    await new Promise((r) => setTimeout(r, 20));
    expect(transferStore.getState().list().filter((r) => r.kind === "upload")).toHaveLength(1);
  });
});
