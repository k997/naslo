/*
 * Roots client (naslo-rmmf, GAP-02) — the directory-resource registry and
 * shared-folder fact faces over internal/api/roots.go and
 * internal/api/folders.go (those Go files are the single source of truth;
 * wire-pin tests in roots.test.ts).
 *
 * Why this client exists: the Core /api/v1/roots* family is the ONLY
 * authoritative write surface for storage registration, shared-folder
 * CRUD and storage grants — the Manager plane refuses folder writes with
 * a typed UNSUPPORTED that points here verbatim (internal/managercore/
 * sharingwiring.go), and its grants routes are not mounted in production
 * at all. Before GAP-02 no web client spoke to this surface.
 *
 * Routes (roots.go / folders.go Handlers):
 *
 *   GET    /api/v1/roots                          → {roots: Root[]}
 *   POST   /api/v1/roots                {name,path} → Root (201)
 *   DELETE /api/v1/roots/{uid}                     → 204
 *   GET    /api/v1/roots/{uid}/grants              → {grants: RootGrant[]}
 *   POST   /api/v1/roots/{uid}/grants   {subject}  → RootGrant (201)
 *   DELETE /api/v1/roots/{uid}/grants/{subject}    → 204
 *   GET    /api/v1/roots/{uid}/folders             → {folders: Folder[]}
 *   POST   /api/v1/roots/{uid}/folders             → Folder (201)
 *   PUT    /api/v1/roots/{uid}/folders/{folderUid} → Folder (200, If-Match)
 *   DELETE /api/v1/roots/{uid}/folders/{folderUid} → 204 (If-Match)
 *
 * Semantics pinned from the Go faces (callers must not re-guess them):
 *   - the whole family is admin-gated (session → role → shape, the order
 *     is the semantics); refusals are typed verbatim, never retried;
 *   - registration observes the host directory first (absolute path,
 *     must resolve and be a directory) — NOT_FOUND/SCHEMA_INVALID are
 *     the honest answers, and a duplicate path or directory identity is
 *     ALREADY_EXISTS;
 *   - deregistration is "stop managing": bindings drop, the space row
 *     stays as an External ledger entry; remaining references (grants,
 *     shared folders, sync endpoints, backup sources) block with a typed
 *     DEPENDENCY_BLOCKED list — data on disk is never touched;
 *   - folder create/update carry the product bits (readOnly +
 *     protocolHidden/uiHidden, the two INDEPENDENT hidden dimensions);
 *     update is a FULL replacement (omitted booleans mean false);
 *   - folder delete/update are If-Match optimistic concurrency: read the
 *     folder first, send its entityVersion — a missing header is 428,
 *     a stale version is RESOURCE_VERSION_CONFLICT (render the server's
 *     current version, never blind-retry).
 */
import { request } from "./client.ts";

/** GET/POST route literal (internal/api/roots.go). */
export const ROOTS_PATH = "/api/v1/roots";
/** DELETE route literal (internal/api/roots.go). */
export const ROOT_PATH = "/api/v1/roots/{uid}";
/** GET/POST route literal (internal/api/roots.go). */
export const ROOT_GRANTS_PATH = "/api/v1/roots/{uid}/grants";
/** DELETE route literal (internal/api/roots.go). */
export const ROOT_GRANT_PATH = "/api/v1/roots/{uid}/grants/{subject}";
/** GET/POST route literal (internal/api/folders.go). */
export const ROOT_FOLDERS_PATH = "/api/v1/roots/{uid}/folders";
/** PUT/DELETE route literal (internal/api/folders.go). */
export const ROOT_FOLDER_PATH = "/api/v1/roots/{uid}/folders/{folderUid}";
/** Folder-level grant routes (naslo-0fohz contract: POST/DELETE
 * /api/v1/roots/{uid}/folders/{folderUID}/grants[/{subject}]). */
export const FOLDER_GRANTS_PATH = "/api/v1/roots/{uid}/folders/{folderUid}/grants";
export const FOLDER_GRANT_PATH = "/api/v1/roots/{uid}/folders/{folderUid}/grants/{subject}";

/** One registered directory resource (api.RootView projection). status is
 * the space management vocabulary ("Managed" | "External"); availability
 * is the observed availability word. */
export interface Root {
  uid: string;
  name: string;
  path: string;
  provider: string;
  status: string;
  availability: string;
  createdAt: string;
}

/** One storage grant row (api.RootGrantView projection): the subject's RW
 * on the space (storage.SetStorageGrant — the Core-side authority; the
 * Manager plane never mounts its grants twin). */
export interface RootGrant {
  uid: string;
  subject: string;
  createdAt: string;
  updatedAt: string;
}

