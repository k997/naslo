/*
 * Sharing view component tests for the three-control group (naslo-53j.4.1
 * over the naslo-o8h domain verbs). Assertions bind data-testid only;
 * expected copy comes from the en catalog; product data (folder names,
 * paths, subject strings, display/rights/reason tokens, server refusal
 * text) is asserted VERBATIM. The wire itself is pinned in
 * api/sharingAdmin.test.ts; this file covers the RENDERING and the write
 * loops:
 *
 *   - UpdateFolder: form prefilled from the read folder, PUT full
 *     replacement {name, path, readOnly} with If-Match = read
 *     entityVersion; success re-reads (写后必观察), exactly one PUT;
 *   - stale update: 409 RESOURCE_VERSION_CONFLICT renders the refusal
 *     verbatim, re-reads B into the §4.3 three-column panel with THIS
 *     submit's values in C, and never blind-retries;
 *   - tombstone update: 409 DEPENDENCY_BLOCKED verbatim in place (no
 *     conflict panel — only the version conflict opens it);
 *   - storage grants (naslo-5ag6, §5.2; naslo-rmmf: Core /api/v1/roots
 *     face): the OWNING SPACE's Storage grant rows — LAZY load (no grants
 *     GET before the user asks), subjects verbatim including the "group:"
 *     prefix, set = POST /api/v1/roots/<uid>/grants with {subject} in the
 *     BODY (a Storage grant is exactly one level, full RW — no access axis)
 *     answering 201 with the row, list re-read after the write; the
 *     revoke leg still addresses the subject in the DELETE path, where the
 *     group colon escapes to %3A; unknown principal → typed NOT_FOUND
 *     verbatim; the scope note states the space-wide semantics and the
 *     inherited annotation renders its source facts verbatim;
 *   - grant removal: normal-tier confirm → DELETE → list re-read; a
 *     missing row (typed NOT_FOUND — this window's list was stale)
 *     renders verbatim and still refreshes, never a silent success;
 *   - retirement pin: the per-folder grant routes and the effective
 *     query leg are GONE (share_grants retired, naslo-oivm.4) — no
 *     retired URL is ever fetched and the sharing-effective face is not
 *     rendered;
 *   - binding toggle (naslo-lzw): per-row Enable/Disable following the
 *     server-recorded status, POST with the READ binding entityVersion as
 *     If-Match and no body; success re-reads (写后必观察), exactly one
 *     POST; a Disabled presence states the available=no semantics; the
 *     three-state typed failures each render verbatim + their fact note +
 *     the re-read (never a blind retry): refuse-toggle 409
 *     DEPENDENCY_BLOCKED states the stored-double-fact, drift 409
 *     RESOURCE_VERSION_CONFLICT re-reads for the current answer, 503
 *     OPERATION_UNCERTAIN re-observes without replaying;
 *   - honesty: the binding-toggle scope note is GONE (the control is
 *     real), the old "no permission editing" scope note stays gone; the
 *     instance endpoints note says wired.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderSharingView } from "./sharingView.ts";
import { en, zh, languageStore } from "../../i18n.ts";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME, IF_MATCH_HEADER_NAME } from "../../api/client.ts";
import { stubReauthTransport } from "../../api/reauthTestSupport.ts";
import { managerPath } from "../../api/managerPlane.ts";

vi.mock("../../ui/prompt.ts", () => ({
  promptDialog: vi.fn().mockResolvedValue("reauth-password"),
  promptDialogWithAlternative: vi.fn().mockResolvedValue({ kind: "submit", value: "reauth-password" }),
}));

const fetchMock = vi.fn<(input: unknown, init?: RequestInit) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

type FetchCall = { url: string; init: RequestInit };

function calls(): FetchCall[] {
  return fetchMock.mock.calls.map((c) => ({ url: String(c[0]), init: (c[1] ?? {}) as RequestInit }));
}

function callsTo(path: string): FetchCall[] {
  return calls().filter((c) => c.url === path);
}

async function until(cond: () => boolean, what: string): Promise<void> {
  const deadline = Date.now() + 5000;
  for (;;) {
    let ok = false;
    try {
      ok = cond();
    } catch {
      ok = false;
    }
    if (ok) return;
    if (Date.now() > deadline) throw new Error(`timeout waiting for ${what}`);
    await new Promise((r) => setTimeout(r, 5));
  }
}

function bodyOf(call: FetchCall): unknown {
  if (call.init.body === undefined || call.init.body === null) return undefined;
  return JSON.parse(String(call.init.body));
}

function headerOf(call: FetchCall, name: string): string {
  return ((call.init.headers ?? {}) as Record<string, string>)[name] ?? "";
}

// api.SharingFolderView fixture, field for field.
const FOLDER = {
  uid: "shf-1",
  name: "library",
  spaceUid: "spc-1",
  path: "library",
  readOnly: false,
  protocolHidden: false,
  uiHidden: false,
  status: "Active",
  entityVersion: 1,
  createdAt: "2026-10-06T00:00:00Z",
  updatedAt: "2026-10-06T00:00:00Z",
};

// api.RootGrantView fixtures (api/roots.ts over internal/api/roots.go;
// naslo-rmmf: Core /api/v1/roots face — the row carries NO spaceUid, the
// space is the URL): grants live on the FOLDER'S OWNING SPACE
// (FOLDER.spaceUid = spc-1) — a bare principal UID and the group form;
// there is NO access axis (a Storage grant is full RW only).
const STORAGE_GRANT = {
  subject: "usr-alice",
  createdAt: "2026-10-06T00:00:00Z",
  updatedAt: "2026-10-06T00:00:00Z",
};

const STORAGE_GROUP_GRANT = {
  subject: "group:grp-1",
  createdAt: "2026-10-06T00:00:00Z",
  updatedAt: "2026-10-06T01:00:00Z",
};

// api.RootGrantInheritance fixture: an ancestor space's grant row covers
// THIS space (§5.1 inheritance; the face renders the source facts
// verbatim).
const STORAGE_INHERITED = {
  subject: "usr-bob",
  sourceSpaceUid: "spc-parent",
  sourceSpaceName: "media",
  sourceSpacePath: "/srv/media",
};

// api.StorageSpaceView fixture for the import wizard's space options.
const SPACE = {
  uid: "spc-1",
  name: "vault",
  management: "Managed",
  availability: "Available",
  confirmedRevision: 0,
  observedRevision: 0,
  entityVersion: 1,
  drift: false,
  createdAt: "2026-10-06T00:00:00Z",
  updatedAt: "2026-10-06T00:00:00Z",
};

type Route = (url: string, method: string) => Response | undefined;

/** Opens the folder detail over a routed mock. */
async function openDetail(route: Route): Promise<HTMLDivElement> {
  fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
    const res = route(String(input), init?.method ?? "GET");
    if (res === undefined) throw new Error(`unexpected fetch ${String(input)} ${init?.method ?? "GET"}`);
    return res;
  });
  const root = document.createElement("div");
  document.body.append(root);
  renderSharingView(root);
  await until(() => root.querySelectorAll('[data-testid="sharing-folder-row"]').length === 1, "rows");
  (root.querySelector('[data-testid="sharing-folder-row"]') as HTMLTableRowElement).click();
  await until(() => root.querySelector('[data-testid="sharing-update-form"]') !== null, "update form");
  return root;
}

/** Routes the detail plane's reads (folder / bindings / conflicts / the
 * OWNING SPACE's storage grants). naslo-g30og: the grants family is routed
 * ALWAYS (empty views when the test passes null) because opening a detail
 * auto-loads the access matrix — a detail test that never looks at grants
 * still answers its fetch honestly.
 * naslo-rmmf (GAP-02): the grants read moved to the Core face
 * GET /api/v1/roots/<spaceUid>/grants — a RAW path (the roots client does
 * not rewrite), and the answer is {grants, inherited} (no spaceUid field,
 * `inherited` always present). */
function detailReads(
  folder: unknown,
  grantsView: Record<string, unknown> | null,
  folderGrantsView: Record<string, unknown> | null = null,
): Route {
  return (url, method) => {
    if (url === managerPath("/api/v1/sharing/folders") && method === "GET") {
      return jsonResponse(200, { folders: [FOLDER] });
    }
    if (url === managerPath("/api/v1/sharing/folders/shf-1") && method === "GET") {
      return jsonResponse(200, folder);
    }
    if (url === managerPath("/api/v1/sharing/folders/shf-1/bindings")) {
      return jsonResponse(200, { folderUid: "shf-1", bindings: [] });
    }
    if (url === managerPath("/api/v1/sharing/folders/shf-1/conflicts")) {
      return jsonResponse(200, { folderUid: "shf-1", warnings: [] });
    }
    if (url === "/api/v1/roots/spc-1/grants" && method === "GET") {
      return jsonResponse(200, grantsView ?? { grants: [], inherited: [] });
    }
    if (url === "/api/v1/roots/spc-1/folders/shf-1/grants" && method === "GET") {
      return jsonResponse(200, folderGrantsView ?? { grants: [] });
    }
    {
      const identity = identityRoute(url);
      if (identity !== undefined) return identity;
    }
    if (url === managerPath("/api/v1/sharing/instances")) {
      return jsonResponse(200, { instances: [SHARING_INSTANCE_SMB, SHARING_INSTANCE_NFS] });
    }
    if (url === managerPath("/api/v1/storage/spaces")) {
      return jsonResponse(200, { spaces: [SPACE] });
    }
    return undefined;
  };
}

/** The folder's own RW|RO override rows (naslo-0fohz contract shape). */
function folderGrantsOf(rows: Array<{ subject: string; access: "RW" | "RO" }>): Record<string, unknown> {
  return {
    grants: rows.map((r, i) => ({
      uid: `fgr-${i + 1}`,
      folderUid: "shf-1",
      subject: r.subject,
      access: r.access,
      createdAt: "2026-11-12T00:00:00Z",
      updatedAt: "2026-11-12T00:00:00Z",
    })),
  };
}

// The registered instances behind the binding form's protocol options
// (naslo-8rwsk): one SMB instance and one NFS instance — the operator
// sees the protocol tokens, the uids resolve internally.
const SHARING_INSTANCE_SMB = {
  instanceUid: "pin-smb000000000000000001", provider: "smb",
  creation: "NASCreated", identityState: "Confirmed",
  creationMarker: "/var/lib/naslo/sharing/smb.json",
  createdAt: "2026-11-12T00:00:00Z", updatedAt: "2026-11-12T00:00:00Z",
};
const SHARING_INSTANCE_NFS = {
  instanceUid: "pin-nfs000000000000000001", provider: "nfs",
  creation: "NASCreated", identityState: "Confirmed",
  creationMarker: "/var/lib/naslo/sharing/nfs.json",
  createdAt: "2026-11-12T00:00:00Z", updatedAt: "2026-11-12T00:00:00Z",
};

