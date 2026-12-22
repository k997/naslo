/*
 * Apps view component tests (naslo-4kl over naslo-ufl). Assertions bind
 * data-testid only; expected copy comes from the en catalog; product data
 * (app names, UIDs, engine words state/health/command, settle facts,
 * server refusal text) is asserted VERBATIM. The wire itself is pinned in
 * api/apps.test.ts; this file covers the RENDERING and the write loops:
 *
 *   - list: rows verbatim (name/kind/status), honest empty note, typed
 *     refusal in place (transport failure under the stable INTERNAL
 *     shape);
 *   - detail: record fields verbatim (entityVersion as a raw wire row);
 *   - runtime panel: services table (engine words; health "" stays the
 *     honest empty — never healthy), settle facts line, typed refusal
 *     (no runtime wired → DEPENDENCY_BLOCKED) verbatim;
 *   - logs: default tail 500 on the query string, text verbatim in the
 *     pre, empty text renders as the honest empty pre, typed refusal
 *     (SCHEMA_INVALID) verbatim;
 *   - start/stop: POST (CSRF + idempotency key) then the runtime re-read
 *     (写后必观察);
 *   - upgrade: strong-tier confirm requires typing the app name exactly;
 *     sends If-Match = read entityVersion + {confirmUpgrade:true}; a
 *     stale anchor renders 409 verbatim and re-reads record+runtime —
 *     never a blind retry; the scope note is on screen (preview half);
 *   - uninstall: strong confirm → DELETE with If-Match; the re-read
 *     brings the Uninstalled record in and the delete-data controls
 *     appear;
 *   - delete-data: offered only for an Uninstalled record with data not
 *     yet destroyed; the destroyed record renders the fact note;
 *   - takeover (naslo-q8s4p): an un-taken-over ExternalCompose hides
 *     start/stop/upgrade (honest absence — the domain refuses them) and
 *     offers the takeover action behind the strong confirm; the taken-over
 *     record reuses the lifecycle buttons with the fact note;
 *   - compose drift (naslo-qwbcp): the detail observes once on open
 *     (Generic/ExternalCompose; Official never asks), renders the
 *     Clean|Changed|Missing words + fingerprints verbatim, offers the
 *     acknowledge action only for Changed, gates it behind the strong
 *     confirm plus the explicit deviation checkbox, renders typed refusals
 *     verbatim (drift read in place, acknowledge in the dialog error slot);
 *   - Official: scope note instead of generic controls (§7 — honest
 *     absence, no fake buttons).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderAppsView, LOG_TAIL_CHOICES } from "./appsView.ts";
import { en } from "../../i18n.ts";
import { managerPath } from "../../api/managerPlane.ts";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME, IF_MATCH_HEADER_NAME } from "../../api/client.ts";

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

// api.AppView fixture, field for field.
const RECORD = {
  uid: "app-1",
  name: "Alpha",
  kind: "Generic",
  status: "Active",
  composeProject: "",
  management: "",
  entityVersion: 3,
  dataDestroyed: false,
  createdAt: "2026-10-06T00:00:00Z",
  updatedAt: "2026-10-06T00:01:00Z",
};

const LIST = {
  apps: [
    { uid: "app-1", name: "Alpha", kind: "Generic", status: "Active",
      createdAt: RECORD.createdAt, updatedAt: RECORD.updatedAt },
    { uid: "app-2", name: "Beta", kind: "ExternalCompose", status: "Active",
      createdAt: RECORD.createdAt, updatedAt: RECORD.updatedAt },
  ],
};

const RUNTIME = {
  command: "ps",
  uid: "app-1",
  services: [
    { service: "web", container: "nas-abc-web-1", image: "alpine:latest",
      state: "running", health: "", exitCode: 0 },
  ],
  redriven: 0,
  adjudicated: false,
  parked: false,
};

type Route = (url: string, method: string) => Response;

function baseRoute(overrides: {
  record?: Partial<typeof RECORD>;
  runtimeResponse?: Response;
  driftResponse?: Response;
  list?: unknown;
}): Route {
  return (url, method) => {
    if (url === managerPath("/api/v1/apps") && method === "GET") {
      return jsonResponse(200, overrides.list ?? LIST);
    }
    if (url === managerPath("/api/v1/apps/app-1") && method === "GET") {
      return jsonResponse(200, { ...RECORD, ...overrides.record });
    }
    if (url === managerPath("/api/v1/apps/app-1/runtime") && method === "GET") {
      return overrides.runtimeResponse ?? jsonResponse(200, RUNTIME);
    }
    if (url === managerPath("/api/v1/apps/app-1/compose/drift") && method === "GET") {
      return overrides.driftResponse ?? jsonResponse(200, {
        uid: "app-1", state: "Clean", baseline: "aa11", current: "aa11",
      });
    }
    return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route for ${method} ${url}` } });
  };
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

async function openDetail(route: Route, waitTestid = "apps-runtime-services"): Promise<HTMLElement> {
  fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
    route(String(input), (init?.method ?? "GET")));
  const root = el();
  document.body.append(root);
  renderAppsView(root);
  await until(() => root.querySelectorAll('[data-testid="app-row"]').length === LIST.apps.length, "list rows");
  (root.querySelector('[data-testid="app-row"][data-app-uid="app-1"]') as HTMLElement).click();
  await until(() => root.querySelector('[data-testid="app-name"]') !== null, "detail");
  await until(() => root.querySelector(`[data-testid="${waitTestid}"]`) !== null, waitTestid);
  return root;
}

function el(): HTMLElement {
  const div = document.createElement("div");
  return div;
}

/** naslo-<apps-merge>:安装表单开在弹窗里——先点卡的「安装…」开窗按钮,
 * 再在 document 层操作弹窗字段(与 connect 表单同款)。 */
async function openInstallDialog(kind: "jellyfin" | "immich"): Promise<void> {
  (document.querySelector(`[data-testid="apps-official-${kind}-install-open"]`) as HTMLButtonElement).click();
  await until(() => document.querySelector('[data-testid="formdialog-dialog"]') !== null, `${kind} install dialog`);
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

describe("apps view list", () => {
  it("renders rows verbatim and the honest empty note", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      baseRoute({})(String(input), (init?.method ?? "GET")));
    const root = el();
    document.body.append(root);
    renderAppsView(root);
    await until(() => root.querySelectorAll('[data-testid="app-row"]').length === 2, "rows");
    const row = root.querySelector('[data-testid="app-row"][data-app-uid="app-2"]');
    expect(row?.textContent).toContain("Beta");
    // naslo-9o28c: kind/status render their localized labels (the wire
    // words stay the lifecycle's comparison values, not the cells).
    expect(row?.querySelector('[data-testid="app-row-kind"]')?.textContent)
      .toBe(en["labels.appKind.ExternalCompose"]);
    expect(row?.querySelector('[data-testid="app-row-status"]')?.textContent)
      .toBe(en["labels.appStatus.Active"]);
  });

  it("renders the empty note when no app exists, never invented rows", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      baseRoute({ list: { apps: [] } })(String(input), (init?.method ?? "GET")));
    const root = el();
    document.body.append(root);
    renderAppsView(root);
    await until(() => root.querySelector('[data-testid="apps-list-empty"]') !== null, "empty note");
    expect(root.querySelector('[data-testid="apps-list-empty"]')?.textContent)
      .toBe(en["apps.list.empty"]);
    expect(root.querySelectorAll('[data-testid="app-row"]').length).toBe(0);
  });

  it("renders a typed refusal in place, byte for byte, and no rows", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(409, {
      error: { code: "DEPENDENCY_BLOCKED", message: "storage maintenance owns the apps plane right now" },
    }));
    const root = el();
    document.body.append(root);
    renderAppsView(root);
    await until(() => root.querySelector('[data-testid="apps-list-error"]') !== null, "list refusal");
    expect(root.querySelector('[data-testid="apps-list-error"]')?.textContent).toBe(
      "Refused: DEPENDENCY_BLOCKED — storage maintenance owns the apps plane right now",
    );
    expect(root.querySelectorAll('[data-testid="app-row"]').length).toBe(0);
  });
});

