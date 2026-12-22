/*
 * The single HTTP boundary of the naslo SPA (issue naslo-53j.1).
 * Every call the UI makes to nasd goes through request()/requestRaw()
 * here, so the wire contract lives in exactly one file:
 *
 *  1. CSRF double-submit (docs/lessons/identity-security.md §4): the
 *     app-shell-readable session cookie `naslo_csrf` (not HttpOnly, same
 *     convention as the legacy `nasd_csrf`) is echoed verbatim in the
 *     `X-CSRF-Token` header on every unsafe (state-changing) method.
 *     The server compares header vs cookie
 *     (subtle.ConstantTimeCompare); GET/HEAD never carry the header.
 *  2. Error envelope (internal/errs/errs.go): every refusal is
 *     {"error":{"code","message","details"}} and the HTTP status is fixed
 *     by the code (errs.Code.HTTPStatus()). The UI never invents reasons:
 *     it renders the server's answer verbatim (UIP discipline).
 *  3. Idempotency-Key: every mutation gets a key (crypto.randomUUID by
 *     default; callers pin a key explicitly for replay legs).
 *  4. If-Match: entity revision preconditions pass through verbatim.
 *  5. 401 event hook: a subscription list, NOT a hardcoded redirect — the
 *     app decides what an authz-epoch refusal means (session stores die,
 *     presenters re-render; see on401).
 *  6. requestRaw: byte-stream escape hatch (downloads/SSE) that shares
 *     the same envelope decoding but hands back the raw Response.
 *
 * Wire facts pinned against the Go backend as of naslo-2j9/448.1:
 *   - session cookie name: internal/api/setup.go SessionCookieName =
 *     "naslo_session" (Path=/api, Secure, HttpOnly, SameSite=Strict). The
 *     Path covers the versioned API and the product faces (/api/media,
 *     /api/photos) without riding along on root static assets
 *     (naslo-im5; every issuer — bootstrap setup.go:487, login auth.go:431,
 *     logout logout.go:73, passkey passkey.go:467 — writes the same "/api").
 *   - CSRF cookie/header pair: the Go CSRF middleware is landed as of
 *     naslo-f10 — internal/api/csrf.go CSRFCookieName = "naslo_csrf" /
 *     CSRFHeaderName = "X-CSRF-Token" (naming follows the legacy transport,
 *     Nexora internal/transport/auth_http.go: cookie `nasd_csrf`, header
 *     `X-CSRF-Token`, with the naslo cookie prefix applied). The gate
 *     applies to unsafe methods carrying a session cookie and answers ONE
 *     typed refusal (PERMISSION_DENIED, "api: CSRF validation failed");
 *     bootstrap issues the cookie alongside the session
 *     (internal/api/setup.go handleBootstrap, IssueCSRFCookie). The
 *     wire-pin test (client.test.ts) is the executable spec: if either
 *     side drifts, the pins go red by construction.
 *   - setup bootstrap body/response shape: internal/api/setup.go
 *     bootstrapRequest{token,password?} / bootstrapResponse{path,uid,
 *     name,sessionExpiresAt}.
 *   - error codes and their fixed statuses: internal/errs/errs.go
 *     (mirrored one-by-one in ApiErrorCode/ERROR_STATUS).
 */

/** The readable CSRF companion cookie (double-submit half, mirror of the
 * session cookie name convention in internal/api/setup.go). */
export const CSRF_COOKIE_NAME = "naslo_csrf";
/** Header that echoes the CSRF cookie on unsafe methods. */
export const CSRF_HEADER_NAME = "X-CSRF-Token";
/** Idempotency key header (one key per logical mutation). */
export const IDEMPOTENCY_HEADER_NAME = "Idempotency-Key";
/** Optimistic-concurrency precondition header (opaque revision token). */
export const IF_MATCH_HEADER_NAME = "If-Match";