// naslo-0jxys: the identity directory behind the grant picker (ACTIVE
// users, groups; the grant form's subjects are picked by name, the uid
// stays an internal value on the row's data-subject).
const IDENTITY_DIRECTORY = {
  accounts: [
    { uid: "usr-alice", source: "LOCAL", type: "USER", name: "alice", state: "ACTIVE",
      createdAt: "2026-11-12T00:00:00Z", credentialEstablished: true, smbSupplied: false },
    { uid: "usr-ghost", source: "LOCAL", type: "USER", name: "ghost", state: "ACTIVE",
      createdAt: "2026-11-12T00:00:00Z", credentialEstablished: true, smbSupplied: false },
  ],
  groups: [
    { uid: "grp-1", name: "media", state: "ACTIVE", createdAt: "2026-11-12T00:00:00Z" },
  ],
};

/** Fresh-response factories (a Response body reads ONCE). */
function identityRoute(url: string): Response | undefined {
  if (url === "/api/v1/identity/accounts") return jsonResponse(200, IDENTITY_DIRECTORY);
  if (url === "/api/v1/identity/groups") {
    return jsonResponse(200, { groups: IDENTITY_DIRECTORY.groups });
  }
  return undefined;
}

beforeEach(() => {
	stubReauthTransport(fetchMock);
  fetchMock.mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
  for (const node of Array.from(document.body.children)) node.remove();
});

describe("sharing view: UpdateFolder control", () => {
  it("prefills from the read folder and PUTs the full replacement with If-Match", async () => {
    const updated = { ...FOLDER, name: "library-2", readOnly: true, entityVersion: 2 };
    let updatedFolder = FOLDER;
    // naslo-rmmf (GAP-02): the update lands on the Core face
    // PUT /api/v1/roots/<spaceUid>/folders/<folderUid> (raw path, no
    // manager rewrite) with If-Match = the read entityVersion.
    const route: Route = (url, method) => {
      if (url === "/api/v1/roots/spc-1/folders/shf-1" && method === "PUT") {
        if (updatedFolder.entityVersion === 2) {
          return jsonResponse(409, {
            error: { code: "DEPENDENCY_BLOCKED", message: "sharing: folder is already deleted" },
          });
        }
        updatedFolder = updated;
        return jsonResponse(200, updated);
      }
      return detailReads(updatedFolder, null)(url, method);
    };
    const root = await openDetail(route);

    // Prefill: the form starts from the server's answer, not blanks.
    const name = root.querySelector<HTMLInputElement>('[data-testid="sharing-update-name"]');
    const path = root.querySelector<HTMLInputElement>('[data-testid="sharing-update-path"]');
    const ro = root.querySelector<HTMLInputElement>('[data-testid="sharing-update-readonly"]');
    expect(name?.value).toBe("library");
    expect(path?.value).toBe("library");
    expect(ro?.checked).toBe(false);

    name!.value = "library-2";
    ro!.checked = true;
    (root.querySelector('[data-testid="sharing-update-submit"]') as HTMLButtonElement).click();

    await until(() => root.querySelector('[data-testid="sharing-folder-name"]')?.textContent === "library-2", "re-read");
    const put = callsTo("/api/v1/roots/spc-1/folders/shf-1").find((c) => c.init.method === "PUT");
    expect(put).toBeDefined();
    expect(headerOf(put!, IF_MATCH_HEADER_NAME)).toBe("1"); // the READ entityVersion
    expect(headerOf(put!, CSRF_HEADER_NAME)).toBe("csrf-abc-123");
    // FULL replacement: exactly five fields — the two untouched hidden
    // dims ride along with the folder's read values; no spaceUid, no uid.
    expect(bodyOf(put!)).toEqual({
      name: "library-2",
      path: "library",
      readOnly: true,
      protocolHidden: false,
      uiHidden: false,
    });
    // 写后必观察: the detail re-read after the write; exactly one PUT.
    expect(callsTo("/api/v1/roots/spc-1/folders/shf-1").filter((c) => c.init.method === "PUT").length).toBe(1);
    expect(callsTo(managerPath("/api/v1/sharing/folders/shf-1")).filter((c) => c.init.method === "GET").length)
      .toBeGreaterThanOrEqual(2);
  });

  it("surfaces a stale update verbatim and fills the three-column panel with B — no blind retry", async () => {
    // Another actor renamed the folder (version moved to 2) before this
    // window's submit landed.
    const elsewhere = { ...FOLDER, name: "renamed-elsewhere", entityVersion: 2 };
    let refused = false;
    const route: Route = (url, method) => {
      if (url === "/api/v1/roots/spc-1/folders/shf-1" && method === "PUT") {
        refused = true;
        return jsonResponse(409, {
          error: {
            code: "RESOURCE_VERSION_CONFLICT",
            message: "sharing: folder moved elsewhere",
            details: { expected: "1", current: "2" },
          },
        });
      }
      return detailReads(refused ? elsewhere : FOLDER, null)(url, method);
    };
    const root = await openDetail(route);
    (root.querySelector<HTMLInputElement>('[data-testid="sharing-update-name"]') as HTMLInputElement).value =
      "library-2";
    (root.querySelector('[data-testid="sharing-update-submit"]') as HTMLButtonElement).click();

    await until(() => root.querySelector('[data-testid="sharing-conflict-panel"]') !== null, "conflict panel");
    // The refusal is the server's verbatim answer.
    expect(root.querySelector('[data-testid="sharing-conflict-error"]')?.textContent).toBe(
      "Refused: RESOURCE_VERSION_CONFLICT — sharing: folder moved elsewhere",
    );
    // A(你所见) / B(当前实际, filled by the re-read) / C(本次修改 = THIS submit's values).
    expect(root.querySelector('[data-testid="sharing-conflict-col-original"]')?.textContent).toContain("1");
    expect(root.querySelector('[data-testid="sharing-conflict-col-current"]')?.textContent).toContain("2");
    expect(root.querySelector('[data-testid="sharing-conflict-col-current"]')?.textContent).toContain("Active");
    // The re-rendered detail above the panel carries B's full answer.
    expect(root.querySelector('[data-testid="sharing-folder-name"]')?.textContent).toBe("renamed-elsewhere");
    expect(root.querySelector('[data-testid="sharing-conflict-col-change"]')?.textContent).toContain("library-2");
    expect(root.querySelector('[data-testid="sharing-conflict-col-change"]')?.textContent).toContain("readOnly=false");
    // Exactly one submit — the client never blind-retries.
    expect(callsTo("/api/v1/roots/spc-1/folders/shf-1").filter((c) => c.init.method === "PUT").length).toBe(1);
  });

  it("surfaces a tombstone update as typed DEPENDENCY_BLOCKED verbatim, without the conflict panel", async () => {
    const route: Route = (url, method) => {
      if (url === "/api/v1/roots/spc-1/folders/shf-1" && method === "PUT") {
        return jsonResponse(409, {
          error: { code: "DEPENDENCY_BLOCKED", message: "sharing: folder is already deleted" },
        });
      }
      return detailReads(FOLDER, null)(url, method);
    };
    const root = await openDetail(route);
    (root.querySelector('[data-testid="sharing-update-submit"]') as HTMLButtonElement).click();

    await until(() => root.querySelector('[data-testid="sharing-update-error"]') !== null, "update refusal");
    expect(root.querySelector('[data-testid="sharing-update-error"]')?.textContent).toBe(
      "Refused: DEPENDENCY_BLOCKED — sharing: folder is already deleted",
    );
    // Only a version conflict opens the three-column panel.
    expect(root.querySelector('[data-testid="sharing-conflict-panel"]')).toBeNull();
    expect(callsTo("/api/v1/roots/spc-1/folders/shf-1").filter((c) => c.init.method === "PUT").length).toBe(1);
  });
});

