/*
 * Typed calls over the password login surface (internal/api/auth.go,
 * POST /api/v1/login — naslo-aja wire, naslo-3oc web leg) and the
 * self-service logout face (internal/api/logout.go, POST /api/v1/logout —
 * naslo-0t4.5.1 backend, naslo-zy54 web leg). This module composes the
 * request path and DTOs — the HTTP wire shape (headers, envelope, CSRF)
 * stays exclusively in client.ts.
 */
import { request, raise401Event } from "./client.ts";

/** POST /api/v1/login (internal/api/auth.go LoginPath). */
export const LOGIN_PATH = "/api/v1/login";

/** POST /api/v1/logout (internal/api/logout.go LogoutPath). */
export const LOGOUT_PATH = "/api/v1/logout";

/** Request body (internal/api/auth.go loginRequest): strict-decoded
 * server-side (unknown fields / duplicates / trailing data = 422), so
 * the client sends exactly these two fields and nothing else. */
export interface LoginRequest {
  loginName: string;
  password: string;
  /** The TOTP second-factor code (auth.go loginRequest.totp): present
   * only on the SECOND leg of a two-stage sign-in — the stage-one 401
   * (details.reason "second_factor_required" on the fixed anti-enumera-
   * tion envelope, naslo-omjb) is what tells the client this principal
   * has an ACTIVE factor. The client never sends a guessed code
   * pre-emptively. */
  totp?: string;
}

/** Response (internal/api/auth.go loginResponse): projects the bootstrap
 * response's identity fields plus the principal's product role; the raw
 * session token never crosses the body — it rides the Set-Cookie
 * (naslo_session), issued alongside the readable naslo_csrf (auth.go step
 * 7/8, same cookie shapes as bootstrap).
 *
 * role (naslo-8rqx): "ADMIN" | "USER" — the same two-value vocabulary the
 * identity domain owns; a presentation FACT for trimming admin-only UI
 * (architecture.md §11.1), not a grant: every admin verb is still gated
 * per request server-side. Optional because an assembly without the role
 * source omits the field (honest absence) — consumers treat absent as
 * non-admin (fail-closed). */
export interface LoginResponse {
  uid: string;
  name: string;
  sessionExpiresAt: string;
  role?: string;
}

/**
 * Password login — the daily path (architecture.md §11.2 multi-NAS
 * switching lands here).
 *
 * Wire facts pinned against internal/api/auth.go:
 *  - The 401 refusal (UNAUTHORIZED "login: invalid credentials") is ONE
 *    byte-identical envelope for unknown login name, no local
 *    credentials, lifecycle refusal and wrong password — anti-
 *    enumeration by construction; the UI presents it verbatim and never
 *    tries to tell the cases apart.
 *  - Backlog gate: when the retry backoff has not elapsed the endpoint
 *    answers 503 SERVER_BUSY with details.retryAfterSeconds (the one
 *    RETRY_READ refusal class — "wait and it heals"); the details map
 *    rides ApiError.wire verbatim for the caller to present.
 *  - skip401Event: this endpoint's 401 is a per-request credential
 *    refusal, NOT session death (lesson NX-0455's per-endpoint exception
 *    channel) — the login form must show it without the router tearing
 *    down the page. The request itself carries no session cookie, so the
 *    CSRF gate exempts it; client.ts still attaches a fresh
 *    Idempotency-Key, which the endpoint does not consult.
 */
export function login(
  body: LoginRequest,
  opts: { signal?: AbortSignal } = {},
): Promise<LoginResponse> {
  return request<LoginResponse>(LOGIN_PATH, {
    method: "POST",
    jsonBody: body,
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
    skip401Event: true,
  });
}

/**
 * Self-service logout — POST /api/v1/logout.
 *
 * Wire facts pinned against internal/api/logout.go:
 *  - 204 No Content on success; the session cookie AND the readable
 *    naslo_csrf companion are expired by the same response (Max-Age=0)
 *    — the browser drops them, so every later request is anonymous.
 *  - No session is NOT an error: the endpoint answers the same 204 with
 *    the cookies cleared (idempotent by design).
 *  - A store failure on the revoke leg is a typed refusal (INTERNAL
 *    envelope) — the server never answers 204 for a revoke that did not
 *    happen (写后必观察); the caller surfaces it in place.
 *  - CSRF: POST is unsafe-method gated; client.ts echoes naslo_csrf.
 *
 * Session semantics on success (naslo-zy54): the 204 itself is not a 401
 * refusal, but it IS session death — this wrapper fires the global 401
 * event (client.ts raise401Event) so the router tears the desktop down
 * and lands on the login page immediately, the same path any in-band 401
 * takes. No waiting for the next poll to be refused.
 *
 * A 401 refusal from the POST itself (session already dead server-side)
 * keeps the default in-band handling: request() fires the same event and
 * this promise rejects with the typed ApiError.
 */
export function logout(): Promise<void> {
  return request<void>(LOGOUT_PATH, { method: "POST" }).then(() => {
    raise401Event();
  });
}
