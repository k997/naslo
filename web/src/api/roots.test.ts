/*
 * Roots wire-pin tests (naslo-rmmf, GAP-02). Every assertion pins ONE
 * wire fact against internal/api/roots.go and internal/api/folders.go
 * (those Go files are the contract; if either side drifts these go red
 * by construction):
 *
 *  - route literals under /api/v1/roots (the Core write surface the
 *    Manager plane's UNSUPPORTED refusals point at);
 *  - register posts {name,path} VERBATIM and answers 201 with the root;
 *  - folder create posts the product bits (readOnly + the two INDEPENDENT
 *    hidden dimensions) — an invented field is a 422 server-side;
 *  - folder update is a PUT carrying If-Match: <entityVersion> (the
 *    optimistic-concurrency baseline), and a stale version surfaces
 *    RESOURCE_VERSION_CONFLICT verbatim (never retried here);
 *  - folder delete is a DELETE carrying the same If-Match header;
 *  - grant posts {subject} (upsert server-side); revoke addresses the
 *    subject in the path with no body.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  FOLDER_GRANTS_PATH,
  FOLDER_GRANT_PATH,
  ROOT_FOLDERS_PATH,
  ROOT_FOLDER_PATH,
  ROOT_GRANTS_PATH,
  ROOT_GRANT_PATH,
  ROOT_PATH,
  ROOTS_PATH,
  clearFolderGrant,
  createRootFolder,
  deleteRootFolder,
  deregisterRoot,
  grantRoot,
  listFolderGrants,
  listRootFolders,
  listRootGrants,
  listRoots,
  registerRoot,
  revokeRoot,
  setFolderGrant,
  updateRootFolder,
} from "./roots.ts";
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

describe("GET /api/v1/roots", () => {
  it("GETs the registry and decodes the root projection", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        roots: [
          {
            uid: "spc-1", name: "vault", path: "/data/vault", provider: "fslocal",
            status: "Managed", availability: "Available", createdAt: "2026-10-26T09:00:00Z",
          },
        ],
      }),
    );
    const res = await listRoots();
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(ROOTS_PATH);
    expect(init.method).toBe("GET");
    expect(res.roots).toHaveLength(1);
    expect(res.roots[0]?.uid).toBe("spc-1");
    expect(res.roots[0]?.provider).toBe("fslocal");
  });
});

describe("POST /api/v1/roots", () => {
  it("posts {name,path} verbatim with the CSRF header and decodes the 201", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(201, {
        uid: "spc-new", name: "docs", path: "/data/docs", provider: "fslocal",
        status: "Managed", availability: "Unknown", createdAt: "2026-10-26T09:00:00Z",
      }),
    );
    const root = await registerRoot({ name: "docs", path: "/data/docs" });
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(ROOTS_PATH);
    expect(init.method).toBe("POST");
    expect((init.headers as Record<string, string>)[CSRF_HEADER_NAME]).toBe("test-csrf-token");
    expect(JSON.parse(String(init.body))).toEqual({ name: "docs", path: "/data/docs" });
    expect(root.uid).toBe("spc-new");
    expect(root.status).toBe("Managed");
  });

  it("passes the duplicate-registration refusal through verbatim", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(409, {
        error: {
          code: "ALREADY_EXISTS",
          message: "roots: path /data/docs is already registered as docs (spc-1)",
        },
      }),
    );
    await expect(registerRoot({ name: "docs", path: "/data/docs" })).rejects.toBeInstanceOf(ApiError);
  });
});

describe("DELETE /api/v1/roots/{uid}", () => {
  it("addresses the uid in the path and resolves on 204", async () => {
    fetchMock.mockResolvedValueOnce(new Response(null, { status: 204 }));
    await deregisterRoot("spc-1");
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(ROOT_PATH.replace("{uid}", "spc-1"));
    expect(init.method).toBe("DELETE");
  });

  it("passes the DEPENDENCY_BLOCKED refusal (remaining references) through verbatim", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(409, {
        error: {
          code: "DEPENDENCY_BLOCKED",
          message: "roots: space spc-1 still carries active references; clear them before deregistering",
        },
      }),
    );
    await expect(deregisterRoot("spc-1")).rejects.toBeInstanceOf(ApiError);
  });
});

describe("folders over /api/v1/roots/{uid}/folders", () => {
  const folder = {
    uid: "shf-1", rootUid: "spc-1", name: "Documents", path: "documents",
    readOnly: true, protocolHidden: false, uiHidden: false,
    entityVersion: 4, createdAt: "2026-10-26T09:00:00Z", updatedAt: "2026-10-26T09:00:00Z",
  };

  it("GETs the listing and decodes the folder projection", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, { folders: [folder] }));
    const res = await listRootFolders("spc-1");
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(ROOT_FOLDERS_PATH.replace("{uid}", "spc-1"));
    expect(init.method).toBe("GET");
    expect(res.folders[0]?.uid).toBe("shf-1");
    expect(res.folders[0]?.entityVersion).toBe(4);
  });

  it("creates with the product bits riding the body verbatim (201)", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(201, folder));
    const created = await createRootFolder("spc-1", {
      name: "Documents", path: "documents", readOnly: true, protocolHidden: false, uiHidden: false,
    });
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(ROOT_FOLDERS_PATH.replace("{uid}", "spc-1"));
    expect(init.method).toBe("POST");
    expect(JSON.parse(String(init.body))).toEqual({
      name: "Documents", path: "documents", readOnly: true, protocolHidden: false, uiHidden: false,
    });
    expect(created.uid).toBe("shf-1");
  });

  it("PUTs the full replacement carrying If-Match: <entityVersion> (200)", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, { ...folder, name: "Docs", entityVersion: 5 }));
    const updated = await updateRootFolder(
      "spc-1", "shf-1",
      { name: "Docs", path: "documents", readOnly: true, protocolHidden: false, uiHidden: true },
      4,
    );
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(ROOT_FOLDER_PATH.replace("{uid}", "spc-1").replace("{folderUid}", "shf-1"));
    expect(init.method).toBe("PUT");
    expect((init.headers as Record<string, string>)["If-Match"]).toBe("4");
    expect(JSON.parse(String(init.body)).uiHidden).toBe(true);
    expect(updated.entityVersion).toBe(5);
  });

  it("DELETEs carrying If-Match: <entityVersion> and resolves on 204", async () => {
    fetchMock.mockResolvedValueOnce(new Response(null, { status: 204 }));
    await deleteRootFolder("spc-1", "shf-1", 4);
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(ROOT_FOLDER_PATH.replace("{uid}", "spc-1").replace("{folderUid}", "shf-1"));
    expect(init.method).toBe("DELETE");
    expect((init.headers as Record<string, string>)["If-Match"]).toBe("4");
  });

  it("passes the RESOURCE_VERSION_CONFLICT refusal through verbatim without retrying", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(409, {
        error: {
          code: "RESOURCE_VERSION_CONFLICT",
          message: "folders: the folder changed since it was read; re-read and retry",
        },
      }),
    );
    await expect(updateRootFolder(
      "spc-1", "shf-1",
      { name: "Docs", path: "documents", readOnly: false, protocolHidden: false, uiHidden: false },
      3,
    )).rejects.toMatchObject({ code: "RESOURCE_VERSION_CONFLICT" });
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });
});

describe("grants over /api/v1/roots/{uid}/grants", () => {
  it("GETs the grants and decodes the projection", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        grants: [
          { uid: "spc-1", subject: "usr-alice", createdAt: "2026-10-26T09:00:00Z", updatedAt: "2026-10-26T09:00:00Z" },
        ],
        inherited: [
          {
            subject: "usr-bob", sourceSpaceUid: "spc-parent",
            sourceSpaceName: "parent", sourceSpacePath: "/data",
          },
        ],
      }),
    );
    const res = await listRootGrants("spc-1");
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(ROOT_GRANTS_PATH.replace("{uid}", "spc-1"));
    expect(init.method).toBe("GET");
    expect(res.grants[0]?.subject).toBe("usr-alice");
    expect(res.inherited[0]?.sourceSpacePath).toBe("/data");
  });

  it("grants by posting {subject} verbatim (201 upsert row)", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(201, {
        uid: "spc-1", subject: "usr-bob", createdAt: "2026-10-26T09:00:00Z", updatedAt: "2026-10-26T09:00:00Z",
      }),
    );
    const grant = await grantRoot("spc-1", "usr-bob");
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(ROOT_GRANTS_PATH.replace("{uid}", "spc-1"));
    expect(init.method).toBe("POST");
    expect((init.headers as Record<string, string>)[CSRF_HEADER_NAME]).toBe("test-csrf-token");
    expect(JSON.parse(String(init.body))).toEqual({ subject: "usr-bob" });
    expect(grant.subject).toBe("usr-bob");
  });

  it("revokes by addressing the subject in the path with no body (204)", async () => {
    fetchMock.mockResolvedValueOnce(new Response(null, { status: 204 }));
    await revokeRoot("spc-1", "usr-bob");
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(ROOT_GRANT_PATH.replace("{uid}", "spc-1").replace("{subject}", "usr-bob"));
    expect(init.method).toBe("DELETE");
    expect(init.body).toBeUndefined();
  });

  it("passes the unknown-principal refusal through verbatim", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(404, {
        error: {
          code: "NOT_FOUND",
          message: "storage: the granted principal does not exist",
        },
      }),
    );
    await expect(grantRoot("spc-1", "usr-ghost")).rejects.toMatchObject({ code: "NOT_FOUND" });
  });
});


// naslo-0fohz folder-level grants: the wire contract is the ticket's
// pinned shape — POST/DELETE
// /api/v1/roots/{uid}/folders/{folderUID}/grants[/{subject}], body
// {subject, access: RW|RO} (NO DENY; absence = no access), the 201 row is
// the write's own read-back, and the group colon escapes to %3A in the
// DELETE path subject (the same discipline as the space family).
describe("folder grants over /api/v1/roots/{uid}/folders/{folderUid}/grants", () => {
  it("GETs the folder's grant rows and decodes the projection", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, {
      grants: [{
        uid: "fgr-1", folderUid: "shf-1", subject: "usr-bob", access: "RO",
        createdAt: "2026-11-12T00:00:00Z", updatedAt: "2026-11-12T00:00:00Z",
      }],
    }));
    const view = await listFolderGrants("spc-1", "shf-1");
    const [url] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(
      FOLDER_GRANTS_PATH.replace("{uid}", "spc-1").replace("{folderUid}", "shf-1"),
    );
    expect(view.grants).toHaveLength(1);
    expect(view.grants[0]).toMatchObject({ subject: "usr-bob", access: "RO", folderUid: "shf-1" });
  });

  it("sets one subject's access by posting {subject, access} verbatim (201 upsert row)", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(201, {
      uid: "fgr-2", folderUid: "shf-1", subject: "group:media", access: "RW",
      createdAt: "2026-11-12T00:00:00Z", updatedAt: "2026-11-12T00:00:00Z",
    }));
    const row = await setFolderGrant("spc-1", "shf-1", { subject: "group:media", access: "RW" });
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(
      FOLDER_GRANTS_PATH.replace("{uid}", "spc-1").replace("{folderUid}", "shf-1"),
    );
    expect(init.method).toBe("POST");
    expect((init.headers as Record<string, string>)[CSRF_HEADER_NAME]).toBe("test-csrf-token");
    expect(JSON.parse(String(init.body))).toEqual({ subject: "group:media", access: "RW" });
    expect(row).toMatchObject({ subject: "group:media", access: "RW" });
  });

  it("clears the override by addressing the subject in the path with no body (204) — the colon escapes to %3A", async () => {
    fetchMock.mockResolvedValueOnce(new Response(null, { status: 204 }));
    await clearFolderGrant("spc-1", "shf-1", "group:media");
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(
      FOLDER_GRANT_PATH
        .replace("{uid}", "spc-1")
        .replace("{folderUid}", "shf-1")
        .replace("{subject}", "group%3Amedia"),
    );
    expect(init.method).toBe("DELETE");
    expect(init.body).toBeUndefined();
  });

  it("passes the unknown-row refusal through verbatim (never a silent clear)", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(404, {
        error: { code: "NOT_FOUND", message: "folder grant row not found" },
      }),
    );
    await expect(clearFolderGrant("spc-1", "shf-1", "usr-ghost")).rejects.toMatchObject({
      code: "NOT_FOUND",
    });
  });
});
