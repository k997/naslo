/*
 * TOTP self-service wire-pin tests (naslo-k1f1). Every assertion pins ONE
 * wire fact against internal/api/totp.go (the Go file is the contract; if
 * either side drifts these go red by construction):
 *
 *  - route literals (status/setup/enable/disable under
 *    /api/v1/account/totp);
 *  - the status read is a plain GET with the CSRF-exempt safe shape;
 *  - setup is NOT reauth-gated (naslo-zhop: a PENDING seed is not an
 *    ACTIVE method) — no ticket header, no issue-leg call;
 *  - enable/disable ARE reauth-gated: the issue leg binds
 *    account.totp.enable|disable + the session uid as target + intent {}
 *    (a 6-digit code is a 30-second fact — never pre-bound), and the
 *    mutation legs carry the X-Naslo-Reauth ticket header;
 *  - the {code} body rides VERBATIM (the server strict-decodes; an
 *    invented field is a 422);
 *  - the 200 body decodes into {enabled, credentialEpoch}; typed
 *    refusals (wrong code 401, malformed code 422) pass through as
 *    ApiError and are never retried here.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  TOTP_DISABLE_PATH,
  TOTP_DISABLE_REAUTH_OPERATION,
  TOTP_ENABLE_PATH,
  TOTP_ENABLE_REAUTH_OPERATION,
  TOTP_SETUP_PATH,
  TOTP_STATUS_PATH,
  totpDisable,
  totpEnable,
  totpSetup,
  totpStatus,
} from "./totp.ts";
import { ApiError, CSRF_COOKIE_NAME, CSRF_HEADER_NAME, on401 } from "./client.ts";
import { REAUTH_HEADER, REAUTH_PATH } from "./reauth.ts";
import { stubReauthTransport } from "./reauthTestSupport.ts";
import { sessionStore } from "../store/session.ts";

vi.mock("../ui/prompt.ts", () => ({
  promptDialog: vi.fn().mockResolvedValue("reauth-password"),
  promptDialogWithAlternative: vi.fn().mockResolvedValue({ kind: "submit", value: "reauth-password" }),
}));

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function lastCall(): { url: string; init: RequestInit } {
  const last = fetchMock.mock.calls[fetchMock.mock.calls.length - 1];
  if (last === undefined) throw new Error("no fetch call recorded");
  return { url: String(last[0]), init: last[1] as RequestInit };
}

function headersOf(init: RequestInit): Record<string, string> {
  return (init.headers ?? {}) as Record<string, string>;
}

/** Records the reauth issue-leg bodies (operation/target/intent binding)
 * while stubbing the ticket endpoint. */
function recordIssueLegs(): Array<Record<string, unknown>> {
  const issueBodies: Array<Record<string, unknown>> = [];
  vi.stubGlobal("fetch", (input: unknown, init?: RequestInit) => {
    if (String(input) === REAUTH_PATH) {
      issueBodies.push(JSON.parse(String(init?.body)) as Record<string, unknown>);
      return Promise.resolve(jsonResponse(200, { ticket: "a".repeat(64) }));
    }
    return fetchMock(input, init);
  });
  return issueBodies;
}

beforeEach(() => {
  stubReauthTransport(fetchMock);
  sessionStore.getState().setEstablished("usr-1", "admin");
  fetchMock.mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
});

afterEach(() => {
  vi.unstubAllGlobals();
  sessionStore.setState({ uid: "", name: "" });
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
});

describe("GET /api/v1/account/totp/status", () => {
  it("GETs the status route and decodes the active projection", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, { active: false }));
    const res = await totpStatus();
    expect(lastCall().url).toBe(TOTP_STATUS_PATH);
    expect(lastCall().init.method).toBe("GET");
    expect(res).toEqual({ active: false });
  });
});

describe("POST /api/v1/account/totp/setup", () => {
  it("is NOT reauth-gated: no ticket header, no issue-leg call", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { secret: "SECRETBASE32", otpauthUri: "otpauth://totp/Naslo:admin" }),
    );
    const setup = await totpSetup();
    expect(lastCall().url).toBe(TOTP_SETUP_PATH);
    expect(lastCall().init.method).toBe("POST");
    expect(headersOf(lastCall().init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(headersOf(lastCall().init)[REAUTH_HEADER]).toBeUndefined();
    // Exactly one wire call: setup itself, no reauth issue leg.
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(setup).toEqual({ secret: "SECRETBASE32", otpauthUri: "otpauth://totp/Naslo:admin" });
  });
});

describe("POST /api/v1/account/totp/enable", () => {
  it("binds the reauth ticket: operation word, self target, empty intent", async () => {
    const issueBodies = recordIssueLegs();
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { enabled: true, credentialEpoch: 4 }),
    );
    const res = await totpEnable("123456");
    expect(issueBodies[0]).toEqual({
      operation: TOTP_ENABLE_REAUTH_OPERATION,
      target: "usr-1",
      intent: {},
      password: "reauth-password",
    });
    expect(lastCall().url).toBe(TOTP_ENABLE_PATH);
    expect(lastCall().init.method).toBe("POST");
    expect(headersOf(lastCall().init)[REAUTH_HEADER]).toBe("a".repeat(64));
    expect(JSON.parse(String(lastCall().init.body))).toEqual({ code: "123456" });
    expect(res).toEqual({ enabled: true, credentialEpoch: 4 });
  });

  it("passes the wrong-code 401 through verbatim without retrying", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(401, {
        error: { code: "UNAUTHORIZED", message: "totp: code is not valid" },
      }),
    );
    const err = await totpEnable("000000").catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).status).toBe(401);
    expect((err as ApiError).code).toBe("UNAUTHORIZED");
    expect((err as ApiError).message).toBe("totp: code is not valid");
    expect(fetchMock).toHaveBeenCalledTimes(1); // no blind retry
  });

  it("wrong-code 401 on the mutation leg does NOT raise the global 401 event (naslo-kskf, NX-0455)", async () => {
    // The 6-digit code is a per-request credential fact, not session
    // death: the security panel renders it in place; the shell stays up.
    const events: number[] = [];
    const off = on401((status) => events.push(status));
    recordIssueLegs();
    fetchMock.mockResolvedValueOnce(
      jsonResponse(401, {
        error: { code: "UNAUTHORIZED", message: "totp: code is not valid" },
      }),
    );
    await totpEnable("000000").catch(() => undefined);
    expect(events).toEqual([]);
    off();
  });
});

describe("POST /api/v1/account/totp/disable", () => {
  it("binds the disable operation word and carries the code verbatim", async () => {
    const issueBodies = recordIssueLegs();
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { enabled: false, credentialEpoch: 5 }),
    );
    const res = await totpDisable("654321");
    expect(issueBodies[0]).toEqual({
      operation: TOTP_DISABLE_REAUTH_OPERATION,
      target: "usr-1",
      intent: {},
      password: "reauth-password",
    });
    expect(lastCall().url).toBe(TOTP_DISABLE_PATH);
    expect(headersOf(lastCall().init)[REAUTH_HEADER]).toBe("a".repeat(64));
    expect(JSON.parse(String(lastCall().init.body))).toEqual({ code: "654321" });
    expect(res.enabled).toBe(false);
  });
});
