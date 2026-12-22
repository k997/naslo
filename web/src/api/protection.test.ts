/*
 * Protection-overview plane wire-pin tests (naslo-dpt.3). Every assertion
 * pins ONE wire fact against internal/api/protection_overview.go — the Go
 * file is the contract; if either side drifts these go red by
 * construction:
 *
 *  - route (protection_overview.go Handler): GET overview, global when
 *    unaddressed, folder when spaceUid+path are BOTH given (query string
 *    percent-encoded);
 *  - ProtectionOverviewView decoded field-for-field: scope echo, folder
 *    echo (spaceUid/path), four partitions under their wire keys
 *    (snapshot/backup/sync/versionHistory);
 *  - absence reasons pass through verbatim (SNAPSHOT_ENGINE_NOT_WIRED /
 *    NO_BACKUP_TASKS / SYNC_SURFACE_NOT_WIRED / NO_SYNC_COVERAGE) — the
 *    aggregate never claims "all is well" client-side either;
 *  - lastActivity stays absent when a task never ran (no zero-value
 *    fabrication); deleteAuthorized stays present even when false;
 *  - typed refusals surface verbatim as ApiError (422 SCHEMA_INVALID for
 *    one-sided addressing — the client cannot even ask that question by
 *    shape, the server is still the judge).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  BACKUP_TASK_ORPHANS_PATH,
  listBackupOrphans,
  PROTECTION_OVERVIEW_PATH,
  protectionOverview,
} from "./protection.ts";
import { ApiError, CSRF_COOKIE_NAME } from "./client.ts";

type FetchCall = { url: string; init: RequestInit };

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function lastCall(): FetchCall {
  const calls = fetchMock.mock.calls;
  const last = calls[calls.length - 1];
  if (last === undefined) throw new Error("no fetch call recorded");
  return { url: String(last[0]), init: last[1] as RequestInit };
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
});

describe("protection overview wire pin", () => {
  it("GETs /api/v1/protection/overview (global) and decodes the four partitions", async () => {
    const view = {
      scope: "global",
      snapshot: { partition: "snapshot", available: false, reason: "SNAPSHOT_ENGINE_NOT_WIRED" },
      backup: {
        status: { partition: "backup", available: false, reason: "NO_BACKUP_TASKS" },
        tasks: [],
      },
      sync: {
        status: { partition: "sync", available: false, reason: "SYNC_SURFACE_NOT_WIRED" },
        jobs: [],
      },
      versionHistory: {
        status: { partition: "versionHistory", available: false },
        sources: [
          { source: "snapshot", available: false, reason: "SNAPSHOT_ENGINE_NOT_WIRED" },
          { source: "backup", available: false, reason: "NO_BACKUP_TASKS" },
        ],
      },
    };
    fetchMock.mockImplementation(async () => jsonResponse(200, view));
    const res = await protectionOverview();
    const { url, init } = lastCall();
    expect(PROTECTION_OVERVIEW_PATH).toBe("/api/v1/protection/overview");
    expect(url).toBe("/api/v1/protection/overview"); // protection_overview.go literal
    expect(init.method).toBe("GET");
    expect(res.scope).toBe("global");
    expect(res.spaceUid).toBeUndefined(); // global answer carries no folder echo
    expect(res.snapshot.reason).toBe("SNAPSHOT_ENGINE_NOT_WIRED"); // verbatim
    expect(res.backup.status.reason).toBe("NO_BACKUP_TASKS");
    expect(res.sync.status.reason).toBe("SYNC_SURFACE_NOT_WIRED");
    expect(res.versionHistory.sources).toHaveLength(2); // dpt.2 sources gate
    expect(res.versionHistory.sources[0]?.reason).toBe("SNAPSHOT_ENGINE_NOT_WIRED");
  });

  it("GETs the folder question with BOTH parameters and echoes them", async () => {
    const view = {
      scope: "folder",
      spaceUid: "spc-1",
      path: "photos/nested",
      snapshot: { partition: "snapshot", available: true },
      backup: {
        status: { partition: "backup", available: false, reason: "NO_BACKUP_COVERAGE" },
        tasks: [],
      },
      sync: {
        status: { partition: "sync", available: false, reason: "NO_SYNC_COVERAGE" },
        jobs: [],
      },
      versionHistory: {
        status: { partition: "versionHistory", available: false },
        sources: [
          { source: "snapshot", available: true },
          { source: "backup", available: false, reason: "NO_BACKUP_COVERAGE" },
        ],
      },
    };
    fetchMock.mockImplementation(async () => jsonResponse(200, view));
    const res = await protectionOverview({ spaceUid: "spc-1", path: "photos/nested" });
    const { url } = lastCall();
    expect(url).toBe(
      "/api/v1/protection/overview?spaceUid=spc-1&path=photos%2Fnested",
    );
    expect(res.scope).toBe("folder");
    expect(res.path).toBe("photos/nested"); // canonicalized echo from the server
    expect(res.backup.status.reason).toBe("NO_BACKUP_COVERAGE"); // folder word verbatim
    expect(res.sync.status.reason).toBe("NO_SYNC_COVERAGE");
  });

  it("decodes presence facts verbatim: task lastActivity, job deleteAuthorized false stays present", async () => {
    const view = {
      scope: "folder",
      spaceUid: "spc-1",
      path: "photos",
      snapshot: { partition: "snapshot", available: true },
      backup: {
        status: { partition: "backup", available: true },
        lastActivity: "2026-10-05T09:30:00.000000000Z",
        tasks: [
          {
            uid: "bkt-1",
            name: "photos",
            source: "/mnt/data/photos",
            enabled: true,
            lastActivity: "2026-10-05T09:30:00.000000000Z",
          },
          { uid: "bkt-2", name: "never-ran", source: "/mnt/data/docs", enabled: false },
        ],
      },
      sync: {
        status: { partition: "sync", available: true },
        jobs: [
          {
            uid: "sj-1",
            direction: "PUSH",
            mode: "MIRROR_MIRROR",
            sourceSpaceUid: "spc-1",
            sourceScope: "photos",
            destSpaceUid: "spc-2",
            destScope: "mirror",
            activeRunState: "RUNNING",
            openConflicts: 2,
            deleteAuthorized: false,
          },
        ],
      },
      versionHistory: {
        status: { partition: "versionHistory", available: true },
        sources: [
          { source: "snapshot", available: true },
          { source: "backup", available: true },
        ],
      },
    };
    fetchMock.mockImplementation(async () => jsonResponse(200, view));
    const res = await protectionOverview({ spaceUid: "spc-1", path: "photos" });
    expect(res.backup.tasks[0]?.lastActivity).toBe("2026-10-05T09:30:00.000000000Z");
    expect(res.backup.tasks[1]?.lastActivity).toBeUndefined(); // never ran: absent, not zero
    expect(res.sync.jobs[0]?.deleteAuthorized).toBe(false); // false is a fact, stays present
    expect(res.sync.jobs[0]?.openConflicts).toBe(2);
  });

  it("surfaces typed refusals verbatim (422 SCHEMA_INVALID, one-sided addressing judged server-side)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(422, {
        error: {
          code: "SCHEMA_INVALID",
          message: "protection: spaceUid and path must be provided together",
          details: { field: "path" },
        },
      }),
    );
    const err = await protectionOverview({ spaceUid: "spc-1", path: "" }).catch(
      (e) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).status).toBe(422);
    expect((err as ApiError).code).toBe("SCHEMA_INVALID");
    expect((err as ApiError).wire.message).toContain(
      "must be provided together",
    );
  });
});

describe("backup task orphan segment wire pin (naslo-y7nqz)", () => {
  it("GETs /api/v1/backup/tasks/{taskUid}/orphans and decodes rows field-for-field", async () => {
    const view = {
      taskUid: "bkt-1",
      orphans: [
        {
          uid: "bos-9a8b7c6d5e4f0123456789",
          snapshotId: "efefefefefefefefefefefefefefefefefefefefefefefefefefefefefefefef",
          runKey: "bkt-1@manual-2",
          discoveredAt: "2026-11-18T08:00:00.000000000Z",
          state: "RECLAIMED",
          note: "reclaimed by usr-alice (operation op-1)",
        },
        {
          uid: "bos-0f1e2d3c4b5a697812345678",
          snapshotId: "cdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcd",
          slot: "hourly",
          runKey: "bkt-1@2026-11-19T09:00:00Z",
          discoveredAt: "2026-11-19T09:05:00.000000000Z",
          state: "OPEN",
        },
      ],
      openCount: 1,
    };
    fetchMock.mockImplementation(async () => jsonResponse(200, view));
    const res = await listBackupOrphans("bkt-1");
    const { url, init } = lastCall();
    expect(BACKUP_TASK_ORPHANS_PATH).toBe("/api/v1/backup/tasks/{taskUid}/orphans");
    expect(url).toBe("/api/v1/backup/tasks/bkt-1/orphans"); // backup.go literal
    expect(init.method).toBe("GET"); // pure read: no body, no idempotency key
    expect(init.body).toBeUndefined();
    // State words are wire facts, verbatim; slot absent = manual run;
    // note absent = not yet settled.
    expect(res.taskUid).toBe("bkt-1");
    expect(res.openCount).toBe(1); // only the OPEN row counts
    expect(res.orphans[0]?.state).toBe("RECLAIMED");
    expect(res.orphans[0]?.note).toBe("reclaimed by usr-alice (operation op-1)");
    expect(res.orphans[0]?.slot).toBeUndefined();
    expect(res.orphans[1]?.state).toBe("OPEN");
    expect(res.orphans[1]?.slot).toBe("hourly");
    expect(res.orphans[1]?.note).toBeUndefined();
    expect(res.orphans[1]?.runKey).toBe("bkt-1@2026-11-19T09:00:00Z");
  });

  it("the honest empty answer decodes to an empty segment (unauthorized and unknown tasks look identical)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { taskUid: "bkt-1", orphans: [], openCount: 0 }),
    );
    const res = await listBackupOrphans("bkt-1");
    expect(res.orphans).toHaveLength(0);
    expect(res.openCount).toBe(0);
  });
});
