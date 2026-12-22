/*
 * Core Settings storage view tests (naslo-e5td, vitest + jsdom) — the
 * Core-only deployment's storage entry over the Core /api/v1/roots* face
 * (api/roots.ts; the Go faces are the single source of truth, wire-pinned
 * in api/roots.test.ts). Assertions bind data-testid only; expected copy
 * comes from the en catalog; product data (names, paths, subjects,
 * versions, server refusal text) is asserted VERBATIM. Fetch is stubbed —
 * no real network.
 *
 * Pinned here (the migrated roots-surface patterns of storageView.test.ts
 * / sharingView.test.ts, Core-face-only):
 *   - the roots list renders name/path/status verbatim;
 *   - the register form POSTs {name, path} verbatim to /api/v1/roots (CSRF
 *     header carried) and the list re-read carries the new row (写后必观察);
 *     typed admission refusals render verbatim in place;
 *   - folder create carries the product bits (readOnly + the two
 *     INDEPENDENT hidden dimensions) in the body;
 *   - folder update is a FULL replacement gated by If-Match on the READ
 *     entityVersion; delete likewise — a stale submit lands in the §4.3
 *     three-column panel with the server's current answer and is never
 *     blind-retried;
 *   - grants: lazy load, rows + inherited-source annotation verbatim, the
 *     upsert posts {subject} in the body, the revoke addresses the subject
 *     in the path (group colon escapes to %3A), typed refusals render
 *     verbatim;
 *   - the bindings section is the honest scope note (the Manager protocol
 *     plane is absent) — no dead control renders.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderCoreStorageView } from "./coreStorageView.ts";
import { languageStore, en } from "../../i18n.ts";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME, IF_MATCH_HEADER_NAME } from "../../api/client.ts";

const fetchMock = vi.fn<(input: unknown, init?: RequestInit) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function byTestId(testid: string): HTMLElement {
  const node = document.querySelector<HTMLElement>(`[data-testid="${testid}"]`);
  if (node === null) throw new Error(`missing [data-testid="${testid}"]`);
  return node;
}

function headersOf(init: RequestInit | undefined): Record<string, string> {
  return (init?.headers ?? {}) as Record<string, string>;
}

function bodyOf(init: RequestInit | undefined): Record<string, unknown> {
  return JSON.parse(String(init?.body)) as Record<string, unknown>;
}

function callsTo(path: string): { url: string; init: RequestInit }[] {
  return fetchMock.mock.calls
    .map((c) => ({ url: String(c[0]), init: (c[1] ?? {}) as RequestInit }))
    .filter((c) => c.url === path);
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

/** One registered directory resource exactly as the Core face projects it
 * (api.RootView; the e2e leg pins the same wire words). */
const ROOT = {
  uid: "spc-core-1",
  name: "docs",
  path: "/data/docs",
  provider: "fslocal",
  status: "Managed",
  availability: "Available",
  createdAt: "2026-10-26T09:00:00Z",
};

const ROOT_EXTERNAL = {
  ...ROOT,
  uid: "spc-core-2",
  name: "vault",
  status: "External",
};

/** One shared folder row (api.FolderView; the face lists ACTIVE folders
 * only — tombstones never cross the wire). */
const FOLDER = {
  uid: "shf-core-1",
  rootUid: "spc-core-1",
  name: "library",
  path: "library",
  readOnly: false,
  protocolHidden: false,
  uiHidden: false,
  entityVersion: 3,
  createdAt: "2026-10-26T09:00:00Z",
  updatedAt: "2026-10-26T09:00:00Z",
};

const GRANTS_VIEW = {
  grants: [
    {
      uid: "shg-1",
      subject: "usr-alice",
      createdAt: "2026-10-26T09:00:00Z",
      updatedAt: "2026-10-26T09:00:00Z",
    },
  ],
  inherited: [
    {
      subject: "group:media",
      sourceSpaceUid: "spc-parent",
      sourceSpaceName: "srv",
      sourceSpacePath: "/srv/export",
    },
  ],
};

