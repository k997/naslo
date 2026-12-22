/*
 * Router unit tests (issue naslo-53j.3, wizard-first naslo-fwob, vitest +
 * jsdom). The contract:
 *  - decideRoute is a PURE decision over the classified probe — the five
 *    branches are pinned table-driven (uninitialized → wizard BEFORE any
 *    session, ready+completed → desktop, ready+!completed → wizard,
 *    unauthenticated → login, unavailable → login; the last is the
 *    deliberate "land on login, the form reports the real refusal"
 *    trade-off).
 *  - probeSetup classifies the wire: the anonymous public-state probe
 *    answers FIRST (a strictly-false boolean → uninitialized, one call,
 *    no session probe); anything else falls through to GET /api/v1/setup
 *    — 401 envelope → unauthenticated, 200 SetupState → ready (document
 *    passed through untouched), any other envelope → unavailable with the
 *    typed ApiError. Fetch is stubbed — no real network.
 *  - mountApp integration: probe result picks the mounted page, and a
 *    mid-session 401 event (an un-suppressed 401 from any API call)
 *    tears the current page down and remounts login.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { decideRoute, mountApp, probeSetup, type AppRoute, type SetupProbe } from "./router.ts";
import { ApiError } from "./api/client.ts";
import type { SetupState } from "./api/setup.ts";
import { languageStore } from "./i18n.ts";
import { sessionStore } from "./store/session.ts";
import { resetPrefsSyncForTests } from "./store/prefs.ts";

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

/** Routes the two probe faces: public-state answers `public`, the session
 * state face answers `state`. Fresh Response instances per call. */
function routeProbes(publicStatus: number, publicBody: unknown, state: () => Response): void {
  fetchMock.mockImplementation(async (input: unknown) => {
    const url = String(input);
    if (url === "/api/v1/setup/public-state") return jsonResponse(publicStatus, publicBody);
    if (url === "/api/v1/setup") return state();
    throw new Error(`unexpected fetch ${url}`);
  });
}

function makeState(opts: { completed?: boolean } = {}): SetupState {
  return {
    bootstrap: "ESTABLISHED",
    nasName: { source: "" },
    timezone: { source: "" },
    network: { source: "" },
    storage: { source: "" },
    storageSpace: { source: "" },
    completed: opts.completed === true,
    updatedAt: "2026-10-05T00:00:00Z",
  };
}

function byTestId(testid: string): HTMLElement {
  const node = document.querySelector<HTMLElement>(`[data-testid="${testid}"]`);
  if (node === null) throw new Error(`missing [data-testid="${testid}"]`);
  return node;
}

function flush(): Promise<void> {
  return new Promise((resolve) => {
    setTimeout(resolve, 0);
  });
}

/** Waits until the observable fact holds (naslo-l0co determinization).
 * The mount chain (probe fetches → Response.json() body ticks → prefs
 * hook → store apply) is a microtask/macrotask MIX whose tick count
 * varies under suite load — a fixed flush() count raced it (the prefs
 * leg's verbatim load red in the full suite). Condition polling replaces
 * the guessed tick count; assertions after it stay verbatim. */
async function until(cond: () => boolean, what: string, budgetMs = 5000): Promise<void> {
  const deadline = Date.now() + budgetMs;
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

function pageMounted(testid: string): boolean {
  return document.querySelector(`[data-testid="${testid}"]`) !== null;
}

let container: HTMLElement;

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  localStorage.clear();
  languageStore.getState().setLocale("en");
  // naslo-j90qe:desktop destroy 现在会 flush armed 的防抖保存。本文件的
  // 测试会安装 prefs 同步,其订阅不可撤销——上面的 setLocale 会经前序
  // 测试遗留的订阅武装一个补丁,并在本测试的 destroy 里确定性发出,
  // 污染 fetch 断言窗口。reset 放在 set 之后(prefs.test.ts 同款顺序),
  // 清掉武装的补丁与 installed 标志。
  resetPrefsSyncForTests();
  sessionStore.getState().reset();
  document.body.innerHTML = '<div id="app"></div>';
  container = document.createElement("div");
  document.body.append(container);
});

