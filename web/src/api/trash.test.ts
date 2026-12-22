/*
 * Trash wire-pin tests (naslo-5ms8). Every assertion pins ONE wire fact
 * against internal/api/trash.go (the Go file is the contract; if either
 * side drifts these go red by construction):
 *
 *  - route literals under /api/v1/files/trash;
 *  - the entries listing is a plain GET (session cookie only);
 *  - submit posts {folderUid,rootId,path} VERBATIM (the server
 *    strict-decodes; an invented field is a 422);
 *  - restore addresses the uid in the path (no body);
 *  - purge POSTs an EMPTY body (the decision set is frozen server-side;
 *    the client cannot narrow it) and carries the auto Idempotency-Key
 *    (client.ts unsafe contract; the face refuses its absence with 428);
 *  - confirm addresses the operation uid; a typed refusal passes through
 *    verbatim and is never retried here.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  TRASH_ENTRIES_PATH,
  TRASH_FOLDERS_PATH,
  TRASH_PURGE_CONFIRM_PATH,
  TRASH_PURGE_PATH,
  TRASH_RESTORE_PATH,
  TRASH_SUBMIT_PATH,
  TRASH_BATCH_PATH,
  confirmTrashPurge,
  listTrashEntries,
  listTrashFolders,
  restoreTrashEntry,
  submitToTrash,
  submitTrashBatch,
  submitTrashPurge,
} from "./trash.ts";
import { ApiError, CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "./client.ts";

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
  document.cookie = `${CSRF_COOKIE_NAME}=test-csrf-token`;
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("GET /api/v1/files/trash/entries", () => {
  it("GETs the listing and decodes the entries projection", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        entries: [
          {
            uid: "tr-1", folderUid: "sfd-1", rootId: "spc-1", principal: "usr-1",
            originRel: "docs/a.txt", state: "ACTIVE",
            deletedAt: "2026-10-25T10:00:00Z", retentionUntil: "2026-11-24T10:00:00Z",
          },
        ],
      }),
    );
    const res = await listTrashEntries();
    expect(fetchMock.mock.calls[0]?.[0]).toBe(TRASH_ENTRIES_PATH);
    expect((fetchMock.mock.calls[0]?.[1] as RequestInit).method).toBe("GET");
    expect(res.entries).toHaveLength(1);
    expect(res.entries[0]?.uid).toBe("tr-1");
    expect(res.entries[0]?.state).toBe("ACTIVE");
  });
});

describe("GET /api/v1/files/trash/folders (naslo-atbqu resolution face)", () => {
  it("GETs the covering enumeration with the rootId query parameter and decodes the FolderView projection", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        folders: [
          {
            uid: "shf-1", rootUid: "spc-1", name: "docs", path: "docs",
            readOnly: false, protocolHidden: false, uiHidden: false,
            entityVersion: 3,
            createdAt: "2026-10-05T08:00:00.000000000Z",
            updatedAt: "2026-10-05T09:00:00.000000000Z",
          },
        ],
      }),
    );
    const res = await listTrashFolders("spc-1");
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(`${TRASH_FOLDERS_PATH}?rootId=${encodeURIComponent("spc-1")}`);
    expect(init.method).toBe("GET");
    expect(res.folders).toHaveLength(1);
    expect(res.folders[0]?.uid).toBe("shf-1");
    expect(res.folders[0]?.path).toBe("docs");
    expect(res.folders[0]?.rootUid).toBe("spc-1");
  });

  it("passes the unauthorized-space refusal through verbatim without retrying", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(403, {
        error: {
          code: "PERMISSION_DENIED",
          message: "principal usr-1 holds no storage grant covering space spc-1",
        },
      }),
    );
    const err = await listTrashFolders("spc-1").catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("PERMISSION_DENIED");
    expect(fetchMock).toHaveBeenCalledTimes(1); // no blind retry
  });
});

describe("POST /api/v1/files/trash/submit", () => {
  it("posts the three addressing fields verbatim with the CSRF header", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        uid: "tr-new", folderUid: "sfd-1", rootId: "spc-1", principal: "usr-1",
        originRel: "docs/a.txt", state: "ACTIVE",
      }),
    );
    const entry = await submitToTrash({ folderUid: "sfd-1", rootId: "spc-1", path: "docs/a.txt" });
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(TRASH_SUBMIT_PATH);
    expect(init.method).toBe("POST");
    expect((init.headers as Record<string, string>)[CSRF_HEADER_NAME]).toBe("test-csrf-token");
    expect(JSON.parse(String(init.body))).toEqual({
      folderUid: "sfd-1",
      rootId: "spc-1",
      path: "docs/a.txt",
    });
    expect(entry.uid).toBe("tr-new");
    expect(entry.state).toBe("ACTIVE");
  });

  it("passes the TRASH_DISABLED refusal through verbatim without retrying", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(409, {
        error: {
          code: "TRASH_DISABLED",
          message: "trash: the shared folder does not have the trash enabled",
          details: ["folderUid:sfd-1"],
        },
      }),
    );
    const err = await submitToTrash({ folderUid: "sfd-1", rootId: "spc-1", path: "a" }).catch(
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("TRASH_DISABLED");
    expect(fetchMock).toHaveBeenCalledTimes(1); // no blind retry
  });
});

describe("POST /api/v1/files/trash/{uid}/restore", () => {
  it("addresses the uid in the path with an empty body", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { uid: "tr-1", folderUid: "sfd-1", rootId: "spc-1", principal: "usr-1", originRel: "docs/a.txt", state: "RESTORED" }),
    );
    const entry = await restoreTrashEntry("tr-1");
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe("/api/v1/files/trash/tr-1/restore");
    expect(url).toContain(TRASH_RESTORE_PATH.replace("{uid}", "tr-1"));
    expect(init.method).toBe("POST");
    expect(init.body).toBeUndefined();
    expect(entry.state).toBe("RESTORED");
  });
});

describe("POST /api/v1/files/trash/purge (two-phase, admin)", () => {
  it("submits an EMPTY body (server-frozen decision set) and rides the Idempotency-Key", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(202, {
        uid: "op-1", kind: "files.trash.purge", target: "op-1",
        state: "queued", danger: "DANGEROUS", confirm: "PENDING",
      }),
    );
    const purge = await submitTrashPurge();
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(TRASH_PURGE_PATH);
    expect(init.method).toBe("POST");
    expect(JSON.parse(String(init.body))).toEqual({});
    expect((init.headers as Record<string, string>)["Idempotency-Key"]).toBeTruthy();
    expect(purge.state).toBe("queued");
    expect(purge.confirm).toBe("PENDING");
  });

  it("confirms by operation uid and passes typed refusals through verbatim", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        uid: "op-1", kind: "files.trash.purge", target: "op-1",
        state: "queued", danger: "DANGEROUS", confirm: "CONFIRMED",
      }),
    );
    const purge = await confirmTrashPurge("op-1");
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(TRASH_PURGE_CONFIRM_PATH.replace("{uid}", "op-1"));
    expect(init.method).toBe("POST");
    expect(purge.confirm).toBe("CONFIRMED");

    fetchMock.mockResolvedValueOnce(
      jsonResponse(409, {
        error: { code: "TRASH_DRIFT", message: "trash: the frozen decision set drifted" },
      }),
    );
    const err = await confirmTrashPurge("op-1").catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("TRASH_DRIFT");
  });
});

describe("POST /api/v1/files/trash/batch (naslo-7wqby)", () => {
  it("posts the addressing fields and per-item paths verbatim with the Idempotency-Key header", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(202, {
        uid: "op-batch", kind: "files.trash.batch", target: "files/trash/batch",
        state: "queued", danger: "NORMAL", confirm: "NOT_REQUIRED",
      }),
    );
    const view = await submitTrashBatch(
      { folderUid: "sfd-1", rootId: "spc-1", items: [{ path: "docs/a.txt" }, { path: "docs/sub" }] },
      { idempotencyKey: "idem-batch-1" },
    );
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(TRASH_BATCH_PATH);
    expect(init.method).toBe("POST");
    expect((init.headers as Record<string, string>)[CSRF_HEADER_NAME]).toBe("test-csrf-token");
    expect((init.headers as Record<string, string>)["Idempotency-Key"]).toBe("idem-batch-1");
    expect(JSON.parse(String(init.body))).toEqual({
      folderUid: "sfd-1",
      rootId: "spc-1",
      items: [{ path: "docs/a.txt" }, { path: "docs/sub" }],
    });
    expect(view.uid).toBe("op-batch");
    expect(view.kind).toBe("files.trash.batch");
    expect(view.danger).toBe("NORMAL");
    expect(view.confirm).toBe("NOT_REQUIRED");
  });

  it("passes the domain-typed refusal through verbatim without retrying", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(409, {
        error: {
          code: "TRASH_DISABLED",
          message: "trash: the shared folder does not have the trash enabled",
        },
      }),
    );
    const err = await submitTrashBatch(
      { folderUid: "sfd-1", rootId: "spc-1", items: [{ path: "a" }] },
      { idempotencyKey: "idem-batch-2" },
    ).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("TRASH_DISABLED");
    expect(fetchMock).toHaveBeenCalledTimes(1); // no blind retry
  });
});