describe("apps view detail", () => {
  it("renders record fields verbatim (entityVersion as a raw wire row)", async () => {
    const root = await openDetail(baseRoute({}));
    expect(root.querySelector('[data-testid="app-name"]')?.textContent).toBe("Alpha");
    const text = root.textContent ?? "";
    expect(text).toContain("app-1");
    expect(text).toContain("entityVersion");
    expect(text).toContain("3");
  });

  it("keeps the raw uid queryable but folds it out of the default view (naslo-a7xx)", async () => {
    const root = await openDetail(baseRoute({}));
    const fold = root.querySelector('[data-testid="app-fields-advanced"]') as HTMLDetailsElement;
    expect(fold).not.toBeNull();
    // 默认视图不直出:折叠区默认闭合,但 uid 保留在 DOM(可查,不删除)。
    expect(fold.open).toBe(false);
    expect(fold.querySelector('[data-testid="app-fields-uid"]')?.textContent).toBe("app-1");
    // The uid row keeps its catalog label.
    expect(fold.querySelector(".settings-fieldlabel")?.textContent).toBe(en["apps.fields.uid"]);
    // The default field list no longer duplicates it.
    expect(root.querySelectorAll('[data-testid="app-fields-uid"]')).toHaveLength(1);
  });

  it("renders engine words verbatim; health '' stays the honest empty", async () => {
    const root = await openDetail(baseRoute({}));
    const row = root.querySelector('[data-testid="app-service-row"][data-service="web"]');
    expect(row?.querySelector('[data-testid="app-service-state"]')?.textContent).toBe("running");
    expect(row?.querySelector('[data-testid="app-service-health"]')?.textContent).toBe("");
    const settle = root.querySelector('[data-testid="apps-runtime-settle"]')?.textContent ?? "";
    expect(settle).toBe("redriven=0 adjudicated=false parked=false");
    expect(root.querySelector('[data-testid="apps-runtime-command"]')?.textContent).toContain("ps");
  });

  it("renders the runtime refusal verbatim (no runtime wired)", async () => {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      baseRoute({ runtimeResponse: jsonResponse(409, {
        error: { code: "DEPENDENCY_BLOCKED", message: "no container runtime is wired; the compose lifecycle cannot be served for this app" },
      }) })(String(input), (init?.method ?? "GET")));
    const root = el();
    document.body.append(root);
    renderAppsView(root);
    await until(() => root.querySelectorAll('[data-testid="app-row"]').length === 2, "rows");
    (root.querySelector('[data-testid="app-row"][data-app-uid="app-1"]') as HTMLElement).click();
    await until(() => root.querySelector('[data-testid="apps-runtime-error"]') !== null, "runtime refusal");
    expect(root.querySelector('[data-testid="apps-runtime-error"]')?.textContent).toBe(
      "Refused: DEPENDENCY_BLOCKED — no container runtime is wired; the compose lifecycle cannot be served for this app",
    );
    // 诚实缺席:没有服务表,也没有伪造的行。
    expect(root.querySelector('[data-testid="apps-runtime-services"]')).toBeNull();
  });
});

describe("apps logs lookback", () => {
  it("reads with the preselected tail and renders the text verbatim", async () => {
    const route: Route = (url, method) => {
      if (url === managerPath("/api/v1/apps/app-1/logs?tail=500") && method === "GET") {
        return jsonResponse(200, {
          command: "logs", uid: "app-1", service: "", tail: 500,
          text: "line-1\nline-2\n", redriven: 0, adjudicated: false, parked: false,
        });
      }
      return baseRoute({})(url, method);
    };
    const root = await openDetail(route);
    (root.querySelector('[data-testid="apps-logs-load"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="apps-logs-text"]') !== null, "logs text");
    expect((root.querySelector('[data-testid="apps-logs-text"]') as HTMLElement).textContent)
      .toBe("line-1\nline-2\n");
    const tail = root.querySelector('[data-testid="apps-logs-tail"]') as HTMLSelectElement;
    expect(tail.value).toBe("500");
    expect([...tail.options].map((o) => Number(o.value))).toEqual([...LOG_TAIL_CHOICES]);
  });

  it("renders an empty read-back as the honest empty pre (quiet project)", async () => {
    const route: Route = (url, method) => {
      if (url === managerPath("/api/v1/apps/app-1/logs?tail=100&service=web") && method === "GET") {
        return jsonResponse(200, {
          command: "logs", uid: "app-1", service: "web", tail: 100,
          text: "", redriven: 0, adjudicated: false, parked: false,
        });
      }
      return baseRoute({})(url, method);
    };
    const root = await openDetail(route);
    const service = root.querySelector('[data-testid="apps-logs-service"]') as HTMLInputElement;
    service.value = "web";
    const tail = root.querySelector('[data-testid="apps-logs-tail"]') as HTMLSelectElement;
    tail.value = "100";
    (root.querySelector('[data-testid="apps-logs-load"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="apps-logs-text"]') !== null, "logs text");
    expect((root.querySelector('[data-testid="apps-logs-text"]') as HTMLElement).textContent).toBe("");
  });

  it("renders the typed out-of-range refusal verbatim, byte for byte", async () => {
    const route: Route = (url, method) => {
      if (url === managerPath("/api/v1/apps/app-1/logs?tail=500") && method === "GET") {
        return jsonResponse(422, {
          error: { code: "SCHEMA_INVALID", message: "the log tail must be between 1 and 10000 lines" },
        });
      }
      return baseRoute({})(url, method);
    };
    const root = await openDetail(route);
    (root.querySelector('[data-testid="apps-logs-load"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="apps-logs-error"]') !== null, "logs refusal");
    expect(root.querySelector('[data-testid="apps-logs-error"]')?.textContent).toBe(
      "Refused: SCHEMA_INVALID — the log tail must be between 1 and 10000 lines",
    );
  });
});

describe("apps lifecycle write loops", () => {
  it("start and stop POST then re-read the runtime", async () => {
    let starts = 0;
    const route: Route = (url, method) => {
      if (url === managerPath("/api/v1/apps/app-1/start") && method === "POST") {
        starts++;
        return jsonResponse(200, { ...RUNTIME, command: "up" });
      }
      if (url === managerPath("/api/v1/apps/app-1/stop") && method === "POST") {
        return jsonResponse(200, { ...RUNTIME, command: "down", services: [] });
      }
      return baseRoute({})(url, method);
    };
    const root = await openDetail(route);
    (root.querySelector('[data-testid="apps-actions-start"]') as HTMLButtonElement).click();
    await until(() => starts === 1, "start POST");
    const start = callsTo(managerPath("/api/v1/apps/app-1/start")).find((c) => c.init.method === "POST");
    expect(start).toBeDefined();
    expect(start!.init.body).toBeUndefined();
    expect(headerOf(start!, CSRF_HEADER_NAME)).toBe("csrf-abc-123");
    expect(headerOf(start!, "Idempotency-Key")).toBeTruthy();
    // 写后必观察:runtime 被重读。
    await until(() =>
      callsTo(managerPath("/api/v1/apps/app-1/runtime")).filter((c) => c.init.method === "GET").length >= 2,
    "runtime re-read after start");
    (root.querySelector('[data-testid="apps-actions-stop"]') as HTMLButtonElement).click();
    await until(() =>
      callsTo(managerPath("/api/v1/apps/app-1/stop")).some((c) => c.init.method === "POST"),
    "stop POST");
  });

  it("upgrade: strong confirm gates on the exact name; stale anchor renders 409 verbatim and re-reads", async () => {
    const upgradeRoute: Route = (url, method) => {
      if (url === managerPath("/api/v1/apps/app-1/upgrade") && method === "POST") {
        return jsonResponse(409, {
          error: {
            code: "RESOURCE_VERSION_CONFLICT",
            message: "app app-1 changed under the caller: expected entity_version 3, current 4",
          },
        });
      }
      return baseRoute({})(url, method);
    };
    const root = await openDetail(upgradeRoute);
    // 预览半边:范围注记在屏(拉新镜像按 compose 现状,数据目录不动,不承诺回滚)。
    expect(root.querySelector('[data-testid="apps-upgrade-scope"]')?.textContent)
      .toBe(en["apps.upgrade.scope"]);

    (root.querySelector('[data-testid="apps-actions-upgrade"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-input"]') !== null, "strong dialog");
    const input = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    const ok = document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement;
    expect(ok.disabled).toBe(true);
    input.value = "alpha"; // wrong case — the gate stays shut
    input.dispatchEvent(new Event("input"));
    expect(ok.disabled).toBe(true);
    input.value = "Alpha";
    input.dispatchEvent(new Event("input"));
    expect(ok.disabled).toBe(false);
    ok.click();

    await until(() =>
      callsTo(managerPath("/api/v1/apps/app-1/upgrade")).some((c) => c.init.method === "POST"),
    "upgrade POST");
    const up = callsTo(managerPath("/api/v1/apps/app-1/upgrade")).find((c) => c.init.method === "POST");
    expect(headerOf(up!, IF_MATCH_HEADER_NAME)).toBe("3");
    expect(bodyOf(up!)).toEqual({ confirmUpgrade: true });

    // 拒绝逐字 + 重读(拿当前事实,绝不盲重试):恰一次 POST。
    await until(() => root.querySelector('[data-testid="apps-submit-error"]') !== null, "upgrade refusal");
    expect(root.querySelector('[data-testid="apps-submit-error"]')?.textContent).toBe(
      "Refused: RESOURCE_VERSION_CONFLICT — app app-1 changed under the caller: expected entity_version 3, current 4",
    );
    expect(callsTo(managerPath("/api/v1/apps/app-1/upgrade")).filter((c) => c.init.method === "POST").length).toBe(1);
    await until(() =>
      callsTo(managerPath("/api/v1/apps/app-1/runtime")).filter((c) => c.init.method === "GET").length >= 2,
    "runtime re-read after refusal");
  });

  it("uninstall: strong confirm → DELETE with If-Match; the re-read brings delete-data in", async () => {
    const route: Route = (url, method) => {
      if (url === managerPath("/api/v1/apps/app-1") && method === "DELETE") {
        return jsonResponse(200, { ...RECORD, status: "Uninstalled", entityVersion: 4 });
      }
      return baseRoute({})(url, method);
    };
    const root = await openDetail(route);
    (root.querySelector('[data-testid="apps-actions-uninstall"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-input"]') !== null, "strong dialog");
    const input = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    input.value = "Alpha";
    input.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();

    await until(() =>
      callsTo(managerPath("/api/v1/apps/app-1")).some((c) => c.init.method === "DELETE"),
    "uninstall DELETE");
    const del = callsTo(managerPath("/api/v1/apps/app-1")).find((c) => c.init.method === "DELETE");
    expect(headerOf(del!, IF_MATCH_HEADER_NAME)).toBe("3");
    expect(del!.init.body).toBeUndefined();
    // The re-read (still the Active record per the static route) keeps the
    // detail coherent; the Uninstalled shape is covered by the next test.
    await until(() =>
      callsTo(managerPath("/api/v1/apps/app-1")).filter((c) => c.init.method === "GET").length >= 2,
    "record re-read after uninstall");
  });

  it("delete-data: offered only for an Uninstalled record with data retained; strong confirm posts the explicit boolean", async () => {
    const route: Route = (url, method) => {
      if (url === managerPath("/api/v1/apps/app-1") && method === "GET") {
        return jsonResponse(200, { ...RECORD, status: "Uninstalled", entityVersion: 4 });
      }
      if (url === managerPath("/api/v1/apps/app-1/data/delete") && method === "POST") {
        return jsonResponse(200, {
          ...RECORD, status: "Uninstalled", entityVersion: 5, dataDestroyed: true,
        });
      }
      if (url === managerPath("/api/v1/apps/app-1/runtime") && method === "GET") {
        return jsonResponse(200, { ...RUNTIME, services: [] });
      }
      return baseRoute({ list: { apps: [LIST.apps[0]] } })(url, method);
    };
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      route(String(input), (init?.method ?? "GET")));
    const root = el();
    document.body.append(root);
    renderAppsView(root);
    await until(() => root.querySelectorAll('[data-testid="app-row"]').length === 1, "rows");
    (root.querySelector('[data-testid="app-row"][data-app-uid="app-1"]') as HTMLElement).click();
    await until(() => root.querySelector('[data-testid="apps-actions-delete-data"]') !== null, "delete-data control");
    // Active-only controls are gone.
    expect(root.querySelector('[data-testid="apps-actions-start"]')).toBeNull();
    expect(root.querySelector('[data-testid="apps-actions-upgrade"]')).toBeNull();

    (root.querySelector('[data-testid="apps-actions-delete-data"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-input"]') !== null, "strong dialog");
    const input = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    input.value = "Alpha";
    input.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();

    await until(() =>
      callsTo(managerPath("/api/v1/apps/app-1/data/delete")).some((c) => c.init.method === "POST"),
    "delete POST");
    const del = callsTo(managerPath("/api/v1/apps/app-1/data/delete")).find((c) => c.init.method === "POST");
    expect(headerOf(del!, IF_MATCH_HEADER_NAME)).toBe("4");
    expect(bodyOf(del!)).toEqual({ confirmDataLoss: true });
  });

  it("a destroyed record renders the fact note and no delete control", async () => {
    const route: Route = (url, method) => {
      if (url === managerPath("/api/v1/apps/app-1") && method === "GET") {
        return jsonResponse(200, { ...RECORD, status: "Uninstalled", entityVersion: 5, dataDestroyed: true });
      }
      if (url === managerPath("/api/v1/apps/app-1/runtime") && method === "GET") {
        return jsonResponse(200, { ...RUNTIME, services: [] });
      }
      return baseRoute({ list: { apps: [LIST.apps[0]] } })(url, method);
    };
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      route(String(input), (init?.method ?? "GET")));
    const root = el();
    document.body.append(root);
    renderAppsView(root);
    await until(() => root.querySelectorAll('[data-testid="app-row"]').length === 1, "rows");
    (root.querySelector('[data-testid="app-row"][data-app-uid="app-1"]') as HTMLElement).click();
    await until(() => root.querySelector('[data-testid="apps-data-destroyed"]') !== null, "destroyed note");
    expect(root.querySelector('[data-testid="apps-data-destroyed"]')?.textContent)
      .toBe(en["apps.deleteData.destroyed"]);
    expect(root.querySelector('[data-testid="apps-actions-delete-data"]')).toBeNull();
  });

  it("Official apps render the scope note instead of generic controls (§7)", async () => {
    const route: Route = (url, method) => {
      if (url === managerPath("/api/v1/apps/app-1") && method === "GET") {
        return jsonResponse(200, { ...RECORD, kind: "Official" });
      }
      return baseRoute({})(url, method);
    };
    const root = await openDetail(route, "apps-official-scope");
    await until(() => root.querySelector('[data-testid="apps-official-scope"]') !== null, "official scope");
    expect(root.querySelector('[data-testid="apps-official-scope"]')?.textContent)
      .toBe(en["apps.official.scope"]);
    expect(root.querySelector('[data-testid="apps-actions-start"]')).toBeNull();
    expect(root.querySelector('[data-testid="apps-actions-upgrade"]')).toBeNull();
    expect(root.querySelector('[data-testid="apps-actions-uninstall"]')).toBeNull();
    expect(root.querySelector('[data-testid="apps-logs-panel"]')).toBeNull();
  });
});

