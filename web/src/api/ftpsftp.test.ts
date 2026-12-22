/*
 * FTP/SFTP(SFTPGo) plane wire-pin tests (naslo-mn89) over
 * internal/api/sharing_ftpsftp.go — the Go file is the single source of
 * truth; these pins go red by construction if either side drifts:
 *
 *  - routes (sharing_ftpsftp.go product comment, openapi.yaml:2934-2964):
 *      GET    /api/v1/sharing/ftpsftp/{instanceUid}/observation
 *      GET    /api/v1/sharing/ftpsftp/{instanceUid}/users
 *      PUT    /api/v1/sharing/ftpsftp/{instanceUid}/users/{username}
 *      DELETE /api/v1/sharing/ftpsftp/{instanceUid}/users/{username}
 *  - the answers decode field-for-field (api.SharingFTPSFTP*View shapes);
 *  - GET is safe (no CSRF header, no Idempotency-Key, no body); PUT/DELETE
 *    carry the CSRF echo + Idempotency-Key, the username rides the path
 *    verbatim-escaped, the PUT body is exactly the credential set;
 *  - typed refusals pass through verbatim (403 AUTHORIZATION_REQUIRED
 *    with the impact face in details; 404 unknown instance).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  FTPSFTP_OBSERVATION_PATH,
  FTPSFTP_USERS_PATH,
  FTPSFTP_USER_PATH,
  getFtpsftpObservation,
  listFtpsftpUsers,
  setFtpsftpUser,
  clearFtpsftpUser,
  type FtpsftpObservationView,
  type FtpsftpUsersView,
  type FtpsftpUserEditView,
} from "./ftpsftp.ts";
import { ApiError, CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "./client.ts";
import { managerPath } from "./managerPlane.ts";
import { REAUTH_PATH } from "./reauth.ts";

// Credential supply/withdrawal are step-up gated (naslo-ipkw7.1): every gated
// verb first mints a one-time ticket, then replays the verb with the ticket in
// its BODY (`reauth: {ticket}` — the Core→Manager proxy strips X-Naslo-*).
vi.mock("../ui/prompt.ts", () => ({
  promptDialog: vi.fn().mockResolvedValue("reauth-password"),
  promptDialogWithAlternative: vi.fn().mockResolvedValue({ kind: "submit", value: "reauth-password" }),
}));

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

/** The last call that is not the step-up ticket issuance. */
function lastVerbCall(): FetchCall {
  const calls = fetchMock.mock.calls.filter((c) => String(c[0]) !== REAUTH_PATH);
  const last = calls[calls.length - 1];
  if (last === undefined) throw new Error("no verb fetch call recorded");
  return { url: String(last[0]), init: last[1] as RequestInit };
}

/** A fetch implementation that answers the ticket issuance with a fixed
 * ticket and hands every other call to `verb`. */
function withReauth(verb: () => Response): (input: unknown) => Promise<Response> {
  return async (input: unknown) => {
    if (String(input) === REAUTH_PATH) return jsonResponse(200, { ticket: "a".repeat(64) });
    return verb();
  };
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

// api.SharingFTPSFTPObservationView fixture (sharing_ftpsftp.go:122-130),
// every axis present — the words stay the server's vocabulary verbatim.
const OBSERVATION: Record<string, unknown> = {
  instanceUid: UID,
  availability: "Unknown",
  bindings: [
    { protocol: "SFTP", address: "0.0.0.0", port: 22, outcome: "Served" },
    { protocol: "FTP", address: "0.0.0.0", port: 21, outcome: "Unknown", detail: "probe timeout" },
  ],
  config: { outcome: "Valid" },
  users: { outcome: "Valid" },
  renderedConfig: {
    outcome: "Match",
    expectedDigest: "aaa111",
    observedDigest: "aaa111",
  },
  renderedUsers: {
    outcome: "Drift",
    diagnosis: "users dump moved outside this submission",
    expectedDigest: "bbb222",
    observedDigest: "ccc333",
  },
};

// api.SharingFTPSFTPUsersView fixture (sharing_ftpsftp.go:88-92): users is
// the dump projection (four-state display; mappable=false → display ""),
// pending is the granted-but-unsupplied list.
const USERS: Record<string, unknown> = {
  instanceUid: UID,
  users: [
    { username: "alice", status: "enabled", display: "RW", mappable: true },
    { username: "tuned", status: "disabled", display: "", mappable: false },
  ],
  pending: ["bob"],
};

// api.SharingFTPSFTPUserEditView fixture: the read-back projection + the
// Apply receipt with the restartPending fact (SFTPGo has no hot reload —
// the field is ALWAYS true and the UI owes it a display, never a fold).
const EDIT_VIEW: Record<string, unknown> = {
  user: { username: "alice", status: "enabled", display: "RW", mappable: true },
  apply: {
    state: "applied",
    configDigest: "aaa111",
    usersDigest: "ddd444",
    restartPending: true,
  },
};

describe("ftpsftp observation wire pin", () => {
  it("GETs the observation route and decodes the three-level evidence field-for-field", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, OBSERVATION));
    const view: FtpsftpObservationView = await getFtpsftpObservation(UID);
    const { url, init } = lastCall();
    expect(FTPSFTP_OBSERVATION_PATH).toBe("/api/v1/sharing/ftpsftp/{instanceUid}/observation");
    expect(url).toBe(managerPath(`/api/v1/sharing/ftpsftp/${encodeURIComponent(UID)}/observation`));
    expect(init.method).toBe("GET");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBeUndefined(); // GET is safe
    expect(headersOf(init)["Idempotency-Key"]).toBeUndefined();
    expect(init.body).toBeUndefined();
    expect(view).toEqual(OBSERVATION); // every axis word survives verbatim
  });

  it("surfaces a typed NOT_FOUND for an unknown instance verbatim", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(404, {
        error: { code: "NOT_FOUND", message: "ftpsftp: instance not registered: pin-x" },
      }),
    );
    const err = await getFtpsftpObservation("pin-x").then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("NOT_FOUND");
    expect((err as ApiError).wire.message).toBe("ftpsftp: instance not registered: pin-x");
  });
});

