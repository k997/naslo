/*
 * Sync admin view component tests (naslo-8u8d). Assertions bind
 * data-testid only; expected copy comes from the en catalog; product data
 * (direction/mode/policy words, fingerprints, UIDs, timestamps, verdict
 * words, pin versions, server refusal text) is asserted VERBATIM. The
 * wire itself is pinned in api/sync.test.ts; this file covers RENDERING
 * and the write loops over internal/api/sync.go + sync_endpoints.go +
 * sync_rebaseline.go (§8.2 verb family):
 *
 *   - endpoint registry: rows verbatim (auth method word, TOFU
 *     fingerprint SHA256: verbatim, NO credential field anywhere),
 *     honest empty note;
 *   - register: POST body exact (the password rides THIS request only),
 *     then the registry is re-read (写后必观察); the admin gate's typed
 *     403 PERMISSION_DENIED renders verbatim (never hidden, never
 *     retried); the TOFU note stands over the form;
 *   - delete: strong-tier confirm gate (cancel → no call);
 *   - capabilities: PROVEN renders the verdict + four fact axes + mode
 *     gate rows verbatim; ENDPOINT_UNAVAILABLE renders its typed reason
 *     word verbatim with the note (three-state honesty, no invented
 *     verdict);
 *   - jobs list: summaries verbatim — absent facts render their honest
 *     words (manual job, no in-flight run), openConflicts and the
 *     deleteAuthorized fact always render, load-more rides the keyset
 *     cursor only while the page is incomplete;
 *   - create: POST body exact (mirror mode → conflictPolicy "", legacy
 *     row → no mode key); refusals verbatim (admin 403 / domain
 *     UNSUPPORTED);
 *   - conflicts + resolve: pins copied VERBATIM off the conflict view
 *     (empty sourceVersion stays empty); report outcome words verbatim;
 *   - preview: action words verbatim, DELETE rows carry the
 *     requiresAuthorization marker while unauthorized, truncated
 *     disclosed; the legacy-profile typed refusal renders verbatim;
 *   - authorize-deletion: the verb EXISTS only on unauthorized
 *     MIRROR_MIRROR jobs (honest verb absence elsewhere); strong confirm
 *     → POST {} → the original stamp + replay fact verbatim;
 *   - rebaseline: strong confirm → POST {} → head/accepted/coverage
 *     verbatim.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderSyncAdminView } from "./syncView.ts";
import { en } from "../../i18n.ts";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "../../api/client.ts";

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

function lastCallTo(path: string): FetchCall {
  const list = callsTo(path);
  if (list.length === 0) throw new Error(`no call to ${path}`);
  return list[list.length - 1]!;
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

function inputOf(root: HTMLElement, testid: string): HTMLInputElement {
  const node = root.querySelector<HTMLInputElement>(`[data-testid="${testid}"]`);
  if (node === null) throw new Error(`missing input ${testid}`);
  return node;
}

function selectOf(root: HTMLElement, testid: string): HTMLSelectElement {
  const node = root.querySelector<HTMLSelectElement>(`[data-testid="${testid}"]`);
  if (node === null) throw new Error(`missing select ${testid}`);
  return node;
}

function setSelect(root: HTMLElement, testid: string, value: string): void {
  const sel = selectOf(root, testid);
  sel.value = value;
  sel.dispatchEvent(new Event("change"));
}

/* --- fixtures (wire shapes verbatim, mirrors of the Go projections) ------ */

const ENDPOINTS = {
  endpoints: [
    {
      uid: "sep-1",
      name: "offsite",
      host: "nas2.lan",
      port: 22,
      username: "syncer",
      authMethod: "PASSWORD",
      hostKeyFingerprint: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
      root: "sync",
      createdAt: "2026-10-08T00:00:00.000000000Z",
      updatedAt: "2026-10-08T00:00:00.000000000Z",
    },
  ],
};

const SPACES = {
  spaces: [
    { uid: "spc-1", name: "primary", management: "Managed", availability: "Available",
      confirmedRevision: 1, observedRevision: 1, entityVersion: 1, drift: false,
      createdAt: "2026-10-08T00:00:00.000000000Z", updatedAt: "2026-10-08T00:00:00.000000000Z" },
    { uid: "spc-2", name: "backup", management: "Managed", availability: "Available",
      confirmedRevision: 1, observedRevision: 1, entityVersion: 1, drift: false,
      createdAt: "2026-10-08T00:00:00.000000000Z", updatedAt: "2026-10-08T00:00:00.000000000Z" },
  ],
};

const MIRROR_JOB = {
  uid: "sj-mirror",
  source: { storageUid: "spc-1", scope: "photos" },
  destination: { storageUid: "spc-2", scope: "mirror" },
  direction: "ONE_WAY",
  mode: "MIRROR_MIRROR",
  conflictPolicy: "",
  deletePolicy: "MIRROR",
  filterRevision: 3,
  deleteAuthorized: false,
  activeRunState: "SCANNING",
  openConflicts: 0,
  paused: false,
  createdAt: "2026-10-08T01:02:03.000000000Z",
  updatedAt: "2026-10-08T01:02:03.000000000Z",
};

const LEGACY_JOB = {
  uid: "sj-legacy",
  source: { storageUid: "spc-1" },
  destination: { storageUid: "spc-2", scope: "docs" },
  direction: "TWO_WAY",
  conflictPolicy: "FAIL",
  deletePolicy: "KEEP_REMOTE",
  filterRevision: 1,
  dailyAtUtc: "03:30",
  deleteAuthorized: false,
  openConflicts: 2,
  paused: true,
  createdAt: "2026-10-07T01:02:03.000000000Z",
  updatedAt: "2026-10-07T01:02:03.000000000Z",
};

const JOBS_PAGE = { jobs: [MIRROR_JOB, LEGACY_JOB], nextCursor: "2026-10-07T01:02:03.000000000Z|sj-legacy", complete: false };

const CONFLICTS = {
  jobUid: "sj-legacy",
  conflicts: [
    {
      uid: "scf-1",
      pathKey: "docs/a.txt",
      state: "OPEN",
      reason: "DESTINATION_CHANGED_INDEPENDENTLY",
      policy: "FAIL",
      source: { version: "v-src-1", digest: "aa11" },
      dest: { version: "v-dst-1" },
      createdAt: "2026-10-08T00:00:00.000000000Z",
    },
    {
      uid: "scf-2",
      pathKey: "docs/gone.txt",
      state: "OPEN",
      reason: "DELETED_VS_MODIFIED",
      source: {},
      dest: { version: "v-dst-2", digest: "bb22" },
      createdAt: "2026-10-08T00:00:00.000000000Z",
    },
  ],
};