describe("apps view official install section (naslo-27se)", () => {
  const OFFICIAL_INSTALL_RESPONSE = {
    app: { uid: "app-of1", name: "Jellyfin", kind: "Official", status: "Active",
      entityVersion: 1, dataDestroyed: false,
      createdAt: RECORD.createdAt, updatedAt: RECORD.updatedAt },
    instance: { appInstanceUid: "app-of1", baseUrl: "http://127.0.0.1:8096",
      backendVersion: "12.1.0", supportedContract: "jellyfin-12.1" },
  };

  function renderList(route: Route): HTMLElement {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      route(String(input), (init?.method ?? "GET")));
    const root = el();
    document.body.append(root);
    renderAppsView(root);
    return root;
  }

  it("renders ONE unified card per integration: install + connect in the same card (naslo-<apps-merge>)", async () => {
    const root = renderList(baseRoute({}));
    await until(() => root.querySelector('[data-testid="apps-official"]') !== null, "official section");
    expect(root.querySelector('[data-testid="apps-official-install-scope"]')?.textContent)
      .toBe(en["apps.official.install.scope"]);
    // 两个集成各一张卡;每卡一个主操作(安装)+ 一个次要文字动作(连接);
    // 不再有独立的「Official integrations 安装区 + 连接区」两套界面。
    expect(root.querySelector('[data-testid="apps-official-connect"]')).toBeNull();
    for (const kind of ["jellyfin", "immich"] as const) {
      const card = root.querySelector(`[data-testid="apps-official-${kind}-card"]`)!;
      const installBtn = card.querySelector(`[data-testid="apps-official-${kind}-install-open"]`)!;
      const connectBtn = card.querySelector(`[data-testid="apps-official-connect-${kind}-open"]`)!;
      expect(installBtn.classList.contains("settings-action-primary")).toBe(true);
      // 成熟层级:次要动作不是等权按钮(文字动作)。
      expect(connectBtn.classList.contains("settings-action-secondary")).toBe(true);
    }
    // ONLYOFFICE Document Server 同卡结构在场(整合时的回归已修)。
    expect(root.querySelector('[data-testid="apps-official-connect-onlyoffice-card"]')).not.toBeNull();
    expect(root.querySelector('[data-testid="apps-official-connect-onlyoffice-open"]')).not.toBeNull();
    // 安装弹窗带默认名称/端口。
    await openInstallDialog("jellyfin");
    expect(dialogInput("apps-official-jellyfin-name").value).toBe(en["apps.official.jellyfin.defaultName"]);
    expect(dialogInput("apps-official-jellyfin-port").value).toBe("8096");
    await closeDialogViaCancel();
    await openInstallDialog("immich");
    expect(dialogInput("apps-official-immich-port").value).toBe("2283");
    await closeDialogViaCancel();
  });

  it("installs over the dedicated admin route and re-reads the list (写后必观察)", async () => {
    const route: Route = (url, method) => {
      if (url === managerPath("/api/v1/apps/official/jellyfin/install") && method === "POST") {
        return jsonResponse(201, OFFICIAL_INSTALL_RESPONSE);
      }
      return baseRoute({})(url, method);
    };
    const root = renderList(route);
    await until(() => root.querySelector('[data-testid="apps-official-jellyfin-install-open"]') !== null, "install opener");
    await openInstallDialog("jellyfin");
    dialogInput("apps-official-jellyfin-name").value = "Media";
    (document.querySelector('[data-testid="apps-official-jellyfin-install"]') as HTMLButtonElement).click();
    await until(() =>
      callsTo(managerPath("/api/v1/apps/official/jellyfin/install")).some((c) => c.init.method === "POST"),
    "install POST");
    const post = callsTo(managerPath("/api/v1/apps/official/jellyfin/install")).find((c) => c.init.method === "POST");
    expect(JSON.parse(String(post!.init.body))).toEqual({ name: "Media", hostPort: 8096 });
    expect(headerOf(post!, CSRF_HEADER_NAME)).toBe("csrf-abc-123");
    expect(headerOf(post!, "Idempotency-Key")).toBeTruthy();
    // 写后必观察:列表被重读;成功关窗。
    await until(() =>
      callsTo(managerPath("/api/v1/apps")).filter((c) => c.init.method === "GET").length >= 2,
    "list re-read after install");
    await until(() => document.querySelector('[data-testid="formdialog-dialog"]') === null, "dialog closed");
  });

  it("shows the installed note when an Active Official app with that name is present", async () => {
    const list = {
      apps: [
        ...LIST.apps,
        { uid: "app-of1", name: "Jellyfin", kind: "Official", status: "Active",
          createdAt: RECORD.createdAt, updatedAt: RECORD.updatedAt },
      ],
    };
    const root = renderList(baseRoute({ list }));
    // 注记随列表读入就地显形(初始渲染时列表还空着——等到它不隐藏)。
    await until(() => {
      const n = root.querySelector('[data-testid="apps-official-jellyfin-installed"]') as HTMLElement | null;
      return n !== null && n.hidden === false;
    }, "installed note visible");
    const note = root.querySelector('[data-testid="apps-official-jellyfin-installed"]') as HTMLElement;
    expect(note.textContent).toBe(en["apps.official.installed"]);
    // 另一个集成的卡不受影响(名字不匹配即注记保持隐藏——不渲染假事实)。
    const other = root.querySelector('[data-testid="apps-official-immich-installed"]') as HTMLElement;
    expect(other.hidden).toBe(true);
  });

  it("renders the typed install refusal verbatim (occupied name / start failure)", async () => {
    const route: Route = (url, method) => {
      if (url === managerPath("/api/v1/apps/official/immich/install") && method === "POST") {
        return jsonResponse(409, {
          error: {
            code: "ALREADY_EXISTS",
            message: "apps: an Active Official app named \"Immich\" exists but belongs to the other integration; the immich install verb refuses to adopt it",
          },
        });
      }
      return baseRoute({})(url, method);
    };
    const root = renderList(route);
    await until(() => root.querySelector('[data-testid="apps-official-immich-install-open"]') !== null, "install opener");
    await openInstallDialog("immich");
    (document.querySelector('[data-testid="apps-official-immich-install"]') as HTMLButtonElement).click();
    // 拒绝逐字呈现在弹窗内(UIP),弹窗保持打开、可改可重试。
    await until(() => document.querySelector('[data-testid="formdialog-error"]') !== null, "install refusal in dialog");
    expect(document.querySelector('[data-testid="formdialog-error"]')?.textContent).toBe(
      "Refused: ALREADY_EXISTS — apps: an Active Official app named \"Immich\" exists but belongs to the other integration; the immich install verb refuses to adopt it",
    );
    expect(document.querySelector('[data-testid="formdialog-dialog"]')).not.toBeNull();
    await closeDialogViaCancel();
  });
});

