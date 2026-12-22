/*
 * Sharing management wire-pin tests (naslo-53j.4). Every assertion pins
 * ONE wire fact against internal/api/sharing.go (naslo-axg; the o8h
 * verbs included) — the Go file is the contract; if either side drifts
 * these go red by construction:
 *
 *  - routes (sharing.go Handler): GET/POST folders, GET/PUT/DELETE
 *    folders/{uid}, GET/POST folders/{uid}/bindings, GET conflicts,
 *    GET/PUT/DELETE folders/{uid}/grants/{subject}, GET .../effective;
 *  - SharingFolderView decoded field-for-field (sharing.go:91-101);
 *  - create body is exactly {name, spaceUid, path, readOnly} — NO uid
 *    (the server mints it, sharing.go handleCreateFolder);
 *  - delete carries the read entityVersion as If-Match VERBATIM
 *    (sharing.go handleDeleteFolder: missing → 428); a stale version
 *    surfaces typed 409 RESOURCE_VERSION_CONFLICT; a tombstone re-delete
 *    surfaces 409 DEPENDENCY_BLOCKED — pass-through, never retried;
 *  - update (naslo-o8h) is a FULL replacement {name, path, readOnly} —
 *    NO spaceUid (a share never migrates spaces), same If-Match gate,
 *    same stale/tombstone typed refusals;
 *  - bindings list shape {folderUid, bindings} (sharingBindingsResponse);
 *  - binding create body {protocol, shareName, accessSemantics, config?}
 *    and the response ALWAYS carries warnings ([] when empty — the domain
 *    CreateBinding contract: warnings never roll the write back);
 *  - binding toggle (naslo-lzw): POST .../bindings/{bindingUid}/enable|
 *    /disable with the READ entityVersion as If-Match VERBATIM and NO body
 *    (sharing.go handleBindingToggle: missing → 428); success is 200 with
 *    the post-toggle row read back (same-target resubmission converges at
 *    200, version unmoved — never a 201); the Apply half's three typed
 *    states pass through verbatim: baseline drift 409 RESOURCE_VERSION_
 *    CONFLICT zero-touch, refuse-toggle 409 DEPENDENCY_BLOCKED with the
 *    domain fact already stored, unobservable 503 OPERATION_UNCERTAIN.
 *  - conflicts shape {folderUid, warnings}, empty set is [];
 *  - binding delete (naslo-bw2s3): DELETE .../bindings/{bindingUid} with
 *    the READ entityVersion as If-Match VERBATIM and NO body (sharing.go
 *    handleBindingDelete: missing → 428; stale → 409 carrying the current
 *    version; unknown/cross-folder → 404); success is 200 with the REMOVAL
 *    RECEIPT SharingBindingDeleteView decoded field-for-field — the
 *    protocol leg's three-state drain words and the last-binding
 *    disposition ride verbatim (omitted half = other bindings remain);
 *

 * RETIRED with share_grants (naslo-oivm.4): the per-folder grant pins
 * (GET/PUT/DELETE folders/{uid}/grants*, the {access} body, the
 * SharingAccessView projection) are DELETED — the endpoints answer 404 in
 * production (§5.2: NAS user data permissions are the OWNING SPACE's
 * Storage authorization, never per folder). The successor wire (GET/PUT/
 * DELETE /api/v1/storage/spaces/{uid}/grants, body-less PUT, inherited
 * annotation) is pinned in api/storageSpaces.test.ts ("storage grants
 * wire pin (naslo-oivm.1)"); the retired names are gone from this module
 * (a stray re-import fails typecheck by construction).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  SHARING_BINDING_PATH,
  SHARING_BINDINGS_PATH,
  SHARING_CONFLICTS_PATH,
  SHARING_FOLDER_PATH,
  SHARING_FOLDERS_PATH,
  SHARING_INSTANCES_PATH,
  createSharingBinding,
  createSharingFolder,
  deleteSharingBinding,
  deleteSharingFolder,
  getSharingFolder,
  getSharingInstanceImpact,
  listSharingBindings,
  listSharingConflicts,
  listSharingFolders,
  listSharingInstances,
  protocolOptionsOf,
  toggleSharingBinding,
  updateSharingFolder,
} from "./sharingAdmin.ts";
import { ApiError, CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "./client.ts";
import { stubReauthTransport } from "./reauthTestSupport.ts";
import { managerPath } from "./managerPlane.ts";

vi.mock("../ui/prompt.ts", () => ({
  promptDialog: vi.fn().mockResolvedValue("reauth-password"),
  promptDialogWithAlternative: vi.fn().mockResolvedValue({ kind: "submit", value: "reauth-password" }),
}));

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
	stubReauthTransport(fetchMock);
  fetchMock.mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
});

// Full SharingFolderView fixture: every wire field of api.SharingFolderView.
const FOLDER: Record<string, unknown> = {
  uid: "shf-abc",
  name: "library",
  spaceUid: "spc-abc",
  path: "library",
  readOnly: false,
  protocolHidden: false,
  uiHidden: true,
  status: "Active",
  entityVersion: 1,
  createdAt: "2026-10-06T00:00:00Z",
  updatedAt: "2026-10-06T00:00:00Z",
};

// Full SharingBindingView fixture (api.SharingBindingView).
const BINDING: Record<string, unknown> = {
  uid: "shb-abc",
  folderUid: "shf-abc",
  protocol: "SMB",
  shareName: "library",
  accessSemantics: "NATIVE",
  config: { "idle timeout": 300 },
  status: "Enabled",
  entityVersion: 1,
  createdAt: "2026-10-06T00:00:00Z",
  updatedAt: "2026-10-06T00:00:00Z",
};

const WARNING: Record<string, unknown> = {
  folderUid: "shf-abc",
  protocolA: "SMB",
  protocolB: "NFS",
  kind: "PERMISSION_SEMANTICS_MISMATCH",
  detail: "SMB binding declares NATIVE permission semantics, NFS binding declares POSIX_PORTABLE; the folder's protocols are not unified (architecture.md §5.2)",
};

describe("sharing folders wire pin", () => {
  it("GETs /api/v1/sharing/folders and decodes the list field-for-field", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { folders: [FOLDER] }));
    const res = await listSharingFolders();
    const { url, init } = lastCall();
    expect(url).toBe(managerPath(SHARING_FOLDERS_PATH));
    expect(url).toBe(managerPath("/api/v1/sharing/folders")); // sharing.go route literal
    expect(init.method).toBe("GET");
    expect(res.folders).toEqual([FOLDER]); // every SharingFolderView field survives
  });

  it("POSTs the create body exactly — no uid field (server mints it)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(201, FOLDER));
    const created = await createSharingFolder({
      name: "library",
      spaceUid: "spc-abc",
      path: "library",
      readOnly: false,
      protocolHidden: false,
      uiHidden: true,
    });
    const { init } = lastCall();
    expect(init.method).toBe("POST");
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(headersOf(init)["Idempotency-Key"]).toBeTruthy();
    // The two hidden dimensions ride their own booleans (qna/02 B10).
    expect(JSON.parse(String(init.body))).toEqual({
      name: "library",
      spaceUid: "spc-abc",
      path: "library",
      readOnly: false,
      protocolHidden: false,
      uiHidden: true,
    });
    expect(created).toEqual(FOLDER);
  });

  it("GETs folders/{uid} (tombstones readable by design)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { ...FOLDER, status: "Deleted", entityVersion: 2 }),
    );
    const folder = await getSharingFolder("shf-abc");
    const { url } = lastCall();
    expect(SHARING_FOLDER_PATH).toBe("/api/v1/sharing/folders/{uid}");
    expect(url).toBe(managerPath("/api/v1/sharing/folders/shf-abc"));
    expect(folder.status).toBe("Deleted");
  });

  it("DELETEs folders/{uid} with the read entityVersion as If-Match", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { uid: "shf-abc" }));
    const res = await deleteSharingFolder("shf-abc", 1);
    const { url, init } = lastCall();
    expect(url).toBe(managerPath("/api/v1/sharing/folders/shf-abc"));
    expect(init.method).toBe("DELETE");
    expect(headersOf(init)["If-Match"]).toBe("1"); // verbatim read version
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(init.body).toBeUndefined(); // delete has no request body
    expect(res).toEqual({ uid: "shf-abc" });
  });

  it("surfaces a stale delete as typed RESOURCE_VERSION_CONFLICT verbatim", async () => {
    // classifyVersionConflict analog: §4.3 — refuse the old submit, carry
    // the current version; the client rejects typed and never blind-retries.
    fetchMock.mockImplementation(async () =>
      jsonResponse(409, {
        error: {
          code: "RESOURCE_VERSION_CONFLICT",
          message: "sharing: folder moved",
          details: { expected: "1", current: "2" },
        },
      }),
    );
    const err = await deleteSharingFolder("shf-abc", 1).then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    const apiErr = err as ApiError;
    expect(apiErr.status).toBe(409);
    expect(apiErr.code).toBe("RESOURCE_VERSION_CONFLICT");
    expect(apiErr.wire.details?.["current"]).toBe("2");
  });

  it("surfaces a tombstone re-delete as typed DEPENDENCY_BLOCKED", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(409, {
        error: { code: "DEPENDENCY_BLOCKED", message: "sharing: folder is already deleted" },
      }),
    );
    const err = await deleteSharingFolder("shf-abc", 2).then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("DEPENDENCY_BLOCKED");
  });
});

describe("sharing bindings wire pin", () => {
  it("GETs folders/{uid}/bindings decoded with the folderUid echo", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { folderUid: "shf-abc", bindings: [BINDING] }));
    const res = await listSharingBindings("shf-abc");
    const { url } = lastCall();
    expect(SHARING_BINDINGS_PATH).toBe("/api/v1/sharing/folders/{uid}/bindings");
    expect(url).toBe(managerPath("/api/v1/sharing/folders/shf-abc/bindings"));
    expect(res.folderUid).toBe("shf-abc");
    expect(res.bindings).toEqual([BINDING]); // every SharingBindingView field survives
  });

  it("POSTs a binding and preserves the empty warnings set as []", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(201, { binding: BINDING, warnings: [] }),
    );
    const res = await createSharingBinding("shf-abc", {
      protocol: "smb", // the client sends what the user chose; the server uppercases
      shareName: "library",
      accessSemantics: "NATIVE",
    });
    const { init } = lastCall();
    expect(init.method).toBe("POST");
    expect(JSON.parse(String(init.body))).toEqual({
      protocol: "smb",
      shareName: "library",
      accessSemantics: "NATIVE",
    });
    expect(res.binding).toEqual(BINDING);
    expect(res.warnings).toEqual([]); // [] — never null/undefined
  });

  it("rides the conflict warnings home from the create response verbatim", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(201, { binding: BINDING, warnings: [WARNING] }),
    );
    const res = await createSharingBinding("shf-abc", {
      protocol: "NFS",
      shareName: "library",
      accessSemantics: "POSIX_PORTABLE",
    });
    expect(res.warnings).toEqual([WARNING]); // detail rendered verbatim upstream
  });

  it("GETs folders/{uid}/conflicts with the honest empty set", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { folderUid: "shf-abc", warnings: [WARNING] }),
    );
    const res = await listSharingConflicts("shf-abc");
    const { url } = lastCall();
    expect(SHARING_CONFLICTS_PATH).toBe("/api/v1/sharing/folders/{uid}/conflicts");
    expect(url).toBe(managerPath("/api/v1/sharing/folders/shf-abc/conflicts"));
    expect(res.warnings).toEqual([WARNING]);
  });
});

describe("sharing binding toggle wire pin (naslo-lzw)", () => {
  it("POSTs the enable arm with the read entityVersion as If-Match and no body", async () => {
    const enabled = { ...BINDING, status: "Enabled", entityVersion: 2 };
    fetchMock.mockImplementation(async () => jsonResponse(200, enabled));
    const res = await toggleSharingBinding("shf-abc", "shb-abc", true, 1);
    const { url, init } = lastCall();
    expect(SHARING_BINDING_PATH).toBe("/api/v1/sharing/folders/{uid}/bindings/{bindingUid}");
    expect(url).toBe(managerPath("/api/v1/sharing/folders/shf-abc/bindings/shb-abc/enable"));
    expect(init.method).toBe("POST");
    expect(headersOf(init)["If-Match"]).toBe("1"); // verbatim read version
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(headersOf(init)["Idempotency-Key"]).toBeTruthy();
    expect(init.body).toBeUndefined(); // the toggle has no request body
    expect(res).toEqual(enabled); // the post-toggle row READ BACK
  });

  it("POSTs the disable arm on its own route literal", async () => {
    const disabled = { ...BINDING, status: "Disabled", entityVersion: 3 };
    fetchMock.mockImplementation(async () => jsonResponse(200, disabled));
    const res = await toggleSharingBinding("shf-abc", "shb-abc", false, 2);
    const { url, init } = lastCall();
    expect(url).toBe(managerPath("/api/v1/sharing/folders/shf-abc/bindings/shb-abc/disable"));
    expect(init.method).toBe("POST");
    expect(headersOf(init)["If-Match"]).toBe("2");
    expect(res.status).toBe("Disabled");
  });

  it("escapes the folder and binding UIDs on the toggle route", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, BINDING));
    await toggleSharingBinding("shf/x y", "shb/z", true, 1);
    const { url } = lastCall();
    expect(url).toBe(managerPath("/api/v1/sharing/folders/shf%2Fx%20y/bindings/shb%2Fz/enable"));
  });

  it("keeps the idempotent convergence at 200 with the version unmoved", async () => {
    // sharing.go: same-target resubmission is a NORMAL outcome (zero-write
    // read-back at 200), never a 201/409.
    const same = { ...BINDING, status: "Enabled", entityVersion: 2 };
    fetchMock.mockImplementation(async () => jsonResponse(200, same));
    const res = await toggleSharingBinding("shf-abc", "shb-abc", true, 2);
    expect(lastCall().init.method).toBe("POST");
    expect(res).toEqual(same); // version did not move
  });

  it("surfaces a missing If-Match refusal as typed 428 (transport shape)", async () => {
    // The client always sends If-Match; a 428 coming back is the server's
    // transport-shape answer — typed pass-through, never retried.
    fetchMock.mockImplementation(async () =>
      jsonResponse(428, {
        error: {
          code: "PRECONDITION_REQUIRED",
          message: "sharing: the binding toggle requires an If-Match entity version (read the binding first)",
          details: { field: "If-Match" },
        },
      }),
    );
    const err = await toggleSharingBinding("shf-abc", "shb-abc", true, 1).then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    const apiErr = err as ApiError;
    expect(apiErr.status).toBe(428);
    expect(apiErr.code).toBe("PRECONDITION_REQUIRED");
  });

  it("surfaces a stale toggle as typed RESOURCE_VERSION_CONFLICT verbatim", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(409, {
        error: {
          code: "RESOURCE_VERSION_CONFLICT",
          message: "share binding shb-abc changed under the caller: expected entity_version 1, current 2",
          details: { expected: "1", current: "2" },
        },
      }),
    );
    const err = await toggleSharingBinding("shf-abc", "shb-abc", true, 1).then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    const apiErr = err as ApiError;
    expect(apiErr.status).toBe(409);
    expect(apiErr.code).toBe("RESOURCE_VERSION_CONFLICT");
    expect(apiErr.wire.details?.["current"]).toBe("2");
  });

  it("surfaces the Apply baseline drift as typed 409 zero-touch with the observed digest", async () => {
    // smb Control.Apply: the managed config changed outside this submission
    // — the stale submission is refused with zero writes; details carry the
    // observed digest for the re-observe-resubmit loop.
    fetchMock.mockImplementation(async () =>
      jsonResponse(409, {
        error: {
          code: "RESOURCE_VERSION_CONFLICT",
          message:
            'smb apply: the managed config at "/var/lib/naslo/smb/smb.conf" changed outside this submission (expected baseline "sha256:aaa", observed "sha256:bbb"); the stale submission is refused — re-observe and resubmit on the current generation',
          details: { path: "/var/lib/naslo/smb/smb.conf", observedDigest: "sha256:bbb" },
        },
      }),
    );
    const err = await toggleSharingBinding("shf-abc", "shb-abc", true, 1).then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    const apiErr = err as ApiError;
    expect(apiErr.status).toBe(409);
    expect(apiErr.code).toBe("RESOURCE_VERSION_CONFLICT");
    expect(apiErr.wire.details?.["observedDigest"]).toBe("sha256:bbb");
    expect(apiErr.wire.message).toContain("re-observe and resubmit");
  });

  it("surfaces the refuse-toggle 409 DEPENDENCY_BLOCKED with the provider cause", async () => {
    // The double fact: the domain flip is ALREADY STORED (never rolled
    // back) while the protocol face confirmed it did not follow — the
    // refusal carries the provider's concrete cause verbatim.
    fetchMock.mockImplementation(async () =>
      jsonResponse(409, {
        error: {
          code: "DEPENDENCY_BLOCKED",
          message: 'smb: class "reload" exited 1: load failed: parameter error',
          details: { class: "reload" },
        },
      }),
    );
    const err = await toggleSharingBinding("shf-abc", "shb-abc", true, 1).then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    const apiErr = err as ApiError;
    expect(apiErr.status).toBe(409);
    expect(apiErr.code).toBe("DEPENDENCY_BLOCKED");
    expect(apiErr.wire.message).toContain('class "reload" exited 1');
  });

  it("surfaces an unobservable Apply outcome as typed 503 OPERATION_UNCERTAIN", async () => {
    // T6: the outcome is unobservable — re-observe only, never replay.
    fetchMock.mockImplementation(async () =>
      jsonResponse(503, {
        error: {
          code: "OPERATION_UNCERTAIN",
          message: "smb apply outcome for binding shb-abc: unknown (reload outcome unobservable (timeout); re-observe, never replay the reload)",
          details: { bindingUid: "shb-abc", state: "unknown" },
        },
      }),
    );
    const err = await toggleSharingBinding("shf-abc", "shb-abc", false, 2).then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    const apiErr = err as ApiError;
    expect(apiErr.status).toBe(503);
    expect(apiErr.code).toBe("OPERATION_UNCERTAIN");
  });
});

describe("sharing binding delete wire pin (naslo-bw2s3)", () => {
  // The delete receipt fixture: api.SharingBindingDeleteView field for
  // field (sharing.go:131-141) — the NAS-side row-removal fact + the
  // protocol leg's three-state drain outcome + the last-binding
  // disposition assessment (present only when the deleted binding was its
  // protocol's last).
  const DELETE_RECEIPT: Record<string, unknown> = {
    bindingUid: "shb-abc",
    folderUid: "shf-abc",
    drain: {
      state: "drained",
      share: "library",
      detail: "smb share library revoked; 2 connections closed",
    },
    lastBindingDisposition: {
      protocol: "SMB",
      providerKind: "smb",
      instances: [
        {
          instanceUid: "pin-smb000000000000000001",
          provider: "smb",
          creation: "NASCreated",
          disposition: "stopped",
        },
      ],
      detail: "the last SMB binding is gone; the SMB instance has nothing left to serve",
    },
  };

  it("DELETEs the binding route literal with the read entityVersion as If-Match and no body, decoding the receipt field-for-field", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, DELETE_RECEIPT));
    const res = await deleteSharingBinding("shf-abc", "shb-abc", 3);
    const { url, init } = lastCall();
    expect(SHARING_BINDING_PATH).toBe("/api/v1/sharing/folders/{uid}/bindings/{bindingUid}");
    expect(url).toBe(managerPath("/api/v1/sharing/folders/shf-abc/bindings/shb-abc"));
    expect(init.method).toBe("DELETE");
    expect(headersOf(init)["If-Match"]).toBe("3"); // VERBATIM — the READ entityVersion (sharing.go handleBindingDelete: missing → 428)
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(init.body).toBeUndefined(); // no request body
    expect(res).toEqual(DELETE_RECEIPT); // every SharingBindingDeleteView field survives, receipt words verbatim
  });

  it("escapes the folder and binding UIDs on the delete route", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, DELETE_RECEIPT));
    await deleteSharingBinding("shf/x y", "shb/z", 1);
    const { url } = lastCall();
    expect(url).toBe(managerPath("/api/v1/sharing/folders/shf%2Fx%20y/bindings/shb%2Fz"));
  });

  it("decodes a receipt WITHOUT the last-binding half (other bindings of the protocol remain)", async () => {
    // omitted ≠ assessed-empty: lastBindingDisposition rides only when the
    // deleted binding was its protocol's LAST (sharing.go:137-140).
    const partial = { ...DELETE_RECEIPT };
    delete partial["lastBindingDisposition"];
    fetchMock.mockImplementation(async () => jsonResponse(200, partial));
    const res = await deleteSharingBinding("shf-abc", "shb-abc", 1);
    expect(res.drain).toEqual({
      state: "drained",
      share: "library",
      detail: "smb share library revoked; 2 connections closed",
    });
    expect(res.lastBindingDisposition).toBeUndefined();
  });

  it("surfaces a missing If-Match refusal as typed 428 (transport shape)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(428, {
        error: {
          code: "PRECONDITION_REQUIRED",
          message: "sharing: the binding delete requires an If-Match entity version (read the binding first)",
          details: { field: "If-Match" },
        },
      }),
    );
    const err = await deleteSharingBinding("shf-abc", "shb-abc", 1).then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    const apiErr = err as ApiError;
    expect(apiErr.status).toBe(428);
    expect(apiErr.code).toBe("PRECONDITION_REQUIRED");
  });

  it("surfaces a stale delete as typed RESOURCE_VERSION_CONFLICT carrying the current version", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(409, {
        error: {
          code: "RESOURCE_VERSION_CONFLICT",
          message: "sharing: binding moved",
          details: { expected: "1", current: "5" },
        },
      }),
    );
    const err = await deleteSharingBinding("shf-abc", "shb-abc", 1).then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    const apiErr = err as ApiError;
    expect(apiErr.status).toBe(409);
    expect(apiErr.code).toBe("RESOURCE_VERSION_CONFLICT");
    expect(apiErr.wire.details?.["current"]).toBe("5");
  });

  it("surfaces an unknown/cross-folder bindingUid as typed NOT_FOUND", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(404, {
        error: { code: "NOT_FOUND", message: "sharing: no such binding in this folder" },
      }),
    );
    const err = await deleteSharingBinding("shf-abc", "shb-ghost", 1).then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).status).toBe(404);
    expect((err as ApiError).code).toBe("NOT_FOUND");
  });
});

// Full SharingGrantView fixtures and the "sharing grant rows wire pin
// (naslo-o8h)" describe were DELETED with the retired endpoints
// (naslo-oivm.4 / naslo-5ag6) — see the header note above.

describe("sharing folder update wire pin (naslo-o8h)", () => {
  it("PUTs folders/{uid} as a FULL replacement with the read version as If-Match", async () => {
    const updated = {
      ...FOLDER,
      name: "library-2",
      path: "library/v2",
      readOnly: true,
      protocolHidden: true,
      entityVersion: 2,
    };
    fetchMock.mockImplementation(async () => jsonResponse(200, updated));
    const res = await updateSharingFolder("shf-abc", 1, {
      name: "library-2",
      path: "library/v2",
      readOnly: true,
      protocolHidden: true,
      uiHidden: true,
    });
    const { url, init } = lastCall();
    expect(SHARING_FOLDER_PATH).toBe("/api/v1/sharing/folders/{uid}");
    expect(url).toBe(managerPath("/api/v1/sharing/folders/shf-abc")); // same route literal as GET/DELETE
    expect(init.method).toBe("PUT");
    expect(headersOf(init)["If-Match"]).toBe("1"); // verbatim read version
    expect(headersOf(init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(headersOf(init)["Idempotency-Key"]).toBeTruthy();
    // FULL replacement body — exactly five fields, NO spaceUid (a share
    // never migrates spaces: delete + re-import), NO uid. The hidden
    // dimensions replace independently (qna/02 B10).
    expect(JSON.parse(String(init.body))).toEqual({
      name: "library-2",
      path: "library/v2",
      readOnly: true,
      protocolHidden: true,
      uiHidden: true,
    });
    expect(res).toEqual(updated); // updated projection, entityVersion advanced
  });

  it("surfaces a stale update as typed RESOURCE_VERSION_CONFLICT verbatim", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(409, {
        error: {
          code: "RESOURCE_VERSION_CONFLICT",
          message: "sharing: folder moved elsewhere",
          details: { expected: "1", current: "2" },
        },
      }),
    );
    const err = await updateSharingFolder("shf-abc", 1, {
      name: "x",
      path: "y",
      readOnly: false,
      protocolHidden: false,
      uiHidden: false,
    }).then(() => null, (e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    const apiErr = err as ApiError;
    expect(apiErr.status).toBe(409);
    expect(apiErr.code).toBe("RESOURCE_VERSION_CONFLICT");
    expect(apiErr.wire.message).toBe("sharing: folder moved elsewhere");
    expect(apiErr.wire.details?.["current"]).toBe("2");
  });

  it("surfaces a tombstone update as typed DEPENDENCY_BLOCKED", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(409, {
        error: { code: "DEPENDENCY_BLOCKED", message: "sharing: folder is already deleted" },
      }),
    );
    const err = await updateSharingFolder("shf-abc", 2, {
      name: "x",
      path: "y",
      readOnly: false,
      protocolHidden: false,
      uiHidden: false,
    }).then(() => null, (e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("DEPENDENCY_BLOCKED");
  });
});

describe("sharing instance impact/authorization wire pin (naslo-lim.2)", () => {
  // api.SharingInstanceImpactView fixture, field for field (wire labels
  // verbatim with instance.Impact + heldScopes/missingScopes).
  const IMPACT = {
    instanceUid: "pin-abcdefghijklmnopqrst",
    provider: "smb",
    action: "config.apply",
    scopes: ["SharedConfig"],
    affected: [
      "share library",
      "[global] baseline (protocol floor, guest off, listener pin)",
    ],
    reason: "the whole managed smb.conf fragment is rewritten by one apply",
    heldScopes: [],
    missingScopes: ["SharedConfig"],
  };

  // api.SharingInstanceAuthorizationView fixture: NO session-scope field —
  // the delegation is persisted with the instance (naslo-a6m); the wire
  // states the grant face with exactly these three fields.





  it("GETs impact with the action query VERBATIM, decoded field-for-field", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, IMPACT));
    const res = await getSharingInstanceImpact("pin-abcdefghijklmnopqrst", "config.apply");
    const { url, init } = lastCall();
    expect(url).toBe(
      managerPath("/api/v1/sharing/instances/pin-abcdefghijklmnopqrst/impact?action=config.apply"),
    );
    expect(init.method).toBe("GET"); // the client sends the method explicitly
    expect(res).toEqual(IMPACT); // reason, heldScopes [], missingScopes survive verbatim
  });

  it("escapes the instance UID and the action query value", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(200, { ...IMPACT, instanceUid: "pin/x y", action: "process.stop" }),
    );
    await getSharingInstanceImpact("pin/x y", "process.stop");
    const { url } = lastCall();
    expect(url).toBe(managerPath("/api/v1/sharing/instances/pin%2Fx%20y/impact?action=process.stop"));
  });

  it("surfaces an unknown instance as typed NOT_FOUND (registry single-point)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(404, { error: { code: "NOT_FOUND", message: "provider instance registration not found" } }),
    );
    const err = await getSharingInstanceImpact("pin-missing", "config.apply").then(
      () => null,
      (e: unknown) => e,
    );
    expect((err as ApiError).status).toBe(404);
    expect((err as ApiError).code).toBe("NOT_FOUND");
  });
});

// The registered-instance list (naslo-6gtip): the registry rows of THIS
// NAS, admin-gated; decoded field-for-field; an empty registry is [].
describe("sharing registered instances list wire pin (naslo-6gtip)", () => {
  // api.SharingInstanceListView fixtures, field for field.
  const SFTPGO_ROW = {
    instanceUid: "pin-sftpgo00000000000001",
    provider: "sftpgo",
    creation: "NASCreated",
    identityState: "Confirmed",
    creationMarker: "/var/lib/naslo/sharing/sftpgo.json",
    createdAt: "2026-11-11T00:00:00.000000000Z",
    updatedAt: "2026-11-11T00:00:00.000000000Z",
  };
  const DISPUTED_ROW = {
    instanceUid: "pin-gerbera00000000000001",
    provider: "gerbera",
    creation: "NASCreated",
    identityState: "Disputed",
    creationMarker: "/var/lib/naslo/sharing/gerbera/plan.json",
    createdAt: "2026-11-11T00:00:00.000000000Z",
    updatedAt: "2026-11-11T01:00:00.000000000Z",
  };

  it("GETs /api/v1/sharing/instances and decodes the rows field-for-field", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { instances: [SFTPGO_ROW, DISPUTED_ROW] }));
    const res = await listSharingInstances();
    const { url, init } = lastCall();
    expect(url).toBe(managerPath(SHARING_INSTANCES_PATH));
    expect(init.method).toBe("GET"); // the client sends the method explicitly
    expect(res.instances).toEqual([SFTPGO_ROW, DISPUTED_ROW]); // every registry field survives verbatim
  });

  it("keeps an empty registry as [] (a fact, not null)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { instances: [] }));
    const res = await listSharingInstances();
    expect(res.instances).toEqual([]);
  });

  it("surfaces the admin-gate refusal verbatim (topology never leaves)", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(403, {
        error: { code: "PERMISSION_DENIED", message: "sharing: the instance registration list requires the admin role" },
      }),
    );
    const err = await listSharingInstances().then(
      () => null,
      (e: unknown) => e,
    );
    expect((err as ApiError).status).toBe(403);
    expect((err as ApiError).code).toBe("PERMISSION_DENIED");
  });
});

describe("protocolOptionsOf (naslo-mu545 实例内部化)", () => {
  function row(uid: string, provider: string) {
    return {
      instanceUid: uid, provider,
      creation: "NASCreated", identityState: "Confirmed",
      creationMarker: "/var/lib/naslo/sharing/x.json",
      createdAt: "2026-11-11T00:00:00Z", updatedAt: "2026-11-11T00:00:00Z",
    };
  }

  it("returns deduplicated protocol tokens — a protocol appears once even when several backends serve it", () => {
    const options = protocolOptionsOf([
      row("pin-smb-1", "smb"),
      row("pin-smb-2", "smb"),
      row("pin-nfs-1", "nfs"),
      row("pin-ftpsftp-1", "sftpgo"),
      row("pin-gerbera-1", "gerbera"),
    ]);
    // SMB once; the sftpgo backend's two tokens both appear; gerbera has no
    // folder-binding face and is absent.
    expect(options.map((o) => o.protocol)).toEqual(["SMB", "NFS", "SFTP", "FTP"]);
  });

  it("carries no instance field at all — the option is the protocol token only", () => {
    const options = protocolOptionsOf([row("pin-smb-1", "smb")]);
    expect(options).toEqual([{ protocol: "SMB" }]);
    expect(Object.keys(options[0]!)).toEqual(["protocol"]);
  });

  it("returns an empty list when no file-sharing backend is registered", () => {
    expect(protocolOptionsOf([])).toEqual([]);
    expect(protocolOptionsOf([row("pin-gerbera-1", "gerbera")])).toEqual([]);
  });
});
