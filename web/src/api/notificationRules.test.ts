/*
 * Notification rules wire-pin tests (naslo-53j.6). Every assertion pins
 * ONE wire fact against internal/api/rules.go (naslo-04v) — the Go file
 * is the contract; if either side drifts these go red by construction:
 *
 *  - routes (rules.go Handler): GET/POST /api/v1/notification-rules,
 *    DELETE /api/v1/notification-rules/{uid};
 *  - list envelope {rules: [...]} in registration order; an empty
 *    registry arrives as [] (never null);
 *  - POST body is EXACTLY NotificationRuleSpec (name/recipient/channel +
 *    selector{severities?,kinds?,subjectPrefix?}) — no uid, no
 *    timestamps (server-minted); 201 resolves with the rule projection;
 *    omitempty selector axes stay absent from the body;
 *  - POST/DELETE are unsafe: CSRF double-submit header + Idempotency-Key
 *    (client.ts contract; DELETE has no request body, resolves undefined
 *    on the 204);
 *  - typed refusals pass through verbatim, never retried here:
 *    422 SCHEMA_INVALID (domain ValidateRule — the vocabulary's single
 *    owner; the client never pre-validates with a copied vocabulary),
 *    404 NOT_FOUND for an unknown uid.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  NOTIFICATION_RULE_PATH,
  NOTIFICATION_RULES_PATH,
  addNotificationRule,
  listNotificationRules,
  removeNotificationRule,
} from "./notificationRules.ts";
import { ApiError, CSRF_COOKIE_NAME, CSRF_HEADER_NAME, IDEMPOTENCY_HEADER_NAME } from "./client.ts";

type FetchCall = { url: string; init: RequestInit };

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function callsTo(path: string): FetchCall[] {
  return fetchMock.mock.calls
    .map((c) => ({ url: String(c[0]), init: (c[1] ?? {}) as RequestInit }))
    .filter((c) => c.url === path);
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

// Full api.NotificationRule fixture (rules.go projection).
const RULE: Record<string, unknown> = {
  uid: "nr-1",
  name: "critical to ops",
  recipient: "usr-admin",
  channel: "webhook:/notify/ops",
  selector: { severities: ["CRITICAL", "ERROR"] },
  createdAt: "2026-10-06T08:00:00Z",
  updatedAt: "2026-10-06T08:00:00Z",
};

describe("notification rules wire pin", () => {
  it("GETs /api/v1/notification-rules and decodes the registry field-for-field", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { rules: [RULE] }));
    const res = await listNotificationRules();
    const call = callsTo(NOTIFICATION_RULES_PATH)[0];
    expect(NOTIFICATION_RULES_PATH).toBe("/api/v1/notification-rules"); // route literal
    expect(call?.init.method).toBe("GET");
    expect(headersOf(call?.init as RequestInit)[CSRF_HEADER_NAME]).toBeUndefined();
    expect(res.rules).toEqual([RULE]); // every field survives, selector verbatim
  });

  it("decodes an honest empty registry as []", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { rules: [] }));
    const res = await listNotificationRules();
    expect(res.rules).toEqual([]);
  });

  it("POSTs the spec EXACTLY (no uid, no timestamps); omitempty selector axes stay absent; 201 resolves the projection", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(201, RULE));
    const created = await addNotificationRule({
      name: "critical to ops",
      recipient: "usr-admin",
      channel: "webhook:/notify/ops",
      selector: { severities: ["CRITICAL", "ERROR"] },
    });
    const calls = callsTo(NOTIFICATION_RULES_PATH);
    expect(calls).toHaveLength(1);
    const post = calls[0] as FetchCall;
    expect(post.init.method).toBe("POST");
    expect(headersOf(post.init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(headersOf(post.init)[IDEMPOTENCY_HEADER_NAME]).toBeTruthy();
    // The body is the spec, byte-for-byte on the decoded level: the
    // client adds NOTHING (uid/timestamps are server-minted) and drops
    // NOTHING the caller passed.
    expect(JSON.parse(String(post.init.body))).toEqual({
      name: "critical to ops",
      recipient: "usr-admin",
      channel: "webhook:/notify/ops",
      selector: { severities: ["CRITICAL", "ERROR"] },
    });
    expect(created).toEqual(RULE);
  });

  it("surfaces a domain SCHEMA_INVALID refusal verbatim (vocabulary's single owner)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(422, {
        error: {
          code: "SCHEMA_INVALID",
          message: `severity "URGENT" is not in the vocabulary`,
        },
      }),
    );
    const err = await addNotificationRule({
      name: "x",
      recipient: "usr-admin",
      channel: "webhook:/x",
      selector: { severities: ["URGENT"] },
    }).then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("SCHEMA_INVALID");
    expect((err as ApiError).wire.message).toBe(`severity "URGENT" is not in the vocabulary`);
  });

  it("DELETEs {uid} with no body and resolves undefined on the 204", async () => {
    fetchMock.mockImplementation(async () => new Response(null, { status: 204 }));
    const res = await removeNotificationRule("nr-1");
    expect(NOTIFICATION_RULE_PATH).toBe("/api/v1/notification-rules/{uid}"); // route literal
    const del = callsTo("/api/v1/notification-rules/nr-1")[0];
    expect(del, "DELETE happened").toBeTruthy();
    expect(del?.init.method).toBe("DELETE");
    expect(headersOf(del?.init as RequestInit)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(headersOf(del?.init as RequestInit)[IDEMPOTENCY_HEADER_NAME]).toBeTruthy();
    expect(del?.init.body).toBeUndefined();
    expect(res).toBeUndefined();
  });

  it("surfaces the unknown-uid NOT_FOUND refusal verbatim", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(404, { error: { code: "NOT_FOUND", message: "notification rules: no such rule" } }),
    );
    const err = await removeNotificationRule("nr-missing").then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("NOT_FOUND");
    expect((err as ApiError).wire.message).toBe("notification rules: no such rule");
  });
});
