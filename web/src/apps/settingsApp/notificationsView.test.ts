/*
 * Notification settings component tests (naslo-53j.6). Assertions bind
 * data-testid only; expected copy comes from the en catalog; product
 * data (rule names, recipients, channel refs, selector vocabulary,
 * server refusal text) is asserted VERBATIM. The api client has its own
 * wire-pin tests (api/notificationRules.test.ts); this file covers the
 * RENDERING and the write loops:
 *
 *   - rules list: rows verbatim (name/recipient/channel/selector/
 *     created) in the server's registration order;
 *   - channels block (naslo-jaq): the REGISTRY's registration names over
 *     GET /api/v1/notification-channels (api/notificationChannels.ts) —
 *     verbatim, credentials never cross that face; an empty registry is
 *     its own honest note;
 *   - add rule: POST body exact (comma inputs → arrays, empty axes
 *     absent), success reloads and shows the new row;
 *   - refused create: the typed SCHEMA_INVALID envelope renders verbatim
 *     in place, exactly one submit, form intact (no blind retry);
 *   - delete: normal-tier confirm → DELETE → row leaves on the reload;
 *     refused delete renders verbatim and never resubmits.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderNotificationsView, selectorText } from "./notificationsView.ts";
import { renderSettingsApp } from "./settingsApp.ts";
import { sessionStore } from "../../store/session.ts";
import { en } from "../../i18n.ts";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "../../api/client.ts";
import type { WindowRecord } from "../../wm/types.ts";
import { managerPath } from "../../api/managerPlane.ts";

const fetchMock = vi.fn<(input: unknown, init?: RequestInit) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

type FetchCall = { url: string; init: RequestInit };

function callsTo(path: string): FetchCall[] {
  return fetchMock.mock.calls
    .map((c) => ({ url: String(c[0]), init: (c[1] ?? {}) as RequestInit }))
    .filter((c) => c.url === path);
}

function bodyOf(call: FetchCall): unknown {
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

function setValue(testid: string, value: string): void {
  const input = document.querySelector<HTMLInputElement>(`[data-testid="${testid}"]`);
  if (input === null) throw new Error(`no input ${testid}`);
  input.value = value;
}

/** naslo-9o28c: the closed-vocabulary axes are checkbox groups — tick one
 * word's box (the testid is the group's + the wire word). */
function tickWord(testid: string, word: string): void {
  const box = document.querySelector<HTMLInputElement>(`[data-testid="${testid}-${word}"]`);
  if (box === null) throw new Error(`no checkbox ${testid}-${word}`);
  box.checked = true;
  box.dispatchEvent(new Event("change"));
}

/** The channel PICKER (registry dropdown) — set the selected option. */
function setSelect(testid: string, value: string): void {
  const select = document.querySelector<HTMLSelectElement>(`[data-testid="${testid}"]`);
  if (select === null) throw new Error(`no select ${testid}`);
  select.value = value;
  select.dispatchEvent(new Event("change"));
}

// naslo-0jxys: the identity directory behind the recipient picker (the
// picker lists ACTIVE users by name; the uid stays an internal value).
const IDENTITY_DIRECTORY = {
  accounts: [
    {
      uid: "usr-admin",
      source: "LOCAL",
      type: "USER",
      name: "admin",
      state: "ACTIVE",
      createdAt: "2026-10-06T08:00:00Z",
      credentialEstablished: true,
      smbSupplied: false,
    },
    {
      uid: "usr-disabled",
      source: "LOCAL",
      type: "USER",
      name: "_disabled",
      state: "DISABLED",
      createdAt: "2026-10-06T08:00:00Z",
      credentialEstablished: true,
      smbSupplied: false,
    },
  ],
  groups: [{ uid: "grp-1", name: "ops", state: "ACTIVE", createdAt: "2026-10-06T08:00:00Z" }],
};

/** Fresh-response factories (a Response body reads ONCE — the directory
 * and the picker both fetch these paths per mount). */
function identityRoute(url: string): Response | undefined {
  if (url === "/api/v1/identity/accounts") return jsonResponse(200, IDENTITY_DIRECTORY);
  if (url === "/api/v1/identity/groups") return jsonResponse(200, { groups: IDENTITY_DIRECTORY.groups });
  return undefined;
}