describe("sharing view: who can access this folder (naslo-0fohz access matrix)", () => {
  it("auto-loads BOTH lists with the detail open (naslo-g30og), renders the union matrix with effective access and sources by name", async () => {
    const route: Route = (url, method) => {
      const base = detailReads(
        FOLDER,
        { grants: [STORAGE_GRANT, STORAGE_GROUP_GRANT], inherited: [STORAGE_INHERITED] },
        folderGrantsOf([{ subject: "usr-alice", access: "RO" }, { subject: "usr-carol", access: "RW" }]),
      )(url, method);
      if (base !== undefined) return base;
      throw new Error(`unexpected fetch ${url} ${method}`);
    };
    const root = await openDetail(route);

    // Auto-load (naslo-g30og): opening the detail fetches the grants family
    // — no Load button stands between the operator and the access matrix.
    await until(() => callsTo("/api/v1/roots/spc-1/grants").length >= 1, "space grants read");
    await until(() => callsTo("/api/v1/roots/spc-1/folders/shf-1/grants").length >= 1, "folder grants read");
    expect(root.querySelector('[data-testid="sharing-grants-load"]')).toBeNull();

    // The union: alice (folder RO over her space grant), carol (folder RW
    // only), bob (inherited), grp-1 (space base) — sorted overrides first.
    await until(() => root.querySelectorAll('[data-testid="sharing-access-row"]').length === 4, "matrix rows");
    const rows = [...root.querySelectorAll('[data-testid="sharing-access-row"]')];
    expect(rows.map((r) => r.getAttribute("data-subject"))).toEqual([
      "usr-alice", "usr-carol", "group:grp-1", "usr-bob",
    ]);
    expect(rows.map((r) => r.getAttribute("data-effective"))).toEqual(["RO", "RW", "RW", "RW"]);
    expect(rows.map((r) => r.getAttribute("data-source"))).toEqual(["folder", "folder", "space", "inherited"]);
    // Subjects by NAME (uid internalization); the raw subject stays on
    // data-subject.
    expect(rows[0]?.textContent).toContain("alice");
    expect(rows[2]?.textContent).toContain("Group: media");
    expect(rows[3]?.textContent).toContain("bob");
    // Effective words: RW / RO verbatim; the effective cell carries them.
    expect(rows[0]?.querySelector('[data-testid="sharing-access-effective"]')?.textContent).toBe("RO");
    expect(rows[2]?.querySelector('[data-testid="sharing-access-effective"]')?.textContent).toBe("RW");
    // Sources: folder override (+ its fallback), inherited (with the
    // source space's name), space base.
    expect(rows[0]?.querySelector('[data-testid="sharing-access-source-folder"]')?.textContent).toBe(
      en["sharing.grants.source.folder"],
    );
    expect(rows[0]?.querySelector('[data-testid="sharing-access-fallback"]')?.textContent).toBe(
      en["sharing.grants.fallback"].replace("{source}", en["sharing.grants.source.space"]),
    );
    expect(rows[2]?.querySelector('[data-testid="sharing-access-source-space"]')?.textContent).toBe(
      en["sharing.grants.source.space"],
    );
    expect(rows[3]?.querySelector('[data-testid="sharing-access-source-inherited"]')?.textContent).toBe(
      en["sharing.grants.source.inherited"].replace("{space}", "media"),
    );
    // The scope note states the matrix semantics in user language.
    expect(root.querySelector('[data-testid="sharing-grants-scope"]')?.textContent).toBe(
      en["sharing.detail.grants.matrix.note"],
    );
  });

  it("flips a folder override to RO via setFolderGrant and re-reads the matrix", async () => {
    let flipped = false;
    const route: Route = (url, method) => {
      if (url === "/api/v1/roots/spc-1/folders/shf-1/grants" && method === "POST") {
        flipped = true;
        return jsonResponse(201, {
          uid: "fgr-9", folderUid: "shf-1", subject: "usr-alice", access: "RO",
          createdAt: "2026-11-12T01:00:00Z", updatedAt: "2026-11-12T01:00:00Z",
        });
      }
      return detailReads(
        FOLDER,
        { grants: [STORAGE_GRANT], inherited: [] },
        folderGrantsOf([flipped ? { subject: "usr-alice", access: "RO" } : { subject: "usr-alice", access: "RW" }]),
      )(url, method);
    };
    const root = await openDetail(route);
    await until(() => root.querySelectorAll('[data-testid="sharing-access-row"]').length === 1, "matrix row");
    expect(root.querySelector('[data-testid="sharing-access-row"]')?.getAttribute("data-effective")).toBe("RW");

    // Set read-only: the upsert's 201 row is the write's own read-back;
    // the matrix re-read is what renders next.
    (root.querySelector('[data-testid="sharing-access-ro"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="sharing-access-row"]')?.getAttribute("data-effective") === "RO", "re-read RO");
    const post = callsTo("/api/v1/roots/spc-1/folders/shf-1/grants").find((c) => c.init.method === "POST");
    expect(post).toBeDefined();
    expect(headerOf(post!, CSRF_HEADER_NAME)).toBe("csrf-abc-123");
    expect(bodyOf(post!)).toEqual({ subject: "usr-alice", access: "RO" });
    expect(callsTo("/api/v1/roots/spc-1/folders/shf-1/grants").filter((c) => c.init.method === "POST").length).toBe(1);
  });

  it("clears a folder override after the normal-tier confirm — the subject falls back to the space base", async () => {
    let cleared = false;
    const route: Route = (url, method) => {
      if (url === "/api/v1/roots/spc-1/folders/shf-1/grants/usr-alice" && method === "DELETE") {
        cleared = true;
        return new Response(null, { status: 204 });
      }
      return detailReads(
        FOLDER,
        { grants: [STORAGE_GRANT], inherited: [] },
        folderGrantsOf(cleared ? [] : [{ subject: "usr-alice", access: "RO" }]),
      )(url, method);
    };
    const root = await openDetail(route);
    await until(() => root.querySelectorAll('[data-testid="sharing-access-row"]').length === 1, "matrix row");

    (root.querySelector('[data-testid="sharing-access-clear"]') as HTMLButtonElement).click();
    // Normal-tier confirm dialog → Confirm.
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();

    // 写后必观察: the re-read brings the fallback state home — the row's
    // source becomes the space grant (still authorized, base RW).
    await until(() => root.querySelector('[data-testid="sharing-access-row"]')?.getAttribute("data-source") === "space", "fallback re-read");
    const del = callsTo("/api/v1/roots/spc-1/folders/shf-1/grants/usr-alice").find((c) => c.init.method === "DELETE");
    expect(del).toBeDefined();
    expect(del!.init.body).toBeUndefined();
    expect(callsTo("/api/v1/roots/spc-1/folders/shf-1/grants").filter((c) => c.init.method === "GET").length)
      .toBeGreaterThanOrEqual(2);
  });

  it("surfaces a stale clear (typed NOT_FOUND) verbatim and still re-reads — never a silent success", async () => {
    const route: Route = (url, method) => {
      if (url === "/api/v1/roots/spc-1/folders/shf-1/grants/usr-alice" && method === "DELETE") {
        return jsonResponse(404, { error: { code: "NOT_FOUND", message: "folder grant row not found" } });
      }
      return detailReads(
        FOLDER,
        { grants: [STORAGE_GRANT], inherited: [] },
        folderGrantsOf([{ subject: "usr-alice", access: "RO" }]),
      )(url, method);
    };
    const root = await openDetail(route);
    await until(() => root.querySelectorAll('[data-testid="sharing-access-row"]').length === 1, "matrix row");
    (root.querySelector('[data-testid="sharing-access-clear"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();

    await until(() => root.querySelector('[data-testid="sharing-grant-error"]') !== null, "clear refusal");
    expect(root.querySelector('[data-testid="sharing-grant-error"]')?.textContent).toBe(
      "Refused: NOT_FOUND — folder grant row not found",
    );
    expect(callsTo("/api/v1/roots/spc-1/folders/shf-1/grants/usr-alice").filter((c) => c.init.method === "DELETE").length)
      .toBe(1);
  });

  it("adds folder overrides through the picker with the per-subject RW|RO switch (setFolderGrant)", async () => {
    let created = false;
    const route: Route = (url, method) => {
      if (url === "/api/v1/roots/spc-1/folders/shf-1/grants" && method === "POST") {
        created = true;
        return jsonResponse(201, {
          uid: "fgr-7", folderUid: "shf-1", subject: "usr-ghost", access: "RO",
          createdAt: "2026-11-12T02:00:00Z", updatedAt: "2026-11-12T02:00:00Z",
        });
      }
      const base = detailReads(
        FOLDER,
        { grants: [], inherited: [] },
        folderGrantsOf(created ? [{ subject: "usr-ghost", access: "RO" }] : []),
      )(url, method);
      if (base !== undefined) return base;
      throw new Error(`unexpected fetch ${url} ${method}`);
    };
    const root = await openDetail(route);
    await until(() => root.querySelector('[data-testid="sharing-grants-empty"]') !== null, "empty matrix");
    expect(root.querySelector('[data-testid="sharing-grants-empty"]')?.textContent).toBe(
      en["sharing.detail.grants.matrixEmpty"],
    );

    // Pick ghost, flip his switch to RO, submit — the POST body carries
    // the per-subject access.
    await until(() => {
      const box = root.querySelector<HTMLInputElement>('[data-testid="sharing-grant-principal-usr-ghost"]');
      if (box === null) return false;
      box.checked = true;
      box.dispatchEvent(new Event("change"));
      const access = root.querySelector<HTMLSelectElement>('[data-testid="sharing-grant-access-usr-ghost"]');
      if (access === null) return false;
      access.value = "RO";
      access.dispatchEvent(new Event("change"));
      return true;
    }, "picker rows");
    expect(root.querySelector('[data-testid="sharing-grant-submit"]')?.hasAttribute("disabled")).toBe(false);
    (root.querySelector('[data-testid="sharing-grant-submit"]') as HTMLButtonElement).click();

    await until(() => root.querySelectorAll('[data-testid="sharing-access-row"]').length === 1, "matrix re-read");
    const row = root.querySelector('[data-testid="sharing-access-row"]');
    expect(row?.getAttribute("data-subject")).toBe("usr-ghost");
    expect(row?.getAttribute("data-effective")).toBe("RO");
    const post = callsTo("/api/v1/roots/spc-1/folders/shf-1/grants").find((c) => c.init.method === "POST");
    expect(post).toBeDefined();
    expect(bodyOf(post!)).toEqual({ subject: "usr-ghost", access: "RO" });
  });

  it("renders a set refusal verbatim (typed NOT_FOUND) — one submit per picked subject, no blind retry", async () => {
    const route: Route = (url, method) => {
      if (url === "/api/v1/roots/spc-1/folders/shf-1/grants" && method === "POST") {
        return jsonResponse(404, {
          error: { code: "NOT_FOUND", message: "referenced principal does not exist" },
        });
      }
      const base = detailReads(FOLDER, { grants: [], inherited: [] }, folderGrantsOf([]))(url, method);
      if (base !== undefined) return base;
      throw new Error(`unexpected fetch ${url} ${method}`);
    };
    const root = await openDetail(route);
    await until(() => root.querySelector('[data-testid="sharing-grants-empty"]') !== null, "empty grants");
    await until(() => {
      const box = root.querySelector<HTMLInputElement>('[data-testid="sharing-grant-principal-usr-ghost"]');
      if (box === null) return false;
      box.checked = true;
      box.dispatchEvent(new Event("change"));
      return true;
    }, "picker rows");
    (root.querySelector('[data-testid="sharing-grant-submit"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="sharing-grant-error"]') !== null, "grant refusal");
    expect(root.querySelector('[data-testid="sharing-grant-error"]')?.textContent).toBe(
      "Refused: NOT_FOUND — referenced principal does not exist",
    );
    expect(callsTo("/api/v1/roots/spc-1/folders/shf-1/grants").filter((c) => c.init.method === "POST").length)
      .toBe(1);
  });

  it("renders the space base row with the manage-on-space hint and no delete verb", async () => {
    const route = detailReads(FOLDER, { grants: [STORAGE_GROUP_GRANT], inherited: [] }, folderGrantsOf([]));
    const root = await openDetail(route);
    await until(() => root.querySelectorAll('[data-testid="sharing-access-row"]').length === 1, "matrix row");

    const row = root.querySelector('[data-testid="sharing-access-row"]')!;
    expect(row.getAttribute("data-source")).toBe("space");
    expect(row.querySelector('[data-testid="sharing-access-spacehint"]')?.textContent).toBe(
      en["sharing.grants.manageOnSpace"],
    );
    // The space base is NEVER deleted from the folder page.
    expect(row.querySelector('[data-testid="sharing-access-clear"]')).toBeNull();
    expect(row.querySelector('[data-testid="sharing-access-rw"]')).toBeNull();
    expect(row.querySelector('[data-testid="sharing-access-ro"]')).toBeNull();
  });
});

describe("sharing view: retired folder-grant legs (naslo-5ag6)", () => {
  it("never fetches the retired per-folder grant routes and renders no effective face", async () => {
    // naslo-rmmf (GAP-02): the space grants the view DOES read now live on
    // the Core face (GET /api/v1/roots/<spaceUid>/grants), so the mock
    // registers that route too — otherwise the view's grants section would
    // hit an unexpected fetch. The retired manager-plane folder-grant
    // routes stay unregistered and are asserted never fetched.
    // naslo-0fohz: the per-folder grant face is LIVE again on the Core
    // face (/api/v1/roots/<spaceUid>/folders/<folderUid>/grants) — the
    // mock registers it; what stays retired is the MANAGER-plane grant
    // twin (share_grants row model, naslo-oivm.4).
    const root = await openDetail(
      detailReads(FOLDER, { grants: [], inherited: [] }, folderGrantsOf([])),
    );
    await until(() => root.querySelector('[data-testid="sharing-grants-empty"]') !== null, "empty grants");
    expect(callsTo("/api/v1/roots/spc-1/folders/shf-1/grants").filter((c) => c.init.method === "GET").length)
      .toBe(1); // the live Core face is read

    // The retired endpoints (share_grants row model, naslo-oivm.4) answer
    // 404 in production — any fetch to them would have thrown
    // "unexpected fetch" above; assert the absence explicitly.
    expect(callsTo(managerPath("/api/v1/sharing/folders/shf-1/grants")).length).toBe(0);
    expect(
      calls().filter((c) => c.url.startsWith(managerPath("/api/v1/sharing/folders/shf-1/grants"))).length,
    ).toBe(0);
    // The per-folder effective query has no successor endpoint: the face
    // is gone, not faked.
    expect(root.querySelector('[data-testid="sharing-effective-form"]')).toBeNull();
    expect(root.querySelector('[data-testid="sharing-effective-result"]')).toBeNull();
  });
});

describe("sharing view: scope-note honesty", () => {
  it("retires the binding-toggle scope note — the control is real now", async () => {
    const root = await openDetail(detailReads(FOLDER, null));
    // The lzw verbs are real controls now: the toggle scope note is gone.
    expect(root.querySelector('[data-testid="sharing-binding-toggle-scope"]')).toBeNull();
    expect("sharing.detail.binding.toggleScope" in en).toBe(false);
    // The o8h verbs are real controls now: the old "not projected" note is gone.
    expect(root.querySelector('[data-testid="sharing-folder-perms-scope"]')).toBeNull();
    // No Disabled binding on the table → no available=no note either.
    expect(root.querySelector('[data-testid="sharing-binding-disabled-note"]')).toBeNull();
  });
});

describe("sharing view: binding toggle (naslo-lzw)", () => {
  // api.SharingBindingView fixtures in both server-recorded states.
  const BINDING_ENABLED = {
    uid: "shb-1",
    folderUid: "shf-1",
    protocol: "SMB",
    shareName: "library",
    accessSemantics: "NATIVE",
    status: "Enabled",
    entityVersion: 1,
    createdAt: "2026-10-06T00:00:00Z",
    updatedAt: "2026-10-06T00:00:00Z",
  };
  const BINDING_DISABLED = { ...BINDING_ENABLED, status: "Disabled", entityVersion: 2 };

  /** Detail reads with a variable bindings answer (the toggle tests flip
   * the stored fact server-side). */
  function detailWithBindings(folder: unknown, bindings: unknown[]): Route {
    return (url, method) => {
      if (url === managerPath("/api/v1/sharing/folders") && method === "GET") {
        return jsonResponse(200, { folders: [FOLDER] });
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-1") && method === "GET") {
        return jsonResponse(200, folder);
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-1/bindings")) {
        return jsonResponse(200, { folderUid: "shf-1", bindings });
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-1/conflicts")) {
        return jsonResponse(200, { folderUid: "shf-1", warnings: [] });
      }
      return undefined;
    };
  }

  it("disables an Enabled row: POST disable with the read version as If-Match, re-read, available=no note", async () => {
    let disabled = false;
    const route: Route = (url, method) => {
      if (url === managerPath("/api/v1/sharing/folders/shf-1/bindings/shb-1/disable") && method === "POST") {
        disabled = true;
        return jsonResponse(200, BINDING_DISABLED);
      }
      return detailWithBindings(FOLDER, disabled ? [BINDING_DISABLED] : [BINDING_ENABLED])(url, method);
    };
    const root = await openDetail(route);
    await until(() => root.querySelector('[data-testid="sharing-binding-row"]') !== null, "binding row");

    // The arm follows the server-recorded status: Enabled → Disable.
    const toggle = root.querySelector('[data-testid="sharing-binding-toggle"]') as HTMLButtonElement;
    expect(toggle?.textContent).toBe(en["sharing.detail.binding.disable"]);
    // No Disabled row yet → no available=no note.
    expect(root.querySelector('[data-testid="sharing-binding-disabled-note"]')).toBeNull();

    toggle.click();
    // Normal-tier confirm dialog → Confirm.
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();

    // 写后必观察: the re-read brings the Disabled row home.
    await until(() => root.querySelector('[data-testid="sharing-binding-status"]')?.textContent === "Disabled",
      "re-read status");
    const post = callsTo(managerPath("/api/v1/sharing/folders/shf-1/bindings/shb-1/disable")).find((c) => c.init.method === "POST");
    expect(post).toBeDefined();
    expect(headerOf(post!, IF_MATCH_HEADER_NAME)).toBe("1"); // the READ entityVersion
    expect(headerOf(post!, CSRF_HEADER_NAME)).toBe("csrf-abc-123");
    expect(post!.init.body).toBeUndefined(); // no request body
    expect(callsTo(managerPath("/api/v1/sharing/folders/shf-1/bindings/shb-1/disable")).filter((c) => c.init.method === "POST").length)
      .toBe(1); // exactly one submit
    // The disabled row states the available semantics; the arm flipped.
    expect(root.querySelector('[data-testid="sharing-binding-disabled-note"]')?.textContent).toBe(
      en["sharing.detail.binding.disabledNote"],
    );
    expect(
      (root.querySelector('[data-testid="sharing-binding-toggle"]') as HTMLButtonElement).textContent,
    ).toBe(en["sharing.detail.binding.enable"]);
  });

  it("enables a Disabled row: POST enable with the read version as If-Match and re-reads", async () => {
    let enabled = false;
    const route: Route = (url, method) => {
      if (url === managerPath("/api/v1/sharing/folders/shf-1/bindings/shb-1/enable") && method === "POST") {
        enabled = true;
        return jsonResponse(200, BINDING_ENABLED);
      }
      return detailWithBindings(FOLDER, enabled ? [BINDING_ENABLED] : [BINDING_DISABLED])(url, method);
    };
    const root = await openDetail(route);
    await until(() => root.querySelector('[data-testid="sharing-binding-row"]') !== null, "binding row");

    // Disabled row → the available=no note is present up front.
    expect(root.querySelector('[data-testid="sharing-binding-disabled-note"]')?.textContent).toBe(
      en["sharing.detail.binding.disabledNote"],
    );
    const toggle = root.querySelector('[data-testid="sharing-binding-toggle"]') as HTMLButtonElement;
    expect(toggle?.textContent).toBe(en["sharing.detail.binding.enable"]);
    toggle.click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();

    await until(() => root.querySelector('[data-testid="sharing-binding-status"]')?.textContent === "Enabled",
      "re-read status");
    const post = callsTo(managerPath("/api/v1/sharing/folders/shf-1/bindings/shb-1/enable")).find((c) => c.init.method === "POST");
    expect(post).toBeDefined();
    expect(headerOf(post!, IF_MATCH_HEADER_NAME)).toBe("2"); // the Disabled row's read version
    expect(callsTo(managerPath("/api/v1/sharing/folders/shf-1/bindings/shb-1/enable")).filter((c) => c.init.method === "POST").length)
      .toBe(1);
    // The note is fact-tied: no Disabled row → gone.
    expect(root.querySelector('[data-testid="sharing-binding-disabled-note"]')).toBeNull();
  });

  it("renders the refuse-toggle 409 DEPENDENCY_BLOCKED verbatim with the stored-double-fact note — re-read, no blind retry", async () => {
    // The double fact: the domain flip is ALREADY STORED (the read-back
    // answers Enabled) while the protocol apply confirmed it did not follow.
    // The row renders Disabled before the attempt (that is why the user
    // clicked Enable) and Enabled after it (the stored, never-rolled-back
    // fact).
    let attempted = false;
    const route: Route = (url, method) => {
      if (url === managerPath("/api/v1/sharing/folders/shf-1/bindings/shb-1/enable") && method === "POST") {
        attempted = true;
        return jsonResponse(409, {
          error: {
            code: "DEPENDENCY_BLOCKED",
            message: 'smb: class "reload" exited 1: load failed: parameter error',
            details: { class: "reload" },
          },
        });
      }
      // Before the attempt: the user's stale view (Disabled); after it: the
      // stored fact the re-read brings home (Enabled).
      return detailWithBindings(FOLDER, [attempted ? BINDING_ENABLED : BINDING_DISABLED])(url, method);
    };
    const root = await openDetail(route);
    await until(() => root.querySelector('[data-testid="sharing-binding-row"]') !== null, "binding row");
    expect(
      (root.querySelector('[data-testid="sharing-binding-toggle"]') as HTMLButtonElement).textContent,
    ).toBe(en["sharing.detail.binding.enable"]);
    (root.querySelector('[data-testid="sharing-binding-toggle"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();

    await until(() => root.querySelector('[data-testid="sharing-binding-toggle-error"]') !== null, "toggle refusal");
    expect(root.querySelector('[data-testid="sharing-binding-toggle-error"]')?.textContent).toBe(
      'Refused: DEPENDENCY_BLOCKED — smb: class "reload" exited 1: load failed: parameter error',
    );
    expect(root.querySelector('[data-testid="sharing-binding-toggle-fact"]')?.textContent).toBe(
      en["sharing.detail.binding.toggle.blockedNote"],
    );
    // The re-read still ran (the refusal never skips the observation face)
    // and carries the stored fact: the row now answers Enabled.
    await until(
      () => root.querySelector('[data-testid="sharing-binding-status"]')?.textContent === "Enabled",
      "stored-fact re-read",
    );
    expect(callsTo(managerPath("/api/v1/sharing/folders/shf-1/bindings")).filter((c) => c.init.method === "GET").length)
      .toBeGreaterThanOrEqual(2); // initial + post-refusal re-read
    // Exactly one POST — the refusal is rendered, not retried.
    expect(callsTo(managerPath("/api/v1/sharing/folders/shf-1/bindings/shb-1/enable")).filter((c) => c.init.method === "POST").length)
      .toBe(1);
  });

  it("renders an Apply baseline drift 409 verbatim and re-reads for the current answer — no blind retry", async () => {
    // smb Control.Apply: the managed config changed outside this submission;
    // the write was refused zero-touch. The rows below are the current answer.
    let reads = 0;
    const route: Route = (url, method) => {
      if (url === managerPath("/api/v1/sharing/folders/shf-1/bindings/shb-1/disable") && method === "POST") {
        return jsonResponse(409, {
          error: {
            code: "RESOURCE_VERSION_CONFLICT",
            message:
              'smb apply: the managed config at "/var/lib/naslo/smb/smb.conf" changed outside this submission (expected baseline "sha256:aaa", observed "sha256:bbb"); the stale submission is refused — re-observe and resubmit on the current generation',
            details: { path: "/var/lib/naslo/smb/smb.conf", observedDigest: "sha256:bbb" },
          },
        });
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-1/bindings")) reads += 1;
      return detailWithBindings(FOLDER, [BINDING_ENABLED])(url, method);
    };
    const root = await openDetail(route);
    await until(() => root.querySelector('[data-testid="sharing-binding-row"]') !== null, "binding row");
    (root.querySelector('[data-testid="sharing-binding-toggle"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();

    await until(() => root.querySelector('[data-testid="sharing-binding-toggle-error"]') !== null, "toggle refusal");
    expect(root.querySelector('[data-testid="sharing-binding-toggle-error"]')?.textContent).toContain(
      "changed outside this submission",
    );
    expect(root.querySelector('[data-testid="sharing-binding-toggle-fact"]')?.textContent).toBe(
      en["sharing.detail.binding.toggle.staleNote"],
    );
    // The re-read ran after the refusal (the fresh rows ARE answer B).
    expect(reads).toBeGreaterThanOrEqual(2);
    expect(callsTo(managerPath("/api/v1/sharing/folders/shf-1/bindings/shb-1/disable")).filter((c) => c.init.method === "POST").length)
      .toBe(1);
  });

  it("renders an unobservable outcome 503 OPERATION_UNCERTAIN verbatim and re-observes — never replays", async () => {
    const route: Route = (url, method) => {
      if (url === managerPath("/api/v1/sharing/folders/shf-1/bindings/shb-1/enable") && method === "POST") {
        return jsonResponse(503, {
          error: {
            code: "OPERATION_UNCERTAIN",
            message:
              "smb apply outcome for binding shb-1: unknown (reload outcome unobservable (timeout); re-observe, never replay the reload)",
            details: { bindingUid: "shb-1", state: "unknown" },
          },
        });
      }
      return detailWithBindings(FOLDER, [BINDING_DISABLED])(url, method);
    };
    const root = await openDetail(route);
    await until(() => root.querySelector('[data-testid="sharing-binding-row"]') !== null, "binding row");
    (root.querySelector('[data-testid="sharing-binding-toggle"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();

    await until(() => root.querySelector('[data-testid="sharing-binding-toggle-error"]') !== null, "toggle refusal");
    expect(root.querySelector('[data-testid="sharing-binding-toggle-error"]')?.textContent).toBe(
      "Refused: OPERATION_UNCERTAIN — smb apply outcome for binding shb-1: unknown (reload outcome unobservable (timeout); re-observe, never replay the reload)",
    );
    expect(root.querySelector('[data-testid="sharing-binding-toggle-fact"]')?.textContent).toBe(
      en["sharing.detail.binding.toggle.uncertainNote"],
    );
    // T6: one submission, then observation only.
    expect(callsTo(managerPath("/api/v1/sharing/folders/shf-1/bindings/shb-1/enable")).filter((c) => c.init.method === "POST").length)
      .toBe(1);
    expect(callsTo(managerPath("/api/v1/sharing/folders/shf-1/bindings")).filter((c) => c.init.method === "GET").length)
      .toBeGreaterThanOrEqual(2);
  });
});

describe("sharing view: binding delete (naslo-bw2s3)", () => {
  // api.SharingBindingView fixture in the server-recorded Disabled state
  // (deletion is a separate verb from the serving fact — it applies to
  // Enabled and Disabled rows alike).
  const BINDING_DISABLED = {
    uid: "shb-1",
    folderUid: "shf-1",
    protocol: "SMB",
    shareName: "library",
    accessSemantics: "NATIVE",
    status: "Disabled",
    entityVersion: 2,
    createdAt: "2026-10-06T00:00:00Z",
    updatedAt: "2026-10-06T00:00:00Z",
  };

  // api.SharingBindingDeleteView receipt fixture (sharing.go:131-141).
  const DELETE_RECEIPT = {
    bindingUid: "shb-1",
    folderUid: "shf-1",
    drain: { state: "drained", share: "library", detail: "smb share library revoked; 1 connection closed" },
    lastBindingDisposition: {
      protocol: "SMB",
      providerKind: "smb",
      instances: [
        { instanceUid: "pin-smb000000000000000001", provider: "smb", creation: "NASCreated", disposition: "stopped" },
      ],
    },
  };

  /** Detail reads with a variable bindings answer (the delete tests empty
   * the stored fact server-side). */
  function detailWithBindings(bindings: unknown[]): Route {
    return (url, method) => {
      if (url === managerPath("/api/v1/sharing/folders") && method === "GET") {
        return jsonResponse(200, { folders: [FOLDER] });
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-1") && method === "GET") {
        return jsonResponse(200, FOLDER);
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-1/bindings")) {
        return jsonResponse(200, { folderUid: "shf-1", bindings });
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-1/conflicts")) {
        return jsonResponse(200, { folderUid: "shf-1", warnings: [] });
      }
      return undefined;
    };
  }

  it("deletes a row after the normal-tier confirm: DELETE with the read version as If-Match, re-read empties the table, receipt verbatim", async () => {
    let deleted = false;
    const route: Route = (url, method) => {
      if (url === managerPath("/api/v1/sharing/folders/shf-1/bindings/shb-1") && method === "DELETE") {
        deleted = true;
        return jsonResponse(200, DELETE_RECEIPT);
      }
      return detailWithBindings(deleted ? [] : [BINDING_DISABLED])(url, method);
    };
    const root = await openDetail(route);
    await until(() => root.querySelector('[data-testid="sharing-binding-row"]') !== null, "binding row");

    const del = root.querySelector('[data-testid="sharing-binding-delete"]') as HTMLButtonElement;
    expect(del?.textContent).toBe(en["sharing.detail.binding.delete"]);

    del.click();
    // Normal-tier confirm dialog → Confirm.
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();

    // 写后必观察: the re-read brings the empty table home.
    await until(() => root.querySelector('[data-testid="sharing-bindings-empty"]') !== null, "empty bindings");
    const delCall = callsTo(managerPath("/api/v1/sharing/folders/shf-1/bindings/shb-1")).find(
      (c) => c.init.method === "DELETE",
    );
    expect(delCall).toBeDefined();
    expect(headerOf(delCall!, IF_MATCH_HEADER_NAME)).toBe("2"); // the READ entityVersion
    expect(headerOf(delCall!, CSRF_HEADER_NAME)).toBe("csrf-abc-123");
    expect(delCall!.init.body).toBeUndefined(); // no request body
    expect(callsTo(managerPath("/api/v1/sharing/folders/shf-1/bindings/shb-1")).filter((c) => c.init.method === "DELETE").length)
      .toBe(1); // exactly one submit
    // The removal receipt renders VERBATIM: the three-state drain words +
    // the last-binding disposition assessment (evidence, never a gloss).
    const receipt = root.querySelector('[data-testid="sharing-binding-delete-receipt"]');
    expect(receipt?.textContent).toContain("drained");
    expect(receipt?.textContent).toContain("library");
    expect(receipt?.textContent).toContain("smb share library revoked; 1 connection closed");
    // naslo-mu545 实例内部化: the receipt names the backend PRODUCT, never
    // the pin- uid; the disposition word stays verbatim (evidence).
    const disposition = root.querySelector('[data-testid="sharing-binding-delete-disposition"]');
    expect(disposition?.textContent).toContain("SMB");
    expect(disposition?.textContent).toContain("Samba");
    expect(disposition?.textContent).not.toContain("pin-");
    expect(disposition?.textContent).toContain("stopped");
  });

  it("canceling the confirm sends nothing", async () => {
    const route: Route = (url, method) => {
      if (url === managerPath("/api/v1/sharing/folders/shf-1/bindings/shb-1") && method === "DELETE") {
        return jsonResponse(200, DELETE_RECEIPT);
      }
      return detailWithBindings([BINDING_DISABLED])(url, method);
    };
    const root = await openDetail(route);
    await until(() => root.querySelector('[data-testid="sharing-binding-row"]') !== null, "binding row");
    (root.querySelector('[data-testid="sharing-binding-delete"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-cancel"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-cancel"]') as HTMLButtonElement).click();
    await new Promise((r) => setTimeout(r, 20));
    expect(callsTo(managerPath("/api/v1/sharing/folders/shf-1/bindings/shb-1")).filter((c) => c.init.method === "DELETE").length)
      .toBe(0);
    // The row is still on the table.
    expect(root.querySelector('[data-testid="sharing-binding-row"]')).not.toBeNull();
  });

  it("surfaces a stale delete as typed RESOURCE_VERSION_CONFLICT verbatim and still re-reads — never a blind retry", async () => {
    const route: Route = (url, method) => {
      if (url === managerPath("/api/v1/sharing/folders/shf-1/bindings/shb-1") && method === "DELETE") {
        return jsonResponse(409, {
          error: {
            code: "RESOURCE_VERSION_CONFLICT",
            message: "sharing: binding moved",
            details: { expected: "2", current: "7" },
          },
        });
      }
      return detailWithBindings([BINDING_DISABLED])(url, method);
    };
    const root = await openDetail(route);
    await until(() => root.querySelector('[data-testid="sharing-binding-row"]') !== null, "binding row");
    (root.querySelector('[data-testid="sharing-binding-delete"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();

    await until(() => root.querySelector('[data-testid="sharing-binding-delete-error"]') !== null, "delete refusal");
    expect(root.querySelector('[data-testid="sharing-binding-delete-error"]')?.textContent).toBe(
      "Refused: RESOURCE_VERSION_CONFLICT — sharing: binding moved",
    );
    // No receipt on a refusal; the re-read still ran (写后必观察).
    expect(root.querySelector('[data-testid="sharing-binding-delete-receipt"]')).toBeNull();
    expect(callsTo(managerPath("/api/v1/sharing/folders/shf-1/bindings")).filter((c) => c.init.method === "GET").length)
      .toBeGreaterThanOrEqual(2);
    // One submission only — re-deciding on the fresh rows is the user's call.
    expect(callsTo(managerPath("/api/v1/sharing/folders/shf-1/bindings/shb-1")).filter((c) => c.init.method === "DELETE").length)
      .toBe(1);
    // The row is still on the table (the delete was refused).
    expect(root.querySelector('[data-testid="sharing-binding-row"]')).not.toBeNull();
  });
});

describe("sharing view: status labels (naslo-7m82 ③, qna/07 §I.3)", () => {
  // The sharingAdmin folder.status / binding.status frozen vocabulary gets
  // localized labels; the raw wire word stays on the row's data-status
  // attribute; a word OUTSIDE the vocabulary renders verbatim (never
  // masked). The en labels coincide with the wire words by design, so the
  // labelization pins live on the zh locale and on data-status.
  const UNKNOWN_FOLDER = { ...FOLDER, uid: "shf-9", name: "weird", status: "Migrating" };

  const BINDING_ENABLED = {
    uid: "shb-1",
    folderUid: "shf-1",
    protocol: "SMB",
    shareName: "library",
    accessSemantics: "NATIVE",
    status: "Enabled",
    entityVersion: 1,
    createdAt: "2026-10-06T00:00:00Z",
    updatedAt: "2026-10-06T00:00:00Z",
  };

  function listRoute(folder: unknown): Route {
    return (url, method) => {
      if (url === managerPath("/api/v1/sharing/folders") && method === "GET") {
        return jsonResponse(200, { folders: [folder] });
      }
      return undefined;
    };
  }

  function detailRoute(bindings: unknown[]): Route {
    return (url, method) => {
      if (url === managerPath("/api/v1/sharing/folders") && method === "GET") {
        return jsonResponse(200, { folders: [FOLDER] });
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-1") && method === "GET") {
        return jsonResponse(200, FOLDER);
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-1/bindings")) {
        return jsonResponse(200, { folderUid: "shf-1", bindings });
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-1/conflicts")) {
        return jsonResponse(200, { folderUid: "shf-1", warnings: [] });
      }
      return undefined;
    };
  }

  async function mount(route: Route): Promise<HTMLDivElement> {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const res = route(String(input), init?.method ?? "GET");
      if (res === undefined) throw new Error(`unexpected fetch ${String(input)}`);
      return res;
    });
    const root = document.createElement("div");
    document.body.append(root);
    renderSharingView(root);
    await until(() => root.querySelectorAll('[data-testid="sharing-folder-row"]').length === 1, "rows");
    return root;
  }

  afterEach(() => {
    languageStore.setState({ locale: "en" });
  });

  it("folder status: raw word on data-status, zh label localized", async () => {
    const root = await mount(listRoute(FOLDER));
    const cell = root.querySelector('[data-testid="sharing-folder-status"]');
    expect(cell?.getAttribute("data-status")).toBe("Active");
    expect(cell?.textContent).toBe(en["labels.folderState.Active"]);
    languageStore.setState({ locale: "zh" });
    const zhRoot = await mount(listRoute(FOLDER));
    const zhCell = zhRoot.querySelector('[data-testid="sharing-folder-status"]');
    expect(zhCell?.textContent).toBe(zh["labels.folderState.Active"]);
  });

  it("binding status: raw word on data-status, zh label localized", async () => {
    const root = await mount(detailRoute([BINDING_ENABLED]));
    (root.querySelector('[data-testid="sharing-folder-row"]') as HTMLTableRowElement).click();
    await until(() => root.querySelector('[data-testid="sharing-binding-row"]') !== null, "binding row");
    const cell = root.querySelector('[data-testid="sharing-binding-status"]');
    expect(cell?.getAttribute("data-status")).toBe("Enabled");
    expect(cell?.textContent).toBe(en["labels.bindingState.Enabled"]);
    languageStore.setState({ locale: "zh" });
    const zhRoot = await mount(detailRoute([BINDING_ENABLED]));
    (zhRoot.querySelector('[data-testid="sharing-folder-row"]') as HTMLTableRowElement).click();
    await until(() => zhRoot.querySelector('[data-testid="sharing-binding-row"]') !== null, "binding row zh");
    expect(zhRoot.querySelector('[data-testid="sharing-binding-status"]')?.textContent)
      .toBe(zh["labels.bindingState.Enabled"]);
  });

  it("an out-of-vocabulary status word renders verbatim, never masked", async () => {
    const root = await mount(listRoute(UNKNOWN_FOLDER));
    const cell = root.querySelector('[data-testid="sharing-folder-status"]');
    expect(cell?.getAttribute("data-status")).toBe("Migrating");
    expect(cell?.textContent).toBe("Migrating");
  });
});

describe("sharing view: import wizard input preservation (naslo-j1j)", () => {
  /** Opens the import wizard with the space list still in flight; the
   * returned releaser resolves that fetch — the re-render trigger. */
  async function openImportWithDeferredSpaces(): Promise<{
    root: HTMLDivElement;
    releaseSpaces: (res: Response) => void;
  }> {
    let releaseSpaces: (res: Response) => void = () => {};
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === managerPath("/api/v1/sharing/folders") && method === "GET") {
        return jsonResponse(200, { folders: [] });
      }
      if (url === managerPath("/api/v1/storage/spaces") && method === "GET") {
        return new Promise<Response>((resolve) => {
          releaseSpaces = resolve;
        });
      }
      throw new Error(`unexpected fetch ${url} ${method}`);
    });
    const root = document.createElement("div");
    document.body.append(root);
    renderSharingView(root);
    await until(() => root.querySelector('[data-testid="sharing-import-open"]') !== null, "import button");
    (root.querySelector('[data-testid="sharing-import-open"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="sharing-import-form"]') !== null, "import form");
    return { root, releaseSpaces: (res: Response) => releaseSpaces(res) };
  }

  function spaceOptionsLoaded(root: HTMLDivElement): boolean {
    return root.querySelector<HTMLSelectElement>('[data-testid="sharing-import-space"]')?.options.length === 1;
  }

  it("preserves in-progress name/path/readonly across the space-list re-render", async () => {
    const { root, releaseSpaces } = await openImportWithDeferredSpaces();

    // The user types while the space list is still in flight.
    const name = root.querySelector<HTMLInputElement>('[data-testid="sharing-import-name"]') as HTMLInputElement;
    const path = root.querySelector<HTMLInputElement>('[data-testid="sharing-import-path"]') as HTMLInputElement;
    const ro = root.querySelector<HTMLInputElement>('[data-testid="sharing-import-readonly"]') as HTMLInputElement;
    name.value = "library";
    path.value = "media/books";
    ro.checked = true;

    // The space list arrives → the view re-renders.
    releaseSpaces(jsonResponse(200, { spaces: [SPACE] }));
    await until(() => spaceOptionsLoaded(root), "space options");

    // The re-render replaced the nodes — preservation is by value, not by
    // node identity.
    const name2 = root.querySelector<HTMLInputElement>('[data-testid="sharing-import-name"]') as HTMLInputElement;
    const path2 = root.querySelector<HTMLInputElement>('[data-testid="sharing-import-path"]') as HTMLInputElement;
    const ro2 = root.querySelector<HTMLInputElement>('[data-testid="sharing-import-readonly"]') as HTMLInputElement;
    expect(name2).not.toBe(name);
    expect(name2.value).toBe("library");
    expect(path2.value).toBe("media/books");
    expect(ro2.checked).toBe(true);
  });

  it("renders the wizard defaults when nothing was in flight", async () => {
    const { root, releaseSpaces } = await openImportWithDeferredSpaces();

    releaseSpaces(jsonResponse(200, { spaces: [SPACE] }));
    await until(() => spaceOptionsLoaded(root), "space options");

    expect(root.querySelector<HTMLInputElement>('[data-testid="sharing-import-name"]')?.value).toBe("");
    expect(root.querySelector<HTMLInputElement>('[data-testid="sharing-import-path"]')?.value).toBe("");
    expect(root.querySelector<HTMLInputElement>('[data-testid="sharing-import-readonly"]')?.checked).toBe(false);
  });
});

describe("sharing view: hidden dimensions (naslo-e55, qna/02 B10)", () => {
  // The NAS UI dimension: a uiHidden folder must not appear in the default
  // list; the protocol dimension never filters the list.
  const VISIBLE = { ...FOLDER };
  const UI_HIDDEN = { ...FOLDER, uid: "shf-2", name: "zsecret", path: "secret", uiHidden: true };
  const PROTO_HIDDEN = { ...FOLDER, uid: "shf-3", name: "astealth", path: "stealth", protocolHidden: true };

  function listRoute(): Route {
    return (url, method) => {
      if (url === managerPath("/api/v1/sharing/folders") && method === "GET") {
        return jsonResponse(200, { folders: [PROTO_HIDDEN, VISIBLE, UI_HIDDEN] });
      }
      return undefined;
    };
  }

  function hiddenRow(root: HTMLElement): HTMLElement | null {
    return root.querySelector('[data-testid="sharing-folders-hidden-note"]');
  }

  it("lists only non-ui-hidden folders by default, states the hidden count, and the toggle reveals them", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const res = listRoute()(String(input), init?.method ?? "GET");
      if (res === undefined) throw new Error(`unexpected fetch ${String(input)}`);
      return res;
    });
    const root = document.createElement("div");
    document.body.append(root);
    renderSharingView(root);
    await until(() => root.querySelectorAll('[data-testid="sharing-folder-row"]').length === 2, "visible rows");

    // Default filter: the uiHidden row is out, the protocol-hidden row (a
    // DIFFERENT dimension) stays listed — the dims never cross-filter.
    const names = () =>
      Array.from(root.querySelectorAll('[data-testid="sharing-folder-row"]')).map(
        (r) => r.querySelector("td")?.textContent,
      );
    expect(names()).toEqual(["astealth", "library"]);
    // Honest absence: the filtered-out count is stated, not swallowed.
    expect(hiddenRow(root)?.textContent).toContain("1");
    expect(hiddenRow(root)?.textContent).toContain("hidden in the NAS UI");

    // The explicit toggle is the only way the hidden row comes back.
    (root.querySelector('[data-testid="sharing-folders-show-hidden"]') as HTMLInputElement).checked = true;
    (root.querySelector('[data-testid="sharing-folders-show-hidden"]') as HTMLInputElement)
      .dispatchEvent(new Event("change"));
    await until(() => root.querySelectorAll('[data-testid="sharing-folder-row"]').length === 3, "all rows");
    expect(names()).toEqual(["astealth", "library", "zsecret"]);
    expect(hiddenRow(root)).toBeNull();
  });

  it("reads both hidden dimensions back on the detail rows verbatim", async () => {
    const route: Route = (url, method) => {
      if (url === managerPath("/api/v1/sharing/folders") && method === "GET") {
        return jsonResponse(200, { folders: [UI_HIDDEN] });
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-2") && method === "GET") {
        return jsonResponse(200, UI_HIDDEN);
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-2/bindings")) {
        return jsonResponse(200, { folderUid: "shf-2", bindings: [] });
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-2/conflicts")) {
        return jsonResponse(200, { folderUid: "shf-2", warnings: [] });
      }
      return undefined;
    };
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const res = route(String(input), init?.method ?? "GET");
      if (res === undefined) throw new Error(`unexpected fetch ${String(input)}`);
      return res;
    });
    const root = document.createElement("div");
    document.body.append(root);
    renderSharingView(root);
    // The fixture is uiHidden: the default list filters it out — the
    // show-hidden toggle is the management way back in (and this doubles as
    // the pin that hidden folders stay reachable through it).
    await until(() => root.querySelector('[data-testid="sharing-folders-show-hidden"]') !== null, "toggle");
    (root.querySelector('[data-testid="sharing-folders-show-hidden"]') as HTMLInputElement).checked = true;
    (root.querySelector('[data-testid="sharing-folders-show-hidden"]') as HTMLInputElement)
      .dispatchEvent(new Event("change"));
    await until(() => root.querySelectorAll('[data-testid="sharing-folder-row"]').length === 1, "rows");
    (root.querySelector('[data-testid="sharing-folder-row"]') as HTMLTableRowElement).click();
    await until(() => root.querySelector('[data-testid="sharing-update-form"]') !== null, "update form");

    const factRow = (label: string): string | null => {
      for (const f of Array.from(root.querySelectorAll(".settings-field"))) {
        const lab = f.querySelector(".settings-fieldlabel")?.textContent;
        if (lab === label) return f.querySelector(".settings-mono:last-child")?.textContent ?? null;
      }
      return null;
    };
    expect(factRow("protocolHidden")).toBe("false"); // the OTHER dim, untouched
    expect(factRow("uiHidden")).toBe("true");
  });

  it("flips protocolHidden alone in the update form — uiHidden rides unchanged (no cross-talk)", async () => {
    const updated = { ...FOLDER, protocolHidden: true, entityVersion: 2 };
    let current = FOLDER;
    const route: Route = (url, method) => {
      // naslo-rmmf (GAP-02): Core PUT /api/v1/roots/<spaceUid>/folders/
      // <folderUid> with If-Match (raw path, no manager rewrite).
      if (url === "/api/v1/roots/spc-1/folders/shf-1" && method === "PUT") {
        current = updated;
        return jsonResponse(200, updated);
      }
      return detailReads(current, null)(url, method);
    };
    const root = await openDetail(route);

    const ph = root.querySelector<HTMLInputElement>('[data-testid="sharing-update-protocol-hidden"]');
    const uh = root.querySelector<HTMLInputElement>('[data-testid="sharing-update-ui-hidden"]');
    // Prefill follows the read-back facts.
    expect(ph?.checked).toBe(false);
    expect(uh?.checked).toBe(false);
    ph!.checked = true;
    (root.querySelector('[data-testid="sharing-update-submit"]') as HTMLButtonElement).click();

    await until(() => root.querySelector('[data-testid="sharing-folder-name"]')?.textContent === "library", "re-read");
    const put = callsTo("/api/v1/roots/spc-1/folders/shf-1").find((c) => c.init.method === "PUT");
    expect(bodyOf(put!)).toEqual({
      name: "library",
      path: "library",
      readOnly: false,
      protocolHidden: true,
      uiHidden: false, // the untouched dim rides with the read value, never derived
    });
  });

  it("carries the two import checkboxes in the POST body independently", async () => {
    let created: unknown = null;
    // naslo-rmmf (GAP-02): the import write is a Core
    // POST /api/v1/roots/<spaceUid>/folders (the space moved from the body
    // into the path; the body is the five product fields only).
    const route: Route = (url, method) => {
      if (url === managerPath("/api/v1/sharing/folders") && method === "GET") {
        return jsonResponse(200, { folders: [] });
      }
      if (url === managerPath("/api/v1/storage/spaces") && method === "GET") {
        return jsonResponse(200, { spaces: [SPACE] });
      }
      if (url === "/api/v1/roots/spc-1/folders" && method === "POST") {
        return jsonResponse(201, { ...FOLDER, name: "hush", uiHidden: true });
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-1") && method === "GET" && created !== null) {
        return jsonResponse(200, { ...FOLDER, name: "hush", uiHidden: true });
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-1/bindings") && created !== null) {
        return jsonResponse(200, { folderUid: "shf-1", bindings: [] });
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-1/conflicts") && created !== null) {
        return jsonResponse(200, { folderUid: "shf-1", warnings: [] });
      }
      return undefined;
    };
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const res = route(String(input), init?.method ?? "GET");
      if (res === undefined) throw new Error(`unexpected fetch ${String(input)}`);
      if (String(input) === "/api/v1/roots/spc-1/folders" && (init?.method ?? "GET") === "POST") {
        created = bodyOf({ url: String(input), init: init as RequestInit });
      }
      return res;
    });
    const root = document.createElement("div");
    document.body.append(root);
    renderSharingView(root);
    (root.querySelector('[data-testid="sharing-import-open"]') as HTMLButtonElement).click();
    await until(() => root.querySelectorAll('[data-testid="sharing-import-space"] option').length === 1, "spaces");

    (root.querySelector<HTMLInputElement>('[data-testid="sharing-import-name"]') as HTMLInputElement).value = "hush";
    (root.querySelector<HTMLInputElement>('[data-testid="sharing-import-path"]') as HTMLInputElement).value = "hush";
    // Exactly one dim checked: the POST body must not fill the other.
    (root.querySelector<HTMLInputElement>('[data-testid="sharing-import-ui-hidden"]') as HTMLInputElement).checked = true;
    (root.querySelector('[data-testid="sharing-import-submit"]') as HTMLButtonElement).click();

    await until(() => root.querySelector('[data-testid="sharing-folder-name"]')?.textContent === "hush", "detail");
    expect(created).toEqual({
      name: "hush",
      path: "hush",
      readOnly: false,
      protocolHidden: false,
      uiHidden: true,
    });
  });
});

