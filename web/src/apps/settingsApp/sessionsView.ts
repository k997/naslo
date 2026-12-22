/*
 * Sign-in sessions view (naslo-hm4.3, architecture.md §12) over
 * api/accountSessions.ts (internal/api/account_sessions.go — the wire
 * contract; this file only renders).
 *
 * Layout: one table — one row per ACTIVE session of the signed-in
 * principal, in the server's oldest-first order. Every cell is product
 * data rendered verbatim: the 12-hex id prefix (the persisted token hash
 * never crosses the wire), the current marker, and the three RFC3339 UTC
 * timestamps (issuedAt / idleExpiresAt / absoluteExpiresAt). No
 * client-side re-sorting, no date reformattering into guesses.
 *
 * Revoke semantics (server behavior, presented honestly): revoking the
 * CURRENT session is that session's logout — the 204 stands, the list
 * re-read answers 401, and the router's 401 teardown lands the login
 * page. A refused revoke (NOT_FOUND unknown/dead id, SCHEMA_INVALID
 * ambiguous/malformed prefix) renders verbatim in place and the list
 * re-reads — exactly one submit, never a blind retry (lessons:
 * 三态结果/不盲重试).
 *
 * Honesty: this API face projects single-session revoke only — no
 * revoke-all, and no device/origin facts on a row. Both scope facts
 * render as a scope note, never as invented controls (account_sessions.go
 * header convention).
 *
 * Lifecycle: the shell (settingsApp.ts) re-renders this view on locale
 * switches and drops it with the window; in-flight responses are dropped
 * by the seq guard, never applied to a stale view.
 */
import { t, type CatalogKey } from "../../i18n.ts";
import {
  listAccountSessions,
  revokeAccountSession,
  type AccountSession,
} from "../../api/accountSessions.ts";
import { notify } from "../../ui/notify.ts";
import { confirmDialog } from "../../ui/confirm.ts";
import { el } from "../../ui/dom.ts";
import { errorBox, refuseOf, type Refusal } from "../../ui/refusal.ts";
import { pageHeader } from "../../ui/pageHeader.ts";
import { skeleton } from "../../ui/skeleton.ts";

/** Renders the sign-in sessions view into `root` (called fresh on every
 * tab switch and locale change; the caller owns the node). */