describe("apps view official mount picker (naslo-l52m ①)", () => {
  const ROOTS = {
    roots: [
      { uid: "spc-1", name: "Media space", path: "/nas/media/", provider: "local",
        status: "Managed", availability: "online", createdAt: RECORD.createdAt },
    ],
  };
  const FOLDERS = {
    folders: [
      { uid: "shf-movies", rootUid: "spc-1", name: "Movies", path: "movies/",
        readOnly: false, protocolHidden: false, uiHidden: false, entityVersion: 1,
        createdAt: RECORD.createdAt, updatedAt: RECORD.updatedAt },
      { uid: "shf-shows", rootUid: "spc-1", name: "Shows", path: "tv/shows",
        readOnly: false, protocolHidden: false, uiHidden: false, entityVersion: 1,
        createdAt: RECORD.createdAt, updatedAt: RECORD.updatedAt },
    ],
  };
  const INSTALL_RESPONSE = {
    app: { uid: "app-of1", name: "Jellyfin", kind: "Official", status: "Active",
      entityVersion: 1, dataDestroyed: false,
      createdAt: RECORD.createdAt, updatedAt: RECORD.updatedAt },
    instance: { appInstanceUid: "app-of1", baseUrl: "http://127.0.0.1:8096",
      backendVersion: "12.1.0", supportedContract: "jellyfin-12.1" },
  };

  function mountRoute(overrides: { roots?: unknown; folders?: unknown } = {}): Route {
    return (url, method) => {
      if (url === "/api/v1/roots" && method === "GET") {
        return jsonResponse(200, overrides.roots ?? ROOTS);
      }
      if (url === "/api/v1/roots/spc-1/folders" && method === "GET") {
        return jsonResponse(200, overrides.folders ?? FOLDERS);
      }
      if (url === managerPath("/api/v1/apps/official/jellyfin/install") && method === "POST") {
        return jsonResponse(201, INSTALL_RESPONSE);
      }
      return baseRoute({})(url, method);
    };
  }

  function renderList(route: Route): HTMLElement {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      route(String(input), (init?.method ?? "GET")));
    const root = el();
    document.body.append(root);
    renderAppsView(root);
    return root;
  }

  it("lists every shared folder with its DERIVED host path, nothing pre-ticked", async () => {
    renderList(mountRoute());
    await until(() => document.querySelector('[data-testid="apps-official-jellyfin-install-open"]') !== null, "opener");
    await openInstallDialog("jellyfin");
    const box = `[data-testid="apps-official-jellyfin-mounts-spc-1_shf-movies"]`;
    await until(() => document.querySelector(box) !== null, "picker candidate");
    const movies = document.querySelector(box) as HTMLInputElement;
    const shows = document.querySelector('[data-testid="apps-official-jellyfin-mounts-spc-1_shf-shows"]') as HTMLInputElement;
    // 什么都不预选:操作者的勾选才是唯一提交子集。
    expect(movies.checked).toBe(false);
    expect(shows.checked).toBe(false);
    // 宿主路径在客户端派生(root.path + folder.path)并显示——操作者看见的
    // 就是将被挂载的东西。
    expect(document.querySelector('[data-testid="apps-official-jellyfin-mounts-host-spc-1_shf-movies"]')?.textContent)
      .toBe("/nas/media/movies");
    expect(document.querySelector('[data-testid="apps-official-jellyfin-mounts-host-spc-1_shf-shows"]')?.textContent)
      .toBe("/nas/media/tv/shows");
    expect(document.querySelector('[data-testid="apps-official-jellyfin-mounts-count"]')?.textContent)
      .toBe(en["apps.official.mounts.none"]);
    // 行标签是产品数据(空间名 / 目录名),原样呈现。
    expect(document.querySelector('[data-testid="apps-official-jellyfin-mounts-row-spc-1_shf-movies"]')?.textContent)
      .toContain("Media space / Movies");
  });

  it("the operator's ticks are the submitted subset", async () => {
    renderList(mountRoute());
    await until(() => document.querySelector('[data-testid="apps-official-jellyfin-install-open"]') !== null, "opener");
    await openInstallDialog("jellyfin");
    await until(() =>
      document.querySelector('[data-testid="apps-official-jellyfin-mounts-spc-1_shf-shows"]') !== null, "picker candidate");
    (document.querySelector('[data-testid="apps-official-jellyfin-mounts-spc-1_shf-shows"]') as HTMLInputElement).click();
    expect(document.querySelector('[data-testid="apps-official-jellyfin-mounts-count"]')?.textContent)
      .toBe(en["apps.official.mounts.selected"].replace("{count}", "1"));
    (document.querySelector('[data-testid="apps-official-jellyfin-install"]') as HTMLButtonElement).click();
    await until(() =>
      callsTo(managerPath("/api/v1/apps/official/jellyfin/install")).some((c) => c.init.method === "POST"),
    "install POST");
    const post = callsTo(managerPath("/api/v1/apps/official/jellyfin/install")).find((c) => c.init.method === "POST");
    expect(post).toBeDefined();
    expect(bodyOf(post!)).toEqual({
      name: "Jellyfin",
      hostPort: 8096,
      mediaMounts: [{ sharedFolderId: "shf-shows", hostPath: "/nas/media/tv/shows" }],
    });
  });

  it("an empty selection keeps the v1 wire (the field is omitted, not an empty array)", async () => {
    renderList(mountRoute());
    await until(() => document.querySelector('[data-testid="apps-official-jellyfin-install-open"]') !== null, "opener");
    await openInstallDialog("jellyfin");
    // 候选铺开但什么都没勾:提交体与 v1 逐字节相同。
    await until(() =>
      document.querySelector('[data-testid="apps-official-jellyfin-mounts-spc-1_shf-movies"]') !== null, "picker candidate");
    (document.querySelector('[data-testid="apps-official-jellyfin-install"]') as HTMLButtonElement).click();
    await until(() =>
      callsTo(managerPath("/api/v1/apps/official/jellyfin/install")).some((c) => c.init.method === "POST"),
    "install POST (no ticks)");
    const post = callsTo(managerPath("/api/v1/apps/official/jellyfin/install")).find((c) => c.init.method === "POST");
    expect(post).toBeDefined();
    expect(bodyOf(post!)).toEqual({ name: "Jellyfin", hostPort: 8096 });
  });

  it("renders a typed refusal in place when the folder facts cannot be read", async () => {
    const brokenFolders: Route = (url, method) => {
      if (url === "/api/v1/roots/spc-1/folders" && method === "GET") {
        return jsonResponse(404, { error: { code: "NOT_FOUND", message: "no such space" } });
      }
      return mountRoute()(url, method);
    };
    renderList(brokenFolders);
    await until(() => document.querySelector('[data-testid="apps-official-jellyfin-install-open"]') !== null, "opener");
    await openInstallDialog("jellyfin");
    // folders 读失败 → 弹窗内就地呈现 typed 拒绝,不用空集伪装"没有可选目录"。
    await until(() =>
      document.querySelector('[data-testid="apps-official-jellyfin-mounts-error"]') !== null, "picker refusal");
    expect(document.querySelector('[data-testid="apps-official-jellyfin-mounts-error"]')?.textContent)
      .toContain("NOT_FOUND");
    await closeDialogViaCancel();
  });
});