describe("sharing view: arbitrary-path import assist (naslo-e55, qna/01 F10)", () => {
  /** Opens the import wizard over a routed mock with the space list
   * already loaded (the hint plane only needs the form). */
  async function openImport(): Promise<HTMLDivElement> {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === managerPath("/api/v1/sharing/folders") && method === "GET") {
        return jsonResponse(200, { folders: [] });
      }
      if (url === managerPath("/api/v1/storage/spaces") && method === "GET") {
        return jsonResponse(200, { spaces: [SPACE] });
      }
      throw new Error(`unexpected fetch ${url} ${method}`);
    });
    const root = document.createElement("div");
    document.body.append(root);
    renderSharingView(root);
    (root.querySelector('[data-testid="sharing-import-open"]') as HTMLButtonElement).click();
    await until(() => root.querySelectorAll('[data-testid="sharing-import-space"] option').length === 1, "spaces");
    return root;
  }

  function typePath(root: HTMLDivElement, value: string): void {
    const path = root.querySelector<HTMLInputElement>('[data-testid="sharing-import-path"]') as HTMLInputElement;
    path.value = value;
    path.dispatchEvent(new Event("input"));
  }

  it("shows the guidance for a host-shaped path and never blocks the submit", async () => {
    const root = await openImport();
    const hint = root.querySelector('[data-testid="sharing-import-path-hint"]') as HTMLElement;
    expect(hint.hidden).toBe(true); // no path, no hint

    typePath(root, "/srv/data/movies");
    expect(hint.hidden).toBe(false);
    // The guidance names the Storage Space import path and states the
    // coverage boundary — the submit is NOT disabled by the hint.
    expect(hint.textContent).toContain("Settings → Spaces & Disks");
    expect(hint.textContent).toContain("only this path is shared");

    // ".." is the other host-shaped escape: same guidance, same non-blocking.
    typePath(root, "a/../b");
    expect(hint.hidden).toBe(false);
    const submit = root.querySelector('[data-testid="sharing-import-submit"]') as HTMLButtonElement;
    expect(submit.disabled).toBe(false);
  });

  it("hides the guidance again for a plain space-relative path", async () => {
    const root = await openImport();
    typePath(root, "/mnt/tank/media");
    const hint = root.querySelector('[data-testid="sharing-import-path-hint"]') as HTMLElement;
    expect(hint.hidden).toBe(false);

    typePath(root, "media/library");
    expect(hint.hidden).toBe(true);
    typePath(root, ""); // cleared — no hint on an empty path either
    expect(hint.hidden).toBe(true);
  });
});

