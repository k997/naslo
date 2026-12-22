/*
 * Manager-plane transport pins (naslo-ipkw7.5). The one fact this file
 * exists for: an ABSENT surface and a typed NOT_FOUND are different
 * answers and must not collapse into each other.
 *
 *   - unenveloped 404 (Go mux fell through, no route registered) →
 *     isSurfaceAbsent true: this deployment does not have the face;
 *   - 404 + {"error":{"code":"NOT_FOUND",...}} → false: a mounted face
 *     answered "no such instance", and the plane must render that
 *     refusal verbatim as before;
 *   - any other status, enveloped or not, → false.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { isSurfaceAbsent, managerPath, request, MANAGER_API_PREFIX } from "./managerPlane.ts";
import { ApiError, isApiError } from "./client.ts";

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
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("managerPath", () => {
  it("maps /api/v1 paths onto the manager prefix and passes others through", () => {
    expect(managerPath("/api/v1/sharing/gerbera/instances/x/observation")).toBe(
      `${MANAGER_API_PREFIX}/sharing/gerbera/instances/x/observation`,
    );
    expect(managerPath("/api/v1")).toBe(MANAGER_API_PREFIX);
    expect(managerPath("/healthz")).toBe("/healthz");
  });
});

describe("isSurfaceAbsent", () => {
  it("is true for a 404 whose body is not a naslo envelope (route not wired)", async () => {
    fetchMock.mockImplementation(async () => new Response("404 page not found", { status: 404 }));
    const err = await request("/api/v1/sharing/ftpsftp/x/observation").catch((e: unknown) => e);
    expect(isApiError(err)).toBe(true);
    expect((err as ApiError).status).toBe(404);
    expect((err as ApiError).unenveloped).toBe(true);
    expect(isSurfaceAbsent(err)).toBe(true);
  });

  it("is false for a typed NOT_FOUND envelope (a mounted face, unknown instance)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(404, { error: { code: "NOT_FOUND", message: "ftpsftp: instance not registered: pin-x" } }),
    );
    const err = await request("/api/v1/sharing/ftpsftp/x/observation").catch((e: unknown) => e);
    expect(isApiError(err)).toBe(true);
    expect((err as ApiError).unenveloped).toBe(false);
    expect((err as ApiError).code).toBe("NOT_FOUND");
    expect(isSurfaceAbsent(err)).toBe(false);
  });

  it("is false for a non-404 failure with no envelope (a transport/server failure is not an absent face)", async () => {
    fetchMock.mockImplementation(async () => new Response("<html>502</html>", { status: 502 }));
    const err = await request("/api/v1/sharing/ftpsftp/x/observation").catch((e: unknown) => e);
    expect((err as ApiError).unenveloped).toBe(true);
    expect(isSurfaceAbsent(err)).toBe(false);
  });

  it("is false for non-ApiError values", () => {
    expect(isSurfaceAbsent(new Error("boom"))).toBe(false);
    expect(isSurfaceAbsent(null)).toBe(false);
    expect(isSurfaceAbsent(undefined)).toBe(false);
  });
});