/** Every error code the Go side can emit on the wire. Keep in lockstep:
 * the union mirrors the Declare/Define tables across internal/ (base table
 * in internal/errs/errs.go plus every domain's init declarations; statuses
 * are the Go HTTPStatus() values, mechanically extracted — naslo-kz5cj:
 * the hand-mirrored subset had already drifted; live codes like
 * STORAGE_QUOTA_EXCEEDED, the NETWORK_ family and the HELPER_ family
 * reached the browser only as a collapsed INTERNAL). The wire-pin test
 * asserts this union and the status table below stay pairwise consistent. */
export type ApiErrorCode =
  | "RESOURCE_VERSION_CONFLICT"
  | "DEPENDENCY_BLOCKED"
  | "ALREADY_EXISTS"
  | "OPERATION_IN_PROGRESS"
  | "NOT_FOUND"
  | "PERMISSION_DENIED"
  | "SCHEMA_INVALID"
  | "UNSUPPORTED"
  | "NOT_IMPLEMENTED"
  | "OBSERVATION_STALE"
  | "OPERATION_UNCERTAIN"
  | "PRECONDITION_REQUIRED"
  | "IDEMPOTENCY_KEY_REQUIRED"
  | "IDEMPOTENCY_KEY_REUSED"
  | "PAYLOAD_TOO_LARGE"
  | "MALFORMED_BODY"
  | "UNAUTHORIZED"
  | "UNSUPPORTED_MEDIA_TYPE"
  | "METHOD_NOT_ALLOWED"
  | "TIMEOUT"
  | "SERVER_BUSY"
  | "INTERNAL"
  // Upload pipeline codes (naslo-d9x.4; declared in
  // internal/domain/files/upload.go init, defined in internal/errs):
  | "CHUNK_OFFSET_CONFLICT"
  | "TARGET_OCCUPIED"
  | "QUOTA_EXCEEDED"
  | "STAGING_DRIFTED"
  // Files read-surface codes (naslo-d9x.3; declared in
  // internal/api/files.go init, defined in internal/errs):
  | "RESCAN_REQUIRED"
  | "OBJECT_TOKEN_EXPIRED"
  | "OBJECT_GONE"
  | "OBJECT_DRIFTED"
  | "RANGE_NOT_SATISFIABLE"
  | "RESTORE_CONFLICT"
  | "SNAPSHOT_UNSUPPORTED"
  // Storage destructive/migration domain codes (naslo-gnrp; declared in
  // internal/domain/storage destructive_gate.go / migration.go /
  // space_bindings.go init, defined in internal/errs — all 409 BLOCKED):
  // the destructive four-leg gate's identity legs (OBSERVATION_STALE, the
  // fourth leg, is registered above), migrate's refused destructive
  // switch and verify mismatch, and the unbound/external-space refusal.
  | "DEVICE_IDENTITY_MISMATCH"
  | "SYSTEM_DEVICE_PROTECTED"
  | "DEVICE_REFERENCED"
  | "MIGRATION_WRITE_WINDOW_OPEN"
  | "MIGRATION_VERIFY_FAILED"
  | "SPACE_NOT_MANAGED"
  // The migration adjudication face's refusal (naslo-62zc; declared in
  // internal/domain/storage/migration.go init, defined in internal/errs —
  // 409 BLOCKED): terminal rows are evidence and never revive, and a row
  // with an active runner in flight cannot be adjudicated concurrently.
  // Wired by the migrate panel's adjudicate entry (storageView.ts).
  | "MIGRATION_NOT_ADJUDICABLE"
  // Trash domain codes (naslo-5ms8; declared in internal/domain/files/
  // trash.go init, defined in internal/errs): all 409 Blocked.
  | "TRASH_DISABLED"
  | "TRASH_UNSETTLED"
  | "TRASH_NOT_ACTIVE"
  | "TRASH_DRIFT"
  // Protection external-registration/discovery capability refusal
  // (naslo-gc83; declared+defined in internal/domain/protection/external.go
  // init): the unwired external face's typed 409 — details.reason carries
  // the face's verbatim disable words (EXTERNAL_DISCOVERY_NOT_WIRED …).
  // In the union so the shared decoder keeps the code AND its details
  // byte-for-byte (externalDiscovery.ts's discipline).
  | "EXTERNAL_UNSUPPORTED"
  // ── naslo-kz5cj 补齐:以下为 Go 侧已 Declare/Define 而联合此前缺收的
  // 全部活线码(状态=Go HTTPStatus() 机械提取)。缺收时 decodeErrorEnvelope
  // 把它们折叠成 INTERNAL+「request failed with HTTP <status>」,服务端
  // 的拒绝词与 details 不可达,一线文案降级。 ──────────────────────────
  // 特权执行面(executil + helper + 宿主命令;经 Manager 面/操作结果透传):
  | "EXEC_ARGV_REJECTED" // 422
  | "EXEC_ENV_REJECTED" // 422
  | "EXEC_CANCELLED" // 503
  | "EXEC_KILLED" // 503
  | "EXEC_TIMEOUT" // 504
  | "EXEC_UNCERTAIN" // 503
  | "EXEC_START_FAILED" // 500
  | "EXEC_CLASS_UNREGISTERED" // 500
  | "ACTION_UNKNOWN" // 404
  | "HELPER_GATE_REFUSED" // 422 — details.reason 是封闭拒绝词表
  | "HELPER_IDENTITY_REFUSED" // 403
  | "HELPER_IN_USE" // 409
  | "HELPER_CONFIG_INVALID" // 500
  | "HELPER_GUARD_UNAVAILABLE" // 500
  | "INVOCATION_FAILED" // 500
  | "INVOCATION_UNCERTAIN" // 503
  | "HOST_COMMAND_FAILED" // 502
  // 存储与挂载域(Manager 面透传):
  | "MOUNT_TARGET_UNRESOLVED" // 409
  | "NESTED_MOUNTS" // 409
  | "OBJECT_UNREACHABLE" // 409
  | "MOUNT_BOUNDARY" // 403 — files 读面越界
  | "ARCHIVE_ESCAPE" // 403 — 归档成员逃逸
  | "STORAGE_QUOTA_EXCEEDED" // 507 — 空间配额闸(tus 最终 PATCH)
  | "INSTANCE_HELD" // 409 — sqlite 单实例护栏
  | "RECOVERY_REQUIRED" // 503 — 控制库不可用如现状
  | "POOL_BUSY" // 409
  | "POOL_IDENTITY_MISMATCH" // 409
  | "REMOTE_MOUNT_UNRESOLVED" // 409
  | "PROBE_UNAVAILABLE" // 503
  | "RESOURCE_CONFLICT" // 409
  | "IDENTITY_AMBIGUOUS" // 409 — storage 盘身份二义
  | "IMPORT_BLOCKED" // 409
  // 网络域(networkApp 主拒绝词汇,details.reason 携带 reason token):
  | "NETWORK_APPLY_BLOCKED" // 409
  | "NETWORK_INTENT_INVALID" // 422
  | "NETWORK_OBSERVATION_MALFORMED" // 502
  | "NETWORK_SOURCE_FAILED" // 502
  // 同步域(sync 引擎词):
  | "SOURCE_MISSING" // 404
  | "SOURCE_UNSTABLE" // 503
  | "DESTINATION_CHANGED" // 409
  | "DESTINATION_MISSING" // 409
  | "SFTP_HOST_KEY_MISMATCH" // 502
  | "LIFECYCLE_CONFLICT" // 409
  // 数据保护/恢复/升级:
  | "COMMIT_UNCERTAIN" // 503 — 上传 commit 三态
  | "RESTIC_HISTORY_UNKNOWN" // 409
  | "RESTIC_SOURCE_ERRORS" // 422
  | "CONFIG_ARCHIVE_INVALID" // 422
  | "CONFIG_ARCHIVE_TEST_INVALID" // 500
  | "RECOVERY_ARCHIVE_INVALID" // 422
  | "UPGRADE_PACKAGE_INVALID" // 422
  | "UPGRADE_FAILED" // 500
  // 应用/容器/系统设置:
  | "CONTAINER_ENGINE_UNSUPPORTED" // 422
  | "CONTAINER_RUNTIME_UNAVAILABLE" // 503
  | "CAPABILITY_UNSUPPORTED" // 501
  | "SETTING_INVALID" // 422
  | "PKG_CONFIRMATION_REQUIRED" // 409
  // 身份/引导/凭据:
  | "BOOTSTRAP_CLAIM_ESTABLISHED" // 409
  | "CREDENTIAL_INVALID" // 500
  | "SECRET_KEY_INVALID" // 500
  | "IDENTITY_CHANGED" // 409
  | "IDENTITY_DISPUTED" // 409
  | "IDENTITY_UNVERIFIED" // 409
  | "ALLOCATOR_FROZEN" // 503
  // 证书与配置保险库:
  | "CERT_MATERIAL_INVALID" // 422
  | "CERT_ANCHOR_DAMAGED" // 500
  | "CONFIG_VAULT_AUTH_FAILED" // 422
  | "CONFIG_VAULT_ENCRYPT_FAILED" // 422
  // 支持包授权:
  | "SUPPORT_GRANT_CONSUMED" // 410
  | "SUPPORT_GRANT_EXPIRED"; // 410

