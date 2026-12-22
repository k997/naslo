/*
 * Account preferences client (naslo-6sw6) — the signed-in principal's
 * look-and-feel face over internal/api/account_prefs.go (that Go file
 * is the single source of truth; wire-pin tests in prefs.test.ts).
 *
 * Routes (account_prefs.go Handler):
 *
 *   GET /api/v1/account/preferences
 *       → 200 {"locale":"en"|"zh","theme":<theme id>,
 *              "shortcutsEnabled":bool}
 *       No stored record answers the PRODUCT DEFAULTS (en / light /
 *       enabled — the same literals the local stores boot with); "never
 *       changed anything" is a state, not a 404.
 *   PUT /api/v1/account/preferences
 *       → 200 with the full stored projection. Partial update upsert:
 *       the body carries ONLY the fields to change; absent fields keep
 *       their current value (defaults when no record exists).
 *
 * Typed refusals pass through verbatim (client.ts envelope decoding):
 * unauthenticated → 401 UNAUTHORIZED (session gate, first gate of the
 * face); vocabulary violations (locale outside en/zh, theme id failing
 * the server shape `^[a-z][a-z0-9-]{0,31}$`) → 422 SCHEMA_INVALID;
 * unknown fields → 422 (the transport never accepts a declared
 * identity). Callers NEVER retry these.
 */
import { request } from "./client.ts";

/** GET/PUT route literal (internal/api/account_prefs.go). */
export const ACCOUNT_PREFERENCES_PATH = "/api/v1/account/preferences";

/** UI locale vocabulary (qna/07 §I.1: the en/zh set is pinned). */
export type PrefLocale = "en" | "zh";
/** Theme id (qna/07 §J): the server shape-validates
 * `^[a-z][a-z0-9-]{0,31}$` and does NOT own the catalog — the registry
 * lives client-side (theme.ts); an id this build does not know renders
 * the light base and keeps its stored value. */
export type PrefTheme = string;

/** One stored preference projection (field-for-field with
 * api.AccountPrefs, account_prefs.go). */
export interface AccountPreferences {
  locale: PrefLocale;
  theme: PrefTheme;
  shortcutsEnabled: boolean;
}

/** PUT body: fields to change only (undefined = keep current value). */
export interface AccountPreferencesPatch {
  locale?: PrefLocale;
  theme?: PrefTheme;
  shortcutsEnabled?: boolean;
}

/** GET /api/v1/account/preferences — this principal's stored look-
 * and-feel; product defaults when no record exists. */
export function getAccountPreferences(): Promise<AccountPreferences> {
  return request<AccountPreferences>(ACCOUNT_PREFERENCES_PATH);
}

/** PUT /api/v1/account/preferences — partial update upsert; resolves
 * with the full stored projection (写后必观察: the response is the
 * storage fact, not the request assumption). */
export function putAccountPreferences(patch: AccountPreferencesPatch): Promise<AccountPreferences> {
  return request<AccountPreferences>(ACCOUNT_PREFERENCES_PATH, {
    method: "PUT",
    jsonBody: patch,
  });
}
