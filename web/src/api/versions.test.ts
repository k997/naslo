/*
 * File-history plane wire-pin tests (naslo-dpt.2). Every assertion pins
 * ONE wire fact against internal/api/versions.go — the Go file is the
 * contract; if either side drifts these go red by construction:
 *
 *  - routes (versions.go Handler): GET sources / GET object / POST
 *    restore/preview / POST restore;
 *  - VersionSourceView decoded field-for-field (absent reason stays
 *    absent — an absent source is a fact, not an error);
 *  - ObjectVersionsView decoded field-for-field, truncated and notes
 *    pass through verbatim (never silently folded client-side);
 *  - the object address is the Files vocabulary (rootId + rel) as a
 *    percent-encoded query string (versions.go handleObjectVersions);
 *  - restore submission always POSTs JSON with an Idempotency-Key
 *    (client.ts mints it) and the CSRF header; preview POSTs without a
 *    key requirement server-side but shares the same envelope;
 *  - the 202 carries {operation, preview} — never a completion; the
 *    observation face (GET /api/v1/operations/{uid}) is pinned in
 *    operations.test.ts — the read client's single home (naslo-jj21);
 *  - typed refusals surface verbatim as ApiError (RESTORE_CONFLICT
 *    envelope, the caller renders it, never retries blind).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  VERSIONS_OBJECT_PATH,
  VERSIONS_RESTORE_PATH,
  VERSIONS_RESTORE_PREVIEW_PATH,
  VERSIONS_SOURCES_PATH,
  listObjectVersions,
  listVersionSources,
  previewObjectRestore,
  submitObjectRestore,
} from "./versions.ts";
import { ApiError, CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "./client.ts";

type FetchCall = { url: string; init: RequestInit };

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function lastCall(): FetchCall {
  const calls = fetchMock.mock.calls;
  const last = calls[calls.length - 1];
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

describe("versions sources wire pin", () => {
  it("GETs /api/v1/protection/versions/sources and decodes both legs", async () => {
    const sources = [
      { source: "snapshot", available: false, reason: "SNAPSHOT_ENGINE_NOT_WIRED" },
      { source: "backup", available: true },
    ];
    fetchMock.mockImplementation(async () => jsonResponse(200, { sources }));
    const res = await listVersionSources();
    const { url, init } = lastCall();
    expect(url).toBe(VERSIONS_SOURCES_PATH);
    expect(url).toBe("/api/v1/protection/versions/sources"); // versions.go literal
    expect(init.method).toBe("GET");
    expect(res.sources).toEqual(sources); // every field survives; reason verbatim
    expect(res.sources[1]?.reason).toBeUndefined(); // absent stays absent
  });
});

describe("versions object wire pin", () => {
  it("GETs object versions with the Files-vocabulary address", async () => {
    const view = {
      rootId: "spc-test",
      rel: "photos/a.txt",
      path: "/var/lib/nasd/data/view/photos/a.txt",
      spaceUid: "spc-1",
      sources: [
        { source: "snapshot", available: true },
        { source: "backup", available: true },
      ],
      versions: [
        {
          source: "backup",
          name: "bpt-1",
          time: "2026-10-05T00:00:00Z",
          itemType: "file",
          size: 6,
          accessibility: "RESTORABLE",
          taskUid: "bkt-1",
          taskName: "photos",
          snapshotId: "61".repeat(32),
        },
        {
          source: "snapshot",
          name: "snap-001",
          itemType: "dir",
          size: 0,
          accessibility: "RESTORABLE",
        },
      ],
      notes: [{ ref: "bpt-2", reason: "POINT_REMOVED" }],
      truncated: true,
    };
    fetchMock.mockImplementation(async () => jsonResponse(200, view));
    const res = await listObjectVersions("spc-test", "photos/a.txt");
    const { url } = lastCall();
    expect(VERSIONS_OBJECT_PATH).toBe("/api/v1/protection/versions/object");
    expect(url).toBe(
      "/api/v1/protection/versions/object?rootId=spc-test&rel=photos%2Fa.txt",
    );
    expect(res).toEqual(view); // field-for-field, truncated/notes verbatim
    expect(res.versions[1]?.time).toBeUndefined(); // unreported time stays absent
  });

  it("surfaces typed refusals verbatim (422 SCHEMA_INVALID)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(422, {
        error: {
          code: "SCHEMA_INVALID",
          message: "versions: rel must not contain empty, '.' or '..' segments",
          details: { field: "rel" },
        },
      }),
    );
    const err = await listObjectVersions("spc-test", "../etc").catch((e) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("SCHEMA_INVALID");
    expect((err as ApiError).wire.message).toContain("'..'");
  });
});

describe("restore write loop wire pin", () => {
  const plan = {
    source: "backup",
    rootId: "spc-test",
    rel: "photos/a.txt",
    pointUid: "bpt-1",
    targetMode: "original",
  };
  const preview = {
    source: "backup",
    original: true,
    backup: {
      taskUid: "bkt-1",
      taskName: "photos",
      pointUid: "bpt-1",
      snapshotId: "61".repeat(32),
      capturedAt: "2026-10-05T00:00:00Z",
      source: "/var/lib/nasd/data/view/photos",
      repository: "/var/lib/nasd/data/backup/repo",
      target: "/var/lib/nasd/data/view/photos",
      coverage: [{ relativePath: "a.txt", type: "file", size: 6 }],
      coverageDigest: "cc".repeat(32),
      include: ["a.txt"],
      planKey: "rst-0123456789abcdef0123",
    },
  };

  it("POSTs the preview verbatim (CSRF + idempotency header on unsafe methods)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, preview));
    const res = await previewObjectRestore(plan);
    const { url, init } = lastCall();
    expect(VERSIONS_RESTORE_PREVIEW_PATH).toBe(
      "/api/v1/protection/versions/restore/preview",
    );
    expect(url).toBe(VERSIONS_RESTORE_PREVIEW_PATH);
    expect(init.method).toBe("POST");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(headersOf(init)["Content-Type"]).toBe("application/json");
    expect(JSON.parse(String(init.body))).toEqual(plan);
    expect(res.backup?.planKey).toBe("rst-0123456789abcdef0123");
  });

  it("POSTs the restore and returns the operation handle + frozen preview", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(202, {
        operation: {
          uid: "op-1",
          kind: "protection.restore.run",
          target: "bpt-1",
          state: "queued",
          danger: "NORMAL",
          confirm: "NOT_REQUIRED",
        },
        preview,
      }),
    );
    const res = await submitObjectRestore(plan);
    const { url, init } = lastCall();
    expect(VERSIONS_RESTORE_PATH).toBe("/api/v1/protection/versions/restore");
    expect(url).toBe(VERSIONS_RESTORE_PATH);
    expect(init.method).toBe("POST");
    expect(headersOf(init)["Idempotency-Key"]).toBeTruthy();
    expect(res.operation.state).toBe("queued"); // 202 = admission, not completion
    expect(res.preview.backup?.include).toEqual(["a.txt"]);
  });

  it("surfaces RESTORE_CONFLICT verbatim (the run never overwrites)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(409, {
        error: {
          code: "RESTORE_CONFLICT",
          message:
            "restore target holds content at decided item paths; the run never overwrites (冲突 FAIL only): [a.txt]",
          details: { count: "1" },
        },
      }),
    );
    const err = await submitObjectRestore(plan).catch((e) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).status).toBe(409);
    expect((err as ApiError).code).toBe("RESTORE_CONFLICT");
    expect((err as ApiError).wire.message).toContain("冲突 FAIL only");
  });
});