/** Ticks one recipient checkbox (naslo-0jxys: recipients are picked by
 * name; the row's data-subject carries the uid). The testid sanitizes the
 * subject the same way the picker does (colon → underscore). */
function tickRecipient(root: HTMLElement, uid: string): HTMLInputElement | null {
  const safe = uid.replace(/[^A-Za-z0-9_-]/g, "_");
  const box = root.querySelector<HTMLInputElement>(
    `[data-testid="notifications-recipient-principal-${safe}"]`,
  );
  if (box === null) return null;
  box.checked = true;
  box.dispatchEvent(new Event("change"));
  return box;
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  // naslo-8rqx: these legs exercise admin tabs through the mounted
  // shell; the session role fact is ADMIN (reset clears it between legs).
  sessionStore.getState().reset();
  sessionStore.getState().setRole("ADMIN");
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
});

afterEach(() => {
  vi.unstubAllGlobals();
  sessionStore.getState().reset();
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
  for (const node of [...document.body.children]) node.remove();
});

const RULE_CRITICAL = {
  uid: "nr-1",
  name: "critical to ops",
  recipient: "usr-admin",
  channel: "webhook:/notify/ops",
  selector: { severities: ["CRITICAL", "ERROR"] },
  createdAt: "2026-10-06T08:00:00Z",
  updatedAt: "2026-10-06T08:00:00Z",
};

const RULE_RECOVERY = {
  uid: "nr-2",
  name: "recoveries to log",
  recipient: "usr-admin",
  channel: "file:/var/log/naslo-notify",
  selector: { kinds: ["RECOVERY"], subjectPrefix: "spc-" },
  createdAt: "2026-10-06T08:05:00Z",
  updatedAt: "2026-10-06T08:05:00Z",
};

async function mounted(
  list: () => unknown[],
  registry: () => unknown = () => ({ channels: [] }),
): Promise<HTMLElement> {
  fetchMock.mockImplementation(async (input: unknown) => {
    const url = String(input);
    if (url === "/api/v1/notification-rules") return jsonResponse(200, { rules: list() });
    if (url === "/api/v1/notification-channels") return jsonResponse(200, registry());
    throw new Error(`unexpected fetch ${url}`);
  });
  const root = document.createElement("div");
  renderNotificationsView(root);
  document.body.append(root);
  await until(
    () => root.querySelector('[data-testid="notifications-rules-list"]') !== null,
    "rules list",
  );
  return root;
}

