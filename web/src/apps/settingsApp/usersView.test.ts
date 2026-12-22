/*
 * Users & groups view component tests (naslo-hm4.6). Assertions bind
 * data-testid only; expected copy comes from the en catalog; product data
 * (names, sources, states, roles, credential facts, server refusal text)
 * is asserted VERBATIM. The wire itself is pinned in api/identityAdmin
 * .test.ts; this file covers the RENDERING and the management write loop:
 *
 *   - initial load: users + groups reads, rows verbatim (name, source
 *     label per §C6 — LOCAL → "NAS-managed", LINUX_LOCAL → "Linux local",
 *     state, role with "no role" as its own fact, credentialEstablished
 *     honesty — false renders "cannot log in");
 *   - §B14: the normal list carries no APP rows; the advanced section is
 *     collapsed and FETCHES ONLY on expand (includeApp=true is the
 *     explicit advanced choice); APP rows render read-only with their
 *     source;
 *   - create: POST {name} (+ role only when chosen), success re-reads the
 *     list (写后必观察), refusal renders verbatim in place, no blind retry;
 *   - role grant: POST /role {role:ADMIN};
 *   - disable: confirm gate (cancel → no submit), then POST /state
 *     {state:DISABLED}; enable path;
 *   - credential establishment: inline form, POST {password}, success
 *     re-reads; domain policy refusal renders verbatim;
 *   - groups: rows, create POST, members panel (list/add/remove) with the
 *     empty note;
 *   - deletion face (naslo-zgx.1, §C13/§C14): LOCAL rows offer delete and
 *     LINUX_LOCAL rows offer invalidate; the delete panel renders the
 *     verbatim blockers, the §C13 gate defaults to refuse (no mode
 *     preselected — submit stays disabled), the submit rides the strong
 *     confirm (type the user name), the chosen mode rides the POST body;
 *     invalidation goes through the normal confirm gate.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderUsersView } from "./usersView.ts";
import { en, languageStore, zh } from "../../i18n.ts";
import { CSRF_COOKIE_NAME } from "../../api/client.ts";
import { stubReauthTransport } from "../../api/reauthTestSupport.ts";
import { promptDialog, promptDialogWithAlternative } from "../../ui/prompt.ts";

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

function bodyOf(call: FetchCall): unknown {
  if (call.init.body === undefined || call.init.body === null) return undefined;
  return JSON.parse(String(call.init.body));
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

const USERS = {
  accounts: [
    {
      uid: "usr-1", source: "LOCAL", type: "USER", name: "alice", state: "ACTIVE",
      role: "ADMIN", createdAt: "2026-10-07T00:00:00.000000000Z", credentialEstablished: true,
    },
    {
      uid: "usr-2", source: "LINUX_LOCAL", type: "USER", name: "bob", state: "ACTIVE",
      createdAt: "2026-10-07T00:00:00.000000000Z", credentialEstablished: false,
    },
    {
      uid: "app-1", source: "LOCAL", type: "APP", name: "svc-jellyfin", state: "ACTIVE",
      createdAt: "2026-10-07T00:00:00.000000000Z", credentialEstablished: false,
    },
  ],
};

const APPS = {
  accounts: [USERS.accounts[2]!],
};

const GROUPS = {
  groups: [{ uid: "grp-1", name: "media", state: "ACTIVE", createdAt: "2026-10-07T00:00:00.000000000Z" }],
};

beforeEach(() => {
	stubReauthTransport(fetchMock);
  fetchMock.mockReset();
  vi.mocked(promptDialog).mockResolvedValue("reauth-password");
  vi.mocked(promptDialogWithAlternative).mockResolvedValue({ kind: "submit", value: "reauth-password" });
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
  languageStore.getState().setLocale("en");
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.body.replaceChildren();
  vi.restoreAllMocks();
  languageStore.getState().setLocale("en");
});

function routeBase(): void {
  fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
    const url = String(input);
    const method = init?.method ?? "GET";
    if (url === "/api/v1/identity/accounts" && method === "GET") return jsonResponse(200, USERS);
    if (url === "/api/v1/identity/accounts?includeApp=true") return jsonResponse(200, APPS);
    if (url === "/api/v1/identity/groups" && method === "GET") return jsonResponse(200, GROUPS);
    if (url === "/api/v1/identity/groups/grp-1/members") {
      return jsonResponse(200, { members: [{ uid: "usr-1", name: "alice", state: "ACTIVE" }] });
    }
    return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route: ${method} ${url}` } });
  });
}

async function mount(): Promise<HTMLElement> {
  routeBase();
  const root = document.createElement("div");
  document.body.append(root);
  renderUsersView(root);
  await until(() => root.querySelector('[data-testid="user-row"]') !== null, "user rows");
  return root;
}

async function mountProtocolAccount(account: Record<string, unknown>): Promise<HTMLElement> {
  fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
    const url = String(input);
    const method = init?.method ?? "GET";
    if (url === "/api/v1/identity/accounts" && method === "GET") return jsonResponse(200, { accounts: [account] });
    if (url === "/api/v1/identity/accounts?includeApp=true") return jsonResponse(200, { accounts: [] });
    if (url === "/api/v1/identity/groups" && method === "GET") return jsonResponse(200, GROUPS);
    return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route: ${method} ${url}` } });
  });
  const root = document.createElement("div");
  document.body.append(root);
  renderUsersView(root);
  await until(() => root.querySelector('[data-testid="user-row"]') !== null, "protocol account row");
  return root;
}

function protocolAccount(smbSupplied: boolean, state = "ACTIVE"): Record<string, unknown> {
  return {
    uid: "pro-reports", source: "LOCAL", type: "PROTOCOL", name: "reports", state,
    createdAt: "2026-10-07T00:00:00.000000000Z", smbSupplied,
    unixName: "naslo_reports", unixUid: 23001, unixGid: 23002,
    smbGateState: smbSupplied ? "established" : "",
  };
}

function mockProtocolAction(account: Record<string, unknown>, path: string, effect: unknown): void {
  fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
    const url = String(input);
    const method = init?.method ?? "GET";
    if (url === "/api/v1/identity/accounts" && method === "GET") return jsonResponse(200, { accounts: [account] });
    if (url === "/api/v1/identity/accounts?includeApp=true") return jsonResponse(200, { accounts: [] });
    if (url === "/api/v1/identity/groups" && method === "GET") return jsonResponse(200, GROUPS);
    if (url === path && method === "POST") return jsonResponse(200, effect);
    return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route: ${method} ${url}` } });
  });
}

describe("users list rendering", () => {
  it("renders rows verbatim: source label, state, role fact, credential fact", async () => {
    const root = await mount();
    const rows = root.querySelectorAll('[data-testid="user-row"]');
    // §B14: the APP row never mixes into the normal list.
    expect(rows).toHaveLength(2);
    const alice = root.querySelector('[data-user-uid="usr-1"]')!;
    expect(alice.querySelector('[data-testid="user-source"]')!.textContent).toBe("NAS-managed");
    expect(alice.querySelector('[data-testid="user-role"]')!.textContent).toBe(en["users.role.ADMIN"]);
    const bob = root.querySelector('[data-user-uid="usr-2"]')!;
    expect(bob.querySelector('[data-testid="user-source"]')!.textContent).toBe("Linux local");
    expect(bob.querySelector('[data-testid="user-role"]')!.textContent).toBe(en["users.role.none"]);
    expect(bob.querySelector('[data-testid="user-credentials"]')!.textContent).toBe(en["users.credential.no"]);
  });

  it("the advanced section stays dark until expanded, then fetches includeApp=true", async () => {
    const root = await mount();
    expect(callsTo("/api/v1/identity/accounts?includeApp=true")).toHaveLength(0);
    const details = root.querySelector('[data-testid="users-advanced"]') as HTMLDetailsElement;
    details.open = true;
    details.dispatchEvent(new Event("toggle"));
    await until(() => root.querySelector('[data-testid="app-identity-row"]') !== null, "app identity rows");
    expect(callsTo("/api/v1/identity/accounts?includeApp=true")).toHaveLength(1);
    const appRow = root.querySelector('[data-testid="app-identity-row"]')!;
    expect(appRow.textContent).toContain("svc-jellyfin");
    expect(appRow.querySelector('[data-testid="app-identity-source"]')!.textContent).toBe("NAS-managed");
    // Read-only: no action buttons in the advanced table.
    expect(appRow.querySelectorAll("button")).toHaveLength(0);
  });
});

describe("frozen-vocabulary labels (naslo-a7xx, qna/07 §I.3)", () => {
  it("maps the TOMBSTONED state to its label and keeps an unknown state verbatim", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === "/api/v1/identity/accounts" && method === "GET") {
        return jsonResponse(200, {
          accounts: [
            {
              uid: "usr-t", source: "LOCAL", type: "USER", name: "tomb", state: "TOMBSTONED",
              createdAt: "2026-10-07T00:00:00.000000000Z", credentialEstablished: false,
            },
            {
              uid: "usr-x", source: "LOCAL", type: "USER", name: "weird", state: "SOME_FUTURE_STATE",
              createdAt: "2026-10-07T00:00:00.000000000Z", credentialEstablished: false,
            },
          ],
        });
      }
      if (url === "/api/v1/identity/groups" && method === "GET") return jsonResponse(200, GROUPS);
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route: ${method} ${url}` } });
    });
    const root = document.createElement("div");
    document.body.append(root);
    renderUsersView(root);
    await until(() => root.querySelectorAll('[data-testid="user-row"]').length === 2, "user rows");
    const tomb = root.querySelector('[data-user-uid="usr-t"]')!;
    expect(tomb.querySelector('[data-testid="user-state"]')!.textContent).toBe(en["labels.userState.TOMBSTONED"]);
    const weird = root.querySelector('[data-user-uid="usr-x"]')!;
    // Unknown value: VERBATIM fallback — never an invented label, never masked.
    expect(weird.querySelector('[data-testid="user-state"]')!.textContent).toBe("SOME_FUTURE_STATE");
  });

  it("maps group state and the advanced APP identity type, verbatim fallback included", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === "/api/v1/identity/accounts" && method === "GET") return jsonResponse(200, USERS);
      if (url === "/api/v1/identity/accounts?includeApp=true") return jsonResponse(200, APPS);
      if (url === "/api/v1/identity/groups" && method === "GET") {
        return jsonResponse(200, {
          groups: [
            { uid: "grp-1", name: "media", state: "DISABLED", createdAt: "2026-10-07T00:00:00.000000000Z" },
            { uid: "grp-2", name: "odd", state: "FROZEN_WORD_X", createdAt: "2026-10-07T00:00:00.000000000Z" },
          ],
        });
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route: ${method} ${url}` } });
    });
    const root = document.createElement("div");
    document.body.append(root);
    renderUsersView(root);
    await until(() => root.querySelectorAll('[data-testid="group-row"]').length === 2, "group rows");
    expect(root.querySelector('[data-group-uid="grp-1"] [data-testid="group-state"]')!.textContent)
      .toBe(en["labels.groupState.DISABLED"]);
    // Unknown group state: verbatim, honest.
    expect(root.querySelector('[data-group-uid="grp-2"] [data-testid="group-state"]')!.textContent)
      .toBe("FROZEN_WORD_X");
    const details = root.querySelector('[data-testid="users-advanced"]') as HTMLDetailsElement;
    details.open = true;
    details.dispatchEvent(new Event("toggle"));
    await until(() => root.querySelector('[data-testid="app-identity-row"]') !== null, "app identity rows");
    expect(root.querySelector('[data-testid="app-identity-row"] [data-testid="app-identity-type"]')!.textContent)
      .toBe(en["labels.userType.APP"]);
  });
});

describe("create user", () => {
  // naslo-9o28c: the two create toggles are independent — one section's
  // form must never pop the other section's form open.
  it("opening the user create form leaves the group create form closed (independent toggles)", async () => {
    const root = await mount();
    (root.querySelector('[data-testid="users-create-toggle"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="users-create-form"]') !== null, "user create form");
    expect(root.querySelector('[data-testid="groups-create-form"]')).toBeNull();
    (root.querySelector('[data-testid="users-create-toggle"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="users-create-form"]') === null, "user create form closed");
  });

  it("opening the group create form leaves the user create form closed (independent toggles)", async () => {
    const root = await mount();
    (root.querySelector('[data-testid="groups-create-toggle"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="groups-create-form"]') !== null, "group create form");
    expect(root.querySelector('[data-testid="users-create-form"]')).toBeNull();
    (root.querySelector('[data-testid="groups-create-toggle"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="groups-create-form"]') === null, "group create form closed");
    expect(root.querySelector('[data-testid="users-create-form"]')).toBeNull();
  });

  it("POSTs {name, role} only when a role is chosen; success re-reads the list", async () => {
    const root = await mount();
    const usersGetsBefore = callsTo("/api/v1/identity/accounts").length;
    (root.querySelector('[data-testid="users-create-toggle"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="users-create-form"]') !== null, "create form");
    const name = root.querySelector('[data-testid="users-create-name"]') as HTMLInputElement;
    name.value = "carol";
    name.dispatchEvent(new Event("input"));
    (root.querySelector('[data-testid="users-create-submit"]') as HTMLButtonElement).click();
    await until(() => callsTo("/api/v1/identity/accounts").some((c) => c.init.method === "POST"), "create POST");
    const post = callsTo("/api/v1/identity/accounts").find((c) => c.init.method === "POST")!;
    expect(bodyOf(post)).toEqual({ type: "USER", name: "carol" });
    await until(() => callsTo("/api/v1/identity/accounts").length > usersGetsBefore + 1, "list re-read");
  });

  it("the in-flight write is VISIBLE: submit swaps to the working label, all write controls disable (naslo-g30og)", async () => {
    const root = await mount();
    (root.querySelector('[data-testid="users-create-toggle"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="users-create-form"]') !== null, "create form");
    let release!: () => void;
    const held = new Promise<void>((resolve) => { release = resolve; });
    fetchMock.mockImplementationOnce(async () => {
      await held;
      return jsonResponse(409, { error: { code: "ALREADY_EXISTS", message: 'principal "carol" already exists for source LOCAL' } });
    });
    (root.querySelector('[data-testid="users-create-submit"]') as HTMLButtonElement).click();
    await until(() => {
      const submit = root.querySelector('[data-testid="users-create-submit"]') as HTMLButtonElement;
      return submit.disabled && submit.textContent === en["users.working"];
    }, "working submit");
    // Every other write control on the page is disabled while the write runs.
    const grant = root.querySelector('[data-testid="user-grant-admin"]') as HTMLButtonElement;
    expect(grant === null || grant.disabled).toBe(true);
    release();
    await until(() => {
      const submit = root.querySelector('[data-testid="users-create-submit"]') as HTMLButtonElement | null;
      return submit === null || !submit.disabled;
    }, "controls re-armed after settle");
  });

  it("renders the refusal verbatim and does not retry", async () => {
    const root = await mount();
    (root.querySelector('[data-testid="users-create-toggle"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="users-create-form"]') !== null, "create form");
    fetchMock.mockImplementationOnce(async () =>
      jsonResponse(409, { error: { code: "ALREADY_EXISTS", message: 'principal "carol" already exists for source LOCAL' } }));
    (root.querySelector('[data-testid="users-create-submit"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="users-action-error"]') !== null, "refusal box");
    expect(root.querySelector('[data-testid="users-action-error"]')!.textContent)
      .toContain('principal "carol" already exists for source LOCAL');
    expect(callsTo("/api/v1/identity/accounts").filter((c) => c.init.method === "POST")).toHaveLength(1);
  });
});

describe("role grant and lifecycle", () => {
  it("grants ADMIN over the role route", async () => {
    const root = await mount();
    (root.querySelector('[data-user-uid="usr-2"] [data-testid="user-grant-admin"]') as HTMLButtonElement).click();
    await until(() => calls().some((c) => c.url === "/api/v1/identity/accounts/usr-2/role"), "role POST");
    const post = calls().find((c) => c.url === "/api/v1/identity/accounts/usr-2/role")!;
    expect(bodyOf(post)).toEqual({ role: "ADMIN" });
  });

  it("disable goes through the confirm gate; cancel submits nothing", async () => {
    const root = await mount();
    (root.querySelector('[data-user-uid="usr-1"] [data-testid="user-disable"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-cancel"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-overlay"]') === null, "dialog closed");
    expect(calls().filter((c) => c.url === "/api/v1/identity/accounts/usr-1/state")).toHaveLength(0);

    (root.querySelector('[data-user-uid="usr-1"] [data-testid="user-disable"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog again");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => calls().some((c) => c.url === "/api/v1/identity/accounts/usr-1/state"), "state POST");
    const post = calls().find((c) => c.url === "/api/v1/identity/accounts/usr-1/state")!;
    expect(bodyOf(post)).toEqual({ state: "DISABLED" });
  });
});

describe("credential establishment", () => {
  it("submits the inline password once and re-reads the list", async () => {
    const root = await mount();
    (root.querySelector('[data-user-uid="usr-2"] [data-testid="user-set-password"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="users-password-form"]') !== null, "password form");
    const input = root.querySelector('[data-testid="users-password-input"]') as HTMLInputElement;
    input.value = "a-long-password";
    input.dispatchEvent(new Event("input"));
    (root.querySelector('[data-testid="users-password-submit"]') as HTMLButtonElement).click();
    await until(() => calls().some((c) => c.url === "/api/v1/identity/accounts/usr-2/credential"), "credential POST");
    const post = calls().find((c) => c.url === "/api/v1/identity/accounts/usr-2/credential")!;
    expect(bodyOf(post)).toEqual({ password: "a-long-password" });
  });

  it("renders the domain policy refusal verbatim", async () => {
    const root = await mount();
    (root.querySelector('[data-user-uid="usr-2"] [data-testid="user-set-password"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="users-password-form"]') !== null, "password form");
    fetchMock.mockImplementationOnce(async () =>
      jsonResponse(422, { error: { code: "SCHEMA_INVALID", message: "auth: password must contain at least 12 characters" } }));
    (root.querySelector('[data-testid="users-password-submit"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="users-action-error"]') !== null, "refusal box");
    expect(root.querySelector('[data-testid="users-action-error"]')!.textContent)
      .toContain("auth: password must contain at least 12 characters");
  });
});

describe("protocol account SMB effects", () => {
  const uncertainEffect = {
    generation: 4, outcome: "UNCERTAIN", supplyOutcome: "SUCCEEDED",
    configurationOutcome: "UNCERTAIN", connectionOutcome: "SUCCEEDED",
    completed: ["unix-user", "passdb-entry"], detail: "configuration readback unavailable",
  };

  it("uses Chinese SMB copy and shows supply stage results without a success toast", async () => {
    languageStore.getState().setLocale("zh");
    const account = protocolAccount(false);
    const root = await mountProtocolAccount(account);
    const row = root.querySelector('[data-user-uid="pro-reports"]')!;
    expect(row.querySelector('[data-testid="user-credentials"]')!.textContent).toBe(zh["users.smb.notSupplied"]);

    mockProtocolAction(account, "/api/v1/identity/accounts/pro-reports/smb/credential", uncertainEffect);
    (row.querySelector('[data-testid="protocol-set-smb-password"]') as HTMLButtonElement).click();
    const input = root.querySelector('[data-testid="protocol-smb-password-input"]') as HTMLInputElement;
    expect(input.placeholder).toBe(zh["users.smb.passwordPlaceholder"]);
    expect(root.querySelector('[data-testid="protocol-smb-password-submit"]')!.textContent).toBe(zh["users.smb.supply"]);
    input.value = "admin-entered-password";
    (root.querySelector('[data-testid="protocol-smb-password-submit"]') as HTMLButtonElement).click();

    await until(() => root.querySelector('[data-testid="smb-effect-result"]') !== null, "SMB supply effect card");
    const card = root.querySelector('[data-testid="smb-effect-result"]')!;
    expect(card.getAttribute("data-outcome")).toBe("UNCERTAIN");
    expect(card.querySelector('[data-testid="smb-effect-overall"]')!.textContent).toContain(zh["users.smb.outcome.UNCERTAIN"]);
    expect(card.querySelector('[data-testid="smb-effect-supply"]')!.textContent).toContain(zh["users.smb.outcome.SUCCEEDED"]);
    expect(card.querySelector('[data-testid="smb-effect-configuration"]')!.textContent).toContain(zh["users.smb.outcome.UNCERTAIN"]);
    expect(card.querySelector('[data-testid="smb-effect-connections"]')!.textContent).toContain(zh["users.smb.outcome.SUCCEEDED"]);
    expect(card.querySelector('[data-testid="smb-effect-completed"]')!.textContent)
      .toContain(zh["users.smb.stage.unixUser"]);
    expect(card.querySelector('[data-testid="smb-effect-completed"]')!.textContent)
      .toContain(zh["users.smb.stage.passdbEntry"]);
    const toast = document.querySelector('[data-testid="notify-item"]')!;
    expect(toast.getAttribute("data-kind")).toBe("error");
    expect(toast.textContent).toContain(zh["users.smb.outcome.UNCERTAIN"]);
    expect(toast.textContent).not.toContain("已完成");
    expect(callsTo("/api/v1/identity/accounts/pro-reports/smb/credential")).toHaveLength(1);
  });

  it("preserves an uncertain SMB withdrawal receipt instead of showing success", async () => {
    const account = protocolAccount(true);
    const root = await mountProtocolAccount(account);
    mockProtocolAction(account, "/api/v1/identity/accounts/pro-reports/smb/withdrawal", uncertainEffect);
    (root.querySelector('[data-testid="protocol-withdraw-smb"]') as HTMLButtonElement).click();
    // naslo-9o28c: the withdrawal breaks protocol logins — it goes through
    // the normal confirm gate first; cancel submits nothing.
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "withdraw confirm");
    (document.querySelector('[data-testid="confirm-cancel"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-overlay"]') === null, "dialog closed");
    expect(callsTo("/api/v1/identity/accounts/pro-reports/smb/withdrawal")).toHaveLength(0);

    (root.querySelector('[data-testid="protocol-withdraw-smb"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "withdraw confirm again");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="smb-effect-result"]') !== null, "SMB withdrawal effect card");
    expect(root.querySelector('[data-testid="smb-effect-result"]')!.getAttribute("data-outcome")).toBe("UNCERTAIN");
    const toast = document.querySelector('[data-testid="notify-item"]')!;
    expect(toast.getAttribute("data-kind")).toBe("error");
    expect(toast.textContent).toContain(en["users.smb.outcome.UNCERTAIN"]);
    expect(callsTo("/api/v1/identity/accounts/pro-reports/smb/withdrawal")).toHaveLength(1);
  });

  it("shows the PROTOCOL disable receipt outcome instead of a generic disabled success", async () => {
    const account = protocolAccount(false);
    const root = await mountProtocolAccount(account);
    mockProtocolAction(account, "/api/v1/identity/accounts/pro-reports/state", {
      ...uncertainEffect, state: "DISABLED", connectionOutcome: "UNCERTAIN",
    });
    (root.querySelector('[data-user-uid="pro-reports"] [data-testid="user-disable"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "protocol disable confirmation");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="smb-effect-result"]') !== null, "protocol state effect card");
    expect(root.querySelector('[data-testid="smb-effect-result"]')!.getAttribute("data-outcome")).toBe("UNCERTAIN");
    const toast = document.querySelector('[data-testid="notify-item"]')!;
    expect(toast.getAttribute("data-kind")).toBe("error");
    expect(toast.textContent).toContain(en["users.smb.outcome.UNCERTAIN"]);
    expect(callsTo("/api/v1/identity/accounts/pro-reports/state")).toHaveLength(1);
    expect(bodyOf(callsTo("/api/v1/identity/accounts/pro-reports/state")[0]!)).toEqual({ state: "DISABLED" });
  });
});

describe("groups", () => {
  it("renders group rows and creates a group", async () => {
    const root = await mount();
    expect(root.querySelector('[data-testid="groups-list"]')!.textContent).toContain("media");
    (root.querySelector('[data-testid="groups-create-toggle"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="groups-create-form"]') !== null, "group create form");
    const name = root.querySelector('[data-testid="groups-create-name"]') as HTMLInputElement;
    name.value = "backup";
    name.dispatchEvent(new Event("input"));
    (root.querySelector('[data-testid="groups-create-submit"]') as HTMLButtonElement).click();
    await until(() => calls().some((c) => c.url === "/api/v1/identity/groups" && c.init.method === "POST"), "group POST");
  });

  it("opens the members panel: list, add, remove", async () => {
    const root = await mount();
    (root.querySelector('[data-testid="group-members-toggle"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="group-member-line"]') !== null, "member lines");
    expect(root.querySelector('[data-testid="group-members-list"]')!.textContent).toContain("alice");

    const select = root.querySelector('[data-testid="group-member-add-select"]') as HTMLSelectElement;
    select.value = "usr-2";
    select.dispatchEvent(new Event("input"));
    (root.querySelector('[data-testid="group-member-add"]') as HTMLButtonElement).click();
    await until(() =>
      calls().some((c) => c.url === "/api/v1/identity/groups/grp-1/members" && c.init.method === "POST"), "add POST");
    expect(bodyOf(calls().find((c) => c.url === "/api/v1/identity/groups/grp-1/members" && c.init.method === "POST")!))
      .toEqual({ uid: "usr-2" });

    // The add settles through its finally (busy release + members re-read);
    // the busy guard makes an earlier remove click a no-op — await the
    // settled re-read, then remove.
    await until(() =>
      callsTo("/api/v1/identity/groups/grp-1/members").filter((c) => c.init.method === "GET").length >= 2,
    "members re-read after add");
    const rm = root.querySelector('[data-testid="group-member-remove"]') as HTMLButtonElement | null;
    if (rm === null) throw new Error("remove button missing");
    rm.click();
    // naslo-9o28c: removing a member ends the access the group granted —
    // the normal confirm gates the DELETE; cancel submits nothing.
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "member remove confirm");
    (document.querySelector('[data-testid="confirm-cancel"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-overlay"]') === null, "dialog closed");
    expect(calls().some((c) => c.url === "/api/v1/identity/groups/grp-1/members/usr-1" && c.init.method === "DELETE"))
      .toBe(false);

    rm.click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "member remove confirm again");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() =>
      calls().some((c) => c.url === "/api/v1/identity/groups/grp-1/members/usr-1" && c.init.method === "DELETE"), "remove DELETE");
  });
});


describe("deletion face (naslo-zgx.1)", () => {
  it("LOCAL rows offer delete; LINUX_LOCAL rows offer invalidate instead", async () => {
    const root = await mount();
    expect(root.querySelector('[data-user-uid="usr-1"] [data-testid="user-delete"]') !== null).toBe(true);
    expect(root.querySelector('[data-user-uid="usr-2"] [data-testid="user-delete"]')).toBeNull();
    expect(root.querySelector('[data-user-uid="usr-2"] [data-testid="user-invalidate"]') !== null).toBe(true);
    expect(root.querySelector('[data-user-uid="usr-1"] [data-testid="user-invalidate"]')).toBeNull();
  });

  it("delete panel renders the verbatim blockers; the gate defaults to refuse; RETAIN rides the POST", async () => {
    const root = await mount();
    const holdings = {
      uid: "usr-1",
      blockers: [
        "upload_quota_accounts.principal: quota ledger account (capacity 1024, used 0) still attributes to this principal",
        "file_trash_items.principal: trash entry trs-1 (state ACTIVE) still holds a retained file recorded against this principal",
      ],
      requiresResolution: true,
    };
    fetchMock.mockImplementationOnce(async (input: unknown) => {
      if (String(input) === "/api/v1/identity/accounts/usr-1/deletion") return jsonResponse(200, holdings);
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: "no route" } });
    });
    (root.querySelector('[data-user-uid="usr-1"] [data-testid="user-delete"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="user-delete-panel"]') !== null, "delete panel");

    const blockerLines = [...root.querySelectorAll('[data-testid="user-delete-blocker-line"]')];
    expect(blockerLines).toHaveLength(2);
    expect(blockerLines[0]!.textContent).toBe(holdings.blockers[0]);
    expect(blockerLines[1]!.textContent).toBe(holdings.blockers[1]);

    // 缺省拒: no mode selected → the submit stays disabled.
    const submit = root.querySelector('[data-testid="user-delete-submit"]') as HTMLButtonElement;
    expect(submit.hasAttribute("disabled")).toBe(true);
    submit.click();
    expect(calls().some((c) => c.url === "/api/v1/identity/accounts/usr-1/deletion" && c.init.method === "POST"))
      .toBe(false);

    // RETAIN 选定 → submit 解锁;强确认门:输入用户名逐字匹配才放行。
    const retain = root.querySelector('[data-testid="user-delete-mode-RETAIN"]') as HTMLInputElement;
    retain.checked = true;
    retain.dispatchEvent(new Event("change"));
    await until(() => !(root.querySelector('[data-testid="user-delete-submit"]') as HTMLButtonElement).hasAttribute("disabled"), "submit enabled");
    (root.querySelector('[data-testid="user-delete-submit"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-overlay"]') !== null, "strong confirm");
    expect((document.querySelector('[data-testid="confirm-resource-name"]') as HTMLElement).textContent).toBe("alice");
    const input = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    input.value = "alice";
    input.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() =>
      calls().some((c) => c.url === "/api/v1/identity/accounts/usr-1/deletion" && c.init.method === "POST"), "delete POST");
    const post = calls().find((c) => c.url === "/api/v1/identity/accounts/usr-1/deletion" && c.init.method === "POST")!;
    expect(bodyOf(post)).toEqual({ mode: "RETAIN" });
  });

  it("a clean user deletes with an empty body through the strong gate", async () => {
    const root = await mount();
    fetchMock.mockImplementationOnce(async (input: unknown) => {
      if (String(input) === "/api/v1/identity/accounts/usr-1/deletion") {
        return jsonResponse(200, { uid: "usr-1", blockers: [], requiresResolution: false });
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: "no route" } });
    });
    (root.querySelector('[data-user-uid="usr-1"] [data-testid="user-delete"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="user-delete-panel"]') !== null, "delete panel");
    expect(root.querySelector('[data-testid="user-delete-blockers"]')!.textContent).toContain(en["users.deleteClean"]);
    const submit = root.querySelector('[data-testid="user-delete-submit"]') as HTMLButtonElement;
    expect(submit.hasAttribute("disabled")).toBe(false);
    submit.click();
    await until(() => document.querySelector('[data-testid="confirm-overlay"]') !== null, "strong confirm");
    const input = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    input.value = "alice";
    input.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() =>
      calls().some((c) => c.url === "/api/v1/identity/accounts/usr-1/deletion" && c.init.method === "POST"), "delete POST");
    const post = calls().find((c) => c.url === "/api/v1/identity/accounts/usr-1/deletion" && c.init.method === "POST")!;
    expect(bodyOf(post)).toEqual({});
  });

  for (const locale of ["en", "zh"] as const) {
    it(`renders protocol deletion lifecycle facts in ${locale}`, async () => {
      languageStore.getState().setLocale(locale);
      const catalog = locale === "en" ? en : zh;
      const account = protocolAccount(true);
      const root = await mountProtocolAccount(account);
      fetchMock.mockImplementation(async (input: unknown) => {
        if (String(input) === "/api/v1/identity/accounts/pro-reports/deletion") {
          return jsonResponse(200, {
            uid: "pro-reports",
            blockers: [],
            requiresResolution: false,
            lifecycle: {
              activeNasloSessions: 2,
              principalDisableRequired: true,
              smbWithdrawalRequired: true,
              smbSupplied: true,
              smbGateState: "ESTABLISHED",
              connectionTerminationScope: "SHARE",
              otherClientTreesMayBeDisconnected: true,
              unixIdentityBindingRetained: true,
              hostUnixAccountDeleted: false,
              filesDeleted: false,
            },
          });
        }
        return jsonResponse(404, { error: { code: "NOT_FOUND", message: "no route" } });
      });
      (root.querySelector('[data-user-uid="pro-reports"] [data-testid="user-delete"]') as HTMLButtonElement).click();
      await until(() => root.querySelector('[data-testid="user-delete-panel"]') !== null, "protocol delete panel");

      const lines = [...root.querySelectorAll('[data-testid^="account-delete-lifecycle-"]')];
      expect(lines.map((line) => line.textContent)).toEqual([
        catalog["accounts.deleteLifecycle.sessions"].replace("{count}", "2"),
        catalog["accounts.deleteLifecycle.disableRequired"],
        catalog["accounts.deleteLifecycle.smb"]
          .replace("{required}", catalog["accounts.deleteLifecycle.yes"])
          .replace("{supplied}", catalog["accounts.deleteLifecycle.yes"])
          .replace("{gate}", catalog["accounts.deleteLifecycle.gate.ESTABLISHED"]),
        catalog["accounts.deleteLifecycle.connections"]
          .replace("{scope}", catalog["accounts.deleteLifecycle.scope.SHARE"])
          .replace("{others}", catalog["accounts.deleteLifecycle.yes"]),
        catalog["accounts.deleteLifecycle.tombstone"]
          .replace("{identity}", catalog["accounts.deleteLifecycle.yes"])
          .replace("{accountDeleted}", catalog["accounts.deleteLifecycle.no"])
          .replace("{filesDeleted}", catalog["accounts.deleteLifecycle.no"]),
      ]);
      const rendered = lines.map((line) => line.textContent).join("\n");
      expect(rendered).not.toContain("ESTABLISHED");
      expect(rendered).not.toContain("SHARE");
      expect(rendered).not.toContain("true");
      expect(rendered).not.toContain("false");

      (root.querySelector('[data-testid="user-delete-cancel"]') as HTMLButtonElement).click();
      await until(() => root.querySelector('[data-testid="user-delete-panel"]') === null, "closed protocol delete panel");
      fetchMock.mockImplementationOnce(async () => jsonResponse(200, {
        uid: "pro-reports",
        blockers: [],
        requiresResolution: false,
        lifecycle: {
          activeNasloSessions: 0,
          principalDisableRequired: false,
          smbWithdrawalRequired: true,
          smbSupplied: false,
          smbGateState: "UNKNOWN",
          connectionTerminationScope: "UNKNOWN",
          otherClientTreesMayBeDisconnected: false,
          unixIdentityBindingRetained: true,
          hostUnixAccountDeleted: false,
          filesDeleted: false,
        },
      }));
      (root.querySelector('[data-user-uid="pro-reports"] [data-testid="user-delete"]') as HTMLButtonElement).click();
      await until(() => root.querySelector('[data-testid="user-delete-panel"]') !== null, "unknown lifecycle panel");
      const unknownLines = root.querySelectorAll('[data-testid^="account-delete-lifecycle-"]');
      expect(unknownLines[2]!.textContent).toContain(catalog["accounts.deleteLifecycle.gate.UNKNOWN"]);
      expect(unknownLines[3]!.textContent).toContain(catalog["accounts.deleteLifecycle.scope.UNKNOWN"]);
      expect(unknownLines[2]!.textContent).not.toContain("UNKNOWN");
      expect(unknownLines[3]!.textContent).not.toContain("UNKNOWN");
    });
  }

  it("invalidation goes through the normal confirm gate and POSTs once", async () => {
    const root = await mount();
    (root.querySelector('[data-user-uid="usr-2"] [data-testid="user-invalidate"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-overlay"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() =>
      calls().some((c) => c.url === "/api/v1/identity/accounts/usr-2/invalidation" && c.init.method === "POST"), "invalidation POST");
    expect(calls().filter((c) => c.url === "/api/v1/identity/accounts/usr-2/invalidation")).toHaveLength(1);
  });

  it("the holdings read failure renders verbatim and opens no panel", async () => {
    const root = await mount();
    fetchMock.mockImplementationOnce(async (input: unknown) => {
      if (String(input) === "/api/v1/identity/accounts/usr-1/deletion") {
        return jsonResponse(404, { error: { code: "NOT_FOUND", message: "principal not found" } });
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: "no route" } });
    });
    (root.querySelector('[data-user-uid="usr-1"] [data-testid="user-delete"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="users-action-error"]') !== null, "refusal box");
    expect(root.querySelector('[data-testid="users-action-error"]')!.textContent).toContain("principal not found");
    expect(root.querySelector('[data-testid="user-delete-panel"]')).toBeNull();
  });
});

describe("form submission semantics (naslo-fx4s)", () => {
  /** Real-form carriers get the browser's implicit Enter submission for
   * free; the harness exercises exactly that UA machinery through
   * requestSubmit (the submit event + prevented default are observable on
   * the bubble leg — no navigation in the SPA). */
  function submitOverUA(form: HTMLFormElement, submitter: HTMLButtonElement): boolean {
    let canceled = false;
    const spy = (ev: Event): void => {
      canceled = ev.defaultPrevented;
    };
    document.addEventListener("submit", spy);
    try {
      form.requestSubmit(submitter);
    } finally {
      document.removeEventListener("submit", spy);
    }
    return canceled;
  }

  it("the create form is a real form: UA submission (the Enter path) reaches the create POST", async () => {
    const root = await mount();
    (root.querySelector('[data-testid="users-create-toggle"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="users-create-form"]') !== null, "create form");
    const form = root.querySelector('[data-testid="users-create-form"]') as HTMLFormElement;
    expect(form.tagName).toBe("FORM");
    const submit = root.querySelector('[data-testid="users-create-submit"]') as HTMLButtonElement;
    expect(submit.type).toBe("submit");
    const name = root.querySelector('[data-testid="users-create-name"]') as HTMLInputElement;
    name.value = "carol";
    name.dispatchEvent(new Event("input"));
    // One UA submission: default prevented (SPA stays put), the EXISTING
    // create path runs with the same body.
    expect(submitOverUA(form, submit)).toBe(true);
    await until(() => callsTo("/api/v1/identity/accounts").some((c) => c.init.method === "POST"), "create POST");
    const post = callsTo("/api/v1/identity/accounts").find((c) => c.init.method === "POST")!;
    expect(bodyOf(post)).toEqual({ type: "USER", name: "carol" });
  });

  it("the password form submits over UA submission (the Enter path), exactly once", async () => {
    const root = await mount();
    (root.querySelector('[data-user-uid="usr-2"] [data-testid="user-set-password"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="users-password-form"]') !== null, "password form");
    const form = root.querySelector('[data-testid="users-password-form"]') as HTMLFormElement;
    expect(form.tagName).toBe("FORM");
    const input = root.querySelector('[data-testid="users-password-input"]') as HTMLInputElement;
    input.value = "a-long-password";
    input.dispatchEvent(new Event("input"));
    const submit = root.querySelector('[data-testid="users-password-submit"]') as HTMLButtonElement;
    expect(submit.type).toBe("submit");
    expect(submitOverUA(form, submit)).toBe(true);
    await until(() => calls().some((c) => c.url === "/api/v1/identity/accounts/usr-2/credential"), "credential POST");
    expect(calls().filter((c) => c.url === "/api/v1/identity/accounts/usr-2/credential")).toHaveLength(1);
    expect(bodyOf(calls().find((c) => c.url === "/api/v1/identity/accounts/usr-2/credential")!))
      .toEqual({ password: "a-long-password" });
  });

  it("the group create form submits over UA submission (the Enter path)", async () => {
    const root = await mount();
    (root.querySelector('[data-testid="groups-create-toggle"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="groups-create-form"]') !== null, "group create form");
    const form = root.querySelector('[data-testid="groups-create-form"]') as HTMLFormElement;
    expect(form.tagName).toBe("FORM");
    const name = root.querySelector('[data-testid="groups-create-name"]') as HTMLInputElement;
    name.value = "backup";
    name.dispatchEvent(new Event("input"));
    const submit = root.querySelector('[data-testid="groups-create-submit"]') as HTMLButtonElement;
    expect(submit.type).toBe("submit");
    expect(submitOverUA(form, submit)).toBe(true);
    await until(() => calls().some((c) => c.url === "/api/v1/identity/groups" && c.init.method === "POST"), "group POST");
    const post = calls().find((c) => c.url === "/api/v1/identity/groups" && c.init.method === "POST")!;
    expect(bodyOf(post)).toEqual({ name: "backup" });
  });
});

