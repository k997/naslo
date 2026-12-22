/*
 * Build-info wire-pin tests (naslo-jaq). Every assertion pins ONE wire
 * fact against internal/api/build.go — the Go file is the contract:
 *
 *  - route (build.go Handler): GET /api/v1/build, session-gated;
 *  - the projection decodes field-for-field (api.BuildView:
 *    version/goVersion/goos/goarch — ALL four always present; the Go
 *    constructor refuses a half-filled assembly);
 *  - GET is safe: no CSRF header, no Idempotency-Key, no request body;
 *  - typed refusals pass through verbatim, never retried here.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { BUILD_PATH, getBuild } from "./build.ts";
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

describe("build wire pin", () => {
  it("GETs /api/v1/build and decodes the build facts field-for-field", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { version: "0.0.0-dev", goVersion: "go1.25.0", goos: "linux", goarch: "amd64" }),
    );
    const res = await getBuild();
    const { url, init } = lastCall();
    expect(BUILD_PATH).toBe("/api/v1/build"); // route literal
    expect(url).toBe(BUILD_PATH);
    expect(init.method).toBe("GET");
    expect((init.headers as Record<string, string>)[CSRF_HEADER_NAME]).toBeUndefined();
    expect(init.body).toBeUndefined();
    expect(res).toEqual({ version: "0.0.0-dev", goVersion: "go1.25.0", goos: "linux", goarch: "amd64" });
  });

  it("surfaces a typed refusal verbatim", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(401, { error: { code: "UNAUTHORIZED", message: "build: session required" } }),
    );
    await expect(getBuild()).rejects.toMatchObject({
      code: "UNAUTHORIZED",
      message: "build: session required",
    });
  });
});
