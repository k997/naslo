/*
 * Shared Folder leg tests (naslo-rvj). Pins, one fact each:
 *
 *  - the open-target vocabulary: a registered Storage root id (spc-*) +
 *    the folder row's
 *    canonical view-root-relative path verbatim;
 *  - registration = Active && !uiHidden (product lists consume uiHidden,
 *    qna/02 B10; tombstones never appear and are filtered defensively);
 *  - registered folders are DISCOVERABLE through searchGlobal as resource
 *    results that open the Files app at the folder's resourceKey — the
 *    first production callers of registerResource (naslo-rvj ticket fact);
 *  - the diff: disappearance unregisters; a name/path change re-registers;
 *  - activeFolderIndex covers ALL Active folders (uiHidden included — it
 *    is path resolution for server-authorized hits, not a filter);
 *  - a failed list rejects (honest absence is the CALLER's rendering) and
 *    leaves the previous registrations untouched;
 *  - reset drops everything and an in-flight sync cannot repopulate.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { RESYNC_EVENT } from "../api/sse.ts";
import { capabilitiesStore } from "../store/capabilities.ts";
import {
  SHARING_FOLDER_EVENT_NAMES,
  activeFolderIndex,
  activeFolderSnapshot,
  resetSharedFolderResources,
  filesRootIdOfFolder,
  sharedFolderResourceKey,
  sharedFolderResourceId,
  subscribeSharingFolderChanges,
  syncSharedFolderResources,
} from "./sharedFolderSearch.ts";
import { searchGlobal, clearResources } from "./globalSearch.ts";
import { resetApps, registerApp, type AppDescriptor } from "../apps/registry.ts";
import { ensureBuiltInAppsRegistered, resetBuiltInRegistrationFlag } from "../apps/builtins.ts";
import type { SharingFolder } from "../api/sharingAdmin.ts";

// Full api.SharingFolderView fixture row (sharing.go projection).
function folderRow(overrides: Partial<SharingFolder>): SharingFolder {
  return {
    uid: "sf-1",
    name: "Team Docs",
    spaceUid: "sp-1",
    path: "vault/docs",
    readOnly: false,
    protocolHidden: false,
    uiHidden: false,
    status: "Active",
    entityVersion: 1,
    createdAt: "2026-10-07T08:00:00Z",
    updatedAt: "2026-10-07T08:00:00Z",
    ...overrides,
  };
}

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

beforeEach(() => {
  capabilitiesStore.setState({ modules: { manager: { id: "manager", installed: true, enabled: true, available: true, permitted: true } }, loaded: true });
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  resetApps();
  resetBuiltInRegistrationFlag();
  ensureBuiltInAppsRegistered();
  clearResources();
  resetSharedFolderResources();
});

afterEach(() => {
  vi.unstubAllGlobals();
  resetSharedFolderResources();
});

describe("open-target vocabulary", () => {
  it("roots the open target at the folder's OWN Storage space (naslo-oivm.2)", () => {
    expect(filesRootIdOfFolder({ spaceUid: "spc-vault" })).toBe("spc-vault");
  });

  it("builds rootId:path with the canonical path VERBATIM (no slash rewriting)", () => {
    expect(sharedFolderResourceKey({ spaceUid: "spc-vault", path: "vault/docs" })).toBe("spc-vault:vault/docs");
    expect(sharedFolderResourceKey({ spaceUid: "spc-a", path: "a/b/c" })).toBe("spc-a:a/b/c");
  });

  it("derives the stable dedup id from the folder uid", () => {
    expect(sharedFolderResourceId("sf-1")).toBe("shared-folder:sf-1");
  });
});

describe("syncSharedFolderResources", () => {
  it("registers visible folders as discoverable Files resources; hit opens the folder", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { folders: [folderRow({}), folderRow({ uid: "sf-2", name: "Media", path: "vault/media" })] }),
    );
    await syncSharedFolderResources();

    const hits = searchGlobal("docs", "en");
    expect(hits).toHaveLength(1);
    expect(hits[0]).toMatchObject({
      kind: "resource",
      label: "Team Docs",
      appId: "files",
      resourceKey: "sp-1:vault/docs",
    });
    // "media" also matches the Media APP (apps rank first) — scope to the
    // resource leg for the folder assertions.
    expect(
      searchGlobal("media", "en")
        .filter((h) => h.kind === "resource")
        .map((h) => h.resourceKey),
    ).toEqual(["sp-1:vault/media"]);
  });

  it("excludes uiHidden folders from the index (product lists consume uiHidden)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        folders: [folderRow({}), folderRow({ uid: "sf-h", name: "Secret", path: "vault/secret", uiHidden: true })],
      }),
    );
    await syncSharedFolderResources();
    expect(searchGlobal("secret", "en")).toHaveLength(0);
    expect(searchGlobal("docs", "en")).toHaveLength(1);
  });

  it("filters non-Active rows defensively (a tombstone in the list never registers)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { folders: [folderRow({ status: "Deleted" as unknown as string })] }),
    );
    await syncSharedFolderResources();
    expect(searchGlobal("docs", "en")).toHaveLength(0);
  });

  it("unregisters a vanished folder and re-registers a renamed one", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { folders: [folderRow({})] }));
    await syncSharedFolderResources();
    expect(searchGlobal("docs", "en")).toHaveLength(1);

    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        folders: [folderRow({ uid: "sf-1", name: "Team Archive", path: "vault/docs" })],
      }),
    );
    await syncSharedFolderResources();
    expect(searchGlobal("team archive", "en")).toHaveLength(1);
    expect(searchGlobal("team docs", "en")).toHaveLength(0);
    // Same uid → same dedup id → the old registration is gone, not doubled.
    expect(searchGlobal("archive", "en").filter((h) => h.id === "resource:shared-folder:sf-1")).toHaveLength(1);
  });

  it("path change re-registers with the NEW open target", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { folders: [folderRow({})] }));
    await syncSharedFolderResources();
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { folders: [folderRow({ path: "vault/moved-docs" })] }),
    );
    await syncSharedFolderResources();
    expect(searchGlobal("docs", "en").map((h) => h.resourceKey)).toEqual(["sp-1:vault/moved-docs"]);
  });

  it("a failed list REJECTS and leaves the previous registrations standing", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { folders: [folderRow({})] }));
    await syncSharedFolderResources();

    fetchMock.mockImplementation(async () =>
      jsonResponse(401, { error: { code: "UNAUTHORIZED", message: "sharing: session required" } }),
    );
    await expect(syncSharedFolderResources()).rejects.toMatchObject({ code: "UNAUTHORIZED" });
    // Honest absence is the caller's rendering; the sync never silently
    // wipes the index it failed to refresh.
    expect(searchGlobal("docs", "en")).toHaveLength(1);
  });

  it("a stale in-flight sync does not repopulate after a reset", async () => {
    let releaseList: (res: Response) => void = () => undefined;
    fetchMock.mockImplementation(
      () =>
        new Promise<Response>((resolve) => {
          releaseList = resolve;
        }),
    );
    const pending = syncSharedFolderResources();
    resetSharedFolderResources();
    releaseList(jsonResponse(200, { folders: [folderRow({})] }));
    await pending;
    expect(searchGlobal("docs", "en")).toHaveLength(0);
  });
});

describe("activeFolderIndex / activeFolderSnapshot (content-hit path resolution)", () => {
  it("covers ALL Active folders — uiHidden included (not a second permission filter)", () => {
    const folders = [
      folderRow({}),
      folderRow({ uid: "sf-h", name: "Secret", path: "vault/secret", uiHidden: true }),
      folderRow({ uid: "sf-d", name: "Gone", path: "vault/gone", status: "Deleted" as unknown as string }),
    ];
    const idx = activeFolderIndex(folders);
    expect([...idx.keys()].sort()).toEqual(["sf-1", "sf-h"]);
  });

  it("the snapshot is empty before the first successful sync and follows it after", async () => {
    expect(activeFolderSnapshot().size).toBe(0);
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        folders: [folderRow({}), folderRow({ uid: "sf-h", path: "vault/secret", uiHidden: true })],
      }),
    );
    await syncSharedFolderResources();
    const snap = activeFolderSnapshot();
    expect([...snap.keys()].sort()).toEqual(["sf-1", "sf-h"]);
  });

  it("registerApp fixtures remain the app leg (index keeps app-first ordering)", async () => {
    registerApp({
      id: "albumsx",
      titleKey: "app.files.title",
      icon: "◉",
      policy: "per-resource",
      component: () => document.createElement("div"),
    } satisfies AppDescriptor);
    fetchMock.mockImplementation(async () => jsonResponse(200, { folders: [folderRow({ name: "Files stuff" })] }));
    await syncSharedFolderResources();
    const hits = searchGlobal("files", "en");
    expect(hits[0]?.kind).toBe("app"); // apps rank before resources
    expect(hits.some((h) => h.kind === "resource" && h.label === "Files stuff")).toBe(true);
  });
});

/* --- sharing change stream (naslo-rc2 ②) ---------------------------------- */

