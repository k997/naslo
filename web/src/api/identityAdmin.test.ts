/*
 * Identity-admin wire-pin tests (naslo-hm4.6). Every assertion pins ONE
 * wire fact against the Go source of truth (internal/api/
 * identity_admin.go):
 *
 *  - users list leg: GET /api/v1/identity/accounts (+ ?includeApp=true only
 *    when the advanced view is requested — absent stays absent);
 *    UserAccountView decodes field-for-field (role is omitempty — absent
 *    stays absent);
 *  - create leg: POST /api/v1/identity/accounts with {name} (+ a role only
 *    when the operator chose one — omitted stays omitted);
 *  - role/state legs: POST with the exact one-field bodies, 204 →
 *    undefined;
 *  - credential leg: POST {password}, the answer decodes
 *    {uid, credentialEpoch, established};
 *  - group legs: list/create/members add (POST {uid}) and remove
 *    (DELETE), 204 → undefined;
 *  - typed refusals ride the standard envelope: ALREADY_EXISTS (409),
 *    NOT_FOUND (404), SCHEMA_INVALID (422) surface as ApiError verbatim;
 *  - transport facts (CSRF header on every unsafe call) asserted once per
 *    leg to prove these calls go through the single boundary.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  IDENTITY_GROUPS_PATH,
  IDENTITY_GROUP_MEMBER_PATH,
  IDENTITY_GROUP_MEMBERS_PATH,
  IDENTITY_ACCOUNT_CREDENTIAL_PATH,
  IDENTITY_ACCOUNT_DELETION_PATH,
  IDENTITY_ACCOUNT_INVALIDATION_PATH,
  IDENTITY_ACCOUNT_ROLE_PATH,
  IDENTITY_ACCOUNT_STATE_PATH,
  IDENTITY_ACCOUNT_SMB_CREDENTIAL_PATH,
  IDENTITY_ACCOUNT_SMB_WITHDRAWAL_PATH,
  IDENTITY_ACCOUNTS_PATH,
  IDENTITY_LOGIN_LIMIT_CLEAR_PATH,
  addGroupMember,
  clearLoginLimit,
  createGroup,
  createAccount,
  deleteUser,
  establishUserCredential,
  getUserDeletionHoldings,
  invalidateUserIdentity,
  listGroupMembers,
  listGroups,
  listAccounts,
  removeGroupMember,
  setUserRole,
  setUserState,
  supplySMBCredential,
  withdrawSMBCredential,
} from "./identityAdmin.ts";
import { ApiError, CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "./client.ts";
import { REAUTH_HEADER, REAUTH_PATH } from "./reauth.ts";
import { stubReauthTransport } from "./reauthTestSupport.ts";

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

beforeEach(() => {
	stubReauthTransport(fetchMock);
  fetchMock.mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=test-csrf-token`;
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
});

describe("users list leg", () => {
  it("GETs the users path without includeApp by default", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, { accounts: [] }));
    await listAccounts();
    const { url, init } = lastCall();
    expect(url).toBe(IDENTITY_ACCOUNTS_PATH);
    expect(init.method).toBe("GET");
  });

  it("carries ?includeApp=true only for the advanced view", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, { accounts: [] }));
    await listAccounts({ includeApp: true });
    expect(lastCall().url).toBe(`${IDENTITY_ACCOUNTS_PATH}?includeApp=true`);
  });

  it("decodes rows field-for-field; role absent stays absent", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        accounts: [
          {
            uid: "usr-1",
            source: "LOCAL",
            type: "USER",
            name: "alice",
            state: "ACTIVE",
            role: "ADMIN",
            createdAt: "2026-10-07T00:00:00.000000000Z",
            credentialEstablished: true,
          },
          {
            uid: "usr-2",
            source: "LINUX_LOCAL",
            type: "USER",
            name: "bob",
            state: "ACTIVE",
            createdAt: "2026-10-07T00:00:00.000000000Z",
            credentialEstablished: false,
          },
        ],
      }),
    );
    const { accounts } = await listAccounts();
    expect(accounts).toHaveLength(2);
    expect(accounts[0]!.role).toBe("ADMIN");
    expect(accounts[0]!.credentialEstablished).toBe(true);
    expect("role" in accounts[1]!).toBe(false);
    expect(accounts[1]!.source).toBe("LINUX_LOCAL");
    expect(accounts[1]!.credentialEstablished).toBe(false);
  });
});

describe("create leg", () => {
  it("POSTs an explicit account type with the CSRF header", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        uid: "usr-x",
        source: "LOCAL",
        type: "USER",
        name: "alice",
        state: "ACTIVE",
        createdAt: "2026-10-07T00:00:00.000000000Z",
      }),
    );
    const created = await createAccount({ type: "USER", name: "alice" });
    const { url, init } = lastCall();
    expect(url).toBe(IDENTITY_ACCOUNTS_PATH);
    expect(init.method).toBe("POST");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("test-csrf-token");
    expect(JSON.parse(String(init.body))).toEqual({ type: "USER", name: "alice" });
    expect(created.source).toBe("LOCAL");
    expect(created.uid).toBe("usr-x");
  });

  it("carries the role only when chosen", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        uid: "usr-x", source: "LOCAL", type: "USER", name: "bob",
        state: "ACTIVE", createdAt: "2026-10-07T00:00:00.000000000Z",
      }),
    );
    await createAccount({ type: "USER", name: "bob", role: "ADMIN" });
    expect(JSON.parse(String(lastCall().init.body))).toEqual({ type: "USER", name: "bob", role: "ADMIN" });
  });

  it("surfaces ALREADY_EXISTS verbatim", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(409, { error: { code: "ALREADY_EXISTS", message: "principal alice already exists" } }),
    );
    await expect(createAccount({ type: "USER", name: "alice" })).rejects.toMatchObject({
      code: "ALREADY_EXISTS",
      status: 409,
    });
  });
});

describe("role and state legs", () => {
  it("POSTs the role body to the uid route; 204 resolves undefined", async () => {
    fetchMock.mockResolvedValueOnce(new Response(null, { status: 204 }));
    await expect(setUserRole("usr-9", "ADMIN")).resolves.toBeUndefined();
    const { url, init } = lastCall();
    expect(url).toBe(IDENTITY_ACCOUNT_ROLE_PATH.replace("{uid}", "usr-9"));
    expect(init.method).toBe("POST");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("test-csrf-token");
    expect(JSON.parse(String(init.body))).toEqual({ role: "ADMIN" });
  });

  it("POSTs the state body; only ACTIVE/DISABLED cross the wire", async () => {
    fetchMock.mockResolvedValueOnce(new Response(null, { status: 204 }));
    await expect(setUserState("usr-9", "DISABLED")).resolves.toBeUndefined();
    const { url, init } = lastCall();
    expect(url).toBe(IDENTITY_ACCOUNT_STATE_PATH.replace("{uid}", "usr-9"));
    expect(JSON.parse(String(init.body))).toEqual({ state: "DISABLED" });
  });

  it("preserves the PROTOCOL three-stage state receipt instead of assuming 204", async () => {
    const effect = {
      state: "DISABLED", generation: 4, outcome: "UNCERTAIN", supplyOutcome: "SUCCEEDED",
      configurationOutcome: "SUCCEEDED", connectionOutcome: "UNCERTAIN", completed: ["smb-configuration"],
    };
    fetchMock.mockResolvedValueOnce(jsonResponse(200, effect));
    await expect(setUserState("pro-9", "DISABLED")).resolves.toEqual(effect);
    const { url, init } = lastCall();
    expect(url).toBe(IDENTITY_ACCOUNT_STATE_PATH.replace("{uid}", "pro-9"));
    expect(JSON.parse(String(init.body))).toEqual({ state: "DISABLED" });
  });
});

describe("SMB account effects", () => {
  const effect = {
    state: "DISABLED", generation: 8, outcome: "UNCERTAIN", supplyOutcome: "SUCCEEDED",
    configurationOutcome: "SUCCEEDED", connectionOutcome: "UNCERTAIN", completed: ["smb-passdb-state"],
  };

  it("returns the staged effect for explicit SMB supply", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, effect));
    await expect(supplySMBCredential("pro-2", "secret-from-admin")).resolves.toEqual(effect);
    const { url, init } = lastCall();
    expect(url).toBe(IDENTITY_ACCOUNT_SMB_CREDENTIAL_PATH.replace("{uid}", "pro-2"));
    expect(JSON.parse(String(init.body))).toEqual({ password: "secret-from-admin" });
  });

  it("returns the staged effect for SMB withdrawal", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, effect));
    await expect(withdrawSMBCredential("pro-2")).resolves.toEqual(effect);
    const { url, init } = lastCall();
    expect(url).toBe(IDENTITY_ACCOUNT_SMB_WITHDRAWAL_PATH.replace("{uid}", "pro-2"));
    expect(init.method).toBe("POST");
  });
});

describe("credential leg", () => {
  it("POSTs {password} and decodes the establishment answer", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { uid: "usr-9", credentialEpoch: 1, established: true }),
    );
    const answer = await establishUserCredential("usr-9", "a-long-password");
    const { url, init } = lastCall();
    expect(url).toBe(IDENTITY_ACCOUNT_CREDENTIAL_PATH.replace("{uid}", "usr-9"));
    expect(init.method).toBe("POST");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("test-csrf-token");
    expect(JSON.parse(String(init.body))).toEqual({ password: "a-long-password" });
    expect(answer).toEqual({ uid: "usr-9", credentialEpoch: 1, established: true });
  });

  it("surfaces the domain password-policy refusal verbatim", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(422, { error: { code: "SCHEMA_INVALID", message: "auth: password must contain at least 12 characters" } }),
    );
    await expect(establishUserCredential("usr-9", "short")).rejects.toMatchObject({
      code: "SCHEMA_INVALID",
      status: 422,
    });
  });
});

describe("group legs", () => {
  it("lists groups", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        groups: [{ uid: "grp-1", name: "media", state: "ACTIVE", createdAt: "2026-10-07T00:00:00.000000000Z" }],
      }),
    );
    const { groups } = await listGroups();
    expect(lastCall().url).toBe(IDENTITY_GROUPS_PATH);
    expect(groups[0]!.name).toBe("media");
  });

  it("creates a group with the CSRF header", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { uid: "grp-1", name: "media", state: "ACTIVE", createdAt: "2026-10-07T00:00:00.000000000Z" }),
    );
    const g = await createGroup("media");
    const { init } = lastCall();
    expect(init.method).toBe("POST");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("test-csrf-token");
    expect(JSON.parse(String(init.body))).toEqual({ name: "media" });
    expect(g.uid).toBe("grp-1");
  });

  it("adds and lists members", async () => {
    fetchMock.mockResolvedValueOnce(new Response(null, { status: 204 }));
    await expect(addGroupMember("grp-1", "usr-1")).resolves.toBeUndefined();
    const add = lastCall();
    expect(add.url).toBe(IDENTITY_GROUP_MEMBERS_PATH.replace("{uid}", "grp-1"));
    expect(add.init.method).toBe("POST");
    expect(JSON.parse(String(add.init.body))).toEqual({ uid: "usr-1" });

    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { members: [{ uid: "usr-1", name: "alice", state: "ACTIVE" }] }),
    );
    const { members } = await listGroupMembers("grp-1");
    expect(members[0]).toEqual({ uid: "usr-1", name: "alice", state: "ACTIVE" });
  });

  it("removes a member via the memberUid route; NOT_FOUND surfaces verbatim", async () => {
    fetchMock.mockResolvedValueOnce(new Response(null, { status: 204 }));
    await expect(removeGroupMember("grp-1", "usr-1")).resolves.toBeUndefined();
    const { url, init } = lastCall();
    expect(url).toBe(IDENTITY_GROUP_MEMBER_PATH.replace("{uid}", "grp-1").replace("{memberUid}", "usr-1"));
    expect(init.method).toBe("DELETE");

    fetchMock.mockResolvedValueOnce(
      jsonResponse(404, { error: { code: "NOT_FOUND", message: "principal usr-x is not a member of group grp-1" } }),
    );
    await expect(removeGroupMember("grp-1", "usr-x")).rejects.toMatchObject({
      code: "NOT_FOUND",
      status: 404,
    });
  });
});

describe("envelope conformance", () => {
  it("rejects non-2xx with ApiError carrying the server code", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(403, { error: { code: "PERMISSION_DENIED", message: "identity: user management requires the admin role" } }),
    );
    const err = await listAccounts().catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).status).toBe(403);
  });
});


describe("deletion face (naslo-zgx.1)", () => {
  it("pre-check GETs the holdings path and decodes verbatim", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        uid: "usr-1",
        blockers: [
          "upload_quota_accounts.principal: quota ledger account (capacity 1024, used 0) still attributes to this principal",
        ],
        requiresResolution: true,
        lifecycle: {
          activeNasloSessions: 2,
          principalDisableRequired: true,
          smbWithdrawalRequired: true,
          smbSupplied: true,
          smbGateState: "ESTABLISHED",
          connectionTerminationScope: "SHARE",
          otherClientTreesMayBeDisconnected: true,
          unixIdentityBindingRetained: true,
          hostUnixAccountDeleted: false,
          filesDeleted: false,
        },
      }),
    );
    const h = await getUserDeletionHoldings("usr-1");
    const { url, init } = lastCall();
    expect(url).toBe("/api/v1/identity/accounts/usr-1/deletion");
    expect(IDENTITY_ACCOUNT_DELETION_PATH).toBe("/api/v1/identity/accounts/{uid}/deletion");
    expect(init.method).toBe("GET");
    expect(h.uid).toBe("usr-1");
    expect(h.blockers).toHaveLength(1);
    expect(h.blockers[0]).toContain("upload_quota_accounts.principal");
    expect(h.requiresResolution).toBe(true);
    expect(h.lifecycle).toEqual({
      activeNasloSessions: 2,
      principalDisableRequired: true,
      smbWithdrawalRequired: true,
      smbSupplied: true,
      smbGateState: "ESTABLISHED",
      connectionTerminationScope: "SHARE",
      otherClientTreesMayBeDisconnected: true,
      unixIdentityBindingRetained: true,
      hostUnixAccountDeleted: false,
      filesDeleted: false,
    });
  });

  it("bare delete POSTs an empty body and resolves undefined on 204", async () => {
    fetchMock.mockResolvedValueOnce(new Response(null, { status: 204 }));
    await deleteUser("usr-1");
    const { url, init } = lastCall();
    expect(url).toBe("/api/v1/identity/accounts/usr-1/deletion");
    expect(init.method).toBe("POST");
    expect(init.body).toBe("{}");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("test-csrf-token");
  });

  it("TRANSFER carries mode and targetUid; RETAIN/CONFIRM carry mode only", async () => {
    fetchMock.mockResolvedValue(new Response(null, { status: 204 }));
    await deleteUser("usr-1", { mode: "TRANSFER", targetUid: "usr-2" });
    expect(lastCall().init.body).toBe(JSON.stringify({ mode: "TRANSFER", targetUid: "usr-2" }));
    await deleteUser("usr-1", { mode: "RETAIN" });
    expect(lastCall().init.body).toBe(JSON.stringify({ mode: "RETAIN" }));
    await deleteUser("usr-1", { mode: "CONFIRM" });
    expect(lastCall().init.body).toBe(JSON.stringify({ mode: "CONFIRM" }));
  });

  it("surfaces the 409 blocker-list refusal verbatim", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(409, {
        error: {
          code: "DEPENDENCY_BLOCKED",
          message: "principal usr-1 still owns 2 data holding(s); a deletion resolution is required",
          details: { uid: "usr-1", blockers: "upload_sessions.principal: …; file_trash_items.principal: …" },
        },
      }),
    );
    await expect(deleteUser("usr-1", { mode: "CONFIRM" })).rejects.toMatchObject({
      code: "DEPENDENCY_BLOCKED",
      status: 409,
    });
  });

  it("invalidation POSTs the invalidation path and decodes the TOMBSTONED principal", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        uid: "usr-9",
        source: "LINUX_LOCAL",
        type: "USER",
        name: "bob",
        state: "TOMBSTONED",
        createdAt: "2026-10-07T00:00:00.000000000Z",
      }),
    );
    const p = await invalidateUserIdentity("usr-9");
    const { url, init } = lastCall();
    expect(url).toBe("/api/v1/identity/accounts/usr-9/invalidation");
    expect(IDENTITY_ACCOUNT_INVALIDATION_PATH).toBe("/api/v1/identity/accounts/{uid}/invalidation");
    expect(init.method).toBe("POST");
    expect(init.body).toBeUndefined();
    expect(p.state).toBe("TOMBSTONED");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("test-csrf-token");
  });

  it("surfaces the host-present 428 refusal verbatim", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(428, {
        error: {
          code: "PRECONDITION_REQUIRED",
          message: 'host account "bob" is still present in the fresh observation',
        },
      }),
    );
    await expect(invalidateUserIdentity("usr-9")).rejects.toMatchObject({
      code: "PRECONDITION_REQUIRED",
      status: 428,
    });
  });
});

describe("login limit clear leg (naslo-6l3zh)", () => {
  /** A fetch impl that records every call (the shared stubbed transport
   * swallows the ticket issuance without recording — this block pins the
   * operation word on the issue leg too, so it re-stubs fetch with the
   * recording mock and routes the issue leg itself). */
  function route(status: number, body: unknown): void {
    vi.stubGlobal("fetch", fetchMock);
    fetchMock.mockImplementation(async (input: unknown) => {
      if (String(input) === REAUTH_PATH) return jsonResponse(200, { ticket: "a".repeat(64) });
      return jsonResponse(status, body);
    });
  }

  it("POSTs the clear path with the CSRF header and the step-up ticket, decoding {cleared}", async () => {
    route(200, { cleared: 3 });
    await expect(clearLoginLimit()).resolves.toEqual({ cleared: 3 });
    // The step-up ticket is minted under the frozen operation word and
    // target — a vocabulary drift server-side would strand the entry.
    const issue = fetchMock.mock.calls.find((c) => String(c[0]) === REAUTH_PATH);
    expect(issue).toBeDefined();
    expect(JSON.parse(String((issue![1] as RequestInit)?.body))).toEqual({
      operation: "identity.login_limit.clear",
      target: "login-limiter",
      intent: {},
      password: "reauth-password",
    });
    // The route literal is the Go source of truth (identity_admin.go
    // Handler); the final leg carries the ticket in the X-Naslo-Reauth
    // header slot (identity is a Core plane route, same as every other
    // verb in this client).
    expect(IDENTITY_LOGIN_LIMIT_CLEAR_PATH).toBe("/api/v1/identity/login-limit/clear");
    const { url, init } = lastCall();
    expect(url).toBe(IDENTITY_LOGIN_LIMIT_CLEAR_PATH);
    expect(init.method).toBe("POST");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("test-csrf-token");
    expect(headersOf(init)[REAUTH_HEADER]).toBe("a".repeat(64));
    expect(init.body).toBeUndefined();
  });

  it("surfaces PERMISSION_DENIED verbatim", async () => {
    route(403, { error: { code: "PERMISSION_DENIED", message: "identity: admin only" } });
    await expect(clearLoginLimit()).rejects.toMatchObject({ code: "PERMISSION_DENIED", status: 403 });
  });
});
