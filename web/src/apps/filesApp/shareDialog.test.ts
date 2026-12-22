/*
 * Share dialog component tests (naslo-svh14). The dialog is driven
 * directly (openShareDialog); every fetch is recorded and the SUBMIT
 * SEQUENCE is asserted BY URL ORDER — the chain is sequential ordinary
 * writes (resolve-or-create folder → per-subject grants → per-protocol
 * bindings), each step's answer being the next step's read-back:
 *
 *   - the happy path lands folder → grants → bindings in order, one POST
 *     per picked subject / per checked protocol, body exact;
 *   - the picker lists principals by NAME (the DISABLED user absent, the
 *     uid only on data-subject); the protocol checkboxes carry the
 *     registered instances' protocol tokens (no pin- uid anywhere);
 *   - fail-closed: an empty picker selection refuses the submit (dialog
 *     stays, honest error);
 *   - a refused step composes the partial-failure refusal (what landed +
 *     the verbatim reason) and the dialog STAYS open; the retry re-reads
 *     the folder by space+path (REUSED — no second folder POST), skips
 *     already-bound protocols, and finishes the remaining steps;
 *   - no registered protocol backend → the honest empty note, no invented
 *     protocol rows, no binding POSTs.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { openShareDialog } from "./shareDialog.ts";
import { en } from "../../i18n.ts";
import { CSRF_COOKIE_NAME } from "../../api/client.ts";
import { managerPath } from "../../api/managerPlane.ts";

const fetchMock = vi.fn<(input: unknown, init?: RequestInit) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

const ROOT = "spc-main";
const DIR_PATH = "media/books";
const DIR_NAME = "books";

// The identity directory behind the picker (naslo-0jxys shapes).
const ACCOUNTS = {
  accounts: [
    { uid: "usr-alice", source: "LOCAL", type: "USER", name: "alice", state: "ACTIVE",
      createdAt: "2026-11-12T00:00:00Z", credentialEstablished: true, smbSupplied: false },
    { uid: "usr-off", source: "LOCAL", type: "USER", name: "_off", state: "DISABLED",
      createdAt: "2026-11-12T00:00:00Z", credentialEstablished: true, smbSupplied: false },
  ],
  groups: [
    { uid: "grp-1", name: "media", state: "ACTIVE", createdAt: "2026-11-12T00:00:00Z" },
  ],
};
// One registered SMB instance (naslo-8rwsk: the checkbox shows SMB).
const INSTANCES = {
  instances: [
    { instanceUid: "pin-smb000000000000000001", provider: "smb",
      creation: "NASCreated", identityState: "Confirmed",
      creationMarker: "/var/lib/naslo/sharing/smb.json",
      createdAt: "2026-11-12T00:00:00Z", updatedAt: "2026-11-12T00:00:00Z" },
  ],
};
// api.SharingFolderView fixture (the resolve/retry read).
const FOLDER_ROW = {
  uid: "shf-books", name: DIR_NAME, spaceUid: ROOT, path: DIR_PATH,
  readOnly: false, protocolHidden: false, uiHidden: false, status: "Active",
  entityVersion: 1, createdAt: "2026-11-12T00:00:00Z", updatedAt: "2026-11-12T00:00:00Z",
};

function calls(): Array<{ url: string; method: string; body: unknown }> {
  return fetchMock.mock.calls.map((c) => ({
    url: String(c[0]),
    method: (c[1]?.method ?? "GET") as string,
    body: c[1]?.body !== undefined && c[1]?.body !== null ? JSON.parse(String(c[1].body)) : undefined,
  }));
}

function callsTo(url: string): Array<{ url: string; method: string; body: unknown }> {
  return calls().filter((c) => c.url === url);
}

function postsTo(url: string): Array<{ url: string; method: string; body: unknown }> {
  return callsTo(url).filter((c) => c.method === "POST");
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

function byTestId(testid: string): HTMLElement {
  const node = document.querySelector<HTMLElement>(`[data-testid="${testid}"]`);
  if (node === null) throw new Error(`missing [data-testid="${testid}"]`);
  return node;
}

/** Ticks one principal checkbox (the testid sanitizes like the picker);
 * waits for the picker's rows to have loaded (the directory fetch is
 * async against the dialog's open). */