/** Code → fixed HTTP status, mirroring the Declare/Define table in
 * internal/errs/errs.go (unknown client-side codes map to 500 server-side;
 * a code outside this union is a wire drift, not a client decision). */
export const ERROR_STATUS: Record<ApiErrorCode, number> = {
  RESOURCE_VERSION_CONFLICT: 409,
  // Trash domain vocabulary (internal/domain/files/trash.go init: all
  // four are 409 Blocked; TRASH_DRIFT is the purge decision-set drift
  // word — delete-nothing, re-observe, re-confirm).
  TRASH_DISABLED: 409,
  TRASH_UNSETTLED: 409,
  TRASH_NOT_ACTIVE: 409,
  TRASH_DRIFT: 409,
  // Protection external face (internal/domain/protection/external.go):
  // 409 BLOCKED — a capability absence is the world's standing fact, not
  // a retry item (SNAPSHOT_UNSUPPORTED's family).
  EXTERNAL_UNSUPPORTED: 409,
  DEPENDENCY_BLOCKED: 409,
  ALREADY_EXISTS: 409,
  OPERATION_IN_PROGRESS: 409,
  NOT_FOUND: 404,
  PERMISSION_DENIED: 403,
  SCHEMA_INVALID: 422,
  UNSUPPORTED: 422,
  NOT_IMPLEMENTED: 501,
  OBSERVATION_STALE: 409,
  OPERATION_UNCERTAIN: 503,
  PRECONDITION_REQUIRED: 428,
  IDEMPOTENCY_KEY_REQUIRED: 400,
  IDEMPOTENCY_KEY_REUSED: 409,
  PAYLOAD_TOO_LARGE: 413,
  MALFORMED_BODY: 400,
  UNAUTHORIZED: 401,
  UNSUPPORTED_MEDIA_TYPE: 415,
  METHOD_NOT_ALLOWED: 405,
  TIMEOUT: 504,
  SERVER_BUSY: 503,
  INTERNAL: 500,
  // Upload pipeline statuses mirror internal/domain/files/upload.go:
  // CHUNK_OFFSET_CONFLICT/TARGET_OCCUPIED 409 Replan, QUOTA_EXCEEDED
  // 507 Blocked (Insufficient Storage), STAGING_DRIFTED 409 Replan.
  CHUNK_OFFSET_CONFLICT: 409,
  TARGET_OCCUPIED: 409,
  QUOTA_EXCEEDED: 507,
  STAGING_DRIFTED: 409,
  // Files read-surface statuses mirror internal/api/files.go init:
  // the three objectToken refusals and RESCAN_REQUIRED are 410 GONE-shaped
  // (the reference quotes an observation that no longer holds), and an
  // unsatisfiable byte range is 416.
  RESCAN_REQUIRED: 410,
  OBJECT_TOKEN_EXPIRED: 410,
  OBJECT_GONE: 410,
  OBJECT_DRIFTED: 410,
  RANGE_NOT_SATISFIABLE: 416,
  RESTORE_CONFLICT: 409,
  SNAPSHOT_UNSUPPORTED: 409,
  // Storage destructive/migration codes (naslo-gnrp): the four-leg gate's
  // identity legs and migrate's refusals are all 409 BLOCKED — a gate
  // verdict never heals by retrying, the operator resolves the world and
  // re-plans.
  DEVICE_IDENTITY_MISMATCH: 409,
  SYSTEM_DEVICE_PROTECTED: 409,
  DEVICE_REFERENCED: 409,
  MIGRATION_WRITE_WINDOW_OPEN: 409,
  MIGRATION_VERIFY_FAILED: 409,
  SPACE_NOT_MANAGED: 409,
  // Adjudication refusal (naslo-62zc, internal/domain/storage/migration.go
  // Define): 409 BLOCKED — "not adjudicable NOW" never heals by retrying
  // blindly; the ledger row states why (terminal / active runner) and the
  // operator resolves the world first.
  MIGRATION_NOT_ADJUDICABLE: 409,
  // ── naslo-kz5cj 补齐(状态=Go HTTPStatus() 机械提取;分组同联合) ──
  // 特权执行面。
  EXEC_ARGV_REJECTED: 422,
  EXEC_ENV_REJECTED: 422,
  EXEC_CANCELLED: 503,
  EXEC_KILLED: 503,
  EXEC_TIMEOUT: 504,
  EXEC_UNCERTAIN: 503,
  EXEC_START_FAILED: 500,
  EXEC_CLASS_UNREGISTERED: 500,
  ACTION_UNKNOWN: 404,
  HELPER_GATE_REFUSED: 422,
  HELPER_IDENTITY_REFUSED: 403,
  HELPER_IN_USE: 409,
  HELPER_CONFIG_INVALID: 500,
  HELPER_GUARD_UNAVAILABLE: 500,
  INVOCATION_FAILED: 500,
  INVOCATION_UNCERTAIN: 503,
  HOST_COMMAND_FAILED: 502,
  // 存储与挂载域。
  MOUNT_TARGET_UNRESOLVED: 409,
  NESTED_MOUNTS: 409,
  OBJECT_UNREACHABLE: 409,
  MOUNT_BOUNDARY: 403,
  ARCHIVE_ESCAPE: 403,
  STORAGE_QUOTA_EXCEEDED: 507,
  INSTANCE_HELD: 409,
  RECOVERY_REQUIRED: 503,
  POOL_BUSY: 409,
  POOL_IDENTITY_MISMATCH: 409,
  REMOTE_MOUNT_UNRESOLVED: 409,
  PROBE_UNAVAILABLE: 503,
  RESOURCE_CONFLICT: 409,
  IDENTITY_AMBIGUOUS: 409,
  IMPORT_BLOCKED: 409,
  // 网络域。
  NETWORK_APPLY_BLOCKED: 409,
  NETWORK_INTENT_INVALID: 422,
  NETWORK_OBSERVATION_MALFORMED: 502,
  NETWORK_SOURCE_FAILED: 502,
  // 同步域。
  SOURCE_MISSING: 404,
  SOURCE_UNSTABLE: 503,
  DESTINATION_CHANGED: 409,
  DESTINATION_MISSING: 409,
  SFTP_HOST_KEY_MISMATCH: 502,
  LIFECYCLE_CONFLICT: 409,
  // 数据保护/恢复/升级。
  COMMIT_UNCERTAIN: 503,
  RESTIC_HISTORY_UNKNOWN: 409,
  RESTIC_SOURCE_ERRORS: 422,
  CONFIG_ARCHIVE_INVALID: 422,
  CONFIG_ARCHIVE_TEST_INVALID: 500,
  RECOVERY_ARCHIVE_INVALID: 422,
  UPGRADE_PACKAGE_INVALID: 422,
  UPGRADE_FAILED: 500,
  // 应用/容器/系统设置。
  CONTAINER_ENGINE_UNSUPPORTED: 422,
  CONTAINER_RUNTIME_UNAVAILABLE: 503,
  CAPABILITY_UNSUPPORTED: 501,
  SETTING_INVALID: 422,
  PKG_CONFIRMATION_REQUIRED: 409,
  // 身份/引导/凭据。
  BOOTSTRAP_CLAIM_ESTABLISHED: 409,
  CREDENTIAL_INVALID: 500,
  SECRET_KEY_INVALID: 500,
  IDENTITY_CHANGED: 409,
  IDENTITY_DISPUTED: 409,
  IDENTITY_UNVERIFIED: 409,
  ALLOCATOR_FROZEN: 503,
  // 证书与配置保险库。
  CERT_MATERIAL_INVALID: 422,
  CERT_ANCHOR_DAMAGED: 500,
  CONFIG_VAULT_AUTH_FAILED: 422,
  CONFIG_VAULT_ENCRYPT_FAILED: 422,
  // 支持包授权。
  SUPPORT_GRANT_CONSUMED: 410,
  SUPPORT_GRANT_EXPIRED: 410,
};

