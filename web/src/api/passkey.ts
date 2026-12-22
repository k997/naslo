/*
 * Typed calls over the passkey surface (internal/api/passkey.go, naslo-bnw
 * — WebAuthn 登录腿与管理面). This module composes the request paths and
 * DTOs — the HTTP wire shape (headers, envelope, CSRF) stays exclusively
 * in client.ts, and the base64url bridging between the server's wire JSON
 * and the browser's PublicKeyCredential API lives here as pure, unit-
 * tested helpers.
 *
 * Wire facts pinned against internal/api/passkey.go:
 *  - Both "options" endpoints answer the LIBRARY'S wire shape verbatim:
 *    {"publicKey": {...}} — exactly what navigator.credentials.create/get
 *    consumes once the base64url strings are decoded to BufferSource.
 *    The client never reshapes server options (the domain is the sole
 *    interpreter of the WebAuthn wire).
 *  - The verify/enable envelopes carry the browser's credential JSON in a
 *    sub-object ("credential") verbatim; the server strict-decodes the
 *    envelope and hands the sub-object to the WebAuthn library untouched.
 *  - setup and remove are reauth-gated (naslo-zhop): they ride
 *    requestSensitive with the account.passkey.setup / account.passkey.remove
 *    operation words, the session principal's own uid as target and the
 *    verb's intent ({} / {"id"}); enable stays a plain request (the
 *    attestation response cannot be pre-bound, the step-up rides the
 *    setup-issued ceremony).
 *  - POST /api/v1/login/passkey/verify: 401 is a per-request credential
 *    refusal, NOT session death (skip401Event — the login/asset same
 *    rationale as the password login, lesson NX-0455 exception channel).
 *    Success answers loginResponse {uid,name,sessionExpiresAt,role?} and
 *    issues the session+CSRF cookie pair (identical shapes to the
 *    password login; role is the naslo-8rqx projection — same semantics
 *    as api/auth.ts LoginResponse).
 */
import { request } from "./client.ts";
import { requestSensitive } from "./reauth.ts";
import { sessionStore } from "../store/session.ts";
import type { LoginResponse } from "./auth.ts";

/** POST /api/v1/login/passkey/options (internal/api/passkey.go). */
export const PASSKEY_LOGIN_OPTIONS_PATH = "/api/v1/login/passkey/options";
/** POST /api/v1/login/passkey/verify. */
export const PASSKEY_LOGIN_VERIFY_PATH = "/api/v1/login/passkey/verify";
/** POST /api/v1/account/passkey/setup. */
export const PASSKEY_SETUP_PATH = "/api/v1/account/passkey/setup";
/** POST /api/v1/account/passkey/enable. */
export const PASSKEY_ENABLE_PATH = "/api/v1/account/passkey/enable";
/** POST /api/v1/account/passkey/remove. */
export const PASSKEY_REMOVE_PATH = "/api/v1/account/passkey/remove";
/** GET /api/v1/account/passkeys. */
export const PASSKEY_LIST_PATH = "/api/v1/account/passkeys";

/** Reauth operation words for the self-service credential verbs
 * (internal/api/reauth.go, naslo-zhop). The ticket target is always the
 * session principal's own uid — the server refuses any other target. */
export const PASSKEY_SETUP_REAUTH_OPERATION = "account.passkey.setup";
export const PASSKEY_REMOVE_REAUTH_OPERATION = "account.passkey.remove";

/** The self-service reauth target: the signed-in principal's own uid from
 * the session store. An empty uid means the client never learned its
 * identity (no completed login in this store) — refuse rather than send a
 * ticket request the server is guaranteed to reject. */
function selfReauthTarget(): string {
  const uid = sessionStore.getState().uid;
  if (uid === "") {
    throw new Error("passkey: self-service reauthorization requires the session identity");
  }
  return uid;
}

/** Raw WebAuthn options as the server emits them: every binary member is
 * a base64url string (the library's wire encoding). */
export interface PublicKeyOptionsJSON {
  publicKey: Record<string, unknown>;
}

/** One enrolled passkey (GET /api/v1/account/passkeys projection; id is
 * the base64url credential id the remove face addresses). */
export interface PasskeyDevice {
  id: string;
  label: string;
  aaguid: string;
  transports: string[];
  backupEligible: boolean;
  backupState: boolean;
  signCount: number;
  createdAt: string;
  /** Empty string = never used. */
  lastUsedAt: string;
}

/** Passkey sign-in: fetch the server's assertion options, present them to
 * the authenticator through navigator.credentials.get(), and verify. The
 * pure steps are exported for unit tests; this function is the only
 * place the login UI needs. */
