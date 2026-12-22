/*
 * Account preferences wire-pin tests (naslo-6sw6). Every assertion pins
 * ONE wire fact against internal/api/account_prefs.go (the Go file is
 * the contract; if either side drifts these go red by construction):
 *
 *  - route literal GET/PUT /api/v1/account/preferences;
 *  - GET is safe: no CSRF header, no Idempotency-Key, no body;
 *  - PUT carries the CSRF double-submit header and a fresh
 *    Idempotency-Key (client.ts unsafe-method contract), body is the
 *    patch verbatim (no invented fields — the server rejects unknown
 *    ones);
 *  - response envelope decodes into the typed projection;
 *  - typed refusals pass through as ApiError (401/422) and are never
 *    retried here.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  ACCOUNT_PREFERENCES_PATH,
  getAccountPreferences,
  putAccountPreferences,
} from "./prefs.ts";
import { ApiError, CSRF_COOKIE_NAME, CSRF_HEADER_NAME, IDEMPOTENCY_HEADER_NAME } from "./client.ts";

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

describe("GET /api/v1/account/preferences", () => {
  it("hits the route literal with no unsafe-method machinery", async () => {
    fetchMock.mockResolvedValue(
      jsonResponse(200, { locale: "zh", theme: "dark", shortcutsEnabled: false }),
    );
    const prefs = await getAccountPreferences();
    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(ACCOUNT_PREFERENCES_PATH);
    expect(init.method).toBe("GET"); // safe method, explicit in client.ts
    expect(init.body).toBeUndefined();
    expect((init.headers as Record<string, string>)[CSRF_HEADER_NAME]).toBeUndefined();
    expect((init.headers as Record<string, string>)[IDEMPOTENCY_HEADER_NAME]).toBeUndefined();
    expect(prefs).toEqual({ locale: "zh", theme: "dark", shortcutsEnabled: false });
  });

  it("passes the 401 session gate refusal through verbatim", async () => {
    fetchMock.mockResolvedValue(
      jsonResponse(401, { error: { code: "UNAUTHORIZED", message: "account: session required" } }),
    );
    const err = await getAccountPreferences().catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).status).toBe(401);
    expect((err as ApiError).code).toBe("UNAUTHORIZED");
    expect((err as ApiError).message).toBe("account: session required");
  });
});

describe("PUT /api/v1/account/preferences", () => {
  it("PUTs only the patch fields with CSRF + idempotency and decodes the stored projection", async () => {
    fetchMock.mockResolvedValue(
      jsonResponse(200, { locale: "en", theme: "dark", shortcutsEnabled: true }),
    );
    const stored = await putAccountPreferences({ theme: "dark" });
    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(ACCOUNT_PREFERENCES_PATH);
    expect(init.method).toBe("PUT");
    const headers = init.headers as Record<string, string>;
    expect(headers[CSRF_HEADER_NAME]).toBe("test-csrf-token");
    expect(headers[IDEMPOTENCY_HEADER_NAME]).toBeTruthy();
    // The body is the patch VERBATIM — no invented fields (an unknown
    // field is a server-side 422).
    expect(JSON.parse(String(init.body))).toEqual({ theme: "dark" });
    expect(stored).toEqual({ locale: "en", theme: "dark", shortcutsEnabled: true });
  });

  it("passes vocabulary refusals (422 SCHEMA_INVALID) through without retrying", async () => {
    fetchMock.mockResolvedValue(
      jsonResponse(422, {
        error: {
          code: "SCHEMA_INVALID",
          message: "account: preference theme must match [a-z][a-z0-9-]{0,31}",
        },
      }),
    );
    const err = await putAccountPreferences({ theme: "dark" }).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).status).toBe(422);
    expect((err as ApiError).code).toBe("SCHEMA_INVALID");
    expect(fetchMock).toHaveBeenCalledTimes(1); // no blind retry
  });
});
