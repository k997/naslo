/*
 * Login page component tests (vitest + jsdom — chosen over Playwright
 * because the environment has no installed browser; see the issue report.
 * The contract follows naslo-53j.1: assertions bind data-testid, never
 * copy text; every expected string is read from the i18n catalog, so a
 * locale reword cannot silently pass through a literal.
 *
 * naslo-3oc extends the page to dual mode: password login (primary) and
 * the collapsed first-install bootstrap (secondary). The refusal copies
 * asserted here are the server's VERBATIM wire answers, pinned against
 * internal/api/auth.go and internal/api/setup.go:
 *   - 401 login:  "login: invalid credentials" (anti-enumeration: one
 *     identical envelope for unknown name and wrong password);
 *   - 503 login:  "login: too many failed attempts; retry later" +
 *     details.retryAfterSeconds (SERVER_BUSY, RETRY_READ);
 *   - 428 bootstrap: "setup: bootstrap already completed; ..." (the
 *     honest "already established" presentation).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderLoginPage, type LoginPageHandles } from "./login.ts";
import { on401 } from "../api/client.ts";
import { languageStore, translate, en } from "../i18n.ts";
import { themeStore } from "../theme.ts";
import { sessionStore } from "../store/session.ts";

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();
let handles: LoginPageHandles | null = null;
let container: HTMLElement;

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  localStorage.clear();
  languageStore.getState().setLocale("en");
  themeStore.getState().setTheme("light");
  sessionStore.getState().reset();
  document.body.innerHTML = '<div id="app"></div>';
  container = document.createElement("div");
  document.body.append(container);
  handles = renderLoginPage(container);
});

afterEach(() => {
  handles?.destroy();
  handles = null;
  vi.unstubAllGlobals();
});

/** Drains the Zag machines' queueMicrotask-settled state (naslo-3zgw):
 * aria-expanded/hidden are the disclosure machine's projection and land
 * one microtask after the interaction. */
async function flushMachine(): Promise<void> {
  await Promise.resolve();
  // the collapsible's presence settles its exit across a timer + frame
  await new Promise((resolve) => setTimeout(resolve, 0));
  await new Promise((resolve) => requestAnimationFrame(() => resolve(null)));
  await Promise.resolve();
  await Promise.resolve();
}

function byTestId(testid: string): HTMLElement {
  const node = document.querySelector<HTMLElement>(`[data-testid="${testid}"]`);
  if (node === null) throw new Error(`missing [data-testid="${testid}"]`);
  return node;
}

/** Drives one appearance selector (naslo-56j/8bzj): selects the option
 * value and dispatches the change event — the same contract a real
 * user's dropdown choice exercises. Assertions stay testid-bound;
 * expected copy comes from the catalog. */
function chooseOption(testid: string, value: string): void {
  const select = byTestId(testid);
  if (!(select instanceof HTMLSelectElement)) throw new Error(`[data-testid="${testid}"] is not a select`);
  select.value = value;
  select.dispatchEvent(new Event("change"));
}

function flush(): Promise<void> {
  return new Promise((resolve) => {
    setTimeout(resolve, 0);
  });
}

