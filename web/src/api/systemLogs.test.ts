/*
 * System-logs wire-pin tests (naslo-j7ic). Every assertion pins ONE wire
 * fact against internal/api/logs.go + docs/api/openapi.yaml
 * (/api/v1/system-logs) — the Go file is the contract; if either side
 * drifts these go red by construction:
 *
 *  - route (logs.go Handler): GET /api/v1/system-logs;
 *  - query words pass through VERBATIM (scope required; unit/level/from/
 *    until/limit optional; empty axes omitted — no client-side vocabulary
 *    or membership pre-validation, the domain is the single owner);
 *  - GET is safe: no CSRF header, no Idempotency-Key, no request body;
 *  - SystemLogPage decodes field-for-field (scope/entries/hasMore/partial
 *    required; unit/nextUntil stay ABSENT when the server omits them);
 *  - a 200 whose envelope is not the contracted shape is client-side
 *    INTERNAL wire drift, never an empty journal;
 *  - typed refusals pass through verbatim, never retried here.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  SYSTEM_LOGS_PATH,
  SYSTEM_LOG_LEVELS,
  SYSTEM_LOG_SCOPES,
  listSystemLogs,
} from "./systemLogs.ts";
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

// Full logs.go SystemLogPage fixture (entries newest first, as served).
const PAGE: Record<string, unknown> = {
  scope: "nas",
  entries: [
    { at: "2026-10-09T08:00:00.123456Z", message: "nasd: listening on :443" },
    { at: "2026-10-09T07:59:00.000000Z", message: "nas-helper: journal.read ok" },
  ],
  hasMore: true,
  nextUntil: "2026-10-09T07:59:00.000000Z",
  partial: false,
};

describe("system logs wire pin", () => {
  it("pins the route literal and the contract's closed vocabularies", () => {
    expect(SYSTEM_LOGS_PATH).toBe("/api/v1/system-logs"); // logs.go route literal
    expect([...SYSTEM_LOG_SCOPES]).toEqual(["nas", "managed"]); // openapi enum
    expect([...SYSTEM_LOG_LEVELS]).toEqual([
      "emerg",
      "alert",
      "crit",
      "err",
      "warning",
      "notice",
      "info",
      "debug",
    ]); // helper.ValidateJournalPriority's words
  });

  it("GETs with scope only when every other axis is empty", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, PAGE));
    await listSystemLogs({ scope: "nas" });
    const { url, init } = lastCall();
    expect(url).toBe(managerPath("/api/v1/system-logs?scope=nas"));
    expect(init.method).toBe("GET");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBeUndefined(); // GET is safe
    expect(headersOf(init)["Idempotency-Key"]).toBeUndefined();
    expect(init.body).toBeUndefined();
  });

  it("passes every filter word through verbatim, in contract order", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, PAGE));
    await listSystemLogs({
      scope: "managed",
      unit: "smbd.service",
      level: "err",
      from: "2026-10-09T00:00:00Z",
      until: "2026-10-09T07:59:00.000000Z",
      limit: 100,
    });
    const { url } = lastCall();
    expect(url).toBe(
      managerPath(
        "/api/v1/system-logs?scope=managed&unit=smbd.service&level=err" +
          "&from=2026-10-09T00%3A00%3A00Z&until=2026-10-09T07%3A59%3A00.000000Z&limit=100",
      ),
    );
  });

  it("omits empty-string axes (an empty axis is the domain's wildcard)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, PAGE));
    await listSystemLogs({ scope: "nas", unit: "", level: "", until: "" });
    const { url } = lastCall();
    expect(url).toBe(managerPath("/api/v1/system-logs?scope=nas"));
  });

  it("decodes the page field-for-field, keeping omitempty facts absent", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, PAGE));
    const page = await listSystemLogs({ scope: "nas" });
    expect(page).toEqual(PAGE);
  });

  it("keeps unit/nextUntil absent when the server omits them (no zero-value stand-ins)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { scope: "nas", entries: [], hasMore: false, partial: false }),
    );
    const page = await listSystemLogs({ scope: "nas" });
    expect(page).toEqual({ scope: "nas", entries: [], hasMore: false, partial: false });
    expect("unit" in page).toBe(false);
    expect("nextUntil" in page).toBe(false);
  });

  it("raises client-side INTERNAL on a malformed envelope (wire drift is not data)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { scope: "nas", entries: "not-an-array", hasMore: false, partial: false }),
    );
    const err = await listSystemLogs({ scope: "nas" }).then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("INTERNAL");
    expect((err as ApiError).wire.message).toBe("system logs: malformed page envelope");
  });

  it("surfaces a typed admin-gate refusal verbatim (never retried here)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(403, { error: { code: "PERMISSION_DENIED", message: "logs: viewing system logs requires the admin role" } }),
    );
    const err = await listSystemLogs({ scope: "nas" }).then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("PERMISSION_DENIED");
    expect((err as ApiError).wire.message).toBe("logs: viewing system logs requires the admin role");
  });

  it("surfaces a typed unlisted-unit refusal verbatim", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(404, { error: { code: "NOT_FOUND", message: 'logs: unit "nope.service" is not one of the NAS\'s own units' } }),
    );
    const err = await listSystemLogs({ scope: "nas", unit: "nope.service" }).then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("NOT_FOUND");
  });
});