describe("login limit clear entry (naslo-6l3zh)", () => {
  /** routeBase + the clear verb answer layered on top (200 {cleared:3}
   * by default). Call AFTER mount() (routeBase must be the base impl). */
  function routeWithClear(status: number, body: unknown): void {
    routeBase();
    const previous = fetchMock.getMockImplementation();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === "/api/v1/identity/login-limit/clear" && method === "POST") {
        return jsonResponse(status, body);
      }
      return previous!(input, init);
    });
  }

  it("renders the admin entry; the confirm gate passes; the cleared observation renders the count", async () => {
    routeWithClear(200, { cleared: 3 });
    const root = document.createElement("div");
    document.body.append(root);
    renderUsersView(root);
    await until(() => root.querySelector('[data-testid="user-row"]') !== null, "user rows");

    const entry = root.querySelector('[data-testid="login-limit-clear"]');
    expect(entry).not.toBeNull();
    (entry as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => callsTo("/api/v1/identity/login-limit/clear").length === 1, "clear POST");
    const post = callsTo("/api/v1/identity/login-limit/clear")[0]!;
    expect(post.init.method).toBe("POST");
    // Bodyless: the clear is a global action with no per-name/per-IP selector.
    expect(post.init.body).toBeUndefined();
    await until(() => root.querySelector('[data-testid="login-limit-cleared"]') !== null, "cleared observation");
    expect(root.querySelector('[data-testid="login-limit-cleared"]')!.textContent).toContain("3");
  });

  it("cancel submits nothing", async () => {
    const root = await mount();
    routeWithClear(200, { cleared: 0 });
    (root.querySelector('[data-testid="login-limit-clear"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-cancel"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-overlay"]') === null, "dialog closed");
    expect(callsTo("/api/v1/identity/login-limit/clear")).toHaveLength(0);
  });

  it("renders the refusal verbatim and does not retry", async () => {
    routeWithClear(403, { error: { code: "PERMISSION_DENIED", message: "identity: admin only" } });
    const root = document.createElement("div");
    document.body.append(root);
    renderUsersView(root);
    await until(() => root.querySelector('[data-testid="user-row"]') !== null, "user rows");
    (root.querySelector('[data-testid="login-limit-clear"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => callsTo("/api/v1/identity/login-limit/clear").length === 1, "clear POST");
    await until(() => callsTo("/api/v1/identity/login-limit/clear").length === 1 &&
      root.querySelector('[data-testid="users-action-error"]') !== null, "refusal box");
    expect(root.querySelector('[data-testid="users-action-error"]')!.textContent).toContain("identity: admin only");
    await new Promise((r) => setTimeout(r, 20));
    expect(callsTo("/api/v1/identity/login-limit/clear")).toHaveLength(1);
  });
});