/** Mounts the view with the roots-family stubbed. `handlers` maps URL →
 * response factory consulted with the call's method (the Core face puts
 * GET and POST on the SAME /api/v1/roots path, and GET/POST on the same
 * .../folders family per verb); every fetch is recorded in `fetches`. The
 * body is cleared first so a remount inside one leg cannot leak the
 * previous view's nodes into the testid queries. */
function mount(
  handlers: Record<string, (method: string) => Response>,
): { root: HTMLElement; fetches: { url: string; init: RequestInit }[] } {
  const fetches: { url: string; init: RequestInit }[] = [];
  fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
    const url = String(input);
    fetches.push({ url, init: init ?? {} });
    const handler = handlers[url];
    if (handler !== undefined) return handler(init?.method ?? "GET");
    throw new Error(`unexpected fetch ${url} ${init?.method ?? "GET"}`);
  });
  for (const node of [...document.body.children]) node.remove();
  const viewRoot = document.createElement("div");
  document.body.append(viewRoot);
  renderCoreStorageView(viewRoot);
  return { root: viewRoot, fetches };
}

// naslo-0jxys: the identity directory behind the grant picker — subjects
// are picked by name; the uid stays an internal value on data-subject.
const IDENTITY_DIRECTORY = {
  accounts: [
    { uid: "usr-alice", source: "LOCAL", type: "USER", name: "alice", state: "ACTIVE",
      createdAt: "2026-11-12T00:00:00Z", credentialEstablished: true, smbSupplied: false },
  ],
  groups: [
    { uid: "media", name: "media", state: "ACTIVE", createdAt: "2026-11-12T00:00:00Z" },
  ],
};

/** Ticks one principal checkbox (the row's data-subject carries the uid;
 * the testid sanitizes the subject like the picker does). */
function tickPrincipal(subject: string): HTMLInputElement | null {
  const safe = subject.replace(/[^A-Za-z0-9_-]/g, "_");
  const box = document.querySelector<HTMLInputElement>(
    `[data-testid="core-storage-grant-principal-${safe}"]`,
  );
  if (box === null) return null;
  box.checked = true;
  box.dispatchEvent(new Event("change"));
  return box;
}

/** The default stub: two roots listed, one ACTIVE folder under the first. */
function defaultHandlers(): Record<string, (method: string) => Response> {
  return {
    ["/api/v1/roots"]: () => jsonResponse(200, { roots: [ROOT, ROOT_EXTERNAL] }),
    ["/api/v1/roots/spc-core-1/folders"]: () => jsonResponse(200, { folders: [FOLDER] }),
    ["/api/v1/roots/spc-core-1/grants"]: () => jsonResponse(200, GRANTS_VIEW),
    "/api/v1/identity/accounts": () => jsonResponse(200, IDENTITY_DIRECTORY),
    "/api/v1/identity/groups": () => jsonResponse(200, { groups: IDENTITY_DIRECTORY.groups }),
  };
}

/** Opens the first root's detail (row click) and waits for its folders. */
async function openDetail(root: HTMLElement): Promise<void> {
  await until(() => byTestId("core-storage-row") !== undefined, "root row");
  byTestId("core-storage-row").click();
  await until(
    () => root.querySelector('[data-testid="core-storage-folders-list"]') !== null
      || root.querySelector('[data-testid="core-storage-folders-empty"]') !== null,
    "folders loaded",
  );
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
  languageStore.getState().setLocale("en");
  for (const node of [...document.body.children]) node.remove();
});