describe("sharing view: no instance console renders (naslo-mu545)", () => {
  it("renders the folder list with NO instance console, uid input or impact pre-check", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === managerPath("/api/v1/sharing/folders") && method === "GET") {
        return jsonResponse(200, { folders: [FOLDER] });
      }
      if (url === managerPath("/api/v1/sharing/instances")) {
        return jsonResponse(200, { instances: [SHARING_INSTANCE_SMB, SHARING_INSTANCE_NFS] });
      }
      if (url === managerPath("/api/v1/storage/spaces")) return jsonResponse(200, { spaces: [SPACE] });
      throw new Error(`unexpected fetch ${url} ${method}`);
    });
    const root = document.createElement("div");
    document.body.append(root);
    renderSharingView(root);
    await until(() => root.querySelector('[data-testid="sharing-folder-row"]') !== null, "list rows");
    // The whole instance console is gone: no section, no fold, no uid
    // input, no action select, no impact button.
    expect(root.querySelector('[data-testid="sharing-instances"]')).toBeNull();
    expect(root.querySelector('[data-testid="sharing-instances-advanced"]')).toBeNull();
    expect(root.querySelector('[data-testid="sharing-instance-form"]')).toBeNull();
    expect(root.querySelector('[data-testid="sharing-instance-uid"]')).toBeNull();
    expect(root.querySelector('[data-testid="sharing-instance-action"]')).toBeNull();
    expect(root.querySelector('[data-testid="sharing-instance-impact"]')).toBeNull();
    expect(root.querySelector('[data-testid="sharing-instance-impact-panel"]')).toBeNull();
    // No impact pre-check ever reaches the wire.
    expect(callsTo(managerPath("/api/v1/sharing/instances"))).toHaveLength(1); // the protocol-options read only
    expect(root.textContent ?? "").not.toContain("pin-");
  });
});