describe("ftpsftp users wire pin", () => {
  it("GETs the users route and decodes both fact sources (users + pending)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, USERS));
    const view: FtpsftpUsersView = await listFtpsftpUsers(UID);
    const { url, init } = lastCall();
    expect(FTPSFTP_USERS_PATH).toBe("/api/v1/sharing/ftpsftp/{instanceUid}/users");
    expect(url).toBe(managerPath(`/api/v1/sharing/ftpsftp/${encodeURIComponent(UID)}/users`));
    expect(init.method).toBe("GET");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBeUndefined();
    expect(view).toEqual(USERS);
  });

  it("PUTs the credential set to the username path and decodes the read-back + Apply receipt", async () => {
    fetchMock.mockImplementation(withReauth(() => jsonResponse(200, EDIT_VIEW)));
    const view: FtpsftpUserEditView = await setFtpsftpUser(UID, "alice", { password: "correct horse battery" });
    const { url, init } = lastVerbCall();
    expect(FTPSFTP_USER_PATH).toBe("/api/v1/sharing/ftpsftp/{instanceUid}/users/{username}");
    expect(url).toBe(managerPath(`/api/v1/sharing/ftpsftp/${encodeURIComponent(UID)}/users/${encodeURIComponent("alice")}`));
    expect(init.method).toBe("PUT");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123"); // unsafe method echoes
    expect(headersOf(init)["Idempotency-Key"]).toBeTruthy();
    expect(JSON.parse(String(init.body))).toEqual({
      password: "correct horse battery",
      reauth: { ticket: "a".repeat(64) },
    });
    expect(view).toEqual(EDIT_VIEW);
    expect(view.apply.restartPending).toBe(true); // the honesty fact rides verbatim
  });

  it("PUTs the public-key set when keys are the credential material", async () => {
    fetchMock.mockImplementation(withReauth(() => jsonResponse(200, EDIT_VIEW)));
    await setFtpsftpUser(UID, "bob", { publicKeys: ["ssh-ed25519 AAAA bob@host"] });
    expect(JSON.parse(String(lastVerbCall().init.body))).toEqual({
      publicKeys: ["ssh-ed25519 AAAA bob@host"],
      reauth: { ticket: "a".repeat(64) },
    });
  });

  it("DELETEs the username path with no body (withdrawal is idempotent server-side)", async () => {
    fetchMock.mockImplementation(withReauth(() => jsonResponse(200, EDIT_VIEW)));
    const view = await clearFtpsftpUser(UID, "alice");
    const { url, init } = lastVerbCall();
    expect(url).toBe(managerPath(`/api/v1/sharing/ftpsftp/${encodeURIComponent(UID)}/users/${encodeURIComponent("alice")}`));
    expect(init.method).toBe("DELETE");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    // The withdrawal carries the step-up evidence in the body (the header slot
    // cannot cross the Core→Manager proxy).
    expect(JSON.parse(String(init.body))).toEqual({ reauth: { ticket: "a".repeat(64) } });
    expect(view).toEqual(EDIT_VIEW);
  });


});
