/*
 * System Logs view component tests (naslo-j7ic). Assertions bind
 * data-testid only; expected copy comes from the en catalog; product
 * data (timestamps, journal messages, unit names, server refusal text)
 * is asserted VERBATIM. The api client has its own wire-pin tests
 * (api/systemLogs.test.ts); this file covers the RENDERING and the read
 * loops:
 *
 *   - mount auto-loads page 1 with scope=nas and no other axis;
 *   - rows render at/message verbatim (newest first, including a
 *     "base64:" prefixed non-UTF-8 encoding — never decoded or masked);
 *   - filter words pass through VERBATIM on Load (scope/unit/level);
 *   - "Load older" walks the contract's until cursor and APPENDS the
 *     older page; the button leaves when hasMore=false;
 *   - partial=true renders the honest truncation notice;
 *   - an empty page is its own honest note;
 *   - a typed admin-gate refusal renders in place (403) and the page
 *     stays usable;
 *   - the unit datalist is populated from the EXISTING registry read
 *     (GET /api/v1/services) and a failed suggestion read breaks nothing;
 *   - the tab registration in the settings shell (接线观察).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderLogsView } from "./logsView.ts";
import { renderSettingsApp } from "./settingsApp.ts";
import { MANAGER_SETTINGS_TABS } from "../managerApp/managerSettingsTabs.ts";
import { registerSettingsContributions, resetSettingsContributions } from "./settingsContributions.ts";
import { sessionStore } from "../../store/session.ts";
import { en } from "../../i18n.ts";
import { CSRF_COOKIE_NAME } from "../../api/client.ts";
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

function callsTo(prefix: string): FetchCall[] {
  return fetchMock.mock.calls
    .map((c) => ({ url: String(c[0]), init: (c[1] ?? {}) as RequestInit }))
    .filter((c) => c.url.startsWith(prefix));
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

function setValue(testid: string, value: string, event: "input" | "change"): void {
  const input = document.querySelector<HTMLInputElement>(`[data-testid="${testid}"]`);
  if (input === null) throw new Error(`no input ${testid}`);
  input.value = value;
  input.dispatchEvent(new Event(event));
}

const PAGE_ONE = {
  scope: "nas",
  entries: [
    { at: "2026-10-09T08:00:00.123456Z", message: "nasd: listening on :443" },
    { at: "2026-10-09T07:59:00.000000Z", message: "base64:4pyT" },
  ],
  hasMore: true,
  nextUntil: "2026-10-09T07:59:00.000000Z",
  partial: false,
};

const PAGE_TWO = {
  scope: "nas",
  entries: [{ at: "2026-10-09T07:58:00.000000Z", message: "nasd: started" }],
  hasMore: false,
  partial: false,
};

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
  resetSettingsContributions();
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
  for (const node of [...document.body.children]) node.remove();
});

async function mounted(
  pages: () => Record<string, unknown>,
  registry: () => unknown = () => [{ uid: "pin-a", unit: "smbd.service" }, { uid: "pin-b", unit: "nasd.service" }],
  waitFor = "settings-logs-list",
): Promise<HTMLElement> {
  fetchMock.mockImplementation(async (input: unknown) => {
    const url = String(input);
    if (url.startsWith(managerPath("/api/v1/system-logs"))) return jsonResponse(200, pages());
    if (url === managerPath("/api/v1/services")) return jsonResponse(200, registry());
    throw new Error(`unexpected fetch ${url}`);
  });
  const root = document.createElement("div");
  renderLogsView(root);
  document.body.append(root);
  await until(() => root.querySelector(`[data-testid="${waitFor}"]`) !== null, waitFor);
  return root;
}

describe("system logs view (naslo-j7ic)", () => {
  it("auto-loads page 1 with scope=nas only and renders entries verbatim, newest first", async () => {
    const root = await mounted(() => PAGE_ONE);

    const first = callsTo(managerPath("/api/v1/system-logs"))[0];
    expect(first?.url).toBe(managerPath("/api/v1/system-logs?scope=nas"));

    const rows = [...root.querySelectorAll('[data-testid="settings-logs-row"]')];
    expect(rows).toHaveLength(2);
    expect(rows[0]?.querySelector('[data-testid="settings-logs-row-at"]')?.textContent).toBe(
      "2026-10-09T08:00:00.123456Z",
    );
    expect(rows[0]?.querySelector('[data-testid="settings-logs-row-message"]')?.textContent).toBe(
      "nasd: listening on :443",
    );
    // The non-UTF-8 encoding renders VERBATIM — never decoded, never masked.
    expect(rows[1]?.querySelector('[data-testid="settings-logs-row-message"]')?.textContent).toBe(
      "base64:4pyT",
    );
    // The registry read filled the unit datalist (input aid, existing face).
    await until(
      () => root.querySelectorAll('#settings-logs-unit-options option').length === 2,
      "unit datalist",
    );
    const options = [...root.querySelectorAll('#settings-logs-unit-options option')];
    expect(options.map((o) => o.getAttribute("value"))).toEqual(["smbd.service", "nasd.service"]);
  });

  it("passes the filter words through verbatim on Load (scope/unit/level)", async () => {
    const root = await mounted(() => ({ ...PAGE_ONE, hasMore: false, nextUntil: undefined }));

    setValue("settings-logs-scope", "managed", "change");
    setValue("settings-logs-unit", " smbd.service ", "input");
    setValue("settings-logs-level", "err", "change");
    (root.querySelector('[data-testid="settings-logs-load"]') as HTMLButtonElement).click();

    await until(() => callsTo(managerPath("/api/v1/system-logs")).length === 2, "second load");
    const second = callsTo(managerPath("/api/v1/system-logs"))[1];
    expect(second?.url).toBe(managerPath("/api/v1/system-logs?scope=managed&unit=smbd.service&level=err"));
  });

  it("walks the until cursor on Load older and appends the older page", async () => {
    let older = false;
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url.startsWith(managerPath("/api/v1/system-logs"))) return jsonResponse(200, older ? PAGE_TWO : PAGE_ONE);
      if (url === managerPath("/api/v1/services")) return jsonResponse(200, []);
      throw new Error(`unexpected fetch ${url}`);
    });
    const root = document.createElement("div");
    renderLogsView(root);
    document.body.append(root);
    await until(() => root.querySelectorAll('[data-testid="settings-logs-row"]').length === 2, "page one");

    const olderBtn = root.querySelector('[data-testid="settings-logs-older"]') as HTMLButtonElement;
    expect(olderBtn).not.toBeNull();
    // The flag flips BEFORE the click: the fetch mock reads it while the
    // click's listener is still on the stack.
    older = true;
    olderBtn.click();

    await until(() => root.querySelectorAll('[data-testid="settings-logs-row"]').length === 3, "appended");
    const second = callsTo(managerPath("/api/v1/system-logs"))[1];
    expect(second?.url).toBe(
      managerPath("/api/v1/system-logs?scope=nas&until=2026-10-09T07%3A59%3A00.000000Z"),
    );
    // Appended AFTER the first page (the walk goes backwards in time).
    const msgs = [...root.querySelectorAll('[data-testid="settings-logs-row-message"]')];
    expect(msgs.map((m) => m.textContent)).toEqual(["nasd: listening on :443", "base64:4pyT", "nasd: started"]);
    // The exhausted page removes the button (no invented "load more").
    expect(root.querySelector('[data-testid="settings-logs-older"]')).toBeNull();
  });

  it("an interleaved Load resets the older walk's in-flight flag — Load older never permanently greys out (naslo-o4q9)", async () => {
    // Every logs read parks until the test resolves it, BY CALL INDEX, so
    // the interleave is deterministic: Load-older in flight → Load (fresh)
    // wins the shared seq → the older continuation lands superseded.
    const parked: Array<(body: unknown) => void> = [];
    const resolveParked = (i: number, body: unknown): void => {
      const d = parked[i];
      if (d === undefined) throw new Error(`no parked logs read #${i}`);
      d(body);
    };
    const FRESH_PAGE = {
      scope: "nas",
      entries: [{ at: "2026-10-09T09:00:00.000000Z", message: "nasd: fresh page" }],
      hasMore: true,
      nextUntil: "2026-10-09T07:00:00.000000Z",
      partial: false,
    };
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url.startsWith(managerPath("/api/v1/system-logs"))) {
        return new Promise<Response>((resolve) => {
          parked.push((body: unknown) => resolve(jsonResponse(200, body)));
        });
      }
      if (url === managerPath("/api/v1/services")) return jsonResponse(200, []);
      throw new Error(`unexpected fetch ${url}`);
    });
    const root = document.createElement("div");
    renderLogsView(root);
    document.body.append(root);
    // Mount read (#0) → page one (hasMore=true seeds the older walk).
    await until(() => parked.length === 1, "mount read parked");
    resolveParked(0, PAGE_ONE);
    await until(() => root.querySelectorAll('[data-testid="settings-logs-row"]').length === 2, "page one");

    // Load older (#1) parks; Load (#2) interleaves and WINS the shared
    // seq; the fresh answer (#2) applies first.
    (root.querySelector('[data-testid="settings-logs-older"]') as HTMLButtonElement).click();
    await until(
      () => (root.querySelector('[data-testid="settings-logs-older"]') as HTMLButtonElement).disabled,
      "older disabled while in flight",
    );
    (root.querySelector('[data-testid="settings-logs-load"]') as HTMLButtonElement).click();
    await until(() => parked.length === 3, "both reads parked");
    resolveParked(2, FRESH_PAGE);
    await until(() => root.querySelectorAll('[data-testid="settings-logs-row"]').length === 1, "fresh page applied");

    // The superseded older answer (#1) lands LAST: its rows are dropped
    // (the seq guard owns rendering) and its in-flight flag MUST reset —
    // the bug left loadingOlder stuck true and the button greyed forever.
    resolveParked(1, PAGE_TWO);
    for (let i = 0; i < 10; i++) await Promise.resolve();
    expect(root.querySelectorAll('[data-testid="settings-logs-row"]')).toHaveLength(1);

    // Any later render (a Load, #3) shows the honest button state, and
    // the older walk (#4) RESUMES from the fresh page's cursor — the
    // interleave cost one superseded read, not the feature.
    (root.querySelector('[data-testid="settings-logs-load"]') as HTMLButtonElement).click();
    await until(() => parked.length === 4, "re-load parked");
    resolveParked(3, FRESH_PAGE);
    // The re-applied fresh page re-renders the older button in its honest
    // state — ENABLED (the superseded walk's flag reset above).
    await until(
      () =>
        root.querySelectorAll('[data-testid="settings-logs-row"]').length === 1 &&
        root.querySelector('[data-testid="settings-logs-older"]') !== null,
      "fresh re-applied with the older button back",
    );
    const olderBtn = root.querySelector('[data-testid="settings-logs-older"]') as HTMLButtonElement;
    expect(olderBtn.disabled).toBe(false);
    olderBtn.click();
    await until(() => parked.length === 5, "older walk parked");
    const walked = callsTo(managerPath("/api/v1/system-logs"))[4];
    expect(walked?.url).toBe(
      managerPath("/api/v1/system-logs?scope=nas&until=2026-10-09T07%3A00%3A00.000000Z"),
    );
    resolveParked(4, PAGE_TWO);
    await until(() => root.querySelectorAll('[data-testid="settings-logs-row"]').length === 2, "older appended");
  });

  it("renders the honest partial notice when the page declares truncation", async () => {
    const root = await mounted(() => ({ ...PAGE_ONE, partial: true }));
    await until(() => root.querySelector('[data-testid="settings-logs-partial"]') !== null, "partial notice");
    expect(root.querySelector('[data-testid="settings-logs-partial"]')?.textContent).toBe(
      en["settings.logs.partial"],
    );
  });

  it("renders the honest empty note on an empty page", async () => {
    const root = await mounted(
      () => ({ scope: "nas", entries: [], hasMore: false, partial: false }),
      () => [],
      "settings-logs-empty",
    );
    expect(root.querySelector('[data-testid="settings-logs-empty"]')?.textContent).toBe(
      en["settings.logs.empty"],
    );
    expect(root.querySelector('[data-testid="settings-logs-list"]')).toBeNull();
  });

  it("renders a typed admin-gate refusal verbatim in place and keeps the page usable", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url.startsWith(managerPath("/api/v1/system-logs"))) {
        return jsonResponse(403, {
          error: { code: "PERMISSION_DENIED", message: "logs: viewing system logs requires the admin role" },
        });
      }
      if (url === managerPath("/api/v1/services")) return jsonResponse(200, []);
      throw new Error(`unexpected fetch ${url}`);
    });
    const root = document.createElement("div");
    renderLogsView(root);
    document.body.append(root);
    await until(() => root.querySelector('[data-testid="settings-logs-error"]') !== null, "refusal");
    expect(root.querySelector('[data-testid="settings-logs-error"]')?.textContent).toBe(
      "Refused: PERMISSION_DENIED — logs: viewing system logs requires the admin role",
    );
    expect(root.querySelector('[data-testid="settings-logs-filter-form"]')).not.toBeNull();
  });

  it("survives a failed unit-suggestion read (input aid is not a fact surface)", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url.startsWith(managerPath("/api/v1/system-logs"))) return jsonResponse(200, PAGE_ONE);
      if (url === managerPath("/api/v1/services")) {
        return jsonResponse(500, { error: { code: "INTERNAL", message: "native services: internal error" } });
      }
      throw new Error(`unexpected fetch ${url}`);
    });
    const root = document.createElement("div");
    renderLogsView(root);
    document.body.append(root);
    await until(() => root.querySelectorAll('[data-testid="settings-logs-row"]').length === 2, "rows");
    expect(root.querySelectorAll('#settings-logs-unit-options option')).toHaveLength(0);
    expect(root.querySelector('[data-testid="settings-logs-error"]')).toBeNull();
  });
});

describe("logs tab registration in the manager settings host (接线观察)", () => {
  it("renders the System Logs tab next to System Overview; clicking it mounts the logs view", async () => {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url.startsWith(managerPath("/api/v1/system-logs"))) {
        return jsonResponse(200, { scope: "nas", entries: PAGE_ONE.entries, hasMore: false, partial: false });
      }
      if (url === managerPath("/api/v1/services")) return jsonResponse(200, []);
      // The storage tab's face routes (the host's default tab is desktop,
      // so these only fire if something clicks storage).
      if (url === managerPath("/api/v1/storage/spaces")) return jsonResponse(200, { spaces: [] });
      if (url === managerPath("/api/v1/storage/disks")) return jsonResponse(200, { scan: null, disks: [] });
      throw new Error(`unexpected fetch ${url}`);
    });
    // 统一设置宿主 (naslo-occ4i): the logs tab is a manager-chunk
    // contribution over the ONE settings host — register it, then mount
    // the core host and click through.
    registerSettingsContributions(MANAGER_SETTINGS_TABS);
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
    await until(() => shell.querySelector('[data-testid="settings-tab-logs"]') !== null, "logs tab");
    expect(shell.querySelector('[data-testid="settings-tab-logs"]')?.textContent).toBe(
      en["settings.nav.logs"],
    );
    (shell.querySelector('[data-testid="settings-tab-logs"]') as HTMLButtonElement).click();
    await until(() => shell.querySelector('[data-testid="settings-logs-row"]') !== null, "logs view");
    expect(shell.querySelector('[data-testid="settings-logs-row-at"]')?.textContent).toBe(
      "2026-10-09T08:00:00.123456Z",
    );
  });
});