/** One decoded nasd error envelope (internal/errs Body + Envelope). */
export interface WireError {
  code: ApiErrorCode;
  message: string;
  details?: Record<string, string>;
}

/** The typed error every API call rejects with. */
export class ApiError extends Error {
  readonly status: number;
  readonly code: ApiErrorCode;
  readonly wire: WireError;
  /** True when the non-2xx body was NOT a naslo error envelope at all
   * (non-JSON / non-object / no `error` member) and the decoder collapsed
   * it to the stable INTERNAL shape. A DIFFERENT fact from a typed
   * refusal: a typed NOT_FOUND says "a mounted face has no such
   * instance", an unenveloped 404 says "nothing answered this route"
   * (see managerPlane.isSurfaceAbsent). */
  readonly unenveloped: boolean;

  constructor(status: number, wire: WireError, unenveloped = false) {
    super(wire.message);
    this.name = "ApiError";
    this.status = status;
    this.code = wire.code;
    this.wire = wire;
    this.unenveloped = unenveloped;
  }

  /** UNAUTHORIZED / session-scoped refusals: the session is unusable. */
  get isUnauthenticated(): boolean {
    return this.status === 401;
  }

  /** A permission refusal the caller shows verbatim, never retries. */
  get isPermissionDenied(): boolean {
    return this.status === 403;
  }
}

