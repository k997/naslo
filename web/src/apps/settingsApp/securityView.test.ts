/*
 * Account security view component tests (naslo-k1f1). Assertions bind
 * data-testid only; expected copy comes from the en catalog; wire bodies
 * are asserted VERBATIM. The api clients have their own wire-pin tests
 * (api/totp.test.ts, api/accountPassword.test.ts); this file covers the
 * VIEW and its write loops:
 *
 *   - composition: password / TOTP / passkey sections render, the
 *     sign-in sessions table stays the closing subsection;
 *   - TOTP status drives the stage: inactive → setup; active → disable;
 *   - the confirm-mismatch is the ONLY client-side pre-check: it never
 *     touches the wire;
 *   - password change posts the three-field semantic pair verbatim and
 *     (on success) raises the session-death event (every session dies);
 *   - TOTP confirm/disable ride the reauth ceremony with the pinned
 *     operation words and the session uid as target.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderSecurityView } from "./securityView.ts";
import { sessionStore } from "../../store/session.ts";
import { en } from "../../i18n.ts";
import { CSRF_COOKIE_NAME, on401 } from "../../api/client.ts";

const fetchMock = vi.fn<(input: unknown, init?: RequestInit) => Promise<Response>>();

vi.mock("../../ui/prompt.ts", () => ({
  promptDialog: vi.fn().mockResolvedValue("reauth-password"),
  promptDialogWithAlternative: vi.fn().mockResolvedValue({ kind: "submit", value: "reauth-password" }),
}));

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

type FetchCall = { url: string; init: RequestInit };

function callsTo(path: string): FetchCall[] {
  return fetchMock.mock.calls
    .map((c) => ({ url: String(c[0]), init: (c[1] ?? {}) as RequestInit }))
    .filter((c) => c.url === path);
}

function bodyOf(call: FetchCall): unknown {
  return JSON.parse(String(call.init.body));
}

async function until(cond: () => boolean, what: string): Promise<void> {
  const deadline = Date.now() + 5000;
  for (;;) {
    let ok = false;
    try {
      ok = cond();
    } catch {
      ok = false;
    }
    if (ok) return;
    if (Date.now() > deadline) throw new Error(`timeout waiting for ${what}`);
    await new Promise((r) => setTimeout(r, 5));
  }
}

function setValue(testid: string, value: string): void {
  const input = document.querySelector<HTMLInputElement>(`[data-testid="${testid}"]`);
  if (input === null) throw new Error(`no input ${testid}`);
  input.value = value;
}

function click(testid: string): void {
  const btn = document.querySelector<HTMLButtonElement>(`[data-testid="${testid}"]`);
  if (btn === null) throw new Error(`no button ${testid}`);
  btn.click();
}

function textOf(testid: string): string {
  const node = document.querySelector<HTMLElement>(`[data-testid="${testid}"]`);
  if (node === null) throw new Error(`no node ${testid}`);
  return node.textContent ?? "";
}

beforeEach(() => {
  // Fresh DOM per test: stale views would let querySelector hit a prior
  // test's detached-but-attached nodes (same testids) and read ghosts.
  document.body.replaceChildren();
  // jsdom has no WebAuthn; the view honestly reports "unsupported"
  // without this browser-fact stub. The register ceremony itself needs a
  // real authenticator (covered by the passkey e2e project instead).
  vi.stubGlobal("PublicKeyCredential", class PublicKeyCredential {});
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  sessionStore.getState().reset();
  sessionStore.getState().setEstablished("usr-1", "admin");
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.body.replaceChildren();
  sessionStore.getState().reset();
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
});

/** Mounts the view with the standard status/passkeys/sessions reads
 * answered; individual legs override with mockResolvedValueOnce in test
 * order. */
function mount(): HTMLElement {
  const root = document.createElement("div");
  document.body.append(root);
  renderSecurityView(root);
  return root;
}

