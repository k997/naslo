/*
 * Account password self-service wire-pin tests (naslo-vurw). Every
 * assertion pins ONE wire fact against internal/api/account_password.go
 * (the Go file is the contract; if either side drifts these go red by
 * construction):
 *
 *  - route literal POST /api/v1/account/password;
 *  - the body is the two password fields VERBATIM (no invented fields
 *    — the server rejects unknown ones);
 *  - POST carries the CSRF double-submit header (client.ts unsafe-
 *    method contract);
 *  - the 200 body decodes into {credentialEpoch, reloginRequired} with
 *    reloginRequired true (every session dies with the change);
 *  - typed refusals pass through as ApiError (wrong current password
 *    401, weak new password 422, limiter backoff 503 with
 *    retryAfterSeconds) and are never retried here.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  ACCOUNT_PASSWORD_PATH,
  changeAccountPassword,
} from "./accountPassword.ts";
import { ApiError, CSRF_COOKIE_NAME, CSRF_HEADER_NAME, on401 } from "./client.ts";

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=test-csrf-token`;
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("POST /api/v1/account/password", () => {
  it("posts the two password fields verbatim with the CSRF header", async () => {
    fetchMock.mockResolvedValue(
      jsonResponse(200, { credentialEpoch: 5, reloginRequired: true }),
    );
    const result = await changeAccountPassword("current-pw-12345", "a brand new strong pw");
    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(ACCOUNT_PASSWORD_PATH);
    expect(init.method).toBe("POST");
    const headers = init.headers as Record<string, string>;
    expect(headers[CSRF_HEADER_NAME]).toBe("test-csrf-token");
    // Body VERBATIM — no invented fields (an unknown field is a
    // server-side 422).
    expect(JSON.parse(String(init.body))).toEqual({
      currentPassword: "current-pw-12345",
      newPassword: "a brand new strong pw",
    });
    expect(result).toEqual({ credentialEpoch: 5, reloginRequired: true });
  });

  it("passes the wrong-current-password 401 through verbatim without retrying", async () => {
    fetchMock.mockResolvedValue(
      jsonResponse(401, {
        error: { code: "UNAUTHORIZED", message: "account: invalid credentials" },
      }),
    );
    const err = await changeAccountPassword("nope", "a brand new strong pw").catch(
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).status).toBe(401);
    expect((err as ApiError).code).toBe("UNAUTHORIZED");
    expect((err as ApiError).message).toBe("account: invalid credentials");
    expect(fetchMock).toHaveBeenCalledTimes(1); // no blind retry
  });

  it("wrong-current-password 401 does NOT raise the global 401 event (naslo-kskf, NX-0455)", async () => {
    // A per-request credential refusal is not session death: the panel
    // renders it in place; the shell must stay up.
    const events: number[] = [];
    const off = on401((status) => events.push(status));
    fetchMock.mockResolvedValue(
      jsonResponse(401, {
        error: { code: "UNAUTHORIZED", message: "account: invalid credentials" },
      }),
    );
    await changeAccountPassword("nope", "a brand new strong pw").catch(
      () => undefined,
    );
    expect(events).toEqual([]);
    off();
  });

  it("passes the weak-new-password 422 through verbatim", async () => {
    fetchMock.mockResolvedValue(
      jsonResponse(422, {
        error: {
          code: "SCHEMA_INVALID",
          message: "auth: password must contain at least 12 characters",
        },
      }),
    );
    const err = await changeAccountPassword("current-pw-12345", "short").catch(
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).status).toBe(422);
    expect((err as ApiError).code).toBe("SCHEMA_INVALID");
    expect((err as ApiError).message).toContain("at least 12 characters");
  });

  it("passes the limiter backoff 503 through verbatim", async () => {
    fetchMock.mockResolvedValue(
      jsonResponse(503, {
        error: {
          code: "SERVER_BUSY",
          message: "account: too many failed attempts; retry later",
          details: ["retryAfterSeconds:7"],
        },
      }),
    );
    const err = await changeAccountPassword("current-pw-12345", "a brand new strong pw").catch(
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).status).toBe(503);
    expect((err as ApiError).code).toBe("SERVER_BUSY");
  });
});
