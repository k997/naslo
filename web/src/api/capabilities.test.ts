/*
 * Wire-pin test for the capabilities read client (api/capabilities.ts)
 * over internal/api/capabilities.go (naslo-ujzr/naslo-rpjx): route,
 * method, and the four-axis row shape. Refusals propagate as ApiError
 * (the fail-closed folding is the store's contract, pinned in
 * store/capabilities.test.ts).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { getCapabilities, CAPABILITIES_PATH } from "./capabilities.ts";
import { ApiError } from "./client.ts";

const fetchMock = vi.fn<(input: unknown, init?: RequestInit) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("getCapabilities (wire pin)", () => {
  it("GETs /api/v1/capabilities and decodes the module rows verbatim", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        modules: [
          { id: "files", installed: true, enabled: true, available: true, permitted: true },
          {
            id: "manager",
            installed: true,
            enabled: true,
            available: false,
            permitted: true,
          },
        ],
      }),
    );
    const res = await getCapabilities();
    expect(fetchMock.mock.calls[0]?.[0]).toBe(CAPABILITIES_PATH);
    const init = (fetchMock.mock.calls[0]?.[1] ?? {}) as RequestInit;
    expect(init.method).toBe("GET"); // GET, no unsafe-method machinery
    expect(res.modules).toHaveLength(2);
    expect(res.modules[1]).toEqual({
      id: "manager",
      installed: true,
      enabled: true,
      available: false,
      permitted: true,
    });
  });

  it("propagates a typed refusal as ApiError (no folding here)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(401, { error: { code: "UNAUTHORIZED", message: "session required" } }),
    );
    await expect(getCapabilities()).rejects.toBeInstanceOf(ApiError);
  });
});