/** The folder-grant access vocabulary (naslo-0fohz ruling): RW | RO only —
 * there is NO DENY; absence of any row means no access at all (fail-
 * closed). The space base is full RW; a folder row overrides per subject. */
export type FolderGrantAccess = "RW" | "RO";

/** One folder-level grant row (api.FolderGrantView, field-for-field per
 * the naslo-0fohz contract): the subject's effective access on THIS folder
 * — it overrides the space's grant for that subject alone. */
export interface FolderGrant {
  uid: string;
  folderUid: string;
  subject: string;
  access: FolderGrantAccess;
  createdAt: string;
  updatedAt: string;
}

/** One shared folder row (api.FolderView projection; naslo-lxg8 product
 * bits). entityVersion is the If-Match baseline for update/delete. The
 * face lists ACTIVE folders only — tombstones never cross the wire. */
export interface Folder {
  uid: string;
  rootUid: string;
  name: string;
  path: string;
  readOnly: boolean;
  protocolHidden: boolean;
  uiHidden: boolean;
  entityVersion: number;
  createdAt: string;
  updatedAt: string;
}

/** POST /api/v1/roots body — register an EXISTING host directory (the
 * write-before observation is server-side). */
export interface RootRegisterRequest {
  name: string;
  path: string;
}

/** POST /api/v1/roots/{uid}/folders body — import a directory inside the
 * space as a shared folder (full replacement bits, omitted = false). */
export interface FolderWriteRequest {
  name: string;
  path: string;
  readOnly: boolean;
  protocolHidden: boolean;
  uiHidden: boolean;
}

/** One inherited-authorization source line: an ancestor space's grant row
 * already covers this space (segment-boundary prefix; equal paths are
 * never descendants). Read-only facts — editing happens on the source
 * space. */
export interface RootGrantInheritance {
  subject: string;
  sourceSpaceUid: string;
  sourceSpaceName: string;
  sourceSpacePath: string;
}

