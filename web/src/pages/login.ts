/*
 * Login page — dual-mode sign-in (naslo-3oc on top of naslo-53j.1):
 *
 *   PRIMARY   password login (loginName + password → POST /api/v1/login,
 *             internal/api/auth.go): the daily path, including multi-NAS
 *             switching (architecture.md §11.2).
 *   SECONDARY first-install bootstrap (token + optional password → POST
 *             /api/v1/setup/bootstrap), collapsed behind a disclosure
 *             toggle.
 *
 * Mode adjudication (naslo-3oc, the issue's core design point): the page
 * CANNOT learn from the server which mode applies. GET /api/v1/setup
 * without a session answers the same 401 envelope whether bootstrap is
 * still PENDING or long ESTABLISHED, and POST bootstrap is only usable
 * in the PENDING state (afterwards it answers 428 PRECONDITION_REQUIRED).
 * The candidates were (a) both modes side by side, (b) a new probe
 * surface — internal/api is out of scope for this ticket, (c) failure-
 * driven switching. CHOSEN: a+c hybrid — password login is the primary
 * form (the everyday path), bootstrap stays available as the collapsed,
 * clearly-labelled "first install" entry. A bootstrap submission answered
 * 428 is presented verbatim in place — the server's message already says
 * bootstrap is completed; the page never auto-switches modes, because
 * the UI is not a business authority and does not invent state (UIP).
 *
 * Per-form state: sessionStore (untouched here) records only the
 * established identity and the stale-success reset across mounts; each
 * form's submitting/refusal state lives in this presenter, because two
 * independent forms do not fit the store's single-phase model.
 *
 * Test contract (the issue pins "e2e 绑 data-testid 不绑文案"): every
 * interactive/stable node carries a data-testid; unit tests bind ONLY
 * testids, and text assertions read the expected string from the i18n
 * catalog, never from a hardcoded literal.
 */
import { MutationObserver, QueryClient } from "@tanstack/query-core";
import * as collapsible from "@zag-js/collapsible";
import { normalizeProps, VanillaMachine, spreadProps } from "@zag-js/vanilla";
import { bootstrap, getPublicSetupState, type BootstrapRequest, type BootstrapResponse } from "../api/setup.ts";
import { login, type LoginRequest, type LoginResponse } from "../api/auth.ts";
import { passkeyLogin } from "../api/passkey.ts";
import { isApiError, type ApiError } from "../api/client.ts";
import { languageStore, applyI18n, t } from "../i18n.ts";
import { themeStore, applyTheme } from "../theme.ts";
import { renderLocaleSelector, renderThemeSelector } from "../ui/selectors.ts";
import { sessionStore } from "../store/session.ts";
import { el } from "../ui/dom.ts";

/** The login page's QueryClient (TanStack Query core, framework-free):
 * server-state bookkeeping for THIS page's mutations. Module-private on
 * purpose (naslo-df7l): TanStack Query covers the login page only — the
 * rest of the app reads/writes through api/*.ts call-sites and zustand
 * stores, so there is nothing to import this for. Cache is request-
 * status only; the server remains the single source of truth
 * (audit web.md §4). */
const queryClient = new QueryClient();

/** The password login leg (daily path): a TanStack Query mutation over
 * POST /api/v1/login. Kept as a pure function so tests can drive it
 * without a DOM. */
export function loginMutationFn(vars: LoginRequest): Promise<LoginResponse> {
  return login(vars);
}

/** The first-install bootstrap leg: a TanStack Query mutation over the
 * setup bootstrap endpoint (same purity contract). */
export function bootstrapMutationFn(vars: BootstrapRequest): Promise<BootstrapResponse> {
  return bootstrap(vars);
}

/** One form's presenter state. `retryAfterSeconds` carries the server's
 * verbatim 503 detail (empty when the refusal had none) — never computed
 * client-side. */
interface FormRuntime {
  submitting: boolean;
  errorCode: string;
  errorMessage: string;
  retryAfterSeconds: string;
}

function newRuntime(): FormRuntime {
  return { submitting: false, errorCode: "", errorMessage: "", retryAfterSeconds: "" };
}

export interface LoginPageHandles {
  root: HTMLElement;
  destroy: () => void;
}

export interface LoginPageOptions {
  /** Called after the server accepts EITHER form and the session store
   * records success. Navigation is the CALLER's decision (the router
   * re-probes /api/v1/setup — after a password login on a completed
   * install that probe reads completed → desktop; after a first-install
   * bootstrap it reads !completed → wizard); the page itself never
   * changes the route. */
  onAuthenticated?: () => void;
}