describe("core storage roots list (naslo-e5td)", () => {
  it("renders the registered roots verbatim (name / path / status)", async () => {
    mount(defaultHandlers());
    await until(() => byTestId("core-storage-row") !== undefined, "root rows");
    const rows = [...document.querySelectorAll<HTMLTableRowElement>('[data-testid="core-storage-row"]')];
    expect(rows).toHaveLength(2);
    const cells = rows.map((r) => [...r.children].map((c) => c.textContent?.trim()));
    expect(cells[0]).toEqual(["docs", "/data/docs", en["storage.status.management.managed"]]);
    expect(cells[1]).toEqual(["vault", "/data/docs", en["storage.status.management.external"]]);
    expect(rows[0]?.getAttribute("data-root-uid")).toBe("spc-core-1");
    // The scope note states the face's honest boundary.
    expect(byTestId("core-storage-header").textContent).toContain(en["coreStorage.scope"]);
  });

  it("renders the honest empty list", async () => {
    mount({ ["/api/v1/roots"]: () => jsonResponse(200, { roots: [] }) });
    await until(() => byTestId("core-storage-empty") !== undefined, "empty note");
    expect(byTestId("core-storage-empty").textContent).toBe(en["coreStorage.empty"]);
  });

  it("renders a refused list read verbatim", async () => {
    mount({
      ["/api/v1/roots"]: () => jsonResponse(403, {
        error: {
          code: "PERMISSION_DENIED",
          message: "roots: directory registration management requires the admin role",
        },
      }),
    });
    await until(() => byTestId("core-storage-error") !== undefined, "list refusal");
    expect(byTestId("core-storage-error").textContent).toContain(
      "roots: directory registration management requires the admin role",
    );
  });
});

