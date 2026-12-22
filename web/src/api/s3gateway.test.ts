/*
 * S3 gateway plane wire-pin tests (naslo-mn89) over
 * internal/api/s3gateway.go — the Go file is the single source of truth;
 * these pins go red by construction if either side drifts:
 *
 *  - routes (s3gateway.go Handler, openapi.yaml:3273-3306):
 *      GET /api/v1/sharing/s3gateway/instances/{instanceUid}/observation
 *      PUT /api/v1/sharing/s3gateway/instances/{instanceUid}/plan
 *  - PLAN-ONLY boundary, pinned at the module surface: the client exports
 *    observation + plan and NOTHING else — this face has NO deploy/stop
 *    process verbs (the plan apply IS the lifecycle; its receipt answers
 *    serving/provably-dead/unknown). An invented verb shows up as an
 *    unexpected export key here.
 *  - the answers decode field-for-field (api.SharingS3Gateway* shapes);
 *    the action vocabulary is the wire's closed S3 token set (never
 *    folded to RW/RO); root credentials ride the request body only.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import * as s3gateway from "./s3gateway.ts";
import {
  S3GATEWAY_INSTANCE_PATH,
  getS3GatewayObservation,
  applyS3GatewayPlan,
  S3GATEWAY_ACTIONS,
  S3GATEWAY_METADATA,
  type S3GatewayObservationView,
  type S3GatewayPlanReceiptView,
} from "./s3gateway.ts";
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

// api.SharingS3GatewayObservation fixture — the full three-chain shape.
const OBSERVATION: Record<string, unknown> = {
  instanceUid: UID,
  planPersisted: true,
  planDigest: "bbb222",
  evidence: {
    availability: "Unknown",
    reachability: { outcome: "Reachable" },
    face: {
      outcome: "Served",
      probes: [
        { bucket: "media", verdict: "positive", policyMatch: "equal" },
        { bucket: "vault", verdict: "undecided", policyMatch: "undecided", detail: "403 hides absence and denial alike" },
      ],
    },
    plan: { outcome: "Match", expectedDigest: "bbb222", observedDigest: "bbb222" },
  },
};

// The pre-first-landing shape: planPersisted=false, evidence absent.
const OBSERVATION_FRESH: Record<string, unknown> = {
  instanceUid: UID,
  planPersisted: false,
  detail: "no plan persisted yet (first landing pending)",
};

// api.SharingS3GatewayPlanRequest fixture — the wire body verbatim
// (root credentials ride THIS body only; they never come back).
const PLAN_REQUEST = {
  expectedPlanDigest: "bbb222",
  rootAccessKey: "AKIAIOSFODNN7EXAMPLE",
  rootSecretKey: "wJalrXUtnFEMI",
  probeTLSInsecure: true,
  endpoint: { address: "127.0.0.1", port: 9000, trusted: false },
  region: "us-east-1",
  healthPath: "/health",
  metadata: "xattr" as const,
  readOnly: false,
  bucketLinks: false,
  tls: {},
  buckets: [
    {
      name: "media",
      grants: [{ account: "EXAMPLEALICE", actions: ["s3:GetObject", "s3:ListBucket"] }],
    },
  ],
};

// api.SharingS3GatewayPlanReceipt fixture.
const PLAN_RECEIPT: Record<string, unknown> = {
  state: "serving",
  loadKnown: true,
  addr: "http://127.0.0.1:9000",
  planDigest: "ccc333",
  evidence: OBSERVATION["evidence"],
};

function planPath(suffix: string): string {
  return `/api/v1/sharing/s3gateway/instances/${encodeURIComponent(UID)}${suffix}`;
}

describe("s3gateway plan-only boundary (module surface pin)", () => {
  it("exports exactly the observation+plan face — no lifecycle verbs exist to invent", () => {
    const exports = Object.keys(s3gateway).sort();
    expect(exports).toEqual(
      [
        "S3GATEWAY_ACTIONS",
        "S3GATEWAY_INSTANCE_PATH",
        "S3GATEWAY_METADATA",
        "applyS3GatewayPlan",
        "getS3GatewayObservation",
      ].sort(),
    );
  });

  it("pins the closed S3 action vocabulary verbatim (never folded to RW/RO)", () => {
    expect(S3GATEWAY_ACTIONS).toEqual([
      "s3:GetObject",
      "s3:PutObject",
      "s3:DeleteObject",
      "s3:ListBucket",
    ]);
  });

  it("pins the metadata vocabulary verbatim (absence never backfills a default)", () => {
    expect(S3GATEWAY_METADATA).toEqual(["xattr", "sidecar", "nometa"]);
  });
});

describe("s3gateway observation wire pin", () => {
  it("GETs the observation route and decodes the three-chain evidence field-for-field", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, OBSERVATION));
    const view: S3GatewayObservationView = await getS3GatewayObservation(UID);
    const { url, init } = lastCall();
    expect(S3GATEWAY_INSTANCE_PATH).toBe("/api/v1/sharing/s3gateway/instances/{instanceUid}");
    expect(url).toBe(managerPath(planPath("/observation")));
    expect(init.method).toBe("GET");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBeUndefined(); // GET is safe
    expect(init.body).toBeUndefined();
    expect(view).toEqual(OBSERVATION);
  });

  it("decodes the pre-first-landing shape (planPersisted=false, evidence absent)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, OBSERVATION_FRESH));
    const view = await getS3GatewayObservation(UID);
    expect(view).toEqual(OBSERVATION_FRESH);
    expect(view.evidence).toBeUndefined();
  });
});

describe("s3gateway plan wire pin", () => {
  it("PUTs the plan request body verbatim and decodes the three-state receipt", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, PLAN_RECEIPT));
    const view: S3GatewayPlanReceiptView = await applyS3GatewayPlan(UID, PLAN_REQUEST);
    const { url, init } = lastCall();
    expect(url).toBe(managerPath(planPath("/plan")));
    expect(init.method).toBe("PUT");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(headersOf(init)["Idempotency-Key"]).toBeTruthy();
    expect(JSON.parse(String(init.body))).toEqual(PLAN_REQUEST);
    expect(view).toEqual(PLAN_RECEIPT);
    expect(view.state).toBe("serving");
    // The root credentials NEVER ride the receipt back.
    expect(JSON.stringify(view)).not.toContain("wJalrXUtnFEMI");
  });



  it("surfaces the typed 409 RESOURCE_VERSION_CONFLICT baseline drift verbatim", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(409, {
        error: { code: "RESOURCE_VERSION_CONFLICT", message: "plan drifted outside this submission" },
      }),
    );
    const err = await applyS3GatewayPlan(UID, PLAN_REQUEST).then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("RESOURCE_VERSION_CONFLICT");
  });
});
