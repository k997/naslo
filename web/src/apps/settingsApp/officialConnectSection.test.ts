/*
 * Official-integration connect-section component tests (naslo-l52m,
 * docs/integrated-apps/README.md §4.1 path a) over api/officialConnect.ts
 * (the wire contract is pinned in officialConnect.test.ts; this file
 * covers the RENDERING and the write loop):
 *
 *  - both integration cards render their own form (baseUrl + account +
 *    password) with the scope note verbatim from the en catalog;
 *  - connect POSTs {baseUrl, username, password} over the core-plane
 *    route (CSRF rides; no manager prefix — connecting a user-run
 *    instance never touches the Manager) and the 201 instance projection
 *    renders as the connected fact;
 *  - the typed refusal renders VERBATIM (already-registered / unready
 *    upstream / non-administrator account) — the UI never translates or
 *    invents a server answer;
 *  - the managed-install hint derives from the list (an Active Official
 *    app with that name) and stays hidden otherwise — no fabricated
 *    connected state;
 *  - the password never rides any envelope back: it is cleared from view
 *    state once the request settles.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderOfficialConnectSection, resetOfficialConnectSectionForTest } from "./officialConnectSection.ts";
import { en } from "../../i18n.ts";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "../../api/client.ts";
import type { AppListItem } from "../../api/apps.ts";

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

function appListItem(over: Partial<AppListItem>): AppListItem {
  return { uid: "app-1", name: "Alpha", kind: "Generic", status: "Active",
    createdAt: "2026-10-06T00:00:00Z", updatedAt: "2026-10-06T00:00:00Z", ...over };
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  resetOfficialConnectSectionForTest();
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.body.replaceChildren();
});

const CONNECT_RESPONSE = {
  instance: {
    appInstanceUid: "app-jellyfin-external",
    baseUrl: "http://naslo-host.invalid:8096",
    backendVersion: "12.1.0",
    supportedContract: "jellyfin-12.1",
  },
};

function render(apps: AppListItem[] = []): HTMLElement {
  const root = document.createElement("div");
  document.body.append(root);
  root.append(renderOfficialConnectSection(apps));
  return root;
}

/* naslo-ffnxs follow-up(2026-11-11 用户裁决):连接表单开在弹窗里——
 * 测试先点行内的「连接 …」开窗按钮,再在 document 层填弹窗字段(同一批
 * input testid,挂载在 body 的 formdialog-dialog 里)。 */
async function openDialog(openerTestid: string): Promise<HTMLElement> {
  (document.querySelector(`[data-testid="${openerTestid}"]`) as HTMLButtonElement).click();
  await until(() => document.querySelector('[data-testid="formdialog-dialog"]') !== null, "form dialog");
  return document.querySelector('[data-testid="formdialog-dialog"]') as HTMLElement;
}

function dialogInput(testid: string): HTMLInputElement {
  const input = document.querySelector<HTMLInputElement>(`[data-testid="${testid}"]`);
  if (input === null) throw new Error(`missing dialog input ${testid}`);
  return input;
}

async function closeDialogViaCancel(): Promise<void> {
  (document.querySelector('[data-testid="formdialog-cancel"]') as HTMLButtonElement).click();
  await until(() => document.querySelector('[data-testid="formdialog-dialog"]') === null, "dialog closed");
}