export function isApiError(e: unknown): e is ApiError {
  return e instanceof ApiError;
}

export type HttpMethod = "GET" | "POST" | "PATCH" | "PUT" | "DELETE" | "HEAD";

/** Methods the CSRF gate treats as unsafe (state-changing). Mirrors the
 * legacy csrfUnsafeMethod: GET/HEAD are safe; everything else must echo
 * the double-submit token when authenticated via session cookie. */
export const UNSAFE_METHODS: ReadonlySet<HttpMethod> = new Set<HttpMethod>([
  "POST",
  "PATCH",
  "PUT",
  "DELETE",
]);

export interface RequestOptions {
  method?: HttpMethod;
  /** JSON body (encoded for you). Mutually exclusive with rawBody. */
  jsonBody?: unknown;
  /** Pre-encoded body (octet-stream uploads). */
  rawBody?: BodyInit;
  headers?: Record<string, string>;
  /** Pin a specific Idempotency-Key (replay legs). Omit to let the
   * client generate a fresh key for each mutation. */
  idempotencyKey?: string;
  /** If-Match precondition, passed through VERBATIM (the server owns the
   * ETag/revision format; the client never quotes or parses it). */
  ifMatch?: string;
  /** Abort signal for the underlying fetch. */
  signal?: AbortSignal;
  /** Keep a small request alive when the page is being unloaded. */
  keepalive?: boolean;
  /** Suppresses the 401 event for THIS call. Reserved for endpoints
   * whose 401 is a per-request credential re-check, not session death
   * (the lesson NX-0455/401-语义歧义: global 401 events must leave a
   * per-endpoint exception channel). */
  skip401Event?: boolean;
}