/** Minimal EventSource double: records listeners, replays frames on emit. */
class FakeEventSource {
  static last: FakeEventSource | null = null;
  readonly url: string;
  closed = false;
  /** -1 = 无 readyState 形态(observeFatalClose 自行判定不可观测);2 =
   * CLOSED(sse.ts EVENT_SOURCE_CLOSED)。 */
  readyState = -1;
  private listeners = new Map<string, ((ev: MessageEvent) => void)[]>();
  constructor(url: string) {
    this.url = url;
    FakeEventSource.last = this;
  }
  addEventListener(type: string, cb: (ev: MessageEvent) => void): void {
    const arr = this.listeners.get(type) ?? [];
    arr.push(cb);
    this.listeners.set(type, arr);
  }
  close(): void {
    this.closed = true;
  }
  emit(type: string, data?: string): void {
    for (const cb of this.listeners.get(type) ?? []) cb({ data } as MessageEvent);
  }
  /** 模拟致命关闭:readyState 置 CLOSED 并派发 error 帧。 */
  dieFatally(): void {
    this.readyState = 2;
    for (const cb of this.listeners.get("error") ?? []) cb({} as MessageEvent);
  }
}

function lastSource(): FakeEventSource {
  const es = FakeEventSource.last;
  if (es === null) throw new Error("no EventSource was constructed");
  return es;
}