describe("official connect section", () => {
  it("renders both integration cards with dialog openers (row-form card, naslo-<apps-merge>)", () => {
    const root = render();
    // 行式卡(成熟形态):长说明不再内联——它随弹窗出现(下一个用例钉)。
    // 表单不再内联(2026-11-11 用户裁决:弹窗)——行内只有开窗按钮。
    for (const kind of ["jellyfin", "immich"] as const) {
      const card = root.querySelector(`[data-testid="apps-official-connect-${kind}-card"]`);
      expect(card).not.toBeNull();
      expect(card?.querySelector(`[data-testid="apps-official-connect-${kind}-baseUrl"]`)).toBeNull();
      const opener = root.querySelector(`[data-testid="apps-official-connect-${kind}-open"]`) as HTMLButtonElement;
      // 行式卡:次要动作是短文字动作(集成名在行首,动词不重复它)。
      expect(opener.textContent).toBe(en["apps.official.connect.open"]);
    }
    // 未连接、无托管安装:派生注记保持隐藏(不渲染假事实)。
    for (const testid of ["apps-official-connect-jellyfin-connected", "apps-official-connect-jellyfin-managed"]) {
      expect((root.querySelector(`[data-testid="${testid}"]`) as HTMLElement).hidden).toBe(true);
    }
  });

  it("connects over the core-plane route and renders the registered instance", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/integrations/jellyfin/connect" && (init?.method ?? "GET") === "POST") {
        return jsonResponse(201, CONNECT_RESPONSE);
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route for ${url}` } });
    });
    const root = render();
    await openDialog("apps-official-connect-jellyfin-open");
    const fill = (testid: string, value: string): void => {
      const input = dialogInput(testid);
      input.value = value;
      input.dispatchEvent(new Event("input"));
    };
    fill("apps-official-connect-jellyfin-baseUrl", "http://naslo-host.invalid:8096");
    fill("apps-official-connect-jellyfin-username", "operator");
    fill("apps-official-connect-jellyfin-password", "s3cret");
    (document.querySelector('[data-testid="apps-official-connect-jellyfin-submit"]') as HTMLButtonElement).click();

    await until(() =>
      callsTo("/api/v1/integrations/jellyfin/connect").some((c) => c.init.method === "POST"),
    "connect POST");
    const post = callsTo("/api/v1/integrations/jellyfin/connect").find((c) => c.init.method === "POST");
    expect(JSON.parse(String(post!.init.body))).toEqual({
      baseUrl: "http://naslo-host.invalid:8096",
      username: "operator",
      password: "s3cret",
    });
    expect((post!.init.headers as Record<string, string>)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");

    // 连接成功事实就地呈现(本会话的 201 应答:外部实例没有 apps 行)。
    await until(() => {
      const note = root.querySelector('[data-testid="apps-official-connect-jellyfin-connected"]') as HTMLElement | null;
      return note !== null && note.hidden === false;
    }, "connected note");
    const note = root.querySelector('[data-testid="apps-official-connect-jellyfin-connected"]') as HTMLElement;
    expect(note.textContent).toContain("http://naslo-host.invalid:8096");
    expect(note.textContent).toContain("jellyfin-12.1");
    // 成功关窗,行内连接事实可见。
    await until(() => document.querySelector('[data-testid="formdialog-dialog"]') === null, "dialog closed");
    // 口令即弃:重开弹窗,口令输入框回到空(只进过请求体)。
    await openDialog("apps-official-connect-jellyfin-open");
    expect(dialogInput("apps-official-connect-jellyfin-password").value).toBe("");
    await closeDialogViaCancel();
  });

  it("renders the typed refusal verbatim (already registered)", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/v1/integrations/immich/connect" && (init?.method ?? "GET") === "POST") {
        return jsonResponse(409, {
          error: {
            code: "ALREADY_EXISTS",
            message:
              "an immich integration instance is already registered; the photos product resolves exactly one instance, so connecting another one is refused",
            details: { registered: "1" },
          },
        });
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route for ${url}` } });
    });
    const root = render();
    await openDialog("apps-official-connect-immich-open");
    const fill = (testid: string, value: string): void => {
      const input = dialogInput(testid);
      input.value = value;
      input.dispatchEvent(new Event("input"));
    };
    fill("apps-official-connect-immich-baseUrl", "http://immich.invalid");
    fill("apps-official-connect-immich-username", "operator");
    fill("apps-official-connect-immich-password", "s3cret");
    (document.querySelector('[data-testid="apps-official-connect-immich-submit"]') as HTMLButtonElement).click();
    // 拒绝逐字呈现在弹窗内(UIP),弹窗保持打开、可改可重试。
    await until(() =>
      document.querySelector('[data-testid="formdialog-error"]')?.textContent?.includes(
        "an immich integration instance is already registered") === true, "connect refusal in dialog");
    expect(document.querySelector('[data-testid="formdialog-error"]')?.textContent).toBe(
      "Refused: ALREADY_EXISTS — an immich integration instance is already registered; the photos product resolves exactly one instance, so connecting another one is refused",
    );
    expect(document.querySelector('[data-testid="formdialog-dialog"]')).not.toBeNull();
    // 拒绝不是成功:行内连接事实保持隐藏。
    expect((root.querySelector('[data-testid="apps-official-connect-immich-connected"]') as HTMLElement).hidden)
      .toBe(true);
    await closeDialogViaCancel();
  });

  it("shows the managed-install hint only when the list carries that Official app", () => {
    const root = render([
      appListItem({ uid: "app-of1", name: "Jellyfin", kind: "Official", status: "Active" }),
    ]);
    const note = root.querySelector('[data-testid="apps-official-connect-jellyfin-managed"]') as HTMLElement;
    expect(note.hidden).toBe(false);
    expect(note.textContent).toBe(en["apps.official.connect.managed"]);
    // 另一个集成不受影响(名字不匹配即注记保持隐藏)。
    expect((root.querySelector('[data-testid="apps-official-connect-immich-managed"]') as HTMLElement).hidden)
      .toBe(true);
  });
});

