/*
 * Shell-level account/user menu (naslo-zy54): the desktop's logout entry
 * over POST /api/v1/logout (internal/api/logout.go). Until this component
 * the only logout path was Settings → Security → revoke the CURRENT
 * session — deep, and semantically a session-management act wearing a
 * logout costume.
 *
 * Scope discipline (the ticket's wording): the top bar gains a user menu
 * whose ONE action is sign-out. No identity projection in this batch —
 * the shell has no honest "who am I" read for a cookie-restored session
 * (sessionStore only carries identity for the login that happened in
 * THIS page load), and a user menu that guesses the principal would
 * violate the verbatim-data discipline. The menu stays action-only.
 *
 * Semantics:
 *  - Click fires api/auth.ts logout(): POST /api/v1/logout with the CSRF
 *    echo (client.ts). On 204 the wrapper fires the global 401 event —
 *    the router tears the desktop down and lands on the login page
 *    immediately (same path as any in-band 401; no 30s-poll wait).
 *  - A refusal (transport, 5xx, CSRF 403) renders in place per qna/07
 *    §I.2 — localized message by stable code, raw code/message folded
 *    into a "view details" region — and re-arms the button; never a
 *    blind retry (deterministic vs transient is the user's next click).
 *  - A 401 refusal from the POST itself tears the page down through the
 *    in-band event; this component then renders nothing (its DOM is
 *    being destroyed) — the login page is the answer.
 *  - The panel rides the shared shell-panel machinery (shellPanels.ts):
 *    one open panel on the bar, Zag popover owns aria/Escape/dismissal.
 */
import "../styles/shellpanels.css";
import "../styles/usermenu.css";
import { el } from "../ui/dom.ts";
import { languageStore, t, type CatalogKey } from "../i18n.ts";
import { isApiError, type ApiErrorCode } from "../api/client.ts";
import { logout } from "../api/auth.ts";
import { functionalIcon } from "../ui/icons/index.ts";
import { mountShellPopover } from "./shellPanels.ts";

/** §I.2: stable error codes plausible on this face map to a localized
 * message + suggested action; anything else falls to the verbatim
 * fallback (and always keeps the raw answer in the folded details). */
const ERROR_MESSAGE_KEYS: Partial<Record<ApiErrorCode, CatalogKey>> = {
  PERMISSION_DENIED: "usermenu.error.PERMISSION_DENIED",
  SERVER_BUSY: "usermenu.error.SERVER_BUSY",
  TIMEOUT: "usermenu.error.TIMEOUT",
  INTERNAL: "usermenu.error.INTERNAL",
};

export interface UserMenuHandles {
  destroy: () => void;
}

/**
 * Mounts the user menu: the shell button into `topBar`, the panel into
 * `shellRoot` (the positioned desktop root). Returns the destroy hook.
 */
export function mountUserMenu(topBar: HTMLElement, shellRoot: HTMLElement): UserMenuHandles {
  /** Bumped on destroy; async continuations from earlier generations are
   * dropped instead of rendering into a dead panel (the 401 teardown
   * path destroys this shell while a logout continuation may still be
   * settling). */
  let generation = 0;
  const mountedGeneration = generation;

  const button = el("button", {
    type: "button",
    class: "usermenu-button",
    "data-testid": "usermenu-button",
  });
  button.append(functionalIcon("user"));

  const panel = el("section", {
    class: "usermenu-panel",
    "data-testid": "usermenu-panel",
    hidden: "",
  });
  shellRoot.append(panel);
  topBar.append(button);

  const header = el("header", { class: "usermenu-header" });
  const title = el("h2", { class: "usermenu-title", "data-testid": "usermenu-title" });
  header.append(title);

  const body = el("div", { class: "usermenu-body" });
  const hint = el("p", { class: "usermenu-hint", "data-testid": "usermenu-hint" });
  const logoutButton = el("button", {
    type: "button",
    class: "usermenu-logout",
    "data-testid": "usermenu-logout",
  });
  const refusalHost = el("div", { class: "usermenu-refusal-host" });
  body.append(hint, logoutButton, refusalHost);
  panel.append(header, body);

  /** A logout POST in flight (button disabled meanwhile). */
  let pending = false;
  /** The last logout refusal (§I.2 presentation), cleared on re-try. */
  let refusal: { code: string; message: string } | null = null;

  function setButtonAria(): void {
    button.setAttribute("aria-label", t("usermenu.button.aria"));
    button.setAttribute("title", t("usermenu.button.aria"));
  }

  const shellPopover = mountShellPopover({
    key: "usermenu",
    trigger: button,
    panel,
    onOpenChange: () => {
      /* no open-state side effects: the one action reads no server state */
    },
  });

  function buildRefusalView(): HTMLElement {
    const box = el("details", {
      class: "usermenu-refusal",
      "data-testid": "usermenu-logout-refusal",
    });
    const known = refusal !== null
      ? ERROR_MESSAGE_KEYS[refusal.code as ApiErrorCode]
      : undefined;
    const line = known !== undefined
      ? t(known)
      : `${t("usermenu.error.prefix")} ${refusal?.code ?? ""} — ${refusal?.message ?? ""}`;
    box.append(el("span", { class: "usermenu-refusal-line" }, line));
    const details = el("div", { class: "usermenu-refusal-details" });
    details.append(
      el("code", {}, `code: ${refusal?.code ?? ""}`),
      el("code", {}, `message: ${refusal?.message ?? ""}`),
    );
    box.append(details, el("summary", {}, t("usermenu.error.details")));
    return box;
  }

  function render(): void {
    title.textContent = t("usermenu.title");
    panel.setAttribute("aria-label", t("usermenu.title"));
    setButtonAria();
    hint.textContent = t("usermenu.hint");
    logoutButton.replaceChildren(
      functionalIcon("log-out", { size: 16 }),
      el("span", {}, t("usermenu.logout")),
    );
    logoutButton.disabled = pending;
    refusalHost.replaceChildren(...(refusal !== null ? [buildRefusalView()] : []));
  }

  async function requestLogout(): Promise<void> {
    if (pending) return;
    pending = true;
    refusal = null;
    render();
    try {
      // 204 → api/auth.ts fires the global 401 event; the router tears
      // this shell (and this panel) down synchronously inside that
      // event. Nothing left to render here — the login page is the
      // answer, and a generation check guards any later continuation.
      await logout();
    } catch (err: unknown) {
      refusal = isApiError(err)
        ? { code: err.code, message: err.wire.message }
        : // Transport-level failure: the documented client-side
          // INTERNAL convention (never a fabricated server answer).
          { code: "INTERNAL", message: err instanceof Error ? err.message : String(err) };
    } finally {
      pending = false;
    }
    if (generation !== mountedGeneration) return;
    render();
  }

  logoutButton.addEventListener("click", () => {
    void requestLogout();
  });

  const unsubscribeLanguage = languageStore.subscribe(() => {
    render();
  });

  render();

  return {
    destroy: () => {
      shellPopover.destroy();
      generation += 1;
      unsubscribeLanguage();
      panel.remove();
      button.remove();
    },
  };
}