function standardReads(opts: { totpActive: boolean } = { totpActive: false }): void {
  fetchMock.mockImplementation((input: unknown) => {
    const url = String(input);
    if (url === "/api/v1/account/totp/status") {
      return Promise.resolve(jsonResponse(200, { active: opts.totpActive }));
    }
    if (url === "/api/v1/account/passkeys") {
      return Promise.resolve(jsonResponse(200, { passkeys: [] }));
    }
    if (url === "/api/v1/account/sessions") {
      return Promise.resolve(jsonResponse(200, { sessions: [] }));
    }
    return Promise.resolve(jsonResponse(404, { error: { code: "NOT_FOUND", message: "unstubbed" } }));
  });
}

describe("security view composition", () => {
  it("renders the three sections plus the sessions table; inactive TOTP offers setup", async () => {
    standardReads();
    mount();
    await until(
      () => document.querySelector('[data-testid="security-totp-setup"]') !== null,
      "inactive TOTP setup button",
    );
    expect(textOf("security-totp-status")).toBe(en["security.totp.status.inactive"]);
    expect(document.querySelector('[data-testid="security-password"]')).not.toBeNull();
    expect(document.querySelector('[data-testid="security-passkeys"]')).not.toBeNull();
    expect(document.querySelector('[data-testid="account-sessions-list"]')).not.toBeNull();
    await until(
      () => document.querySelector('[data-testid="security-passkeys-empty"]') !== null,
      "passkeys empty note",
    );
    expect(textOf("security-passkeys-empty")).toBe(en["security.passkey.empty"]);
  });

  it("an ACTIVE factor swaps the setup stage for the disable stage", async () => {
    standardReads({ totpActive: true });
    mount();
    await until(
      () => document.querySelector('[data-testid="security-totp-disable"]') !== null,
      "active TOTP disable button",
    );
    expect(textOf("security-totp-status")).toBe(en["security.totp.status.active"]);
    expect(textOf("security-totp-disable-hint")).toBe(en["security.totp.disableHint"]);
  });
});

describe("password change loop", () => {
  it("the confirm mismatch never touches the wire", async () => {
    standardReads();
    mount();
    await until(() => document.querySelector('[data-testid="security-password-submit"]') !== null, "form");
    setValue("security-password-current", "current-pw-12345");
    setValue("security-password-new", "a brand new strong pw");
    setValue("security-password-confirm", "different pw entirely");
    click("security-password-submit");
    expect(textOf("security-password-mismatch")).toBe(en["security.password.mismatch"]);
    expect(callsTo("/api/v1/account/password")).toHaveLength(0);
  });

  it("posts {currentPassword,newPassword} verbatim; success raises the session-death event", async () => {
    standardReads();
    mount();
    await until(() => document.querySelector('[data-testid="security-password-submit"]') !== null, "form");
    let deathEvents = 0;
    const off = on401(() => {
      deathEvents += 1;
    });
    setValue("security-password-current", "current-pw-12345");
    setValue("security-password-new", "a brand new strong pw");
    setValue("security-password-confirm", "a brand new strong pw");
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { credentialEpoch: 9, reloginRequired: true }),
    );
    click("security-password-submit");
    await until(() => deathEvents > 0, "session-death event after password change");
    off();
    const calls = callsTo("/api/v1/account/password");
    expect(calls).toHaveLength(1);
    expect(bodyOf(calls[0]!)).toEqual({
      currentPassword: "current-pw-12345",
      newPassword: "a brand new strong pw",
    });
  });

  it("a typed refusal renders verbatim in place and never resubmits", async () => {
    standardReads();
    mount();
    await until(() => document.querySelector('[data-testid="security-password-submit"]') !== null, "form");
    setValue("security-password-current", "wrong-pw");
    setValue("security-password-new", "a brand new strong pw");
    setValue("security-password-confirm", "a brand new strong pw");
    fetchMock.mockResolvedValueOnce(
      jsonResponse(401, { error: { code: "UNAUTHORIZED", message: "account: invalid credentials" } }),
    );
    click("security-password-submit");
    await until(
      () => document.querySelector('[data-testid="security-password-error"]') !== null,
      "rendered refusal",
    );
    expect(callsTo("/api/v1/account/password")).toHaveLength(1);
  });
});

