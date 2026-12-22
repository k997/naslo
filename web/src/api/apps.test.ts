/*
 * Apps lifecycle wire-pin tests (naslo-4kl over naslo-ufl). Every assertion
 * pins ONE wire fact against internal/api/apps.go + catalog.go — the Go
 * files are the contract; if either side drifts these go red by
 * construction:
 *
 *  - routes (apps.go Handler): GET {uid} / POST start / POST stop /
 *    GET runtime / GET logs / POST upgrade / DELETE {uid} /
 *    POST data/delete, plus the catalog list face GET /api/v1/apps;
 *  - the uid path segment is percent-encoded;
 *  - logs: tail rides the query string (a plain integer), the optional
 *    service selector only appears when set, no body, no If-Match;
 *  - upgrade: If-Match = String(entityVersion) VERBATIM + JSON body
 *    exactly {confirmUpgrade} (the domain's confirm gate), POST;
 *  - uninstall: DELETE with If-Match, NO body;
 *  - delete-data: If-Match + body exactly {confirmDataLoss};
 *  - compose drift (naslo-qwbcp): observe = GET, session read face, no
 *    body/no If-Match, the Clean|Changed|Missing vocabulary verbatim;
 *    acknowledge = POST with the CAS anchor in the BODY
 *    {expectedVersion, acceptSecurityDeviations} (If-Match semantics — the
 *    header stays empty), typed refusals (422 network gate, 409 stale
 *    anchor) pass through verbatim;
 *  - AppLogsView decodes field-for-field (text empty = quiet project);
 *  - typed refusals surface as ApiError with the server envelope verbatim
 *    (428 PRECONDITION_REQUIRED gate, 409 RESOURCE_VERSION_CONFLICT
 *    carrying the current version) — the client passes them through.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  APPS_APP_PATH,
  APPS_DATA_DELETE_PATH,
  APPS_LIST_PATH,
  APPS_OFFICIAL_IMMICH_INSTALL_PATH,
  APPS_OFFICIAL_JELLYFIN_INSTALL_PATH,
  APPS_RUNTIME_PATH,
  APPS_TAKEOVER_PATH,
  APPS_UPGRADE_PATH,
  acknowledgeAppCompose,
  addAppVolume,
  deleteAppData,
  deleteOfficialAppData,
  getApp,
  getAppComposeDrift,
  getAppLogs,
  getAppVolumeMounts,
  installOfficialImmich,
  installOfficialJellyfin,
  listAppVolumes,
  listApps,
  observeApp,
  observeOfficialApp,
  removeAppVolume,
  startApp,
  startOfficialApp,
  stopApp,
  stopOfficialApp,
  takeoverApp,
  uninstallApp,
  uninstallOfficialApp,
  upgradeApp,
  upgradeOfficialApp,
  type AppLogs,
  type AppRecord,
  type AppRuntime,
} from "./apps.ts";
import { ApiError, CSRF_COOKIE_NAME, CSRF_HEADER_NAME, IF_MATCH_HEADER_NAME } from "./client.ts";
import { managerPath } from "./managerPlane.ts";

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
});

const RECORD: AppRecord = {
  uid: "app-1",
  name: "Alpha",
  kind: "Generic",
  status: "Active",
  composeProject: "",
  management: "",
  entityVersion: 3,
  dataDestroyed: false,
  createdAt: "2026-10-06T00:00:00Z",
  updatedAt: "2026-10-06T00:01:00Z",
};

const RUNTIME: AppRuntime = {
  command: "up",
  uid: "app-1",
  services: [
    { service: "web", container: "nas-abc-web-1", image: "alpine:latest", state: "running", health: "", exitCode: 0 },
  ],
  redriven: 1,
  adjudicated: true,
  parked: false,
};

describe("apps client routes", () => {
  it("lists apps over the catalog face", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, { apps: [{ ...RECORD, entityVersion: undefined }] }));
    const res = await listApps();
    const call = lastCall();
    expect(call.url).toBe(managerPath(APPS_LIST_PATH));
    expect(call.init.method).toBe("GET");
    expect(res.apps).toHaveLength(1);
  });

  it("gets one app by percent-encoded uid", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, RECORD));
    const rec = await getApp("app one/1");
    expect(lastCall().url).toBe(managerPath(`/api/v1/apps/app%20one%2F1`));
    expect(rec.entityVersion).toBe(3);
    expect(rec.dataDestroyed).toBe(false);
  });

  it("start and stop POST without body but with CSRF + idempotency key", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, RUNTIME));
    await startApp("app-1");
    let call = lastCall();
    expect(call.url).toBe(managerPath("/api/v1/apps/app-1/start"));
    expect(call.init.method).toBe("POST");
    expect(call.init.body).toBeUndefined();
    expect(headersOf(call.init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(headersOf(call.init)["Idempotency-Key"]).toBeTruthy();
    await stopApp("app-1");
    call = lastCall();
    expect(call.url).toBe(managerPath("/api/v1/apps/app-1/stop"));
    expect(call.init.method).toBe("POST");
  });

  it("observes runtime over GET", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, RUNTIME));
    const rt = await observeApp("app-1");
    expect(lastCall().url).toBe(managerPath(APPS_RUNTIME_PATH.replace("{uid}", "app-1")));
    expect(rt.command).toBe("up");
    expect(rt.services[0]?.health).toBe("");
    expect(rt.adjudicated).toBe(true);
  });
});

describe("apps logs wire (naslo-4kl)", () => {
  it("carries tail as a query integer and omits the unset service selector", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        command: "logs",
        uid: "app-1",
        service: "",
        tail: 500,
        text: "",
        redriven: 0,
        adjudicated: false,
        parked: false,
      }),
    );
    const logs: AppLogs = await getAppLogs("app-1", 500);
    const call = lastCall();
    expect(call.url).toBe(managerPath("/api/v1/apps/app-1/logs?tail=500"));
    expect(call.init.method).toBe("GET");
    expect(headersOf(call.init)[IF_MATCH_HEADER_NAME]).toBeUndefined();
    expect(logs.text).toBe("");
    expect(logs.tail).toBe(500);
  });

  it("carries the service selector when set", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        command: "logs", uid: "app-1", service: "web", tail: 100,
        text: "line\n", redriven: 0, adjudicated: false, parked: false,
      }),
    );
    const logs = await getAppLogs("app-1", 100, "web");
    expect(lastCall().url).toBe(managerPath("/api/v1/apps/app-1/logs?tail=100&service=web"));
    expect(logs.service).toBe("web");
    expect(logs.text).toBe("line\n");
  });
});

describe("apps upgrade wire (naslo-4kl)", () => {
  it("POSTs If-Match + the explicit confirm boolean, body exactly {confirmUpgrade}", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { ...RUNTIME, command: "upgrade", adjudicated: false, redriven: 0 }),
    );
    const rt = await upgradeApp("app-1", 3, true);
    const call = lastCall();
    expect(call.url).toBe(managerPath(APPS_UPGRADE_PATH.replace("{uid}", "app-1")));
    expect(call.init.method).toBe("POST");
    expect(headersOf(call.init)[IF_MATCH_HEADER_NAME]).toBe("3");
    expect(JSON.parse(String(call.init.body))).toEqual({ confirmUpgrade: true });
    expect(headersOf(call.init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(rt.command).toBe("upgrade");
  });
});

describe("apps dangerous gates wire", () => {
  it("uninstall is DELETE with If-Match and no body", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { ...RECORD, status: "Uninstalled", entityVersion: 4 }),
    );
    const rec = await uninstallApp("app-1", 3);
    const call = lastCall();
    expect(call.url).toBe(managerPath(APPS_APP_PATH.replace("{uid}", "app-1")));
    expect(call.init.method).toBe("DELETE");
    expect(headersOf(call.init)[IF_MATCH_HEADER_NAME]).toBe("3");
    expect(call.init.body).toBeUndefined();
    expect(rec.status).toBe("Uninstalled");
  });

  it("delete-data carries If-Match and body exactly {confirmDataLoss}", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { ...RECORD, status: "Uninstalled", dataDestroyed: true, entityVersion: 4 }),
    );
    const rec = await deleteAppData("app-1", 3, true);
    const call = lastCall();
    expect(call.url).toBe(managerPath(APPS_DATA_DELETE_PATH.replace("{uid}", "app-1")));
    expect(headersOf(call.init)[IF_MATCH_HEADER_NAME]).toBe("3");
    expect(JSON.parse(String(call.init.body))).toEqual({ confirmDataLoss: true });
    expect(rec.dataDestroyed).toBe(true);
  });

  it("takeover carries If-Match and body exactly {confirmTakeover} (naslo-q8s4p)", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { ...RECORD, kind: "ExternalCompose", composeProject: "tunnelproj",
        management: "TakenOver", entityVersion: 4 }),
    );
    const rec = await takeoverApp("app-1", 3, true);
    const call = lastCall();
    expect(call.url).toBe(managerPath(APPS_TAKEOVER_PATH.replace("{uid}", "app-1")));
    expect(call.init.method).toBe("POST");
    expect(headersOf(call.init)[IF_MATCH_HEADER_NAME]).toBe("3");
    expect(JSON.parse(String(call.init.body))).toEqual({ confirmTakeover: true });
    expect(headersOf(call.init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    // 接管应答是接管后的记录(两事实字段在场;client 不改写 wire 词)。
    expect(rec.composeProject).toBe("tunnelproj");
    expect(rec.management).toBe("TakenOver");
  });

  it("takeover rides the explicit deviation switch only when set (41uf1 shape)", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, RECORD));
    await takeoverApp("app-1", 3, true, true);
    expect(JSON.parse(String(lastCall().init.body))).toEqual({
      confirmTakeover: true,
      acceptSecurityDeviations: true,
    });
  });

  it("passes the typed gate refusals through verbatim (428 / 409)", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(428, {
        error: { code: "PRECONDITION_REQUIRED", message: "apps: this verb requires an If-Match entity version (read the app first)" },
      }),
    );
    const err = await upgradeApp("app-1", 3, true).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).status).toBe(428);
    expect((err as ApiError).code).toBe("PRECONDITION_REQUIRED");

    fetchMock.mockResolvedValueOnce(
      jsonResponse(409, {
        error: {
          code: "RESOURCE_VERSION_CONFLICT",
          message: "app app-1 changed under the caller: expected entity_version 3, current 4",
        },
      }),
    );
    const err2 = await upgradeApp("app-1", 3, true).catch((e: unknown) => e);
    expect((err2 as ApiError).code).toBe("RESOURCE_VERSION_CONFLICT");
    expect((err2 as ApiError).wire.message).toContain("current 4");
  });
});

describe("apps official install wire (naslo-27se)", () => {
  const INSTALL_RESPONSE = {
    app: { ...RECORD, kind: "Official" },
    instance: {
      appInstanceUid: "app-1",
      baseUrl: "http://127.0.0.1:8096",
      backendVersion: "12.1.0",
      supportedContract: "jellyfin-12.1",
    },
  };

  it("installs the official jellyfin integration over the dedicated admin route", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(201, INSTALL_RESPONSE));
    const res = await installOfficialJellyfin({ name: "Media", hostPort: 8096 });
    const call = lastCall();
    expect(call.url).toBe(managerPath(APPS_OFFICIAL_JELLYFIN_INSTALL_PATH));
    expect(call.init.method).toBe("POST");
    // CSRF + a fresh idempotency key ride the mutation (client.ts contract).
    expect(headersOf(call.init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(headersOf(call.init)["Idempotency-Key"]).toBeTruthy();
    // Body is exactly the request projection — no kind, no media mounts.
    expect(JSON.parse(String(call.init.body))).toEqual({ name: "Media", hostPort: 8096 });
    expect(res.instance.baseUrl).toBe("http://127.0.0.1:8096");
    expect(res.instance.backendVersion).toBe("12.1.0");
    expect(res.app.kind).toBe("Official");
  });

  it("installs the official immich integration on its own path", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(201, {
      ...INSTALL_RESPONSE,
      instance: {
        appInstanceUid: "app-2",
        baseUrl: "http://127.0.0.1:2283",
        backendVersion: "3.2.4",
        supportedContract: "immich-3.2",
      },
    }));
    const res = await installOfficialImmich({ name: "Photos", hostPort: 2283 });
    const call = lastCall();
    expect(call.url).toBe(managerPath(APPS_OFFICIAL_IMMICH_INSTALL_PATH));
    expect(JSON.parse(String(call.init.body))).toEqual({ name: "Photos", hostPort: 2283 });
    expect(res.instance.supportedContract).toBe("immich-3.2");
  });

  it("passes the typed install refusals through verbatim (occupied name / start failure)", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(409, {
        error: {
          code: "ALREADY_EXISTS",
          message: "apps: an Active Official app named \"Media\" exists but belongs to the other integration; the jellyfin install verb refuses to adopt it",
        },
      }),
    );
    const err = await installOfficialJellyfin({ name: "Media", hostPort: 8096 }).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("ALREADY_EXISTS");
    expect((err as ApiError).wire.message).toContain("refuses to adopt it");
  });
});

describe("apps official lifecycle wire (naslo-z7qd)", () => {
  const OFFICIAL_APP = { ...RECORD, kind: "Official" };

  it("start and stop POST without a body on the dedicated official routes", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { ...RUNTIME, command: "up" }));
    await startOfficialApp("app-1");
    let call = lastCall();
    expect(call.url).toBe(managerPath("/api/v1/apps/official/app-1/start"));
    expect(call.init.method).toBe("POST");
    expect(call.init.body).toBeUndefined();
    expect(headersOf(call.init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(headersOf(call.init)["Idempotency-Key"]).toBeTruthy();
    fetchMock.mockImplementation(async () => jsonResponse(200, { ...RUNTIME, command: "down" }));
    await stopOfficialApp("app-1");
    call = lastCall();
    expect(call.url).toBe(managerPath("/api/v1/apps/official/app-1/stop"));
    expect(call.init.method).toBe("POST");
  });

  it("observes runtime over GET with no body and no If-Match (naslo-sqfed session read face)", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, { ...RUNTIME, command: "ps" }));
    const rt = await observeOfficialApp("app-1");
    const call = lastCall();
    expect(call.url).toBe(managerPath("/api/v1/apps/official/app-1/runtime"));
    expect(call.init.method).toBe("GET");
    expect(call.init.body).toBeUndefined();
    expect(headersOf(call.init)[IF_MATCH_HEADER_NAME]).toBeUndefined();
    // The engine words ride verbatim (command=ps; the service row keeps the
    // engine's own state/health, health "" stays the honest empty).
    expect(rt.command).toBe("ps");
    expect(rt.services[0]?.state).toBe("running");
    expect(rt.services[0]?.health).toBe("");
    expect(rt.redriven).toBe(1);
    expect(rt.adjudicated).toBe(true);
  });

  it("passes the typed observe refusals through verbatim (unprovable leg 503, not-installed 404)", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(503, {
      error: { code: "OPERATION_UNCERTAIN", message: "apps: the runtime leg settled unprovable (compose ps)" },
    }));
    await observeOfficialApp("app-1").then(
      () => { throw new Error("expected refusal"); },
      (e) => {
        expect(e).toBeInstanceOf(ApiError);
        expect((e as ApiError).code).toBe("OPERATION_UNCERTAIN");
        expect((e as ApiError).status).toBe(503);
        expect((e as ApiError).message).toBe("apps: the runtime leg settled unprovable (compose ps)");
      },
    );
    fetchMock.mockResolvedValueOnce(jsonResponse(404, {
      error: { code: "NOT_FOUND", message: "apps: the compose env of app app-1 records no official integration port key" },
    }));
    await observeOfficialApp("app-1").then(
      () => { throw new Error("expected refusal"); },
      (e) => {
        expect(e).toBeInstanceOf(ApiError);
        expect((e as ApiError).code).toBe("NOT_FOUND");
        expect((e as ApiError).status).toBe(404);
      },
    );
  });

  it("upgrade carries If-Match + the re-declared user facts (port + the cross-version confirmation)", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, {
      app: { ...OFFICIAL_APP, entityVersion: 8 },
      runtime: { ...RUNTIME, command: "upgrade" },
    }));
    const res = await upgradeOfficialApp("app-1", 7, {
      hostPort: 8097,
      mediaMounts: [{ sharedFolderId: "shf-movies", hostPath: "/nas/media/movies" }],
      acceptNoRollbackGuarantee: true,
    });
    const call = lastCall();
    expect(call.url).toBe(managerPath("/api/v1/apps/official/app-1/upgrade"));
    expect(call.init.method).toBe("POST");
    expect(headersOf(call.init)[IF_MATCH_HEADER_NAME]).toBe("7");
    expect(JSON.parse(String(call.init.body))).toEqual({
      hostPort: 8097,
      mediaMounts: [{ sharedFolderId: "shf-movies", hostPath: "/nas/media/movies" }],
      acceptNoRollbackGuarantee: true,
    });
    // The container identity and the db password are NOT client facts — they
    // never ride this wire.
    expect(JSON.parse(String(call.init.body)).user).toBeUndefined();
    expect(JSON.parse(String(call.init.body)).dbPassword).toBeUndefined();
    expect(res.app.entityVersion).toBe(8);
    expect(res.runtime.command).toBe("upgrade");
  });

  it("uninstall is DELETE with If-Match and no body; the two-phase order is server-side", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, { ...OFFICIAL_APP, status: "Uninstalled" }));
    const rec = await uninstallOfficialApp("app-1", 3);
    const call = lastCall();
    expect(call.url).toBe(managerPath("/api/v1/apps/official/app-1"));
    expect(call.init.method).toBe("DELETE");
    expect(headersOf(call.init)[IF_MATCH_HEADER_NAME]).toBe("3");
    expect(call.init.body).toBeUndefined();
    expect(rec.status).toBe("Uninstalled");
  });

  it("delete-data carries If-Match and body exactly {confirmDataLoss}", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { ...OFFICIAL_APP, status: "Uninstalled", dataDestroyed: true }),
    );
    const rec = await deleteOfficialAppData("app-1", 4, true);
    const call = lastCall();
    expect(call.url).toBe(managerPath("/api/v1/apps/official/app-1/data/delete"));
    expect(headersOf(call.init)[IF_MATCH_HEADER_NAME]).toBe("4");
    expect(JSON.parse(String(call.init.body))).toEqual({ confirmDataLoss: true });
    expect(rec.dataDestroyed).toBe(true);
  });

  it("percent-encodes the uid on every official lifecycle path", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { ...RUNTIME }));
    await startOfficialApp("app one/1");
    expect(lastCall().url).toBe(managerPath("/api/v1/apps/official/app%20one%2F1/start"));
  });
});

describe("apps official install mount declarations (naslo-l52m)", () => {
  const INSTALL_RESPONSE = {
    app: { ...RECORD, kind: "Official" },
    instance: { appInstanceUid: "app-1", baseUrl: "http://127.0.0.1:8096",
      backendVersion: "12.1.0", supportedContract: "jellyfin-12.1" },
  };

  it("jellyfin install rides the mediaMounts selection", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(201, INSTALL_RESPONSE));
    await installOfficialJellyfin({
      name: "Media",
      hostPort: 8096,
      mediaMounts: [
        { sharedFolderId: "shf-movies", hostPath: "/nas/media/movies" },
        { sharedFolderId: "shf-shows", hostPath: "/nas/media/shows" },
      ],
    });
    const call = lastCall();
    expect(JSON.parse(String(call.init.body))).toEqual({
      name: "Media",
      hostPort: 8096,
      mediaMounts: [
        { sharedFolderId: "shf-movies", hostPath: "/nas/media/movies" },
        { sharedFolderId: "shf-shows", hostPath: "/nas/media/shows" },
      ],
    });
  });

  it("immich install rides the external selection and no media mounts", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(201, INSTALL_RESPONSE));
    await installOfficialImmich({
      name: "Photos",
      hostPort: 2283,
      external: [{ folderId: "shf-pics", hostDir: "/nas/photos/pics" }],
    });
    expect(JSON.parse(String(lastCall().init.body))).toEqual({
      name: "Photos",
      hostPort: 2283,
      external: [{ folderId: "shf-pics", hostDir: "/nas/photos/pics" }],
    });
  });
});

describe("apps compose drift wire (naslo-qwbcp)", () => {
  it("observes drift over GET with no If-Match and no body (session read face)", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, {
      uid: "app-1",
      state: "Changed",
      baseline: "aa11",
      current: "bb22",
    }));
    const drift = await getAppComposeDrift("app-1");
    const call = lastCall();
    expect(call.url).toBe(managerPath("/api/v1/apps/app-1/compose/drift"));
    expect(call.init.method).toBe("GET");
    expect(call.init.body).toBeUndefined();
    expect(headersOf(call.init)[IF_MATCH_HEADER_NAME]).toBeUndefined();
    // The three-word vocabulary rides verbatim — never normalized.
    expect(drift.state).toBe("Changed");
    expect(drift.baseline).toBe("aa11");
    expect(drift.current).toBe("bb22");
  });

  it("Missing observation arrives without a current fingerprint", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, {
      uid: "app-1",
      state: "Missing",
      baseline: "aa11",
    }));
    const drift = await getAppComposeDrift("app-1");
    expect(drift.state).toBe("Missing");
    expect(drift.current).toBeUndefined();
  });

  it("acknowledge POSTs the body-carried CAS anchor + the explicit switch, no If-Match header", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { ...RECORD, entityVersion: 4 }),
    );
    const rec = await acknowledgeAppCompose("app-1", 3, true);
    const call = lastCall();
    expect(call.url).toBe(managerPath("/api/v1/apps/app-1/compose/acknowledge"));
    expect(call.init.method).toBe("POST");
    // The CAS anchor rides the BODY (If-Match semantics), not the header.
    expect(headersOf(call.init)[IF_MATCH_HEADER_NAME]).toBeUndefined();
    expect(JSON.parse(String(call.init.body))).toEqual({
      expectedVersion: 3,
      acceptSecurityDeviations: true,
    });
    expect(headersOf(call.init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    // The answer is the updated record (the baseline moved).
    expect(rec.entityVersion).toBe(4);
  });

  it("omits acceptSecurityDeviations when false — the default refusal shape", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, RECORD));
    await acknowledgeAppCompose("app-1", 3, false);
    expect(JSON.parse(String(lastCall().init.body))).toEqual({ expectedVersion: 3 });
  });

  it("passes typed refusals through verbatim (network gate 422, stale anchor 409)", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(422, {
      error: {
        code: "SCHEMA_INVALID",
        message: 'app compose service "web" declares network_mode "host"',
        details: { networkMode: "host", service: "web" },
      },
    }));
    await acknowledgeAppCompose("app-1", 3, false).then(
      () => { throw new Error("expected refusal"); },
      (e) => {
        expect(e).toBeInstanceOf(ApiError);
        expect((e as ApiError).code).toBe("SCHEMA_INVALID");
        expect((e as ApiError).status).toBe(422);
      },
    );
    fetchMock.mockResolvedValueOnce(jsonResponse(409, {
      error: {
        code: "RESOURCE_VERSION_CONFLICT",
        message: "apps: the app row moved",
        details: { currentVersion: 7 },
      },
    }));
    await acknowledgeAppCompose("app-1", 3, false).then(
      () => { throw new Error("expected refusal"); },
      (e) => {
        expect(e).toBeInstanceOf(ApiError);
        expect((e as ApiError).code).toBe("RESOURCE_VERSION_CONFLICT");
        expect((e as ApiError).status).toBe(409);
      },
    );
  });
});

describe("apps data mapping wire (naslo-0g55d)", () => {
  it("lists mappings over GET with no body and no If-Match (session read face)", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, {
      uid: "app-1",
      mappings: [{
        uid: "appvol-1", target: "/data", refKind: "Space", refUid: "spc-a",
        refPath: "app/data", createdAt: "2026-11-20T08:00:00Z",
      }],
    }));
    const list = await listAppVolumes("app-1");
    const call = lastCall();
    expect(call.url).toBe(managerPath("/api/v1/apps/app-1/volumes"));
    expect(call.init.method).toBe("GET");
    expect(call.init.body).toBeUndefined();
    expect(headersOf(call.init)[IF_MATCH_HEADER_NAME]).toBeUndefined();
    // The product vocabulary rides verbatim: refKind Space|Folder, refPath
    // is the space-relative path ("" = whole space).
    expect(list.mappings[0]?.refKind).toBe("Space");
    expect(list.mappings[0]?.refPath).toBe("app/data");
  });

  it("adds a mapping over POST with the request vocabulary field-for-field", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, {
      uid: "appvol-2", target: "/media", refKind: "Folder", refUid: "shf-live",
      createdAt: "2026-11-20T08:00:00Z",
    }));
    const row = await addAppVolume("app-1", {
      target: "/media", refKind: "Folder", refUid: "shf-live",
    });
    const call = lastCall();
    expect(call.url).toBe(managerPath("/api/v1/apps/app-1/volumes"));
    expect(call.init.method).toBe("POST");
    expect(JSON.parse(String(call.init.body))).toEqual({
      target: "/media", refKind: "Folder", refUid: "shf-live",
    });
    expect(headersOf(call.init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(row.uid).toBe("appvol-2");
    // refPath omitted = absent on the wire (the domain's whole-space shape).
  });

  it("removes a mapping over DELETE with the volume uid in the path", async () => {
    fetchMock.mockResolvedValueOnce(new Response(null, { status: 204 }));
    await removeAppVolume("app-1", "appvol-9");
    const call = lastCall();
    expect(call.url).toBe(managerPath("/api/v1/apps/app-1/volumes/appvol-9"));
    expect(call.init.method).toBe("DELETE");
    expect(call.init.body).toBeUndefined();
    expect(headersOf(call.init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
  });

  it("fetches the runtime confirmation receipt over GET (session read face)", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, {
      uid: "app-1",
      mounts: [{
        container: "nas-abc_web-1",
        mounts: [{ type: "bind", source: "/srv/spaces/disk-a/app/data", destination: "/data", rw: false }],
      }],
      check: [{ volumeUid: "appvol-1", target: "/data", mounted: true, observedSource: "/srv/spaces/disk-a/app/data" }],
      unmappedTargets: ["/var/lib/app"],
    }));
    const v = await getAppVolumeMounts("app-1");
    const call = lastCall();
    expect(call.url).toBe(managerPath("/api/v1/apps/app-1/mounts"));
    expect(call.init.method).toBe("GET");
    expect(call.init.body).toBeUndefined();
    // The dual-source receipt decodes verbatim: engine words on mounts,
    // the target-level verdict on check, the host source carried through.
    expect(v.mounts[0]?.mounts[0]?.source).toBe("/srv/spaces/disk-a/app/data");
    expect(v.check[0]?.mounted).toBe(true);
    expect(v.unmappedTargets).toEqual(["/var/lib/app"]);
  });

  it("passes the domain's typed refusal through verbatim (tombstone reference 404)", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(404, {
      error: {
        code: "NOT_FOUND",
        message: "referenced shared folder is Deleted (tombstone): not a mappable target",
        details: { refUid: "shf-gone", status: "Deleted" },
      },
    }));
    await addAppVolume("app-1", { target: "/old", refKind: "Folder", refUid: "shf-gone" }).then(
      () => { throw new Error("expected refusal"); },
      (e) => {
        expect(e).toBeInstanceOf(ApiError);
        expect((e as ApiError).code).toBe("NOT_FOUND");
        expect((e as ApiError).status).toBe(404);
      },
    );
  });
});