afterEach(() => {
  resetPrefsSyncForTests();
  vi.unstubAllGlobals();
});

describe("decideRoute (pure decision table)", () => {
  it("maps every probe classification to its route", () => {
    const cases: ReadonlyArray<{ name: string; probe: SetupProbe; want: AppRoute }> = [
      {
        name: "uninitialized → wizard (before any session, naslo-fwob)",
        probe: { kind: "uninitialized" },
        want: "wizard",
      },
      {
        name: "ready + completed → desktop",
        probe: { kind: "ready", state: makeState({ completed: true }) },
        want: "desktop",
      },
      {
        name: "ready + not completed → wizard",
        probe: { kind: "ready", state: makeState() },
        want: "wizard",
      },
      {
        name: "unauthenticated → login",
        probe: { kind: "unauthenticated" },
        want: "login",
      },
      {
        name: "unavailable → login (the form reports the real refusal)",
        probe: { kind: "unavailable", error: new ApiError(500, { code: "INTERNAL", message: "db down" }) },
        want: "login",
      },
    ];
    for (const c of cases) {
      expect(decideRoute(c.probe), c.name).toBe(c.want);
    }
  });
});

describe("probeSetup (fetch stubbed)", () => {
  it("public-state {initialized:false} → uninitialized, WITHOUT any session probe", async () => {
    routeProbes(200, { initialized: false }, () => {
      throw new Error("session probe must not run for an uninitialized box");
    });
    await expect(probeSetup()).resolves.toEqual({ kind: "uninitialized" });
    // Exactly one call went out: the anonymous face alone decided.
    expect(fetchMock.mock.calls.length).toBe(1);
    expect(String(fetchMock.mock.calls[0]?.[0])).toBe("/api/v1/setup/public-state");
  });

  it("public-state {initialized:true} falls through to the session probe", async () => {
    const doc = makeState({ completed: true });
    routeProbes(200, { initialized: true }, () => jsonResponse(200, doc));
    const probe = await probeSetup();
    expect(probe.kind).toBe("ready");
    expect(fetchMock.mock.calls.map((c) => String(c[0]))).toEqual([
      "/api/v1/setup/public-state",
      "/api/v1/setup",
    ]);
  });

  it("classifies a 401 on the session face as unauthenticated (legacy path)", async () => {
    routeProbes(200, { initialized: true }, () =>
      jsonResponse(401, { error: { code: "UNAUTHORIZED", message: "no session" } }),
    );
    await expect(probeSetup()).resolves.toEqual({ kind: "unauthenticated" });
    const stateCall = fetchMock.mock.calls[1];
    expect(String(stateCall?.[0])).toBe("/api/v1/setup");
    expect((stateCall?.[1] as RequestInit | undefined)?.method).toBe("GET");
  });

  it("public-state unreadable (older binary) → falls back to the session probe, zero behavior change", async () => {
    routeProbes(404, { error: { code: "NOT_FOUND", message: "no such face" } }, () =>
      jsonResponse(401, { error: { code: "UNAUTHORIZED", message: "no session" } }),
    );
    // The fallback keeps the pre-fwob answer: login, not an invented
    // wizard.
    await expect(probeSetup()).resolves.toEqual({ kind: "unauthenticated" });
  });

  it("a malformed public-state body is not evidence (strictly-false boolean only)", async () => {
    routeProbes(200, {} as unknown, () =>
      jsonResponse(200, makeState({ completed: true })),
    );
    await expect(probeSetup()).resolves.toMatchObject({ kind: "ready" });
  });

  it("passes the SetupState document through untouched on ready", async () => {
    const doc = makeState({ completed: true });
    routeProbes(200, { initialized: true }, () => jsonResponse(200, doc));
    const probe = await probeSetup();
    expect(probe.kind).toBe("ready");
    if (probe.kind !== "ready") throw new Error("expected ready probe");
    expect(probe.state).toEqual(doc);
  });

  it("classifies any other envelope refusal as unavailable with the typed ApiError", async () => {
    routeProbes(200, { initialized: true }, () =>
      jsonResponse(500, { error: { code: "INTERNAL", message: "db down" } }),
    );
    const probe = await probeSetup();
    expect(probe.kind).toBe("unavailable");
    if (probe.kind !== "unavailable") throw new Error("expected unavailable probe");
    expect(probe.error).toBeInstanceOf(ApiError);
    expect(probe.error.status).toBe(500);
    expect(probe.error.code).toBe("INTERNAL");
    expect(probe.error.message).toBe("db down");
  });
});

