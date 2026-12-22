/*
 * Account security self-service view (naslo-k1f1, architecture.md §12
 * 「认证包括口令、TOTP、Passkey…」+ 需求 §19) over THREE verified API
 * faces — each Go file is the wire contract; this file only renders:
 *
 *   - api/accountPassword.ts  (internal/api/account_password.go):
 *     POST /api/v1/account/password {"currentPassword","newPassword"}.
 *     Success revokes EVERY session including this one — after the
 *     success note we raise the session-death event so the router lands
 *     the login page (the same path a 401 takes; the user signs back in
 *     with the NEW password).
 *   - api/totp.ts             (internal/api/totp.go): status read +
 *     setup (NO ticket, naslo-zhop) + enable/disable (requestSensitive,
 *     account.totp.enable|disable, intent {}). Enable/disable success
 *     likewise revokes every session → same login-page landing. The
 *     status projection reports ACTIVE presence only — a PENDING seed is
 *     not an enrolled method, so "start setup" is always safe to offer.
 *   - api/passkey.ts          (internal/api/passkey.go): list + setup
 *     (requestSensitive) + enable(label, credential) + remove. The
 *     browser WebAuthn ceremony runs HERE (the only place besides login
 *     that touches navigator.credentials.create); a browser without
 *     WebAuthn renders an honest scope note, never a dead button.
 *
 * Honesty: typed refusals render verbatim in place (refusal.ts); the
 * password-confirm mismatch is the only client-side pre-check (it never
 * touches the wire). Exactly one submit per gesture, never a blind
 * retry. Every stable node carries a data-testid; copy lives in i18n.
 *
 * Lifecycle: the shell re-renders this view on locale switches; loops
 * carry seq guards and in-flight answers are dropped, never applied to
 * a stale view (sessionsView pattern). The sign-in sessions table stays
 * the closing subsection of this tab (it was the tab's original face).
 */
import { t, type CatalogKey } from "../../i18n.ts";
import { changeAccountPassword } from "../../api/accountPassword.ts";
import {
  totpStatus,
  totpSetup,
  totpEnable,
  totpDisable,
  type TotpSetup,
} from "../../api/totp.ts";
import {
  passkeyList,
  passkeySetup,
  passkeyEnable,
  passkeyRemove,
  decodePublicKeyOptions,
  serializeCreationCredential,
  type PasskeyDevice,
} from "../../api/passkey.ts";
import { raise401Event } from "../../api/client.ts";
import { notify } from "../../ui/notify.ts";
import { confirmDialog } from "../../ui/confirm.ts";
import { promptDialog } from "../../ui/prompt.ts";
import { el } from "../../ui/dom.ts";
import { errorBox, refuseOf, type Refusal } from "../../ui/refusal.ts";
import { pageHeader } from "../../ui/pageHeader.ts";
import { skeleton } from "../../ui/skeleton.ts";
import { renderSessionsView } from "./sessionsView.ts";

/** Renders the security view into `root` (called fresh on every tab
 * switch and locale change; the caller owns the node). */