/** Reads the app-shell-readable CSRF cookie (mirrors the legacy
 * csrfTokenFromCookie; the session cookie itself is HttpOnly). */
export function csrfTokenFromCookie(): string {
  const prefix = `${CSRF_COOKIE_NAME}=`;
  for (const raw of document.cookie.split(";")) {
    const pair = raw.trim();
    if (pair.startsWith(prefix)) {
      return decodeURIComponent(pair.slice(prefix.length));
    }
  }
  return "";
}

/** A new opaque Idempotency-Key value (one key per logical mutation). */
export function newIdempotencyKey(): string {
  if (typeof crypto.randomUUID === "function") {
    return crypto.randomUUID();
  }
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  return Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
}

/** Listener type for the 401 authz-epoch event. */
export type UnauthorizedListener = (status: 401) => void;

const unauthorizedListeners = new Set<UnauthorizedListener>();

/** Subscribes to server-side 401 refusals from any call. Returns the
 * unsubscribe function. Subscription-style on purpose: the client never
 * hard-navigates; the session store decides what a 401 means. */
export function on401(cb: UnauthorizedListener): () => void {
  unauthorizedListeners.add(cb);
  return () => unauthorizedListeners.delete(cb);
}

/** Raises the global 401 event to every subscriber: the session is
 * unusable, the app shell should tear down to the login page (the
 * router's on401 handler). Exported (naslo-zy54) for callers that learn
 * session death from a NON-refusal answer or from a channel outside
 * request()/requestRaw(): the logout wrapper fires it after POST
 * /api/v1/logout answers 204 (the revocation IS the epoch change), and
 * the tus upload channel fires it on a 401 XHR status (naslo-4gmm) —
 * same semantics as an in-band 401, one mechanism. */