describe("core storage register (naslo-rmmf face, naslo-e5td entry)", () => {
  it("registers a host directory: POST {name, path} verbatim, then the re-read carries the row", async () => {
    const REGISTERED = { ...ROOT, uid: "spc-core-9", name: "media", path: "/data/media" };
    let registered = false;
    const { fetches } = mount({
      ["/api/v1/roots"]: (method) => {
        if (method === "POST") {
          registered = true;
          return jsonResponse(201, REGISTERED);
        }
        return jsonResponse(200, {
          roots: registered ? [ROOT, ROOT_EXTERNAL, REGISTERED] : [ROOT, ROOT_EXTERNAL],
        });
      },
      ["/api/v1/roots/spc-core-1/folders"]: () => jsonResponse(200, { folders: [FOLDER] }),
      ["/api/v1/roots/spc-core-1/grants"]: () => jsonResponse(200, GRANTS_VIEW),
    });
    await until(() => byTestId("core-storage-register") !== undefined, "register entry");

    byTestId("core-storage-register").click();
    await until(() => byTestId("core-storage-register-form") !== undefined, "register panel");
    (byTestId("core-storage-register-name") as HTMLInputElement).value = "media";
    (byTestId("core-storage-register-path") as HTMLInputElement).value = "/data/media";
    byTestId("core-storage-register-form").dispatchEvent(
      new Event("submit", { bubbles: true, cancelable: true }));

    await until(() =>
      callsTo("/api/v1/roots").some((c) => c.init.method === "POST"), "register POST");
    const post = callsTo("/api/v1/roots").find((c) => c.init.method === "POST")!;
    expect(post.init.method).toBe("POST");
    // The body is exactly {name, path} — the write-before observation is
    // server-side; the client derives nothing.
    expect(bodyOf(post.init)).toEqual({ name: "media", path: "/data/media" });
    expect(headersOf(post.init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    // 写后必观察: the success notice names the registered root and the
    // list re-read is what proves it is addressable.
    await until(() => document.querySelector('[data-testid="notify-item"]') !== null, "register notice");
    expect(document.querySelector('[data-testid="notify-item"]')!.textContent).toBe(
      en["storage.register.done"].replace("{name}", "media"),
    );
    await until(() =>
      document.querySelectorAll('[data-testid="core-storage-row"]').length === 3, "re-read list");
    // The re-read is a real second GET over the same face (the row comes
    // from the server, not from this call's claim).
    expect(fetches.filter((c) => c.url === "/api/v1/roots" && c.init.method === "GET").length)
      .toBeGreaterThanOrEqual(2);
  });

  it("renders a typed admission refusal verbatim (NOT_FOUND host directory)", async () => {
    mount({
      ["/api/v1/roots"]: (method) => method === "POST"
        ? jsonResponse(404, {
          error: { code: "NOT_FOUND", message: "roots: host directory does not resolve" },
        })
        : jsonResponse(200, { roots: [] }),
    });
    await until(() => byTestId("core-storage-register") !== undefined, "register entry");
    byTestId("core-storage-register").click();
    await until(() => byTestId("core-storage-register-form") !== undefined, "register panel");
    (byTestId("core-storage-register-name") as HTMLInputElement).value = "ghost";
    (byTestId("core-storage-register-path") as HTMLInputElement).value = "/data/ghost";
    byTestId("core-storage-register-form").dispatchEvent(
      new Event("submit", { bubbles: true, cancelable: true }));

    await until(() => byTestId("core-storage-register-error") !== undefined, "register refusal");
    expect(byTestId("core-storage-register-error").textContent).toContain(
      "roots: host directory does not resolve",
    );
    // Exactly one submit — never a blind retry.
    expect(callsTo("/api/v1/roots").filter((c) => c.init.method === "POST").length).toBe(1);
  });
});

describe("core storage shared folders (naslo-e5td)", () => {
  it("creates a folder carrying the product bits verbatim", async () => {
    const CREATED = { ...FOLDER, name: "media", path: "media", readOnly: true, protocolHidden: true };
    const { root } = mount({
      ...defaultHandlers(),
      ["/api/v1/roots/spc-core-1/folders"]: (method) => method === "POST"
        ? jsonResponse(201, CREATED)
        : jsonResponse(200, { folders: [FOLDER, CREATED] }),
    });
    await openDetail(root);
    // The bindings section is the honest scope note — no dead control.
    expect(byTestId("core-storage-bindings-scope").textContent).toBe(
      en["coreStorage.folders.bindings.scope"],
    );
    expect(document.querySelector('[data-testid="core-storage-binding-submit"]')).toBeNull();

    byTestId("core-storage-folder-create").click();
    await until(() => byTestId("core-storage-folder-create-form") !== undefined, "create form");
    (byTestId("core-storage-folder-create-name") as HTMLInputElement).value = "media";
    (byTestId("core-storage-folder-create-path") as HTMLInputElement).value = "media";
    (byTestId("core-storage-folder-create-readonly") as HTMLInputElement).checked = true;
    (byTestId("core-storage-folder-create-protocol-hidden") as HTMLInputElement).checked = true;
    byTestId("core-storage-folder-create-form").dispatchEvent(
      new Event("submit", { bubbles: true, cancelable: true }));

    await until(() =>
      callsTo("/api/v1/roots/spc-core-1/folders").some((c) => c.init.method === "POST"), "create POST");
    const post = callsTo("/api/v1/roots/spc-core-1/folders").find((c) => c.init.method === "POST")!;
    // The two hidden dimensions ride their own booleans (naslo-e55); the
    // unchecked one is false — omitted would ALSO mean false, but this form
    // sends the full replacement shape the wire declares.
    expect(bodyOf(post.init)).toEqual({
      name: "media",
      path: "media",
      readOnly: true,
      protocolHidden: true,
      uiHidden: false,
    });
    expect(headersOf(post.init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    // 写后必观察: the re-read renders the created row.
    await until(() =>
      document.querySelectorAll('[data-testid="core-storage-folder-row"]').length === 2, "re-read");
  });

  it("updates a folder as a full replacement under the read If-Match version", async () => {
    const UPDATED = { ...FOLDER, name: "media2", path: "media2", readOnly: true, entityVersion: 4 };
    let updated = false;
    const { root } = mount({
      ...defaultHandlers(),
      ["/api/v1/roots/spc-core-1/folders"]: () => jsonResponse(200, {
        folders: updated ? [UPDATED] : [FOLDER],
      }),
      ["/api/v1/roots/spc-core-1/folders/shf-core-1"]: (method) => {
        if (method !== "PUT") throw new Error(`unexpected method ${method}`);
        updated = true;
        return jsonResponse(200, UPDATED);
      },
    });
    await openDetail(root);

    byTestId("core-storage-folder-edit").click();
    await until(() => byTestId("core-storage-folder-update-form") !== undefined, "update form");
    (byTestId("core-storage-folder-update-name") as HTMLInputElement).value = "media2";
    (byTestId("core-storage-folder-update-path") as HTMLInputElement).value = "media2";
    (byTestId("core-storage-folder-update-readonly") as HTMLInputElement).checked = true;
    byTestId("core-storage-folder-update-form").dispatchEvent(
      new Event("submit", { bubbles: true, cancelable: true }));

    await until(() =>
      callsTo("/api/v1/roots/spc-core-1/folders/shf-core-1").some((c) => c.init.method === "PUT"),
      "update PUT");
    const put = callsTo("/api/v1/roots/spc-core-1/folders/shf-core-1").find((c) => c.init.method === "PUT")!;
    // If-Match carries the READ entityVersion (a missing header is 428, a
    // stale one RESOURCE_VERSION_CONFLICT — neither is guessed around).
    expect(headersOf(put.init)[IF_MATCH_HEADER_NAME]).toBe("3");
    // FULL replacement: omitted booleans mean false, so the form sends all
    // three bits from their current state.
    expect(bodyOf(put.init)).toEqual({
      name: "media2",
      path: "media2",
      readOnly: true,
      protocolHidden: false,
      uiHidden: false,
    });
    await until(() =>
      document.querySelector('[data-testid="core-storage-folder-row"]')?.getAttribute("data-entity-version") === "4",
      "re-read carries the new version");
  });

  it("deletes through the confirm under the read If-Match version", async () => {
    let deleted = false;
    const { root } = mount({
      ["/api/v1/roots"]: () => jsonResponse(200, { roots: [ROOT, ROOT_EXTERNAL] }),
      ["/api/v1/roots/spc-core-1/folders"]: () => jsonResponse(200, {
        folders: deleted ? [] : [FOLDER],
      }),
      ["/api/v1/roots/spc-core-1/folders/shf-core-1"]: (method) => {
        if (method !== "DELETE") throw new Error(`unexpected method ${method}`);
        deleted = true;
        return new Response(null, { status: 204 });
      },
      ["/api/v1/roots/spc-core-1/grants"]: () => jsonResponse(200, GRANTS_VIEW),
    });
    await openDetail(root);

    byTestId("core-storage-folder-delete").click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    byTestId("confirm-ok").click();

    await until(() =>
      callsTo("/api/v1/roots/spc-core-1/folders/shf-core-1").some((c) => c.init.method === "DELETE"),
      "delete sent");
    const del = callsTo("/api/v1/roots/spc-core-1/folders/shf-core-1").find((c) => c.init.method === "DELETE")!;
    expect(headersOf(del.init)[IF_MATCH_HEADER_NAME]).toBe("3");
    await until(() => byTestId("core-storage-folders-empty") !== undefined, "empty folders");
  });

  it("renders a stale delete as the §4.3 three-column panel — verbatim, one attempt, never blind-retried", async () => {
    let conflicted = false;
    const { root } = mount({
      ["/api/v1/roots"]: () => jsonResponse(200, { roots: [ROOT, ROOT_EXTERNAL] }),
      ["/api/v1/roots/spc-core-1/folders"]: () => jsonResponse(200, {
        folders: conflicted ? [{ ...FOLDER, entityVersion: 4 }] : [FOLDER],
      }),
      ["/api/v1/roots/spc-core-1/folders/shf-core-1"]: (method) => {
        if (method !== "DELETE") throw new Error(`unexpected method ${method}`);
        // Another actor already moved the folder (version 4); every read
        // after the refusal answers the server's current row.
        conflicted = true;
        return jsonResponse(409, {
          error: {
            code: "RESOURCE_VERSION_CONFLICT",
            message: "sharing: folder moved elsewhere",
            details: { expected: "3", current: "4" },
          },
        });
      },
      ["/api/v1/roots/spc-core-1/grants"]: () => jsonResponse(200, GRANTS_VIEW),
    });
    await openDetail(root);

    byTestId("core-storage-folder-delete").click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    byTestId("confirm-ok").click();

    await until(() => byTestId("core-storage-folder-conflict") !== undefined, "conflict panel");
    expect(byTestId("core-storage-folder-conflict-error").textContent).toContain(
      "sharing: folder moved elsewhere",
    );
    // A (the version this window attempted) / B (the server's current
    // answer, filled by the re-read) / C (the refused verb).
    expect(byTestId("core-storage-folder-conflict-col-original").textContent).toContain("version 3");
    expect(byTestId("core-storage-folder-conflict-col-current").textContent).toContain("version 4");
    expect(byTestId("core-storage-folder-conflict-col-change").textContent).toContain(
      en["coreStorage.folders.delete"],
    );
    // Exactly one delete attempt — no blind retry.
    expect(callsTo("/api/v1/roots/spc-core-1/folders/shf-core-1")
      .filter((c) => c.init.method === "DELETE").length).toBe(1);
  });
});

describe("core storage authorization rows (naslo-e5td)", () => {
  it("auto-loads with the detail open (naslo-g30og) — the Load verb is only the retry", async () => {
    const { root, fetches } = mount(defaultHandlers());
    await openDetail(root);
    // No click: the grants read rides with the detail open.
    await until(() => byTestId("core-storage-grants-list") !== undefined, "grants table");
    expect(fetches.filter((c) => c.url.includes("/grants") && (c.init.method ?? "GET") === "GET")
      .length).toBeGreaterThanOrEqual(1);
    expect(document.querySelector('[data-testid="core-storage-grants-load"]')).toBeNull();
  });

  it("renders rows verbatim plus the inherited sources annotation", async () => {
    const { root } = mount(defaultHandlers());
    await openDetail(root);
    await until(() => byTestId("core-storage-grants-list") !== undefined, "grants table");

    const row = document.querySelector('[data-testid="core-storage-grant-row"]')!;
    expect(row.getAttribute("data-subject")).toBe("usr-alice");
    // naslo-0jxys: the subject column renders the NAME (the raw wire
    // subject stays on data-subject above).
    expect(row.textContent).toContain("alice");
    // Inherited sources render as read-only facts with the ancestor's
    // name and bound path (§6.1「展示父级继承来源」).
    const inherited = document.querySelector('[data-testid="core-storage-grants-inherited-list"]')!;
    // naslo-0jxys: the inherited subject renders the 组: name form (the
    // raw subject stays on the row's data-subject).
    expect(inherited.querySelector('[data-subject="group:media"]')).not.toBeNull();
    expect(inherited.textContent).toContain("Group: media");
    expect(document.querySelector('[data-testid="core-storage-grant-inherited-source"]')!.textContent)
      .toBe("srv (/srv/export)");
  });

  it("grants a typed subject ({subject} in the body) and re-reads the list", async () => {
    let reads = 0;
    const GRANTED_ROW = {
      uid: "shg-2",
      subject: "group:media",
      createdAt: "2026-10-26T09:00:00Z",
      updatedAt: "2026-10-26T09:00:00Z",
    };
    const { root, fetches } = mount({
      ...defaultHandlers(),
      ["/api/v1/roots/spc-core-1/grants"]: (method) => {
        if (method === "POST") return jsonResponse(201, GRANTED_ROW);
        reads += 1;
        return jsonResponse(200, reads === 1 ? GRANTS_VIEW : {
          ...GRANTS_VIEW,
          grants: [...GRANTS_VIEW.grants, GRANTED_ROW],
        });
      },
      ["/api/v1/roots/spc-core-1/grants/group%3Amedia"]: () => new Response(null, { status: 204 }),
    });
    await openDetail(root);
    await until(() => byTestId("core-storage-grants-list") !== undefined, "grants table");

    // naslo-0jxys: the subject is PICKED by name (the 组 row); the uid
    // colon form rides the body, never typed.
    expect(byTestId("core-storage-grant-submit").hasAttribute("disabled")).toBe(true);
    await until(() => tickPrincipal("group:media") !== null, "picker rows");
    tickPrincipal("group:media");
    expect(byTestId("core-storage-grant-submit").hasAttribute("disabled")).toBe(false);
    byTestId("core-storage-grant-form").dispatchEvent(
      new Event("submit", { bubbles: true, cancelable: true }));
    await until(() =>
      document.querySelectorAll('[data-testid="core-storage-grant-row"]').length === 2, "second row");
    const post = fetches.find((c) => c.init.method === "POST");
    expect(post !== undefined).toBe(true);
    expect(post!.url).toBe("/api/v1/roots/spc-core-1/grants");
    // The subject rides the BODY, verbatim (full RW only — no access axis).
    expect(bodyOf(post!.init)).toEqual({ subject: "group:media" });
    expect(reads).toBe(2); // the list re-read is what the table renders

    // The revoke leg still addresses the subject in the path: the group
    // colon escapes to %3A there.
    const groupRow = document.querySelector(
      '[data-testid="core-storage-grant-row"][data-subject="group:media"]')!;
    (groupRow.querySelector('[data-testid="core-storage-grant-remove"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    byTestId("confirm-ok").click();
    await until(() => fetches.some((c) => c.init.method === "DELETE"), "delete sent");
    const del = fetches.find((c) => c.init.method === "DELETE");
    expect(del!.url).toBe("/api/v1/roots/spc-core-1/grants/group%3Amedia");
  });

  it("renders typed refusals verbatim (unknown subject, admin denial)", async () => {
    const { root } = mount({
      ...defaultHandlers(),
      ["/api/v1/roots/spc-core-1/grants"]: (method) => method === "POST"
        ? jsonResponse(404, {
          error: { code: "NOT_FOUND", message: "referenced principal does not exist" },
        })
        : jsonResponse(200, GRANTS_VIEW),
    });
    await openDetail(root);
    await until(() => byTestId("core-storage-grants-list") !== undefined, "grants table");

    // naslo-0jxys: the picker only offers existing principals, so the
    // NOT_FOUND here is the "deleted since the picker loaded" window —
    // still typed, verbatim, one submit.
    await until(() => tickPrincipal("usr-alice") !== null, "picker rows");
    tickPrincipal("usr-alice");
    byTestId("core-storage-grant-form").dispatchEvent(
      new Event("submit", { bubbles: true, cancelable: true }));
    await until(() => byTestId("core-storage-grant-error") !== undefined, "grant error");
    expect(byTestId("core-storage-grant-error").textContent).toContain(
      "referenced principal does not exist",
    );

    // Admin denial (PERMISSION_DENIED) on the load: verbatim, in place —
    // the auto-load renders the refusal without a click (naslo-g30og).
    const second = mount({
      ...defaultHandlers(),
      ["/api/v1/roots/spc-core-1/grants"]: () => jsonResponse(403, {
        error: {
          code: "PERMISSION_DENIED",
          message: "storage grants: storage authorization management requires the admin role",
        },
      }),
    });
    await openDetail(second.root);
    await until(() => byTestId("core-storage-grants-error") !== undefined, "grants error");
    expect(byTestId("core-storage-grants-error").textContent).toContain(
      "storage grants: storage authorization management requires the admin role",
    );
  });
});