export async function passkeyLogin(
  opts: { signal?: AbortSignal } = {},
): Promise<LoginResponse> {
  const options = await passkeyLoginOptions(opts);
  const credential = await navigator.credentials.get({
    publicKey: decodePublicKeyOptions(options.publicKey),
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
  if (credential === null || !(credential instanceof PublicKeyCredential)) {
    throw new DOMException("the authenticator returned no credential", "NotAllowedError");
  }
  return passkeyLoginVerify({ credential: serializeAssertionCredential(credential) }, opts);
}

/** POST /api/v1/login/passkey/options. */
export async function passkeyLoginOptions(
  opts: { signal?: AbortSignal } = {},
): Promise<PublicKeyOptionsJSON> {
  return request<PublicKeyOptionsJSON>(PASSKEY_LOGIN_OPTIONS_PATH, {
    method: "POST",
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** POST /api/v1/login/passkey/verify — skip401Event: this endpoint's 401
 * is a credential refusal, not session death (same per-endpoint exception
 * channel as the password login). */
export async function passkeyLoginVerify(
  body: { credential: Record<string, unknown> },
  opts: { signal?: AbortSignal } = {},
): Promise<LoginResponse> {
  return request<LoginResponse>(PASSKEY_LOGIN_VERIFY_PATH, {
    method: "POST",
    jsonBody: body,
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
    skip401Event: true,
  });
}

/** POST /api/v1/account/passkey/setup (session-gated + reauth ticket,
 * naslo-zhop: starting a binding requires a fresh-credential proof; the
 * ticket intent is {} — this verb has no request body). */
export async function passkeySetup(
  opts: { signal?: AbortSignal } = {},
): Promise<PublicKeyOptionsJSON> {
  return requestSensitive<PublicKeyOptionsJSON>(PASSKEY_SETUP_PATH, {
    method: "POST",
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  }, PASSKEY_SETUP_REAUTH_OPERATION, selfReauthTarget(), {});
}

/** POST /api/v1/account/passkey/enable (session-gated). The credential
 * sub-object rides VERBATIM — the server's library is the sole parser. */
export interface PasskeyEnableResponse {
  enabled: boolean;
  credentialId: string;
  credentialEpoch: number;
}

export async function passkeyEnable(
  label: string,
  credential: Record<string, unknown>,
  opts: { signal?: AbortSignal } = {},
): Promise<PasskeyEnableResponse> {
  return request<PasskeyEnableResponse>(PASSKEY_ENABLE_PATH, {
    method: "POST",
    jsonBody: { label, credential },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

/** POST /api/v1/account/passkey/remove (session-gated + reauth ticket,
 * naslo-zhop: the device-loss recovery face needs no proof from the lost
 * device, but it does need a fresh-credential proof; the ticket binds the
 * exact {"id"} intent). */
export interface PasskeyRemoveResponse {
  removed: boolean;
  credentialEpoch: number;
}

export async function passkeyRemove(
  id: string,
  opts: { signal?: AbortSignal } = {},
): Promise<PasskeyRemoveResponse> {
  const intent = { id };
  return requestSensitive<PasskeyRemoveResponse>(PASSKEY_REMOVE_PATH, {
    method: "POST",
    jsonBody: intent,
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  }, PASSKEY_REMOVE_REAUTH_OPERATION, selfReauthTarget(), intent);
}

/** GET /api/v1/account/passkeys (session-gated). */
export async function passkeyList(
  opts: { signal?: AbortSignal } = {},
): Promise<{ passkeys: PasskeyDevice[] }> {
  return request<{ passkeys: PasskeyDevice[] }>(PASSKEY_LIST_PATH, {
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
}

// ——— base64url bridging (pure, unit-tested) ————————————————————————

/** Decodes a base64url string (with or without padding) to bytes. */
export function base64UrlToBytes(value: string): Uint8Array {
  const normalized = value.replace(/-/g, "+").replace(/_/g, "/");
  const padded = normalized + "=".repeat((4 - (normalized.length % 4)) % 4);
  const binary = atob(padded);
  const out = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) out[i] = binary.charCodeAt(i);
  return out;
}

/** Encodes bytes to base64url (no padding — the server/library wire form). */
export function bytesToBase64Url(bytes: Uint8Array): string {
  let binary = "";
  for (const b of bytes) binary += String.fromCharCode(b);
  return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

/** Turns the server's creation/assertion options JSON into the object
 * navigator.credentials expects: every base64url string member that the
 * WebAuthn spec defines as BufferSource is decoded in place. The known
 * members are enumerated explicitly — unknown members pass through
 * untouched (server-owned options are never reshaped). */
export function decodePublicKeyOptions(
  options: Record<string, unknown>,
): PublicKeyCredentialCreationOptions | PublicKeyCredentialRequestOptions {
  const decoded: Record<string, unknown> = { ...options };
  // Members shared by both option shapes.
  for (const path of [
    ["challenge"],
    ["user", "id"],
    ["excludeCredentials", "id"],
    ["allowCredentials", "id"],
  ]) {
    decodeAtPath(decoded, path);
  }
  return decoded as unknown as
    | PublicKeyCredentialCreationOptions
    | PublicKeyCredentialRequestOptions;
}

/** Decodes one dotted path of base64url members; an array mid-path
 * descends into every element (excludeCredentials/allowCredentials
 * lists). */
function decodeAtPath(target: Record<string, unknown>, segments: string[]): void {
  walk(target, segments, 0);
}

function walk(node: Record<string, unknown>, segments: string[], depth: number): void {
  const key = segments[depth];
  if (key === undefined) return;
  const value = node[key];
  if (value === undefined || value === null) return;
  if (depth === segments.length - 1) {
    if (typeof value === "string") {
      node[key] = base64UrlToBytes(value);
      return;
    }
    if (Array.isArray(value)) {
      node[key] = value.map((entry) =>
        entry !== null && typeof entry === "object"
          ? decodeCredentialDescriptor(entry as Record<string, unknown>)
          : entry,
      );
    }
    return;
  }
  if (Array.isArray(value)) {
    for (const entry of value) {
      if (entry !== null && typeof entry === "object") {
        walk(entry as Record<string, unknown>, segments, depth + 1);
      }
    }
    return;
  }
  if (typeof value === "object") {
    walk(value as Record<string, unknown>, segments, depth + 1);
  }
}

/** Decodes the `id` of a descriptor entry ({type, id, transports?}). */
function decodeCredentialDescriptor(
  entry: Record<string, unknown>,
): Record<string, unknown> {
  const out = { ...entry };
  if (typeof out["id"] === "string") out["id"] = base64UrlToBytes(out["id"]);
  return out;
}

/** Serializes a PublicKeyCredential from credentials.create() into the
 * registration JSON the server's envelope expects (response members the
 * WebAuthn spec defines, base64url-encoded; unknown/absent members are
 * omitted, never invented). The attestation response's optional members
 * are getter-based in current DOM typings; each getter result is carried
 * only when the authenticator produced it. */
export function serializeCreationCredential(
  credential: PublicKeyCredential,
): Record<string, unknown> {
  const response = credential.response as AuthenticatorAttestationResponse;
  const attestation: Record<string, unknown> = {
    clientDataJSON: bytesToBase64Url(new Uint8Array(response.clientDataJSON)),
    attestationObject: bytesToBase64Url(new Uint8Array(response.attestationObject)),
  };
  if (typeof response.getTransports === "function") {
    const transports = response.getTransports();
    if (transports.length > 0) attestation["transports"] = [...transports];
  }
  if (typeof response.getPublicKey === "function") {
    const publicKey = response.getPublicKey();
    if (publicKey !== null) {
      attestation["publicKey"] = bytesToBase64Url(new Uint8Array(publicKey));
      if (typeof response.getPublicKeyAlgorithm === "function") {
        attestation["publicKeyAlgorithm"] = response.getPublicKeyAlgorithm();
      }
    }
  }
  if (typeof response.getAuthenticatorData === "function") {
    const authData = response.getAuthenticatorData();
    if (authData !== null && authData !== undefined) {
      attestation["authenticatorData"] = bytesToBase64Url(new Uint8Array(authData));
    }
  }
  return {
    id: credential.id,
    rawId: bytesToBase64Url(new Uint8Array(credential.rawId)),
    type: credential.type,
    response: attestation,
    clientExtensionResults: {},
  };
}

/** Serializes a PublicKeyCredential from credentials.get() into the
 * assertion JSON the server's envelope expects. userHandle is null for
 * non-discoverable credentials; the passkey login requires it, so a null
 * handle is carried as null and the server refuses with its single
 * public answer (never a client-side guess). */
export function serializeAssertionCredential(
  credential: PublicKeyCredential,
): Record<string, unknown> {
  const response = credential.response as AuthenticatorAssertionResponse;
  return {
    id: credential.id,
    rawId: bytesToBase64Url(new Uint8Array(credential.rawId)),
    type: credential.type,
    response: {
      authenticatorData: bytesToBase64Url(new Uint8Array(response.authenticatorData)),
      clientDataJSON: bytesToBase64Url(new Uint8Array(response.clientDataJSON)),
      signature: bytesToBase64Url(new Uint8Array(response.signature)),
      userHandle:
        response.userHandle === null
          ? null
          : bytesToBase64Url(new Uint8Array(response.userHandle)),
    },
    clientExtensionResults: {},
  };
}
