/*
 * Identity-users wire-pin tests (naslo-hm4.4). Every assertion pins ONE
 * wire fact against the Go source of truth (internal/api/identity_users.go):
 *
 *  - suggestions leg: GET /api/v1/identity/host-users/import-suggestions;
 *    the row DTO decodes field-for-field (home/shell/principalUid are
 *    omitempty — absent stays absent);
 *  - import leg: POST /api/v1/identity/host-users/import with {name} (+ a
 *    role only when the operator chose one — omitted stays omitted);
 *    ImportedPrincipalView decodes field-for-field;
 *  - typed refusals ride the standard envelope: UNSUPPORTED (system
 *    account), NOT_FOUND (gone from the fresh observation),
 *    ALREADY_EXISTS (duplicate import) surface as ApiError verbatim;
 *  - transport facts (CSRF header on the unsafe call) asserted once per
 *    leg to prove these calls go through the single boundary.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  HOST_USERS_IMPORT_PATH,
  HOST_USERS_SUGGESTIONS_PATH,
  importHostUser,
  listHostUserImportSuggestions,
  type ImportedPrincipal,
} from "./identityUsers.ts";
import { ApiError, CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "./client.ts";
import { stubReauthTransport } from "./reauthTestSupport.ts";
import { managerPath } from "./managerPlane.ts";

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

describe("suggestions leg", () => {
  it("GETs the suggestions path and decodes rows field-for-field", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        suggestions: [
          {
            name: "alice",
            uid: 1000,
            gid: 1000,
            home: "/home/alice",
            shell: "/bin/bash",
            class: "NORMAL",
            imported: false,
          },
          { name: "bob", uid: 1001, gid: 1001, class: "NORMAL", imported: true, principalUid: "usr-1" },
        ],
      }),
    );
    const res = await listHostUserImportSuggestions();
    expect(lastCall().url).toBe(managerPath(HOST_USERS_SUGGESTIONS_PATH));
    expect(lastCall().init.method).toBe("GET");
    expect(res.suggestions).toHaveLength(2);
    expect(res.suggestions[0]).toEqual({
      name: "alice",
      uid: 1000,
      gid: 1000,
      home: "/home/alice",
      shell: "/bin/bash",
      class: "NORMAL",
      imported: false,
    });
    // omitempty stays absent: no home/shell on the imported row.
    expect(res.suggestions[1]).toEqual({
      name: "bob",
      uid: 1001,
      gid: 1001,
      class: "NORMAL",
      imported: true,
      principalUid: "usr-1",
    });
  });

  it("surfaces the typed refusal verbatim (observation channel failure)", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(500, {
        error: { code: "INTERNAL", message: "identity: host user observation unavailable" },
      }),
    );
    await expect(listHostUserImportSuggestions()).rejects.toMatchObject({
      code: "INTERNAL",
    });
  });
});

describe("import leg", () => {
  const imported: ImportedPrincipal = {
    uid: "usr-abc",
    source: "LINUX_LOCAL",
    type: "USER",
    name: "alice",
    state: "ACTIVE",
    createdAt: "2026-10-07T09:00:00.000Z",
  };
  // reauthTestSupport mints this ticket on the reauth issue leg.
  const ticket = "a".repeat(64);

  it("POSTs the raw name with CSRF and no role when none chosen", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, imported));
    const res = await importHostUser({ name: "alice" });
    expect(lastCall().url).toBe(managerPath(HOST_USERS_IMPORT_PATH));
    expect(lastCall().init.method).toBe("POST");
    expect(headersOf(lastCall().init)[CSRF_HEADER_NAME]).toBe("test-csrf-token");
    expect(lastCall().init.body).toBe(JSON.stringify({ name: "alice", reauth: { ticket } }));
    expect(res).toEqual(imported);
  });

  it("carries an explicitly chosen role", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, imported));
    await importHostUser({ name: "alice", role: "ADMIN" });
    expect(lastCall().init.body).toBe(JSON.stringify({ name: "alice", role: "ADMIN", reauth: { ticket } }));
  });

  // naslo-soobf: split 形态的证据体位钉。Core→Manager 代理剥净一切
  // X-Naslo-* 头(managerproxy.go 头卫生;身份契约只携带 UID+Role),
  // manager 面 split 形态读请求体位 reauth:{ticket}
  // (api.CoordinatedReauthEvidence,naslo-xhaq)——头体位的票恒答 428
  // "reauth: a fresh operation-bound authorization is required",这正是
  // 向导用户导入报错的根因。钉死:票在体位,不在头位。
  it("presents the reauth ticket in the BODY slot, never the stripped X-Naslo header", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, imported));
    await importHostUser({ name: "alice" });
    const headers = headersOf(lastCall().init);
    expect(headers["X-Naslo-Reauth"]).toBeUndefined();
    const body = JSON.parse(String(lastCall().init.body)) as { reauth?: { ticket?: string } };
    expect(body.reauth).toEqual({ ticket });
  });

  it("surfaces the system-account refusal verbatim", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(422, {
        error: {
          code: "UNSUPPORTED",
          message: 'identity: host user "root" is a system account',
        },
      }),
    );
    try {
      await importHostUser({ name: "root" });
      expect.unreachable("import of a system account must refuse");
    } catch (err) {
      expect(err).toBeInstanceOf(ApiError);
      expect((err as ApiError).code).toBe("UNSUPPORTED");
      expect((err as ApiError).message).toBe('identity: host user "root" is a system account');
    }
  });

  it("surfaces the duplicate-import refusal verbatim", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(409, {
        error: { code: "ALREADY_EXISTS", message: "principal \"alice\" already exists for source LINUX_LOCAL" },
      }),
    );
    await expect(importHostUser({ name: "alice" })).rejects.toMatchObject({
      code: "ALREADY_EXISTS",
    });
  });
});
