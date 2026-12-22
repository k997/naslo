/*
 * Protection view component tests (naslo-dpt.2 + dpt.3). Assertions bind
 * data-testid only; expected copy comes from the en catalog; product data
 * (source words snapshot/backup, reason words, point/snapshot names,
 * timestamps, accessibility words, server refusal text) is asserted
 * VERBATIM. The wire itself is pinned in api/versions.test.ts and
 * api/protection.test.ts; this file covers the RENDERING and the restore
 * write loop:
 *
 *   - four-partition overview cards (dpt.3): the absence/presence matrix
 *     with reason words verbatim (SNAPSHOT_ENGINE_NOT_WIRED /
 *     NO_BACKUP_TASKS / SYNC_SURFACE_NOT_WIRED — never folded into "all
 *     is well"), backup last-activity fact, the version-history entry
 *     jump, and the overview refusal in its own box;
 *   - shared folder protection block (dpt.3): the folder question goes
 *     out with BOTH parameters or not at all, the folder answer's
 *     partition words render verbatim (NO_BACKUP_HISTORY with the
 *     associated task still listed — 缺席是裁决不是藏匿), covering sync
 *     jobs carry their run state, refusals render inside the block; the
 *     block is exposed as the embeddable component for a Shared Folder
 *     detail host;
 *   - sources banner: available/absent states, absent reason words
 *     verbatim (SNAPSHOT_ENGINE_NOT_WIRED — the snapshot engine being
 *     unwired is the CURRENT product fact, no invented snapshot rows);
 *   - object picker: versions load over the Files-vocabulary address;
 *   - versions table: rows verbatim with the source annotation, honest
 *     empty note, truncated disclosure, notes disclosed (never silence);
 *   - typed refusal (SCHEMA_INVALID) in place, byte for byte;
 *   - restore to ORIGINAL location: preview POST body exact (no
 *     targetRel), confirm gate, submit POST (CSRF + Idempotency-Key),
 *     operation polled to a terminal (写后必观察);
 *   - restore refusal at preview (RESTORE_CONFLICT): rendered verbatim,
 *     no submit, no blind retry;
 *   - cancel at the confirm gate: no submit call;
 *   - restore to EXPLICIT location: targetRel carried, original omitted.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderProtectionView, RESTORE_POLL_MS, RESTORE_POLL_HIDDEN_BACKOFF_FACTOR } from "./protectionView.ts";
import { promptDialog } from "../../ui/prompt.ts";

// The prompt dialog is replaced wholesale: protectionView awaits its
// Promise where it used to read window.prompt (naslo-l0be).
vi.mock("../../ui/prompt.ts", () => ({ promptDialog: vi.fn() }));
import { taskStore } from "../../store/taskStore.ts";
import type { OperationView } from "../../api/operations.ts";
import { en } from "../../i18n.ts";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "../../api/client.ts";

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

function callsTo(path: string): FetchCall[] {
  return calls().filter((c) => c.url === path);
}

async function until(cond: () => boolean, what: string, budgetMs = 5000): Promise<void> {
  const deadline = Date.now() + budgetMs;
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

function bodyOf(call: FetchCall): unknown {
  if (call.init.body === undefined || call.init.body === null) return undefined;
  return JSON.parse(String(call.init.body));
}

function headerOf(call: FetchCall, name: string): string {
  return ((call.init.headers ?? {}) as Record<string, string>)[name] ?? "";
}

const SOURCES = {
  sources: [
    { source: "snapshot", available: false, reason: "SNAPSHOT_ENGINE_NOT_WIRED" },
    { source: "backup", available: true },
  ],
};

/** Global aggregate (protection_overview.go wire shape): backup and
 * version-history partitions present (consistent with SOURCES), snapshot
 * and sync honestly absent. */
const OVERVIEW = {
  scope: "global",
  snapshot: { partition: "snapshot", available: false, reason: "SNAPSHOT_ENGINE_NOT_WIRED" },
  backup: {
    status: { partition: "backup", available: true },
    lastActivity: "2026-10-05T09:30:00.000000000Z",
    tasks: [
      { uid: "bkt-1", name: "photos", source: "/mnt/data/photos", enabled: true, lastActivity: "2026-10-05T09:30:00.000000000Z" },
    ],
  },
  sync: {
    status: { partition: "sync", available: false, reason: "SYNC_SURFACE_NOT_WIRED" },
    jobs: [],
  },
  versionHistory: {
    status: { partition: "versionHistory", available: true },
    sources: SOURCES.sources,
  },
};

/** Folder answer (spaceUid=spc-1&path=photos): backup associated but
 * never run (NO_BACKUP_HISTORY, tasks still listed), one covering sync
 * job, versions reachable via backup. */
const FOLDER_OVERVIEW = {
  scope: "folder",
  spaceUid: "spc-1",
  path: "photos",
  snapshot: { partition: "snapshot", available: false, reason: "SNAPSHOT_ENGINE_NOT_WIRED" },
  backup: {
    status: { partition: "backup", available: false, reason: "NO_BACKUP_HISTORY" },
    tasks: [
      { uid: "bkt-1", name: "photos", source: "/mnt/data/photos", enabled: true, lastActivity: "2026-10-05T09:30:00.000000000Z" },
    ],
  },
  sync: {
    status: { partition: "sync", available: true },
    jobs: [
      {
        uid: "sj-1", direction: "PUSH", mode: "MIRROR_MIRROR",
        sourceSpaceUid: "spc-1", sourceScope: "photos",
        destSpaceUid: "spc-2", destScope: "mirror",
        activeRunState: "RUNNING", openConflicts: 0, deleteAuthorized: false,
      },
    ],
  },
  versionHistory: {
    status: { partition: "versionHistory", available: true },
    sources: SOURCES.sources,
  },
};

const VERSIONS = {
  rootId: "spc-protect",
  rel: "photos/a.txt",
  path: "/var/lib/nasd/data/view/photos/a.txt",
  spaceUid: "",
  sources: SOURCES.sources,
  versions: [
    {
      source: "backup",
      name: "bpt-new",
      time: "2026-10-05T00:00:00Z",
      itemType: "file",
      size: 2048,
      accessibility: "RESTORABLE",
      taskUid: "bkt-1",
      taskName: "photos",
      snapshotId: "61".repeat(32),
    },
    {
      source: "backup",
      name: "bpt-old",
      time: "2026-10-04T00:00:00Z",
      itemType: "file",
      size: 1024,
      accessibility: "RESTORABLE",
      taskUid: "bkt-1",
      taskName: "photos",
      snapshotId: "62".repeat(32),
    },
  ],
  notes: [{ ref: "bpt-gone", reason: "POINT_REMOVED" }],
  truncated: true,
};

const PREVIEW = {
  source: "backup",
  original: true,
  backup: {
    taskUid: "bkt-1",
    taskName: "photos",
    pointUid: "bpt-new",
    snapshotId: "61".repeat(32),
    capturedAt: "2026-10-05T00:00:00Z",
    source: "/var/lib/nasd/data/view/photos",
    repository: "/var/lib/nasd/data/backup/repo",
    target: "/var/lib/nasd/data/view/photos",
    coverage: [{ relativePath: "a.txt", type: "file", size: 2048 }],
    coverageDigest: "cc".repeat(32),
    include: ["a.txt"],
    planKey: "rst-0123456789abcdef0123",
  },
};

const SUBMITTED = {
  operation: {
    uid: "op-9",
    kind: "protection.restore.run",
    target: "bpt-new",
    state: "queued",
    danger: "NORMAL",
    confirm: "NOT_REQUIRED",
  },
  preview: PREVIEW,
};

type Route = (url: string, method: string) => Response;