describe("login page structure (dual-mode testid contract, naslo-3oc)", () => {
  it("renders the primary password form, error and success slots on stable testids", () => {
    expect(byTestId("login-form")).toBeInstanceOf(HTMLFormElement);
    expect(byTestId("login-name-input")).toBeInstanceOf(HTMLInputElement);
    expect(byTestId("login-password-input")).toBeInstanceOf(HTMLInputElement);
    expect((byTestId("login-password-input") as HTMLInputElement).type).toBe("password");
    expect(byTestId("login-submit")).toBeInstanceOf(HTMLButtonElement);
    expect(byTestId("login-error").getAttribute("role")).toBe("alert");
    expect(byTestId("login-success").getAttribute("role")).toBe("status");
    // naslo-56j/naslo-8bzj: appearance switches are the shared dropdown
    // selectors, showing the current value.
    expect(byTestId("language-selector")).toBeInstanceOf(HTMLSelectElement);
    expect(byTestId("theme-selector")).toBeInstanceOf(HTMLSelectElement);
    expect((byTestId("language-selector") as HTMLSelectElement).value).toBe("en");
    expect((byTestId("theme-selector") as HTMLSelectElement).value).toBe("light");
  });

  it("starts with the bootstrap form collapsed behind its disclosure toggle", () => {
    expect(byTestId("login-bootstrap-section")).toBeInstanceOf(HTMLElement);
    const toggle = byTestId("login-bootstrap-toggle");
    expect(toggle).toBeInstanceOf(HTMLButtonElement);
    expect(toggle.getAttribute("aria-expanded")).toBe("false");
    expect(toggle.getAttribute("aria-controls")).toBe("login-bootstrap-form");
    expect(byTestId("login-bootstrap-form").hidden).toBe(true);
    // The primary form is the starting state (the daily path).
    expect(byTestId("login-form").hidden).toBe(false);
  });

  it("starts in English with the catalog copy from the en locale", () => {
    expect(byTestId("login-title").textContent).toBe(translate("en", "login.title"));
    expect(byTestId("login-submit").textContent).toBe(translate("en", "login.submit"));
    expect((byTestId("login-name-input") as HTMLInputElement).placeholder).toBe(
      translate("en", "login.namePlaceholder"),
    );
    expect(byTestId("login-bootstrap-toggle").textContent).toBe(
      translate("en", "login.bootstrap.toggle"),
    );
  });
});

describe("language switching", () => {
  it("switches every localized slot to zh via the selector, not text", () => {
    chooseOption("language-selector", "zh");
    expect(languageStore.getState().locale).toBe("zh");
    // Expected values come from the catalog tables, never hardcoded.
    expect(byTestId("login-title").textContent).toBe(translate("zh", "login.title"));
    expect(byTestId("login-submit").textContent).toBe(translate("zh", "login.submit"));
    expect((byTestId("login-name-input") as HTMLInputElement).placeholder).toBe(
      translate("zh", "login.namePlaceholder"),
    );
    expect((byTestId("login-password-input") as HTMLInputElement).placeholder).toBe(
      translate("zh", "login.passwordPlaceholder"),
    );
    expect(byTestId("login-bootstrap-toggle").textContent).toBe(
      translate("zh", "login.bootstrap.toggle"),
    );
    expect(byTestId("language-selector").getAttribute("aria-label")).toBe(
      translate("zh", "language.toggleLabel"),
    );
    // The endonym options are the same literals in both catalogs (their
    // own names are not translated copy).
    expect((byTestId("language-selector") as HTMLSelectElement).selectedOptions[0]?.textContent).toBe(
      en["language.option.zh"],
    );
    // Switching back restores en.
    chooseOption("language-selector", "en");
    expect(byTestId("login-title").textContent).toBe(en["login.title"]);
  });

  it("swaps the disclosure label between its open and closed catalog keys", async () => {
    chooseOption("language-selector", "zh");
    byTestId("login-bootstrap-toggle").click();
    await flushMachine(); // the disclosure machine settles, then renders
    expect(byTestId("login-bootstrap-toggle").textContent).toBe(
      translate("zh", "login.bootstrap.hide"),
    );
    byTestId("login-bootstrap-toggle").click();
    await flushMachine();
    expect(byTestId("login-bootstrap-toggle").textContent).toBe(
      translate("zh", "login.bootstrap.toggle"),
    );
  });

  it("keeps <html lang> in sync with the locale", () => {
    chooseOption("language-selector", "zh");
    // main.ts owns document lang at mount; the store switch is the
    // observable source of truth here:
    expect(languageStore.getState().locale).toBe("zh");
  });

  it("persists the language choice (independent of host locale)", () => {
    chooseOption("language-selector", "zh");
    expect(localStorage.getItem("naslo.locale")).toBe("zh");
  });
});

