/*
 * Operations read/cancel client pins (naslo-v7e face). naslo-jj21 moved
 * the restore-poll observation pins here when the duplicate versions.ts
 * getOperation was deleted: GET /api/v1/operations/{uid} has exactly ONE
 * client — this module. Pinned:
 *
 *  - the single-source rule: the file-history plane (versions.ts) must
 *    NOT re-export an operations read face (the 8-field no-envelope
 *    duplicate drifted from OperationView by construction);
 *  - GET /api/v1/operations/{uid} percent-encodes the uid;
 *  - operationSettled's terminal vocabulary (§9: succeeded/failed/
 *    cancelled/interrupted — queued/running are not terminal);
 *  - operationTerminal mirrors the BACKEND Terminal() word set verbatim
 *    (naslo-y5fm): succeeded/failed/cancelled — interrupted is NOT
 *    terminal on the server (a domain settle or the explicit abandon
 *    entry, naslo-yrqc, can still move it); operationSettled stays the
 *    polling-stop POLICY superset and never licenses folding interrupted
 *    into a failure presentation.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { CSRF_COOKIE_NAME } from "./client.ts";

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function lastCall(): { url: string; init: RequestInit } {
  const calls = fetchMock.mock.calls;
  const last = calls[calls.length - 1];
  if (last === undefined) throw new Error("no fetch call recorded");
  return { url: String(last[0]), init: (last[1] ?? {}) as RequestInit };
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

describe("operations observation face (single source, naslo-jj21)", () => {
  it("versions.ts does not re-export the operations read face", async () => {
    const versions = await import("./versions.ts");
    expect("getOperation" in versions).toBe(false);
    expect("operationSettled" in versions).toBe(false);
    expect("OPERATION_PATH" in versions).toBe(false);
    const operations = await import("./operations.ts");
    expect(typeof operations.getOperation).toBe("function");
    expect(typeof operations.operationSettled).toBe("function");
  });

  it("GETs /api/v1/operations/{uid} percent-encoded (moved from versions.test.ts, naslo-jj21)", async () => {
    const { OPERATION_PATH, getOperation, operationSettled } = await import("./operations.ts");
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, {
        uid: "op-1",
        kind: "protection.restore.run",
        target: "bpt-1",
        state: "succeeded",
        danger: "NORMAL",
        confirm: "NOT_REQUIRED",
        progressDone: 1,
        progressTotal: 1,
      }),
    );
    const op = await getOperation("op-1");
    const { url } = lastCall();
    expect(OPERATION_PATH).toBe("/api/v1/operations/{uid}");
    expect(url).toBe("/api/v1/operations/op-1");
    expect(operationSettled(op)).toBe(true);
  });

  it("running is not settled; failed is", async () => {
    const { operationSettled } = await import("./operations.ts");
    const base = {
      uid: "op-1", kind: "protection.restore.run", target: "bpt-1",
      danger: "NORMAL", confirm: "NOT_REQUIRED",
    };
    expect(operationSettled({ ...base, state: "running" })).toBe(false);
    expect(operationSettled({ ...base, state: "queued" })).toBe(false);
    expect(operationSettled({ ...base, state: "failed" })).toBe(true);
    expect(operationSettled({ ...base, state: "interrupted" })).toBe(true);
  });

  it("operationTerminal mirrors the backend Terminal() word set verbatim; interrupted is NOT terminal (naslo-y5fm)", async () => {
    const { operationTerminal } = await import("./operations.ts");
    // Wire-pin: internal/operation/state.go Terminal() = succeeded/failed/
    // cancelled. interrupted stays non-terminal (domain settle / explicit
    // abandon can still move it); queued/running obviously not.
    const words: Record<string, boolean> = {
      succeeded: true,
      failed: true,
      cancelled: true,
      interrupted: false,
      queued: false,
      running: false,
    };
    for (const [state, want] of Object.entries(words)) {
      expect(operationTerminal({ state }), state).toBe(want);
    }
  });
});