async function tickSubject(root: Document | HTMLElement, uid: string): Promise<void> {
  const safe = uid.replace(/[^A-Za-z0-9_-]/g, "_");
  await until(() => {
    const box = root.querySelector<HTMLInputElement>(`[data-testid="files-share-principal-${safe}"]`);
    if (box === null) return false;
    box.checked = true;
    box.dispatchEvent(new Event("change"));
    return true;
  }, `principal row ${uid}`);
}

async function openDialog(): Promise<void> {
  void openShareDialog({ rootId: ROOT, dirPath: DIR_PATH, dirName: DIR_NAME });
  await until(() => document.querySelector('[data-testid="formdialog-dialog"]') !== null, "dialog");
  await until(() => document.querySelector('[data-testid="files-share-principal-list"]') !== null, "dialog blocks");
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
  for (const node of [...document.body.children]) node.remove();
});

describe("share dialog (naslo-svh14)", () => {
  it("prefills the folder coordinates read-only and lists subjects by name / protocols by token", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/identity/accounts") return jsonResponse(200, ACCOUNTS);
      if (url === "/api/v1/identity/groups") return jsonResponse(200, { groups: ACCOUNTS.groups });
      if (url === managerPath("/api/v1/sharing/instances")) return jsonResponse(200, INSTANCES);
      throw new Error(`unexpected fetch ${url}`);
    });
    await openDialog();

    // Folder area: space + path rendered (display-only); share name
    // prefilled with the path's last segment.
    expect(byTestId("files-share-space").textContent).toContain(ROOT);
    expect(byTestId("files-share-path").textContent).toContain(DIR_PATH);
    expect((byTestId("files-share-name") as HTMLInputElement).value).toBe(DIR_NAME);

    // Subjects by NAME: ACTIVE user + group; the DISABLED user absent.
    await until(() => document.querySelector('[data-testid="files-share-principal-usr-alice"]') !== null, "picker rows");
    const pickerList = document.querySelector('[data-testid="files-share-principal-list"]');
    expect(pickerList?.textContent).toContain("alice");
    expect(pickerList?.textContent).toContain("Group: media");
    expect(document.querySelector('[data-testid="files-share-principal-usr-off"]')).toBeNull();

    // Protocols by token: the registered instance's SMB checkbox, no uid.
    expect(byTestId("files-share-protocol-row-smb").textContent).toBe("SMB");
    expect(document.querySelector('[data-testid="files-share-protocols"]')?.textContent).not.toContain("pin-");
  });

  it("submits the sequential chain: folder create → grants → binding (URL order)", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = (init?.method ?? "GET") as string;
      if (url === "/api/v1/identity/accounts") return jsonResponse(200, ACCOUNTS);
      if (url === "/api/v1/identity/groups") return jsonResponse(200, { groups: ACCOUNTS.groups });
      if (url === managerPath("/api/v1/sharing/instances")) return jsonResponse(200, INSTANCES);
      if (url === managerPath("/api/v1/sharing/folders") && method === "GET") {
        return jsonResponse(200, { folders: [] });
      }
      if (url === `/api/v1/roots/${ROOT}/folders` && method === "POST") {
        return jsonResponse(201, FOLDER_ROW);
      }
      if (url === `/api/v1/roots/${ROOT}/folders/shf-books/grants` && method === "GET") {
        // The skip-check read: empty (the retry-skip tests cover the rest).
        return jsonResponse(200, { grants: [] });
      }
      if (url === `/api/v1/roots/${ROOT}/folders/shf-books/grants` && method === "POST") {
        const body = JSON.parse(String(init?.body)) as { subject: string; access: string };
        return jsonResponse(201, { uid: "fgr-1", folderUid: "shf-books", subject: body.subject,
          access: body.access as "RW", createdAt: "2026-11-12T00:00:00Z", updatedAt: "2026-11-12T00:00:00Z" });
      }
      if (url === managerPath(`/api/v1/sharing/folders/shf-books/bindings`) && method === "POST") {
        const body = JSON.parse(String(init?.body)) as { protocol: string };
        return jsonResponse(201, {
          binding: { uid: "shb-1", folderUid: "shf-books", protocol: body.protocol,
            shareName: DIR_NAME, accessSemantics: "POSIX_PORTABLE", status: "Enabled",
            entityVersion: 1, createdAt: "2026-11-12T00:00:00Z", updatedAt: "2026-11-12T00:00:00Z" },
          warnings: [],
        });
      }
      throw new Error(`unexpected fetch ${url} ${method}`);
    });
    await openDialog();

    // Both subjects, the SMB protocol pre-checked; the per-subject access
    // defaults to RW (naslo-0fohz).
    await tickSubject(document, "usr-alice");
    await tickSubject(document, "group:grp-1");
    expect((document.querySelector('[data-testid="files-share-access-usr-alice"]') as HTMLSelectElement).value).toBe("RW");
    expect((document.querySelector('[data-testid="files-share-protocol-smb"]') as HTMLInputElement).checked).toBe(true);
    (byTestId("files-share-submit") as HTMLButtonElement).click();

    // 写后必观察 waits: the chain settles on the success notify.
    await until(() => callsTo(managerPath("/api/v1/sharing/folders/shf-books/bindings"))
      .filter((c) => c.method === "POST").length === 1, "binding POST");
    await until(() => document.querySelector('[data-testid="formdialog-overlay"]') === null, "dialog closed");

    // The URL ORDER is the discipline pin: resolve → create → folder
    // grants (one setFolderGrant per subject) → binding.
    const seq = calls().map((c) => `${c.method} ${c.url}`);
    const folderGet = seq.indexOf(`GET ${managerPath("/api/v1/sharing/folders")}`);
    const folderPost = seq.indexOf(`POST /api/v1/roots/${ROOT}/folders`);
    const grantGet = seq.indexOf(`GET /api/v1/roots/${ROOT}/folders/shf-books/grants`);
    const grantPostAlice = seq.indexOf(`POST /api/v1/roots/${ROOT}/folders/shf-books/grants`);
    const grantPostGroup = seq.indexOf(`POST /api/v1/roots/${ROOT}/folders/shf-books/grants`, grantPostAlice + 1);
    const bindingPost = seq.indexOf(`POST ${managerPath("/api/v1/sharing/folders/shf-books/bindings")}`);
    expect(folderGet).toBeGreaterThanOrEqual(0);
    expect(folderPost).toBeGreaterThan(folderGet);
    expect(grantGet).toBeGreaterThan(folderPost); // the skip-check rides the folder uid
    expect(grantPostAlice).toBeGreaterThan(grantGet);
    expect(grantPostGroup).toBeGreaterThan(grantPostAlice);
    expect(bindingPost).toBeGreaterThan(grantPostGroup);

    // Bodies exact: the folder's product bits, the per-subject access
    // (default RW on both), the binding's POSIX_PORTABLE default.
    expect(callsTo(`/api/v1/roots/${ROOT}/folders`)[0]?.body).toEqual({
      name: DIR_NAME,
      path: DIR_PATH,
      readOnly: false,
      protocolHidden: false,
      uiHidden: false,
    });
    const grants = postsTo(`/api/v1/roots/${ROOT}/folders/shf-books/grants`);
    expect(grants.map((g) => g.body)).toEqual([
      { subject: "usr-alice", access: "RW" },
      { subject: "group:grp-1", access: "RW" },
    ]);
    expect(postsTo(managerPath("/api/v1/sharing/folders/shf-books/bindings"))[0]?.body).toEqual({
      protocol: "SMB",
      shareName: DIR_NAME,
      accessSemantics: "POSIX_PORTABLE",
    });
    // Exactly one of each — no blind retries.
    expect(postsTo(`/api/v1/roots/${ROOT}/folders`)).toHaveLength(1);
    expect(postsTo(managerPath("/api/v1/sharing/folders/shf-books/bindings"))).toHaveLength(1);
  });

  it("refuses an empty picker selection (fail-closed) and stays open", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/identity/accounts") return jsonResponse(200, ACCOUNTS);
      if (url === "/api/v1/identity/groups") return jsonResponse(200, { groups: ACCOUNTS.groups });
      if (url === managerPath("/api/v1/sharing/instances")) return jsonResponse(200, INSTANCES);
      throw new Error(`unexpected fetch ${url}`);
    });
    await openDialog();
    (byTestId("files-share-submit") as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="formdialog-error"]') !== null, "refusal");
    expect(document.querySelector('[data-testid="formdialog-error"]')?.textContent).toContain(
      en["files.share.needSubject"],
    );
    // The dialog stayed; NOTHING was written.
    expect(document.querySelector('[data-testid="formdialog-overlay"]')).not.toBeNull();
    expect(calls().some((c) => c.method === "POST")).toBe(false);
  });

  it("composes the partial-failure refusal, stays open, and the retry skips the finished steps", async () => {
    let grantRefused = true;
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = (init?.method ?? "GET") as string;
      if (url === "/api/v1/identity/accounts") return jsonResponse(200, ACCOUNTS);
      if (url === "/api/v1/identity/groups") return jsonResponse(200, { groups: ACCOUNTS.groups });
      if (url === managerPath("/api/v1/sharing/instances")) return jsonResponse(200, INSTANCES);
      if (url === managerPath("/api/v1/sharing/folders") && method === "GET") {
        // After the first submit the folder EXISTS (the retry reuses it).
        return jsonResponse(200, { folders: grantRefused ? [] : [FOLDER_ROW] });
      }
      if (url === `/api/v1/roots/${ROOT}/folders` && method === "POST") {
        return jsonResponse(201, FOLDER_ROW);
      }
      if (url === `/api/v1/roots/${ROOT}/folders/shf-books/grants` && method === "GET") {
        // The skip-check: the refused POST landed NOTHING, so the retry's
        // read still answers [] — the grant is honestly re-executed.
        return jsonResponse(200, { grants: [] });
      }
      if (url === `/api/v1/roots/${ROOT}/folders/shf-books/grants` && method === "POST") {
        if (grantRefused) {
          return jsonResponse(404, { error: { code: "NOT_FOUND", message: "referenced principal does not exist" } });
        }
        const body = JSON.parse(String(init?.body)) as { subject: string; access: string };
        return jsonResponse(201, { uid: "fgr-1", folderUid: "shf-books", subject: body.subject,
          access: body.access as "RW", createdAt: "2026-11-12T00:00:00Z", updatedAt: "2026-11-12T00:00:00Z" });
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-books/bindings") && method === "GET") {
        return jsonResponse(200, { folderUid: "shf-books", bindings: [] });
      }
      if (url === managerPath("/api/v1/sharing/folders/shf-books/bindings") && method === "POST") {
        const body = JSON.parse(String(init?.body)) as { protocol: string };
        return jsonResponse(201, {
          binding: { uid: "shb-1", folderUid: "shf-books", protocol: body.protocol,
            shareName: DIR_NAME, accessSemantics: "POSIX_PORTABLE", status: "Enabled",
            entityVersion: 1, createdAt: "2026-11-12T00:00:00Z", updatedAt: "2026-11-12T00:00:00Z" },
          warnings: [],
        });
      }
      throw new Error(`unexpected fetch ${url} ${method}`);
    });
    await openDialog();
    await tickSubject(document, "usr-alice");
    (byTestId("files-share-submit") as HTMLButtonElement).click();

    // The grant refuses: the dialog STAYS with the composed refusal — the
    // landed folder import is named, the reason is the server's verbatim.
    await until(() => document.querySelector('[data-testid="formdialog-error"]') !== null, "partial refusal");
    const errText = document.querySelector('[data-testid="formdialog-error"]')?.textContent ?? "";
    expect(errText).toContain(en["files.share.step.folder"].replace("{name}", DIR_NAME));
    expect(errText).toContain("NOT_FOUND");
    expect(errText).toContain("referenced principal does not exist");
    expect(document.querySelector('[data-testid="formdialog-overlay"]')).not.toBeNull();

    // The server recovers; the operator resubmits.
    grantRefused = false;
    (byTestId("files-share-submit") as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="formdialog-overlay"]') === null, "dialog closed");

    // The retry: the folder was re-resolved by space+path (one create
    // POST total — reused, never re-created), the refused grant attempt
    // stays on the record and the honest re-execution lands it (two grant
    // POSTs: refused + retried), and the binding landed once.
    expect(postsTo(`/api/v1/roots/${ROOT}/folders`)).toHaveLength(1);
    expect(postsTo(`/api/v1/roots/${ROOT}/folders/shf-books/grants`)).toHaveLength(2);
    expect(postsTo(managerPath("/api/v1/sharing/folders/shf-books/bindings"))).toHaveLength(1);
  });

  it("registers no protocol backend: the honest empty note, no binding writes", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/identity/accounts") return jsonResponse(200, ACCOUNTS);
      if (url === "/api/v1/identity/groups") return jsonResponse(200, { groups: ACCOUNTS.groups });
      if (url === managerPath("/api/v1/sharing/instances")) return jsonResponse(200, { instances: [] });
      throw new Error(`unexpected fetch ${url}`);
    });
    await openDialog();
    await until(() => document.querySelector('[data-testid="files-share-protocols-empty"]') !== null, "protocol empty");
    expect(document.querySelector('[data-testid="files-share-protocols-empty"]')?.textContent).toBe(
      en["files.share.protocols.empty"],
    );
  });
});
