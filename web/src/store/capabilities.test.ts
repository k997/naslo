/*
 * Capabilities store contract (naslo-rpjx Phase 3): the session snapshot
 * of GET /api/v1/capabilities folds fail-closed — a 404 (a deployment
 * without the endpoint), any typed refusal, or a transport failure
 * leaves the module map EMPTY (every consumer treats a missing row as
 * absent; the manager entry never shows, the manager bundle never
 * loads). Concurrent refreshes share one flight; the store never stores
 * a guessed list.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { capabilitiesStore, managerAxes, moduleAxes } from "./capabilities.ts";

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
  capabilitiesStore.getState().reset();
});

afterEach(() => {
  vi.unstubAllGlobals();
  capabilitiesStore.getState().reset();
});

describe("capabilitiesStore (fail-closed snapshot)", () => {
  it("stores the server rows keyed by id and marks the read loaded", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        modules: [
          { id: "files", installed: true, enabled: true, available: true, permitted: true },
          { id: "manager", installed: true, enabled: true, available: true, permitted: true },
        ],
      }),
    );
    expect(capabilitiesStore.getState().loaded).toBe(false);
    await capabilitiesStore.getState().refresh();
    expect(capabilitiesStore.getState().loaded).toBe(true);
    expect(managerAxes(capabilitiesStore.getState())).toEqual({
      id: "manager",
      installed: true,
      enabled: true,
      available: true,
      permitted: true,
    });
  });

  it("folds a 404 (older binary) to the empty map — absent, never guessed", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(404, { error: { code: "NOT_FOUND", message: "no route" } }),
    );
    await capabilitiesStore.getState().refresh();
    expect(capabilitiesStore.getState().loaded).toBe(true);
    expect(capabilitiesStore.getState().modules).toEqual({});
    // The fail-closed helper answers an all-false row for absent ids.
    expect(managerAxes(capabilitiesStore.getState())).toEqual({
      id: "manager",
      installed: false,
      enabled: false,
      available: false,
      permitted: false,
    });
    expect(moduleAxes(capabilitiesStore.getState(), "anything")).toEqual({
      id: "anything",
      installed: false,
      enabled: false,
      available: false,
      permitted: false,
    });
  });

  it("folds a transport failure the same way (no invented availability)", async () => {
    fetchMock.mockImplementation(async () => {
      throw new TypeError("network down");
    });
    await capabilitiesStore.getState().refresh();
    expect(capabilitiesStore.getState().loaded).toBe(true);
    expect(capabilitiesStore.getState().modules).toEqual({});
  });

  it("shares one in-flight read between concurrent refresh calls", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { modules: [{ id: "files", installed: true, enabled: true, available: true, permitted: true }] }),
    );
    const [a, b] = await Promise.all([
      capabilitiesStore.getState().refresh(),
      capabilitiesStore.getState().refresh(),
    ]);
    expect(a).toBe(b); // same promise
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });
});