describe("sharing view: binding form names the protocol only (naslo-mu545)", () => {
  /** Opens the detail with the registry + spaces served (the binding
   * form's protocol options and the Space names ride them). */
  async function openDetailFull(): Promise<HTMLDivElement> {
    return openDetail(detailReads(FOLDER, { grants: [], inherited: [] }));
  }

  it("presents the protocol as a SELECT of pure protocol names — no uid, no ordinal suffix", async () => {
    const root = await openDetailFull();
    await until(() => (root.querySelector('[data-testid="sharing-binding-protocol"]') as HTMLSelectElement | null)?.options.length === 2, "protocol options");
    const select = root.querySelector<HTMLSelectElement>('[data-testid="sharing-binding-protocol"]')!;
    // Option TEXT and VALUE are both the bare protocol token: the binding
    // create names the protocol, never a backend or an ordinal.
    expect([...select.options].map((o) => o.textContent)).toEqual(["SMB", "NFS"]);
    expect([...select.options].map((o) => o.value)).toEqual(["SMB", "NFS"]);
    expect(select.textContent).not.toContain("pin-");
    expect(select.textContent).not.toContain("·");
    // Free-text protocol entry is gone.
    expect(root.querySelector('[data-testid="sharing-binding-form"]')!.querySelector("input[data-testid='sharing-binding-protocol']")).toBeNull();
  });

  it("deduplicates the protocol options when several backends serve the same protocol", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === managerPath("/api/v1/sharing/instances")) {
        // Two SMB backends + one NFS backend: SMB appears ONCE.
        return jsonResponse(200, { instances: [
          SHARING_INSTANCE_SMB,
          { ...SHARING_INSTANCE_SMB, instanceUid: "pin-smb000000000000000002", creation: "External",
            identityState: "Disputed" },
          SHARING_INSTANCE_NFS,
        ] });
      }
      const base = detailReads(FOLDER, { grants: [], inherited: [] })(url, method);
      if (base !== undefined) return base;
      throw new Error(`unexpected fetch ${url} ${method}`);
    });
    const root = document.createElement("div");
    document.body.append(root);
    renderSharingView(root);
    await until(() => root.querySelectorAll('[data-testid="sharing-folder-row"]').length === 1, "rows");
    (root.querySelector('[data-testid="sharing-folder-row"]') as HTMLTableRowElement).click();
    await until(() => root.querySelector('[data-testid="sharing-binding-form"]') !== null, "binding form");
    const select = root.querySelector<HTMLSelectElement>('[data-testid="sharing-binding-protocol"]')!;
    expect([...select.options].map((o) => o.textContent)).toEqual(["SMB", "NFS"]);
    expect(root.textContent).not.toContain("Disputed");
    expect(root.textContent).not.toContain("External");
  });

  it("prefills the share name from the folder and folds POSIX_PORTABLE semantics under advanced", async () => {
    const root = await openDetailFull();
    await until(() => (root.querySelector('[data-testid="sharing-binding-protocol"]') as HTMLSelectElement | null)?.options.length === 2, "protocol options");
    // shareName prefill: the folder's own name (editable).
    expect(root.querySelector<HTMLInputElement>('[data-testid="sharing-binding-sharename"]')?.value).toBe("library");
    // The semantics fold: closed by default, default POSIX_PORTABLE.
    const advanced = root.querySelector<HTMLDetailsElement>('[data-testid="sharing-binding-advanced"]')!;
    expect(advanced.open).toBe(false);
    expect(advanced.querySelector('[data-testid="sharing-binding-semantics"]')?.textContent).toContain("POSIX_PORTABLE");
    const semantics = root.querySelector<HTMLSelectElement>('[data-testid="sharing-binding-semantics"]')!;
    expect(semantics.value).toBe("POSIX_PORTABLE");
  });

  it("submits the option's wire protocol token (label → internal mapping)", async () => {
    const route: Route = (url, method) => {
      if (url === managerPath("/api/v1/sharing/folders/shf-1/bindings") && method === "POST") {
        return jsonResponse(201, { binding: null, warnings: [] });
      }
      return detailReads(FOLDER, { grants: [], inherited: [] })(url, method);
    };
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const res = route(String(input), init?.method ?? "GET");
      if (res === undefined) throw new Error(`unexpected fetch ${String(input)}`);
      return res;
    });
    const root = document.createElement("div");
    document.body.append(root);
    renderSharingView(root);
    await until(() => root.querySelectorAll('[data-testid="sharing-folder-row"]').length === 1, "rows");
    (root.querySelector('[data-testid="sharing-folder-row"]') as HTMLTableRowElement).click();
    await until(() => root.querySelector('[data-testid="sharing-binding-form"]') !== null, "binding form");
    await until(() => (root.querySelector('[data-testid="sharing-binding-protocol"]') as HTMLSelectElement).options.length === 2, "protocol options");
    const select = root.querySelector<HTMLSelectElement>('[data-testid="sharing-binding-protocol"]')!;
    select.value = "NFS"; // the protocol token IS the option value
    (root.querySelector('[data-testid="sharing-binding-submit"]') as HTMLButtonElement).click();
    await until(() => callsTo(managerPath("/api/v1/sharing/folders/shf-1/bindings")).some((c) => c.init.method === "POST"), "binding POST");
    const post = callsTo(managerPath("/api/v1/sharing/folders/shf-1/bindings")).find((c) => c.init.method === "POST");
    // The select's value IS the wire protocol token; the default
    // semantics is POSIX_PORTABLE; shareName prefilled.
    expect(bodyOf(post!)).toEqual({
      protocol: "NFS",
      shareName: "library",
      accessSemantics: "POSIX_PORTABLE",
    });
  });

  it("renders the honest protocol empty state when no file-sharing backend is registered", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      const base = detailReads(FOLDER, { grants: [], inherited: [] })(url, method);
      if (base !== undefined && url !== managerPath("/api/v1/sharing/instances")) return base;
      if (url === managerPath("/api/v1/sharing/instances")) return jsonResponse(200, { instances: [] });
      throw new Error(`unexpected fetch ${url} ${method}`);
    });
    const root = document.createElement("div");
    document.body.append(root);
    renderSharingView(root);
    await until(() => root.querySelectorAll('[data-testid="sharing-folder-row"]').length === 1, "rows");
    (root.querySelector('[data-testid="sharing-folder-row"]') as HTMLTableRowElement).click();
    await until(() => root.querySelector('[data-testid="sharing-binding-protocol-empty"]') !== null, "protocol empty");
    expect(root.querySelector('[data-testid="sharing-binding-protocol-empty"]')?.textContent).toBe(
      en["sharing.detail.binding.protocol.empty"],
    );
    expect(root.querySelector('[data-testid="sharing-binding-form"]')).toBeNull();
  });

  it("lists the space by NAME and folds the folder uid + space uid into the advanced disclosure", async () => {
    const root = await openDetailFull();
    await until(() => root.querySelector('[data-testid="sharing-detail-advanced"]') !== null, "advanced fold");
    // List row: the Space cell shows the NAME (vault), not spc-1.
    (root.querySelector('[data-testid="sharing-folder-back"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="sharing-folder-row"]') !== null, "list row");
    expect(root.querySelector('[data-testid="sharing-folder-row"]')?.textContent).toContain("vault");
    expect(root.querySelector('[data-testid="sharing-folder-row"]')?.textContent).not.toContain("spc-1");

    // Detail: the raw uids live only inside the closed advanced fold.
    (root.querySelector('[data-testid="sharing-folder-row"]') as HTMLTableRowElement).click();
    await until(() => root.querySelector('[data-testid="sharing-detail-advanced"]') !== null, "advanced fold");
    const fold = root.querySelector<HTMLDetailsElement>('[data-testid="sharing-detail-advanced"]')!;
    expect(fold.open).toBe(false);
    expect(fold.textContent).toContain("shf-1");
    expect(fold.textContent).toContain("spc-1");
  });

});