describe("mountApp (probe → page, 401 teardown)", () => {
  it("mounts the login page when the probe is unauthenticated, destroy unmounts", async () => {
    fetchMock.mockResolvedValue(
      jsonResponse(401, { error: { code: "UNAUTHORIZED", message: "no session" } }),
    );
    const app = mountApp(container);
    await until(() => pageMounted("login-page"), "login page");
    expect(byTestId("login-page")).toBeInstanceOf(HTMLElement);
    app.destroy();
    expect(document.querySelector('[data-testid="login-page"]')).toBeNull();
  });

  it("clears the previous user's persisted transfer records and window paths when the probe is unauthenticated", async () => {
    // naslo-ekucy: 会话过期/吊销后的首次加载走 unauthenticated 探测直落
    // login,desktop 从未挂载、destroy 的清理不会发生——上一位用户的传
    // 输记录(文件名/路径)与打开窗口的 rootId:path 必须在落 login 前清
    // 空,不留给共享浏览器的下一位登录者。
    localStorage.setItem("naslo.transferRecords.v1", JSON.stringify([
      { id: "t1", direction: "upload", fileName: "report.xlsx", path: "docs/private", rootId: "sp1" },
    ]));
    localStorage.setItem("naslo.wm.openApps", JSON.stringify([
      { app: "files", resourceKey: "sp1:docs/private" },
    ]));
    fetchMock.mockResolvedValue(
      jsonResponse(401, { error: { code: "UNAUTHORIZED", message: "no session" } }),
    );
    const app = mountApp(container);
    await until(() => pageMounted("login-page"), "login page");
    expect(localStorage.getItem("naslo.transferRecords.v1")).toBeNull();
    expect(localStorage.getItem("naslo.wm.openApps")).toBeNull();
    app.destroy();
  });

  it("mounts the wizard when setup is incomplete, then swaps to login on a 401 event", async () => {
    const doc = makeState();
    // public-state reads as malformed here ({}): the legacy session-probe
    // path decides (ready + !completed → wizard). The wizard's own
    // initial GET hits the same stub; the step POST 401s WITH the event
    // armed (no skip401Event on step calls).
    fetchMock.mockImplementation(async (...args: unknown[]) => {
      const url = String(args[0]);
      const init = args[1] as RequestInit | undefined;
      if (url === "/api/v1/setup/public-state") return jsonResponse(200, {});
      if ((init?.method ?? "GET") === "GET") return jsonResponse(200, doc);
      return jsonResponse(401, { error: { code: "UNAUTHORIZED", message: "session expired" } });
    });
    const app = mountApp(container);
    await until(() => pageMounted("wizard-page"), "wizard page");
    expect(byTestId("wizard-page")).toBeInstanceOf(HTMLElement);

    // naslo-8n0i4: the completion button carries the typed NAS name — its
    // step POST is armed for the 401 event (no skip401Event on step
    // calls), so one click drives the session-teardown to login.
    (byTestId("wizard-nas-input") as HTMLInputElement).value = "homenas";
    byTestId("wizard-complete").click();
    await until(() => pageMounted("login-page"), "401 teardown to login");

    expect(byTestId("login-page")).toBeInstanceOf(HTMLElement);
    expect(document.querySelector('[data-testid="wizard-page"]')).toBeNull();
    app.destroy();
  });

  it("mounts the wizard on an UNINITIALIZED box before any session exists (naslo-fwob, admin act present naslo-borzl)", async () => {
    // The fwob scenario: no session at all — even the state face 401s.
    // Only the anonymous public-state boolean is needed to reach the
    // wizard; the login page is never mounted. naslo-borzl: the 401 is
    // the uninitialized world's HONEST answer, so it must NOT surface as
    // a page-level error banner — the wizard answers it with the ADMIN
    // act (token + password), which is what mints the session.
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/setup/public-state") return jsonResponse(200, { initialized: false });
      return jsonResponse(401, { error: { code: "UNAUTHORIZED", message: "no session" } });
    });
    const app = mountApp(container);
    await until(
      () => pageMounted("wizard-page") &&
        (byTestId("wizard-step-admin") as HTMLElement | null)?.hidden === false,
      "wizard page with the admin act",
    );
    expect(byTestId("wizard-page")).toBeInstanceOf(HTMLElement);
    expect(document.querySelector('[data-testid="login-page"]')).toBeNull();
    // The 401 is actionable through the admin step, not a dead banner.
    expect(byTestId("wizard-load-error").hidden).toBe(true);
    expect(byTestId("wizard-admin-token")).toBeInstanceOf(HTMLInputElement);
    expect(byTestId("wizard-admin-password")).toBeInstanceOf(HTMLInputElement);
    // The session-gated steps stay hidden until the admin act lands: the
    // old behavior offered them with no session, and every verb refused.
    expect(byTestId("wizard-step-nas").hidden).toBe(true);
    expect(byTestId("wizard-complete").closest<HTMLElement>(".wizard-complete")?.hidden).toBe(true);
    app.destroy();
  });

  it("mounts the wizard directly when initialRoute is given (the /login direct-jump mechanism)", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    const app = mountApp(container, { initialRoute: "login" });
    await flush();
    // No router probe happened: the initial route was mounted immediately.
    // (The login page's own decorative public-state read — naslo-fwob —
    // is not a router probe: it only prunes the dead bootstrap entry.)
    expect(
      fetchMock.mock.calls.filter(([url]) => String(url) === "/api/v1/setup"),
    ).toHaveLength(0);
    expect(byTestId("login-page")).toBeInstanceOf(HTMLElement);
    app.destroy();
  });

  // naslo-8rqx: the boot probe is the desktop's role fact source — a
  // setup state carrying the caller's product role lands in the session
  // store BEFORE the desktop mounts (Settings trims its admin tabs by
  // this fact); a probe without the field (older binary) leaves the
  // store untouched and consumers fail closed. The prefs GET is routed
  // honestly (mountApp's load hook reads it on EVERY desktop mount; a
  // contract-violating `{}` answer would apply locale: undefined).
  function routeDesktopProbe(state: () => Response): void {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/setup/public-state") return jsonResponse(200, { initialized: true });
      if (url === "/api/v1/setup") return state();
      if (url === "/api/v1/account/preferences") {
        return jsonResponse(200, { locale: "en", theme: "light", shortcutsEnabled: true });
      }
      if (url.startsWith("/api/v1/operations")) {
        return jsonResponse(200, { operations: [], complete: true });
      }
      if (url.startsWith("/api/v1/notifications")) {
        return jsonResponse(200, { notifications: [], complete: true });
      }
      return jsonResponse(200, {});
    });
  }

  it("records the probe's caller role into the session store (naslo-8rqx)", async () => {
    routeDesktopProbe(() => jsonResponse(200, { ...makeState({ completed: true }), role: "USER" }));
    const app = mountApp(container);
    // Desktop-mounted is the causal proof the probe completed (the role
    // is recorded BEFORE mount); the condition wait replaces the old
    // fixed flush() count (naslo-l0co).
    await until(() => pageMounted("desktop"), "desktop");
    expect(byTestId("desktop")).toBeInstanceOf(HTMLElement);
    // 写后必观察: the role fact from the probe reached the store.
    expect(sessionStore.getState().role).toBe("USER");
    app.destroy();
  });

  it("leaves the role fact untouched when the probe carries none (older binary)", async () => {
    routeDesktopProbe(() => jsonResponse(200, makeState({ completed: true })));
    const app = mountApp(container);
    await until(() => pageMounted("desktop"), "desktop");
    expect(byTestId("desktop")).toBeInstanceOf(HTMLElement);
    expect(sessionStore.getState().role).toBe("");
    app.destroy();
  });


  it("loads and applies the principal's preferences when the desktop mounts (naslo-6sw6 hook)", async () => {
    localStorage.setItem("naslo.locale", "en");
    // The probe answers completed → desktop; the prefs GET answers the
    // principal's stored look-and-feel.
    fetchMock.mockImplementation(async (...args: unknown[]) => {
      const url = String(args[0]);
      if (url === "/api/v1/setup") return jsonResponse(200, makeState({ completed: true }));
      if (url === "/api/v1/account/preferences") {
        return jsonResponse(200, { locale: "zh", theme: "dark", shortcutsEnabled: false });
      }
      // The desktop's own reads (task center / notification center):
      // honest empty pages so the mounted shell has settled shapes.
      if (url.startsWith("/api/v1/operations")) {
        return jsonResponse(200, { operations: [], complete: true });
      }
      if (url.startsWith("/api/v1/notifications")) {
        return jsonResponse(200, { notifications: [], complete: true });
      }
      return jsonResponse(200, {});
    });
    const app = mountApp(container);
    // 写后必观察 as the driver: the prefs call went out AND the server
    // value landed in the store (the old fixed flush() count raced this
    // chain under suite load — the load red, naslo-l0co).
    await until(
      () => pageMounted("desktop")
        && languageStore.getState().locale === "zh"
        && fetchMock.mock.calls.some((c) => String(c[0]) === "/api/v1/account/preferences"),
      "desktop with the principal's preferences applied",
    );
    expect(byTestId("desktop")).toBeInstanceOf(HTMLElement);
    expect(languageStore.getState().locale).toBe("zh");
    app.destroy();
    // The prefs GET really went out to the account face.
    const prefsCalls = fetchMock.mock.calls.filter((c) => String(c[0]) === "/api/v1/account/preferences");
    expect(prefsCalls.length).toBe(1);
  });

  it("keeps local values on the desktop when the prefs read fails (honest local fallback)", async () => {
    localStorage.setItem("naslo.locale", "en");
    fetchMock.mockImplementation(async (...args: unknown[]) => {
      const url = String(args[0]);
      if (url === "/api/v1/setup") return jsonResponse(200, makeState({ completed: true }));
      if (url === "/api/v1/account/preferences") {
        return jsonResponse(500, { error: { code: "INTERNAL", message: "db down" } });
      }
      if (url.startsWith("/api/v1/operations")) {
        return jsonResponse(200, { operations: [], complete: true });
      }
      if (url.startsWith("/api/v1/notifications")) {
        return jsonResponse(200, { notifications: [], complete: true });
      }
      return jsonResponse(200, {});
    });
    const app = mountApp(container);
    // Desktop mounted AND the (failing) prefs read settled: both faces of
    // the honest fallback are then decided; the local value cannot race.
    await until(
      () => pageMounted("desktop")
        && fetchMock.mock.calls.some((c) => String(c[0]) === "/api/v1/account/preferences"),
      "desktop with the prefs refusal settled",
    );
    // The refusal is the honest "values not synced": local values stand
    // and the desktop stays mounted (a 500 is not an authz epoch).
    expect(languageStore.getState().locale).toBe("en");
    expect(byTestId("desktop")).toBeInstanceOf(HTMLElement);
    app.destroy();
  });

});