/* --- ONLYOFFICE Document Server card (naslo-wsgw7) ------------------------ */

import { OFFICE_CONNECT_PATH, OFFICE_DISCONNECT_PATH, OFFICE_STATUS_PATH } from "../../api/officialConnect.ts";

const OFFICE_STATUS_DISCONNECTED = { connected: false };
const OFFICE_STATUS_CONNECTED = {
  connected: true,
  instance: {
    appInstanceUid: "app-onlyoffice-external",
    baseUrl: "http://ds.invalid",
    callbackBaseUrl: "",
    backendVersion: "10.0.0.169",
    supportedContract: "onlyoffice-ds>=8",
  },
};

describe("official connect section · onlyoffice card (naslo-wsgw7)", () => {
  it("renders the office card and answers the status face with the not-connected fact", async () => {
    fetchMock.mockImplementation((input: unknown) => {
      const url = String(input);
      if (url === OFFICE_STATUS_PATH) return Promise.resolve(jsonResponse(200, OFFICE_STATUS_DISCONNECTED));
      return Promise.reject(new Error(`unexpected fetch ${url}`));
    });
    render();
    await until(
      () => document.querySelector('[data-testid="apps-official-connect-onlyoffice-status"]')?.textContent === en["apps.official.connect.onlyoffice.notConnected"],
      "status fact",
    );
    // 断开按钮不画(没有连接事实就没有断开入口)。
    const disconnect = document.querySelector<HTMLButtonElement>('[data-testid="apps-official-connect-onlyoffice-disconnect"]');
    expect(disconnect?.hidden).toBe(true);
  });

  it("connects with the shared secret in the request body only, then shows the server's status truth", async () => {
    fetchMock.mockImplementation((input: unknown, _init?: RequestInit) => {
      const url = String(input);
      if (url === OFFICE_STATUS_PATH) {
        const already = callsTo(OFFICE_CONNECT_PATH).length > 0;
        return Promise.resolve(jsonResponse(200, already ? OFFICE_STATUS_CONNECTED : OFFICE_STATUS_DISCONNECTED));
      }
      if (url === OFFICE_CONNECT_PATH) return Promise.resolve(jsonResponse(201, { instance: OFFICE_STATUS_CONNECTED.instance }));
      return Promise.reject(new Error(`unexpected fetch ${url}`));
    });
    render();
    await openDialog("apps-official-connect-onlyoffice-open");
    const fill = (testid: string, value: string): void => {
      const input = dialogInput(testid);
      input.value = value;
      input.dispatchEvent(new Event("input"));
    };
    fill("apps-official-connect-onlyoffice-baseUrl", "http://ds.invalid");
    fill("apps-official-connect-onlyoffice-jwtSecret", "shared-secret-material");
    (document.querySelector('[data-testid="apps-official-connect-onlyoffice-submit"]') as HTMLButtonElement).click();
    await until(() => callsTo(OFFICE_CONNECT_PATH).length === 1, "connect call");
    const call = callsTo(OFFICE_CONNECT_PATH)[0]!;
    expect(call.init.method).toBe("POST");
    expect((call.init.headers as Record<string, string>)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(JSON.parse(String(call.init.body))).toEqual({ baseUrl: "http://ds.invalid", jwtSecret: "shared-secret-material" });
    // 成功关窗;行内连接事实以 status 读回为准(server truth)。
    await until(() => document.querySelector('[data-testid="formdialog-dialog"]') === null, "dialog closed");
    await until(
      () => document.querySelector('[data-testid="apps-official-connect-onlyoffice-status"]')?.textContent?.includes("10.0.0.169") === true,
      "connected fact",
    );
    const disconnect = document.querySelector<HTMLButtonElement>('[data-testid="apps-official-connect-onlyoffice-disconnect"]');
    expect(disconnect?.hidden).toBe(false);
    // 密钥即弃(只进过请求体):重开弹窗,secret 输入框回到空。
    await openDialog("apps-official-connect-onlyoffice-open");
    expect(dialogInput("apps-official-connect-onlyoffice-jwtSecret").value).toBe("");
    await closeDialogViaCancel();
  });

  it("disconnects and renders the honest not-connected fact", async () => {
    fetchMock.mockImplementation((input: unknown, _init?: RequestInit) => {
      const url = String(input);
      if (url === OFFICE_STATUS_PATH) {
        const gone = callsTo(OFFICE_DISCONNECT_PATH).length > 0;
        return Promise.resolve(jsonResponse(200, gone ? OFFICE_STATUS_DISCONNECTED : OFFICE_STATUS_CONNECTED));
      }
      if (url === OFFICE_DISCONNECT_PATH) return Promise.resolve(jsonResponse(200, { connected: false }));
      return Promise.reject(new Error(`unexpected fetch ${url}`));
    });
    render();
    await until(() => {
      const btn = document.querySelector<HTMLButtonElement>('[data-testid="apps-official-connect-onlyoffice-disconnect"]');
      return btn !== null && btn.hidden === false;
    }, "disconnect entry");
    document.querySelector<HTMLButtonElement>('[data-testid="apps-official-connect-onlyoffice-disconnect"]')!.click();
    await until(() => callsTo(OFFICE_DISCONNECT_PATH).length === 1, "disconnect call");
    await until(
      () => document.querySelector('[data-testid="apps-official-connect-onlyoffice-status"]')?.textContent === en["apps.official.connect.onlyoffice.notConnected"],
      "not-connected fact",
    );
  });

  it("renders the connect refusal verbatim (wrong secret)", async () => {
    fetchMock.mockImplementation((input: unknown, _init?: RequestInit) => {
      const url = String(input);
      if (url === OFFICE_STATUS_PATH) return Promise.resolve(jsonResponse(200, OFFICE_STATUS_DISCONNECTED));
      if (url === OFFICE_CONNECT_PATH) {
        return Promise.resolve(jsonResponse(409, {
          error: { code: "DEPENDENCY_BLOCKED", message: "onlyoffice: the document server rejected the JWT (error 6) — the shared secret does not match" },
        }));
      }
      return Promise.reject(new Error(`unexpected fetch ${url}`));
    });
    render();
    await openDialog("apps-official-connect-onlyoffice-open");
    const fill = (testid: string, value: string): void => {
      const input = dialogInput(testid);
      input.value = value;
      input.dispatchEvent(new Event("input"));
    };
    fill("apps-official-connect-onlyoffice-baseUrl", "http://ds.invalid");
    fill("apps-official-connect-onlyoffice-jwtSecret", "mismatched-secret");
    (document.querySelector('[data-testid="apps-official-connect-onlyoffice-submit"]') as HTMLButtonElement).click();
    await until(() => {
      const raw = document.querySelector('[data-testid="formdialog-error"]');
      return raw !== null && raw.textContent?.includes("the shared secret does not match") === true;
    }, "verbatim refusal in dialog");
    expect(document.querySelector('[data-testid="formdialog-dialog"]')).not.toBeNull();
    await closeDialogViaCancel();
  });
});