function baseRoute(): Route {
  return (url, method) => {
    if (url === "/api/v1/files/roots" && method === "GET") {
      return jsonResponse(200, { roots: [{ id: "spc-protect", name: "Protection" }], virtualRootId: "virtual" });
    }
    // naslo-8rwsk: the folder question's space is picked from listSpaces.
    if (url === "/api/v1/manager/storage/spaces" && method === "GET") {
      return jsonResponse(200, { spaces: [
        { uid: "spc-1", name: "photos-space", management: "Managed", availability: "Available",
          confirmedRevision: 1, observedRevision: 1, entityVersion: 1, drift: false,
          createdAt: "2026-10-01T00:00:00Z", updatedAt: "2026-10-01T00:00:00Z" },
        { uid: "spc-x", name: "ghost-space", management: "External", availability: "Available",
          confirmedRevision: 0, observedRevision: 0, entityVersion: 1, drift: false,
          createdAt: "2026-10-01T00:00:00Z", updatedAt: "2026-10-01T00:00:00Z" },
      ] });
    }
    if (url === "/api/v1/protection/overview" && method === "GET") {
      return jsonResponse(200, OVERVIEW);
    }
    if (url === "/api/v1/protection/overview?spaceUid=spc-1&path=photos" && method === "GET") {
      return jsonResponse(200, FOLDER_OVERVIEW);
    }
    if (url === "/api/v1/protection/versions/sources" && method === "GET") {
      return jsonResponse(200, SOURCES);
    }
    if (url === "/api/v1/protection/versions/object?rootId=spc-protect&rel=photos%2Fa.txt" && method === "GET") {
      return jsonResponse(200, VERSIONS);
    }
    if (url === "/api/v1/protection/versions/restore/preview" && method === "POST") {
      return jsonResponse(200, PREVIEW);
    }
    if (url === "/api/v1/protection/versions/restore" && method === "POST") {
      return jsonResponse(202, SUBMITTED);
    }
    if (url === "/api/v1/operations/op-9" && method === "GET") {
      return jsonResponse(200, { ...SUBMITTED.operation, state: "succeeded", progressDone: 1, progressTotal: 1 });
    }
    return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route for ${method} ${url}` } });
  };
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.body.replaceChildren();
  vi.restoreAllMocks();
});

async function openWithVersions(route: Route): Promise<HTMLElement> {
  fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
    route(String(input), (init?.method ?? "GET")));
  const root = document.createElement("div");
  document.body.append(root);
  renderProtectionView(root);
  await until(() => root.querySelector('[data-testid="protection-source-backup"]') !== null, "sources banner");
  await until(() => (root.querySelector('[data-testid="protection-pick-root"]') as HTMLSelectElement | null)?.value === "spc-protect", "Storage roots");
  const rel = root.querySelector('[data-testid="protection-pick-rel"]') as HTMLInputElement;
  rel.value = "photos/a.txt";
  rel.dispatchEvent(new Event("input"));
  (root.querySelector('[data-testid="protection-pick-load"]') as HTMLButtonElement).click();
  await until(() => root.querySelectorAll('[data-testid="protection-version-row"]').length === 2, "version rows");
  return root;
}

describe("file history sources banner", () => {
  it("renders both sources with the absent reason word verbatim", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      baseRoute()(String(input), (init?.method ?? "GET")));
    const root = document.createElement("div");
    document.body.append(root);
    renderProtectionView(root);
    await until(() => root.querySelector('[data-testid="protection-source-backup"]') !== null, "sources");
    const snap = root.querySelector('[data-testid="protection-source-snapshot-state"]');
    const snapReason = root.querySelector('[data-testid="protection-source-snapshot-reason"]');
    expect(snap?.textContent).toBe(en["protection.sources.absent"]);
    expect(snapReason?.textContent).toBe("SNAPSHOT_ENGINE_NOT_WIRED"); // wire word verbatim
    const backup = root.querySelector('[data-testid="protection-source-backup-state"]');
    expect(backup?.textContent).toBe(en["protection.sources.available"]);
    expect(root.querySelector('[data-testid="protection-source-backup-reason"]')).toBeNull();
  });

  it("renders the sources refusal verbatim when the plane fails", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(500, { error: { code: "INTERNAL", message: "boom" } }));
    const root = document.createElement("div");
    document.body.append(root);
    renderProtectionView(root);
    await until(() => root.querySelector('[data-testid="protection-sources-error"]') !== null, "sources refusal");
    expect(root.querySelector('[data-testid="protection-sources-error"]')?.textContent).toBe(
      "Refused: INTERNAL — boom",
    );
  });
});

describe("file history versions list", () => {
  it("renders rows with the source annotation and reveals notes + truncation", async () => {
    const root = await openWithVersions(baseRoute());
    const rows = [...root.querySelectorAll('[data-testid="protection-version-row"]')];
    expect(rows.map((r) => r.getAttribute("data-source"))).toEqual(["backup", "backup"]);
    expect(rows[0]?.querySelector('[data-testid="protection-version-name"]')?.textContent).toBe("bpt-new");
    expect(rows[0]?.querySelector('[data-testid="protection-version-time"]')?.textContent).toBe("2026-10-05T00:00:00Z");
    expect(rows[0]?.querySelector('[data-testid="protection-version-access"]')?.textContent).toBe("RESTORABLE");
    expect(root.querySelector('[data-testid="protection-versions-truncated"]')?.textContent).toBe(
      en["protection.versions.truncated"],
    );
    const notes = [...root.querySelectorAll('[data-testid="protection-note"]')];
    expect(notes.map((n) => n.textContent)).toEqual(["bpt-gone POINT_REMOVED"]); // disclosed, never silence
  });

  it("renders the honest empty note when no version exists", async () => {
    const route: Route = (url, method) => {
      if (url.includes("/api/v1/protection/versions/object") && method === "GET") {
        return jsonResponse(200, { ...VERSIONS, versions: [], notes: [], truncated: false });
      }
      return baseRoute()(url, method);
    };
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      route(String(input), (init?.method ?? "GET")));
    const root = document.createElement("div");
    document.body.append(root);
    renderProtectionView(root);
    await until(() => root.querySelector('[data-testid="protection-pick-rel"]') !== null, "picker");
    await until(() => (root.querySelector('[data-testid="protection-pick-root"]') as HTMLSelectElement).value === "spc-protect", "Storage roots");
    const rel = root.querySelector('[data-testid="protection-pick-rel"]') as HTMLInputElement;
    rel.value = "photos/a.txt";
    rel.dispatchEvent(new Event("input"));
    (root.querySelector('[data-testid="protection-pick-load"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="protection-versions-empty"]') !== null, "empty note");
    expect(root.querySelector('[data-testid="protection-versions-empty"]')?.textContent).toBe(
      en["protection.versions.empty"],
    );
    expect(root.querySelectorAll('[data-testid="protection-version-row"]').length).toBe(0);
  });

  it("renders the typed refusal verbatim and no rows", async () => {
    const route: Route = (url, method) => {
      if (url.includes("/api/v1/protection/versions/object") && method === "GET") {
        return jsonResponse(422, {
          error: { code: "SCHEMA_INVALID", message: "versions: rel must not contain empty, '.' or '..' segments" },
        });
      }
      return baseRoute()(url, method);
    };
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      route(String(input), (init?.method ?? "GET")));
    const root = document.createElement("div");
    document.body.append(root);
    renderProtectionView(root);
    await until(() => root.querySelector('[data-testid="protection-pick-rel"]') !== null, "picker");
    await until(() => (root.querySelector('[data-testid="protection-pick-root"]') as HTMLSelectElement).value === "spc-protect", "Storage roots");
    const rel = root.querySelector('[data-testid="protection-pick-rel"]') as HTMLInputElement;
    rel.value = "../etc";
    rel.dispatchEvent(new Event("input"));
    (root.querySelector('[data-testid="protection-pick-load"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="protection-versions-error"]') !== null, "versions refusal");
    expect(root.querySelector('[data-testid="protection-versions-error"]')?.textContent).toBe(
      "Refused: SCHEMA_INVALID — versions: rel must not contain empty, '.' or '..' segments",
    );
    expect(root.querySelectorAll('[data-testid="protection-version-row"]').length).toBe(0);
  });
});

describe("file history restore loop", () => {
  it("restores to the original location: preview body exact, confirm gate, submit, terminal observed", async () => {
    const root = await openWithVersions(baseRoute());
    (root.querySelector('[data-testid="protection-restore-original"]') as HTMLButtonElement).click();

    // 预览先于提交,请求体逐字(original 无 targetRel;backup 带 pointUid)。
    await until(() => callsTo("/api/v1/protection/versions/restore/preview").length === 1, "preview POST");
    const preview = callsTo("/api/v1/protection/versions/restore/preview")[0]!;
    expect(bodyOf(preview)).toEqual({
      source: "backup",
      rootId: "spc-protect",
      rel: "photos/a.txt",
      pointUid: "bpt-new",
      targetMode: "original",
    });
    expect(headerOf(preview, CSRF_HEADER_NAME)).toBe("csrf-abc-123");

    // 确认门:对话在屏,取消先证明不提交,再确认走通。
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-cancel"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-overlay"]') === null, "dialog closed");
    expect(callsTo("/api/v1/protection/versions/restore").length).toBe(0);

    (root.querySelector('[data-testid="protection-restore-original"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog again");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();

    await until(() => callsTo("/api/v1/protection/versions/restore").length === 1, "submit POST");
    const submit = callsTo("/api/v1/protection/versions/restore")[0]!;
    expect(headerOf(submit, "Idempotency-Key")).toBeTruthy();
    expect(bodyOf(submit)).toEqual(bodyOf(preview)); // 冻结决策与预览同一计划

    // 写后必观察:操作行被轮询到终态。
    await until(() =>
      root.querySelector('[data-testid="protection-operation-state"]')?.textContent === "succeeded",
    "operation terminal");
    expect(callsTo("/api/v1/operations/op-9").length).toBeGreaterThanOrEqual(1);
    expect(root.querySelector('[data-testid="protection-operation-uid"]')?.textContent).toBe("op-9");
  });

  it("renders a RESTORE_CONFLICT refusal verbatim and never submits", async () => {
    const route: Route = (url, method) => {
      if (url === "/api/v1/protection/versions/restore/preview" && method === "POST") {
        return jsonResponse(409, {
          error: {
            code: "RESTORE_CONFLICT",
            message: "restore target holds content at decided item paths; the run never overwrites (冲突 FAIL only): [a.txt]",
            details: { count: "1" },
          },
        });
      }
      return baseRoute()(url, method);
    };
    const root = await openWithVersions(route);
    (root.querySelector('[data-testid="protection-restore-original"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="protection-restore-error"]') !== null, "restore refusal");
    expect(root.querySelector('[data-testid="protection-restore-error"]')?.textContent).toBe(
      "Refused: RESTORE_CONFLICT — restore target holds content at decided item paths; the run never overwrites (冲突 FAIL only): [a.txt]",
    );
    expect(callsTo("/api/v1/protection/versions/restore").length).toBe(0);
    expect(document.querySelector('[data-testid="confirm-overlay"]')).toBeNull();
  });

  it("restores to an explicit location carrying targetRel (no original flag leakage)", async () => {
    const root = await openWithVersions(baseRoute());
    vi.mocked(promptDialog).mockResolvedValue("restored-photos");
    (root.querySelector('[data-testid="protection-restore-explicit"]') as HTMLButtonElement).click();
    await until(() => callsTo("/api/v1/protection/versions/restore/preview").length === 1, "preview POST");
    expect(bodyOf(callsTo("/api/v1/protection/versions/restore/preview")[0]!)).toEqual({
      source: "backup",
      rootId: "spc-protect",
      rel: "photos/a.txt",
      pointUid: "bpt-new",
      targetMode: "explicit",
      targetRootId: "spc-protect",
      targetRel: "restored-photos",
    });
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => callsTo("/api/v1/protection/versions/restore").length === 1, "submit POST");
  });

  it("surfaces a failed operation terminal instead of claiming success", async () => {
    const route: Route = (url, method) => {
      if (url === "/api/v1/operations/op-9" && method === "GET") {
        return jsonResponse(200, {
          ...SUBMITTED.operation, state: "failed",
          errorMessage: "restore target holds content at decided item paths; the run never overwrites",
        });
      }
      return baseRoute()(url, method);
    };
    const root = await openWithVersions(route);
    (root.querySelector('[data-testid="protection-restore-original"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="protection-op-error"]') !== null, "operation failure");
    expect(root.querySelector('[data-testid="protection-operation-state"]')?.textContent).toBe("failed");
    expect(root.querySelector('[data-testid="protection-op-error"]')?.textContent).toContain(
      "the run never overwrites",
    );
  });

  it("interrupted keeps its OWN state — never folded into OPERATION_FAILED; poll stops, hint points at the explicit exit (naslo-y5fm)", async () => {
    const route: Route = (url, method) => {
      if (url === "/api/v1/operations/op-9" && method === "GET") {
        return jsonResponse(200, {
          ...SUBMITTED.operation, state: "interrupted",
          errorMessage: "engine outcome cannot be proven",
        });
      }
      return baseRoute()(url, method);
    };
    const root = await openWithVersions(route);
    (root.querySelector('[data-testid="protection-restore-original"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="protection-operation-interrupted"]') !== null, "interrupted hint");
    // Own state word, own hint — and NO failure box.
    expect(root.querySelector('[data-testid="protection-operation-state"]')?.textContent).toBe("interrupted");
    expect(root.querySelector('[data-testid="protection-op-error"]')).toBeNull();
  });

  it("transient observation failures retry under budget instead of failing the restore; deterministic 4xx still stops (naslo-zpl3)", async () => {
    let reads = 0;
    const route: Route = (url, method) => {
      if (url === "/api/v1/operations/op-9" && method === "GET") {
        reads += 1;
        if (reads <= 2) {
          // SERVER_BUSY: a real answer under write contention — transient.
          return jsonResponse(503, { error: { code: "SERVER_BUSY", message: "operations: busy" } });
        }
        return jsonResponse(200, { ...SUBMITTED.operation, state: "succeeded" });
      }
      return baseRoute()(url, method);
    };
    const root = await openWithVersions(route);
    (root.querySelector('[data-testid="protection-restore-original"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    // Fake timers arm BEFORE the confirm click (naslo-gwsk cadence-test
    // precedent): the submit POST and the FIRST observation resolve as
    // microtasks (fetch mock), every poll continuation is then a FAKE
    // timer — the retry cadence runs on the injected time axis. The load
    // form's REAL 2×RESTORE_POLL_MS wall clock (≥4s of the 5s test budget
    // even on an idle machine) was the flake (naslo-l0co 修前红: solo
    // single-test red, verbatim "Test timed out in 5000ms").
    vi.useFakeTimers();
    try {
      (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
      for (let i = 0; i < 60; i++) await Promise.resolve();
      // First read lands immediately: transient SERVER_BUSY, no failure box.
      expect(reads).toBe(1);
      expect(root.querySelector('[data-testid="protection-op-error"]')).toBeNull();
      // Retry 1 on the poll cadence: still transient, still no failure box
      // (两次瞬态读不得把恢复渲染成失败)。
      await vi.advanceTimersByTimeAsync(RESTORE_POLL_MS);
      expect(reads).toBe(2);
      expect(root.querySelector('[data-testid="protection-op-error"]')).toBeNull();
      // Retry 2: the third read settles the restore as succeeded and the
      // chain stops (later advances fire no further reads).
      await vi.advanceTimersByTimeAsync(RESTORE_POLL_MS);
      expect(reads).toBe(3);
      expect(root.querySelector('[data-testid="protection-operation-state"]')?.textContent).toBe("succeeded");
      await vi.advanceTimersByTimeAsync(RESTORE_POLL_MS * 10);
      expect(reads).toBe(3);
    } finally {
      vi.useRealTimers();
    }
  });

  it("the transient budget is bounded: persistent 5xx eventually surfaces the refusal instead of polling forever (naslo-zpl3)", async () => {
    const route: Route = (url, method) => {
      if (url === "/api/v1/operations/op-9" && method === "GET") {
        return jsonResponse(503, { error: { code: "SERVER_BUSY", message: "operations: busy" } });
      }
      return baseRoute()(url, method);
    };
    const root = await openWithVersions(route);
    (root.querySelector('[data-testid="protection-restore-original"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    // Same fake-timer arm as the transient leg (naslo-l0co): the bounded
    // refusal is driven on the injected axis — 1 initial read + budget 3
    // retries, each one cadence apart, then the typed refusal. The real
    // form burned ~6s of wall clock per run (4 reads × 2s cadence).
    vi.useFakeTimers();
    try {
      (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
      for (let i = 0; i < 60; i++) await Promise.resolve();
      expect(callsTo("/api/v1/operations/op-9").length).toBe(1);
      await vi.advanceTimersByTimeAsync(RESTORE_POLL_MS);
      expect(callsTo("/api/v1/operations/op-9").length).toBe(2);
      await vi.advanceTimersByTimeAsync(RESTORE_POLL_MS);
      expect(callsTo("/api/v1/operations/op-9").length).toBe(3);
      await vi.advanceTimersByTimeAsync(RESTORE_POLL_MS);
      // Budget (3) exhausted on the 4th transient read: the typed refusal
      // surfaces in place, the chain stops — 4 reads total, never 5.
      expect(callsTo("/api/v1/operations/op-9").length).toBe(4);
      expect(root.querySelector('[data-testid="protection-op-error"]')).not.toBeNull();
      await vi.advanceTimersByTimeAsync(RESTORE_POLL_MS * 10);
      expect(callsTo("/api/v1/operations/op-9").length).toBe(4);
    } finally {
      vi.useRealTimers();
    }
  });

  it("polls the terminal on the shared panelPoll cadence: ≥RESTORE_POLL_MS between reads, zero fetches while hidden, immediate refresh on re-visible, chain stops at the terminal (naslo-gwsk)", async () => {
    expect(RESTORE_POLL_MS).toBeGreaterThanOrEqual(1000); // ticket floor: the 200ms fixed beat is gone
    expect(RESTORE_POLL_HIDDEN_BACKOFF_FACTOR).toBeGreaterThanOrEqual(2);
    let opReads = 0;
    const route: Route = (url, method) => {
      if (url === "/api/v1/operations/op-9" && method === "GET") {
        opReads++;
        // Four non-terminal observations, then the terminal one.
        if (opReads <= 4) {
          return jsonResponse(200, { ...SUBMITTED.operation, state: "running", progressDone: opReads, progressTotal: 5 });
        }
        return jsonResponse(200, { ...SUBMITTED.operation, state: "succeeded", progressDone: 5, progressTotal: 5 });
      }
      return baseRoute()(url, method);
    };
    const root = await openWithVersions(route);
    (root.querySelector('[data-testid="protection-restore-original"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");

    // Fake timers arm BEFORE the confirm click: the submit POST and the
    // FIRST observation resolve as microtasks (fetch mock), the loop's
    // continuation timer is then a FAKE one — the cadence assertions
    // below are deterministic (adminView.test.ts precedent).
    vi.useFakeTimers();
    try {
      (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
      for (let i = 0; i < 60; i++) await Promise.resolve();
      expect(callsTo("/api/v1/protection/versions/restore").length).toBe(1);
      // The FIRST read lands immediately (写后必观察 is not deferred a
      // full cadence); the loop arms only after a non-terminal answer.
      expect(opReads).toBe(1);

      // Visible cadence: nothing before the period, exactly one read at
      // it — adjacent reads are RESTORE_POLL_MS apart by construction.
      await vi.advanceTimersByTimeAsync(RESTORE_POLL_MS - 1);
      expect(opReads).toBe(1);
      await vi.advanceTimersByTimeAsync(1);
      expect(opReads).toBe(2);
      await vi.advanceTimersByTimeAsync(RESTORE_POLL_MS);
      expect(opReads).toBe(3);

      // Hidden: ticks SKIP their fetch and reschedule at the backed-off
      // delay — no read at the visible cadence, none for multiples of it
      // (taskCenter.ts / adminView precedent).
      const hiddenSpy = vi.spyOn(document, "hidden", "get").mockReturnValue(true);
      await vi.advanceTimersByTimeAsync(RESTORE_POLL_MS * 3);
      expect(opReads).toBe(3);

      // Re-visible: the visibilitychange leg refreshes immediately, then
      // the visible cadence resumes.
      hiddenSpy.mockRestore();
      document.dispatchEvent(new Event("visibilitychange"));
      await vi.advanceTimersByTimeAsync(0);
      expect(opReads).toBe(4);
      await vi.advanceTimersByTimeAsync(RESTORE_POLL_MS - 1);
      expect(opReads).toBe(4);
      await vi.advanceTimersByTimeAsync(1);
      expect(opReads).toBe(5); // terminal observation

      // The chain is DONE: no further reads ever fire.
      await vi.advanceTimersByTimeAsync(RESTORE_POLL_MS * 10);
      expect(opReads).toBe(5);
      expect(root.querySelector('[data-testid="protection-operation-state"]')?.textContent).toBe("succeeded");
    } finally {
      vi.useRealTimers();
    }
  });
});

describe("four-partition overview cards (naslo-dpt.3)", () => {
  it("renders the absence/presence matrix with reason words verbatim", async () => {
    const root = await openWithVersions(baseRoute());
    // snapshot: absent, engine word verbatim (不折叠成不支持)。
    expect(root.querySelector('[data-testid="protection-overview-snapshot-state"]')?.textContent).toBe(
      en["protection.sources.absent"],
    );
    expect(root.querySelector('[data-testid="protection-overview-snapshot-reason"]')?.textContent).toBe(
      "SNAPSHOT_ENGINE_NOT_WIRED",
    );
    // backup: present with newest capture across the task set.
    expect(root.querySelector('[data-testid="protection-overview-backup-state"]')?.textContent).toBe(
      en["protection.sources.available"],
    );
    expect(root.querySelector('[data-testid="protection-overview-backup-reason"]')).toBeNull();
    expect(root.querySelector('[data-testid="protection-overview-backup-last"]')?.textContent).toBe(
      `${en["protection.overview.lastActivity"]}: 2026-10-05T09:30:00.000000000Z`,
    );
    const tasks = [...root.querySelectorAll('[data-testid="protection-overview-backup-task"]')];
    expect(tasks).toHaveLength(1);
    expect(tasks[0]?.textContent).toContain("photos");
    // sync: absent with the assembly fact word verbatim.
    expect(root.querySelector('[data-testid="protection-overview-sync-state"]')?.textContent).toBe(
      en["protection.sources.absent"],
    );
    expect(root.querySelector('[data-testid="protection-overview-sync-reason"]')?.textContent).toBe(
      "SYNC_SURFACE_NOT_WIRED",
    );
    // version history: present, and the entry jump exists (§8.1 入口).
    expect(root.querySelector('[data-testid="protection-overview-versionHistory-state"]')?.textContent).toBe(
      en["protection.sources.available"],
    );
    expect(root.querySelector('[data-testid="protection-overview-open-history"]')).not.toBeNull();
  });

  it("renders the fully-absent aggregate honestly (never all-is-well)", async () => {
    const route: Route = (url, method) => {
      if (url === "/api/v1/protection/overview" && method === "GET") {
        return jsonResponse(200, {
          scope: "global",
          snapshot: { partition: "snapshot", available: false, reason: "SNAPSHOT_ENGINE_NOT_WIRED" },
          backup: { status: { partition: "backup", available: false, reason: "NO_BACKUP_TASKS" }, tasks: [] },
          sync: { status: { partition: "sync", available: false, reason: "SYNC_SURFACE_NOT_WIRED" }, jobs: [] },
          versionHistory: {
            status: { partition: "versionHistory", available: false },
            sources: [
              { source: "snapshot", available: false, reason: "SNAPSHOT_ENGINE_NOT_WIRED" },
              { source: "backup", available: false, reason: "NO_BACKUP_TASKS" },
            ],
          },
        });
      }
      return baseRoute()(url, method);
    };
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      route(String(input), (init?.method ?? "GET")));
    const root = document.createElement("div");
    document.body.append(root);
    renderProtectionView(root);
    await until(() => root.querySelector('[data-testid="protection-overview-backup"]') !== null, "overview cards");
    for (const partition of ["snapshot", "backup", "sync", "versionHistory"]) {
      expect(root.querySelector(`[data-testid="protection-overview-${partition}-state"]`)?.textContent).toBe(
        en["protection.sources.absent"],
      );
    }
    expect(root.querySelector('[data-testid="protection-overview-backup-reason"]')?.textContent).toBe(
      "NO_BACKUP_TASKS",
    );
    expect(root.querySelector('[data-testid="protection-overview-sync-reason"]')?.textContent).toBe(
      "SYNC_SURFACE_NOT_WIRED",
    );
  });

  it("renders the overview refusal verbatim in its own box", async () => {
    const route: Route = (url, method) => {
      if (url === "/api/v1/protection/overview" && method === "GET") {
        return jsonResponse(500, { error: { code: "INTERNAL", message: "aggregate boom" } });
      }
      return baseRoute()(url, method);
    };
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      route(String(input), (init?.method ?? "GET")));
    const root = document.createElement("div");
    document.body.append(root);
    renderProtectionView(root);
    await until(() => root.querySelector('[data-testid="protection-overview-error"]') !== null, "overview refusal");
    expect(root.querySelector('[data-testid="protection-overview-error"]')?.textContent).toBe(
      "Refused: INTERNAL — aggregate boom",
    );
  });
});

describe("shared folder protection block (naslo-dpt.3)", () => {
  async function openFolderBlock(root: HTMLElement): Promise<void> {
    // naslo-8rwsk: the space is PICKED from the listSpaces dropdown (the
    // uid stays the option's internal value).
    await until(() => (root.querySelector('[data-testid="protection-folder-space"]') as HTMLSelectElement)?.options.length === 3, "space options");
    const space = root.querySelector('[data-testid="protection-folder-space"]') as HTMLSelectElement;
    space.value = "spc-1";
    space.dispatchEvent(new Event("change"));
    const path = root.querySelector('[data-testid="protection-folder-path"]') as HTMLInputElement;
    path.value = "photos";
    path.dispatchEvent(new Event("input"));
    (root.querySelector('[data-testid="protection-folder-load"]') as HTMLButtonElement).click();
    await until(
      () => root.querySelector('[data-testid="sharing-folder-protection-backup"]') !== null,
      "folder block partitions",
    );
  }

  it("picks the space by NAME from the listSpaces dropdown (uid internal, naslo-8rwsk)", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      baseRoute()(String(input), (init?.method ?? "GET")));
    const root = document.createElement("div");
    document.body.append(root);
    renderProtectionView(root);
    await until(() => (root.querySelector('[data-testid="protection-folder-space"]') as HTMLSelectElement)?.options.length === 3, "space options");
    const select = root.querySelector('[data-testid="protection-folder-space"]') as HTMLSelectElement;
    // Names only (name (management)); the uids stay internal option values.
    expect([...select.options].map((o) => o.textContent)).toEqual([
      en["protection.folder.space.pick"],
      "photos-space (Managed)",
      "ghost-space (External space)",
    ]);
    expect(select.textContent).not.toContain("spc-");
  });

  it("asks the folder question over the aggregate and renders the folder answer", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      baseRoute()(String(input), (init?.method ?? "GET")));
    const root = document.createElement("div");
    document.body.append(root);
    renderProtectionView(root);
    await until(() => root.querySelector('[data-testid="protection-folder-load"]') !== null, "folder form");
    await openFolderBlock(root);
    // 两参数同发(单边不问,服务端也拒绝单边)。
    expect(callsTo("/api/v1/protection/overview?spaceUid=spc-1&path=photos")).toHaveLength(1);
    // 四分区行,folder 问法的缺席词逐字(NO_BACKUP_HISTORY:任务在、关
    // 联在、一个接受点都没有——任务仍如实列出)。
    expect(root.querySelector('[data-testid="sharing-folder-protection-snapshot-reason"]')?.textContent).toBe(
      "SNAPSHOT_ENGINE_NOT_WIRED",
    );
    expect(root.querySelector('[data-testid="sharing-folder-protection-backup-state"]')?.textContent).toBe(
      en["protection.sources.absent"],
    );
    expect(root.querySelector('[data-testid="sharing-folder-protection-backup-reason"]')?.textContent).toBe(
      "NO_BACKUP_HISTORY",
    );
    const tasks = [...root.querySelectorAll('[data-testid="sharing-folder-protection-task"]')];
    expect(tasks).toHaveLength(1);
    expect(tasks[0]?.textContent).toContain("photos");
    expect(tasks[0]?.textContent).toContain("2026-10-05T09:30:00.000000000Z");
    // covering sync job 在场事实(ACTIVE run 状态词逐字)。
    expect(root.querySelector('[data-testid="sharing-folder-protection-sync-state"]')?.textContent).toBe(
      en["protection.sources.available"],
    );
    const jobs = [...root.querySelectorAll('[data-testid="sharing-folder-protection-job"]')];
    expect(jobs).toHaveLength(1);
    expect(jobs[0]?.textContent).toContain("sj-1");
    expect(jobs[0]?.textContent).toContain("RUNNING");
  });

  it("does not ask a one-sided question (empty path never fetches)", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      baseRoute()(String(input), (init?.method ?? "GET")));
    const root = document.createElement("div");
    document.body.append(root);
    renderProtectionView(root);
    await until(() => root.querySelector('[data-testid="protection-folder-load"]') !== null, "folder form");
    await until(() => (root.querySelector('[data-testid="protection-folder-space"]') as HTMLSelectElement)?.options.length === 3, "space options");
    const space = root.querySelector('[data-testid="protection-folder-space"]') as HTMLSelectElement;
    space.value = "spc-1";
    space.dispatchEvent(new Event("change"));
    (root.querySelector('[data-testid="protection-folder-load"]') as HTMLButtonElement).click();
    await new Promise((r) => setTimeout(r, 20));
    expect(callsTo("/api/v1/protection/overview?spaceUid=spc-1&path=")).toHaveLength(0);
    expect(root.querySelector('[data-testid="sharing-folder-protection"]')).toBeNull();
  });

  it("renders the folder refusal verbatim inside the block", async () => {
    const route: Route = (url, method) => {
      if (url === "/api/v1/protection/overview?spaceUid=spc-x&path=ghost" && method === "GET") {
        return jsonResponse(404, {
          error: {
            code: "NOT_FOUND",
            message: "protection: the folder's space carries no bound mount root",
            details: { spaceUid: "spc-x" },
          },
        });
      }
      return baseRoute()(url, method);
    };
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      route(String(input), (init?.method ?? "GET")));
    const root = document.createElement("div");
    document.body.append(root);
    renderProtectionView(root);
    await until(() => root.querySelector('[data-testid="protection-folder-load"]') !== null, "folder form");
    await until(() => (root.querySelector('[data-testid="protection-folder-space"]') as HTMLSelectElement)?.options.length === 3, "space options");
    const space = root.querySelector('[data-testid="protection-folder-space"]') as HTMLSelectElement;
    space.value = "spc-x";
    space.dispatchEvent(new Event("change"));
    const path = root.querySelector('[data-testid="protection-folder-path"]') as HTMLInputElement;
    path.value = "ghost";
    path.dispatchEvent(new Event("input"));
    (root.querySelector('[data-testid="protection-folder-load"]') as HTMLButtonElement).click();
    await until(
      () => root.querySelector('[data-testid="sharing-folder-protection-error"]') !== null,
      "folder block refusal",
    );
    expect(root.querySelector('[data-testid="sharing-folder-protection-error"]')?.textContent).toBe(
      "Refused: NOT_FOUND — protection: the folder's space carries no bound mount root",
    );
  });

  it("exposes the embeddable block for a Shared Folder detail host", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      baseRoute()(String(input), (init?.method ?? "GET")));
    const { renderFolderProtectionBlock } = await import("./protectionView.ts");
    const host = document.createElement("div");
    document.body.append(host);
    renderFolderProtectionBlock(host, { spaceUid: "spc-1", path: "photos" });
    await until(
      () => host.querySelector('[data-testid="sharing-folder-protection-versionHistory"]') !== null,
      "embedded block partitions",
    );
    expect(host.querySelector('[data-testid="sharing-folder-protection"]')).not.toBeNull();
    expect(host.querySelector('[data-testid="sharing-folder-protection-sync-state"]')?.textContent).toBe(
      en["protection.sources.available"],
    );
  });
});

describe("protection view: in-app filtered tasks (naslo-7m82 ②)", () => {
  const OP_ROW: OperationView = {
    uid: "op-p1",
    kind: "protection.restore.run",
    target: "bpt-new",
    state: "running",
    danger: "NORMAL",
    confirm: "NOT_REQUIRED",
    progressDone: 1,
    progressTotal: 4,
    createdAt: "2026-10-08T00:00:00Z",
    updatedAt: "2026-10-08T00:00:10Z",
  };

  beforeEach(() => {
    taskStore.getState().reset();
  });
  afterEach(() => {
    taskStore.getState().reset();
  });

  it("renders the empty word on a fresh mirror, then ONLY the protection.* rows once the mirror fills (foreign kinds never leak in)", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      baseRoute()(String(input), (init?.method ?? "GET")));
    const root = document.createElement("div");
    document.body.append(root);
    renderProtectionView(root);
    await until(() => root.querySelector('[data-testid="protection-tasks-empty"]') !== null, "tasks empty");
    taskStore.getState().setPage({
      operations: [
        OP_ROW,
        { ...OP_ROW, uid: "op-f1", kind: "files.copy", target: "spc:/a", state: "queued" },
      ],
      complete: true,
    });
    await until(() => root.querySelector('[data-testid="protection-task-row"]') !== null, "task row");
    const rows = Array.from(root.querySelectorAll('[data-testid="protection-task-row"]'));
    expect(rows.length).toBe(1);
    expect(rows[0]!.getAttribute("data-state")).toBe("running");
    expect(root.querySelector('[data-testid="protection-task-kind"]')?.textContent).toBe("protection.restore.run");
    expect(root.querySelector('[data-testid="protection-task-state"]')?.textContent).toBe(en["taskcenter.state.running"]);
    expect(root.querySelector('[data-testid="protection-task-progress"]')?.textContent).toBe("1/4");
    expect(root.querySelector('[data-testid="protection-tasks-open-center"]')).not.toBeNull();
    // No second cancel surface: the one cancel verb lives in the global center.
    expect(root.querySelector('[data-testid^="protection-task-cancel"]')).toBeNull();
  });

  it("the jump button hands over to the global center (a no-op while no shell panel is mounted — never a fabricated surface)", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      baseRoute()(String(input), (init?.method ?? "GET")));
    const root = document.createElement("div");
    document.body.append(root);
    renderProtectionView(root);
    await until(() => root.querySelector('[data-testid="protection-tasks-open-center"]') !== null, "jump button");
    expect(() => (root.querySelector('[data-testid="protection-tasks-open-center"]') as HTMLButtonElement).click()).not.toThrow();
  });
});

/* --- external backup discovery section (naslo-6yco) ----------------------- */
/*
 * The scan face over GET/POST /api/v1/protection/external/discoveries*.
 * The wire itself is pinned in api/externalDiscovery.test.ts; here the
 * five presentation disciplines are pinned:
 *
 *   1. a discovery row is NOT a registered row: it carries only the
 *      importable flag + the importVerdict word (never any "verified
 *      repository" claim), under its own section;
 *   2. the import button exists ONLY on importable rows, and a 201
 *      renders the manual-task facts verbatim (schedule {} + retention
 *      {}) with the dpt.9 note — automatic runs need an explicit schedule;
 *   3. non-importable rows render their importVerdict word VERBATIM
 *      (MIRROR_ONLY etc. — never paraphrased);
 *   4. channel rows render for EVERY channel, degraded ones included,
 *      with their reason words + counts verbatim (never hidden);
 *   5. the unwired surface renders as honest absence with its typed
 *      words verbatim (EXTERNAL_UNSUPPORTED /
 *      EXTERNAL_DISCOVERY_NOT_WIRED) — not an error box, not silence.
 */

const DISCOVERY_SCAN = {
  discoveries: [
    {
      uid: "xbk-a1",
      channel: "crontab",
      origin: "/etc/crontab",
      line: "17 3 * * * root restic backup --repo /mnt/repo /srv/photos",
      engine: "restic",
      subCommand: "backup",
      state: "PARSED",
      sources: ["/srv/photos"],
      target: "/mnt/repo",
      scheduleWord: "17 3 * * *",
      importable: true,
      importVerdict: "DISCOVERY_IMPORTABLE",
      observedAt: "2026-10-09T01:02:03Z",
    },
    {
      uid: "xbk-b2",
      channel: "crontab",
      origin: "/var/spool/cron/root",
      line: "0 4 * * * rsync -a /srv/docs /mnt/mirror",
      state: "PARSED",
      importable: false,
      importVerdict: "DISCOVERY_MIRROR_ONLY_NO_HISTORY_CONTRACT",
      observedAt: "2026-10-09T01:02:03Z",
    },
  ],
  channels: [
    { channel: "crontab", available: true, reason: "AVAILABLE", linesSeen: 2, rowsEmitted: 2, unrecognized: 0 },
    {
      channel: "rclone-config",
      available: false,
      reason: "BINARY_ABSENT",
      detail: "rclone not found on PATH",
      linesSeen: 0,
      rowsEmitted: 0,
      unrecognized: 0,
    },
  ],
};

const IMPORTED_TASK = {
  uid: "bkt-new",
  name: "photos nightly",
  source: "/srv/photos",
  target: "/mnt/repo",
  schedule: "{}",
  retention: "{}",
  enabled: false,
  createdAt: "2026-10-09T01:02:03Z",
  updatedAt: "2026-10-09T01:02:03Z",
};

function discoveryRoute(overrides?: { scan?: Route; import?: Route }): Route {
  const base = baseRoute();
  return (url, method) => {
    if (url === "/api/v1/protection/external/discoveries" && method === "GET") {
      const r = overrides?.scan;
      return r !== undefined ? r(url, method) : jsonResponse(200, DISCOVERY_SCAN);
    }
    if (url === "/api/v1/protection/external/discoveries/xbk-a1/import" && method === "POST") {
      const r = overrides?.import;
      return r !== undefined ? r(url, method) : jsonResponse(201, IMPORTED_TASK);
    }
    return base(url, method);
  };
}

async function openWithDiscovery(route: Route): Promise<HTMLElement> {
  fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
    route(String(input), (init?.method ?? "GET")));
  const root = document.createElement("div");
  document.body.append(root);
  renderProtectionView(root);
  await until(() => root.querySelector('[data-testid="protection-discovery-row"]') !== null, "discovery rows");
  return root;
}

describe("external backup discovery: discovery rows are findings, not registered rows", () => {
  it("renders line/meta/facts verbatim with only importable+verdict annotations, import button only on the importable row", async () => {
    const root = await openWithDiscovery(discoveryRoute());
    const section = root.querySelector('[data-testid="protection-discovery"]')!;
    // 纪律①: the standing note is the honest semantics copy (发现行不是
    // 登记行 — unverified, never merged into registered repositories).
    expect(root.querySelector('[data-testid="protection-discovery-note"]')?.textContent).toBe(
      en["protection.discovery.note"],
    );
    const rows = [...root.querySelectorAll('[data-testid="protection-discovery-row"]')];
    expect(rows.map((r) => r.getAttribute("data-importable"))).toEqual(["true", "false"]);
    expect(rows[0]!.getAttribute("data-uid")).toBe("xbk-a1");
    // 逐字原文 + 出处/状态元行(PARSED 词、engine、subCommand)。
    expect(rows[0]!.querySelector('[data-testid="protection-discovery-row-line"]')?.textContent).toBe(
      "17 3 * * * root restic backup --repo /mnt/repo /srv/photos",
    );
    expect(rows[0]!.querySelector('[data-testid="protection-discovery-row-meta"]')?.textContent).toBe(
      "crontab · /etc/crontab · PARSED · restic · backup",
    );
    expect(rows[0]!.querySelector('[data-testid="protection-discovery-row-sources"]')?.textContent).toBe(
      `Sources: /srv/photos`,
    );
    expect(rows[0]!.querySelector('[data-testid="protection-discovery-row-target"]')?.textContent).toBe(
      "Target: /mnt/repo",
    );
    expect(rows[0]!.querySelector('[data-testid="protection-discovery-row-schedule"]')?.textContent).toBe(
      "Schedule word: 17 3 * * *", // 宿主本地时间词原样
    );
    // 纪律③: verdict words verbatim on every row (importable one too).
    const verdicts = rows.map((r) => r.querySelector('[data-testid="protection-discovery-row-verdict"]')?.textContent);
    expect(verdicts).toEqual(["DISCOVERY_IMPORTABLE", "DISCOVERY_MIRROR_ONLY_NO_HISTORY_CONTRACT"]);
    // 纪律②: the import button exists ONLY on the importable row.
    const buttons = [...root.querySelectorAll('[data-testid="protection-discovery-import"]')];
    expect(buttons.length).toBe(1);
    expect(buttons[0]!.getAttribute("data-uid")).toBe("xbk-a1");
    expect(rows[1]!.querySelector('[data-testid="protection-discovery-import"]')).toBeNull();
    // The section stays the discovery face: no registered/verified claim exists.
    expect(section.querySelector('[data-testid="protection-discovery-registered"]')).toBeNull();
  });
});

describe("external backup discovery: channel rows are honest", () => {
  it("renders every channel — degraded ones stay on screen with reason words + counts verbatim", async () => {
    const root = await openWithDiscovery(discoveryRoute());
    const channels = [...root.querySelectorAll('[data-testid="protection-discovery-channel"]')];
    expect(channels.length).toBe(2); // 不静默隐藏通道
    expect(channels[0]!.getAttribute("data-channel")).toBe("crontab");
    expect(channels[0]!.querySelector('[data-testid="protection-discovery-channel-name"]')?.textContent).toBe("crontab");
    expect(channels[0]!.querySelector('[data-testid="protection-discovery-channel-state"]')?.textContent).toBe(
      en["protection.sources.available"],
    );
    expect(channels[0]!.querySelector('[data-testid="protection-discovery-channel-reason"]')?.textContent).toBe(
      "AVAILABLE",
    );
    expect(channels[0]!.querySelector('[data-testid="protection-discovery-channel-counts"]')?.textContent).toBe(
      "lines=2 rows=2 unrecognized=0",
    );
    expect(channels[1]!.getAttribute("data-channel")).toBe("rclone-config");
    expect(channels[1]!.querySelector('[data-testid="protection-discovery-channel-state"]')?.textContent).toBe(
      en["protection.sources.absent"],
    );
    expect(channels[1]!.querySelector('[data-testid="protection-discovery-channel-reason"]')?.textContent).toBe(
      "BINARY_ABSENT", // 降级词逐字
    );
    expect(channels[1]!.querySelector('[data-testid="protection-discovery-channel-detail"]')?.textContent).toBe(
      "rclone not found on PATH",
    );
  });
});

describe("external backup discovery: unwired is honest absence", () => {
  it("renders the typed 409 words verbatim — not an error box, not silence, no invented rows", async () => {
    const route = discoveryRoute({
      scan: () =>
        jsonResponse(409, {
          error: {
            code: "EXTERNAL_UNSUPPORTED",
            message: "external backup discovery is not available: no channels are wired",
            details: { reason: "EXTERNAL_DISCOVERY_NOT_WIRED" },
          },
        }),
    });
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      route(String(input), (init?.method ?? "GET")));
    const root = document.createElement("div");
    document.body.append(root);
    renderProtectionView(root);
    await until(() => root.querySelector('[data-testid="protection-discovery-unwired"]') !== null, "unwired box");
    // 纪律⑤: the words are the answer, byte for byte.
    expect(root.querySelector('[data-testid="protection-discovery-unwired-state"]')?.textContent).toBe(
      en["protection.sources.absent"],
    );
    expect(root.querySelector('[data-testid="protection-discovery-unwired-code"]')?.textContent).toBe(
      "EXTERNAL_UNSUPPORTED",
    );
    expect(root.querySelector('[data-testid="protection-discovery-unwired-reason"]')?.textContent).toBe(
      "EXTERNAL_DISCOVERY_NOT_WIRED",
    );
    expect(root.querySelector('[data-testid="protection-discovery-unwired-note"]')?.textContent).toBe(
      en["protection.discovery.unwired"],
    );
    // Absence is not failure: no error box, and no fabricated channel/row lists.
    expect(root.querySelector('[data-testid="protection-discovery-error"]')).toBeNull();
    expect(root.querySelector('[data-testid="protection-discovery-channel"]')).toBeNull();
    expect(root.querySelector('[data-testid="protection-discovery-row"]')).toBeNull();
  });

  it("renders other scan refusals as the typed refusal box, verbatim", async () => {
    const route = discoveryRoute({
      scan: () => jsonResponse(500, { error: { code: "INTERNAL", message: "boom" } }),
    });
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      route(String(input), (init?.method ?? "GET")));
    const root = document.createElement("div");
    document.body.append(root);
    renderProtectionView(root);
    await until(() => root.querySelector('[data-testid="protection-discovery-error"]') !== null, "scan refusal");
    expect(root.querySelector('[data-testid="protection-discovery-error"]')?.textContent).toContain(
      "Refused: INTERNAL — boom",
    );
    expect(root.querySelector('[data-testid="protection-discovery-unwired"]')).toBeNull();
  });
});

describe("external backup discovery: import loop", () => {
  it("POSTs {name}-only, then renders the manual-task facts and the dpt.9 note verbatim", async () => {
    const root = await openWithDiscovery(discoveryRoute());
    vi.mocked(promptDialog).mockResolvedValue("photos nightly");
    (root.querySelector('[data-testid="protection-discovery-import"]') as HTMLButtonElement).click();

    await until(() => callsTo("/api/v1/protection/external/discoveries/xbk-a1/import").length === 1, "import POST");
    const call = callsTo("/api/v1/protection/external/discoveries/xbk-a1/import")[0]!;
    expect(JSON.parse(String(call.init.body))).toEqual({ name: "photos nightly" }); // 客户端零携带其余字段
    expect(headerOf(call, CSRF_HEADER_NAME)).toBe("csrf-abc-123");
    expect(headerOf(call, "Idempotency-Key")).toBeTruthy();

    await until(() => root.querySelector('[data-testid="protection-discovery-imported"]') !== null, "imported panel");
    expect(root.querySelector('[data-testid="protection-discovery-imported-task"]')?.textContent).toBe(
      "photos nightly · bkt-new",
    );
    // dpt.9 事实逐字: 手动日程 + 保留关闭。
    expect(root.querySelector('[data-testid="protection-discovery-imported-facts"]')?.textContent).toBe(
      "schedule {} · retention {}",
    );
    expect(root.querySelector('[data-testid="protection-discovery-imported-note"]')?.textContent).toBe(
      en["protection.discovery.importedNote"],
    );
  });

  it("renders a verdict-word import refusal verbatim (row drifted at import time)", async () => {
    const route = discoveryRoute({
      import: () =>
        jsonResponse(409, {
          error: {
            code: "EXTERNAL_UNSUPPORTED",
            message: "external discovery: row is not importable (re-judged live)",
            details: { reason: "DISCOVERY_REPO_FORM_ABSENT", uid: "xbk-a1" },
          },
        }),
    });
    const root = await openWithDiscovery(route);
    vi.mocked(promptDialog).mockResolvedValue("photos nightly");
    (root.querySelector('[data-testid="protection-discovery-import"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="protection-discovery-import-error"]') !== null, "import refusal");
    expect(root.querySelector('[data-testid="protection-discovery-import-error"]')?.textContent).toContain(
      "Refused: EXTERNAL_UNSUPPORTED — external discovery: row is not importable (re-judged live)",
    );
    // 判定词在详情折叠里逐字上屏。
    const entries = [...root.querySelectorAll('[data-testid="protection-discovery-import-error-details-entry"]')];
    expect(entries.map((e) => e.textContent)).toContain("reason: DISCOVERY_REPO_FORM_ABSENT");
    expect(root.querySelector('[data-testid="protection-discovery-imported"]')).toBeNull();
  });
});

describe("sync admin block (naslo-8u8d, §8.2 + §G11)", () => {
  it("mounts the sync admin face inside the Data Protection tab — its reads fire, refusals render in place", async () => {
    const route = baseRoute();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      route(String(input), (init?.method ?? "GET")));
    const root = document.createElement("div");
    document.body.append(root);
    renderProtectionView(root);
    // The persistent host exists and the sync view mounted into it.
    await until(() => root.querySelector('[data-testid="protection-sync-host"]') !== null, "sync host");
    await until(() => root.querySelector('[data-testid="sync-admin"]') !== null, "sync admin section");
    // Both sync reads fired on mount.
    await until(() => callsTo("/api/v1/sync/endpoints").length >= 1, "endpoints read");
    await until(() => callsTo("/api/v1/sync/jobs").length >= 1, "jobs read");
    // The base route table answers 404 for the sync routes: the honest
    // typed refusal renders INSIDE the sync block (never silence, never a
    // crash of the surrounding protection faces).
    await until(() => root.querySelector('[data-testid="sync-endpoints-error"]') !== null, "endpoints refusal");
    expect(root.querySelector('[data-testid="sync-endpoints-error"]')?.textContent).toContain(
      "Refused: NOT_FOUND",
    );
    // The overview sync card carries the entry jump into the sync block.
    expect(root.querySelector('[data-testid="protection-overview-sync-manage"]')).not.toBeNull();
    // The protection tab's own faces are untouched.
    expect(root.querySelector('[data-testid="protection-overview"]')).not.toBeNull();
  });
});

describe("backup task manual run (naslo-y6b1)", () => {
  it("Run Now posts the idempotency key, answers 202, and observes the operation row", async () => {
    let runPolls = 0;
    const route: Route = (url, method) => {
      if (url === "/api/v1/protection/overview" && method === "GET") {
        return jsonResponse(200, {
          scope: "global",
          snapshot: { partition: "snapshot", available: false, reason: "SNAPSHOT_ENGINE_NOT_WIRED" },
          backup: {
            status: { partition: "backup", available: true },
            lastActivity: "2026-10-05T09:30:00.000000000Z",
            tasks: [{ uid: "bt-1", name: "photos", source: "spc-1", enabled: true }],
          },
          sync: { status: { partition: "sync", available: false, reason: "SYNC_SURFACE_NOT_WIRED" }, jobs: [] },
          versionHistory: { status: { partition: "versionHistory", available: false }, sources: [] },
        });
      }
      if (url === "/api/v1/backup/tasks/bt-1/run" && method === "POST") {
        return jsonResponse(202, {
          uid: "op-brun-1",
          kind: "protection.backup.run",
          target: "bt-1",
          state: "queued",
          danger: "NORMAL",
          confirm: "NOT_REQUIRED",
        });
      }
      if (url === "/api/v1/operations/op-brun-1" && method === "GET") {
        runPolls += 1;
        return jsonResponse(200, {
          uid: "op-brun-1",
          kind: "protection.backup.run",
          target: "bt-1",
          state: runPolls > 1 ? "succeeded" : "running",
          danger: "NORMAL",
          confirm: "NOT_REQUIRED",
          progressDone: 0,
          progressTotal: 0,
          createdAt: "2026-10-05T09:31:00.000000000Z",
          updatedAt: "2026-10-05T09:31:00.000000000Z",
        });
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route for ${method} ${url}` } });
    };
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      route(String(input), init?.method ?? "GET"));
    const root = document.createElement("div");
    document.body.append(root);
    renderProtectionView(root);
    await until(
      () => root.querySelectorAll('[data-testid="protection-overview-backup-task"]').length === 1,
      "backup task row",
    );
    (root.querySelector('[data-testid="protection-backup-run"]') as HTMLButtonElement).click();
    await until(() => callsTo("/api/v1/backup/tasks/bt-1/run").length === 1, "run request");
    const run = calls().find((c) => c.url === "/api/v1/backup/tasks/bt-1/run")!;
    expect(run.init.method).toBe("POST");
    expect((run.init.headers as Record<string, string> | undefined)?.["Idempotency-Key"]).not.toBe("");
    await until(
      () => root.querySelector('[data-testid="protection-backup-run-status"]')?.getAttribute("data-word") === "final",
      "terminal status",
    );
    expect(root.querySelector('[data-testid="protection-backup-run-status"]')?.textContent).toContain(
      en["backup.control.status.done"],
    );
    expect(runPolls).toBeGreaterThanOrEqual(2);
  });

  it("detaching the view stops the run observation loop: no read after the root leaves the tree (naslo-wpih)", async () => {
    let runPolls = 0;
    const route: Route = (url, method) => {
      if (url === "/api/v1/protection/overview" && method === "GET") {
        return jsonResponse(200, {
          scope: "global",
          snapshot: { partition: "snapshot", available: false, reason: "SNAPSHOT_ENGINE_NOT_WIRED" },
          backup: {
            status: { partition: "backup", available: true },
            lastActivity: "2026-10-05T09:30:00.000000000Z",
            tasks: [{ uid: "bt-1", name: "photos", source: "spc-1", enabled: true }],
          },
          sync: { status: { partition: "sync", available: false, reason: "SYNC_SURFACE_NOT_WIRED" }, jobs: [] },
          versionHistory: { status: { partition: "versionHistory", available: false }, sources: [] },
        });
      }
      if (url === "/api/v1/backup/tasks/bt-1/run" && method === "POST") {
        return jsonResponse(202, {
          uid: "op-brun-1",
          kind: "protection.backup.run",
          target: "bt-1",
          state: "queued",
          danger: "NORMAL",
          confirm: "NOT_REQUIRED",
        });
      }
      if (url === "/api/v1/operations/op-brun-1" && method === "GET") {
        // Never settles: only the guards (abort / view liveness) may end
        // the loop.
        runPolls += 1;
        return jsonResponse(200, {
          uid: "op-brun-1",
          kind: "protection.backup.run",
          target: "bt-1",
          state: "running",
          danger: "NORMAL",
          confirm: "NOT_REQUIRED",
          progressDone: 0,
          progressTotal: 0,
          createdAt: "2026-10-05T09:31:00.000000000Z",
          updatedAt: "2026-10-05T09:31:00.000000000Z",
        });
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route for ${method} ${url}` } });
    };
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      route(String(input), init?.method ?? "GET"));
    const root = document.createElement("div");
    document.body.append(root);
    renderProtectionView(root);
    await until(
      () => root.querySelectorAll('[data-testid="protection-overview-backup-task"]').length === 1,
      "backup task row",
    );
    (root.querySelector('[data-testid="protection-backup-run"]') as HTMLButtonElement).click();
    // Fake timers arm BEFORE the click (naslo-l0co precedent): the run
    // POST and the FIRST observation resolve as fetch-mock microtasks,
    // every poll continuation is then a FAKE timer — so the detach below
    // faces the loop on the injected axis, not a stray real 750ms sleep.
    vi.useFakeTimers();
    try {
      for (let i = 0; i < 80; i++) await Promise.resolve();
      expect(runPolls).toBe(1); // first read done; next sleep is armed
      // Switch away from the Settings tab: the shell drops the view's
      // root. The 750ms loop must die with the tree — no further GET
      // after the root leaves the DOM, however much time passes.
      root.remove();
      await vi.advanceTimersByTimeAsync(750);
      for (let i = 0; i < 20; i++) await Promise.resolve();
      expect(runPolls).toBe(1);
      await vi.advanceTimersByTimeAsync(750 * 10);
      for (let i = 0; i < 20; i++) await Promise.resolve();
      expect(runPolls).toBe(1);
    } finally {
      vi.useRealTimers();
    }
  });

  it("a typed 403 renders verbatim in the run error box", async () => {
    const route: Route = (url, method) => {
      if (url === "/api/v1/protection/overview" && method === "GET") {
        return jsonResponse(200, {
          scope: "global",
          snapshot: { partition: "snapshot", available: false, reason: "SNAPSHOT_ENGINE_NOT_WIRED" },
          backup: {
            status: { partition: "backup", available: true },
            tasks: [{ uid: "bt-1", name: "photos", source: "spc-1", enabled: true }],
          },
          sync: { status: { partition: "sync", available: false, reason: "SYNC_SURFACE_NOT_WIRED" }, jobs: [] },
          versionHistory: { status: { partition: "versionHistory", available: false }, sources: [] },
        });
      }
      if (url === "/api/v1/backup/tasks/bt-1/run" && method === "POST") {
        return jsonResponse(403, {
          error: {
            code: "PERMISSION_DENIED",
            message: "backup: task manual run requires the admin role",
          },
        });
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route for ${method} ${url}` } });
    };
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      route(String(input), init?.method ?? "GET"));
    const root = document.createElement("div");
    document.body.append(root);
    renderProtectionView(root);
    await until(
      () => root.querySelectorAll('[data-testid="protection-overview-backup-task"]').length === 1,
      "backup task row",
    );
    (root.querySelector('[data-testid="protection-backup-run"]') as HTMLButtonElement).click();
    await until(
      () => root.querySelector('[data-testid="protection-backup-run-error"]') !== null &&
        (root.querySelector('[data-testid="protection-backup-run-error"]') as HTMLElement).hidden === false,
      "run error box",
    );
    expect(root.querySelector('[data-testid="protection-backup-run-error"]')?.textContent).toContain(
      "backup: task manual run requires the admin role",
    );
  });
});

