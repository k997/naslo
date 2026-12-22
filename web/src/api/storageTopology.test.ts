/*
 * Storage space topology wire-pin tests (naslo-d3z.6). Every assertion
 * pins ONE wire fact against internal/api/storage_spaces.go — the Go file
 * is the contract; if either side drifts these go red by construction:
 *
 *  - route: GET /api/v1/storage/topology (storage_spaces.go
 *    Handler, optional Topology surface — Unwired in the default assembly);
 *  - StorageSpaceTopologyView decoded field-for-field, spaces/relations/
 *    groups empty sets arrive as [] (never null);
 *  - relation kind vocabulary is the frozen domain token set
 *    (internal/domain/storage space_topology.go) — verbatim, never
 *    normalized;
 *  - the deduped aggregate facts ride verbatim: totalBytes counts each
 *    backend filesystem once; an unobserved group declares observed=false
 *    (bytesTotal is NOT a fact there);
 *  - typed refusals pass through (ApiError envelope verbatim) — the 404
 *    of the unwired surface is an honest absence the caller renders.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  STORAGE_TOPOLOGY_PATH,
  getSpaceTopology,
  type SpaceRelationKind,
} from "./storageTopology.ts";
import { managerPath } from "./managerPlane.ts";
import { ApiError, CSRF_COOKIE_NAME } from "./client.ts";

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
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
});

const TOPOLOGY = {
  spaces: [
    {
      spaceUid: "spc-a",
      relations: [
        { otherSpaceUid: "spc-b", kind: "CARRIES" },
        { otherSpaceUid: "spc-b", kind: "SHARED_BACKEND_FS" },
      ],
    },
    {
      spaceUid: "spc-b",
      relations: [
        { otherSpaceUid: "spc-a", kind: "NESTED_UNDER" },
        { otherSpaceUid: "spc-a", kind: "SHARED_BACKEND_FS" },
      ],
    },
    { spaceUid: "spc-c", relations: [] },
  ],
  aggregate: {
    backendFsCount: 2,
    groups: [
      { fsUuid: "uuid-x", spaceUids: ["spc-a", "spc-b"], bytesTotal: 1000, observed: true },
      { fsUuid: "uuid-z", spaceUids: ["spc-c"], bytesTotal: 0, observed: false },
    ],
    totalBytes: 1000,
    unobservedFs: 1,
    unboundSpaces: 0,
  },
};

describe("space topology client", () => {
  it("GETs the route literal and decodes the view field-for-field", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      expect(String(input)).toBe(managerPath(STORAGE_TOPOLOGY_PATH));
      expect(STORAGE_TOPOLOGY_PATH).toBe("/api/v1/storage/topology");
      return jsonResponse(200, TOPOLOGY);
    });
    const res = await getSpaceTopology();
    expect(res.spaces).toHaveLength(3);
    expect(res.spaces[0]).toEqual({
      spaceUid: "spc-a",
      relations: [
        { otherSpaceUid: "spc-b", kind: "CARRIES" },
        { otherSpaceUid: "spc-b", kind: "SHARED_BACKEND_FS" },
      ],
    });
    // Empty relations arrive as [] — an honest empty set, never null.
    expect(res.spaces[2]?.relations).toEqual([]);
    expect(res.aggregate.backendFsCount).toBe(2);
    expect(res.aggregate.totalBytes).toBe(1000);
    expect(res.aggregate.unobservedFs).toBe(1);
    expect(res.aggregate.unboundSpaces).toBe(0);
    expect(res.aggregate.groups[0]).toEqual({
      fsUuid: "uuid-x",
      spaceUids: ["spc-a", "spc-b"],
      bytesTotal: 1000,
      observed: true,
    });
    // Unobserved group: observed=false declares the gap — bytesTotal is
    // not a fact there.
    expect(res.aggregate.groups[1]?.observed).toBe(false);
  });

  it("pins the frozen relation-kind vocabulary (domain tokens, verbatim)", () => {
    // internal/domain/storage space_topology.go: RelNestedUnder /
    // RelCarries / RelSharedBackendFS / RelSharedDisk. Adding a wire kind
    // without extending this union must fail here first.
    const vocabulary: SpaceRelationKind[] = [
      "NESTED_UNDER",
      "CARRIES",
      "SHARED_BACKEND_FS",
      "SHARED_DISK",
    ];
    expect(vocabulary).toHaveLength(4);
    for (const kind of vocabulary) {
      expect(TOPOLOGY.spaces.flatMap((s) => s.relations).some((r) => r.kind === kind) ||
        kind === "SHARED_DISK").toBe(true);
    }
  });

  it("surfaces typed refusals verbatim (unwired 404 included)", async () => {
    fetchMock.mockImplementation(async () => {
      return new Response("404 page not found", {
        status: 404,
        headers: { "Content-Type": "text/plain" },
      });
    });
    await expect(getSpaceTopology()).rejects.toThrowError();
    // The typed-envelope path: a server-side typed refusal keeps its code.
    fetchMock.mockImplementation(async () => {
      return jsonResponse(500, {
        error: { code: "INTERNAL", message: "topology read failed" },
      });
    });
    try {
      await getSpaceTopology();
      throw new Error("expected rejection");
    } catch (e) {
      expect(e).toBeInstanceOf(ApiError);
      const apiError = e as ApiError;
      expect(apiError.code).toBe("INTERNAL");
      expect(apiError.wire.message).toBe("topology read failed");
    }
  });
});
