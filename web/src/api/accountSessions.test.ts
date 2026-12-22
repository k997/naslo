/*
 * Account session wire-pin tests (naslo-hm4.3). Every assertion pins ONE
 * wire fact against internal/api/account_sessions.go (naslo-0t4.5.5) —
 * the Go file is the contract; if either side drifts these go red by
 * construction:
 *
 *  - routes (account_sessions.go Handler): GET /api/v1/account/sessions,
 *    DELETE /api/v1/account/sessions/{id};
 *  - list envelope {sessions: [...]} decoded field-for-field
 *    (api.AccountSession: id/current/issuedAt/idleExpiresAt/
 *    absoluteExpiresAt — id is the 12-hex PREFIX, the full token hash
 *    never crosses the wire); an empty list arrives as [];
 *  - GET is safe: no CSRF header, no Idempotency-Key, no request body;
 *  - revoke is DELETE with NO request body, carries the CSRF double-submit
 *    header and a fresh Idempotency-Key (client.ts unsafe-method contract;
 *    this face has NO If-Match precondition — 204 resolves undefined);
 *  - typed refusals pass through verbatim and are never retried here:
 *    404 NOT_FOUND for unknown/dead id (one answer, no enumeration
 *    difference), 422 SCHEMA_INVALID for an ambiguous/malformed prefix
 *    (domain RevokeByHashPrefix: "refuse to guess"), 401 UNAUTHORIZED
 *    when the requesting session is already gone.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  ACCOUNT_SESSION_PATH,
  ACCOUNT_SESSIONS_PATH,
  listAccountSessions,
  revokeAccountSession,
} from "./accountSessions.ts";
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

// Full api.AccountSession fixture: every wire field, values the server
// actually produces (12-hex prefix id, RFC3339 UTC timestamps).
const SESSION_CURRENT: Record<string, unknown> = {
  id: "a1b2c3d4e5f6",
  current: true,
  issuedAt: "2026-10-06T08:00:00Z",
  idleExpiresAt: "2026-10-06T12:00:00Z",
  absoluteExpiresAt: "2026-10-06T20:00:00Z",
};

const SESSION_OTHER: Record<string, unknown> = {
  id: "9f8e7d6c5b4a",
  current: false,
  issuedAt: "2026-10-05T08:00:00Z",
  idleExpiresAt: "2026-10-06T11:30:00Z",
  absoluteExpiresAt: "2026-10-06T16:00:00Z",
};

describe("account sessions wire pin", () => {
  it("GETs /api/v1/account/sessions and decodes the list field-for-field", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { sessions: [SESSION_OTHER, SESSION_CURRENT] }),
    );
    const res = await listAccountSessions();
    const { url, init } = lastCall();
    expect(ACCOUNT_SESSIONS_PATH).toBe("/api/v1/account/sessions"); // route literal
    expect(url).toBe(ACCOUNT_SESSIONS_PATH);
    expect(init.method).toBe("GET");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBeUndefined(); // GET is safe
    expect(headersOf(init)["Idempotency-Key"]).toBeUndefined();
    expect(init.body).toBeUndefined();
    expect(res.sessions).toEqual([SESSION_OTHER, SESSION_CURRENT]); // every field survives
  });

  it("decodes an honest empty list as []", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { sessions: [] }));
    const res = await listAccountSessions();
    expect(res.sessions).toEqual([]); // [] — never null/undefined
  });

  it("DELETEs sessions/{id} with CSRF + Idempotency-Key and no body; 204 resolves undefined", async () => {
    fetchMock.mockImplementation(async () => new Response(null, { status: 204 }));
    const res = await revokeAccountSession("9f8e7d6c5b4a");
    const { url, init } = lastCall();
    expect(ACCOUNT_SESSION_PATH).toBe("/api/v1/account/sessions/{id}"); // route literal
    expect(url).toBe("/api/v1/account/sessions/9f8e7d6c5b4a");
    expect(init.method).toBe("DELETE");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123"); // double-submit echo
    expect(headersOf(init)["Idempotency-Key"]).toBeTruthy();
    expect(headersOf(init)["If-Match"]).toBeUndefined(); // no precondition on this face
    expect(init.body).toBeUndefined();
    expect(res).toBeUndefined(); // 204
  });

  it("surfaces an unknown/dead id as typed NOT_FOUND verbatim (one answer, no enumeration)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(404, { error: { code: "NOT_FOUND", message: "account: no such session" } }),
    );
    const err = await revokeAccountSession("000000000000").then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    const apiErr = err as ApiError;
    expect(apiErr.status).toBe(404);
    expect(apiErr.code).toBe("NOT_FOUND");
    expect(apiErr.wire.message).toBe("account: no such session");
  });

  it("surfaces an ambiguous prefix as typed SCHEMA_INVALID — never revoked on a guess", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(422, {
        error: {
          code: "SCHEMA_INVALID",
          message: "auth: session id prefix matches multiple sessions; refuse to guess",
        },
      }),
    );
    const err = await revokeAccountSession("a1b2c3d4e5f6").then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    const apiErr = err as ApiError;
    expect(apiErr.status).toBe(422);
    expect(apiErr.code).toBe("SCHEMA_INVALID");
    expect(apiErr.wire.message).toBe(
      "auth: session id prefix matches multiple sessions; refuse to guess",
    );
  });

  it("surfaces a dead requesting session as typed UNAUTHORIZED", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(401, { error: { code: "UNAUTHORIZED", message: "account: session required" } }),
    );
    const err = await listAccountSessions().then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    const apiErr = err as ApiError;
    expect(apiErr.status).toBe(401);
    expect(apiErr.code).toBe("UNAUTHORIZED");
    expect(apiErr.isUnauthenticated).toBe(true);
  });
});