describe("backup task orphan segment (naslo-y7nqz)", () => {
  const ORPHANS_OVERVIEW = {
    scope: "global",
    snapshot: { partition: "snapshot", available: false, reason: "SNAPSHOT_ENGINE_NOT_WIRED" },
    backup: {
      status: { partition: "backup", available: true },
      lastActivity: "2026-11-19T09:30:00.000000000Z",
      tasks: [{ uid: "bt-1", name: "photos", source: "spc-1", enabled: true }],
    },
    sync: { status: { partition: "sync", available: false, reason: "SYNC_SURFACE_NOT_WIRED" }, jobs: [] },
    versionHistory: { status: { partition: "versionHistory", available: false }, sources: [] },
  };

  it("renders the OPEN badge and per-row discovery time / disposal state verbatim", async () => {
    const route: Route = (url, method) => {
      if (url === "/api/v1/protection/overview" && method === "GET") {
        return jsonResponse(200, ORPHANS_OVERVIEW);
      }
      if (url === "/api/v1/backup/tasks/bt-1/orphans" && method === "GET") {
        return jsonResponse(200, {
          taskUid: "bt-1",
          orphans: [
            {
              uid: "bos-9a8b7c6d5e4f0123456789",
              snapshotId: "ef".repeat(32),
              runKey: "bt-1@manual-2",
              discoveredAt: "2026-11-18T08:00:00.000000000Z",
              state: "RECLAIMED",
              note: "reclaimed by usr-alice (operation op-1)",
            },
            {
              uid: "bos-0f1e2d3c4b5a697812345678",
              snapshotId: "cd".repeat(32),
              slot: "hourly",
              runKey: "bt-1@2026-11-19T09:00:00Z",
              discoveredAt: "2026-11-19T09:05:00.000000000Z",
              state: "OPEN",
            },
          ],
          openCount: 1,
        });
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route for ${method} ${url}` } });
    };
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      route(String(input), init?.method ?? "GET"));
    const root = document.createElement("div");
    document.body.append(root);
    renderProtectionView(root);
    await until(
      () => root.querySelector('[data-testid="protection-backup-orphans"]') !== null,
      "orphan segment",
    );
    expect(callsTo("/api/v1/backup/tasks/bt-1/orphans")).toHaveLength(1);
    const seg = root.querySelector('[data-testid="protection-backup-orphans"]')!;
    expect(seg.textContent).toContain(en["backup.orphans.title"]);
    // The badge counts OPEN rows only, and the count is the i18n catalog copy.
    expect(root.querySelector('[data-testid="protection-backup-orphans-open"]')?.textContent).toBe(
      en["backup.orphans.openBadge"].replace("{count}", "1"),
    );
    const rows = root.querySelectorAll('[data-testid="protection-backup-orphan-row"]');
    expect(rows).toHaveLength(2);
    // Discovery time + disposal state are wire facts, verbatim (state
    // words OPEN/RECLAIMED are never translated into invented copy); the
    // settled note carries the audit trail.
    expect(rows[0]?.textContent).toBe(
      "2026-11-18T08:00:00.000000000Z · RECLAIMED · reclaimed by usr-alice (operation op-1)",
    );
    expect(rows[1]?.textContent).toBe("2026-11-19T09:05:00.000000000Z · OPEN");
  });

  it("empty answers render honest absence and typed refusals render verbatim (never silence)", async () => {
    const overview = {
      ...ORPHANS_OVERVIEW,
      backup: {
        ...ORPHANS_OVERVIEW.backup,
        tasks: [
          { uid: "bt-1", name: "quiet", source: "spc-1", enabled: true },
          { uid: "bt-2", name: "refused", source: "spc-1", enabled: true },
        ],
      },
    };
    const route: Route = (url, method) => {
      if (url === "/api/v1/protection/overview" && method === "GET") {
        return jsonResponse(200, overview);
      }
      if (url === "/api/v1/backup/tasks/bt-1/orphans" && method === "GET") {
        return jsonResponse(200, { taskUid: "bt-1", orphans: [], openCount: 0 });
      }
      if (url === "/api/v1/backup/tasks/bt-2/orphans" && method === "GET") {
        return jsonResponse(404, { error: { code: "NOT_FOUND", message: "backup: orphan read channel lost" } });
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route for ${method} ${url}` } });
    };
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      route(String(input), init?.method ?? "GET"));
    const root = document.createElement("div");
    document.body.append(root);
    renderProtectionView(root);
    await until(() => callsTo("/api/v1/backup/tasks/bt-2/orphans").length === 1, "second orphan read");
    const rows = root.querySelectorAll('[data-testid="protection-overview-backup-task"]');
    expect(rows).toHaveLength(2);
    // bt-1 answered empty: honest absence — no segment, no invented rows.
    const quiet = rows[0]!;
    expect(quiet.querySelector('[data-testid="protection-backup-orphans"]')).toBeNull();
    // bt-2's typed refusal renders verbatim inside its own row (the rest
    // of the faces stay untouched — a refusal is never a crash).
    const refused = rows[1]!;
    expect(refused.querySelector('[data-testid="protection-backup-orphans-error"]')?.textContent).toContain(
      "Refused: NOT_FOUND",
    );
    expect(root.querySelector('[data-testid="protection-overview"]')).not.toBeNull();
  });
});