describe("apps view official lifecycle controls (naslo-z7qd)", () => {
  const OFFICIAL_RECORD = { ...RECORD, kind: "Official", name: "Jellyfin" };
  const OFFICIAL_LIST = {
    apps: [{ uid: "app-1", name: "Jellyfin", kind: "Official", status: "Active",
      createdAt: RECORD.createdAt, updatedAt: RECORD.updatedAt }],
  };
  const OFFICIAL_RUNTIME = {
    command: "up",
    uid: "app-1",
    services: [
      { service: "jellyfin", container: "nas-app-1-jellyfin-1", image: "jellyfin/jellyfin:12.1",
        state: "running", health: "", exitCode: 0 },
    ],
    redriven: 0,
    adjudicated: false,
    parked: false,
  };
  // 只读观察的 ps 读回(naslo-sqfed):command=ps,引擎读回逐字。
  const OFFICIAL_PS_RUNNING = { ...OFFICIAL_RUNTIME, command: "ps" };
  const OFFICIAL_PS_STOPPED = { command: "ps", uid: "app-1", services: [],
    redriven: 0, adjudicated: false, parked: false };

  async function openOfficialDetail(route: Route, waitTestid = "apps-official-runtime-state"): Promise<HTMLElement> {
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      route(String(input), (init?.method ?? "GET")));
    const root = el();
    document.body.append(root);
    renderAppsView(root);
    await until(() => root.querySelectorAll('[data-testid="app-row"]').length === 1, "rows");
    (root.querySelector('[data-testid="app-row"][data-app-uid="app-1"]') as HTMLElement).click();
    await until(() => root.querySelector('[data-testid="apps-official-scope"]') !== null, "official scope");
    await until(() => root.querySelector(`[data-testid="${waitTestid}"]`) !== null, waitTestid);
    return root;
  }

  function officialRoute(overrides: {
    record?: unknown;
    runtime?: Response;
    observe?: Response;
  } = {}): Route {
    return (url, method) => {
      if (url === managerPath("/api/v1/apps") && method === "GET") return jsonResponse(200, OFFICIAL_LIST);
      if (url === managerPath("/api/v1/apps/app-1") && method === "GET") {
        return jsonResponse(200, overrides.record ?? OFFICIAL_RECORD);
      }
      if (url === managerPath("/api/v1/apps/official/app-1/runtime") && method === "GET") {
        return overrides.observe ?? jsonResponse(200, OFFICIAL_PS_RUNNING);
      }
      if (url === managerPath("/api/v1/apps/official/app-1/start") && method === "POST") {
        return overrides.runtime ?? jsonResponse(200, OFFICIAL_RUNTIME);
      }
      if (url === managerPath("/api/v1/apps/official/app-1/stop") && method === "POST") {
        return overrides.runtime ?? jsonResponse(200, { ...OFFICIAL_RUNTIME, command: "down", services: [] });
      }
      if (url === managerPath("/api/v1/apps/official/app-1/upgrade") && method === "POST") {
        return jsonResponse(200, { app: { ...OFFICIAL_RECORD, entityVersion: 4 }, runtime: OFFICIAL_RUNTIME });
      }
      if (url === managerPath("/api/v1/apps/official/app-1") && method === "DELETE") {
        return jsonResponse(200, { ...OFFICIAL_RECORD, status: "Uninstalled", entityVersion: 4 });
      }
      if (url === managerPath("/api/v1/apps/official/app-1/data/delete") && method === "POST") {
        return jsonResponse(200, { ...OFFICIAL_RECORD, status: "Uninstalled", dataDestroyed: true, entityVersion: 5 });
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route for ${method} ${url}` } });
    };
  }

  it("renders the official verbs instead of the generic ones (no fake buttons, no logs panel)", async () => {
    const root = await openOfficialDetail(officialRoute());
    for (const id of ["apps-official-actions-start", "apps-official-actions-stop",
      "apps-official-actions-upgrade", "apps-official-actions-uninstall"]) {
      expect(root.querySelector(`[data-testid="${id}"]`)).not.toBeNull();
    }
    // 通用 verbs 对 Official 是 typed NOT_IMPLEMENTED,不渲染它们的按钮。
    for (const id of ["apps-actions-start", "apps-actions-upgrade", "apps-actions-uninstall",
      "apps-actions-delete-data"]) {
      expect(root.querySelector(`[data-testid="${id}"]`)).toBeNull();
    }
    expect(root.querySelector('[data-testid="apps-logs-panel"]')).toBeNull();
    expect(root.querySelector('[data-testid="apps-official-upgrade-port"]')).not.toBeNull();
  });

  it("observes the official runtime when an Active detail opens (naslo-sqfed session read face)", async () => {
    const root = await openOfficialDetail(officialRoute());
    await until(() =>
      callsTo(managerPath("/api/v1/apps/official/app-1/runtime")).some((c) => (c.init.method ?? "GET") === "GET"),
    "observe GET on open");
    // 运行状态行三值如实:ps 读回有 running 服务 = 运行中(呈现词汇,
    // 判断只来自读回事实)。
    const state = root.querySelector('[data-testid="apps-official-runtime-state"]');
    expect(state?.getAttribute("data-state")).toBe("running");
    expect(state?.textContent).toBe(en["apps.official.runtime.state.running"]);
    // 观察回执逐字(command=ps + settle 事实 + services 表)。
    expect(root.querySelector('[data-testid="apps-official-runtime-command"]')?.textContent).toContain("ps");
    const row = root.querySelector('[data-testid="app-service-row"][data-service="jellyfin"]');
    expect(row?.querySelector('[data-testid="app-service-state"]')?.textContent).toBe("running");
  });

  it("renders the honest stopped word from an empty ps read-back (no compose project)", async () => {
    const root = await openOfficialDetail(officialRoute({
      observe: jsonResponse(200, OFFICIAL_PS_STOPPED),
    }));
    const state = root.querySelector('[data-testid="apps-official-runtime-state"]');
    expect(state?.getAttribute("data-state")).toBe("stopped");
    expect(state?.textContent).toBe(en["apps.official.runtime.state.stopped"]);
    expect(root.querySelector('[data-testid="apps-official-runtime-empty"]')?.textContent)
      .toBe(en["apps.runtime.empty"]);
  });

  it("renders the observe refusal verbatim and the state line falls to unknown (never folded)", async () => {
    const root = await openOfficialDetail(officialRoute({
      observe: jsonResponse(503, {
        error: { code: "OPERATION_UNCERTAIN", message: "apps: the runtime leg settled unprovable (compose ps)" },
      }),
    }));
    expect(root.querySelector('[data-testid="apps-official-runtime-error"]')?.textContent)
      .toBe("Refused: OPERATION_UNCERTAIN — apps: the runtime leg settled unprovable (compose ps)");
    const state = root.querySelector('[data-testid="apps-official-runtime-state"]');
    expect(state?.getAttribute("data-state")).toBe("unknown");
    expect(state?.textContent).toBe(en["apps.official.runtime.state.unknown"]);
  });

  it("an Uninstalled official record never asks the observe face (honest absence)", async () => {
    const root = await openOfficialDetail(officialRoute({
      record: { ...OFFICIAL_RECORD, status: "Uninstalled", entityVersion: 4 },
    }), "apps-official-runtime-none");
    expect(callsTo(managerPath("/api/v1/apps/official/app-1/runtime")).length).toBe(0);
    expect(root.querySelector('[data-testid="apps-official-runtime-none"]')?.textContent)
      .toBe(en["apps.official.runtime.none"]);
    const state = root.querySelector('[data-testid="apps-official-runtime-state"]');
    expect(state?.getAttribute("data-state")).toBe("unknown");
  });

  it("the refresh button re-reads the observation (pure read, no side effects)", async () => {
    const root = await openOfficialDetail(officialRoute());
    const before = callsTo(managerPath("/api/v1/apps/official/app-1/runtime")).length;
    expect(before).toBeGreaterThanOrEqual(1);
    (root.querySelector('[data-testid="apps-official-runtime-refresh"]') as HTMLButtonElement).click();
    await until(() =>
      callsTo(managerPath("/api/v1/apps/official/app-1/runtime")).length >= before + 1,
    "observe re-read");
    // 刷新是 GET,无方法伪装(POST 计数为零——不跑动词)。
    expect(callsTo(managerPath("/api/v1/apps/official/app-1/runtime")).filter((c) => c.init.method === "POST").length).toBe(0);
  });

  it("start/stop POST to the dedicated routes and render the engine read-back", async () => {
    const root = await openOfficialDetail(officialRoute());
    (root.querySelector('[data-testid="apps-official-actions-start"]') as HTMLButtonElement).click();
    await until(() =>
      callsTo(managerPath("/api/v1/apps/official/app-1/start")).some((c) => c.init.method === "POST"),
    "start POST");
    await until(() =>
      root.querySelector('[data-testid="apps-official-runtime-command"]')?.textContent?.includes("up") === true, "official observation");
    expect(root.querySelector('[data-testid="apps-official-runtime-command"]')?.textContent).toContain("up");
    const row = root.querySelector('[data-testid="app-service-row"][data-service="jellyfin"]');
    expect(row?.querySelector('[data-testid="app-service-state"]')?.textContent).toBe("running");
    expect(row?.querySelector('[data-testid="app-service-health"]')?.textContent).toBe("");

    (root.querySelector('[data-testid="apps-official-actions-stop"]') as HTMLButtonElement).click();
    await until(() =>
      callsTo(managerPath("/api/v1/apps/official/app-1/stop")).some((c) => c.init.method === "POST"),
    "stop POST");
    await until(() =>
      root.querySelector('[data-testid="apps-official-runtime-empty"]') !== null, "stopped observation");
  });

  it("pre-fills the upgrade port from the compose projection (a re-declaration states the current port)", async () => {
    const withCompose: Route = (url, method) => {
      if (url === managerPath("/api/v1/apps/app-1/compose") && method === "GET") {
        return jsonResponse(200, {
          uid: "app-1",
          services: [{ name: "jellyfin", ports: [{ published: "8096", target: 8096 }] }],
        });
      }
      return officialRoute()(url, method);
    };
    const root = await openOfficialDetail(withCompose);
    await until(() =>
      (root.querySelector('[data-testid="apps-official-upgrade-port"]') as HTMLInputElement | null)?.value === "8096",
    "pre-filled port");
    expect((root.querySelector('[data-testid="apps-official-upgrade-port"]') as HTMLInputElement).value).toBe("8096");
  });

  it("uninstall: strong confirm → DELETE with If-Match on the official route", async () => {
    const root = await openOfficialDetail(officialRoute());
    (root.querySelector('[data-testid="apps-official-actions-uninstall"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-input"]') !== null, "strong dialog");
    const input = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    input.value = "Jellyfin";
    input.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() =>
      callsTo(managerPath("/api/v1/apps/official/app-1")).some((c) => c.init.method === "DELETE"),
    "uninstall DELETE");
    const del = callsTo(managerPath("/api/v1/apps/official/app-1")).find((c) => c.init.method === "DELETE");
    expect(headerOf(del!, IF_MATCH_HEADER_NAME)).toBe("3");
    expect(del!.init.body).toBeUndefined();
  });

  it("uninstall: transport failure (fetch reject) renders the INTERNAL refusal and still re-reads (naslo-adro6)", async () => {
    // The DELETE may have reached the server while the response is lost —
    // fetch rejects with a TypeError (NOT an ApiError). The submit must
    // never "throw and pretend nothing happened": the refusal renders
    // under the stable INTERNAL shape and the detail re-read runs after
    // the failed verb (写后必观察 — the outcome is unverifiable, the
    // re-read is the observation).
    const route = officialRoute();
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? "GET";
      if (url === managerPath("/api/v1/apps/official/app-1") && method === "DELETE") {
        throw new TypeError("Failed to fetch");
      }
      return route(url, method);
    });
    const root = el();
    document.body.append(root);
    renderAppsView(root);
    await until(() => root.querySelectorAll('[data-testid="app-row"]').length === 1, "rows");
    (root.querySelector('[data-testid="app-row"][data-app-uid="app-1"]') as HTMLElement).click();
    await until(() => root.querySelector('[data-testid="apps-official-scope"]') !== null, "official scope");
    (root.querySelector('[data-testid="apps-official-actions-uninstall"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-input"]') !== null, "strong dialog");
    const input = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    input.value = "Jellyfin";
    input.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    const delPath = managerPath("/api/v1/apps/official/app-1");
    await until(() => callsTo(delPath).some((c) => c.init.method === "DELETE"), "uninstall DELETE attempt");
    // 拒绝就地呈现(传输失败折叠为稳定 INTERNAL 形状,逐字携带 TypeError)。
    await until(() => root.querySelector('[data-testid="apps-submit-error"]') !== null, "transport refusal");
    expect(root.querySelector('[data-testid="apps-submit-error"]')?.textContent)
      .toBe("Refused: INTERNAL — TypeError: Failed to fetch");
    // 写后必观察:失败的动词之后仍重读详情(GET 顺序在 DELETE 之后)。
    const all = calls();
    const delIdx = all.findIndex((c) => c.url === delPath && c.init.method === "DELETE");
    const rereadIdx = all.findIndex((c, i) =>
      i > delIdx && c.url === managerPath("/api/v1/apps/app-1") && (c.init.method ?? "GET") === "GET");
    expect(delIdx).toBeGreaterThanOrEqual(0);
    expect(rereadIdx).toBeGreaterThan(delIdx);
    // 没有假成功:记录仍是服务器重读带回的 Active 事实。
    expect(root.querySelector('[data-testid="app-name"]')?.textContent).toContain("Jellyfin");
  });

  it("upgrade: strong confirm → POST with If-Match + the re-declared port and the rollback confirmation", async () => {
    const root = await openOfficialDetail(officialRoute());
    const port = root.querySelector('[data-testid="apps-official-upgrade-port"]') as HTMLInputElement;
    port.value = "8097";
    port.dispatchEvent(new Event("input"));
    (root.querySelector('[data-testid="apps-official-actions-upgrade"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-input"]') !== null, "strong dialog");
    const input = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    input.value = "Jellyfin";
    input.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() =>
      callsTo(managerPath("/api/v1/apps/official/app-1/upgrade")).some((c) => c.init.method === "POST"),
    "upgrade POST");
    const up = callsTo(managerPath("/api/v1/apps/official/app-1/upgrade")).find((c) => c.init.method === "POST");
    expect(headerOf(up!, IF_MATCH_HEADER_NAME)).toBe("3");
    expect(bodyOf(up!)).toEqual({ hostPort: 8097, acceptNoRollbackGuarantee: true });
  });

  it("delete-data is offered only for an Uninstalled official record, behind the strong confirm", async () => {
    const root = await openOfficialDetail(officialRoute({
      record: { ...OFFICIAL_RECORD, status: "Uninstalled", entityVersion: 4 },
    }));
    expect(root.querySelector('[data-testid="apps-official-actions-start"]')).toBeNull();
    const del = root.querySelector('[data-testid="apps-official-actions-delete-data"]') as HTMLButtonElement;
    expect(del).not.toBeNull();
    del.click();
    await until(() => document.querySelector('[data-testid="confirm-input"]') !== null, "strong dialog");
    const input = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    input.value = "Jellyfin";
    input.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() =>
      callsTo(managerPath("/api/v1/apps/official/app-1/data/delete")).some((c) => c.init.method === "POST"),
    "delete-data POST");
    const post = callsTo(managerPath("/api/v1/apps/official/app-1/data/delete")).find((c) => c.init.method === "POST");
    expect(headerOf(post!, IF_MATCH_HEADER_NAME)).toBe("4");
    expect(bodyOf(post!)).toEqual({ confirmDataLoss: true });
  });
});

describe("apps view takeover controls (naslo-q8s4p)", () => {
  // 未接管 ExternalCompose 的详情:启停/升级按钮诚实缺席(域门会 typed
  // NOT_IMPLEMENTED,不渲染注定被拒的按钮),呈现「接管」动作与范围注记。
  async function openExternalDetail(
    recordOverrides: Record<string, unknown> | (() => Record<string, unknown>),
    postRoute?: Route,
  ): Promise<HTMLElement> {
    const route: Route = (url, method) => {
      if (postRoute) {
        const r = postRoute(url, method);
        if (r.status !== 404) return r;
      }
      if (url === managerPath("/api/v1/apps/app-1") && method === "GET") {
        // recordOverrides 在每次 GET 时取值(taken 翻转后重读即服务接管
        // 后的记录——写后必观察的应答形状)。
        const overrides = typeof recordOverrides === "function" ? recordOverrides() : recordOverrides;
        return jsonResponse(200, { ...RECORD, kind: "ExternalCompose", composeProject: "tunnelproj", ...overrides });
      }
      if (url === managerPath("/api/v1/apps/app-1/runtime") && method === "GET") {
        return jsonResponse(200, RUNTIME);
      }
      return baseRoute({ list: { apps: [
        { uid: "app-1", name: "Alpha", kind: "ExternalCompose", status: "Active",
          createdAt: RECORD.createdAt, updatedAt: RECORD.updatedAt },
      ] } })(url, method);
    };
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      route(String(input), (init?.method ?? "GET")));
    const root = el();
    document.body.append(root);
    renderAppsView(root);
    await until(() => root.querySelectorAll('[data-testid="app-row"]').length === 1, "rows");
    (root.querySelector('[data-testid="app-row"][data-app-uid="app-1"]') as HTMLElement).click();
    await until(() => root.querySelector('[data-testid="app-name"]') !== null, "detail");
    await until(() => root.querySelector('[data-testid="apps-actions-uninstall"]') !== null, "actions");
    return root;
  }

  it("un-taken-over import hides start/stop/upgrade and offers the takeover action", async () => {
    const root = await openExternalDetail({ management: "" });
    expect(root.querySelector('[data-testid="apps-actions-start"]')).toBeNull();
    expect(root.querySelector('[data-testid="apps-actions-stop"]')).toBeNull();
    expect(root.querySelector('[data-testid="apps-actions-upgrade"]')).toBeNull();
    expect(root.querySelector('[data-testid="apps-upgrade-scope"]')).toBeNull();
    expect(root.querySelector('[data-testid="apps-takenover-note"]')).toBeNull();
    // 事实行:原 compose 项目名逐字(只读呈现,不是输入)。
    expect(root.textContent).toContain("composeProject");
    expect(root.textContent).toContain("tunnelproj");
    expect((root.querySelector('[data-testid="apps-actions-takeover"]') as HTMLButtonElement).textContent)
      .toBe(en["apps.takeover.action"]);
    expect(root.querySelector('[data-testid="apps-takeover-scope"]')?.textContent)
      .toBe(en["apps.takeover.scope"]);
  });

  it("takeover: strong confirm → POST takeover with If-Match + {confirmTakeover:true}; the re-read brings the lifecycle buttons in", async () => {
    let taken = false;
    const takeoverRoute: Route = (url, method) => {
      if (url === managerPath("/api/v1/apps/app-1/takeover") && method === "POST") {
        taken = true;
        return jsonResponse(200, { ...RECORD, kind: "ExternalCompose", composeProject: "tunnelproj",
          management: "TakenOver", entityVersion: 4 });
      }
      if (taken) return jsonResponse(404, { error: { code: "NOT_FOUND", message: "handled by the record leg" } });
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route for ${method} ${url}` } });
    };
    const root = await openExternalDetail(() => (taken ? { management: "TakenOver" } : { management: "" }), takeoverRoute);
    (root.querySelector('[data-testid="apps-actions-takeover"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-input"]') !== null, "strong dialog");
    const input = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    input.value = "tunnelproj"; // 不是应用名——强确认的门还关着
    input.dispatchEvent(new Event("input"));
    expect((document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).disabled).toBe(true);
    input.value = "Alpha";
    input.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();

    await until(() =>
      callsTo(managerPath("/api/v1/apps/app-1/takeover")).some((c) => c.init.method === "POST"),
    "takeover POST");
    const post = callsTo(managerPath("/api/v1/apps/app-1/takeover")).find((c) => c.init.method === "POST");
    expect(headerOf(post!, IF_MATCH_HEADER_NAME)).toBe("3");
    expect(bodyOf(post!)).toEqual({ confirmTakeover: true });
    expect(headerOf(post!, CSRF_HEADER_NAME)).toBe("csrf-abc-123");

    // 写后必观察:重读详情,接管事实注记与既有启停/升级按钮就位。
    await until(() => root.querySelector('[data-testid="apps-actions-start"]') !== null, "start button after takeover");
    expect(root.querySelector('[data-testid="apps-actions-stop"]')).not.toBeNull();
    expect(root.querySelector('[data-testid="apps-actions-upgrade"]')).not.toBeNull();
    expect(root.querySelector('[data-testid="apps-actions-takeover"]')).toBeNull();
    expect(root.querySelector('[data-testid="apps-takenover-note"]')?.textContent)
      .toBe(en["apps.takeover.note"].replace("{project}", "tunnelproj"));
  });

  it("a security-posture refusal renders verbatim; the view never answers it for the user", async () => {
    const takeoverRoute: Route = (url, method) => {
      if (url === managerPath("/api/v1/apps/app-1/takeover") && method === "POST") {
        return jsonResponse(428, {
          error: {
            code: "PRECONDITION_REQUIRED",
            message: "the compose declaration uses security-sensitive container settings (privileged capabilities, shared namespaces, host devices, or host control-plane binds); installation is refused until the risk is explicitly accepted",
          },
        });
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route for ${method} ${url}` } });
    };
    const root = await openExternalDetail({ management: "" }, takeoverRoute);
    (root.querySelector('[data-testid="apps-actions-takeover"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-input"]') !== null, "strong dialog");
    const input = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    input.value = "Alpha";
    input.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => root.querySelector('[data-testid="apps-submit-error"]') !== null, "takeover refusal");
    expect(root.querySelector('[data-testid="apps-submit-error"]')?.textContent).toBe(
      "Refused: PRECONDITION_REQUIRED — the compose declaration uses security-sensitive container settings (privileged capabilities, shared namespaces, host devices, or host control-plane binds); installation is refused until the risk is explicitly accepted",
    );
    // 恰一次 POST:拒绝不重试(豁免是用户的显式决定,视图不代答)。
    expect(callsTo(managerPath("/api/v1/apps/app-1/takeover")).filter((c) => c.init.method === "POST").length).toBe(1);
  });

  it("taken-over import reuses the lifecycle buttons with the fact note", async () => {
    const root = await openExternalDetail({ management: "TakenOver" });
    expect(root.querySelector('[data-testid="apps-actions-start"]')).not.toBeNull();
    expect(root.querySelector('[data-testid="apps-actions-stop"]')).not.toBeNull();
    expect(root.querySelector('[data-testid="apps-actions-upgrade"]')).not.toBeNull();
    expect(root.querySelector('[data-testid="apps-actions-takeover"]')).toBeNull();
    expect(root.querySelector('[data-testid="apps-takeover-scope"]')).toBeNull();
    expect(root.querySelector('[data-testid="apps-takenover-note"]')?.textContent)
      .toBe(en["apps.takeover.note"].replace("{project}", "tunnelproj"));
  });
});

describe("apps view compose drift (naslo-qwbcp)", () => {
  const CHANGED_DRIFT = { uid: "app-1", state: "Changed", baseline: "aa11", current: "bb22" };

  function driftRoute(driftResponse: Response, ackResponse?: Response): Route {
    return (url, method) => {
      if (url === managerPath("/api/v1/apps/app-1/compose/acknowledge") && method === "POST") {
        return ackResponse ?? jsonResponse(200, { ...RECORD, entityVersion: 4 });
      }
      return baseRoute({ driftResponse })(url, method);
    };
  }

  async function typeStrongConfirm(name: string): Promise<void> {
    await until(() => document.querySelector('[data-testid="confirm-input"]') !== null, "strong dialog");
    const input = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    input.value = name;
    input.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="formdialog-dialog"]') !== null, "acknowledge dialog");
  }

  it("renders the observation verbatim (three-word state + fingerprints) and offers the acknowledge action only for Changed", async () => {
    const root = await openDetail(driftRoute(jsonResponse(200, CHANGED_DRIFT)), "apps-drift-panel");
    const panel = root.querySelector('[data-testid="apps-drift-panel"]');
    expect(panel?.textContent).toContain(en["apps.drift.stateLabel"]);
    // The state word rides verbatim — never a normalized label.
    expect(panel?.textContent).toContain("Changed");
    expect(panel?.textContent).toContain("aa11");
    expect(panel?.textContent).toContain("bb22");
    expect(root.querySelector('[data-testid="apps-actions-acknowledge"]')?.textContent)
      .toBe(en["apps.drift.acknowledge"]);
    expect(root.querySelector('[data-testid="apps-drift-acknowledge-scope"]')?.textContent)
      .toBe(en["apps.drift.acknowledgeScope"]);
  });

  it("Clean and Missing observations carry no acknowledge action (nothing to accept)", async () => {
    const root = await openDetail(driftRoute(jsonResponse(200, {
      uid: "app-1", state: "Missing", baseline: "aa11",
    })), "apps-drift-panel");
    const panel = root.querySelector('[data-testid="apps-drift-panel"]');
    expect(panel?.textContent).toContain("Missing");
    // Missing answers without a current fingerprint (the file is gone).
    expect(panel?.textContent).not.toContain("bb22");
    expect(root.querySelector('[data-testid="apps-actions-acknowledge"]')).toBeNull();
  });

  it("renders a drift read refusal in place (an app without a compose face, typed NOT_FOUND)", async () => {
    const root = await openDetail(driftRoute(jsonResponse(404, {
      error: { code: "NOT_FOUND", message: "no compose file is recorded for this app" },
    })), "apps-drift-panel");
    expect(root.querySelector('[data-testid="apps-drift-error"]')?.textContent).toBe(
      "Refused: NOT_FOUND — no compose file is recorded for this app",
    );
    expect(root.querySelector('[data-testid="apps-actions-acknowledge"]')).toBeNull();
  });

  it("Official details never ask the drift face (no compose surface, §7 honest absence)", async () => {
    const officialRecord = { ...RECORD, kind: "Official", name: "Jellyfin" };
    const list = { apps: [{ uid: "app-1", name: "Jellyfin", kind: "Official", status: "Active",
      createdAt: RECORD.createdAt, updatedAt: RECORD.updatedAt }] };
    const route: Route = (url, method) => {
      if (url === managerPath("/api/v1/apps/app-1/compose/drift") && method === "GET") {
        throw new Error("Official detail must not observe compose drift");
      }
      if (url === managerPath("/api/v1/apps") && method === "GET") return jsonResponse(200, list);
      if (url === managerPath("/api/v1/apps/app-1") && method === "GET") {
        return jsonResponse(200, officialRecord);
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `no route for ${method} ${url}` } });
    };
    fetchMock.mockImplementation(async (input: unknown, init?: RequestInit) =>
      route(String(input), (init?.method ?? "GET")));
    const root = el();
    document.body.append(root);
    renderAppsView(root);
    await until(() => root.querySelectorAll('[data-testid="app-row"]').length === 1, "rows");
    (root.querySelector('[data-testid="app-row"]') as HTMLElement).click();
    await until(() => root.querySelector('[data-testid="apps-official-scope"]') !== null, "official scope");
    expect(root.querySelector('[data-testid="apps-drift-panel"]')).toBeNull();
  });

  it("acknowledge: strong confirm (exact name) → explicit deviation checkbox → POST with the CAS anchor in the body → re-read", async () => {
    const ackRoute = driftRoute(jsonResponse(200, CHANGED_DRIFT),
      jsonResponse(200, { ...RECORD, entityVersion: 4 }));
    const root = await openDetail(ackRoute, "apps-drift-panel");
    expect(root.querySelector('[data-testid="apps-actions-acknowledge"]')?.textContent)
      .toBe(en["apps.drift.acknowledge"]);

    (root.querySelector('[data-testid="apps-actions-acknowledge"]') as HTMLButtonElement).click();
    await typeStrongConfirm("Alpha");
    // The checkbox dialog opens UNCHECKED — the exemption is never a default.
    const box = document.querySelector('[data-testid="apps-drift-accept-deviations"]') as HTMLInputElement;
    expect(box.checked).toBe(false);
    // Cancel → no POST.
    (document.querySelector('[data-testid="formdialog-cancel"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="formdialog-dialog"]') === null, "dialog closed");
    expect(callsTo(managerPath("/api/v1/apps/app-1/compose/acknowledge")).length).toBe(0);

    // Reopen: strong confirm again, this time submit with the switch ticked.
    (root.querySelector('[data-testid="apps-actions-acknowledge"]') as HTMLButtonElement).click();
    await typeStrongConfirm("Alpha");
    (document.querySelector('[data-testid="apps-drift-accept-deviations"]') as HTMLInputElement).click();
    (document.querySelector('[data-testid="apps-drift-acknowledge-submit"]') as HTMLButtonElement).click();
    await until(() =>
      callsTo(managerPath("/api/v1/apps/app-1/compose/acknowledge")).some((c) => c.init.method === "POST"),
    "acknowledge POST");
    const post = callsTo(managerPath("/api/v1/apps/app-1/compose/acknowledge")).find((c) => c.init.method === "POST");
    // The CAS anchor rides the body (If-Match semantics); the explicit
    // switch rides only when ticked.
    expect(bodyOf(post!)).toEqual({ expectedVersion: 3, acceptSecurityDeviations: true });
    expect(headerOf(post!, IF_MATCH_HEADER_NAME)).toBe("");

    // 写后必观察:详情重读(漂移 GET 再次发生),成功通知发出;提交成功
    // 后弹窗按契约关闭。
    await until(() =>
      callsTo(managerPath("/api/v1/apps/app-1/compose/drift")).filter((c) => c.init.method === "GET").length >= 2,
    "drift re-read after acknowledge");
    await until(() => document.querySelector('[data-testid="formdialog-dialog"]') === null, "dialog closed on success");
    expect(document.querySelector('[data-testid="formdialog-dialog"]')).toBeNull();
  });

  it("acknowledge refusal: the typed word renders in the dialog error slot and the dialog stays open", async () => {
    const ackRoute = driftRoute(jsonResponse(200, CHANGED_DRIFT), jsonResponse(422, {
      error: {
        code: "SCHEMA_INVALID",
        message: 'app compose service "web" declares network_mode "host"; only the default word form is admitted',
        details: { networkMode: "host", service: "web" },
      },
    }));
    const root = await openDetail(ackRoute, "apps-drift-panel");
    (root.querySelector('[data-testid="apps-actions-acknowledge"]') as HTMLButtonElement).click();
    await typeStrongConfirm("Alpha");
    (document.querySelector('[data-testid="apps-drift-acknowledge-submit"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="formdialog-error"]') !== null, "dialog refusal");
    expect(document.querySelector('[data-testid="formdialog-error"]')?.textContent).toBe(
      'Refused: SCHEMA_INVALID — app compose service "web" declares network_mode "host"; only the default word form is admitted',
    );
    // The dialog STAYS open (the operator can cancel; the view never
    // blind-retries) and exactly one POST happened.
    expect(document.querySelector('[data-testid="formdialog-dialog"]')).not.toBeNull();
    expect(callsTo(managerPath("/api/v1/apps/app-1/compose/acknowledge")).filter((c) => c.init.method === "POST").length).toBe(1);
  });
});

describe("apps data mappings panel (naslo-0g55d)", () => {
  const MAPPINGS = {
    uid: "app-1",
    mappings: [{
      uid: "appvol-1", target: "/data", refKind: "Space", refUid: "spc-a",
      refPath: "app/data", createdAt: "2026-11-20T08:00:00Z",
    }],
  };
  const MOUNTS = {
    uid: "app-1",
    mounts: [{
      container: "nas-abc_web-1",
      mounts: [{ type: "bind", source: "/srv/spaces/disk-a/app/data", destination: "/data", rw: false }],
    }],
    check: [{ volumeUid: "appvol-1", target: "/data", mounted: true, observedSource: "/srv/spaces/disk-a/app/data" }],
    unmappedTargets: ["/var/lib/app"],
  };

  function mappingRoute(overrides: {
    mappingsResponse?: Response;
    mountsResponse?: Response;
  }): Route {
    const base = baseRoute({});
    return (url, method) => {
      if (url === managerPath("/api/v1/apps/app-1/volumes") && method === "GET") {
        return overrides.mappingsResponse ?? jsonResponse(200, MAPPINGS);
      }
      if (url === managerPath("/api/v1/apps/app-1/mounts") && method === "GET") {
        return overrides.mountsResponse ?? jsonResponse(200, MOUNTS);
      }
      return base(url, method);
    };
  }

  it("renders mapping rows with the runtime confirmation verdict and the observed host source", async () => {
    const root = await openDetail(mappingRoute({}), "apps-mappings-table");
    const row = root.querySelector('[data-testid="apps-mappings-row"][data-volume-uid="appvol-1"]');
    expect(row).not.toBeNull();
    expect(row?.textContent).toContain("/data");
    expect(row?.textContent).toContain("spc-a");
    expect(row?.textContent).toContain("app/data");
    // The verdict word is the en catalog's; the engine-read host source rides
    // verbatim (dual-source receipt — the client never derives host paths).
    expect(row?.textContent).toContain(en["apps.mappings.mounted"]);
    expect(row?.textContent).toContain("/srv/spaces/disk-a/app/data");
    // Compose-declared mounts without a mapping row are stated, never hidden.
    expect(root.querySelector('[data-testid="apps-mappings-unmapped"]')?.textContent)
      .toContain("/var/lib/app");
  });

  it("renders the honest empty note when no mapping is declared", async () => {
    const root = await openDetail(mappingRoute({
      mappingsResponse: jsonResponse(200, { uid: "app-1", mappings: [] }),
    }), "apps-mappings-empty");
    expect(root.querySelector('[data-testid="apps-mappings-empty"]')?.textContent)
      .toBe(en["apps.mappings.empty"]);
  });

  it("renders the mounts observation typed refusal verbatim (never folded into unmounted)", async () => {
    const root = await openDetail(mappingRoute({
      mountsResponse: jsonResponse(503, {
        error: { code: "DEPENDENCY_BLOCKED", message: "no container runtime is wired" },
      }),
    }), "apps-mappings-mounts-error");
    const box = root.querySelector('[data-testid="apps-mappings-mounts-error"]');
    expect(box?.textContent).toContain("DEPENDENCY_BLOCKED");
    expect(box?.textContent).toContain("no container runtime is wired");
  });

  it("remove flows through the confirm dialog, DELETEs with the volume uid, then re-reads", async () => {
    const route = mappingRoute({});
    const root = await openDetail(route, "apps-mappings-table");
    (root.querySelector('[data-testid="apps-mappings-remove-appvol-1"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-ok"]') !== null, "confirm dialog");
    const delBefore = calls().filter((c) => c.url === managerPath("/api/v1/apps/app-1/volumes/appvol-1") && c.init.method === "DELETE").length;
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => {
      const del = calls().filter((c) => c.url === managerPath("/api/v1/apps/app-1/volumes/appvol-1") && c.init.method === "DELETE");
      const last = del[del.length - 1];
      return del.length === delBefore + 1 && last !== undefined && headerOf(last, CSRF_HEADER_NAME) !== "";
    }, "DELETE after confirm");
    // 写后必观察:清单与确认收据各重读一次。
    await until(() => callsTo(managerPath("/api/v1/apps/app-1/volumes")).length >= 2, "mappings re-read");
    await until(() => callsTo(managerPath("/api/v1/apps/app-1/mounts")).length >= 2, "mounts re-read");
  });

  it("add opens the form dialog and submits the request vocabulary field-for-field", async () => {
    const route = mappingRoute({});
    const root = await openDetail(route, "apps-mappings-table");
    (root.querySelector('[data-testid="apps-mappings-add"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="apps-mappings-form-target"]') !== null, "mapping form");
    (document.querySelector('[data-testid="apps-mappings-form-target"]') as HTMLInputElement).value = "/media";
    (document.querySelector('[data-testid="apps-mappings-form-kind-folder"]') as HTMLInputElement).click();
    (document.querySelector('[data-testid="apps-mappings-form-refuid"]') as HTMLInputElement).value = "shf-live";
    (document.querySelector('[data-testid="apps-mappings-form-submit"]') as HTMLButtonElement).click();
    await until(() => {
      const posts = calls().filter((c) => c.url === managerPath("/api/v1/apps/app-1/volumes") && c.init.method === "POST");
      return posts.length === 1;
    }, "mapping POST");
    const post = calls().filter((c) => c.url === managerPath("/api/v1/apps/app-1/volumes") && c.init.method === "POST")[0]!;
    expect(bodyOf(post)).toEqual({ target: "/media", refKind: "Folder", refUid: "shf-live" });
    expect(headerOf(post, CSRF_HEADER_NAME)).toBe("csrf-abc-123");
    // 提交成功后清单重读(写后必观察)。
    await until(() => callsTo(managerPath("/api/v1/apps/app-1/volumes")).length >= 2, "mappings re-read");
  });
});