const PREVIEW = {
  jobUid: "sj-mirror",
  mode: "MIRROR_MIRROR",
  deleteAuthorized: false,
  baselineState: "VALID",
  complete: true,
  sourceItems: 3,
  destItems: 4,
  creates: 1,
  updates: 1,
  keeps: 0,
  keptRemote: 1,
  deletions: 1,
  items: [
    { pathKey: "photos/new.txt", action: "CREATE" },
    { pathKey: "photos/gone.txt", action: "DELETE", requiresAuthorization: true },
  ],
  itemsTruncated: true,
};

type Route = (url: string, method: string) => Response;

/** The standing route table: both mount reads answer, everything else is
 * per-test override. */
function baseRoute(overrides: Partial<Record<string, (method: string) => Response>> = {}): Route {
  return (url, method) => {
    const hit = overrides[url];
    if (hit !== undefined) return hit(method);
    if (url === "/api/v1/sync/endpoints" && method === "GET") return jsonResponse(200, ENDPOINTS);
    // naslo-bag6p: the create form's spaces are picked by name (listSpaces).
    if (url === "/api/v1/manager/storage/spaces" && method === "GET") return jsonResponse(200, SPACES);
    if (url === "/api/v1/sync/jobs" && method === "GET") return jsonResponse(200, JOBS_PAGE);
    return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route for ${method} ${url}` } });
  };
}

async function open(route: Route): Promise<HTMLElement> {
  fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
    route(String(input), (init?.method ?? "GET")));
  const root = document.createElement("div");
  document.body.append(root);
  renderSyncAdminView(root);
  await until(() => root.querySelector('[data-testid="sync-endpoint-row"]') !== null, "endpoint rows");
  await until(() => root.querySelector('[data-testid="sync-job-row"]') !== null, "job rows");
  // naslo-bag6p: the create form's space selects are filled from listSpaces.
  await until(
    () => root.querySelectorAll('[data-testid="sync-job-src-storage"] option').length > 1,
    "space options",
  );
  return root;
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.body.replaceChildren();
});

describe("sync endpoint registry", () => {
  it("renders registry rows verbatim — auth word, TOFU fingerprint, NO credential field", async () => {
    const root = await open(baseRoute());
    const row = root.querySelector('[data-testid="sync-endpoint-row"]');
    expect(row?.getAttribute("data-uid")).toBe("sep-1");
    expect(root.querySelector('[data-testid="sync-endpoint-name"]')?.textContent).toBe("offsite");
    expect(root.querySelector('[data-testid="sync-endpoint-host"]')?.textContent).toBe("nas2.lan:22");
    expect(root.querySelector('[data-testid="sync-endpoint-auth"]')?.textContent).toBe("PASSWORD");
    expect(root.querySelector('[data-testid="sync-endpoint-fingerprint"]')?.textContent).toBe(
      "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
    );
    // The sealed-credential honesty note stands over the registry.
    expect(root.querySelector('[data-testid="sync-endpoints-note"]')?.textContent).toBe(
      en["sync.endpoints.note"],
    );
    expect(root.querySelector('[data-testid="sync-endpoints-error"]')).toBeNull();
  });

  it("answers an empty registry with its honest empty note (no invented rows)", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === "/api/v1/sync/endpoints") return jsonResponse(200, { endpoints: [] });
      if (url === "/api/v1/sync/jobs") return jsonResponse(200, { jobs: [], complete: true });
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route for ${method} ${url}` } });
    });
    const root = document.createElement("div");
    document.body.append(root);
    renderSyncAdminView(root);
    await until(() => root.querySelector('[data-testid="sync-endpoints-empty"]') !== null, "empty note");
    expect(root.querySelector('[data-testid="sync-endpoints-empty"]')?.textContent).toBe(
      en["sync.endpoints.empty"],
    );
  });

  it("renders a registry read refusal verbatim", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(500, { error: { code: "INTERNAL", message: "boom" } }),
    );
    const root = document.createElement("div");
    document.body.append(root);
    renderSyncAdminView(root);
    await until(() => root.querySelector('[data-testid="sync-endpoints-error"]') !== null, "registry refusal");
    expect(root.querySelector('[data-testid="sync-endpoints-error"]')?.textContent).toContain(
      "Refused: INTERNAL — boom",
    );
  });

  it("POSTs the registration with the credential riding THIS body only, then re-reads the registry", async () => {
    const root = await open(baseRoute({
      "/api/v1/sync/endpoints": (method) =>
        method === "POST"
          ? jsonResponse(201, ENDPOINTS.endpoints[0])
          : jsonResponse(200, { endpoints: [...ENDPOINTS.endpoints] }),
    }));
    inputOf(root, "sync-ep-name").value = "offsite2";
    inputOf(root, "sync-ep-name").dispatchEvent(new Event("input"));
    inputOf(root, "sync-ep-host").value = "nas3.lan";
    inputOf(root, "sync-ep-host").dispatchEvent(new Event("input"));
    inputOf(root, "sync-ep-port").value = "2222";
    inputOf(root, "sync-ep-port").dispatchEvent(new Event("input"));
    inputOf(root, "sync-ep-username").value = "syncer";
    inputOf(root, "sync-ep-username").dispatchEvent(new Event("input"));
    inputOf(root, "sync-ep-password").value = "correct horse battery";
    inputOf(root, "sync-ep-password").dispatchEvent(new Event("input"));
    inputOf(root, "sync-ep-fingerprint").value = "SHA256:BBBB";
    inputOf(root, "sync-ep-fingerprint").dispatchEvent(new Event("input"));
    (root.querySelector('[data-testid="sync-endpoint-register"]') as HTMLButtonElement).click();

    await until(() => callsTo("/api/v1/sync/endpoints").some((c) => c.init.method === "POST"), "register POST");
    const post = lastCallTo("/api/v1/sync/endpoints");
    expect(post.init.method).toBe("POST");
    expect(headerOf(post, CSRF_HEADER_NAME)).toBe("csrf-abc-123");
    expect(bodyOf(post)).toEqual({
      name: "offsite2",
      host: "nas3.lan",
      port: 2222,
      username: "syncer",
      authMethod: "PASSWORD",
      password: "correct horse battery",
      hostKeyFingerprint: "SHA256:BBBB",
    });
    // 写后必观察: the registry list is read again after the 201.
    await until(
      () => callsTo("/api/v1/sync/endpoints").filter((c) => c.init.method === "GET").length >= 2,
      "registry re-read",
    );
    // The TOFU note is on the form (the platform never blind-adopts a
    // first-connect fingerprint — the operator observes it).
    expect(root.querySelector('[data-testid="sync-endpoint-register-note"]')?.textContent).toBe(
      en["sync.endpoints.register.note"],
    );
  });

  it("surfaces the admin gate's typed 403 PERMISSION_DENIED verbatim on register", async () => {
    const root = await open(baseRoute({
      "/api/v1/sync/endpoints": (method) =>
        method === "POST"
          ? jsonResponse(403, { error: { code: "PERMISSION_DENIED", message: "api: sync endpoint management requires the admin role" } })
          : jsonResponse(200, ENDPOINTS),
    }));
    inputOf(root, "sync-ep-name").value = "offsite2";
    inputOf(root, "sync-ep-name").dispatchEvent(new Event("input"));
    inputOf(root, "sync-ep-host").value = "nas3.lan";
    inputOf(root, "sync-ep-host").dispatchEvent(new Event("input"));
    inputOf(root, "sync-ep-port").value = "22";
    inputOf(root, "sync-ep-port").dispatchEvent(new Event("input"));
    inputOf(root, "sync-ep-username").value = "syncer";
    inputOf(root, "sync-ep-username").dispatchEvent(new Event("input"));
    inputOf(root, "sync-ep-password").value = "x".repeat(12);
    inputOf(root, "sync-ep-password").dispatchEvent(new Event("input"));
    inputOf(root, "sync-ep-fingerprint").value = "SHA256:BBBB";
    inputOf(root, "sync-ep-fingerprint").dispatchEvent(new Event("input"));
    (root.querySelector('[data-testid="sync-endpoint-register"]') as HTMLButtonElement).click();

    await until(() => root.querySelector('[data-testid="sync-admin-refusal"]') !== null, "admin refusal");
    expect(root.querySelector('[data-testid="sync-admin-refusal-message"]')?.textContent).toBe(
      "api: sync endpoint management requires the admin role",
    );
    expect(root.querySelector('[data-testid="sync-admin-refusal-hint"]')?.textContent).toBe(
      en["sync.adminRefusal.hint"],
    );
  });

  it("removes a registration only through the strong confirm gate (cancel → no call)", async () => {
    const root = await open(baseRoute({
      "/api/v1/sync/endpoints/sep-1": (method) =>
        method === "DELETE" ? new Response(null, { status: 204 }) : jsonResponse(404, { error: { code: "NOT_FOUND", message: "no route" } }),
    }));
    (root.querySelector('[data-testid="sync-endpoint-delete"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "confirm dialog");
    // Strong tier shows the resource name VERBATIM.
    expect(document.querySelector('[data-testid="confirm-resource-name"]')?.textContent).toBe("offsite");
    (document.querySelector('[data-testid="confirm-cancel"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') === null, "dialog closed");
    expect(callsTo("/api/v1/sync/endpoints/sep-1")).toEqual([]);

    (root.querySelector('[data-testid="sync-endpoint-delete"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "confirm dialog again");
    const input = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    input.value = "offsite";
    input.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => callsTo("/api/v1/sync/endpoints/sep-1").length === 1, "delete call");
    const del = lastCallTo("/api/v1/sync/endpoints/sep-1");
    expect(del.init.method).toBe("DELETE");
    expect(headerOf(del, CSRF_HEADER_NAME)).toBe("csrf-abc-123");
    // 写后必观察: the registry is re-read after the 204.
    await until(
      () => callsTo("/api/v1/sync/endpoints").filter((c) => c.init.method === "GET").length >= 2,
      "registry re-read",
    );
  });
});

describe("sync endpoint capabilities (three-state probe)", () => {
  it("renders PROVEN with the four fact axes and the mode gate rows verbatim", async () => {
    const root = await open(baseRoute({
      "/api/v1/sync/endpoints/sep-1/capabilities": () =>
        jsonResponse(200, {
          uid: "sep-1",
          verdict: "CAPABILITIES_PROVEN",
          capabilities: { enumeration: true, fencedWrite: true, contentIdentity: false, conditionalDeletion: true },
          modeGates: [
            { mode: "MIRROR_UPDATE", enabled: false, reason: "CONTENT_IDENTITY_REQUIRED" },
            { mode: "MIRROR_MIRROR", enabled: false, reason: "CONTENT_IDENTITY_REQUIRED" },
          ],
        }),
    }));
    (root.querySelector('[data-testid="sync-endpoint-capabilities"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="sync-capabilities"]') !== null, "capabilities panel");
    expect(root.querySelector('[data-testid="sync-capabilities-verdict"]')?.textContent).toBe("CAPABILITIES_PROVEN");
    // One honest note line per verdict word, next to the word.
    expect(root.querySelector('[data-testid="sync-capabilities-verdict-note"]')?.textContent).toBe(
      en["sync.capabilities.verdict.CAPABILITIES_PROVEN"],
    );
    // naslo-g30og: the fact renders yes/no in user language; the raw word
    // survives on data-word for evidence.
    expect(root.querySelector('[data-testid="sync-cap-fact-enumeration"]')?.textContent).toBe(en["labels.boolean.yes"]);
    expect(root.querySelector('[data-testid="sync-cap-fact-contentIdentity"]')?.textContent).toBe(en["labels.boolean.no"]);
    expect(root.querySelector('[data-testid="sync-cap-fact-contentIdentity"]')?.getAttribute("data-word")).toBe("false");
    const gates = [...root.querySelectorAll('[data-testid="sync-capabilities-gate"]')];
    expect(gates).toHaveLength(2);
    expect(gates[0]!.getAttribute("data-mode")).toBe("MIRROR_UPDATE");
    expect(gates[0]!.querySelector('[data-testid="sync-gate-reason"]')?.textContent).toBe(
      "CONTENT_IDENTITY_REQUIRED",
    );
  });

  it("renders ENDPOINT_UNAVAILABLE with its typed reason word verbatim and no invented facts", async () => {
    const root = await open(baseRoute({
      "/api/v1/sync/endpoints/sep-1/capabilities": () =>
        jsonResponse(200, { uid: "sep-1", verdict: "ENDPOINT_UNAVAILABLE", detail: "SFTP_HOST_KEY_MISMATCH" }),
    }));
    (root.querySelector('[data-testid="sync-endpoint-capabilities"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="sync-capabilities"]') !== null, "capabilities panel");
    expect(root.querySelector('[data-testid="sync-capabilities-verdict"]')?.textContent).toBe(
      "ENDPOINT_UNAVAILABLE",
    );
    expect(root.querySelector('[data-testid="sync-capabilities-detail"]')?.textContent).toBe(
      "SFTP_HOST_KEY_MISMATCH",
    );
    expect(root.querySelector('[data-testid="sync-capabilities-verdict-note"]')?.textContent).toBe(
      en["sync.capabilities.verdict.ENDPOINT_UNAVAILABLE"],
    );
    expect(root.querySelector('[data-testid="sync-cap-fact-enumeration"]')).toBeNull();
    expect(root.querySelector('[data-testid="sync-capabilities-gate"]')).toBeNull();
  });
});

describe("sync job list", () => {
  it("renders job rows verbatim with the absent-fact honesty words", async () => {
    const root = await open(baseRoute());
    const rows = [...root.querySelectorAll('[data-testid="sync-job-row"]')];
    expect(rows).toHaveLength(2);
    const mirror = rows.find((r) => r.getAttribute("data-uid") === "sj-mirror")!;
    // naslo-g30og: the policy cell reads in user language; the RAW wire
    // words ride the cell's title (evidence stays one hover away).
    const policyCell = mirror.querySelector('[data-testid="sync-job-policy"]')!;
    expect(policyCell.textContent).toContain(en["sync.word.direction.ONE_WAY"]);
    expect(policyCell.textContent).toContain(en["sync.word.mode.MIRROR_MIRROR"]);
    expect(policyCell.textContent).toContain(en["sync.word.delete.MIRROR"]);
    expect(policyCell.getAttribute("title")).toContain("ONE_WAY");
    expect(policyCell.getAttribute("title")).toContain("r3");
    expect(mirror.querySelector('[data-testid="sync-job-uid"]')?.getAttribute("title")).toBe("sj-mirror");
    expect(mirror.querySelector('[data-testid="sync-job-runstate"]')?.textContent).toBe(en["sync.word.run.SCANNING"]);
    expect(mirror.querySelector('[data-testid="sync-job-runstate"]')?.getAttribute("data-word")).toBe("SCANNING");
    expect(mirror.querySelector('[data-testid="sync-job-schedule"]')?.textContent).toBe(en["sync.jobs.manual"]);
    expect(mirror.querySelector('[data-testid="sync-job-auth"]')?.textContent).toBe(en["labels.boolean.no"]);
    // The MIRROR_MIRROR + unauthorized job carries the authorize verb.
    expect(mirror.querySelector('[data-testid="sync-job-authorize"]')).not.toBeNull();

    const legacy = rows.find((r) => r.getAttribute("data-uid") === "sj-legacy")!;
    expect(legacy.querySelector('[data-testid="sync-job-policy"]')?.textContent).toContain(en["sync.word.direction.TWO_WAY"]);
    expect(legacy.querySelector('[data-testid="sync-job-schedule"]')?.textContent).toBe("03:30");
    expect(legacy.querySelector('[data-testid="sync-job-runstate"]')?.textContent).toBe(en["sync.jobs.noRun"]);
    expect(legacy.querySelector('[data-testid="sync-job-conflicts"]')?.textContent).toBe("2");
    // Honest verb absence: no deletion-propagation verb off a non-mirror job.
    expect(legacy.querySelector('[data-testid="sync-job-authorize"]')).toBeNull();
    // The page is incomplete → the keyset load-more is offered.
    expect(root.querySelector('[data-testid="sync-jobs-more"]')).not.toBeNull();
  });

  it("answers an empty job list with its honest empty note and no load-more", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === "/api/v1/sync/endpoints") return jsonResponse(200, { endpoints: [] });
      if (url === "/api/v1/sync/jobs") return jsonResponse(200, { jobs: [], complete: true });
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route for ${method} ${url}` } });
    });
    const root = document.createElement("div");
    document.body.append(root);
    renderSyncAdminView(root);
    await until(() => root.querySelector('[data-testid="sync-jobs-empty"]') !== null, "jobs empty note");
    expect(root.querySelector('[data-testid="sync-jobs-empty"]')?.textContent).toBe(en["sync.jobs.empty"]);
    expect(root.querySelector('[data-testid="sync-jobs-more"]')).toBeNull();
  });

  it("loads the next keyset page through the cursor anchor", async () => {
    const root = await open(baseRoute());
    (root.querySelector('[data-testid="sync-jobs-more"]') as HTMLButtonElement).click();
    await until(
      () => calls().some((c) => c.url.includes("cursor=") && c.url.startsWith("/api/v1/sync/jobs")),
      "cursor page",
    );
    const page = calls().find((c) => c.url.includes("cursor="))!;
    expect(page.url).toBe(
      `/api/v1/sync/jobs?cursor=${encodeURIComponent(JOBS_PAGE.nextCursor)}`,
    );
  });
});

describe("sync job create", () => {
  it("POSTs the exact spec — mirror mode carries conflictPolicy \"\" and the admitted delete word", async () => {
    const root = await open(baseRoute({
      "/api/v1/sync/jobs": (method) =>
        method === "POST" ? jsonResponse(201, MIRROR_JOB) : jsonResponse(200, JOBS_PAGE),
    }));
    setSelect(root, "sync-job-src-storage", "spc-1");
    inputOf(root, "sync-job-src-scope").value = "photos";
    inputOf(root, "sync-job-src-scope").dispatchEvent(new Event("input"));
    setSelect(root, "sync-job-dst-storage", "spc-2");
    inputOf(root, "sync-job-dst-scope").value = "mirror";
    inputOf(root, "sync-job-dst-scope").dispatchEvent(new Event("input"));
    setSelect(root, "sync-job-direction", "ONE_WAY");
    setSelect(root, "sync-job-mode", "MIRROR_MIRROR");
    inputOf(root, "sync-job-filterrev").value = "3";
    inputOf(root, "sync-job-filterrev").dispatchEvent(new Event("input"));
    // Mirror modes have NO conflict face: the field is disabled and reads "".
    expect(selectOf(root, "sync-job-conflict").disabled).toBe(true);
    (root.querySelector('[data-testid="sync-job-create"]') as HTMLButtonElement).click();

    await until(() => callsTo("/api/v1/sync/jobs").some((c) => c.init.method === "POST"), "create POST");
    const post = lastCallTo("/api/v1/sync/jobs");
    expect(post.init.method).toBe("POST");
    expect(headerOf(post, CSRF_HEADER_NAME)).toBe("csrf-abc-123");
    expect(headerOf(post, "Idempotency-Key")).toBeTruthy();
    expect(bodyOf(post)).toEqual({
      source: { storageUid: "spc-1", scope: "photos" },
      destination: { storageUid: "spc-2", scope: "mirror" },
      direction: "ONE_WAY",
      mode: "MIRROR_MIRROR",
      conflictPolicy: "",
      deletePolicy: "MIRROR",
      filterRevision: 3,
    });
  });

  it("POSTs a legacy conflict-face spec without a mode key (the wire reads back \"\")", async () => {
    const root = await open(baseRoute({
      "/api/v1/sync/jobs": (method) =>
        method === "POST" ? jsonResponse(201, LEGACY_JOB) : jsonResponse(200, JOBS_PAGE),
    }));
    setSelect(root, "sync-job-src-storage", "spc-1");
    setSelect(root, "sync-job-dst-storage", "spc-2");
    setSelect(root, "sync-job-direction", "TWO_WAY");
    setSelect(root, "sync-job-mode", "");
    expect(selectOf(root, "sync-job-conflict").disabled).toBe(false);
    setSelect(root, "sync-job-conflict", "FAIL");
    setSelect(root, "sync-job-delete", "KEEP_REMOTE");
    inputOf(root, "sync-job-filterrev").value = "1";
    inputOf(root, "sync-job-filterrev").dispatchEvent(new Event("input"));
    (root.querySelector('[data-testid="sync-job-create"]') as HTMLButtonElement).click();

    await until(() => callsTo("/api/v1/sync/jobs").some((c) => c.init.method === "POST"), "create POST");
    expect(bodyOf(lastCallTo("/api/v1/sync/jobs"))).toEqual({
      source: { storageUid: "spc-1" },
      destination: { storageUid: "spc-2" },
      direction: "TWO_WAY",
      conflictPolicy: "FAIL",
      deletePolicy: "KEEP_REMOTE",
      filterRevision: 1,
    });
  });

  it("surfaces the domain's typed UNSUPPORTED admission refusal verbatim (no invented admission)", async () => {
    const root = await open(baseRoute({
      "/api/v1/sync/jobs": (method) =>
        method === "POST"
          ? jsonResponse(422, {
              error: { code: "UNSUPPORTED", message: "sync: deletePolicy KEEP_REMOTE is not admitted for MIRROR_MIRROR" },
            })
          : jsonResponse(200, JOBS_PAGE),
    }));
    setSelect(root, "sync-job-src-storage", "spc-1");
    setSelect(root, "sync-job-dst-storage", "spc-2");
    setSelect(root, "sync-job-mode", "MIRROR_MIRROR");
    setSelect(root, "sync-job-delete", "KEEP_REMOTE");
    inputOf(root, "sync-job-filterrev").value = "3";
    inputOf(root, "sync-job-filterrev").dispatchEvent(new Event("input"));
    (root.querySelector('[data-testid="sync-job-create"]') as HTMLButtonElement).click();

    await until(() => root.querySelector('[data-testid="sync-job-create-error"]') !== null, "create refusal");
    expect(root.querySelector('[data-testid="sync-job-create-error"]')?.textContent).toContain(
      "Refused: UNSUPPORTED — sync: deletePolicy KEEP_REMOTE is not admitted for MIRROR_MIRROR",
    );
  });
});

describe("sync conflicts and resolve Plan", () => {
  it("renders OPEN conflicts with the resolution pins verbatim and resolves with copied pins", async () => {
    const root = await open(baseRoute({
      "/api/v1/sync/jobs/sj-legacy/conflicts": () => jsonResponse(200, CONFLICTS),
      "/api/v1/sync/jobs/sj-legacy/conflicts/resolve": () =>
        jsonResponse(200, {
          jobUid: "sj-legacy",
          applied: [
            { conflictUid: "scf-1", pathKey: "docs/a.txt", decision: "KEEP_BOTH", outcome: "RESOLVED" },
            { conflictUid: "scf-2", pathKey: "docs/gone.txt", decision: "KEEP_REMOTE", outcome: "RESOLVED" },
          ],
        }),
    }));
    // Select the legacy job (two open conflicts) → detail opens.
    (root.querySelectorAll('[data-testid="sync-job-row"]')[1] as HTMLElement).click();
    await until(() => root.querySelector('[data-testid="sync-job-detail"]') !== null, "job detail");
    await until(() => root.querySelectorAll('[data-testid="sync-conflict-row"]').length === 2, "conflict rows");

    const rows = [...root.querySelectorAll('[data-testid="sync-conflict-row"]')];
    expect(rows[0]!.getAttribute("data-uid")).toBe("scf-1");
    expect(rows[0]!.querySelector('[data-testid="sync-conflict-path"]')?.textContent).toBe("docs/a.txt");
    expect(rows[0]!.querySelector('[data-testid="sync-conflict-reason"]')?.textContent).toBe(
      "DESTINATION_CHANGED_INDEPENDENTLY",
    );
    expect(rows[0]!.querySelector('[data-testid="sync-conflict-pins"]')?.textContent).toContain("v-src-1");
    // The delete-side conflict renders its empty source pin honestly.
    expect(rows[1]!.querySelector('[data-testid="sync-conflict-pins"]')?.textContent).toContain(
      en["sync.conflicts.sourceAbsent"],
    );

    // Decisions: row 1 KEEP_BOTH, row 2 KEEP_REMOTE (source missing pin stays empty).
    const d1 = selectOf(rows[0] as HTMLElement, "sync-conflict-decision");
    d1.value = "KEEP_BOTH";
    d1.dispatchEvent(new Event("change"));
    const d2 = selectOf(rows[1] as HTMLElement, "sync-conflict-decision");
    d2.value = "KEEP_REMOTE";
    d2.dispatchEvent(new Event("change"));
    (root.querySelector('[data-testid="sync-conflicts-resolve"]') as HTMLButtonElement).click();

    await until(() => callsTo("/api/v1/sync/jobs/sj-legacy/conflicts/resolve").length === 1, "resolve POST");
    const post = lastCallTo("/api/v1/sync/jobs/sj-legacy/conflicts/resolve");
    expect(post.init.method).toBe("POST");
    expect(headerOf(post, CSRF_HEADER_NAME)).toBe("csrf-abc-123");
    expect(headerOf(post, "Idempotency-Key")).toBeTruthy();
    expect(bodyOf(post)).toEqual({
      selections: [
        {
          conflictUid: "scf-1",
          decision: "KEEP_BOTH",
          sourceVersion: "v-src-1",
          sourceDigest: "aa11",
          destinationVersion: "v-dst-1",
        },
        {
          conflictUid: "scf-2",
          decision: "KEEP_REMOTE",
          sourceVersion: "",
          destinationVersion: "v-dst-2",
          destinationDigest: "bb22",
        },
      ],
    });
    await until(() => root.querySelectorAll('[data-testid="sync-resolve-outcome"]').length === 2, "resolve report");
    const outcomes = [...root.querySelectorAll('[data-testid="sync-resolve-outcome-word"]')];
    expect(outcomes.map((o) => o.textContent)).toEqual(["RESOLVED", "RESOLVED"]);
  });

  it("renders the resolve report's per-item FAILED outcome verbatim", async () => {
    const root = await open(baseRoute({
      "/api/v1/sync/jobs/sj-legacy/conflicts": () => jsonResponse(200, CONFLICTS),
      "/api/v1/sync/jobs/sj-legacy/conflicts/resolve": () =>
        jsonResponse(200, {
          jobUid: "sj-legacy",
          applied: [
            {
              conflictUid: "scf-1",
              pathKey: "docs/a.txt",
              decision: "MANUAL",
              outcome: "FAILED",
              detail: "destination version pin drifted",
            },
          ],
        }),
    }));
    (root.querySelectorAll('[data-testid="sync-job-row"]')[1] as HTMLElement).click();
    await until(() => root.querySelector('[data-testid="sync-job-detail"]') !== null, "job detail");
    await until(() => root.querySelectorAll('[data-testid="sync-conflict-row"]').length === 2, "conflict rows");
    const d1 = selectOf(root.querySelectorAll('[data-testid="sync-conflict-row"]')[0] as HTMLElement, "sync-conflict-decision");
    d1.value = "MANUAL";
    d1.dispatchEvent(new Event("change"));
    (root.querySelector('[data-testid="sync-conflicts-resolve"]') as HTMLButtonElement).click();
    await until(() => root.querySelectorAll('[data-testid="sync-resolve-outcome"]').length === 1, "resolve report");
    expect(root.querySelector('[data-testid="sync-resolve-outcome-word"]')?.textContent).toBe("FAILED");
    expect(root.querySelector('[data-testid="sync-resolve-outcome-detail"]')?.textContent).toBe(
      "destination version pin drifted",
    );
  });

  it("surfaces the admin gate's typed 403 PERMISSION_DENIED verbatim on resolve", async () => {
    const root = await open(baseRoute({
      "/api/v1/sync/jobs/sj-legacy/conflicts": () => jsonResponse(200, CONFLICTS),
      "/api/v1/sync/jobs/sj-legacy/conflicts/resolve": () =>
        jsonResponse(403, { error: { code: "PERMISSION_DENIED", message: "api: sync task writes require the admin role" } }),
    }));
    (root.querySelectorAll('[data-testid="sync-job-row"]')[1] as HTMLElement).click();
    await until(() => root.querySelector('[data-testid="sync-job-detail"]') !== null, "job detail");
    await until(() => root.querySelectorAll('[data-testid="sync-conflict-row"]').length === 2, "conflict rows");
    const d1 = selectOf(root.querySelectorAll('[data-testid="sync-conflict-row"]')[0] as HTMLElement, "sync-conflict-decision");
    d1.value = "KEEP_BOTH";
    d1.dispatchEvent(new Event("change"));
    (root.querySelector('[data-testid="sync-conflicts-resolve"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="sync-admin-refusal"]') !== null, "admin refusal");
    expect(root.querySelector('[data-testid="sync-admin-refusal-message"]')?.textContent).toBe(
      "api: sync task writes require the admin role",
    );
  });
});

describe("sync mirror preview and destructive verbs", () => {
  it("renders the preview facts, action words verbatim and the requiresAuthorization markers", async () => {
    const root = await open(baseRoute({
      "/api/v1/sync/jobs/sj-mirror/preview": () => jsonResponse(200, PREVIEW),
    }));
    (root.querySelectorAll('[data-testid="sync-job-row"]')[0] as HTMLElement).click();
    await until(() => root.querySelector('[data-testid="sync-job-detail"]') !== null, "job detail");
    await until(() => root.querySelector('[data-testid="sync-job-preview"]') !== null, "preview panel");
    // naslo-g30og: mode/baseline/auth read in user language; the raw
    // words survive on data-word.
    expect(root.querySelector('[data-testid="sync-preview-mode"]')?.textContent).toBe(en["sync.word.mode.MIRROR_MIRROR"]);
    expect(root.querySelector('[data-testid="sync-preview-mode"]')?.getAttribute("data-word")).toBe("MIRROR_MIRROR");
    expect(root.querySelector('[data-testid="sync-preview-auth"]')?.textContent).toBe(en["labels.boolean.no"]);
    expect(root.querySelector('[data-testid="sync-preview-baseline"]')?.textContent).toBe(en["sync.preview.baseline.VALID.word"]);
    expect(root.querySelector('[data-testid="sync-preview-baseline"]')?.getAttribute("data-word")).toBe("VALID");
    expect(root.querySelector('[data-testid="sync-preview-baseline-note"]')?.textContent).toBe(
      en["sync.preview.baseline.VALID"],
    );
    const items = [...root.querySelectorAll('[data-testid="sync-preview-item"]')];
    expect(items).toHaveLength(2);
    expect(items[0]!.querySelector('[data-testid="sync-preview-action"]')?.textContent).toBe("CREATE");
    expect(items[1]!.querySelector('[data-testid="sync-preview-action"]')?.textContent).toBe("DELETE");
    expect(items[1]!.getAttribute("data-requires-authorization")).toBe("true");
    // The DELETE row carries the honest 「已授权才删」 note line.
    expect(items[1]!.querySelector('[data-testid="sync-preview-requires-auth"]')?.textContent).toBe(
      en["sync.preview.requiresAuth"],
    );
    expect(items[0]!.querySelector('[data-testid="sync-preview-requires-auth"]')).toBeNull();
    expect(root.querySelector('[data-testid="sync-preview-truncated"]')?.textContent).toBe(
      en["sync.preview.truncated"],
    );
  });

  it("renders the legacy-profile preview refusal verbatim (its face is the conflict view)", async () => {
    const root = await open(baseRoute({
      "/api/v1/sync/jobs/sj-legacy/preview": () =>
        jsonResponse(422, {
          error: { code: "UNSUPPORTED", message: "sync: job is not a mirror profile; its face is the conflict resolution view" },
        }),
    }));
    (root.querySelectorAll('[data-testid="sync-job-row"]')[1] as HTMLElement).click();
    await until(() => root.querySelector('[data-testid="sync-job-detail"]') !== null, "job detail");
    await until(() => root.querySelector('[data-testid="sync-preview-error"]') !== null, "preview refusal");
    expect(root.querySelector('[data-testid="sync-preview-error"]')?.textContent).toContain(
      "Refused: UNSUPPORTED — sync: job is not a mirror profile; its face is the conflict resolution view",
    );
  });

  it("authorizes deletion propagation through the strong confirm gate and renders the original stamp + replay fact", async () => {
    const root = await open(baseRoute({
      "/api/v1/sync/jobs/sj-mirror/authorize-deletion": () =>
        jsonResponse(200, { jobUid: "sj-mirror", authorizedAt: "2026-10-08T05:06:07.000000000Z", alreadyAuthorized: true }),
    }));
    (root.querySelectorAll('[data-testid="sync-job-row"]')[0] as HTMLElement).click();
    await until(() => root.querySelector('[data-testid="sync-job-detail"]') !== null, "job detail");
    const authorize = root.querySelector('[data-testid="sync-job-authorize"]') as HTMLButtonElement;
    expect(authorize).not.toBeNull();
    authorize.click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "confirm dialog");
    expect(document.querySelector('[data-testid="confirm-resource-name"]')?.textContent).toBe("sj-mirror");
    const input = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    input.value = "sj-mirror";
    input.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();

    await until(() => callsTo("/api/v1/sync/jobs/sj-mirror/authorize-deletion").length === 1, "authorize POST");
    const post = lastCallTo("/api/v1/sync/jobs/sj-mirror/authorize-deletion");
    expect(post.init.method).toBe("POST");
    expect(bodyOf(post)).toEqual({}); // 无字段命令体
    await until(() => root.querySelector('[data-testid="sync-authorize-result"]') !== null, "authorize result");
    expect(root.querySelector('[data-testid="sync-authorize-at"]')?.textContent).toBe(
      "2026-10-08T05:06:07.000000000Z",
    );
    expect(root.querySelector('[data-testid="sync-authorize-replayed"]')?.textContent).toBe(
      en["sync.authorize.replayed"],
    );
  });

  // naslo-kwppx 计数回执:呈现面被截断且有计划删除时,确认对话框必须展示
  // 全量总数,请求必须回传 deletionsExpected(计数逐字来自预览投影)。
  it("shows the authoritative total in the confirm dialog and rides the deletionsExpected receipt when the preview is truncated", async () => {
    const root = await open(baseRoute({
      "/api/v1/sync/jobs/sj-mirror/preview": () =>
        jsonResponse(200, { ...PREVIEW, deletions: 152, itemsTruncated: true }),
      "/api/v1/sync/jobs/sj-mirror/authorize-deletion": () =>
        jsonResponse(200, { jobUid: "sj-mirror", authorizedAt: "2026-10-08T05:06:07.000000000Z", alreadyAuthorized: false }),
    }));
    (root.querySelectorAll('[data-testid="sync-job-row"]')[0] as HTMLElement).click();
    await until(() => root.querySelector('[data-testid="sync-job-preview"]') !== null, "preview panel");
    (root.querySelector('[data-testid="sync-job-authorize"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "confirm dialog");
    const message = document.querySelector('[data-testid="confirm-message"]')?.textContent ?? "";
    expect(message).toContain(en["sync.preview.truncated"]); // 截断如实进确认面
    expect(message).toContain("152"); // 全量总数(不是 100 条样本)
    const input = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    input.value = "sj-mirror";
    input.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => callsTo("/api/v1/sync/jobs/sj-mirror/authorize-deletion").length === 1, "authorize POST");
    const post = lastCallTo("/api/v1/sync/jobs/sj-mirror/authorize-deletion");
    expect(post.init.method).toBe("POST");
    expect(bodyOf(post)).toEqual({ deletionsExpected: 152 }); // 计数回执逐字回传
    await until(() => root.querySelector('[data-testid="sync-authorize-result"]') !== null, "authorize result");
  });

  it("keeps the no-receipt {} body when the loaded preview is not truncated (existing flow unchanged)", async () => {
    const root = await open(baseRoute({
      "/api/v1/sync/jobs/sj-mirror/preview": () =>
        jsonResponse(200, { ...PREVIEW, itemsTruncated: undefined, deletions: 3 }),
      "/api/v1/sync/jobs/sj-mirror/authorize-deletion": () =>
        jsonResponse(200, { jobUid: "sj-mirror", authorizedAt: "2026-10-08T05:06:07.000000000Z", alreadyAuthorized: false }),
    }));
    (root.querySelectorAll('[data-testid="sync-job-row"]')[0] as HTMLElement).click();
    await until(() => root.querySelector('[data-testid="sync-job-preview"]') !== null, "preview panel");
    (root.querySelector('[data-testid="sync-job-authorize"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "confirm dialog");
    const input = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    input.value = "sj-mirror";
    input.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => callsTo("/api/v1/sync/jobs/sj-mirror/authorize-deletion").length === 1, "authorize POST");
    expect(bodyOf(lastCallTo("/api/v1/sync/jobs/sj-mirror/authorize-deletion"))).toEqual({}); // 无字段命令体
    await until(() => root.querySelector('[data-testid="sync-authorize-result"]') !== null, "authorize result");
  });

  it("renders the server's typed receipt refusal verbatim (truncated preview, missing receipt)", async () => {
    const root = await open(baseRoute({
      "/api/v1/sync/jobs/sj-mirror/preview": () =>
        jsonResponse(200, { ...PREVIEW, deletions: 152, itemsTruncated: true }),
      "/api/v1/sync/jobs/sj-mirror/authorize-deletion": () =>
        jsonResponse(422, {
          error: {
            code: "SCHEMA_INVALID",
            message: "sync: the diff preview is truncated; the confirmation must carry the deletion count receipt",
            details: { field: "deletionsExpected", deletions: "152" },
          },
        }),
    }));
    (root.querySelectorAll('[data-testid="sync-job-row"]')[0] as HTMLElement).click();
    await until(() => root.querySelector('[data-testid="sync-job-preview"]') !== null, "preview panel");
    (root.querySelector('[data-testid="sync-job-authorize"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "confirm dialog");
    const input = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    input.value = "sj-mirror";
    input.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="sync-authorize-error"]') !== null, "authorize refusal");
    expect(root.querySelector('[data-testid="sync-authorize-error"]')?.textContent).toContain(
      "Refused: SCHEMA_INVALID — sync: the diff preview is truncated; the confirmation must carry the deletion count receipt",
    );
  });

  it("re-confirms the baseline through the strong confirm gate and renders the readmission report", async () => {
    const root = await open(baseRoute({
      "/api/v1/sync/jobs/sj-mirror/rebaseline": () =>
        jsonResponse(200, {
          jobUid: "sj-mirror",
          head: "bh-2",
          supersededHead: "bh-1",
          accepted: 7,
          coverage: { complete: true, sourceItems: 7, destItems: 7 },
        }),
    }));
    (root.querySelectorAll('[data-testid="sync-job-row"]')[0] as HTMLElement).click();
    await until(() => root.querySelector('[data-testid="sync-job-detail"]') !== null, "job detail");
    (root.querySelector('[data-testid="sync-job-rebaseline"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "confirm dialog");
    const input = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    input.value = "sj-mirror";
    input.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();

    await until(() => callsTo("/api/v1/sync/jobs/sj-mirror/rebaseline").length === 1, "rebaseline POST");
    const post = lastCallTo("/api/v1/sync/jobs/sj-mirror/rebaseline");
    expect(post.init.method).toBe("POST");
    expect(bodyOf(post)).toEqual({}); // 无字段命令体
    await until(() => root.querySelector('[data-testid="sync-rebaseline-result"]') !== null, "rebaseline result");
    expect(root.querySelector('[data-testid="sync-rebaseline-head"]')?.textContent).toBe("bh-2");
    expect(root.querySelector('[data-testid="sync-rebaseline-superseded"]')?.textContent).toBe("bh-1");
    expect(root.querySelector('[data-testid="sync-rebaseline-accepted"]')?.textContent).toBe("7");
    expect(root.querySelector('[data-testid="sync-rebaseline-coverage"]')?.textContent).toContain("true");
    expect(root.querySelector('[data-testid="sync-rebaseline-coverage"]')?.textContent).toContain("7");
  });

  it("surfaces the rebaseline typed refusal verbatim (endpoint unreachable stays on screen)", async () => {
    const root = await open(baseRoute({
      "/api/v1/sync/jobs/sj-mirror/rebaseline": () =>
        jsonResponse(503, { error: { code: "SERVER_BUSY", message: "sync: source endpoint unstable" } }),
    }));
    (root.querySelectorAll('[data-testid="sync-job-row"]')[0] as HTMLElement).click();
    await until(() => root.querySelector('[data-testid="sync-job-detail"]') !== null, "job detail");
    (root.querySelector('[data-testid="sync-job-rebaseline"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "confirm dialog");
    const input = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    input.value = "sj-mirror";
    input.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="sync-rebaseline-error"]') !== null, "rebaseline refusal");
    expect(root.querySelector('[data-testid="sync-rebaseline-error"]')?.textContent).toContain(
      "Refused: SERVER_BUSY — sync: source endpoint unstable",
    );
  });
});

describe("sync task control (naslo-y6b1)", () => {
  it("renders the scheduling pause fact per row and offers Run/Pause/Resume", async () => {
    const root = await open(baseRoute());
    const rows = [...root.querySelectorAll('[data-testid="sync-job-row"]')];
    const legacy = rows.find((r) => r.getAttribute("data-uid") === "sj-legacy")!;
    // The paused bit is its own fact — not "disabled".
    expect(legacy.querySelector('[data-testid="sync-job-paused"]')?.textContent).toBe(en["sync.control.paused"]);
    expect(legacy.querySelector('[data-testid="sync-job-resume"]')).not.toBeNull();
    expect(legacy.querySelector('[data-testid="sync-job-pause"]')).toBeNull();
    const mirror = rows.find((r) => r.getAttribute("data-uid") === "sj-mirror")!;
    expect(mirror.querySelector('[data-testid="sync-job-paused"]')).toBeNull();
    expect(mirror.querySelector('[data-testid="sync-job-pause"]')).not.toBeNull();
    // Both rows carry Run now.
    for (const row of rows) {
      expect(row.querySelector('[data-testid="sync-job-run"]')).not.toBeNull();
    }
  });

  it("Run Now posts the idempotency key, answers 202, and observes the operation row to its terminal state", async () => {
    let runPolls = 0;
    const route = baseRoute({
      "/api/v1/sync/jobs/sj-mirror/run": () =>
        jsonResponse(202, {
          uid: "op-run-1",
          kind: "sync.run",
          target: "sync/job/sj-mirror",
          state: "queued",
          createdAt: "2026-10-08T02:00:00.000000000Z",
        }),
      "/api/v1/operations/op-run-1": () => {
        runPolls += 1;
        return jsonResponse(200, {
          uid: "op-run-1",
          kind: "sync.run",
          target: "sync/job/sj-mirror",
          state: runPolls > 1 ? "succeeded" : "running",
          danger: "NORMAL",
          confirm: "NOT_REQUIRED",
          progressDone: 0,
          progressTotal: 0,
          createdAt: "2026-10-08T02:00:00.000000000Z",
          updatedAt: "2026-10-08T02:00:00.000000000Z",
        });
      },
    });
    const root = await open(route);
    const mirror = [...root.querySelectorAll('[data-testid="sync-job-row"]')].find(
      (r) => r.getAttribute("data-uid") === "sj-mirror",
    )!;
    (mirror.querySelector('[data-testid="sync-job-run"]') as HTMLButtonElement).click();
    await until(() => calls().some((c) => c.url === "/api/v1/sync/jobs/sj-mirror/run"), "run request");
    const run = calls().find((c) => c.url === "/api/v1/sync/jobs/sj-mirror/run")!;
    expect(run.init.method).toBe("POST");
    const key = (run.init.headers as Record<string, string> | undefined)?.["Idempotency-Key"];
    expect(key).not.toBe("");
    await until(
      () => root.querySelector('[data-testid="sync-control-status"]')?.getAttribute("data-word") === "final",
      "terminal status",
    );
    const status = root.querySelector('[data-testid="sync-control-status"]')!;
    expect(status.textContent).toContain(en["sync.control.status.done"]);
    // Accepted was never rendered as done before the row settled.
    expect(runPolls).toBeGreaterThanOrEqual(2);
  });

  it("Pause answers with the post-effect summary and the row re-reads paused", async () => {
    let paused = false;
    const route = baseRoute({
      "/api/v1/sync/jobs/sj-mirror/pause": () => {
        paused = true;
        return jsonResponse(200, { ...MIRROR_JOB, paused: true });
      },
    });
    const root = await open(route);
    const mirror = [...root.querySelectorAll('[data-testid="sync-job-row"]')].find(
      (r) => r.getAttribute("data-uid") === "sj-mirror",
    )!;
    (mirror.querySelector('[data-testid="sync-job-pause"]') as HTMLButtonElement).click();
    await until(() => calls().some((c) => c.url === "/api/v1/sync/jobs/sj-mirror/pause"), "pause request");
    expect(paused).toBe(true);
    await until(
      () => root.querySelector('[data-testid="sync-control-status"]')?.getAttribute("data-word") === "final",
      "pause status",
    );
    expect(root.querySelector('[data-testid="sync-control-status"]')?.textContent).toContain(
      en["sync.control.status.paused"],
    );
  });

  it("a typed 403 renders verbatim in the admin-refusal box, never retried", async () => {
    const route = baseRoute({
      "/api/v1/sync/jobs/sj-mirror/run": () =>
        jsonResponse(403, {
          error: {
            code: "PERMISSION_DENIED",
            message: "sync: sync task management requires the admin role",
          },
        }),
    });
    const root = await open(route);
    const mirror = [...root.querySelectorAll('[data-testid="sync-job-row"]')].find(
      (r) => r.getAttribute("data-uid") === "sj-mirror",
    )!;
    (mirror.querySelector('[data-testid="sync-job-run"]') as HTMLButtonElement).click();
    await until(
      () => root.querySelector('[data-testid="sync-admin-refusal"]') !== null,
      "admin refusal box",
    );
    expect(root.querySelector('[data-testid="sync-admin-refusal"]')?.textContent).toContain(
      "sync: sync task management requires the admin role",
    );
  });
});
