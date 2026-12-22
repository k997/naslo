/*
 * Native-services wire-pin tests (naslo-53j.6 list + naslo-mn89 verb
 * face). Every assertion pins ONE wire fact against
 * internal/api/nativesvc.go — the Go file is the contract; if either
 * side drifts these go red by construction:
 *
 *  - route (nativesvc.go Handler): GET /api/v1/services;
 *  - the answer is a BARE ARRAY of api.NativeServiceView rows decoded
 *    field-for-field (uid/unit/binary?/identityState/disputeReason?/
 *    creation/active?/enabled?/createdAt/updatedAt — the live
 *    word observations landed naslo-jaq) — no envelope object;
 *  - GET is safe: no CSRF header, no Idempotency-Key, no request body;
 *  - typed refusals pass through verbatim, never retried here.
 *
 * Verb face (naslo-mn89, nativesvc.go Handler openapi.yaml:3078-3191):
 * register POST {unit, binary?}, state GET, start/stop POST (no body),
 * impact GET ?action=…, retire DELETE — all wired verbs of the SAME Go
 * face, none invented. The admin gate (naslo-qi8u: management writes are
 * NAS-Admin-only)
 * answers typed 403 PERMISSION_DENIED and pins pass it through verbatim.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  SERVICES_PATH,
  SERVICE_PATH,
  listNativeServices,
  registerNativeService,
  getNativeServiceState,
  startNativeService,
  stopNativeService,
  getNativeServiceImpact,
  retireNativeService,
  NATIVE_SERVICE_ACTIONS,
  type NativeServiceControl,
  type NativeServiceImpact,
  type NativeServiceRetire,
} from "./services.ts";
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

// Full api.NativeServiceView fixtures (nativesvc.go:73-82).
const SERVICE_CONFIRMED: Record<string, unknown> = {
  uid: "pin-aaaaaaaaaaaaaaaaaaaaaa",
  unit: "naslo-helper.service",
  binary: "/usr/local/bin/nas-helper",
  identityState: "CONFIRMED",
  creation: "REGISTERED",
  active: { word: "active", known: true },
  enabled: { word: "enabled", known: true },
  createdAt: "2026-10-06T08:00:00Z",
  updatedAt: "2026-10-06T08:00:00Z",
};

const SERVICE_DISPUTED: Record<string, unknown> = {
  uid: "pin-bbbbbbbbbbbbbbbbbbbbbb",
  unit: "smbd.service",
  identityState: "DISPUTED",
  disputeReason: "unit predates NAS management",
  creation: "IMPORTED",
  createdAt: "2026-10-06T08:01:00Z",
  updatedAt: "2026-10-06T08:01:00Z",
};

describe("native services list wire pin", () => {
  it("GETs /api/v1/services and decodes the BARE array field-for-field", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, [SERVICE_CONFIRMED, SERVICE_DISPUTED]));
    const res = await listNativeServices();
    const { url, init } = lastCall();
    expect(SERVICES_PATH).toBe("/api/v1/services"); // route literal
    expect(url).toBe(managerPath(SERVICES_PATH));
    expect(init.method).toBe("GET");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBeUndefined(); // GET is safe
    expect(headersOf(init)["Idempotency-Key"]).toBeUndefined();
    expect(init.body).toBeUndefined();
    // Every field survives verbatim — including the disputed identity's
    // reason (omitempty stays present when the server carries it).
    expect(res).toEqual([SERVICE_CONFIRMED, SERVICE_DISPUTED]);
  });

  it("decodes an empty registry as []", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, []));
    const res = await listNativeServices();
    expect(res).toEqual([]);
  });

  it("surfaces a typed refusal verbatim", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(401, { error: { code: "UNAUTHORIZED", message: "native services: session required" } }),
    );
    const err = await listNativeServices().then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("UNAUTHORIZED");
    expect((err as ApiError).wire.message).toBe("native services: session required");
  });
});

// --- verb face (naslo-mn89; nativesvc.go Handler, openapi.yaml:3078-3191) ---

const UID = "pin-abcdefghijklmnopqrst";

function servicePath(suffix: string): string {
  return `/api/v1/services/${encodeURIComponent(UID)}${suffix}`;
}

// api.NativeServiceControlView fixture (nativesvc.go:117-125): the
// three-state receipt; activeWord is the is-active re-observation.
const CONTROL: Record<string, unknown> = {
  uid: UID,
  unit: "smbd.service",
  verb: "start",
  state: "Succeeded",
  activeWord: "active",
  activeKnown: true,
};

// api.NativeServiceImpactView fixture (nativesvc.go): affected resources
// are an informational pre-check; the NAS Admin role gates writes.
const IMPACT: Record<string, unknown> = {
  instanceUid: UID,
  provider: "nativesvc",
  action: "process.start",
  affected: ["smbd.service process"],
  reason: "starts the registered host unit",
};

// api.NativeServiceRetireView fixture (nativesvc.go:151-156).
const RETIRE: Record<string, unknown> = {
  uid: UID,
  unit: "smbd.service",
  rowExisted: true,
  recordRemoved: true,
};

// api.NativeServiceStateView fixture (nativesvc.go:108-113): the two axes
// stay independent; the words stay verbatim.
const STATE: Record<string, unknown> = {
  uid: UID,
  unit: "smbd.service",
  active: { word: "active", known: true },
  enabled: { word: "enabled", known: true },
};

describe("native service verb-face vocabulary pin", () => {
  it("pins the closed impact-action vocabulary (native services have NO config.apply/users.write face)", () => {
    expect(NATIVE_SERVICE_ACTIONS).toEqual(["process.start", "process.stop"]);
  });
});

describe("native service register wire pin", () => {
  it("POSTs {unit, binary} and decodes the registration projection", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, SERVICE_CONFIRMED));
    const view = await registerNativeService("naslo-helper.service", "/usr/local/bin/nas-helper");
    const { url, init } = lastCall();
    expect(url).toBe(managerPath(SERVICES_PATH));
    expect(init.method).toBe("POST");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(headersOf(init)["Idempotency-Key"]).toBeTruthy();
    expect(JSON.parse(String(init.body))).toEqual({
      unit: "naslo-helper.service",
      binary: "/usr/local/bin/nas-helper",
    });
    expect(view).toEqual(SERVICE_CONFIRMED);
  });

  it("omits the binary field when importing without one (the domain invents no data)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, SERVICE_DISPUTED));
    await registerNativeService("smbd.service");
    expect(JSON.parse(String(lastCall().init.body))).toEqual({ unit: "smbd.service" });
  });

  it("surfaces the admin-gate 403 PERMISSION_DENIED verbatim (naslo-qi8u: register is NAS-Admin-only)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(403, {
        error: {
          code: "PERMISSION_DENIED",
          message: "native services: registering a host service requires the admin role",
        },
      }),
    );
    const err = await registerNativeService("smbd.service").then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).status).toBe(403);
    expect((err as ApiError).code).toBe("PERMISSION_DENIED");
    expect((err as ApiError).wire.message).toBe(
      "native services: registering a host service requires the admin role",
    );
  });
});

describe("native service state wire pin", () => {
  it("GETs the per-service state and decodes the two independent word axes", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, STATE));
    const view = await getNativeServiceState(UID);
    const { url, init } = lastCall();
    expect(SERVICE_PATH).toBe("/api/v1/services/{uid}");
    expect(url).toBe(managerPath(servicePath("")));
    expect(init.method).toBe("GET");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBeUndefined();
    expect(view).toEqual(STATE);
  });
});

describe("native service start/stop wire pin", () => {
  it("POSTs start with no body and decodes the three-state receipt", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, CONTROL));
    const view: NativeServiceControl = await startNativeService(UID);
    const { url, init } = lastCall();
    expect(url).toBe(managerPath(servicePath("/start")));
    expect(init.method).toBe("POST");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(headersOf(init)["Idempotency-Key"]).toBeTruthy();
    expect(init.body).toBeUndefined();
    expect(view).toEqual(CONTROL);
    expect(view.state).toBe("Succeeded"); // the three-state word verbatim
  });

  it("POSTs stop with no body and decodes the receipt", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { ...CONTROL, verb: "stop", state: "Failed", activeWord: "active", detail: "stop timed out" }),
    );
    const view = await stopNativeService(UID);
    const { url } = lastCall();
    expect(url).toBe(managerPath(servicePath("/stop")));
    expect(view.state).toBe("Failed");
    expect(view.activeWord).toBe("active");
  });


});

describe("native service impact wire pin", () => {
  it("GETs the impact pre-check with the action query verbatim", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, IMPACT));
    const view: NativeServiceImpact = await getNativeServiceImpact(UID, "process.start");
    const { url, init } = lastCall();
    expect(url).toBe(managerPath(`${servicePath("/impact")}?action=process.start`));
    expect(init.method).toBe("GET");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBeUndefined();
    expect(view).toEqual(IMPACT);
    expect(view.provider).toBe("nativesvc");
  });
});


describe("native service retire wire pin", () => {
  it("DELETEs the registration and decodes the retire receipt (the host unit is NOT touched)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, RETIRE));
    const view: NativeServiceRetire = await retireNativeService(UID);
    const { url, init } = lastCall();
    expect(url).toBe(managerPath(servicePath("")));
    expect(init.method).toBe("DELETE");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(headersOf(init)["Idempotency-Key"]).toBeTruthy();
    expect(init.body).toBeUndefined();
    expect(view).toEqual(RETIRE);
    expect(view.rowExisted).toBe(true);
    expect(view.recordRemoved).toBe(true);
  });

  it("surfaces the admin-gate 403 PERMISSION_DENIED verbatim (naslo-qi8u: retire is NAS-Admin-only)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(403, {
        error: {
          code: "PERMISSION_DENIED",
          message: "native services: retiring a registration requires the admin role",
        },
      }),
    );
    const err = await retireNativeService(UID).then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("PERMISSION_DENIED");
    expect((err as ApiError).wire.message).toBe(
      "native services: retiring a registration requires the admin role",
    );
  });
});
