/*
 * Account password self-service client (naslo-vurw) — the signed-in
 * principal's own-password change face over internal/api/
 * account_password.go (that Go file is the single source of truth;
 * wire-pin tests in accountPassword.test.ts).
 *
 * Routes (account_password.go Handler):
 *
 *   POST /api/v1/account/password
 *       body {"currentPassword","newPassword"}
 *       → 200 {"credentialEpoch":number,"reloginRequired":true}
 *
 * Semantics pinned from the Go face (callers must not re-guess them):
 *   - success means EVERY session of this principal — INCLUDING the one
 *     this request rode on — is revoked server-side (credential epoch
 *     bump + revocation sweep). reloginRequired is constant true on the
 *     200; the client's next request answers 401 and the router's 401
 *     teardown takes over. Callers sign in again with the NEW password.
 *   - currentPassword is verified against the SAME login verification
 *     surface (equal-cost Argon2, decoy) — a wrong current password is
 *     the login face's fixed 401 "account: invalid credentials" and
 *     feeds the SAME login rate-limit ledger (loginName + peer IP);
 *     never blind-retry on it.
 *   - newPassword goes through the domain password policy (≥12 chars,
 *     ≤1024 UTF-8 bytes) → 422 SCHEMA_INVALID verbatim.
 *   - 503 SERVER_BUSY with details.retryAfterSeconds = login-limiter
 *     backoff; wait, do not hammer.
 * Typed refusals surface as ApiError with the server envelope verbatim
 * (client.ts); callers render them in place and never retry.
 */
import { request } from "./client.ts";

/** POST route literal (internal/api/account_password.go). */
export const ACCOUNT_PASSWORD_PATH = "/api/v1/account/password";

/** 200 body (field-for-field with api.accountPasswordResponse). */
export interface AccountPasswordChangeResult {
  credentialEpoch: number;
  reloginRequired: boolean;
}

/** POST /api/v1/account/password — change this principal's own
 * password. Resolves only on the 200 (every session, including this
 * one, is revoked: continue with a fresh sign-in using newPassword). */
export function changeAccountPassword(
  currentPassword: string,
  newPassword: string,
): Promise<AccountPasswordChangeResult> {
  return request<AccountPasswordChangeResult>(ACCOUNT_PASSWORD_PATH, {
    method: "POST",
    jsonBody: { currentPassword, newPassword },
    // A wrong currentPassword answers the login face's fixed 401
    // "account: invalid credentials" while the session stays alive —
    // a per-request credential re-check, NOT session death (NX-0455
    // exception channel). The success leg's session teardown is the
    // caller's EXPLICIT raise401Event (securityView.ts), never this
    // request's own 401 hook.
    skip401Event: true,
  });
}