/** Mounts the login page into `container`. Returns the root element and
 * a teardown that unsubscribes store listeners. */
export function renderLoginPage(
  container: HTMLElement,
  opts: LoginPageOptions = {},
): LoginPageHandles {
  // A leftover success phase (e.g. the router remounting this page after
  // a mid-session 401) must not show a stale "established" box: reset
  // before the first paint so the form is the starting state.
  if (sessionStore.getState().phase === "success") {
    sessionStore.getState().reset();
  }

  const primary = newRuntime();
  const boot = newRuntime();
  // Stage two of the TOTP login (see the totp field block below).
  let totpStage = false;
  // The passkey leg (naslo-bnw): its own runtime (an assertion in flight
  // must not disable the password form) sharing the refusal shape — the
  // server's verbatim envelope renders through the same refusalText.
  const passkey = newRuntime();
  let bootstrapOpen = false;

  const heading = el("h1", { "data-testid": "login-title", "data-i18n": "login.title" });
  // Appearance switches (naslo-56j/naslo-8bzj): the shared dropdown
  // selectors (show current value, change on explicit choice) instead of
  // the binary flip buttons. State flows through the same stores; the
  // selectors keep themselves current via their own subscriptions.
  const langSelector = renderLocaleSelector();
  const themeSelector = renderThemeSelector();
  const toolbar = el("div", { class: "login-toolbar" }, undefined);
  toolbar.append(langSelector.root, themeSelector.root);

  /* --- PRIMARY: password login (daily path) ---------------------------- */
  const nameLabel = el("label", { "data-i18n": "login.nameLabel", for: "login-name" }, t("login.nameLabel"));
  const nameInput = el("input", {
    id: "login-name",
    "data-testid": "login-name-input",
    name: "loginName",
    type: "text",
    autocomplete: "username",
    spellcheck: "false",
    "data-i18n-placeholder": "login.namePlaceholder",
  });
  const passwordLabel = el("label", { "data-i18n": "login.passwordLabel", for: "login-password" }, t("login.passwordLabel"));
  const passwordInput = el("input", {
    id: "login-password",
    "data-testid": "login-password-input",
    name: "password",
    type: "password",
    autocomplete: "current-password",
    "data-i18n-placeholder": "login.passwordPlaceholder",
  });
  // The TOTP second stage (naslo-k1f1): entered when the server answers
  // the stage-one 401 with the stable details.reason word "second_factor_
  // required" (auth.go's fixed anti-enumeration envelope). The verbatim
  // message match survives only as a compatibility fallback (naslo-omjb):
  // prose is not a contract, the details word is. The credentials stay in
  // their (hidden) inputs; the resubmit rides the same POST with the totp
  // field added.
  const totpLabel = el("label", { "data-i18n": "login.totpLabel", for: "login-totp" }, t("login.totpLabel"));
  const totpInput = el("input", {
    id: "login-totp",
    "data-testid": "login-totp-input",
    name: "totp",
    type: "text",
    inputmode: "numeric",
    maxlength: "6",
    autocomplete: "one-time-code",
    spellcheck: "false",
    "data-i18n-placeholder": "login.totpPlaceholder",
  });
  const totpBack = el("button", { type: "button", class: "login-disclosure",
    "data-testid": "login-totp-back", "data-i18n": "login.totp.back" }, t("login.totp.back"));
  const submit = el("button", { type: "submit", "data-testid": "login-submit" });
  const form = el("form", { "data-testid": "login-form", class: "login-form" });
  form.append(nameLabel, nameInput, passwordLabel, passwordInput, totpLabel, totpInput, totpBack, submit);
  const errorBox = el("p", { "data-testid": "login-error", role: "alert", class: "login-error", hidden: "true" });

  /* --- PASSKEY: sign in with a discoverable credential ------------------ */
  // Feature-gated on the platform credential API: without PublicKeyCredential
  // the button is honestly absent (not a disabled stub — the capability
  // question is a browser fact, not a session fact). The flow itself lives
  // in api/passkey.ts (options → navigator.credentials.get → verify); the
  // page only owns the submitting/refusal state.
  const passkeyButton = el("button", {
    type: "button",
    class: "login-passkey",
    "data-testid": "login-passkey-button",
    "data-i18n": "login.passkey.button",
  });
  const passkeyErrorBox = el("p", {
    "data-testid": "login-passkey-error",
    role: "alert",
    class: "login-error",
    hidden: "true",
  });
  const passkeySection = el("div", { class: "login-passkey-area", "data-testid": "login-passkey-section" });
  passkeySection.append(passkeyButton, passkeyErrorBox);
  const passkeySupported = typeof window.PublicKeyCredential !== "undefined";

  /* --- SECONDARY: first-install bootstrap (collapsed disclosure) ------- */
  const bootstrapToggle = el("button", {
    type: "button",
    class: "login-disclosure",
    "data-testid": "login-bootstrap-toggle",
  });
  bootstrapToggle.id = "login-bootstrap-toggle";
  const bootstrapTitle = el("p", {
    class: "login-bootstrap-title",
    "data-testid": "login-bootstrap-title",
    "data-i18n": "login.bootstrap.title",
  });
  const bootTokenLabel = el(
    "label",
    { "data-i18n": "login.bootstrap.tokenLabel", for: "login-bootstrap-token" },
    t("login.bootstrap.tokenLabel"),
  );
  const bootTokenInput = el("input", {
    id: "login-bootstrap-token",
    "data-testid": "login-bootstrap-token-input",
    name: "token",
    type: "text",
    autocomplete: "off",
    spellcheck: "false",
    "data-i18n-placeholder": "login.bootstrap.tokenPlaceholder",
  });
  const bootPasswordLabel = el(
    "label",
    { "data-i18n": "login.bootstrap.passwordLabel", for: "login-bootstrap-password" },
    t("login.bootstrap.passwordLabel"),
  );
  const bootPasswordInput = el("input", {
    id: "login-bootstrap-password",
    "data-testid": "login-bootstrap-password-input",
    name: "password",
    type: "password",
    autocomplete: "new-password",
    "data-i18n-placeholder": "login.bootstrap.passwordPlaceholder",
  });
  const bootSubmit = el("button", { type: "submit", "data-testid": "login-bootstrap-submit" });
  const bootstrapForm = el("form", {
    "data-testid": "login-bootstrap-form",
    class: "login-form",
    id: "login-bootstrap-form",
    hidden: "true",
  });
  bootstrapForm.append(
    bootTokenLabel,
    bootTokenInput,
    bootPasswordLabel,
    bootPasswordInput,
    bootSubmit,
  );
  const bootErrorBox = el("p", {
    "data-testid": "login-bootstrap-error",
    role: "alert",
    class: "login-error",
    hidden: "true",
  });
  const bootstrapSection = el("section", {
    class: "login-bootstrap",
    "data-testid": "login-bootstrap-section",
  });
  bootstrapSection.append(bootstrapToggle, bootstrapTitle, bootstrapForm, bootErrorBox);

  const successBox = el("p", { "data-testid": "login-success", role: "status", class: "login-success", hidden: "true" });

  // --- bootstrap disclosure machine (naslo-3zgw) -------------------------
  // The collapsed first-install bootstrap is a collapsible: the machine
  // owns the toggle's expanded/collapsed aria and the form's hidden
  // projection; the toggle label stays a render() decision (locale-bound).
  const bootstrapMachine = new VanillaMachine(collapsible.machine, {
    id: "naslo-login-bootstrap",
    ids: { trigger: "login-bootstrap-toggle", content: "login-bootstrap-form" },
    onOpenChange(details) {
      bootstrapOpen = details.open;
      render();
    },
  });
  const applyBootstrap = (): void => {
    const api = collapsible.connect(bootstrapMachine.service, normalizeProps);
    spreadProps(bootstrapToggle, api.getTriggerProps());
    spreadProps(bootstrapForm, api.getContentProps());
  };
  applyBootstrap();
  bootstrapMachine.start();
  bootstrapMachine.subscribe(applyBootstrap);

  const root = el("section", { class: "login-page", "data-testid": "login-page" });
  root.append(
    el("header", { class: "login-header" }, undefined),
    toolbar,
    heading,
    form,
    errorBox,
    passkeySection,
    bootstrapSection,
    successBox,
  );
  // Header carries the app title.
  root.querySelector<HTMLElement>(".login-header")?.append(el("span", { "data-i18n": "app.title" }));

  container.append(root);

  // 首装引导入口只属于未初始化的盒子(naslo-fwob 收尾):wizard-first 路由
  // 接管了未初始化态,登录页只会出现在「已初始化或状态未知」——探测明确
  // 回答 initialized 时,这个入口是死按钮(已初始化的机器上 bootstrap 早
  // 被 PENDING-only 门拒绝),整段摘除;探测不可读(瞬态/旧二进制)不作
  // 证据,入口保留作逃生门,不猜状态。
  //
  // naslo-zofa1 收口:入口在探测应答前是扣住的(render() 与
  // bootstrapEntryAllowed 双门)——否则已初始化机器每次打开登录页都会先
  // 闪现一下这个入口、等探测回来才摘除(ojc5 只裁决了「最终不显示」)。
  // 应答后三态落地:initialized → 永不渲染;false(/login 直跳到未初始化
  // 盒,bootstrap 真实可用)与探测不可读(ojc5 逃生门)→ 渲染。不发明
  // 状态,只消除闪烁。
  let bootstrapEntryAllowed = false;
  void getPublicSetupState()
    .then((pub) => {
      if (pub.initialized === true) {
        if (bootstrapSection.isConnected) bootstrapSection.remove();
        return;
      }
      bootstrapEntryAllowed = true;
      render();
    })
    .catch(() => {
      bootstrapEntryAllowed = true;
      render();
    });

  /** Verbatim server refusal + the localized prefix; a present
   * retryAfterSeconds detail (503 SERVER_BUSY) is appended through the
   * catalog with the server's value substituted verbatim. */
  function refusalText(state: FormRuntime): string {
    const base = `${t("login.error.prefix")} ${state.errorCode} — ${state.errorMessage}`;
    if (state.retryAfterSeconds === "") return base;
    return `${base} ${t("login.error.retryAfter").replace("{seconds}", state.retryAfterSeconds)}`;
  }

  function renderRefusal(box: HTMLElement, state: FormRuntime): void {
    if (state.errorCode !== "") {
      box.textContent = refusalText(state);
      box.hidden = false;
    } else {
      box.hidden = true;
      box.textContent = "";
    }
  }

  /** Runs one form's submission through the single HTTP boundary. On
   * success the shared session store records the identity (its subscribe
   * re-renders) and the CALLER decides navigation; a refusal lands in
   * that form's own error box, verbatim. */
  function runSubmit<T>(
    runtime: FormRuntime,
    vars: T,
    mutationFn: (vars: T) => Promise<{ uid: string; name: string; role?: string }>,
    onError?: (err: ApiError) => boolean,
  ): void {
    runtime.submitting = true;
    runtime.errorCode = "";
    runtime.errorMessage = "";
    runtime.retryAfterSeconds = "";
    render();
    const observer = new MutationObserver(queryClient, { mutationFn })
    void observer
      .mutate(vars)
      .finally(() => observer.reset())
      .then((res) => {
        runtime.submitting = false;
        // The success box stays up; the router decides where to go next.
        // role (naslo-8rqx) rides the same response the identity does;
        // absent = older binary, the store keeps "" (consumers fail
        // closed) — the boot probe re-establishes it right after.
        sessionStore.getState().setEstablished(res.uid, res.name, res.role);
        opts.onAuthenticated?.();
      })
      .catch((err: unknown) => {
        runtime.submitting = false;
        if (isApiError(err)) {
          // A handled error (the TOTP stage switch) is a state change,
          // not a rendered refusal.
          if (onError?.(err) === true) return;
          runtime.errorCode = err.code;
          runtime.errorMessage = err.message;
          runtime.retryAfterSeconds = err.wire.details?.["retryAfterSeconds"] ?? "";
        } else {
          runtime.errorCode = "INTERNAL";
          runtime.errorMessage = String(err);
        }
        render();
      });
  }

  function render(): void {
    const established = sessionStore.getState().phase === "success";
    const locale = languageStore.getState().locale;
    applyI18n(root, locale);

    bootstrapToggle.textContent = bootstrapOpen
      ? t("login.bootstrap.hide")
      : t("login.bootstrap.toggle");

    const showForms = !established;
    form.hidden = !showForms;
    passkeySection.hidden = !showForms || !passkeySupported;
    // naslo-zofa1:入口双门——会话未建立(showForms)且探测已放行
    // (bootstrapEntryAllowed)。探测应答前扣住,已初始化机器零闪烁。
    bootstrapSection.hidden = !showForms || !bootstrapEntryAllowed;
    bootstrapForm.hidden = !showForms || !bootstrapOpen;

    // Stage visibility follows the TOTP stage, not a separate screen: the
    // credentials stay in their (hidden) inputs, the code field appears.
    nameLabel.hidden = totpStage;
    nameInput.hidden = totpStage;
    passwordLabel.hidden = totpStage;
    passwordInput.hidden = totpStage;
    totpLabel.hidden = !totpStage;
    totpInput.hidden = !totpStage;
    totpBack.hidden = !totpStage;

    submit.textContent = primary.submitting
      ? t("login.submitting")
      : totpStage ? t("login.totp.submit") : t("login.submit");
    submit.disabled = primary.submitting;
    passkeyButton.textContent = passkey.submitting
      ? t("login.passkey.submitting")
      : t("login.passkey.button");
    passkeyButton.disabled = passkey.submitting;
    bootSubmit.textContent = boot.submitting
      ? t("login.bootstrap.submitting")
      : t("login.bootstrap.submit");
    bootSubmit.disabled = boot.submitting;

    renderRefusal(errorBox, primary);
    renderRefusal(passkeyErrorBox, passkey);
    renderRefusal(bootErrorBox, boot);

    if (established) {
      successBox.textContent = t("login.success");
      successBox.hidden = false;
    } else {
      successBox.hidden = true;
      successBox.textContent = "";
    }
  }

  form.addEventListener("submit", (event) => {
    event.preventDefault();
    const vars: LoginRequest = {
      loginName: nameInput.value.trim(),
      password: passwordInput.value,
      ...(totpStage ? { totp: totpInput.value.trim() } : {}),
    };
    runSubmit(primary, vars, loginMutationFn, (err) => {
      // naslo-omjb: the branch reads the STABLE details.reason word first;
      // the verbatim message match is the compat fallback for answers
      // without the details channel. A tampered message must not break
      // the stage switch, and a message match must not be load-bearing.
      if (err.status !== 401 ||
        !(err.wire.details?.["reason"] === "second_factor_required" ||
          err.wire.message === "login: second factor required")) {
        return false;
      }
      totpStage = true;
      primary.errorCode = "";
      primary.errorMessage = "";
      render();
      totpInput.focus();
      return true;
    });
  });

  totpBack.addEventListener("click", () => {
    totpStage = false;
    primary.errorCode = "";
    primary.errorMessage = "";
    primary.retryAfterSeconds = "";
    render();
    nameInput.focus();
  });

  passkeyButton.addEventListener("click", () => {
    if (passkey.submitting) return;
    passkey.submitting = true;
    passkey.errorCode = "";
    passkey.errorMessage = "";
    passkey.retryAfterSeconds = "";
    render();
    // The assertion flow (options → navigator.credentials.get → verify)
    // is api/passkey.ts's passkeyLogin; the page owns only the state
    // machine. Success is the SAME contract as the password form: the
    // session store records the identity, the caller navigates. A refusal
    // lands verbatim in the passkey box — a WebAuthn user gesture that
    // timed out or was dismissed is a DOMException, presented as the
    // stable INTERNAL shape, never retried client-side.
    passkeyLogin()
      .then((res: LoginResponse) => {
        passkey.submitting = false;
        sessionStore.getState().setEstablished(res.uid, res.name, res.role);
        opts.onAuthenticated?.();
      })
      .catch((err: unknown) => {
        passkey.submitting = false;
        if (isApiError(err)) {
          passkey.errorCode = err.code;
          passkey.errorMessage = err.message;
          passkey.retryAfterSeconds = err.wire.details?.["retryAfterSeconds"] ?? "";
        } else {
          passkey.errorCode = "INTERNAL";
          passkey.errorMessage = String(err);
        }
        render();
      });
  });

  bootstrapForm.addEventListener("submit", (event) => {
    event.preventDefault();
    const vars: BootstrapRequest = { token: bootTokenInput.value.trim() };
    const password = bootPasswordInput.value;
    if (password !== "") vars.password = password;
    runSubmit(boot, vars, bootstrapMutationFn);
  });

  const unsubLanguage = languageStore.subscribe(() => {
    render();
  });
  const unsubTheme = themeStore.subscribe((state) => {
    applyTheme(state.theme);
  });
  const unsubSession = sessionStore.subscribe(() => {
    render();
  });

  // Initial paint.
  applyTheme(themeStore.getState().theme);
  render();

  return {
    root,
    destroy: () => {
      bootstrapMachine.stop();
      unsubLanguage();
      unsubTheme();
      unsubSession();
      langSelector.destroy();
      themeSelector.destroy();
      root.remove();
    },
  };
}