export function raise401Event(): void {
  for (const cb of unauthorizedListeners) {
    try {
      cb(401);
    } catch {
      // A listener failure must never mask the original API error.
    }
  }
}

/** Decodes the {"error":{...}} envelope from a non-2xx response. A
 * non-JSON refusal collapses to the stable INTERNAL shape — the client
 * never invents reasons, and a body the server did not envelope is the
 * server's problem to report, not ours to guess. The second return
 * member records WHICH case it was: `enveloped` is false only when the
 * body carried no `error.code` string at all (an unknown code inside a
 * real envelope is wire drift, still an envelope). */
async function decodeErrorEnvelope(res: Response): Promise<{ wire: WireError; enveloped: boolean }> {
  const fallback: WireError = {
    code: "INTERNAL",
    message: `request failed with HTTP ${res.status}`,
  };
  let parsed: unknown;
  try {
    parsed = await res.json();
  } catch {
    return { wire: fallback, enveloped: false };
  }
  if (parsed === null || typeof parsed !== "object") return { wire: fallback, enveloped: false };
  const error = (parsed as { error?: unknown }).error;
  if (error === null || typeof error !== "object") return { wire: fallback, enveloped: false };
  const e = error as Partial<WireError>;
  if (typeof e.code === "string" && e.code in ERROR_STATUS) {
    return {
      wire: {
        code: e.code as ApiErrorCode,
        message: typeof e.message === "string" ? e.message : fallback.message,
        ...(typeof e.details === "object" && e.details !== null
          ? { details: e.details as Record<string, string> }
          : {}),
      },
      enveloped: true,
    };
  }
  // Envelope present but the code is not in the declared set: wire drift.
  // Surface it as INTERNAL with the raw code inside details, verbatim — and
  // keep the server's own details alongside it (naslo-kz5cj): only the code
  // shape is untrusted, not the payload; the server's structured refusal
  // evidence (reason tokens, quota attribution) stays reachable to callers.
  return {
    wire: {
      code: "INTERNAL",
      message: fallback.message,
      details: {
        ...(typeof e.details === "object" && e.details !== null
          ? (e.details as Record<string, string>)
          : {}),
        unexpectedCode: String(e.code ?? "missing"),
        serverMessage: typeof e.message === "string" ? e.message : "",
      },
    },
    enveloped: typeof e.code === "string",
  };
}