describe("notifications view (naslo-53j.6)", () => {
  it("lists rules verbatim in registration order and renders the registry's channel names verbatim", async () => {
    const root = await mounted(() => [RULE_CRITICAL, RULE_RECOVERY], () => ({ channels: ["smtp", "push"] }));
    await until(() => root.querySelectorAll('[data-testid="notifications-rule-row"]').length === 2, "rows");

    const rows = [...root.querySelectorAll('[data-testid="notifications-rule-row"]')];
    expect(rows).toHaveLength(2);
    expect(rows[0]?.getAttribute("data-rule-uid")).toBe("nr-1");
    expect(root.querySelector('[data-testid="notifications-rule-name"]')?.textContent).toBe("critical to ops");
    const rowCells = rows.map((r) => [...r.children].slice(0, 5).map((c) => c.textContent?.trim()));
    expect(rowCells[0]).toEqual(["critical to ops", "usr-admin", "webhook:/notify/ops", "CRITICAL, ERROR", "2026-10-06T08:00:00Z"]);
    expect(rowCells[1]).toEqual(["recoveries to log", "usr-admin", "file:/var/log/naslo-notify", "RECOVERY · spc-", "2026-10-06T08:05:00Z"]);

    // Channels (naslo-jaq): the REGISTRY's names verbatim — the rules'
    // channel refs stay per-rule facts, never the channels block's source.
    const channels = [...root.querySelectorAll('[data-testid="notifications-channel-row"]')];
    expect(channels.map((c) => c.textContent)).toEqual(["smtp", "push"]);
    expect(callsTo("/api/v1/notification-channels")).toHaveLength(1);
  });

  it("renders a refused registry read verbatim without taking the rules down", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/notification-rules") return jsonResponse(200, { rules: [RULE_CRITICAL] });
      if (url === "/api/v1/notification-channels") {
        return jsonResponse(500, { error: { code: "INTERNAL", message: "notification channels: internal error" } });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    const root = document.createElement("div");
    renderNotificationsView(root);
    document.body.append(root);
    await until(() => root.querySelector('[data-testid="notifications-channels-error"]') !== null, "channels refusal");
    expect(root.querySelector('[data-testid="notifications-channels-error"]')?.textContent).toBe(
      "Refused: INTERNAL — notification channels: internal error",
    );
    expect(root.querySelectorAll('[data-testid="notifications-rule-row"]').length).toBe(1);
  });

  it("renders the honest empty registry on both blocks", async () => {
    const root = await mounted(() => []);
    await until(() => root.querySelector('[data-testid="notifications-channels-empty"]') !== null, "channels read");
    expect(root.querySelector('[data-testid="notifications-rules-empty"]')?.textContent).toBe(
      en["notifications.rules.empty"],
    );
    expect(root.querySelector('[data-testid="notifications-channels-empty"]')?.textContent).toBe(
      en["notifications.channels.empty"],
    );
  });

  it("adds a rule: the recipient is PICKED by name, the POST body is exact, then reloads", async () => {
    let created = false;
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      const identity = identityRoute(url);
      if (url === "/api/v1/notification-rules" && method === "POST") {
        created = true;
        return jsonResponse(201, RULE_RECOVERY);
      }
      if (url === "/api/v1/notification-rules" && method === "GET") {
        return jsonResponse(200, { rules: created ? [RULE_CRITICAL, RULE_RECOVERY] : [RULE_CRITICAL] });
      }
      if (url === "/api/v1/notification-channels") return jsonResponse(200, { channels: ["smtp"] });
      if (identity !== undefined) return identity;
      throw new Error(`unexpected fetch ${url} ${method}`);
    });
    const root = document.createElement("div");
    renderNotificationsView(root);
    document.body.append(root);
    await until(() => root.querySelectorAll('[data-testid="notifications-rule-row"]').length === 1, "rows");

    setValue("notifications-create-name", "recoveries to log");
    // naslo-0jxys: the recipient is picked BY NAME (admin); the uid rides
    // the row's data-subject into the body, never typed.
    await until(() => tickRecipient(root, "usr-admin") !== null, "recipient rows");
    tickRecipient(root, "usr-admin");
    // naslo-9o28c: the channel is PICKED from the registry dropdown (the
    // read returned ["smtp"]); the closed-vocabulary axes are checkbox
    // groups — the empty severity axis stays unchecked, RECOVERY is ticked.
    const channelSelect = root.querySelector<HTMLSelectElement>('[data-testid="notifications-create-channel"]');
    expect(channelSelect?.tagName).toBe("SELECT");
    setSelect("notifications-create-channel", "smtp");
    tickWord("notifications-create-kinds", "RECOVERY");
    setValue("notifications-create-subject-prefix", " spc- ");
    (root.querySelector('[data-testid="notifications-create-submit"]') as HTMLButtonElement).click();

    await until(() => root.querySelectorAll('[data-testid="notifications-rule-row"]').length === 2, "reload");
    const post = callsTo("/api/v1/notification-rules").find((c) => c.init.method === "POST");
    expect(post, "POST happened").toBeTruthy();
    expect((post?.init.headers as Record<string, string>)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    // The body is EXACTLY the spec: the picked channel and checked words
    // landed as the wire speaks them (ValidateRule is the vocabulary's
    // single owner); the recipient is the picked principal's uid.
    expect(bodyOf(post as FetchCall)).toEqual({
      name: "recoveries to log",
      recipient: "usr-admin",
      channel: "smtp",
      selector: { kinds: ["RECOVERY"], subjectPrefix: "spc-" },
    });
    // The channels block is the REGISTRY (independent of rules) — it did
    // not grow a channel because a rule referenced one.
    const channels = [...root.querySelectorAll('[data-testid="notifications-channel-row"]')];
    expect(channels.map((c) => c.textContent)).toEqual(["smtp"]);
  });

  it("renders a refused create verbatim (SCHEMA_INVALID) with exactly one submit", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      const identity = identityRoute(url);
      if (url === "/api/v1/notification-rules" && method === "POST") {
        return jsonResponse(422, {
          error: { code: "SCHEMA_INVALID", message: `channel "webhook://x" is not a local connection reference` },
        });
      }
      if (url === "/api/v1/notification-rules" && method === "GET") {
        return jsonResponse(200, { rules: [] });
      }
      if (url === "/api/v1/notification-channels") return jsonResponse(200, { channels: [] });
      if (identity !== undefined) return identity;
      throw new Error(`unexpected fetch ${url} ${method}`);
    });
    const root = document.createElement("div");
    renderNotificationsView(root);
    document.body.append(root);
    await until(() => root.querySelector('[data-testid="notifications-rules-empty"]') !== null, "empty");

    setValue("notifications-create-name", "bad rule");
    await until(() => tickRecipient(root, "usr-admin") !== null, "recipient rows");
    tickRecipient(root, "usr-admin");
    // naslo-9o28c: an EMPTY registry keeps the honest free-text fallback
    // (the form cannot invent a channel) — the server stays the authority
    // and its typed refusal renders verbatim.
    const channelInput = root.querySelector<HTMLInputElement>('[data-testid="notifications-create-channel"]');
    expect(channelInput?.tagName).toBe("INPUT");
    setValue("notifications-create-channel", "webhook://x");
    tickWord("notifications-create-severities", "CRITICAL");
    (root.querySelector('[data-testid="notifications-create-submit"]') as HTMLButtonElement).click();

    await until(() => root.querySelector('[data-testid="notifications-create-error"]') !== null, "refusal");
    expect(root.querySelector('[data-testid="notifications-create-error"]')?.textContent).toBe(
      'Refused: SCHEMA_INVALID — channel "webhook://x" is not a local connection reference',
    );
    expect(callsTo("/api/v1/notification-rules").filter((c) => c.init.method === "POST")).toHaveLength(1);
  });

  it("registers ONE rule per picked recipient (multi-select), stopping at the first refusal", async () => {
    let posts = 0;
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      const identity = identityRoute(url);
      if (url === "/api/v1/notification-rules" && method === "POST") {
        posts += 1;
        if (posts === 1) return jsonResponse(201, { ...RULE_CRITICAL, recipient: "usr-admin" });
        return jsonResponse(422, {
          error: { code: "SCHEMA_INVALID", message: `channel "nope" is not a local connection reference` },
        });
      }
      if (url === "/api/v1/notification-rules" && method === "GET") {
        return jsonResponse(200, { rules: posts >= 1 ? [{ ...RULE_CRITICAL, recipient: "usr-admin" }] : [] });
      }
      if (url === "/api/v1/notification-channels") return jsonResponse(200, { channels: [] });
      if (identity !== undefined) return identity;
      throw new Error(`unexpected fetch ${url} ${method}`);
    });
    const root = document.createElement("div");
    renderNotificationsView(root);
    document.body.append(root);
    await until(() => root.querySelector('[data-testid="notifications-rules-empty"]') !== null, "empty");

    setValue("notifications-create-name", "fan-out");
    // The picker lists ACTIVE users by name (the DISABLED one never
    // renders a row) and groups carry the 组: form.
    await until(() => tickRecipient(root, "usr-admin") !== null, "recipient rows");
    expect(root.querySelector('[data-testid="notifications-recipient-principal-usr-disabled"]')).toBeNull();
    tickRecipient(root, "usr-admin");
    tickRecipient(root, "group:grp-1");
    expect(root.querySelector('[data-testid="notifications-recipient-principal-group_grp-1"]')?.getAttribute("data-subject"))
      .toBe("group:grp-1");
    // naslo-9o28c: empty registry → free-text channel fallback; the kind
    // rides its checkbox.
    setValue("notifications-create-channel", "nope");
    tickWord("notifications-create-kinds", "RECOVERY");
    (root.querySelector('[data-testid="notifications-create-submit"]') as HTMLButtonElement).click();

    // Two recipients → two sequential POSTs (the wire carries one
    // recipient per rule); the first lands, the second refuses and the
    // loop STOPS — exactly two submissions, no blind retry.
    await until(() => root.querySelector('[data-testid="notifications-create-error"]') !== null, "refusal");
    expect(callsTo("/api/v1/notification-rules").filter((c) => c.init.method === "POST")).toHaveLength(2);
    expect(root.querySelector('[data-testid="notifications-create-error"]')?.textContent).toContain(
      "not a local connection reference",
    );
    // 写后必观察: the landed first rule renders (its recipient by NAME —
    // the directory is loaded here).
    await until(() => root.querySelectorAll('[data-testid="notifications-rule-row"]').length === 1, "reloaded rows");
    const recipientCell = root.querySelectorAll('[data-testid="notifications-rule-row"] td')[1];
    expect(recipientCell?.textContent).toBe("admin");
  });

  it("deletes a rule after the normal-tier confirm; the row leaves on the reload", async () => {
    let deleted = false;
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === "/api/v1/notification-rules" && method === "GET") {
        return jsonResponse(200, { rules: deleted ? [RULE_RECOVERY] : [RULE_CRITICAL, RULE_RECOVERY] });
      }
      if (url === "/api/v1/notification-rules/nr-1" && method === "DELETE") {
        deleted = true;
        return new Response(null, { status: 204 });
      }
      if (url === "/api/v1/notification-channels") return jsonResponse(200, { channels: ["smtp"] });
      throw new Error(`unexpected fetch ${url} ${method}`);
    });
    const root = document.createElement("div");
    renderNotificationsView(root);
    document.body.append(root);
    await until(() => root.querySelectorAll('[data-testid="notifications-rule-row"]').length === 2, "rows");
    (root.querySelector('[data-testid="notifications-rule-delete"]') as HTMLButtonElement).click();

    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();

    await until(() => root.querySelectorAll('[data-testid="notifications-rule-row"]').length === 1, "reload");
    const del = callsTo("/api/v1/notification-rules/nr-1").find((c) => c.init.method === "DELETE");
    expect(del, "DELETE happened").toBeTruthy();
    // The surviving row is nr-2.
    expect(root.querySelector('[data-testid="notifications-rule-row"]')?.getAttribute("data-rule-uid")).toBe("nr-2");
    // The channels block is the registry — deleting a rule does not touch it.
    const channels = [...root.querySelectorAll('[data-testid="notifications-channel-row"]')];
    expect(channels.map((c) => c.textContent)).toEqual(["smtp"]);
  });

  it("renders a refused delete verbatim (NOT_FOUND) and never resubmits", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === "/api/v1/notification-rules" && method === "GET") {
        return jsonResponse(200, { rules: [RULE_CRITICAL] });
      }
      if (url === "/api/v1/notification-rules/nr-1" && method === "DELETE") {
        return jsonResponse(404, { error: { code: "NOT_FOUND", message: "notification rules: no such rule" } });
      }
      if (url === "/api/v1/notification-channels") return jsonResponse(200, { channels: [] });
      throw new Error(`unexpected fetch ${url} ${method}`);
    });
    const root = document.createElement("div");
    renderNotificationsView(root);
    document.body.append(root);
    await until(() => root.querySelectorAll('[data-testid="notifications-rule-row"]').length === 1, "rows");
    (root.querySelector('[data-testid="notifications-rule-delete"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();

    await until(() => root.querySelector('[data-testid="notifications-rule-delete-error"]') !== null, "refusal");
    expect(root.querySelector('[data-testid="notifications-rule-delete-error"]')?.textContent).toBe(
      "Refused: NOT_FOUND — notification rules: no such rule",
    );
    expect(callsTo("/api/v1/notification-rules/nr-1").filter((c) => c.init.method === "DELETE")).toHaveLength(1);
    // The list re-read refreshed; the rule is still listed.
    expect(root.querySelectorAll('[data-testid="notifications-rule-row"]').length).toBe(1);
  });

  it("renders a refused LIST verbatim and keeps the page usable", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(401, { error: { code: "UNAUTHORIZED", message: "notification rules: session required" } }),
    );
    const root = document.createElement("div");
    renderNotificationsView(root);
    document.body.append(root);
    await until(() => root.querySelector('[data-testid="notifications-rules-error"]') !== null, "list refusal");
    expect(root.querySelector('[data-testid="notifications-rules-error"]')?.textContent).toBe(
      "Refused: UNAUTHORIZED — notification rules: session required",
    );
    // The create form is still present — the page is dead nowhere.
    expect(root.querySelector('[data-testid="notifications-create-form"]')).not.toBeNull();
  });
});

