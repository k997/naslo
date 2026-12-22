/*
 * Passkey wire-pin tests (naslo-bnw) — every assertion pins ONE wire fact
 * against the Go source of truth (internal/api/passkey.go):
 *
 *  - options legs (login + setup): POST the pinned paths, answer decoded
 *    verbatim (the {"publicKey":{...}} library wire shape is the server's
 *    to own — the client never reshapes it);
 *  - verify leg: POST /api/v1/login/passkey/verify with the browser
 *    credential JSON in the "credential" sub-object VERBATIM; the 401 is
 *    a credential refusal surfaced as ApiError (skip401Event means no
 *    session-teardown event — asserted via the on401 hook staying
 *    silent); success answers {uid,name,sessionExpiresAt};
 *  - management legs: setup/enable/remove/list on the pinned paths, the
 *    enable envelope {label, credential}, remove {id};
 *  - base64url bridging: round-trip, padding tolerance, and the options
 *    decoder turning ONLY the spec's BufferSource members into bytes
 *    (challenge, user.id, descriptor lists) while unknown members pass
 *    through untouched.
 *
 * Transport facts (CSRF echo, Content-Type) are client.ts's contract and
 * asserted once per leg to prove these calls go through the single
 * boundary.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  base64UrlToBytes,
  bytesToBase64Url,
  decodePublicKeyOptions,
  PASSKEY_ENABLE_PATH,
  PASSKEY_LIST_PATH,
  PASSKEY_LOGIN_OPTIONS_PATH,
  PASSKEY_LOGIN_VERIFY_PATH,
  PASSKEY_REMOVE_PATH,
  PASSKEY_SETUP_PATH,
  passkeyEnable,
  passkeyList,
  passkeyLoginOptions,
  passkeyLoginVerify,
  passkeyRemove,
  passkeySetup,
  serializeAssertionCredential,
  serializeCreationCredential,
} from "./passkey.ts";
import { ApiError, CSRF_COOKIE_NAME, CSRF_HEADER_NAME, on401, isApiError } from "./client.ts";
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

describe("base64url bridging (pure helpers)", () => {
  it("round-trips bytes through unpadded base64url", () => {
    const bytes = new Uint8Array([0, 1, 2, 250, 251, 252, 253, 254, 255]);
    const encoded = bytesToBase64Url(bytes);
    expect(encoded).not.toMatch(/[+/=]/);
    expect([...base64UrlToBytes(encoded)]).toEqual([...bytes]);
  });

  it("decodes padded base64url too (foreign tooling tolerance)", () => {
    // "aGk=" is "hi" in standard base64 — same bytes in base64url.
    expect([...base64UrlToBytes("aGk=")]).toEqual([104, 105]);
    expect([...base64UrlToBytes("aGk")]).toEqual([104, 105]);
  });

  it("decodes ONLY the spec's BufferSource members in options, verbatim elsewhere", () => {
    const options = {
      publicKey: {
        challenge: "Y2hhbGxlbmdl",
        rp: { id: "naslo.test" },
        user: { id: "dXNyLTE", name: "admin" },
        allowCredentials: [{ type: "public-key", id: "Y3JlZA" }],
        excludeCredentials: [{ type: "public-key", id: "ZXhjbA" }],
        timeout: 60000,
        attestation: "none",
      },
    };
    const decoded = decodePublicKeyOptions(options.publicKey) as unknown as Record<string, unknown>;
    const pk = decoded as {
      challenge: Uint8Array;
      user: { id: Uint8Array; name: string };
      allowCredentials: Array<{ id: Uint8Array }>;
      excludeCredentials: Array<{ id: Uint8Array }>;
      rp: { id: string };
      timeout: number;
    };
    expect(pk.challenge).toBeInstanceOf(Uint8Array);
    expect([...pk.challenge]).toEqual([...base64UrlToBytes("Y2hhbGxlbmdl")]);
    expect([...pk.user.id]).toEqual([...base64UrlToBytes("dXNyLTE")]);
    expect(pk.user.name).toBe("admin");
    const allowed = pk.allowCredentials[0];
    const excluded = pk.excludeCredentials[0];
    if (allowed === undefined || excluded === undefined) {
      throw new Error("descriptor lists lost their entries during decode");
    }
    expect([...allowed.id]).toEqual([...base64UrlToBytes("Y3JlZA")]);
    expect([...excluded.id]).toEqual([...base64UrlToBytes("ZXhjbA")]);
    // Untouched members: server-owned options are never reshaped.
    expect(pk.rp.id).toBe("naslo.test");
    expect(pk.timeout).toBe(60000);
    expect((decoded as { attestation: string }).attestation).toBe("none");
  });

  it("serializes an assertion credential with userHandle null carried as null", () => {
    const serialized = serializeAssertionCredential({
      id: "cred-id",
      rawId: new Uint8Array([104, 105]).buffer,
      type: "public-key",
      response: {
        authenticatorData: new Uint8Array([1, 2]).buffer,
        clientDataJSON: new Uint8Array([3, 4]).buffer,
        signature: new Uint8Array([5, 6]).buffer,
        userHandle: null,
      },
      getClientExtensionResults: () => ({}),
    } as unknown as PublicKeyCredential);
    expect(serialized["type"]).toBe("public-key");
    const response = serialized["response"] as Record<string, unknown>;
    expect(response["authenticatorData"]).toBe("AQI");
    expect(response["clientDataJSON"]).toBe("AwQ");
    expect(response["signature"]).toBe("BQY");
    expect(response["userHandle"]).toBeNull();
  });

  it("serializes a creation credential with getter-based optional members", () => {
    const serialized = serializeCreationCredential({
      id: "cred-id",
      rawId: new Uint8Array([104, 105]).buffer,
      type: "public-key",
      response: {
        clientDataJSON: new Uint8Array([3, 4]).buffer,
        attestationObject: new Uint8Array([7, 8]).buffer,
        getTransports: () => ["internal"],
        getPublicKey: () => new Uint8Array([9]).buffer,
        getPublicKeyAlgorithm: () => -7,
        getAuthenticatorData: () => new Uint8Array([10]).buffer,
      },
      getClientExtensionResults: () => ({}),
    } as unknown as PublicKeyCredential);
    const response = serialized["response"] as Record<string, unknown>;
    expect(response["attestationObject"]).toBe("Bwg");
    expect(response["transports"]).toEqual(["internal"]);
    expect(response["publicKey"]).toBe("CQ");
    expect(response["publicKeyAlgorithm"]).toBe(-7);
    expect(response["authenticatorData"]).toBe("Cg");
  });
});

describe("passkey wire legs (pinned against internal/api/passkey.go)", () => {
  it("login options: POST the pinned path, no credential needed", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { publicKey: { challenge: "abc", userVerification: "required" } }),
    );
    const res = await passkeyLoginOptions();
    const { url, init } = lastCall();
    expect(url).toBe(PASSKEY_LOGIN_OPTIONS_PATH);
    expect(init.method).toBe("POST");
    expect(res.publicKey["challenge"]).toBe("abc");
  });

  it("verify: the credential sub-object rides VERBATIM; success decodes loginResponse", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { uid: "usr-1", name: "admin", sessionExpiresAt: "2026-10-07T21:00:00Z" }),
    );
    const credential = { id: "cred", rawId: "aGk", type: "public-key", response: {} };
    const res = await passkeyLoginVerify({ credential });
    const { url, init } = lastCall();
    expect(url).toBe(PASSKEY_LOGIN_VERIFY_PATH);
    expect(init.method).toBe("POST");
    expect(headersOf(init)["Content-Type"]).toBe("application/json");
    expect(JSON.parse(String(init.body))).toEqual({ credential });
    expect(res.uid).toBe("usr-1");
  });

  it("verify 401: the credential-refusal envelope surfaces as ApiError, no 401 event", async () => {
    let eventFired = false;
    const unsubscribe = on401(() => {
      eventFired = true;
    });
    fetchMock.mockResolvedValueOnce(
      jsonResponse(401, { error: { code: "UNAUTHORIZED", message: "login: invalid credentials" } }),
    );
    const err = await passkeyLoginVerify({ credential: {} }).then(
      () => null,
      (e: unknown) => e,
    );
    unsubscribe();
    expect(isApiError(err)).toBe(true);
    expect((err as ApiError).code).toBe("UNAUTHORIZED");
    expect((err as ApiError).message).toBe("login: invalid credentials");
    // skip401Event: a login-face refusal is not session death (the router
    // must not tear the page down from the login page itself).
    expect(eventFired).toBe(false);
  });

  it("setup/enable/remove/list ride the pinned management paths and envelopes", async () => {
    // setup/remove are reauth-gated (naslo-zhop): record the issue-leg
    // bodies to pin the operation/target/intent binding, then assert the
    // mutation legs carry the ticket header.
    const issueBodies: Array<Record<string, unknown>> = [];
    vi.stubGlobal("fetch", (input: unknown, init?: RequestInit) => {
      if (String(input) === REAUTH_PATH) {
        issueBodies.push(JSON.parse(String(init?.body)) as Record<string, unknown>);
        return Promise.resolve(jsonResponse(200, { ticket: "a".repeat(64) }));
      }
      return fetchMock(input, init);
    });
    fetchMock.mockResolvedValueOnce(jsonResponse(200, { publicKey: { challenge: "xyz" } }));
    await passkeySetup();
    expect(issueBodies[0]).toEqual({
      operation: "account.passkey.setup",
      target: "usr-1",
      intent: {},
      password: "reauth-password",
    });
    expect(lastCall().url).toBe(PASSKEY_SETUP_PATH);
    expect(lastCall().init.method).toBe("POST");
    expect(headersOf(lastCall().init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(headersOf(lastCall().init)[REAUTH_HEADER]).toBe("a".repeat(64));

    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { enabled: true, credentialId: "c-1", credentialEpoch: 4 }),
    );
    const enabled = await passkeyEnable("my key", { id: "c-1" });
    expect(lastCall().url).toBe(PASSKEY_ENABLE_PATH);
    expect(JSON.parse(String(lastCall().init.body))).toEqual({
      label: "my key",
      credential: { id: "c-1" },
    });
    // enable is NOT reauth-gated (the ceremony claim is the gate): no ticket
    // header rides this leg and no extra issue call happened.
    expect(headersOf(lastCall().init)[REAUTH_HEADER]).toBeUndefined();
    expect(issueBodies).toHaveLength(1);
    expect(enabled.credentialEpoch).toBe(4);

    fetchMock.mockResolvedValueOnce(jsonResponse(200, { removed: true, credentialEpoch: 5 }));
    const removed = await passkeyRemove("c-1");
    expect(issueBodies[1]).toEqual({
      operation: "account.passkey.remove",
      target: "usr-1",
      intent: { id: "c-1" },
      password: "reauth-password",
    });
    expect(lastCall().url).toBe(PASSKEY_REMOVE_PATH);
    expect(JSON.parse(String(lastCall().init.body))).toEqual({ id: "c-1" });
    expect(headersOf(lastCall().init)[REAUTH_HEADER]).toBe("a".repeat(64));
    expect(removed.removed).toBe(true);

    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        passkeys: [
          {
            id: "c-1",
            label: "my key",
            aaguid: "00000000-0000-0000-0000-000000000000",
            transports: ["internal"],
            backupEligible: false,
            backupState: false,
            signCount: 0,
            createdAt: "2026-10-07T09:00:00.000+00:00",
            lastUsedAt: "",
          },
        ],
      }),
    );
    const list = await passkeyList();
    expect(lastCall().url).toBe(PASSKEY_LIST_PATH);
    expect(lastCall().init.method).toBe("GET");
    expect(list.passkeys[0]?.lastUsedAt).toBe("");
  });
});