describe("sharing view: NFS nested export warnings (naslo-uwy6)", () => {
  it("renders the nested parent/child pair verbatim when the create response carries it", async () => {
    const BINDING = {
      uid: "shb-9", folderUid: "shf-1", protocol: "NFS", shareName: "media-nfs",
      accessSemantics: "NATIVE", status: "Enabled", entityVersion: 1,
      createdAt: "2026-10-20T00:00:00Z", updatedAt: "2026-10-20T00:00:00Z",
    };
    let attached = false;
    const route: Route = (url, method) => {
      if (url === managerPath("/api/v1/sharing/folders/shf-1/bindings") && method === "POST") {
        attached = true;
        return jsonResponse(201, {
          binding: BINDING,
          warnings: [],
          nestedExportWarnings: [{
            parentPath: "/data",
            childPath: "/data/media",
            detail: "export /data is an ancestor of export /data/media: by exports(5) semantics the parent's clients can reach the child directory through the parent path",
          }],
        });
      }
      return detailReads(FOLDER, null)(url, method);
    };
    const root = await openDetail(route);

    // Attach an NFS binding through the form (naslo-mu545: the protocol
    // select's value IS the wire token).
    await until(() => (root.querySelector('[data-testid="sharing-binding-protocol"]') as HTMLSelectElement)?.options.length === 2, "protocol options");
    const protocolSelect = root.querySelector<HTMLSelectElement>('[data-testid="sharing-binding-protocol"]')!;
    protocolSelect.value = "NFS";
    (root.querySelector('[data-testid="sharing-binding-sharename"]') as HTMLInputElement).value = "media-nfs";
    (root.querySelector('[data-testid="sharing-binding-advanced"]') as HTMLDetailsElement).open = true;
    (root.querySelector('[data-testid="sharing-binding-semantics"]') as HTMLSelectElement).value = "NATIVE";
    (root.querySelector('[data-testid="sharing-binding-submit"]') as HTMLButtonElement).click();
    await until(() => attached, "binding create posted");

    // §5.2: nested exports must prompt — the parent/child pair and the typed
    // detail render verbatim (evidence, not prose).
    await until(() => root.querySelector('[data-testid="sharing-nested-export-item"]') !== null, "nested export warning");
    const item = root.querySelector('[data-testid="sharing-nested-export-item"]') as HTMLLIElement;
    expect(item.textContent).toContain("/data");
    expect(item.textContent).toContain("/data/media");
    expect(item.textContent).toContain("exports(5)");
  });

  it("renders no nested-export section when the response carries an empty set", async () => {
    const route: Route = (url, method) => {
      if (url === managerPath("/api/v1/sharing/folders/shf-1/bindings") && method === "POST") {
        return jsonResponse(201, { binding: null, warnings: [], nestedExportWarnings: [] });
      }
      return detailReads(FOLDER, null)(url, method);
    };
    const root = await openDetail(route);
    expect(root.querySelector('[data-testid="sharing-nested-exports"]')).toBeNull();
  });
});