describe("selectorText presentation helper", () => {
  it("joins the non-empty selector axes verbatim; the domain guarantees at least one", () => {
    expect(selectorText({ ...RULE_CRITICAL, selector: { severities: ["INFO"] } })).toBe("INFO");
    expect(selectorText({ ...RULE_CRITICAL, selector: { kinds: ["ALERT", "RECOVERY"] } })).toBe("ALERT, RECOVERY");
    expect(selectorText({ ...RULE_CRITICAL, selector: { subjectPrefix: "shf-" } })).toBe("shf-");
    expect(
      selectorText({ ...RULE_CRITICAL, selector: { severities: ["ERROR"], kinds: ["ALERT"], subjectPrefix: "spc-" } }),
    ).toBe("ERROR · ALERT · spc-");
  });

  // naslo-9o28c: the create form speaks the closed vocabulary through
  // checkbox groups — the hand-typed comma path (and its parser) is gone.
  it("renders the severity and kind vocabularies as checkbox groups", async () => {
    const root = await mounted(() => []);
    await until(() => root.querySelector('[data-testid="notifications-create-severities"]') !== null, "checkbox groups");
    const severities = [...root.querySelectorAll('[data-testid="notifications-create-severities"] input')]
      .map((box) => (box as HTMLInputElement).value);
    const kinds = [...root.querySelectorAll('[data-testid="notifications-create-kinds"] input')]
      .map((box) => (box as HTMLInputElement).value);
    expect(severities).toEqual(["INFO", "WARNING", "ERROR", "CRITICAL"]);
    expect(kinds).toEqual(["ALERT", "RECOVERY"]);
    expect(root.querySelector('[data-testid="notifications-create-severities-URGENT"]')).toBeNull();
  });
});

