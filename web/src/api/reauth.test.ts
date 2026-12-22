import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { requestSensitive, REAUTH_HEADER, REAUTH_PATH } from "./reauth.ts";
import { CSRF_COOKIE_NAME, on401 } from "./client.ts";
import { promptDialog, promptDialogWithAlternative } from "../ui/prompt.ts";

vi.mock("../ui/prompt.ts", () => ({
  promptDialog: vi.fn(),
  promptDialogWithAlternative: vi.fn(),
}));

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();
const credentialsDescriptor = Object.getOwnPropertyDescriptor(navigator, "credentials");

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function calls(): Array<{ url: string; init: RequestInit }> {
  return fetchMock.mock.calls.map(([url, init]) => ({
    url: String(url),
    init: init as RequestInit,
  }));
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  vi.mocked(promptDialog).mockReset();
  vi.mocked(promptDialogWithAlternative).mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-reauth-test`;
});

afterEach(() => {
  vi.unstubAllGlobals();
  if (credentialsDescriptor === undefined) Reflect.deleteProperty(navigator, "credentials");
  else Object.defineProperty(navigator, "credentials", credentialsDescriptor);
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
});

describe("sensitive request reauthentication", () => {
  it("binds the password issue request to the mutation intent and sends its ticket once", async () => {
    vi.mocked(promptDialogWithAlternative).mockResolvedValue({ kind: "submit", value: "secret-password" });
    fetchMock
      .mockResolvedValueOnce(jsonResponse(200, { ticket: "a".repeat(64) }))
      .mockResolvedValueOnce(new Response(null, { status: 204 }));
    const intent = { role: "ADMIN" };

    await requestSensitive("/api/v1/identity/accounts/usr-1/role", {
      method: "POST",
      jsonBody: intent,
    }, "identity.account.role", "usr-1", intent);

    const recorded = calls();
    expect(recorded).toHaveLength(2);
    expect(recorded[0]?.url).toBe(REAUTH_PATH);
    expect(JSON.parse(String(recorded[0]?.init.body))).toEqual({
      operation: "identity.account.role",
      target: "usr-1",
      intent,
      password: "secret-password",
    });
    expect(recorded[1]?.url).toBe("/api/v1/identity/accounts/usr-1/role");
    expect((recorded[1]?.init.headers as Record<string, string>)[REAUTH_HEADER]).toBe("a".repeat(64));
  });

  it("final-leg 401 (consumed/expired ticket, wrong TOTP code) does NOT raise the global 401 event (naslo-kskf, NX-0455)", async () => {
    // reauth.go answers 401 for a ticket the ledger no longer honors
    // while the session itself may still be alive (and totp.go answers a
    // wrong-code 401 on the same leg): a per-request refusal rendered in
    // place, never a shell teardown.
    const events: number[] = [];
    const off = on401((status) => events.push(status));
    vi.mocked(promptDialogWithAlternative).mockResolvedValue({ kind: "submit", value: "secret-password" });
    fetchMock
      .mockResolvedValueOnce(jsonResponse(200, { ticket: "e".repeat(64) }))
      .mockResolvedValueOnce(jsonResponse(401, {
        error: { code: "UNAUTHORIZED", message: "auth: invalid or expired reauth authorization" },
      }));

    const err = await requestSensitive("/api/v1/account/totp/enable", {
      method: "POST",
      jsonBody: { code: "000000" },
    }, "account.totp.enable", "usr-1", {}).catch((e: unknown) => e);
    expect((err as Error).message).toBe("auth: invalid or expired reauth authorization");
    expect(events).toEqual([]);
    off();
  });

  it("uses a separate management passkey challenge and preserves the required TOTP step", async () => {
    vi.mocked(promptDialogWithAlternative).mockResolvedValue({ kind: "alternative" });
    vi.mocked(promptDialog).mockResolvedValue("654321");
    class FakePublicKeyCredential {
      readonly id = "credential-id";
      readonly rawId = new Uint8Array([1, 2]).buffer;
      readonly type = "public-key";
      readonly response = {
        authenticatorData: new Uint8Array([3]).buffer,
        clientDataJSON: new Uint8Array([4]).buffer,
        signature: new Uint8Array([5]).buffer,
        userHandle: null,
      };
      getClientExtensionResults(): Record<string, never> { return {}; }
    }
    vi.stubGlobal("PublicKeyCredential", FakePublicKeyCredential);
    Object.defineProperty(navigator, "credentials", {
      configurable: true,
      value: { get: vi.fn().mockResolvedValue(new FakePublicKeyCredential()) },
    });

    fetchMock
      .mockResolvedValueOnce(jsonResponse(200, {
        attemptId: "b".repeat(64),
        options: { publicKey: { challenge: "Y2hhbGxlbmdl" } },
      }))
      // naslo-omjb: the machine-readable branch contract is the stable
      // details.reason word; the message is prose, tampered here to prove
      // the TOTP step no longer depends on matching it verbatim.
      .mockResolvedValueOnce(jsonResponse(401, {
        error: {
          code: "UNAUTHORIZED",
          message: "reauth: authenticator code expected",
          details: { reason: "second_factor_required" },
        },
      }))
      .mockResolvedValueOnce(jsonResponse(200, { ticket: "c".repeat(64) }))
      .mockResolvedValueOnce(new Response(null, { status: 204 }));

    await requestSensitive("/api/v1/sharing/instances/inst-1/authorization", {
      method: "POST",
      jsonBody: { scopes: ["SharedUsers"] },
    }, "principal.create", "inst-1", { scopes: ["SharedUsers"] });

    const recorded = calls();
    expect(recorded.map(({ url }) => url)).toEqual([
      `${REAUTH_PATH}/passkey/options`,
      `${REAUTH_PATH}/passkey/verify`,
      `${REAUTH_PATH}/passkey/verify`,
      "/api/v1/sharing/instances/inst-1/authorization",
    ]);
    expect(JSON.parse(String(recorded[0]?.init.body))).toEqual({
      operation: "principal.create",
      target: "inst-1",
      intent: { scopes: ["SharedUsers"] },
    });
    const firstVerify = JSON.parse(String(recorded[1]?.init.body)) as Record<string, unknown>;
    const secondVerify = JSON.parse(String(recorded[2]?.init.body)) as Record<string, unknown>;
    expect(firstVerify["attemptId"]).toBe("b".repeat(64));
    expect(firstVerify["credential"]).toEqual(secondVerify["credential"]);
    expect(firstVerify["totp"]).toBeUndefined();
    expect(secondVerify["totp"]).toBe("654321");
    expect((recorded[3]?.init.headers as Record<string, string>)[REAUTH_HEADER]).toBe("c".repeat(64));
  });

  it("steps up to TOTP on the password issue path when the 401 carries the legacy message-only shape (compat fallback, naslo-omjb)", async () => {
    vi.mocked(promptDialogWithAlternative).mockResolvedValue({ kind: "submit", value: "secret-password" });
    vi.mocked(promptDialog).mockResolvedValue("654321");
    fetchMock
      // Pre-details wire shape: no details, the fixed verbatim message.
      .mockResolvedValueOnce(jsonResponse(401, {
        error: { code: "UNAUTHORIZED", message: "reauth: second factor required" },
      }))
      .mockResolvedValueOnce(jsonResponse(200, { ticket: "d".repeat(64) }))
      .mockResolvedValueOnce(new Response(null, { status: 204 }));

    await requestSensitive("/api/v1/identity/accounts/usr-1/role", {
      method: "POST",
      jsonBody: { role: "ADMIN" },
    }, "identity.account.role", "usr-1", { role: "ADMIN" });

    const recorded = calls();
    expect(recorded.map(({ url }) => url)).toEqual([
      REAUTH_PATH,
      REAUTH_PATH,
      "/api/v1/identity/accounts/usr-1/role",
    ]);
    expect((JSON.parse(String(recorded[0]?.init.body)) as Record<string, unknown>)["totp"]).toBeUndefined();
    expect(JSON.parse(String(recorded[1]?.init.body))).toHaveProperty("totp", "654321");
    expect((recorded[2]?.init.headers as Record<string, string>)[REAUTH_HEADER]).toBe("d".repeat(64));
  });
});