describe("TOTP loops", () => {
  it("setup renders the pairing material; confirm binds account.totp.enable with intent {}", async () => {
    standardReads();
    mount();
    await until(() => document.querySelector('[data-testid="security-totp-setup"]') !== null, "setup button");
    // setup is NOT reauth-gated (naslo-zhop): exactly one wire call.
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { secret: "SECRETBASE32", otpauthUri: "otpauth://totp/Naslo:admin" }),
    );
    click("security-totp-setup");
    await until(() => document.querySelector('[data-testid="security-totp-secret"]') !== null, "pairing secret");
    expect(textOf("security-totp-secret")).toBe("SECRETBASE32");
    expect(callsTo("/api/v1/account/reauth")).toHaveLength(0);

    const issueBodies: Array<Record<string, unknown>> = [];
    fetchMock.mockImplementation((input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/account/reauth") {
        issueBodies.push(JSON.parse(String(init?.body)) as Record<string, unknown>);
        return Promise.resolve(jsonResponse(200, { ticket: "a".repeat(64) }));
      }
      if (url === "/api/v1/account/totp/enable") {
        return Promise.resolve(jsonResponse(200, { enabled: true, credentialEpoch: 3 }));
      }
      if (url === "/api/v1/account/passkeys") {
        return Promise.resolve(jsonResponse(200, { passkeys: [] }));
      }
      if (url === "/api/v1/account/sessions") {
        return Promise.resolve(jsonResponse(200, { sessions: [] }));
      }
      return Promise.resolve(jsonResponse(404, { error: { code: "NOT_FOUND", message: "unstubbed" } }));
    });
    setValue("security-totp-code", "123456");
    click("security-totp-confirm");
    await until(() => callsTo("/api/v1/account/totp/enable").length > 0, "enable leg");
    expect(issueBodies[0]).toEqual({
      operation: "account.totp.enable",
      target: "usr-1",
      intent: {},
      password: "reauth-password",
    });
  });

  it("the disable stage binds account.totp.disable with the code verbatim", async () => {
    standardReads({ totpActive: true });
    mount();
    await until(() => document.querySelector('[data-testid="security-totp-disable"]') !== null, "disable button");
    const issueBodies: Array<Record<string, unknown>> = [];
    fetchMock.mockImplementation((input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/account/reauth") {
        issueBodies.push(JSON.parse(String(init?.body)) as Record<string, unknown>);
        return Promise.resolve(jsonResponse(200, { ticket: "a".repeat(64) }));
      }
      if (url === "/api/v1/account/totp/disable") {
        return Promise.resolve(jsonResponse(200, { enabled: false, credentialEpoch: 4 }));
      }
      if (url === "/api/v1/account/passkeys") {
        return Promise.resolve(jsonResponse(200, { passkeys: [] }));
      }
      if (url === "/api/v1/account/sessions") {
        return Promise.resolve(jsonResponse(200, { sessions: [] }));
      }
      return Promise.resolve(jsonResponse(404, { error: { code: "NOT_FOUND", message: "unstubbed" } }));
    });
    setValue("security-totp-code", "654321");
    click("security-totp-disable");
    await until(() => callsTo("/api/v1/account/totp/disable").length > 0, "disable leg");
    expect(issueBodies[0]).toEqual({
      operation: "account.totp.disable",
      target: "usr-1",
      intent: {},
      password: "reauth-password",
    });
    const disableCalls = callsTo("/api/v1/account/totp/disable");
    expect(disableCalls).toHaveLength(1);
    expect(bodyOf(disableCalls[0]!)).toEqual({ code: "654321" });
  });
});
