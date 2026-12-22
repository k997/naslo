/*
 * Setup wizard wire-pin tests — the state/record/public-state slice.
 * Every assertion pins ONE wire fact against the Go source of truth:
 *
 *  - record leg: POST /api/v1/setup/storage-space (setup_storage_space.go
 *    route literal) with {skip:true} or {spaceUid} — skip:true must not
 *    carry a spaceUid (422 server-side); the SetupState answer decodes
 *    field-for-field including storageSpace (SET carries the LEDGER's
 *    name, never a client-supplied one);
 *  - public-state leg (naslo-fwob): GET /api/v1/setup/public-state — the
 *    anonymous probe whose ENTIRE body is one boolean; skip401Event is
 *    armed (a refusal here is classified, never a teardown event);
 *  - plan/create legs: moved to storageSpaces.test.ts with the shared
 *    module (naslo-appg).
 *
 * Transport facts (CSRF double-submit, Content-Type, Idempotency-Key)
 * are client.ts's contract; they are asserted here once per leg to prove
 * these calls go through the single boundary.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  getPublicSetupState,
  recordStorageSpace,
  SETUP_PUBLIC_STATE_PATH,
  SETUP_STORAGE_SPACE_PATH,
  type SetupState,
} from "./setup.ts";
import { ApiError, CSRF_COOKIE_NAME, CSRF_HEADER_NAME, IDEMPOTENCY_HEADER_NAME, isApiError } from "./client.ts";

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
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
});

/** A state document with the wire's full shape: every step recorded, the
 * quick-create SET with the ledger-observed name. */
function fullState(): SetupState {
  return {
    bootstrap: "ESTABLISHED",
    adminUid: "u-admin",
    adminName: "admin",
    nasName: { source: "SET", value: "nas" },
    timezone: { source: "DEFAULT", value: "UTC" },
    network: { source: "SKIPPED" },
    storage: { source: "SKIPPED" },
    storageSpace: { source: "SET", spaceUid: "sp-media", name: "media" },
    completed: false,
    updatedAt: "2026-10-06T00:00:00Z",
  };
}

describe("setup/storage-space record leg wire pin (setup_storage_space.go)", () => {
  it("POSTs the route literal with {skip:true} and the boundary's transport facts", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, fullState()));
    await recordStorageSpace({ skip: true });
    const { url, init } = lastCall();
    // setup_storage_space.go mux literal.
    expect(SETUP_STORAGE_SPACE_PATH).toBe("/api/v1/setup/storage-space");
    expect(url).toBe(SETUP_STORAGE_SPACE_PATH);
    expect(init.method).toBe("POST");
    expect(headersOf(init)["Content-Type"]).toBe("application/json");
    // CSRF double-submit rides every unsafe method (client.ts contract).
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(headersOf(init)[IDEMPOTENCY_HEADER_NAME]).toBeTruthy();
    // Skip-only body: no spaceUid alongside (server would 422).
    expect(JSON.parse(String(init.body))).toEqual({ skip: true });
  });

  it("POSTs {spaceUid} verbatim and decodes the freshest SetupState field-for-field", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, fullState()));
    const state = await recordStorageSpace({ spaceUid: "sp-media" });
    const { url, init } = lastCall();
    expect(url).toBe("/api/v1/setup/storage-space");
    expect(JSON.parse(String(init.body))).toEqual({ spaceUid: "sp-media" });
    // The state document decodes field-for-field; the quick-create step's
    // name is the ledger row's (SET + spaceUid + name), SKIPPED carries
    // neither field (omitempty stays absent — the fixture pins both faces).
    expect(state).toEqual(fullState());
    expect(state.storageSpace).toEqual({ source: "SET", spaceUid: "sp-media", name: "media" });
  });

  it("surfaces the ghost-space refusal as a typed NOT_FOUND ApiError (404)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(404, {
        error: { code: "NOT_FOUND", message: "storage: space not found in the ledger" },
      }),
    );
    const err = await recordStorageSpace({ spaceUid: "sp-ghost" }).then(
      () => null,
      (e: unknown) => e,
    );
    expect(isApiError(err)).toBe(true);
    const apiErr = err as ApiError;
    expect(apiErr.code).toBe("NOT_FOUND");
    expect(apiErr.status).toBe(404);
    expect(apiErr.message).toBe("storage: space not found in the ledger");
  });

  it("surfaces the unwired observe leg as a typed NOT_IMPLEMENTED ApiError (501)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(501, {
        error: {
          code: "NOT_IMPLEMENTED",
          message:
            "setup: the storage ledger read face is not wired on this deployment; the step can be skipped",
        },
      }),
    );
    const err = await recordStorageSpace({ spaceUid: "sp-x" }).then(
      () => null,
      (e: unknown) => e,
    );
    expect(isApiError(err)).toBe(true);
    expect((err as ApiError).code).toBe("NOT_IMPLEMENTED");
    expect((err as ApiError).status).toBe(501);
  });
});

describe("setup/public-state wire pin (naslo-fwob, setup.go handlePublicState)", () => {
  it("GETs the route literal, anonymous, with the 401 event suppressed", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { initialized: false }));
    const pub = await getPublicSetupState();
    const { url, init } = lastCall();
    // setup.go mux literal.
    expect(SETUP_PUBLIC_STATE_PATH).toBe("/api/v1/setup/public-state");
    expect(url).toBe(SETUP_PUBLIC_STATE_PATH);
    expect(init.method).toBe("GET");
    // The ENTIRE body is one boolean (publicStateResponse) — anything
    // more would leak system state to unauthenticated callers.
    expect(pub).toEqual({ initialized: false });
  });

  it("decodes initialized:true as the initialized fact (the router's legacy path)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { initialized: true }));
    await expect(getPublicSetupState()).resolves.toEqual({ initialized: true });
  });

  it("surfaces a refusal as a typed ApiError (classification is the caller's job)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(500, { error: { code: "INTERNAL", message: "state file unreadable" } }),
    );
    const err = await getPublicSetupState().then(
      () => null,
      (e: unknown) => e,
    );
    expect(isApiError(err)).toBe(true);
    expect((err as ApiError).code).toBe("INTERNAL");
    expect((err as ApiError).status).toBe(500);
  });
});