/** GET /api/v1/roots — every registered directory resource (admin). */
export async function listRoots(
  opts: { signal?: AbortSignal } = {},
): Promise<{ roots: Root[] }> {
  return request<{ roots: Root[] }>(ROOTS_PATH, {
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** POST /api/v1/roots — register an existing host directory (admin;
 * answers 201 with the registered root). */
export async function registerRoot(
  body: RootRegisterRequest,
  opts: { signal?: AbortSignal } = {},
): Promise<Root> {
  return request<Root>(ROOTS_PATH, {
    method: "POST",
    jsonBody: body,
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** DELETE /api/v1/roots/{uid} — stop managing the directory (admin; 204).
 * Remaining references answer a typed DEPENDENCY_BLOCKED list. */
export async function deregisterRoot(
  uid: string,
  opts: { signal?: AbortSignal } = {},
): Promise<void> {
  await request<unknown>(ROOT_PATH.replace("{uid}", encodeURIComponent(uid)), {
    method: "DELETE",
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** GET /api/v1/roots/{uid}/grants — the space's storage grants plus the
 * inherited-source annotations (admin; §6.1 parent-inheritance display
 * rides the same face — the only mounted grants surface in production).
 * Empty sets are [] (never null). */
export async function listRootGrants(
  uid: string,
  opts: { signal?: AbortSignal } = {},
): Promise<{ grants: RootGrant[]; inherited: RootGrantInheritance[] }> {
  return request<{ grants: RootGrant[]; inherited: RootGrantInheritance[] }>(
    ROOT_GRANTS_PATH.replace("{uid}", encodeURIComponent(uid)), {
      ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
    });
}

/** POST /api/v1/roots/{uid}/grants — grant a subject RW on the space
 * (admin; upsert semantics server-side, answers 201 with the row). */
export async function grantRoot(
  uid: string,
  subject: string,
  opts: { signal?: AbortSignal } = {},
): Promise<RootGrant> {
  return request<RootGrant>(
    ROOT_GRANTS_PATH.replace("{uid}", encodeURIComponent(uid)), {
      method: "POST",
      jsonBody: { subject },
      ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
    });
}

/** DELETE /api/v1/roots/{uid}/grants/{subject} — revoke (admin; 204;
 * an unknown subject is a typed NOT_FOUND, rendered verbatim). */
export async function revokeRoot(
  uid: string,
  subject: string,
  opts: { signal?: AbortSignal } = {},
): Promise<void> {
  await request<unknown>(
    ROOT_GRANT_PATH
      .replace("{uid}", encodeURIComponent(uid))
      .replace("{subject}", encodeURIComponent(subject)), {
        method: "DELETE",
        ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
      });
}

/** GET /api/v1/roots/{uid}/folders — the space's active shared folders
 * (admin; a missing space is a typed NOT_FOUND, not an empty list). */
export async function listRootFolders(
  uid: string,
  opts: { signal?: AbortSignal } = {},
): Promise<{ folders: Folder[] }> {
  return request<{ folders: Folder[] }>(
    ROOT_FOLDERS_PATH.replace("{uid}", encodeURIComponent(uid)), {
      ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
    });
}

/** POST /api/v1/roots/{uid}/folders — import a directory inside the space
 * as a shared folder (admin; answers 201 with the persisted row). */
export async function createRootFolder(
  uid: string,
  body: FolderWriteRequest,
  opts: { signal?: AbortSignal } = {},
): Promise<Folder> {
  return request<Folder>(
    ROOT_FOLDERS_PATH.replace("{uid}", encodeURIComponent(uid)), {
      method: "POST",
      jsonBody: body,
      ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
    });
}

/** PUT /api/v1/roots/{uid}/folders/{folderUid} — full replacement of the
 * folder's product metadata (admin; If-Match carries the read
 * entityVersion, a stale version answers RESOURCE_VERSION_CONFLICT). */
export async function updateRootFolder(
  uid: string,
  folderUid: string,
  body: FolderWriteRequest,
  entityVersion: number,
  opts: { signal?: AbortSignal } = {},
): Promise<Folder> {
  return request<Folder>(
    ROOT_FOLDER_PATH
      .replace("{uid}", encodeURIComponent(uid))
      .replace("{folderUid}", encodeURIComponent(folderUid)), {
        method: "PUT",
        jsonBody: body,
        ifMatch: String(entityVersion),
        ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
      });
}

/** DELETE /api/v1/roots/{uid}/folders/{folderUid} — stop sharing (admin;
 * If-Match carries the read entityVersion; an enabled index policy or a
 * manager binding-ledger reference answers DEPENDENCY_BLOCKED). */
export async function deleteRootFolder(
  uid: string,
  folderUid: string,
  entityVersion: number,
  opts: { signal?: AbortSignal } = {},
): Promise<void> {
  await request<unknown>(
    ROOT_FOLDER_PATH
      .replace("{uid}", encodeURIComponent(uid))
      .replace("{folderUid}", encodeURIComponent(folderUid)), {
        method: "DELETE",
        ifMatch: String(entityVersion),
        ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
      });
}

/* --- folder-level grants (naslo-0fohz) ------------------------------------- */
/* The folder face of the storage grant family: a folder row sets ONE
 * subject's effective access on THIS folder (RW | RO), overriding the
 * space's full-RW base for that subject alone. Same semantics as the
 * space family: admin gate, upsert on POST (one row per folder ×
 * subject, latest-write-wins), the group colon escapes to %3A in the
 * DELETE path subject, typed refusals verbatim, never blind-retried. */

/** GET /api/v1/roots/{uid}/folders/{folderUid}/grants — the folder's
 * grant rows (admin; empty set is []). */
export async function listFolderGrants(
  uid: string,
  folderUid: string,
  opts: { signal?: AbortSignal } = {},
): Promise<{ grants: FolderGrant[] }> {
  return request<{ grants: FolderGrant[] }>(
    FOLDER_GRANTS_PATH
      .replace("{uid}", encodeURIComponent(uid))
      .replace("{folderUid}", encodeURIComponent(folderUid)), {
        ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
      });
}

/** POST /api/v1/roots/{uid}/folders/{folderUid}/grants — set (upsert) one
 * subject's access on the folder (admin; body {subject, access}; answers
 * 201 with the row — the write's own read-back). */
export async function setFolderGrant(
  uid: string,
  folderUid: string,
  body: { subject: string; access: FolderGrantAccess },
  opts: { signal?: AbortSignal } = {},
): Promise<FolderGrant> {
  return request<FolderGrant>(
    FOLDER_GRANTS_PATH
      .replace("{uid}", encodeURIComponent(uid))
      .replace("{folderUid}", encodeURIComponent(folderUid)), {
        method: "POST",
        jsonBody: body,
        ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
      });
}

/** DELETE /api/v1/roots/{uid}/folders/{folderUid}/grants/{subject} — clear
 * the folder override (admin; 204). The subject rides the path verbatim
 * URL-encoded (the group colon escapes to %3A); the subject falls back to
 * the space grant / inheritance beneath. An unknown row is a typed
 * NOT_FOUND, rendered verbatim. */
export async function clearFolderGrant(
  uid: string,
  folderUid: string,
  subject: string,
  opts: { signal?: AbortSignal } = {},
): Promise<void> {
  await request<unknown>(
    FOLDER_GRANT_PATH
      .replace("{uid}", encodeURIComponent(uid))
      .replace("{folderUid}", encodeURIComponent(folderUid))
      .replace("{subject}", encodeURIComponent(subject)), {
        method: "DELETE",
        ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
      });
}