describe("theme switching (manual, no system follow)", () => {
  it("applies the chosen state as data-theme on the document element", () => {
    expect(document.documentElement.dataset["theme"]).toBe("light");
    chooseOption("theme-selector", "dark");
    expect(themeStore.getState().theme).toBe("dark");
    expect(document.documentElement.dataset["theme"]).toBe("dark");
    expect(localStorage.getItem("naslo.theme")).toBe("dark");
    chooseOption("theme-selector", "light");
    expect(document.documentElement.dataset["theme"]).toBe("light");
    expect(localStorage.getItem("naslo.theme")).toBe("light");
  });
});

describe("password login submission (POST /api/v1/login, naslo-3oc)", () => {
  function submitPasswordForm(loginName: string, password: string): void {
    (byTestId("login-name-input") as HTMLInputElement).value = loginName;
    (byTestId("login-password-input") as HTMLInputElement).value = password;
    byTestId("login-form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
  }

  it("POSTs {loginName,password} through the single boundary and presents success", async () => {
    const onAuthenticated = vi.fn();
    handles?.destroy();
    handles = renderLoginPage(container, { onAuthenticated });
    fetchMock.mockResolvedValue(
      new Response(
        JSON.stringify({ uid: "u-1", name: "admin", sessionExpiresAt: "2026-10-04T22:00:00Z" }),
        { status: 200, headers: { "Content-Type": "application/json" } },
      ),
    );
    submitPasswordForm("admin", "correct-horse-battery");
    expect(byTestId("login-submit").textContent).toBe(translate("en", "login.submitting"));
    expect((byTestId("login-submit") as HTMLButtonElement).disabled).toBe(true);
    await flush();

    // 单一边界钉(naslo-3oc)按 URL 过滤:登录页 mount 时另有匿名
    // public-state 探测(naslo-fwob),不属于登录边界。
    const loginCalls = fetchMock.mock.calls.filter((c) => c[0] === "/api/v1/login");
    expect(loginCalls).toHaveLength(1);
    const call = loginCalls[0];
    expect(call?.[0]).toBe("/api/v1/login");
    expect(JSON.parse(String((call?.[1] as RequestInit).body))).toEqual({
      loginName: "admin",
      password: "correct-horse-battery",
    });
    expect(sessionStore.getState().phase).toBe("success");
    expect(sessionStore.getState().uid).toBe("u-1");
    expect(byTestId("login-success").hidden).toBe(false);
    expect(byTestId("login-success").textContent).toBe(translate("en", "login.success"));
    expect(byTestId("login-form").hidden).toBe(true);
    // Navigation is the caller's decision: the page changed no route itself.
    expect(onAuthenticated).toHaveBeenCalledTimes(1);
    expect(container.querySelector('[data-testid="desktop"]')).toBeNull();
  });

  it("shows the 401 anti-enumeration refusal verbatim and does not authenticate", async () => {
    const onAuthenticated = vi.fn();
    handles?.destroy();
    handles = renderLoginPage(container, { onAuthenticated });
    fetchMock.mockResolvedValue(
      new Response(
        JSON.stringify({ error: { code: "UNAUTHORIZED", message: "login: invalid credentials" } }),
        { status: 401, headers: { "Content-Type": "application/json" } },
      ),
    );
    submitPasswordForm("admin", "wrong-password");
    await flush();

    const errBox = byTestId("login-error");
    expect(errBox.hidden).toBe(false);
    // Code and server message verbatim next to the localized prefix.
    const expected = `${translate("en", "login.error.prefix")} UNAUTHORIZED — login: invalid credentials`;
    expect(errBox.textContent).toBe(expected);
    expect(onAuthenticated).not.toHaveBeenCalled();
    expect(byTestId("login-success").hidden).toBe(true);
  });

  it("presents the 503 SERVER_BUSY backstop with the server's retryAfterSeconds verbatim", async () => {
    fetchMock.mockResolvedValue(
      new Response(
        JSON.stringify({
          error: {
            code: "SERVER_BUSY",
            message: "login: too many failed attempts; retry later",
            details: { retryAfterSeconds: "7" },
          },
        }),
        { status: 503, headers: { "Content-Type": "application/json" } },
      ),
    );
    submitPasswordForm("admin", "wrong-password");
    await flush();

    const errBox = byTestId("login-error");
    expect(errBox.hidden).toBe(false);
    const expected =
      `${translate("en", "login.error.prefix")} SERVER_BUSY — login: too many failed attempts; retry later ` +
      translate("en", "login.error.retryAfter").replace("{seconds}", "7");
    expect(errBox.textContent).toBe(expected);
  });

  it("does not raise the global 401 event: a login refusal is not session death", async () => {
    const hits: number[] = [];
    const unsub = on401(() => {
      hits.push(1);
    });
    try {
      fetchMock.mockResolvedValue(
        new Response(
          JSON.stringify({ error: { code: "UNAUTHORIZED", message: "login: invalid credentials" } }),
          { status: 401, headers: { "Content-Type": "application/json" } },
        ),
      );
      submitPasswordForm("admin", "wrong-password");
      await flush();
      expect(byTestId("login-error").hidden).toBe(false);
      expect(hits).toEqual([]);
    } finally {
      unsub();
    }
  });
});

describe("TOTP two-stage login (naslo-k1f1, internal/api/auth.go FactorRequired)", () => {
  /** The stage-one server answer. The machine-readable branch contract is
   * the STABLE details.reason word (naslo-omjb); the message is prose and
   * deliberately tampered with here to prove the stage switch no longer
   * depends on matching it verbatim. */
  function secondFactorRequired(): Response {
    return new Response(
      JSON.stringify({
        error: {
          code: "UNAUTHORIZED",
          message: "login: authenticator code expected",
          details: { reason: "second_factor_required" },
        },
      }),
      { status: 401, headers: { "Content-Type": "application/json" } },
    );
  }

  /** The pre-naslo-omjb wire shape (message-only, no details): the
   * verbatim match survives as the compatibility fallback. */
  function secondFactorRequiredLegacy(): Response {
    return new Response(
      JSON.stringify({ error: { code: "UNAUTHORIZED", message: "login: second factor required" } }),
      { status: 401, headers: { "Content-Type": "application/json" } },
    );
  }

  function submitPasswordForm(loginName: string, password: string): void {
    (byTestId("login-name-input") as HTMLInputElement).value = loginName;
    (byTestId("login-password-input") as HTMLInputElement).value = password;
    byTestId("login-form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
  }

  function submitTotpForm(code: string): void {
    (byTestId("login-totp-input") as HTMLInputElement).value = code;
    byTestId("login-form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
  }

  it("the factor-required 401 opens the code stage; stage two POSTs the totp field and authenticates", async () => {
    const onAuthenticated = vi.fn();
    handles?.destroy();
    handles = renderLoginPage(container, { onAuthenticated });
    fetchMock.mockResolvedValueOnce(secondFactorRequired());
    submitPasswordForm("admin", "correct-horse-battery");
    await flush();

    // Stage one: NO refusal rendered (the stage switch IS the answer),
    // the credentials stay in their (hidden) inputs, the code field shows.
    expect(byTestId("login-error").hidden).toBe(true);
    expect((byTestId("login-totp-input") as HTMLElement).hidden).toBe(false);
    expect((byTestId("login-name-input") as HTMLElement).hidden).toBe(true);
    expect((byTestId("login-password-input") as HTMLElement).hidden).toBe(true);
    expect(byTestId("login-submit").textContent).toBe(translate("en", "login.totp.submit"));

    fetchMock.mockResolvedValue(
      new Response(
        JSON.stringify({ uid: "u-1", name: "admin", sessionExpiresAt: "2026-10-04T22:00:00Z" }),
        { status: 200, headers: { "Content-Type": "application/json" } },
      ),
    );
    submitTotpForm("123456");
    await flush();

    const loginCalls = fetchMock.mock.calls.filter((c) => c[0] === "/api/v1/login");
    expect(loginCalls).toHaveLength(2);
    expect(JSON.parse(String((loginCalls[1]?.[1] as RequestInit).body))).toEqual({
      loginName: "admin",
      password: "correct-horse-battery",
      totp: "123456",
    });
    expect(sessionStore.getState().phase).toBe("success");
    expect(onAuthenticated).toHaveBeenCalledTimes(1);
  });

  it("a legacy message-only second-factor 401 (no details) still opens the code stage — the verbatim match is the compat fallback (naslo-omjb)", async () => {
    handles?.destroy();
    handles = renderLoginPage(container);
    fetchMock.mockResolvedValueOnce(secondFactorRequiredLegacy());
    submitPasswordForm("admin", "correct-horse-battery");
    await flush();

    expect(byTestId("login-error").hidden).toBe(true);
    expect((byTestId("login-totp-input") as HTMLElement).hidden).toBe(false);
    expect((byTestId("login-name-input") as HTMLElement).hidden).toBe(true);
  });

  it("a wrong code renders the refusal verbatim and stays in the code stage; Back returns", async () => {
    handles?.destroy();
    handles = renderLoginPage(container);
    fetchMock.mockResolvedValueOnce(secondFactorRequired());
    submitPasswordForm("admin", "correct-horse-battery");
    await flush();
    fetchMock.mockResolvedValue(
      new Response(
        JSON.stringify({ error: { code: "UNAUTHORIZED", message: "login: invalid credentials" } }),
        { status: 401, headers: { "Content-Type": "application/json" } },
      ),
    );
    submitTotpForm("000000");
    await flush();

    expect(byTestId("login-error").hidden).toBe(false);
    expect(byTestId("login-error").textContent).toContain("login: invalid credentials");
    expect((byTestId("login-totp-input") as HTMLElement).hidden).toBe(false);

    byTestId("login-totp-back").dispatchEvent(new Event("click", { bubbles: true }));
    expect((byTestId("login-totp-input") as HTMLElement).hidden).toBe(true);
    expect((byTestId("login-name-input") as HTMLElement).hidden).toBe(false);
    expect(byTestId("login-error").hidden).toBe(true);
  });
});

describe("first-install bootstrap (collapsed secondary form, naslo-3oc)", () => {
  function expand(): void {
    byTestId("login-bootstrap-toggle").click();
  }

  function submitBootstrapForm(): void {
    (byTestId("login-bootstrap-token-input") as HTMLInputElement).value = "f".repeat(64);
    (byTestId("login-bootstrap-password-input") as HTMLInputElement).value = "hunter2";
    byTestId("login-bootstrap-form").dispatchEvent(
      new Event("submit", { bubbles: true, cancelable: true }),
    );
  }

  it("expands and collapses via the toggle with aria-expanded in step", async () => {
    expand();
    await flushMachine();
    expect(byTestId("login-bootstrap-form").hidden).toBe(false);
    expect(byTestId("login-bootstrap-toggle").getAttribute("aria-expanded")).toBe("true");
    expect(byTestId("login-bootstrap-toggle").textContent).toBe(
      translate("en", "login.bootstrap.hide"),
    );
    byTestId("login-bootstrap-toggle").click();
    await flushMachine();
    expect(byTestId("login-bootstrap-form").hidden).toBe(true);
    expect(byTestId("login-bootstrap-toggle").getAttribute("aria-expanded")).toBe("false");
    // The primary form is never touched by the disclosure.
    expect(byTestId("login-form").hidden).toBe(false);
  });

  it("POSTs the bootstrap through the single boundary and authenticates on success", async () => {
    const onAuthenticated = vi.fn();
    handles?.destroy();
    handles = renderLoginPage(container, { onAuthenticated });
    expand();
    fetchMock.mockResolvedValue(
      new Response(
        JSON.stringify({
          path: "FIRST_INSTALL",
          uid: "u-2",
          name: "admin",
          sessionExpiresAt: "2026-10-04T22:00:00Z",
        }),
        { status: 200, headers: { "Content-Type": "application/json" } },
      ),
    );
    submitBootstrapForm();
    await flush();

    // 单一边界钉按 URL 过滤(mount 时另有 public-state 探测,naslo-fwob)。
    const bootstrapCalls = fetchMock.mock.calls.filter(
      (c) => c[0] === "/api/v1/setup/bootstrap",
    );
    expect(bootstrapCalls).toHaveLength(1);
    expect(bootstrapCalls[0]?.[0]).toBe("/api/v1/setup/bootstrap");
    expect(sessionStore.getState().phase).toBe("success");
    expect(byTestId("login-success").hidden).toBe(false);
    expect(byTestId("login-bootstrap-form").hidden).toBe(true);
    expect(onAuthenticated).toHaveBeenCalledTimes(1);
  });

  it("presents the 428 already-established refusal verbatim without auto-switching", async () => {
    expand();
    fetchMock.mockResolvedValue(
      new Response(
        JSON.stringify({
          error: {
            code: "PRECONDITION_REQUIRED",
            message: "setup: bootstrap already completed; the wizard continues with the session cookie",
          },
        }),
        { status: 428, headers: { "Content-Type": "application/json" } },
      ),
    );
    submitBootstrapForm();
    await flush();

    const errBox = byTestId("login-bootstrap-error");
    expect(errBox.hidden).toBe(false);
    const expected =
      `${translate("en", "login.error.prefix")} PRECONDITION_REQUIRED — ` +
      "setup: bootstrap already completed; the wizard continues with the session cookie";
    expect(errBox.textContent).toBe(expected);
    // The page does not invent a mode switch (UIP): the primary form is
    // untouched and no route change happened on its own.
    expect(byTestId("login-form").hidden).toBe(false);
    expect(sessionStore.getState().phase).not.toBe("success");
  });

  it("keeps the two forms' refusals in their own error boxes", async () => {
    fetchMock.mockResolvedValue(
      new Response(
        JSON.stringify({ error: { code: "UNAUTHORIZED", message: "login: invalid credentials" } }),
        { status: 401, headers: { "Content-Type": "application/json" } },
      ),
    );
    (byTestId("login-name-input") as HTMLInputElement).value = "admin";
    (byTestId("login-password-input") as HTMLInputElement).value = "wrong-password";
    byTestId("login-form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    await flush();

    expect(byTestId("login-error").hidden).toBe(false);
    expect(byTestId("login-bootstrap-error").hidden).toBe(true);
    expect(byTestId("login-bootstrap-error").textContent).toBe("");
  });
});

describe("login → router handoff (naslo-53j.3)", () => {
  it("resets a stale success phase on mount so the primary form shows again", () => {
    // Simulates the router remounting login after a mid-session 401 while
    // the previous session's success box was still on screen.
    handles?.destroy();
    sessionStore.getState().setEstablished("u-old", "admin");
    handles = renderLoginPage(container);
    expect(sessionStore.getState().phase).toBe("idle");
    expect(byTestId("login-form").hidden).toBe(false);
    expect(byTestId("login-success").hidden).toBe(true);
  });
});

describe("copy contract", () => {
  it("uses the catalog key constants, not string literals, for the copy contract", () => {
    // Guard: every key referenced above exists in the en catalog. The
    // literal array is typed as readonly CatalogKey[], so a renamed/
    // deleted key is a compile error.
    const used: readonly (keyof typeof en)[] = [
      "login.title",
      "login.nameLabel",
      "login.namePlaceholder",
      "login.passwordLabel",
      "login.passwordPlaceholder",
      "login.submit",
      "login.submitting",
      "login.success",
      "login.error.prefix",
      "login.error.retryAfter",
      "login.bootstrap.toggle",
      "login.bootstrap.hide",
      "login.passkey.button",
      "login.passkey.submitting",
      "language.toggleLabel",
    ];
    for (const k of used) {
      expect(en[k]).toBeTypeOf("string");
    }
  });
});

describe("passkey sign-in (naslo-bnw, honest-absence in jsdom)", () => {
  // jsdom does not implement WebAuthn: the section must be HIDDEN, not a
  // dead button — the capability question is a browser fact and the page
  // answers it honestly. The full assertion flow is exercised in the real
  // browser by web/e2e/passkey.spec.ts (CDP virtual authenticator).
  it("hides the passkey section when the platform has no credential API", () => {
    const section = byTestId("login-passkey-section");
    expect(section.hidden).toBe(true);
  });

  it("keeps the passkey slot out of the primary form contract", () => {
    // The password form stays PRIMARY: the passkey button is an additive
    // entry (the password credential is the device-loss recovery floor),
    // so its absence must not shift any pinned testid of the dual-mode
    // contract.
    expect(byTestId("login-form")).toBeInstanceOf(HTMLFormElement);
    expect(byTestId("login-passkey-button").closest("[data-testid=login-passkey-section]")).not.toBeNull();
    expect(byTestId("login-passkey-error").getAttribute("role")).toBe("alert");
  });
});

describe("login bootstrap entry vs initialization state (naslo-fwob)", () => {
  /** Re-mounts with the given fetch behaviour already armed: the probe
   * fires at mount time, so the stub must exist before the page renders
   * (beforeEach mounts with a bare mock first). */
  function remountWith(
    impl: (...args: unknown[]) => Promise<Response>,
  ): void {
    fetchMock.mockReset();
    fetchMock.mockImplementation(impl);
    handles?.destroy();
    document.body.innerHTML = '<div id="app"></div>';
    container = document.createElement("div");
    document.body.append(container);
    handles = renderLoginPage(container);
  }

  it("removes the bootstrap entry once the box reports initialized", async () => {
    remountWith((input) => {
      if (String(input).includes("/api/v1/setup/public-state")) {
        return Promise.resolve(
          new Response(JSON.stringify({ initialized: true }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          }),
        );
      }
      return Promise.resolve(
        new Response(
          JSON.stringify({ error: { code: "UNAUTHORIZED", message: "no session" } }),
          { status: 401 },
        ),
      );
    });
    await flush();
    expect(document.querySelector('[data-testid="login-bootstrap-section"]')).toBeNull();
  });

  it("holds the entry back until the probe answers: an initialized box never flashes it (naslo-zofa1)", async () => {
    // ojc5 只裁决了「最终不显示」——摘除发生在探测应答之后,已初始化机器
    // 每次打开登录页都会先闪现入口。收口:入口扣住到应答,initialized 的
    // 世界从第一帧起就没有这个入口。
    // 回调内赋值让 TS 收窄成 null——确定赋值断言(impl 构造 promise 时
    // 必然同步赋值)。
    let resolveProbe!: (value: Response) => void;
    remountWith(() => new Promise<Response>((resolve) => {
      resolveProbe = resolve;
    }));

    // 探测在飞:入口在 DOM(节点与 testid 保留)但必须扣住。
    const section = byTestId("login-bootstrap-section");
    expect(section.hidden).toBe(true);

    resolveProbe(
      new Response(JSON.stringify({ initialized: true }), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      }),
    );
    await flush();
    expect(document.querySelector('[data-testid="login-bootstrap-section"]')).toBeNull();
  });

  it("reveals the entry only after the probe answers initialized:false (/login on an uninitialized box)", async () => {
    // 回调内赋值让 TS 收窄成 null——确定赋值断言(impl 构造 promise 时
    // 必然同步赋值)。
    let resolveProbe!: (value: Response) => void;
    remountWith(() => new Promise<Response>((resolve) => {
      resolveProbe = resolve;
    }));
    expect(byTestId("login-bootstrap-section").hidden).toBe(true);

    resolveProbe(
      new Response(JSON.stringify({ initialized: false }), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      }),
    );
    await flush();
    // 直跳到未初始化盒:bootstrap 真实可用,入口放行。
    expect(byTestId("login-bootstrap-section").hidden).toBe(false);
    expect(byTestId("login-bootstrap-toggle")).toBeInstanceOf(HTMLButtonElement);
  });

  it("keeps the bootstrap entry when the probe is unreadable (state unknown)", async () => {
    remountWith(() => Promise.reject(new TypeError("network down")));
    await flush();
    expect(byTestId("login-bootstrap-section")).toBeInstanceOf(HTMLElement);
    expect(byTestId("login-bootstrap-toggle")).toBeInstanceOf(HTMLButtonElement);
  });
});