/** Builds the shared fetch init for a path: CSRF echo on unsafe methods,
 * Idempotency-Key on mutations, If-Match pass-through. */
function buildRequest(
  path: string,
  opts: RequestOptions,
): { url: string; init: RequestInit } {
  const method = opts.method ?? "GET";
  const headers: Record<string, string> = { ...opts.headers };
  if (opts.jsonBody !== undefined) headers["Content-Type"] = "application/json";
  else if (opts.rawBody !== undefined) headers["Content-Type"] ??= "application/octet-stream";
  if (UNSAFE_METHODS.has(method)) {
    const csrf = csrfTokenFromCookie();
    if (csrf !== "") headers[CSRF_HEADER_NAME] = csrf;
    headers[IDEMPOTENCY_HEADER_NAME] = opts.idempotencyKey ?? newIdempotencyKey();
  }
  if (opts.ifMatch !== undefined) headers[IF_MATCH_HEADER_NAME] = opts.ifMatch;

  const init: RequestInit = {
    method,
    headers,
    credentials: "same-origin",
  };
  if (opts.signal !== undefined) init.signal = opts.signal;
  if (opts.keepalive !== undefined) init.keepalive = opts.keepalive;
  if (opts.jsonBody !== undefined) init.body = JSON.stringify(opts.jsonBody);
  else if (opts.rawBody !== undefined) init.body = opts.rawBody;
  return { url: path, init };
}

/** The single JSON entry point. Resolves with the parsed JSON body
 * (undefined for 204 and non-JSON successes); rejects with ApiError
 * carrying the server envelope verbatim. */
export async function request<T>(path: string, opts: RequestOptions = {}): Promise<T> {
  const { url, init } = buildRequest(path, opts);
  const res = await fetch(url, init);
  if (!res.ok) {
    const { wire, enveloped } = await decodeErrorEnvelope(res);
    if (res.status === 401 && opts.skip401Event !== true) raise401Event();
    throw new ApiError(res.status, wire, !enveloped);
  }
  if (res.status === 204) return undefined as T;
  const ct = res.headers.get("Content-Type") ?? "";
  if (ct.includes("application/json")) return (await res.json()) as T;
  return undefined as T;
}

/** requestRaw: byte-stream escape hatch for downloads/SSE. The envelope
 * decoding is shared (a 4xx/5xx still becomes a typed ApiError), but the
 * successful Response is handed back unread so the caller can stream it. */
export async function requestRaw(path: string, opts: RequestOptions = {}): Promise<Response> {
  const { url, init } = buildRequest(path, opts);
  const res = await fetch(url, init);
  if (!res.ok) {
    const { wire, enveloped } = await decodeErrorEnvelope(res);
    if (res.status === 401 && opts.skip401Event !== true) raise401Event();
    throw new ApiError(res.status, wire, !enveloped);
  }
  return res;
}
