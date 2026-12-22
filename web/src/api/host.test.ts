/*
 * Host-hostname wire-pin tests (naslo-jaq). Every assertion pins ONE
 * wire fact against internal/api/host.go — the Go file is the contract:
 *
 *  - route (host.go Handler): GET /api/v1/host, session-gated;
 *  - the projection is {hostname} — the kernel's own name, NOT the
 *    product name (setup.nasName lives on the setup face); no
 *    collectedAt (host.go header: no Unknown form to project);
 *  - GET is safe: no CSRF header, no Idempotency-Key, no request body;
 *  - typed refusals pass through verbatim, never retried here.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { HOST_PATH, getHost } from "./host.ts";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "./client.ts";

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

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
});

describe("host wire pin", () => {
  it("GETs /api/v1/host and decodes the hostname verbatim", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { hostname: "nas-host" }));
    const res = await getHost();
    const { url, init } = lastCall();
    expect(HOST_PATH).toBe("/api/v1/host"); // route literal
    expect(url).toBe(HOST_PATH);
    expect(init.method).toBe("GET");
    expect((init.headers as Record<string, string>)[CSRF_HEADER_NAME]).toBeUndefined();
    expect(init.body).toBeUndefined();
    expect(res).toEqual({ hostname: "nas-host" });
  });

  it("surfaces the observation channel's typed refusal verbatim", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(500, {
        error: { code: "INTERNAL", message: "system: host hostname is not readable: boom" },
      }),
    );
    await expect(getHost()).rejects.toMatchObject({
      code: "INTERNAL",
      message: "system: host hostname is not readable: boom",
    });
  });
});