export function renderSessionsView(root: HTMLElement): void {
  let sessions: AccountSession[] = [];
  let listError: Refusal | null = null;
  // The record of a REFUSED revoke (unknown/dead id, ambiguous prefix):
  // rendered above the refreshed list so the user sees what happened to
  // their own submit; cleared by the next revoke attempt.
  let revokeError: Refusal | null = null;
  let loading = false;
  let revokingId: string | null = null;
  let seq = 0;

  function render(): void {
    root.replaceChildren();
    renderList();
  }

  function renderList(): void {
    const reload = el("button", { type: "button", class: "settings-action",
      "data-testid": "account-sessions-reload", "data-i18n": "sessions.reload" },
    t("sessions.reload"));
    reload.addEventListener("click", () => void loadSessions());
    // naslo-9o28c: this view mounts as the closing subsection of the
    // security tab (securityView) — its head is a subsection head, not a
    // full page head.
    root.append(pageHeader("sessions.title", { level: 4, actions: [reload] }));

    if (loading && sessions.length === 0 && listError === null) {
      root.append(skeleton("account-sessions-loading", { rows: 3 }));
    }
    if (revokeError !== null) root.append(errorBox("account-sessions-revoke-error", revokeError));
    if (listError !== null) root.append(errorBox("account-sessions-error", listError));

    const table = el("table", { class: "settings-table", "data-testid": "account-sessions-list" });
    const thead = el("thead");
    const headRow = el("tr");
    const colKeys: CatalogKey[] = [
      "sessions.col.id",
      "sessions.col.current",
      "sessions.col.issuedAt",
      "sessions.col.idleExpiresAt",
      "sessions.col.absoluteExpiresAt",
    ];
    for (const key of colKeys) headRow.append(el("th", { "data-i18n": key }, t(key)));
    headRow.append(el("th", { "data-i18n": "sessions.revoke" }, t("sessions.revoke")));
    thead.append(headRow);
    table.append(thead);
    const tbody = el("tbody");
    for (const s of sessions) {
      const row = el("tr", { class: "settings-row", "data-testid": "account-session-row",
        "data-session-id": s.id });
      const currentCell = el("td", {});
      if (s.current) {
        currentCell.append(el("span", { class: "settings-badge",
          "data-testid": "account-session-current", "data-i18n": "sessions.currentBadge" },
        t("sessions.currentBadge")));
      }
      // naslo-9o28c: the raw session id is reference data, not a glance
      // fact — it folds into a collapsed inline details (same pattern as
      // the overview service uid fold); the row's readable cells stay.
      const idCell = el("td", { class: "settings-mono" });
      const idFold = el("details", { class: "settings-advanced",
        "data-testid": "account-session-id-fold" });
      idFold.append(
        el("summary", { "data-testid": "account-session-id-summary",
          "data-i18n": "sessions.idSummary" }, t("sessions.idSummary")),
        el("span", { class: "settings-mono", "data-testid": "account-session-id" }, s.id),
      );
      idCell.append(idFold);
      row.append(
        idCell,
        currentCell,
        el("td", { class: "settings-mono" }, s.issuedAt),
        el("td", { class: "settings-mono" }, s.idleExpiresAt),
        el("td", { class: "settings-mono" }, s.absoluteExpiresAt),
      );
      const revoking = revokingId === s.id;
      const revokeBtn = el("button", { type: "button",
        class: "settings-action settings-action-danger",
        "data-testid": "account-session-revoke" },
      revoking ? t("sessions.revoking") : t("sessions.revoke"));
      revokeBtn.disabled = revokingId !== null;
      revokeBtn.addEventListener("click", () => void revokeSession(s));
      const actionCell = el("td", {});
      actionCell.append(revokeBtn);
      row.append(actionCell);
      tbody.append(row);
    }
    table.append(tbody);
    root.append(table);

    if (sessions.length === 0 && listError === null && !loading) {
      root.append(el("p", { class: "settings-empty", "data-testid": "account-sessions-empty",
        "data-i18n": "sessions.empty" }, t("sessions.empty")));
    }
    root.append(el("p", { class: "settings-scope", "data-testid": "account-sessions-scope",
      "data-i18n": "sessions.scope" }, t("sessions.scope")));
  }

  async function revokeSession(s: AccountSession): Promise<void> {
    if (revokingId !== null) return;
    const ok = await confirmDialog({
      tier: "normal",
      titleKey: "confirm.normal.title",
      message: t("sessions.revoke.confirm"),
    });
    if (!ok) return;
    revokingId = s.id;
    revokeError = null;
    render();
    try {
      await revokeAccountSession(s.id);
      revokingId = null;
      // Includes the current session: that 204 IS the logout — the list
      // re-read below answers 401 and the router lands the login page.
      notify(t("sessions.revoked"));
    } catch (e) {
      revokingId = null;
      // Typed refusal verbatim (NOT_FOUND unknown/dead, SCHEMA_INVALID
      // ambiguous/malformed prefix, UNAUTHORIZED session already gone);
      // exactly one submit, the re-read refreshes the list, never a
      // blind retry.
      revokeError = refuseOf(e);
    }
    await loadSessions();
  }

  async function loadSessions(): Promise<void> {
    const mine = ++seq;
    loading = true;
    try {
      const res = await listAccountSessions();
      if (mine !== seq) return;
      sessions = res.sessions;
      listError = null;
    } catch (e) {
      if (mine !== seq) return;
      listError = refuseOf(e);
    } finally {
      if (mine === seq) {
        loading = false;
        render();
      }
    }
  }

  render();
  void loadSessions();
}
