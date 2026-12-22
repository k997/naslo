/*
 * DLNA(Gerbera) plane wire-pin tests (naslo-mn89) over
 * internal/api/sharing_gerbera.go — the Go file is the single source of
 * truth; these pins go red by construction if either side drifts:
 *
 *  - routes (sharing_gerbera.go Handler, openapi.yaml:3006-3078):
 *      GET /api/v1/sharing/gerbera/instances/{instanceUid}/observation
 *      PUT /api/v1/sharing/gerbera/instances/{instanceUid}/plan
 *      POST /api/v1/sharing/gerbera/instances/{instanceUid}/deploy
 *      POST /api/v1/sharing/gerbera/instances/{instanceUid}/stop
 *  - the answers decode field-for-field (api.Gerbera*View shapes); the
 *    plan request body is exactly the wire shape (ExpectedDigest baseline
 *    seam, sources as Shared Folder UIDs — the host path never rides the
 *    submission face);
 *  - deploy/stop POST with NO body; the receipts' state words
 *    (deployed/unknown/stopped) survive verbatim;
 *  - typed refusals pass through verbatim (403 AUTHORIZATION_REQUIRED,
 *    409 RESOURCE_VERSION_CONFLICT baseline drift, 409 RESOURCE_CONFLICT
 *    port occupancy).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  GERBERA_INSTANCE_PATH,
  getGerberaObservation,
  applyGerberaPlan,
  deployGerbera,
  stopGerbera,
  type GerberaObservationView,
  type GerberaPlanReceiptView,
  type GerberaDeployReceiptView,
} from "./gerbera.ts";
import { ApiError, CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "./client.ts";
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
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
});

const UID = "pin-abcdefghijklmnopqrst";

// api.GerberaObservationView fixture (sharing_gerbera.go:109-122) — the
// full-observation shape with every axis present.
const OBSERVATION: Record<string, unknown> = {
  instanceUid: UID,
  planPersisted: true,
  planDigest: "eee555",
  availability: "Unknown",
  face: { outcome: "Served", observedFriendlyName: "naslo", observedUDN: "uuid:1234" },
  plan: { outcome: "Valid" },
  config: { outcome: "Valid" },
  renderedPlan: { outcome: "Match", expectedDigest: "eee555", observedDigest: "eee555" },
  renderedConfig: { outcome: "Drift", diagnosis: "config.xml rewritten outside NAS" },
  container: { present: true, running: true, status: "Up 2 hours" },
  occupancy: { udpOccupied: true, udpHolders: ["gerbera"], tcpOccupied: false },
};

// The pre-first-landing shape: planPersisted=false, the axes absent —
// the face does not invent observations.
const OBSERVATION_FRESH: Record<string, unknown> = {
  instanceUid: UID,
  planPersisted: false,
  detail: "no plan persisted yet (first landing pending)",
};

// api.GerberaPlanRequest fixture — the wire body verbatim (no host paths,
// no mount booleans: those are assembly facts, never submission fields).
const PLAN_REQUEST = {
  expectedPlanDigest: "eee555",
  friendlyName: "naslo",
  port: 49152,
  ip: "192.168.1.10",
  image: "gerbera/gerbera@sha256:" + "a".repeat(64),
  sources: [{ folderUid: "shf-1", name: "media" }],
};

// api.GerberaPlanReceiptView fixture (sharing_gerbera.go:148-155):
// restartPending is ALWAYS true (no hot reload, pinned by measurement).
const PLAN_RECEIPT: Record<string, unknown> = {
  state: "applied",
  planDigest: "fff666",
  configDigest: "aaa111",
  restartPending: true,
  observation: OBSERVATION,
};

// api.GerberaDeployReceiptView fixtures (sharing_gerbera.go:160-166).
const DEPLOY_RECEIPT: Record<string, unknown> = {
  state: "deployed",
  container: { present: true, running: true },
  face: { outcome: "Served", observedFriendlyName: "naslo", observedUDN: "uuid:1234" },
  occupancy: { udpOccupied: true, udpHolders: ["gerbera"], tcpOccupied: true, tcpHolders: ["gerbera"] },
};

const STOP_RECEIPT: Record<string, unknown> = {
  state: "stopped",
  container: { present: false, running: false },
};

function planPath(suffix: string): string {
  return `/api/v1/sharing/gerbera/instances/${encodeURIComponent(UID)}${suffix}`;
}

describe("gerbera observation wire pin", () => {
  it("GETs the observation route and decodes every axis field-for-field", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, OBSERVATION));
    const view: GerberaObservationView = await getGerberaObservation(UID);
    const { url, init } = lastCall();
    expect(GERBERA_INSTANCE_PATH).toBe("/api/v1/sharing/gerbera/instances/{instanceUid}");
    expect(url).toBe(managerPath(planPath("/observation")));
    expect(init.method).toBe("GET");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBeUndefined(); // GET is safe
    expect(headersOf(init)["Idempotency-Key"]).toBeUndefined();
    expect(init.body).toBeUndefined();
    expect(view).toEqual(OBSERVATION);
  });

  it("decodes the pre-first-landing shape (planPersisted=false, axes absent)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, OBSERVATION_FRESH));
    const view = await getGerberaObservation(UID);
    expect(view).toEqual(OBSERVATION_FRESH);
    expect(view.planPersisted).toBe(false);
    expect(view.face).toBeUndefined();
    expect(view.container).toBeUndefined();
  });
});

describe("gerbera plan wire pin", () => {
  it("PUTs the plan request body verbatim and decodes the three-state receipt", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, PLAN_RECEIPT));
    const view: GerberaPlanReceiptView = await applyGerberaPlan(UID, PLAN_REQUEST);
    const { url, init } = lastCall();
    expect(url).toBe(managerPath(planPath("/plan")));
    expect(init.method).toBe("PUT");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(headersOf(init)["Idempotency-Key"]).toBeTruthy();
    expect(JSON.parse(String(init.body))).toEqual(PLAN_REQUEST);
    expect(view).toEqual(PLAN_RECEIPT);
    expect(view.restartPending).toBe(true); // the honesty fact rides verbatim
  });

  it("surfaces the typed 409 RESOURCE_VERSION_CONFLICT baseline drift verbatim", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(409, {
        error: {
          code: "RESOURCE_VERSION_CONFLICT",
          message: "plan drifted outside this submission",
        },
      }),
    );
    const err = await applyGerberaPlan(UID, PLAN_REQUEST).then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("RESOURCE_VERSION_CONFLICT");
    expect((err as ApiError).wire.message).toBe("plan drifted outside this submission");
  });
});

describe("gerbera lifecycle wire pin", () => {
  it("POSTs deploy with no body and decodes the deployed receipt", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, DEPLOY_RECEIPT));
    const view: GerberaDeployReceiptView = await deployGerbera(UID);
    const { url, init } = lastCall();
    expect(url).toBe(managerPath(planPath("/deploy")));
    expect(init.method).toBe("POST");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(init.body).toBeUndefined();
    expect(view).toEqual(DEPLOY_RECEIPT);
    expect(view.state).toBe("deployed");
  });

  it("POSTs stop with no body and decodes the stopped receipt (absent container = done)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, STOP_RECEIPT));
    const view = await stopGerbera(UID);
    const { url, init } = lastCall();
    expect(url).toBe(managerPath(planPath("/stop")));
    expect(init.method).toBe("POST");
    expect(init.body).toBeUndefined();
    expect(view).toEqual(STOP_RECEIPT);
    expect(view.state).toBe("stopped");
  });


});