describe("subscribeSharingFolderChanges (naslo-rc2 ②)", () => {
  beforeEach(() => {
    // jsdom has no EventSource (api/sse.ts header) — the fake stands in so
    // the subscription under test constructs it instead of degrading.
    vi.stubGlobal("EventSource", FakeEventSource);
    FakeEventSource.last = null;
  });

  it("pins the wire vocabulary to the backend literals (internal/domain/sharing/events.go)", () => {
    expect(SHARING_FOLDER_EVENT_NAMES).toEqual([
      "sharing.folder.created",
      "sharing.folder.updated",
      "sharing.folder.deleted",
      "sharing.folder.hidden_changed",
    ]);
  });

  it("subscribes on /api/v1/events and decodes each sharing.folder.* frame into onChange", () => {
    const seen: string[] = [];
    const unsub = subscribeSharingFolderChanges({
      onChange: (e) => seen.push(`${e.folderUid}`),
    });
    const es = lastSource();
    expect(es.url).toBe("/api/v1/events");
    for (const name of SHARING_FOLDER_EVENT_NAMES) {
      es.emit(name, JSON.stringify({ folderUid: `shf-${name}` }));
    }
    expect(seen).toHaveLength(4);
    unsub();
    expect(es.closed).toBe(true);
  });

  it("ignores malformed frames: non-JSON, non-object, missing/non-string folderUid", () => {
    const seen: SharingFolderChangeEventForTest[] = [];
    const unsub = subscribeSharingFolderChanges({
      onChange: (e) => seen.push(e),
    });
    const es = lastSource();
    es.emit(SHARING_FOLDER_EVENT_NAMES[0], "not-json{");
    es.emit(SHARING_FOLDER_EVENT_NAMES[0], `"just a string"`);
    es.emit(SHARING_FOLDER_EVENT_NAMES[0], JSON.stringify({ nope: 1 }));
    es.emit(SHARING_FOLDER_EVENT_NAMES[0], JSON.stringify({ folderUid: 42 }));
    es.emit(SHARING_FOLDER_EVENT_NAMES[0], JSON.stringify({ folderUid: null }));
    expect(seen).toHaveLength(0);
    unsub();
  });

  it("does NOT react to files.changed frames (the files channel has its own subscriber)", () => {
    const seen: SharingFolderChangeEventForTest[] = [];
    const unsub = subscribeSharingFolderChanges({
      onChange: (e) => seen.push(e),
    });
    lastSource().emit("files.changed", JSON.stringify({ rootId: "spc-search", path: "x" }));
    expect(seen).toHaveLength(0);
    unsub();
  });

  it("resync (stream cut) reaches onResync — the caller re-reads state", () => {
    let resyncs = 0;
    const unsub = subscribeSharingFolderChanges({
      onChange: () => undefined,
      onResync: () => {
        resyncs += 1;
      },
    });
    lastSource().emit("resync");
    expect(resyncs).toBe(1);
    unsub();
  });

  it("a fatal close (CLOSED, no browser retry) reaches onStreamDead exactly once (naslo-m4vd8)", () => {
    let deaths = 0;
    const unsub = subscribeSharingFolderChanges({
      onChange: () => undefined,
      onStreamDead: () => {
        deaths += 1;
      },
    });
    const es = lastSource();
    es.dieFatally();
    es.dieFatally(); // the second error frame is moot (dead already notified)
    expect(deaths).toBe(1);
    unsub();
  });

  it("no onStreamDead handler: a fatal close stays inert (the API is optional)", () => {
    const unsub = subscribeSharingFolderChanges({ onChange: () => undefined });
    lastSource().dieFatally(); // must not throw
    unsub();
  });

  it("unsubscribe is idempotent and a closed subscription ignores late frames", () => {
    let calls = 0;
    const unsub = subscribeSharingFolderChanges({
      onChange: () => {
        calls += 1;
      },
    });
    const es = lastSource();
    unsub();
    unsub();
    es.emit(SHARING_FOLDER_EVENT_NAMES[0], JSON.stringify({ folderUid: "shf-late" }));
    expect(calls).toBe(0);
  });

  it("a throwing factory (no EventSource in the environment) degrades to a no-op unsubscribe", () => {
    const unsub = subscribeSharingFolderChanges(
      { onChange: () => undefined },
      {
        factory: () => {
          throw new ReferenceError("EventSource is not defined");
        },
      },
    );
    expect(() => unsub()).not.toThrow();
  });

  it("defaults to the shared api/sse.ts factory and resync constant — no local duplicate (naslo-3vfv ⑤)", () => {
    let resyncs = 0;
    // No factory option: the default path must construct through the ONE
    // ambient EventSource (the api/sse.ts defaultEventSourceFactory).
    const unsub = subscribeSharingFolderChanges({
      onChange: () => undefined,
      onResync: () => {
        resyncs += 1;
      },
    });
    const es = lastSource();
    expect(es.url).toBe("/api/v1/events");
    // The terminal frame consumed here is the RESYNC_EVENT exported from
    // api/sse.ts — the same constant the other three subscribers listen
    // for (one literal, one factory, zero re-declarations).
    es.emit(RESYNC_EVENT);
    expect(resyncs).toBe(1);
    unsub();
    expect(es.closed).toBe(true);
  });
});

/** Local alias so the fake-frame tests name the payload type without a
 * production import beyond the module under test. */
type SharingFolderChangeEventForTest = { folderUid: string };
