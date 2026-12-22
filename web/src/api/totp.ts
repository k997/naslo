/*
 * TOTP self-service client (naslo-k1f1) — the signed-in principal's
 * second-factor bind/confirm/remove/status face over internal/api/totp.go
 * (that Go file is the single source of truth; wire-pin tests in
 * totp.test.ts).
 *
 * Routes (totp.go Handler):
 *
 *   GET  /api/v1/account/totp/status   → 200 {"active":boolean}
 *   POST /api/v1/account/totp/setup    → 200 {"secret","otpauthUri"}
 *   POST /api/v1/account/totp/enable   body {"code"}
 *                                      → 200 {"enabled":true,"credentialEpoch"}
 *   POST /api/v1/account/totp/disable  body {"code"}  → same shape
 *
 * Semantics pinned from the Go face (callers must not re-guess them):
 *   - setup needs NO reauth ticket (naslo-zhop: a PENDING seed is not an
 *     ACTIVE login method); enable/disable ride requestSensitive with
 *     the account.totp.enable / account.totp.disable operation words,
 *     the session principal's own uid as target and the ticket intent {}
 *     (a 6-digit code is a 30-second fact — it cannot be pre-bound).
 *   - SUCCESS on enable/disable means EVERY session of this principal —
 *     including the one this request rode on — is revoked (credential
 *     epoch bump); the response still arrives, the next request 401s and
 *     the caller must land the login page (sign back in WITH the code).
 *   - The status projection reports ACTIVE presence only; a PENDING seed
 *     is not an enrolled method (naslo-zhop) — active=false means a new
 *     setup is safe (the domain keeps the ACTIVE factor untouched).
 *   - A 6-digit schema miss answers 422 SCHEMA_INVALID verbatim; a wrong
 *     code answers 401 UNAUTHORIZED verbatim (in-session context, no
 *     anti-enumeration folding — totp.go order adjudication). That 401 is
 *     a per-request credential refusal, NOT session death: it rides the
 *     requestSensitive final leg, which is exempt from the global 401
 *     event (reauth.ts, NX-0455 exception channel) so the panel renders
 *     it in place. status/setup keep the event ARMED — their 401 can
 *     only be the session gate, i.e. real session death.
 * Typed refusals surface as ApiError with the server envelope verbatim
 * (client.ts); callers render them in place and never retry.
 */
import { request } from "./client.ts";
import { requestSensitive } from "./reauth.ts";
import { sessionStore } from "../store/session.ts";

/** GET route literal (internal/api/totp.go). */
export const TOTP_STATUS_PATH = "/api/v1/account/totp/status";
/** POST route literal (internal/api/totp.go). */
export const TOTP_SETUP_PATH = "/api/v1/account/totp/setup";
/** POST route literal (internal/api/totp.go). */
export const TOTP_ENABLE_PATH = "/api/v1/account/totp/enable";
/** POST route literal (internal/api/totp.go). */
export const TOTP_DISABLE_PATH = "/api/v1/account/totp/disable";

/** Reauth operation words for the self-service credential verbs
 * (internal/api/reauth.go). The ticket target is always the session
 * principal's own uid — the server refuses any other target. */
export const TOTP_ENABLE_REAUTH_OPERATION = "account.totp.enable";
export const TOTP_DISABLE_REAUTH_OPERATION = "account.totp.disable";

/** The self-service reauth target: the signed-in principal's own uid
 * (same contract as passkey.ts selfReauthTarget). */
function selfReauthTarget(): string {
  const uid = sessionStore.getState().uid;
  if (uid === "") {
    throw new Error("totp: self-service reauthorization requires the session identity");
  }
  return uid;
}

/** GET /api/v1/account/totp/status (session-gated). */
export async function totpStatus(
  opts: { signal?: AbortSignal } = {},
): Promise<{ active: boolean }> {
  return request<{ active: boolean }>(TOTP_STATUS_PATH, {
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** POST /api/v1/account/totp/setup (session-gated; NO reauth ticket —
 * naslo-zhop). The secret/URI pair is enrollment material: render it for
 * the pairing step, never persist or log it. */
export interface TotpSetup {
  secret: string;
  otpauthUri: string;
}

export async function totpSetup(
  opts: { signal?: AbortSignal } = {},
): Promise<TotpSetup> {
  return request<TotpSetup>(TOTP_SETUP_PATH, {
    method: "POST",
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** POST /api/v1/account/totp/enable (session-gated + reauth ticket).
 * Resolves only on the 200 — every session, including this one, is
 * revoked; continue with a fresh sign-in that includes the code. */
export interface TotpFactorChange {
  enabled: boolean;
  credentialEpoch: number;
}

export async function totpEnable(
  code: string,
  opts: { signal?: AbortSignal } = {},
): Promise<TotpFactorChange> {
  return requestSensitive<TotpFactorChange>(TOTP_ENABLE_PATH, {
    method: "POST",
    jsonBody: { code },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  }, TOTP_ENABLE_REAUTH_OPERATION, selfReauthTarget(), {});
}

/** POST /api/v1/account/totp/disable (session-gated + reauth ticket).
 * Same whole-principal session revocation as enable. */
export async function totpDisable(
  code: string,
  opts: { signal?: AbortSignal } = {},
): Promise<TotpFactorChange> {
  return requestSensitive<TotpFactorChange>(TOTP_DISABLE_PATH, {
    method: "POST",
    jsonBody: { code },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  }, TOTP_DISABLE_REAUTH_OPERATION, selfReauthTarget(), {});
}
