/*
 * Dupefind client wire pins (naslo-z5cpk): route literals, the submit
 * body shape, keyset query strings, and envelope passthrough. The Go face
 * (internal/api/dupefind.go) is the single source of truth — these pins
 * go red by construction if either side drifts. Expected copy and error
 * words assert VERBATIM (product data / server envelopes are never
 * localized).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  DUPEFIND_GROUPS_PATH,
  DUPEFIND_MEMBERS_PATH,
  DUPEFIND_ROOTS_PATH,
  DUPEFIND_SCAN_KIND,
  DUPEFIND_SCANS_PATH,
  dupefindResultOf,
  listDupefindRoots,
  listDupefindScanGroups,
  listDupefindScanMembers,
  submitDupefindScan,
  type DupefindScanView,
} from "./dupefind.ts";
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

describe("dupefind client route pins", () => {
  it("pins the route literals verbatim", () => {
    expect(DUPEFIND_SCANS_PATH).toBe("/api/v1/files/dupefind/scans");
    expect(DUPEFIND_GROUPS_PATH).toBe("/api/v1/files/dupefind/scans/{uid}/groups");
    expect(DUPEFIND_MEMBERS_PATH).toBe("/api/v1/files/dupefind/scans/{uid}/groups/{seq}/members");
    expect(DUPEFIND_ROOTS_PATH).toBe("/api/v1/files/dupefind/roots");
    expect(DUPEFIND_SCAN_KIND).toBe("files.dupefind.scan");
  });

  it("POST scans sends {rootIds, budget?} and answers the operation row", async () => {
    const row = {
      uid: "op-1", kind: "files.dupefind.scan", target: "files.dupefind/scan",
      state: "queued", danger: "NORMAL", confirm: "NOT_REQUIRED",
      progressDone: 0, progressTotal: 0, createdAt: "2026-11-17T00:00:00.000Z",
      updatedAt: "2026-11-17T00:00:00.000Z",
    };
    fetchMock.mockResolvedValueOnce(jsonResponse(202, row));
    const view = await submitDupefindScan({ rootIds: ["spc-a", "spc-b"], budget: { maxFiles: 100 } });
    expect(view.uid).toBe("op-1");
    const call = fetchMock.mock.calls[0];
    expect(String(call?.[0])).toBe("/api/v1/files/dupefind/scans");
    expect(call?.[1]?.method).toBe("POST");
    expect(JSON.parse(String(call?.[1]?.body))).toEqual({
      rootIds: ["spc-a", "spc-b"],
      budget: { maxFiles: 100 },
    });
  });

  it("GET groups passes the keyset query and answers the page envelope", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, {
      groups: [{ seq: 3, digest: "ab".repeat(32), size: 4096, count: 2, wastedBytes: 4096, keepSeq: 2 }],
      complete: false,
      nextCursor: "3",
    }));
    const page = await listDupefindScanGroups("op-1", { cursor: "1", limit: 25 });
    expect(String(fetchMock.mock.calls[0]?.[0])).toBe("/api/v1/files/dupefind/scans/op-1/groups?cursor=1&limit=25");
    expect(page.groups[0]?.keepSeq).toBe(2);
    expect(page.nextCursor).toBe("3");
    expect(page.complete).toBe(false);
  });

  it("GET members replaces {uid} and {seq} and passes the keyset query", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, {
      members: [{ seq: 1, rootId: "spc-a", relPath: "docs/a.bin", size: 4096, mtimeNs: 1700000000000000000, ino: 42 }],
      complete: true,
    }));
    const page = await listDupefindScanMembers("op with space", 2, { limit: 10 });
    expect(String(fetchMock.mock.calls[0]?.[0])).toBe(
      "/api/v1/files/dupefind/scans/op%20with%20space/groups/2/members?limit=10",
    );
    expect(page.members[0]?.relPath).toBe("docs/a.bin");
    expect(page.complete).toBe(true);
  });

  it("GET roots answers {roots:[{id,name}]}", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, { roots: [{ id: "spc-a", name: "Storage A" }] }));
    const { roots } = await listDupefindRoots();
    expect(String(fetchMock.mock.calls[0]?.[0])).toBe("/api/v1/files/dupefind/roots");
    expect(roots).toEqual([{ id: "spc-a", name: "Storage A" }]);
  });

  it("typed refusals surface as ApiError with the server envelope verbatim", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(404, {
      error: { code: "NOT_FOUND", message: "files: dupefind scan is not addressable" },
    }));
    const err: unknown = await listDupefindScanGroups("op-foreign", {}).then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    const apiErr = err as ApiError;
    expect(apiErr.code).toBe("NOT_FOUND");
    expect(apiErr.status).toBe(404);
    expect(apiErr.wire.message).toBe("files: dupefind scan is not addressable");
  });
});

describe("dupefind result extraction", () => {
  it("returns undefined while the row carries no result (fact absent, never zero)", () => {
    const op = { state: "running" } as unknown as DupefindScanView;
    expect(dupefindResultOf(op)).toBeUndefined();
  });

  it("extracts the flat summary+counters verbatim from a settled row", () => {
    const op = {
      state: "succeeded",
      result: {
        truncated: true,
        truncatedBy: "maxFiles",
        filesWalked: 2,
        filesSizeClustered: 0,
        filesPartiallyHashed: 0,
        filesFullyHashed: 0,
        skippedNonRegular: 1,
        groupsFound: 0,
        wastedBytes: 0,
      },
  } as unknown as DupefindScanView;
    const result = dupefindResultOf(op);
    expect(result?.truncated).toBe(true);
    expect(result?.truncatedBy).toBe("maxFiles");
    expect(result?.filesWalked).toBe(2);
    expect(result?.skippedNonRegular).toBe(1);
  });
});
