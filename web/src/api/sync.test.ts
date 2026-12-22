/*
 * Sync v1 plane wire-pin tests (naslo-8u8d) over internal/api/sync.go +
 * sync_endpoints.go + sync_rebaseline.go — the Go files are the single
 * source of truth (contract openapi.yaml:2143-2318 + schemas :6416-6713);
 * these pins go red by construction if either side drifts:
 *
 *  - routes (sync.go Handler):
 *      GET    /api/v1/sync/jobs                              (keyset page)
 *      POST   /api/v1/sync/jobs                              (admin create)
 *      GET    /api/v1/sync/jobs/{jobUid}/conflicts           (OPEN conflicts)
 *      POST   /api/v1/sync/jobs/{jobUid}/conflicts/resolve   (admin Plan, Idempotency-Key)
 *      GET    /api/v1/sync/jobs/{jobUid}/preview             (mirror diff, read)
 *      POST   /api/v1/sync/jobs/{jobUid}/authorize-deletion  (admin, {} body)
 *      POST   /api/v1/sync/jobs/{jobUid}/rebaseline          (admin, {} body)
 *      GET    /api/v1/sync/endpoints                         (registry list)
 *      POST   /api/v1/sync/endpoints                         (admin register, TOFU)
 *      DELETE /api/v1/sync/endpoints/{uid}                   (admin, 204)
 *      GET    /api/v1/sync/endpoints/{uid}/capabilities      (three-state probe)
 *  - the answers decode field-for-field (api.Sync*View shapes); empty sets
 *    arrive as [] and stay [];
 *  - vocabulary travels as the server's words VERBATIM (ONE_WAY/TWO_WAY,
 *    FAIL, KEEP_REMOTE/MIRROR, MIRROR_UPDATE/MIRROR_MIRROR, decisions
 *    KEEP_REMOTE/KEEP_BOTH/MANUAL, outcomes RESOLVED/PENDING/FAILED,
 *    preview actions, verdicts CAPABILITIES_PROVEN /
 *    ENDPOINT_CAPABILITY_UNSUPPORTED / ENDPOINT_UNAVAILABLE,
 *    authMethods PASSWORD/PRIVATE_KEY) — the client word lists are CLOSED;
 *  - the admin gate answers typed 403 PERMISSION_DENIED and passes through
 *    verbatim (never retried, never paraphrased);
 *  - credentials ride the REGISTER request body only; the registry view
 *    shape has NO credential field (write-only fact — a response carrying
 *    one would be a wire drift the type system cannot see, so the pin
 *    asserts the decoded view's exact key set instead);
 *  - authorize-deletion and rebaseline post the literal `{}` command body
 *    (无字段命令体 — sync_rebaseline.go: "无字段" is the JSON document {},
 *    not an empty body; strict decode rejects anything else).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  SYNC_AUTHORIZE_DELETION_PATH,
  SYNC_CAPABILITIES_PATH,
  SYNC_CONFLICTS_PATH,
  SYNC_ENDPOINTS_PATH,
  SYNC_ENDPOINT_PATH,
  SYNC_JOB_REBASELINE_PATH,
  SYNC_JOBS_PATH,
  SYNC_JOB_PREVIEW_PATH,
  SYNC_RESOLVE_PATH,
  SYNC_DIRECTION_ONE_WAY,
  SYNC_DIRECTION_TWO_WAY,
  SYNC_CONFLICT_FAIL,
  SYNC_DELETE_KEEP_REMOTE,
  SYNC_DELETE_MIRROR,
  SYNC_MODE_MIRROR_UPDATE,
  SYNC_MODE_MIRROR_MIRROR,
  SYNC_DECISION_KEEP_REMOTE,
  SYNC_DECISION_KEEP_BOTH,
  SYNC_DECISION_MANUAL,
  SYNC_OUTCOME_RESOLVED,
  SYNC_OUTCOME_PENDING,
  SYNC_OUTCOME_FAILED,
  SYNC_VERDICT_PROVEN,
  SYNC_VERDICT_UNSUPPORTED,
  SYNC_VERDICT_UNAVAILABLE,
  SYNC_AUTH_PASSWORD,
  SYNC_AUTH_PRIVATE_KEY,
  listSyncJobs,
  createSyncJob,
  listSyncConflicts,
  resolveSyncConflicts,
  getSyncPreview,
  authorizeSyncDeletion,
  rebaselineSyncJob,
  listSyncEndpoints,
  registerSyncEndpoint,
  deleteSyncEndpoint,
  getSyncEndpointCapabilities,
  type SyncJobSummary,
  type SyncEndpointView,
} from "./sync.ts";
import { ApiError, CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "./client.ts";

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

function headersOf(init: RequestInit): Record<string, string> {
  return (init.headers ?? {}) as Record<string, string>;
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

const JOB_UID = "sj-0000000000000001";
const EP_UID = "sep-000000000000001";

// api.SyncJobSummary fixture (sync.go:227-249): mode optional (legacy
// rows read back ""), dailyAtUtc "" = manual job (omitted),
// lastScheduledSlot "" = never consumed (omitted), activeRunState "" = no
// in-flight run (omitted), openConflicts ALWAYS present, deleteAuthorized
// ALWAYS present. The words stay the server's vocabulary verbatim.
const JOB: Record<string, unknown> = {
  uid: JOB_UID,
  source: { storageUid: "spc-1", scope: "photos" },
  destination: { storageUid: "spc-2", scope: "mirror" },
  direction: SYNC_DIRECTION_ONE_WAY,
  mode: SYNC_MODE_MIRROR_MIRROR,
  conflictPolicy: "",
  deletePolicy: SYNC_DELETE_MIRROR,
  filterRevision: 3,
  deleteAuthorized: false,
  activeRunState: "SCANNING",
  openConflicts: 2,
  createdAt: "2026-10-08T01:02:03.000000000Z",
  updatedAt: "2026-10-08T01:02:03.000000000Z",
};

const LEGACY_JOB: Record<string, unknown> = {
  uid: "sj-0000000000000002",
  source: { storageUid: "spc-1", scope: "" },
  destination: { storageUid: "spc-2" },
  direction: SYNC_DIRECTION_TWO_WAY,
  conflictPolicy: SYNC_CONFLICT_FAIL,
  deletePolicy: SYNC_DELETE_KEEP_REMOTE,
  filterRevision: 1,
  dailyAtUtc: "03:30",
  deleteAuthorized: false,
  openConflicts: 0,
  createdAt: "2026-10-07T01:02:03.000000000Z",
  updatedAt: "2026-10-07T01:02:03.000000000Z",
};

// api.SyncConflictView fixture (sync.go:128-139): source/dest are the
// resolution pins — an empty source.version pins "source missing" (the
// delete-side conflict); the resolve request must carry them VERBATIM.
const CONFLICT: Record<string, unknown> = {
  uid: "scf-1",
  runUid: "srun-1",
  pathKey: "photos/a.txt",
  state: "OPEN",
  reason: "DESTINATION_CHANGED_INDEPENDENTLY",
  policy: SYNC_CONFLICT_FAIL,
  source: { version: "v-src-1", digest: "aa11" },
  dest: { version: "v-dst-1" },
  detail: { classifier: "both-changed" },
  createdAt: "2026-10-08T00:00:00.000000000Z",
};

const PREVIEW: Record<string, unknown> = {
  jobUid: JOB_UID,
  mode: SYNC_MODE_MIRROR_MIRROR,
  deleteAuthorized: false,
  baselineState: "VALID",
  complete: true,
  sourceItems: 3,
  destItems: 4,
  creates: 1,
  updates: 1,
  keeps: 0,
  keptRemote: 1,
  deletions: 1,
  items: [
    { pathKey: "photos/new.txt", action: "CREATE" },
    { pathKey: "photos/moved.txt", action: "UPDATE" },
    { pathKey: "photos/gone.txt", action: "DELETE", requiresAuthorization: true },
  ],
  itemsTruncated: false,
};

const ENDPOINT: Record<string, unknown> = {
  uid: EP_UID,
  name: "offsite",
  host: "nas2.lan",
  port: 22,
  username: "syncer",
  authMethod: SYNC_AUTH_PASSWORD,
  hostKeyFingerprint: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
  root: "sync",
  createdAt: "2026-10-08T00:00:00.000000000Z",
  updatedAt: "2026-10-08T00:00:00.000000000Z",
};

const CAPABILITIES_PROVEN: Record<string, unknown> = {
  uid: EP_UID,
  verdict: SYNC_VERDICT_PROVEN,
  capabilities: {
    enumeration: true,
    fencedWrite: true,
    contentIdentity: false,
    conditionalDeletion: true,
  },
  modeGates: [
    { mode: SYNC_MODE_MIRROR_UPDATE, enabled: false, reason: "CONTENT_IDENTITY_REQUIRED" },
    { mode: SYNC_MODE_MIRROR_MIRROR, enabled: false, reason: "CONTENT_IDENTITY_REQUIRED" },
  ],
};

describe("sync jobs wire pin", () => {
  it("GETs the keyset page and decodes jobs + complete + nextCursor", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { jobs: [JOB, LEGACY_JOB], nextCursor: "2026-10-07T01:02:03.000000000Z|sj-2", complete: false }),
    );
    const view = await listSyncJobs(50, "2026-10-07T01:02:03.000000000Z|sj-2");
    const { url, init } = lastCall();
    expect(SYNC_JOBS_PATH).toBe("/api/v1/sync/jobs");
    expect(url).toBe(
      `/api/v1/sync/jobs?limit=50&cursor=${encodeURIComponent("2026-10-07T01:02:03.000000000Z|sj-2")}`,
    );
    expect(init.method).toBe("GET");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBeUndefined(); // GET is safe
    expect(headersOf(init)["Idempotency-Key"]).toBeUndefined();
    expect(init.body).toBeUndefined();
    const jobs = view.jobs as unknown as Record<string, unknown>[];
    expect(jobs).toEqual([JOB, LEGACY_JOB]); // every word survives verbatim
    expect(view.complete).toBe(false);
    expect(view.nextCursor).toBe("2026-10-07T01:02:03.000000000Z|sj-2");
    // The absent-fact discipline: omitted keys stay omitted (no zero fakes).
    expect(LEGACY_JOB["mode"]).toBeUndefined();
    expect(LEGACY_JOB["activeRunState"]).toBeUndefined();
  });

  it("GETs the first page without query params when no anchor is given", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { jobs: [], complete: true }));
    const view = await listSyncJobs();
    expect(lastCall().url).toBe("/api/v1/sync/jobs");
    expect(view.jobs).toEqual([]); // the honest empty page is []
    expect(view.complete).toBe(true);
  });

  it("POSTs the create spec field-for-field and decodes the 201 job projection", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(201, JOB));
    const view = await createSyncJob({
      source: { storageUid: "spc-1", scope: "photos" },
      destination: { storageUid: "spc-2", scope: "mirror" },
      direction: SYNC_DIRECTION_ONE_WAY,
      mode: SYNC_MODE_MIRROR_MIRROR,
      conflictPolicy: "", // mirror modes have no conflict face (wire comment)
      deletePolicy: SYNC_DELETE_MIRROR,
      filterRevision: 3,
    });
    const { url, init } = lastCall();
    expect(url).toBe("/api/v1/sync/jobs");
    expect(init.method).toBe("POST");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123"); // unsafe echoes
    expect(headersOf(init)["Idempotency-Key"]).toBeTruthy();
    expect(JSON.parse(String(init.body))).toEqual({
      source: { storageUid: "spc-1", scope: "photos" },
      destination: { storageUid: "spc-2", scope: "mirror" },
      direction: "ONE_WAY",
      mode: "MIRROR_MIRROR",
      conflictPolicy: "",
      deletePolicy: "MIRROR",
      filterRevision: 3,
    });
    expect(view.uid).toBe(JOB_UID);
  });

  it("omits the mode key for legacy conflict-face rows (spec_json reads back empty)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(201, LEGACY_JOB));
    await createSyncJob({
      source: { storageUid: "spc-1" },
      destination: { storageUid: "spc-2" },
      direction: SYNC_DIRECTION_TWO_WAY,
      conflictPolicy: SYNC_CONFLICT_FAIL,
      deletePolicy: SYNC_DELETE_KEEP_REMOTE,
      filterRevision: 1,
    });
    expect(JSON.parse(String(lastCall().init.body))).toEqual({
      source: { storageUid: "spc-1" },
      destination: { storageUid: "spc-2" },
      direction: "TWO_WAY",
      conflictPolicy: "FAIL",
      deletePolicy: "KEEP_REMOTE",
      filterRevision: 1,
    });
  });

  it("surfaces the admin gate's typed 403 PERMISSION_DENIED verbatim (naslo-7pn)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(403, {
        error: { code: "PERMISSION_DENIED", message: "api: sync task writes require the admin role" },
      }),
    );
    const err = await createSyncJob({
      source: { storageUid: "spc-1" },
      destination: { storageUid: "spc-2" },
      direction: SYNC_DIRECTION_ONE_WAY,
      conflictPolicy: SYNC_CONFLICT_FAIL,
      deletePolicy: SYNC_DELETE_KEEP_REMOTE,
      filterRevision: 1,
    }).then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).status).toBe(403);
    expect((err as ApiError).code).toBe("PERMISSION_DENIED");
    expect((err as ApiError).wire.message).toBe("api: sync task writes require the admin role");
  });
});

describe("sync conflicts wire pin", () => {
  it("GETs the OPEN conflicts of a job and decodes the resolution pins", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { jobUid: JOB_UID, conflicts: [CONFLICT] }),
    );
    const view = await listSyncConflicts(JOB_UID);
    const { url, init } = lastCall();
    expect(SYNC_CONFLICTS_PATH).toBe("/api/v1/sync/jobs/{jobUid}/conflicts");
    expect(url).toBe(`/api/v1/sync/jobs/${encodeURIComponent(JOB_UID)}/conflicts`);
    expect(init.method).toBe("GET");
    expect(view.jobUid).toBe(JOB_UID);
    expect(view.conflicts).toEqual([CONFLICT]);
  });

  it("answers the honest empty page with [] (unknown job and zero conflicts are the same answer)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { jobUid: "sj-unknown", conflicts: [] }));
    const view = await listSyncConflicts("sj-unknown");
    expect(view.conflicts).toEqual([]);
  });

  it("POSTs the selection Plan with the pins verbatim and the Idempotency-Key header", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        jobUid: JOB_UID,
        applied: [
          {
            conflictUid: "scf-1",
            pathKey: "photos/a.txt",
            decision: SYNC_DECISION_KEEP_BOTH,
            outcome: SYNC_OUTCOME_RESOLVED,
          },
        ],
      }),
    );
    const view = await resolveSyncConflicts(JOB_UID, [
      {
        conflictUid: "scf-1",
        decision: SYNC_DECISION_KEEP_BOTH,
        sourceVersion: "v-src-1",
        sourceDigest: "aa11",
        destinationVersion: "v-dst-1",
      },
    ]);
    const { url, init } = lastCall();
    expect(SYNC_RESOLVE_PATH).toBe("/api/v1/sync/jobs/{jobUid}/conflicts/resolve");
    expect(url).toBe(`/api/v1/sync/jobs/${encodeURIComponent(JOB_UID)}/conflicts/resolve`);
    expect(init.method).toBe("POST");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    // The resolve command REQUIRES the Idempotency-Key (428 without one) —
    // the shared client supplies it on every mutation.
    expect(headersOf(init)["Idempotency-Key"]).toBeTruthy();
    expect(JSON.parse(String(init.body))).toEqual({
      selections: [
        {
          conflictUid: "scf-1",
          decision: "KEEP_BOTH",
          sourceVersion: "v-src-1",
          sourceDigest: "aa11",
          destinationVersion: "v-dst-1",
        },
      ],
    });
    expect(view.applied[0]!.outcome).toBe(SYNC_OUTCOME_RESOLVED);
  });

  it("carries the empty sourceVersion pin for the delete-side conflict verbatim", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { jobUid: JOB_UID, applied: [] }),
    );
    await resolveSyncConflicts(JOB_UID, [
      {
        conflictUid: "scf-2",
        decision: SYNC_DECISION_KEEP_REMOTE,
        sourceVersion: "", // empty pins "source object missing"
        destinationVersion: "v-dst-2",
      },
    ]);
    expect(JSON.parse(String(lastCall().init.body))).toEqual({
      selections: [
        {
          conflictUid: "scf-2",
          decision: "KEEP_REMOTE",
          sourceVersion: "",
          destinationVersion: "v-dst-2",
        },
      ],
    });
  });

  it("surfaces 409 IDEMPOTENCY_KEY_REUSED verbatim (same key, different Plan)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(409, {
        error: { code: "IDEMPOTENCY_KEY_REUSED", message: "operation: idempotency key reused with a different request" },
      }),
    );
    const err = await resolveSyncConflicts(JOB_UID, [
      { conflictUid: "scf-1", decision: SYNC_DECISION_MANUAL, sourceVersion: "a", destinationVersion: "b" },
    ]).then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).status).toBe(409);
    expect((err as ApiError).code).toBe("IDEMPOTENCY_KEY_REUSED");
  });
});

describe("sync mirror face wire pin", () => {
  it("GETs the diff preview and decodes the requiresAuthorization markers", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, PREVIEW));
    const view = await getSyncPreview(JOB_UID);
    const { url, init } = lastCall();
    expect(SYNC_JOB_PREVIEW_PATH).toBe("/api/v1/sync/jobs/{jobUid}/preview");
    expect(url).toBe(`/api/v1/sync/jobs/${encodeURIComponent(JOB_UID)}/preview`);
    expect(init.method).toBe("GET");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBeUndefined();
    expect(view).toEqual(PREVIEW);
  });

  it("surfaces the legacy-profile typed refusal verbatim (the conflict face is its presentation)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(422, {
        error: { code: "UNSUPPORTED", message: "sync: job is not a mirror profile; its face is the conflict resolution view" },
      }),
    );
    const err = await getSyncPreview("sj-legacy").then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("UNSUPPORTED");
  });

  it("POSTs the literal {} command body to authorize-deletion and decodes the replay fact", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { jobUid: JOB_UID, authorizedAt: "2026-10-08T05:06:07.000000000Z", alreadyAuthorized: true }),
    );
    const view = await authorizeSyncDeletion(JOB_UID);
    const { url, init } = lastCall();
    expect(SYNC_AUTHORIZE_DELETION_PATH).toBe("/api/v1/sync/jobs/{jobUid}/authorize-deletion");
    expect(url).toBe(`/api/v1/sync/jobs/${encodeURIComponent(JOB_UID)}/authorize-deletion`);
    expect(init.method).toBe("POST");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(JSON.parse(String(init.body))).toEqual({}); // 无字段命令体(未截断:现有授权流不变)
    expect(view.alreadyAuthorized).toBe(true); // idempotent replay of the original stamp
  });

  it("rides the deletionsExpected receipt on the authorize body when the caller passes it (naslo-kwppx)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { jobUid: JOB_UID, authorizedAt: "2026-10-08T05:06:07.000000000Z", alreadyAuthorized: false }),
    );
    await authorizeSyncDeletion(JOB_UID, { deletionsExpected: 152 });
    const { init } = lastCall();
    expect(JSON.parse(String(init.body))).toEqual({ deletionsExpected: 152 }); // 截断场景的计数回执逐字回传
  });

  it("surfaces the non-mirror authorize refusal verbatim (typed, never retried)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(422, {
        error: { code: "UNSUPPORTED", message: "sync: deletion propagation is only admitted for MIRROR_MIRROR jobs" },
      }),
    );
    const err = await authorizeSyncDeletion("sj-legacy").then(
      () => null,
      (e: unknown) => e,
    );
    expect((err as ApiError).code).toBe("UNSUPPORTED");
  });

  it("POSTs the literal {} command body to rebaseline and decodes the readmission report", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        jobUid: JOB_UID,
        head: "bh-2",
        supersededHead: "bh-1",
        accepted: 7,
        coverage: { scanIds: ["scan-a", "scan-b"], complete: true, sourceItems: 7, destItems: 7 },
      }),
    );
    const view = await rebaselineSyncJob(JOB_UID);
    const { url, init } = lastCall();
    expect(SYNC_JOB_REBASELINE_PATH).toBe("/api/v1/sync/jobs/{jobUid}/rebaseline");
    expect(url).toBe(`/api/v1/sync/jobs/${encodeURIComponent(JOB_UID)}/rebaseline`);
    expect(init.method).toBe("POST");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(JSON.parse(String(init.body))).toEqual({}); // 无字段命令体
    expect(view.head).toBe("bh-2");
    expect(view.supersededHead).toBe("bh-1");
    expect(view.accepted).toBe(7);
    expect(view.coverage.complete).toBe(true);
  });

  it("surfaces the admin gate on rebaseline/authorize verbatim (403 PERMISSION_DENIED)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(403, {
        error: { code: "PERMISSION_DENIED", message: "api: sync task writes require the admin role" },
      }),
    );
    const e1 = await rebaselineSyncJob(JOB_UID).then(() => null, (e: unknown) => e);
    const e2 = await authorizeSyncDeletion(JOB_UID).then(() => null, (e: unknown) => e);
    expect((e1 as ApiError).code).toBe("PERMISSION_DENIED");
    expect((e2 as ApiError).code).toBe("PERMISSION_DENIED");
  });
});

describe("sync endpoints wire pin", () => {
  it("GETs the registry list and decodes the rows field-for-field", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { endpoints: [ENDPOINT] }));
    const view = await listSyncEndpoints();
    const { url, init } = lastCall();
    expect(SYNC_ENDPOINTS_PATH).toBe("/api/v1/sync/endpoints");
    expect(url).toBe("/api/v1/sync/endpoints");
    expect(init.method).toBe("GET");
    const endpoints = view.endpoints as unknown as Record<string, unknown>[];
    expect(endpoints).toEqual([ENDPOINT]);
  });

  it("decodes a registered endpoint into a shape with NO credential field (write-only fact)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { endpoints: [ENDPOINT] }));
    const view = await listSyncEndpoints();
    const row: SyncEndpointView = view.endpoints[0]!;
    // The wire shape never carries material or sealed-reference values —
    // pin the exact key set so an added credential field goes red.
    expect(Object.keys(row).sort()).toEqual(
      ["authMethod", "createdAt", "host", "hostKeyFingerprint", "name", "port", "root", "uid", "updatedAt", "username"],
    );
  });

  it("POSTs the registration with the TOFU fingerprint and the password riding THIS body only", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(201, ENDPOINT));
    const view = await registerSyncEndpoint({
      name: "offsite",
      host: "nas2.lan",
      port: 22,
      username: "syncer",
      authMethod: SYNC_AUTH_PASSWORD,
      password: "correct horse battery",
      hostKeyFingerprint: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
      root: "sync",
    });
    const { init } = lastCall();
    expect(init.method).toBe("POST");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(JSON.parse(String(init.body))).toEqual({
      name: "offsite",
      host: "nas2.lan",
      port: 22,
      username: "syncer",
      authMethod: "PASSWORD",
      password: "correct horse battery",
      hostKeyFingerprint: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
      root: "sync",
    });
    // 201 is the write-then-read-back projection — credentials never echo.
    expect(view.uid).toBe(EP_UID);
    expect((view as unknown as Record<string, unknown>)["password"]).toBeUndefined();
  });

  it("POSTs the private-key material when PRIVATE_KEY is the auth method", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(201, { ...ENDPOINT, authMethod: SYNC_AUTH_PRIVATE_KEY }));
    await registerSyncEndpoint({
      name: "offsite",
      host: "nas2.lan",
      port: 22,
      username: "syncer",
      authMethod: SYNC_AUTH_PRIVATE_KEY,
      privateKeyPem: "-----BEGIN OPENSSH PRIVATE KEY-----\nAAA\n-----END OPENSSH PRIVATE KEY-----",
      keyPassphrase: "optional",
      hostKeyFingerprint: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
    });
    expect(JSON.parse(String(lastCall().init.body))).toEqual({
      name: "offsite",
      host: "nas2.lan",
      port: 22,
      username: "syncer",
      authMethod: "PRIVATE_KEY",
      privateKeyPem: "-----BEGIN OPENSSH PRIVATE KEY-----\nAAA\n-----END OPENSSH PRIVATE KEY-----",
      keyPassphrase: "optional",
      hostKeyFingerprint: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
    });
  });

  it("DELETEs the endpoint path with no body and resolves undefined on 204", async () => {
    fetchMock.mockImplementation(async () => new Response(null, { status: 204 }));
    const out = await deleteSyncEndpoint(EP_UID);
    const { url, init } = lastCall();
    expect(SYNC_ENDPOINT_PATH).toBe("/api/v1/sync/endpoints/{uid}");
    expect(url).toBe(`/api/v1/sync/endpoints/${encodeURIComponent(EP_UID)}`);
    expect(init.method).toBe("DELETE");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(init.body).toBeUndefined();
    expect(out).toBeUndefined();
  });

  it("surfaces the admin gate's typed 403 PERMISSION_DENIED on register/delete verbatim (naslo-t80)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(403, {
        error: { code: "PERMISSION_DENIED", message: "api: sync endpoint management requires the admin role" },
      }),
    );
    const e1 = await registerSyncEndpoint({
      name: "offsite",
      host: "nas2.lan",
      port: 22,
      username: "syncer",
      authMethod: SYNC_AUTH_PASSWORD,
      password: "x".repeat(12),
      hostKeyFingerprint: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
    }).then(() => null, (e: unknown) => e);
    const e2 = await deleteSyncEndpoint(EP_UID).then(() => null, (e: unknown) => e);
    expect((e1 as ApiError).status).toBe(403);
    expect((e1 as ApiError).code).toBe("PERMISSION_DENIED");
    expect((e1 as ApiError).wire.message).toBe("api: sync endpoint management requires the admin role");
    expect((e2 as ApiError).code).toBe("PERMISSION_DENIED");
  });

  it("GETs the capabilities probe and decodes the PROVEN verdict with facts + mode gates", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, CAPABILITIES_PROVEN));
    const view = await getSyncEndpointCapabilities(EP_UID);
    const { url, init } = lastCall();
    expect(SYNC_CAPABILITIES_PATH).toBe("/api/v1/sync/endpoints/{uid}/capabilities");
    expect(url).toBe(`/api/v1/sync/endpoints/${encodeURIComponent(EP_UID)}/capabilities`);
    expect(init.method).toBe("GET");
    expect(view.verdict).toBe("CAPABILITIES_PROVEN");
    expect(view.capabilities?.enumeration).toBe(true);
    expect(view.capabilities?.contentIdentity).toBe(false);
    expect(view.modeGates).toEqual(CAPABILITIES_PROVEN["modeGates"]);
    expect(view.detail).toBeUndefined(); // PROVEN omits the reason word
  });

  it("decodes the honest non-verdicts with their typed reason words", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        uid: EP_UID,
        verdict: SYNC_VERDICT_UNAVAILABLE,
        detail: "SFTP_HOST_KEY_MISMATCH",
      }),
    );
    const unavailable = await getSyncEndpointCapabilities(EP_UID);
    expect(unavailable.verdict).toBe("ENDPOINT_UNAVAILABLE");
    expect(unavailable.detail).toBe("SFTP_HOST_KEY_MISMATCH");
    expect(unavailable.capabilities).toBeUndefined();
    expect(unavailable.modeGates).toBeUndefined();

    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { uid: EP_UID, verdict: SYNC_VERDICT_UNSUPPORTED }),
    );
    const unsupported = await getSyncEndpointCapabilities(EP_UID);
    expect(unsupported.verdict).toBe("ENDPOINT_CAPABILITY_UNSUPPORTED");
  });

  it("surfaces the unknown-endpoint 404 verbatim", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(404, { error: { code: "NOT_FOUND", message: "sync: endpoint not registered" } }),
    );
    const err = await getSyncEndpointCapabilities("sep-gone").then(() => null, (e: unknown) => e);
    expect((err as ApiError).code).toBe("NOT_FOUND");
  });
});

describe("sync vocabulary words are the closed server word list", () => {
  it("pins every exported word against the Go vocabulary (vocab.go / sync_endpoints.go)", () => {
    expect(SYNC_DIRECTION_ONE_WAY).toBe("ONE_WAY");
    expect(SYNC_DIRECTION_TWO_WAY).toBe("TWO_WAY");
    expect(SYNC_CONFLICT_FAIL).toBe("FAIL");
    expect(SYNC_DELETE_KEEP_REMOTE).toBe("KEEP_REMOTE");
    expect(SYNC_DELETE_MIRROR).toBe("MIRROR");
    expect(SYNC_MODE_MIRROR_UPDATE).toBe("MIRROR_UPDATE");
    expect(SYNC_MODE_MIRROR_MIRROR).toBe("MIRROR_MIRROR");
    expect(SYNC_DECISION_KEEP_REMOTE).toBe("KEEP_REMOTE");
    expect(SYNC_DECISION_KEEP_BOTH).toBe("KEEP_BOTH");
    expect(SYNC_DECISION_MANUAL).toBe("MANUAL");
    expect(SYNC_OUTCOME_RESOLVED).toBe("RESOLVED");
    expect(SYNC_OUTCOME_PENDING).toBe("PENDING");
    expect(SYNC_OUTCOME_FAILED).toBe("FAILED");
    expect(SYNC_VERDICT_PROVEN).toBe("CAPABILITIES_PROVEN");
    expect(SYNC_VERDICT_UNSUPPORTED).toBe("ENDPOINT_CAPABILITY_UNSUPPORTED");
    expect(SYNC_VERDICT_UNAVAILABLE).toBe("ENDPOINT_UNAVAILABLE");
    expect(SYNC_AUTH_PASSWORD).toBe("PASSWORD");
    expect(SYNC_AUTH_PRIVATE_KEY).toBe("PRIVATE_KEY");
  });
});

// Type-level shape pin: a SyncJobSummary's absent facts stay optional —
// the view owes the user the absence, never a fabricated zero.
const _shapePins: [
  SyncJobSummary["mode"] | undefined,
  SyncJobSummary["activeRunState"] | undefined,
  SyncJobSummary["dailyAtUtc"] | undefined,
] = [undefined, undefined, undefined];
void _shapePins;