describe("notifications tab registration in the settings shell (接线观察)", () => {
  it("renders the Notifications tab; clicking it mounts the rules view", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/notification-rules") return jsonResponse(200, { rules: [RULE_CRITICAL] });
      if (url === "/api/v1/notification-channels") return jsonResponse(200, { channels: [] });
      // The shell's default (storage) tab + entry gates.
      if (url === managerPath("/api/v1/storage/spaces")) return jsonResponse(200, { spaces: [] });
      if (url === managerPath("/api/v1/storage/disks")) return jsonResponse(200, { scan: null, disks: [] });
      if (url === "/api/v1/protection/versions/sources") return jsonResponse(200, { sources: [] });
      throw new Error(`unexpected fetch ${url}`);
    });
    const record: WindowRecord = {
      id: "w1",
      appId: "settings",
      resourceKey: "",
      status: "normal",
      geometry: { x: 0, y: 0, w: 720, h: 480 },
      restoreGeometry: null,
      z: 1,
    };
    const shell = renderSettingsApp(record);
    document.body.append(shell);
    await until(() => shell.querySelector('[data-testid="settings-tab-notifications"]') !== null, "notifications tab");
    expect(shell.querySelector('[data-testid="settings-tab-notifications"]')?.textContent).toBe(
      en["settings.nav.notifications"],
    );
    (shell.querySelector('[data-testid="settings-tab-notifications"]') as HTMLButtonElement).click();
    await until(() => shell.querySelector('[data-testid="notifications-rule-row"]') !== null, "rules view");
    expect(shell.querySelector('[data-testid="notifications-rule-name"]')?.textContent).toBe("critical to ops");
  });
});