export function renderSecurityView(root: HTMLElement): void {
  // Per-section sequence guards: each section's loader invalidates only
  // its own in-flight reads (a shared counter would let the passkey
  // load drop the TOTP status answer and vice versa).
  let totpSeq = 0;
  let passkeySeq = 0;
  // Password form state.
  let passwordBusy = false;
  let passwordError: Refusal | null = null;
  let passwordMismatch = false;
  // TOTP state machine: idle → (setup shown) → confirming.
  let totpActive: boolean | null = null; // null = status unknown
  let totpError: Refusal | null = null;
  let totpNotice = "";
  let totpSetupData: TotpSetup | null = null;
  let totpBusy = false;
  // Passkey state.
  let passkeys: PasskeyDevice[] = [];
  let passkeyListError: Refusal | null = null;
  let passkeyError: Refusal | null = null;
  let passkeyNotice = "";
  let passkeyBusy = false;
  let passkeyLoading = false;

  const webauthnSupported =
    typeof window.PublicKeyCredential === "function";

  // Section containers: each section renders into its OWN element and
  // re-renders ALONE. A whole-root render on every async read would wipe
  // a half-typed form (the status/passkey reads settle whenever the
  // network says so) — the password inputs are created once per view
  // mount and their values survive other sections' updates.
  const passwordArea = el("div");
  const totpArea = el("div");
  const passkeyArea = el("div");
  // The sign-in sessions face stays the closing subsection. It renders
  // into its OWN container mounted once: renderSessionsView clears its
  // root on every internal render, and this view's status/notice
  // re-renders must not re-mount (and re-fetch) it.
  const sessionsArea = el("div", { "data-testid": "security-sessions-area" });

  function render(): void {
    root.replaceChildren();
    root.append(pageHeader("security.title", {}));
    renderPasswordSection();
    renderTotpSection();
    renderPasskeySection();
    root.append(passwordArea, totpArea, passkeyArea, sessionsArea);
  }

  /** Re-renders one section in place (its container only). */
  function renderSection(area: HTMLElement, draw: (target: HTMLElement) => void): void {
    draw(area);
  }

  // ——— password ——————————————————————————————————————————————

  function renderPasswordSection(): void {
    renderSection(passwordArea, drawPasswordSection);
  }

  function drawPasswordSection(area: HTMLElement): void {
    // Preserve whatever the user already typed (the mismatch re-render
    // must not clear the form).
    const prev = area.querySelector<HTMLInputElement>("input");
    const typed: string[] = [];
    if (prev !== null) {
      for (const input of area.querySelectorAll<HTMLInputElement>("input")) typed.push(input.value);
    }
    area.replaceChildren();
    const section = el("div", { class: "settings-subsection", "data-testid": "security-password" });
    section.append(el("h3", { "data-i18n": "security.password.title" }, t("security.password.title")));

    const current = el("input", { type: "password", autocomplete: "current-password",
      "data-testid": "security-password-current" });
    const next = el("input", { type: "password", autocomplete: "new-password",
      "data-testid": "security-password-new" });
    const confirm = el("input", { type: "password", autocomplete: "new-password",
      "data-testid": "security-password-confirm" });
    const fields: ReadonlyArray<{ labelKey: CatalogKey; input: HTMLInputElement; testid: string }> = [
      { labelKey: "security.password.current", input: current, testid: "security-password-current-label" },
      { labelKey: "security.password.new", input: next, testid: "security-password-new-label" },
      { labelKey: "security.password.confirm", input: confirm, testid: "security-password-confirm-label" },
    ];
    for (const f of fields) {
      const l = el("label", { class: "settings-label settings-check", "data-testid": f.testid });
      l.append(el("span", { "data-i18n": f.labelKey }, t(f.labelKey)), f.input);
      section.append(l);
    }

    if (passwordMismatch) {
      section.append(el("p", { class: "settings-empty", "data-testid": "security-password-mismatch",
        "data-i18n": "security.password.mismatch" }, t("security.password.mismatch")));
    }
    if (passwordError !== null) {
      section.append(errorBox("security-password-error", passwordError));
    }

    const submit = el("button", { type: "button", class: "settings-action",
      "data-testid": "security-password-submit" },
    passwordBusy ? t("security.password.submitting") : t("security.password.submit"));
    submit.disabled = passwordBusy;
    submit.addEventListener("click", () => void submitPassword(current, next, confirm));
    const row = el("div", { class: "settings-formrow" });
    row.append(submit);
    section.append(row);

    section.append(el("p", { class: "settings-scope", "data-testid": "security-password-scope",
      "data-i18n": "security.password.scope" }, t("security.password.scope")));
    area.append(section);
    const inputs = area.querySelectorAll<HTMLInputElement>("input");
    inputs.forEach((input, i) => {
      input.value = typed[i] ?? "";
    });
  }

  async function submitPassword(
    current: HTMLInputElement,
    next: HTMLInputElement,
    confirm: HTMLInputElement,
  ): Promise<void> {
    if (passwordBusy) return;
    passwordError = null;
    if (next.value !== confirm.value) {
      passwordMismatch = true;
      renderPasswordSection();
      return;
    }
    passwordMismatch = false;
    passwordBusy = true;
    renderPasswordSection();
    try {
      await changeAccountPassword(current.value, next.value);
      passwordBusy = false;
      // Every session — including THIS one — is revoked server-side
      // (account_password.go semantics). The success note flashes and
      // the session-death event lands the login page; the user signs
      // back in with the NEW password.
      notify(t("security.password.changed"));
      raise401Event();
    } catch (e) {
      passwordBusy = false;
      passwordError = refuseOf(e);
      renderPasswordSection();
    }
  }

  // ——— TOTP ——————————————————————————————————————————————————

  function renderTotpSection(): void {
    renderSection(totpArea, drawTotpSection);
  }

  function drawTotpSection(area: HTMLElement): void {
    area.replaceChildren();
    const section = el("div", { class: "settings-subsection", "data-testid": "security-totp" });
    section.append(el("h3", { "data-i18n": "security.totp.title" }, t("security.totp.title")));

    if (totpActive === null && totpError === null) {
      section.append(skeleton("security-totp-loading", { rows: 1 }));
      area.append(section);
      return;
    }
    if (totpError !== null) section.append(errorBox("security-totp-error", totpError));
    if (totpNotice !== "") {
      section.append(el("p", { class: "settings-empty", "data-testid": "security-totp-notice",
        "data-i18n": totpNotice as CatalogKey }, t(totpNotice as CatalogKey)));
    }

    const statusBadge = el("span", { class: "settings-badge", "data-testid": "security-totp-status" },
    totpActive === true ? t("security.totp.status.active") : t("security.totp.status.inactive"));
    section.append(statusBadge);

    if (totpSetupData !== null) {
      const secretRow = el("p", { class: "settings-scope", "data-testid": "security-totp-secret-label" });
      secretRow.append(
        el("span", { "data-i18n": "security.totp.secretLabel" }, t("security.totp.secretLabel")),
        el("span", { class: "settings-mono", "data-testid": "security-totp-secret" }, totpSetupData.secret),
      );
      section.append(secretRow);
      const uriRow = el("p", { class: "settings-scope", "data-testid": "security-totp-uri-label" });
      uriRow.append(
        el("span", { "data-i18n": "security.totp.uriLabel" }, t("security.totp.uriLabel")), " ",
        el("a", { class: "settings-mono", href: totpSetupData.otpauthUri,
          "data-testid": "security-totp-uri" }, totpSetupData.otpauthUri),
      );
      section.append(uriRow);
      section.append(el("p", { class: "settings-scope", "data-i18n": "security.totp.setupHint" },
        t("security.totp.setupHint")));

      const code = el("input", { type: "text", inputmode: "numeric", maxlength: "6",
        autocomplete: "one-time-code", "data-testid": "security-totp-code" });
      const codeLabel = el("label", { class: "settings-label settings-check" });
      codeLabel.append(el("span", { "data-i18n": "security.totp.codeLabel" }, t("security.totp.codeLabel")), code);
      section.append(codeLabel);

      const confirmBtn = el("button", { type: "button", class: "settings-action",
        "data-testid": "security-totp-confirm" },
      totpBusy ? t("security.totp.confirming") : t("security.totp.confirm"));
      confirmBtn.disabled = totpBusy;
      confirmBtn.addEventListener("click", () => void confirmTotp(code.value));
      const actions = el("div", { class: "settings-formrow" });
      actions.append(confirmBtn);
      section.append(actions);
    } else if (totpActive === true) {
      section.append(el("p", { class: "settings-scope", "data-testid": "security-totp-disable-hint",
        "data-i18n": "security.totp.disableHint" }, t("security.totp.disableHint")));
      const code = el("input", { type: "text", inputmode: "numeric", maxlength: "6",
        autocomplete: "one-time-code", "data-testid": "security-totp-code" });
      const codeLabel = el("label", { class: "settings-label settings-check" });
      codeLabel.append(el("span", { "data-i18n": "security.totp.codeLabel" }, t("security.totp.codeLabel")), code);
      section.append(codeLabel);

      const disableBtn = el("button", { type: "button",
        class: "settings-action settings-action-danger", "data-testid": "security-totp-disable" },
      totpBusy ? t("security.totp.disabling") : t("security.totp.disable"));
      disableBtn.disabled = totpBusy;
      disableBtn.addEventListener("click", () => void disableTotp(code.value));
      const actions = el("div", { class: "settings-formrow" });
      actions.append(disableBtn);
      section.append(actions);
    } else {
      const setupBtn = el("button", { type: "button", class: "settings-action",
        "data-testid": "security-totp-setup" },
      totpBusy ? t("security.totp.setting") : t("security.totp.setup"));
      setupBtn.disabled = totpBusy;
      setupBtn.addEventListener("click", () => void startTotpSetup());
      const actions = el("div", { class: "settings-formrow" });
      actions.append(setupBtn);
      section.append(actions);
    }
    area.append(section);
  }

  async function startTotpSetup(): Promise<void> {
    if (totpBusy) return;
    totpBusy = true;
    totpError = null;
    renderTotpSection()
    try {
      const setup = await totpSetup();
      totpSetupData = setup;
    } catch (e) {
      totpError = refuseOf(e);
    }
    totpBusy = false;
    renderTotpSection()
  }

  async function confirmTotp(code: string): Promise<void> {
    if (totpBusy) return;
    totpBusy = true;
    totpError = null;
    renderTotpSection()
    try {
      await totpEnable(code);
      totpBusy = false;
      totpSetupData = null;
      // Every session is revoked (totp.go enable semantics) — land the
      // login page; the user signs back in WITH a code from now on.
      notify(t("security.totp.enabledDone"));
      raise401Event();
    } catch (e) {
      totpBusy = false;
      totpError = refuseOf(e);
      renderTotpSection()
    }
  }

  async function disableTotp(code: string): Promise<void> {
    if (totpBusy) return;
    totpBusy = true;
    totpError = null;
    renderTotpSection()
    try {
      await totpDisable(code);
      totpBusy = false;
      // Same whole-principal revocation; sign back in password-only.
      notify(t("security.totp.disabledDone"));
      raise401Event();
    } catch (e) {
      totpBusy = false;
      totpError = refuseOf(e);
      renderTotpSection()
    }
  }

  async function loadTotpStatus(): Promise<void> {
    const mine = ++totpSeq;
    try {
      const res = await totpStatus();
      if (mine !== totpSeq) return;
      totpActive = res.active;
      totpError = null;
    } catch (e) {
      if (mine !== totpSeq) return;
      totpError = refuseOf(e);
    }
    renderTotpSection()
  }

  // ——— passkeys —————————————————————————————————————————————

  function renderPasskeySection(): void {
    renderSection(passkeyArea, drawPasskeySection);
  }

  function drawPasskeySection(area: HTMLElement): void {
    area.replaceChildren();
    const section = el("div", { class: "settings-subsection", "data-testid": "security-passkeys" });
    section.append(el("h3", { "data-i18n": "security.passkey.title" }, t("security.passkey.title")));
    section.append(el("p", { class: "settings-scope", "data-testid": "security-passkeys-scope",
      "data-i18n": "security.passkey.scope" }, t("security.passkey.scope")));

    if (passkeyNotice !== "") {
      section.append(el("p", { class: "settings-empty", "data-testid": "security-passkeys-notice",
        "data-i18n": passkeyNotice as CatalogKey }, t(passkeyNotice as CatalogKey)));
    }
    if (passkeyError !== null) section.append(errorBox("security-passkeys-error", passkeyError));
    if (passkeyListError !== null) section.append(errorBox("security-passkeys-list-error", passkeyListError));

    if (!webauthnSupported) {
      section.append(el("p", { class: "settings-empty", "data-testid": "security-passkeys-unavailable",
        "data-i18n": "security.passkey.unavailable" }, t("security.passkey.unavailable")));
      area.append(section);
      return;
    }

    if (passkeyLoading && passkeys.length === 0 && passkeyListError === null) {
      section.append(skeleton("security-passkeys-loading", { rows: 1 }));
    } else if (passkeys.length > 0) {
      const table = el("table", { class: "settings-table", "data-testid": "security-passkeys-list" });
      const thead = el("thead");
      const headRow = el("tr");
      for (const key of ["security.passkey.col.label", "security.passkey.col.createdAt",
        "security.passkey.col.lastUsedAt", "security.passkey.col.remove"] as CatalogKey[]) {
        headRow.append(el("th", { "data-i18n": key }, t(key)));
      }
      thead.append(headRow);
      table.append(thead);
      const tbody = el("tbody");
      for (const p of passkeys) {
        const row = el("tr", { class: "settings-row", "data-testid": "security-passkey-row",
          "data-passkey-id": p.id });
        const removeBtn = el("button", { type: "button",
          class: "settings-action settings-action-danger", "data-testid": "security-passkey-remove" },
        t("security.passkey.remove"));
        removeBtn.disabled = passkeyBusy;
        removeBtn.addEventListener("click", () => void removePasskey(p));
        const actionCell = el("td", {});
        actionCell.append(removeBtn);
        row.append(
          el("td", {}, p.label),
          el("td", { class: "settings-mono" }, p.createdAt),
          el("td", { class: "settings-mono" }, p.lastUsedAt === "" ? t("security.passkey.neverUsed") : p.lastUsedAt),
          actionCell,
        );
        tbody.append(row);
      }
      table.append(tbody);
      section.append(table);
    } else if (!passkeyLoading && passkeyListError === null) {
      section.append(el("p", { class: "settings-empty", "data-testid": "security-passkeys-empty",
        "data-i18n": "security.passkey.empty" }, t("security.passkey.empty")));
    }

    const registerBtn = el("button", { type: "button", class: "settings-action",
      "data-testid": "security-passkey-register" },
    passkeyBusy ? t("security.passkey.registering") : t("security.passkey.register"));
    registerBtn.disabled = passkeyBusy;
    registerBtn.addEventListener("click", () => void registerPasskey());
    const actions = el("div", { class: "settings-formrow" });
    actions.append(registerBtn);
    section.append(actions);
    area.append(section);
  }

  async function registerPasskey(): Promise<void> {
    if (passkeyBusy) return;
    passkeyBusy = true;
    passkeyError = null;
    passkeyNotice = "";
    renderPasskeySection()
    try {
      // setup carries its own reauth ceremony (passkey.ts requestSensitive).
      const options = await passkeySetup();
      const credential = await navigator.credentials.create({
        publicKey: decodePublicKeyOptions(options.publicKey) as PublicKeyCredentialCreationOptions,
      });
      if (credential === null || !(credential instanceof PublicKeyCredential)) {
        throw new DOMException("the authenticator returned no credential", "NotAllowedError");
      }
      const label = await promptDialog({
        titleKey: "security.passkey.labelTitle",
        message: t("security.passkey.labelMessage"),
        labelKey: "security.passkey.labelPrompt",
        inputType: "text",
      });
      if (label === null || label.trim() === "") {
        passkeyBusy = false;
        passkeyNotice = "security.passkey.cancelled";
        renderPasskeySection()
        return;
      }
      await passkeyEnable(label.trim(), serializeCreationCredential(credential));
      passkeyBusy = false;
      passkeyNotice = "security.passkey.registered";
      await loadPasskeys();
    } catch (e) {
      passkeyBusy = false;
      // A cancelled browser ceremony is a quiet note, not a server
      // refusal — render its DOMException name honestly.
      if (e instanceof DOMException && e.name === "NotAllowedError") {
        passkeyNotice = "security.passkey.cancelled";
        renderPasskeySection()
        return;
      }
      passkeyError = refuseOf(e);
      renderPasskeySection()
    }
  }

  async function removePasskey(p: PasskeyDevice): Promise<void> {
    if (passkeyBusy) return;
    const ok = await confirmDialog({
      tier: "normal",
      titleKey: "confirm.normal.title",
      message: t("security.passkey.removeConfirm"),
    });
    if (!ok) return;
    passkeyBusy = true;
    passkeyError = null;
    passkeyNotice = "";
    renderPasskeySection()
    try {
      // remove carries its own reauth ceremony (device-loss recovery:
      // the proof comes from the CURRENT session, never the lost device).
      await passkeyRemove(p.id);
      passkeyBusy = false;
      passkeyNotice = "security.passkey.removed";
    } catch (e) {
      passkeyBusy = false;
      passkeyError = refuseOf(e);
    }
    await loadPasskeys();
  }

  async function loadPasskeys(): Promise<void> {
    const mine = ++passkeySeq;
    passkeyLoading = true;
    try {
      const res = await passkeyList();
      if (mine !== passkeySeq) return;
      passkeys = res.passkeys;
      passkeyListError = null;
    } catch (e) {
      if (mine !== passkeySeq) return;
      passkeyListError = refuseOf(e);
    } finally {
      if (mine === passkeySeq) {
        passkeyLoading = false;
        renderPasskeySection()
      }
    }
  }

  render();
  renderSessionsView(sessionsArea);
  void loadTotpStatus();
  void loadPasskeys();
}
