/*
 * Account session self-service client (naslo-hm4.3) — the sign-in session
 * view/revoke face over internal/api/account_sessions.go (naslo-0t4.5.5;
 * that Go file is the single source of truth, wire-pin tests in
 * accountSessions.test.ts).
 *
 * Routes (account_sessions.go Handler):
 *
 *   GET    /api/v1/account/sessions       → {sessions: [...]}
 *          The requesting principal's ACTIVE sessions, oldest-first
 *          (server order; the client never re-sorts). id is the 12-hex
 *          PREFIX of the persisted token hash — the full hash never
 *          crosses the wire; current marks the session this request
 *          arrived on.
 *   DELETE /api/v1/account/sessions/{id}  → 204 (no body)
 *          Revokes the prefix-matched ACTIVE session of THIS principal
 *          (principal scope is pinned server-side from the session
 *          cookie). Revoking the CURRENT session is that session's
 *          logout: the 204 stands, and every later request (including
 *          the list re-read) answers 401 — the router's 401 teardown
 *          takes over from there.
 *
 * Typed refusals pass through verbatim (client.ts envelope decoding):
 *   - unknown/dead id  → 404 NOT_FOUND "account: no such session"
 *     (ONE answer for both — no enumeration difference by design);
 *   - a prefix matching MULTIPLE sessions → 422 SCHEMA_INVALID
 *     ("auth: session id prefix matches multiple sessions; refuse to
 *     guess" — domain RevokeByHashPrefix; practically impossible at 48
 *     bits, still never revoked on a guess);
 *   - malformed prefix → 422 SCHEMA_INVALID;
 *   - dead/absent request session → 401 UNAUTHORIZED.
 * The UI renders these in place and never blind-retries.
 *
 * Registered scope facts (account_sessions.go header — NOT projected,
 * and this client deliberately offers no shapes for them): no revoke-all
 * route on this face (credential-change revocation propagates
 * server-side, auth.RevokePrincipalSessions), and no device/origin facts
 * on a session row — the projection is exactly
 * {id, current, issuedAt, idleExpiresAt, absoluteExpiresAt}.
 */
import { request } from "./client.ts";

/** GET /api/v1/account/sessions (internal/api/account_sessions.go route
 * literal). */
export const ACCOUNT_SESSIONS_PATH = "/api/v1/account/sessions";
/** DELETE /api/v1/account/sessions/{id} (route literal; {id} is the
 * 12-hex prefix selector). */
export const ACCOUNT_SESSION_PATH = "/api/v1/account/sessions/{id}";

/** One session row of the view face (field-for-field with
 * api.AccountSession, account_sessions.go). issuedAt / idleExpiresAt /
 * absoluteExpiresAt are the server's RFC3339 UTC timestamps — product
 * data, rendered verbatim, never reformatted into guesses. */
export interface AccountSession {
  id: string;
  current: boolean;
  issuedAt: string;
  idleExpiresAt: string;
  absoluteExpiresAt: string;
}

/** GET response envelope (account_sessions.go serveList). */
export interface AccountSessionsResponse {
  sessions: AccountSession[];
}

/** GET /api/v1/account/sessions — this principal's ACTIVE sessions,
 * oldest-first as the server answers. */
export function listAccountSessions(): Promise<AccountSessionsResponse> {
  return request<AccountSessionsResponse>(ACCOUNT_SESSIONS_PATH);
}

/** DELETE /api/v1/account/sessions/{id} — revoke one session by its id
 * prefix. Resolves undefined on the 204 (client.ts convention). Typed
 * refusals surface as ApiError with the server envelope verbatim; the
 * caller renders them in place (formatRefusal) and reloads the list —
 * never a blind retry. */
export function revokeAccountSession(id: string): Promise<void> {
  return request<void>(
    ACCOUNT_SESSION_PATH.replace("{id}", encodeURIComponent(id)),
    { method: "DELETE" },
  );
}
