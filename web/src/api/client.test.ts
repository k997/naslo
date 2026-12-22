/*
 * Wire-pin unit tests (issue naslo-53j.1 acceptance: "CSRF/envelope/
 * idempotency wire-pin 单测"). Every assertion pins ONE wire fact against
 * the Go backend's actual implementation, file/line documented inline:
 *
 *  - setup.go: SessionCookieName="naslo_session", POST
 *    /api/v1/setup/bootstrap with body {token, password?}, Content-Type
 *    "application/json" (decode() prefixes on it), responses are JSON.
 *  - errs/errs.go: every refusal is {"error":{"code","message","details"}}
 *    and each code has a fixed HTTP status (the Declare/Define table).
 *  - CSRF double-submit contract (docs/lessons/identity-security.md §4 +
 *    the legacy transport naming, Nexora auth_http.go: cookie `nasd_csrf`
 *    / header `X-CSRF-Token`, applied with the naslo cookie prefix as
 *    `naslo_csrf`): the readable cookie is echoed verbatim in the header
 *    on unsafe methods only. The Go-side middleware is landed (naslo-f10,
 *    internal/api/csrf.go); the names/statuses asserted here are the
 *    parity check; drift turns these pins red by construction.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  CSRF_COOKIE_NAME,
  CSRF_HEADER_NAME,
  ERROR_STATUS,
  IDEMPOTENCY_HEADER_NAME,
  IF_MATCH_HEADER_NAME,
  ApiError,
  csrfTokenFromCookie,
  isApiError,
  newIdempotencyKey,
  on401,
  request,
  requestRaw,
  type ApiErrorCode,
} from "./client.ts";
import { bootstrap, SETUP_BOOTSTRAP_PATH } from "./setup.ts";

type FetchCall = { url: string; init: RequestInit };

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function lastCall(): FetchCall {
  const calls = fetchMock.mock.calls;
  const last = calls[calls.length - 1];
  if (last === undefined) throw new Error("no fetch call recorded");
  return { url: String(last[0]), init: last[1] as RequestInit };
}

function headersOf(init: RequestInit): Record<string, string> {
  return (init.headers ?? {}) as Record<string, string>;
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
});

describe("CSRF double-submit wire pin", () => {
  it("pins the wire names against the backend contract", () => {
    // Mirrors Nexora transport/auth_http.go (csrfCookieName/csrfHeaderName)
    // renamed to the naslo cookie prefix; setup.go names the session
    // cookie "naslo_session", so the companion is "naslo_csrf".
    expect(CSRF_COOKIE_NAME).toBe("naslo_csrf");
    expect(CSRF_HEADER_NAME).toBe("X-CSRF-Token");
    expect(IDEMPOTENCY_HEADER_NAME).toBe("Idempotency-Key");
    expect(IF_MATCH_HEADER_NAME).toBe("If-Match");
  });

  it("reads the readable csrf cookie by name", () => {
    expect(csrfTokenFromCookie()).toBe("csrf-abc-123");
  });

  it("echoes the cookie value in X-CSRF-Token on POST mutations", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { path: "FIRST_INSTALL", uid: "u1", name: "admin", sessionExpiresAt: "2026-10-04T12:00:00Z" }));
    await bootstrap({ token: "a".repeat(64), password: "s3cret!" });
    const { url, init } = lastCall();
    expect(url).toBe(SETUP_BOOTSTRAP_PATH);
    expect(url).toBe("/api/v1/setup/bootstrap"); // setup.go route literal
    expect(init.method).toBe("POST");
    const headers = headersOf(init);
    // Double-submit: header value === cookie value, byte for byte.
    expect(headers[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    // setup.go decode(): body must be application/json (prefix-checked).
    expect(headers["Content-Type"]).toBe("application/json");
    // setup.go bootstrapRequest json tags: "token", "password" — verbatim.
    expect(init.body).toBe(JSON.stringify({ token: "a".repeat(64), password: "s3cret!" }));
    expect(init.credentials).toBe("same-origin");
  });

  it("omits password when the caller omits it (omitempty on the Go side)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, {}));
    await bootstrap({ token: "b".repeat(64) });
    const body = JSON.parse(String(lastCall().init.body)) as Record<string, unknown>;
    expect(Object.keys(body).sort()).toEqual(["token"]);
  });

  it("sends no CSRF header on safe methods (GET/HEAD)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, {}));
    await request("/api/v1/setup");
    expect(headersOf(lastCall().init)[CSRF_HEADER_NAME]).toBeUndefined();
    await request("/api/v1/setup", { method: "HEAD" });
    expect(headersOf(lastCall().init)[CSRF_HEADER_NAME]).toBeUndefined();
  });

  it("echoes the CSRF header on every unsafe method", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, {}));
    for (const method of ["POST", "PATCH", "PUT", "DELETE"] as const) {
      await request("/x", { method, jsonBody: {} });
      expect(headersOf(lastCall().init)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    }
  });

  it("sends no CSRF header when the cookie is absent", async () => {
    document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
    fetchMock.mockImplementation(async () => jsonResponse(200, {}));
    await request("/x", { method: "POST", jsonBody: {} });
    expect(headersOf(lastCall().init)[CSRF_HEADER_NAME]).toBeUndefined();
  });
});

describe("Idempotency-Key wire pin", () => {
  it("auto-generates a UUID key for every mutation", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, {}));
    await request("/x", { method: "POST", jsonBody: {} });
    const key = headersOf(lastCall().init)[IDEMPOTENCY_HEADER_NAME];
    // crypto.randomUUID form: 8-4-4-4-12 lowercase hex.
    expect(key).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/);
  });

  it("caller-pinned key wins (replay legs)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, {}));
    await bootstrap({ token: "c".repeat(64) }, { idempotencyKey: "pinned-key-1" });
    expect(headersOf(lastCall().init)[IDEMPOTENCY_HEADER_NAME]).toBe("pinned-key-1");
  });

  it("no idempotency header on safe reads", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, {}));
    await request("/x");
    expect(headersOf(lastCall().init)[IDEMPOTENCY_HEADER_NAME]).toBeUndefined();
  });

  it("newIdempotencyKey produces unique values", () => {
    const seen = new Set<string>();
    for (let i = 0; i < 50; i += 1) {
      const key = newIdempotencyKey();
      expect(seen.has(key)).toBe(false);
      seen.add(key);
    }
  });
});

describe("If-Match pass-through", () => {
  it("sends the caller's token verbatim, unquoted and unparsed", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, {}));
    await request("/api/v1/setup", { method: "PATCH", jsonBody: {}, ifMatch: "7" });
    expect(headersOf(lastCall().init)[IF_MATCH_HEADER_NAME]).toBe("7");
    await request("/x", { method: "PATCH", jsonBody: {}, ifMatch: 'W/"svc2:41"' });
    expect(headersOf(lastCall().init)[IF_MATCH_HEADER_NAME]).toBe('W/"svc2:41"');
  });

  it("omits the header when no precondition is supplied", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, {}));
    await request("/x", { method: "PATCH", jsonBody: {} });
    expect(headersOf(lastCall().init)[IF_MATCH_HEADER_NAME]).toBeUndefined();
  });
});

describe("error envelope wire pin (internal/errs)", () => {
  it("decodes the {\"error\":{code,message,details}} envelope into ApiError", async () => {
    // Exact shape of setup.go's schema refusals: writeError renders
    // errs.Envelope{Error: Body{Code, Message, Details}}.
    fetchMock.mockResolvedValue(
      jsonResponse(422, {
        error: {
          code: "SCHEMA_INVALID",
          message: "setup: token must be 64 lowercase hex characters",
          details: { field: "token" },
        },
      }),
    );
    const err = await bootstrap({ token: "short" }).catch((e: unknown) => e);
    expect(isApiError(err)).toBe(true);
    const apiErr = err as ApiError;
    expect(apiErr.status).toBe(422);
    expect(apiErr.code).toBe("SCHEMA_INVALID");
    // Verbatim server message: the UI renders the server's reason.
    expect(apiErr.message).toBe("setup: token must be 64 lowercase hex characters");
    expect(apiErr.wire.details).toEqual({ field: "token" });
    expect(apiErr.isPermissionDenied).toBe(false);
  });

  it("pins every declared code to its fixed status (errs.go table)", async () => {
    // naslo-vtdx0 如实降格:本清单与 ERROR_STATUS 同源于手写,Go 侧改
    // code/status 不会让此测试红——它钉的是「清单与表逐对一致」(防手
    // 改表时清单半更新),不是跨语言漂移门。跨语言事实源锚定需要静态
    // 解析 46 个声明包或生成式管线(P4,不值得引入);真实的漂移防线
    // 是 envelope 契约测试 + 新码双侧同改纪律(见票内裁决记录)。
    const pins: Array<[ApiErrorCode, number]> = [
      ["RESOURCE_VERSION_CONFLICT", 409],
      ["DEPENDENCY_BLOCKED", 409],
      ["ALREADY_EXISTS", 409],
      ["OPERATION_IN_PROGRESS", 409],
      ["NOT_FOUND", 404],
      ["PERMISSION_DENIED", 403],
      ["SCHEMA_INVALID", 422],
      ["UNSUPPORTED", 422],
      ["NOT_IMPLEMENTED", 501], // setup.go: unwired storage discovery
      ["OBSERVATION_STALE", 409],
      ["OPERATION_UNCERTAIN", 503],
      ["PRECONDITION_REQUIRED", 428], // setup.go: bootstrap-not-done guard
      ["IDEMPOTENCY_KEY_REQUIRED", 400],
      ["IDEMPOTENCY_KEY_REUSED", 409],
      ["PAYLOAD_TOO_LARGE", 413], // setup.go decode(): 64 KiB body limit
      ["MALFORMED_BODY", 400],
      ["UNAUTHORIZED", 401],
      ["UNSUPPORTED_MEDIA_TYPE", 415], // setup.go decode(): non-JSON CT
      ["METHOD_NOT_ALLOWED", 405],
      ["TIMEOUT", 504],
      ["SERVER_BUSY", 503],
      ["INTERNAL", 500],
      // Upload pipeline codes (naslo-d9x.4; internal/domain/files/upload.go).
      ["CHUNK_OFFSET_CONFLICT", 409],
      ["TARGET_OCCUPIED", 409],
      ["QUOTA_EXCEEDED", 507],
      ["STAGING_DRIFTED", 409],
      // Files read-surface codes (naslo-d9x.3; internal/api/files.go init).
      ["RESCAN_REQUIRED", 410],
      ["OBJECT_TOKEN_EXPIRED", 410],
      ["OBJECT_GONE", 410],
      ["OBJECT_DRIFTED", 410],
      ["RANGE_NOT_SATISFIABLE", 416],
      // Instance authorization (naslo-lim.2; internal/providers/instance/
      // scope.go init — 403 BLOCKED, details carry the full impact face).
      // Protection domain codes (naslo-dpt.2; internal/domain/protection
      // restore.go/snapshot.go init — both 409 Replan: the run never
      // overwrites; a capability absence never heals by retrying).
      ["RESTORE_CONFLICT", 409],
      ["SNAPSHOT_UNSUPPORTED", 409],
      // Storage destructive/migration codes (naslo-gnrp;
      // internal/domain/storage destructive_gate.go / migration.go /
      // space_bindings.go init — all 409 BLOCKED: a gate verdict never
      // heals by retrying. OBSERVATION_STALE, the gate's fourth leg, is
      // pinned above).
      ["DEVICE_IDENTITY_MISMATCH", 409],
      ["SYSTEM_DEVICE_PROTECTED", 409],
      ["DEVICE_REFERENCED", 409],
      ["MIGRATION_WRITE_WINDOW_OPEN", 409],
      ["MIGRATION_VERIFY_FAILED", 409],
      ["SPACE_NOT_MANAGED", 409],
      // Adjudication refusal (naslo-62zc; internal/domain/storage/
      // migration.go init — 409 BLOCKED: terminal rows are evidence and
      // never revive, an active runner's row cannot be adjudicated
      // concurrently).
      ["MIGRATION_NOT_ADJUDICABLE", 409],
      // Trash domain codes (naslo-5ms8; internal/domain/files/trash.go
      // init — all 409 BLOCKED: TRASH_DRIFT's delete-nothing re-confirm
      // contract never heals by retrying either).
      ["TRASH_DISABLED", 409],
      ["TRASH_UNSETTLED", 409],
      ["TRASH_NOT_ACTIVE", 409],
      ["TRASH_DRIFT", 409],
      // Protection external face (naslo-gc83;
      // internal/domain/protection/external.go init — 409 BLOCKED with
      // the face's verbatim details.reason words).
      ["EXTERNAL_UNSUPPORTED", 409],
      // ── naslo-kz5cj 补齐段:Go 侧全部 Declare/Define 活线码,状态按
      // Go HTTPStatus() 机械提取(生成程序见票内记录)。本清单仍是手写
      // 与表同源,跨语言机械锚定维持既有裁决(不引入生成式管线);但
      // 清单自此覆盖 Go 全量——新增码漏进前端时,「未入联合→折叠
      // INTERNAL」的降级不再静默。 ────────────────────────────────
      // 特权执行面(executil/helper/宿主命令)。
      ["EXEC_ARGV_REJECTED", 422],
      ["EXEC_ENV_REJECTED", 422],
      ["EXEC_CANCELLED", 503],
      ["EXEC_KILLED", 503],
      ["EXEC_TIMEOUT", 504],
      ["EXEC_UNCERTAIN", 503],
      ["EXEC_START_FAILED", 500],
      ["EXEC_CLASS_UNREGISTERED", 500],
      ["ACTION_UNKNOWN", 404],
      ["HELPER_GATE_REFUSED", 422],
      ["HELPER_IDENTITY_REFUSED", 403],
      ["HELPER_IN_USE", 409],
      ["HELPER_CONFIG_INVALID", 500],
      ["HELPER_GUARD_UNAVAILABLE", 500],
      ["INVOCATION_FAILED", 500],
      ["INVOCATION_UNCERTAIN", 503],
      ["HOST_COMMAND_FAILED", 502],
      // 存储与挂载域。
      ["MOUNT_TARGET_UNRESOLVED", 409],
      ["NESTED_MOUNTS", 409],
      ["OBJECT_UNREACHABLE", 409],
      ["MOUNT_BOUNDARY", 403],
      ["ARCHIVE_ESCAPE", 403],
      ["STORAGE_QUOTA_EXCEEDED", 507],
      ["INSTANCE_HELD", 409],
      ["RECOVERY_REQUIRED", 503],
      ["POOL_BUSY", 409],
      ["POOL_IDENTITY_MISMATCH", 409],
      ["REMOTE_MOUNT_UNRESOLVED", 409],
      ["PROBE_UNAVAILABLE", 503],
      ["RESOURCE_CONFLICT", 409],
      ["IDENTITY_AMBIGUOUS", 409],
      ["IMPORT_BLOCKED", 409],
      // 网络域。
      ["NETWORK_APPLY_BLOCKED", 409],
      ["NETWORK_INTENT_INVALID", 422],
      ["NETWORK_OBSERVATION_MALFORMED", 502],
      ["NETWORK_SOURCE_FAILED", 502],
      // 同步域。
      ["SOURCE_MISSING", 404],
      ["SOURCE_UNSTABLE", 503],
      ["DESTINATION_CHANGED", 409],
      ["DESTINATION_MISSING", 409],
      ["SFTP_HOST_KEY_MISMATCH", 502],
      ["LIFECYCLE_CONFLICT", 409],
      // 数据保护/恢复/升级。
      ["COMMIT_UNCERTAIN", 503],
      ["RESTIC_HISTORY_UNKNOWN", 409],
      ["RESTIC_SOURCE_ERRORS", 422],
      ["CONFIG_ARCHIVE_INVALID", 422],
      ["CONFIG_ARCHIVE_TEST_INVALID", 500],
      ["RECOVERY_ARCHIVE_INVALID", 422],
      ["UPGRADE_PACKAGE_INVALID", 422],
      ["UPGRADE_FAILED", 500],
      // 应用/容器/系统设置。
      ["CONTAINER_ENGINE_UNSUPPORTED", 422],
      ["CONTAINER_RUNTIME_UNAVAILABLE", 503],
      ["CAPABILITY_UNSUPPORTED", 501],
      ["SETTING_INVALID", 422],
      ["PKG_CONFIRMATION_REQUIRED", 409],
      // 身份/引导/凭据。
      ["BOOTSTRAP_CLAIM_ESTABLISHED", 409],
      ["CREDENTIAL_INVALID", 500],
      ["SECRET_KEY_INVALID", 500],
      ["IDENTITY_CHANGED", 409],
      ["IDENTITY_DISPUTED", 409],
      ["IDENTITY_UNVERIFIED", 409],
      ["ALLOCATOR_FROZEN", 503],
      // 证书与配置保险库。
      ["CERT_MATERIAL_INVALID", 422],
      ["CERT_ANCHOR_DAMAGED", 500],
      ["CONFIG_VAULT_AUTH_FAILED", 422],
      ["CONFIG_VAULT_ENCRYPT_FAILED", 422],
      // 支持包授权。
      ["SUPPORT_GRANT_CONSUMED", 410],
      ["SUPPORT_GRANT_EXPIRED", 410],
    ];
    for (const [code, status] of pins) {
      expect(ERROR_STATUS[code]).toBe(status);
    }
    // No code in the client union without a pinned status, and the
    // client union covers exactly the pinned list (this file is the
    // count's single home; drift turns the length pin red).
    expect(Object.keys(ERROR_STATUS)).toHaveLength(pins.length);
  });

  it("collapses non-JSON refusals to a stable INTERNAL (no invented reasons)", async () => {
    fetchMock.mockImplementation(async () => new Response("<html>502</html>", { status: 502 }));
    const err = await request("/x").catch((e: unknown) => e);
    expect(isApiError(err)).toBe(true);
    const apiErr = err as ApiError;
    expect(apiErr.code).toBe("INTERNAL");
    expect(apiErr.status).toBe(502);
    expect(apiErr.message).toBe("request failed with HTTP 502");
  });

  it("flags unknown envelope codes as wire drift (INTERNAL + unexpectedCode)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(400, { error: { code: "NOT_A_NASLO_CODE", message: "m" } }));
    const err = await request("/x", { method: "POST", jsonBody: {} }).catch((e: unknown) => e);
    const apiErr = err as ApiError;
    expect(apiErr.code).toBe("INTERNAL");
    expect(apiErr.wire.details).toEqual({ unexpectedCode: "NOT_A_NASLO_CODE", serverMessage: "m" });
  });

  it("keeps the server's details verbatim on a wire-drift collapse (naslo-kz5cj)", async () => {
    // 折叠只不信任「码形」,不丢弃载荷:服务端的 reason token / 配额归因
    // 等结构化拒绝证据与 unexpectedCode/serverMessage 并存,消费方可达。
    fetchMock.mockImplementation(async () => jsonResponse(409, {
      error: { code: "SOME_FUTURE_CODE", message: "blocked", details: { reason: "NETWORK_LINK_UNKNOWN", ifname: "eth0" } },
    }));
    const err = await request("/x", { method: "POST", jsonBody: {} }).catch((e: unknown) => e);
    const apiErr = err as ApiError;
    expect(apiErr.code).toBe("INTERNAL");
    expect(apiErr.wire.details).toEqual({
      reason: "NETWORK_LINK_UNKNOWN",
      ifname: "eth0",
      unexpectedCode: "SOME_FUTURE_CODE",
      serverMessage: "blocked",
    });
  });

  it("204 resolves with undefined; non-JSON success resolves with undefined", async () => {
    fetchMock.mockImplementation(async () => new Response(null, { status: 204 }));
    await expect(request("/x")).resolves.toBeUndefined();
    fetchMock.mockImplementation(async () => new Response("bytes", { status: 200 }));
    await expect(request("/x")).resolves.toBeUndefined();
  });
});

describe("401 event hook (subscription, no hardcoded navigation)", () => {
  it("401 on any call notifies subscribers", async () => {
    const events: number[] = [];
    const off = on401((status) => events.push(status));
    fetchMock.mockImplementation(async () => jsonResponse(401, { error: { code: "UNAUTHORIZED", message: "setup: wizard session required" } }));
    const err = await request("/api/v1/setup").catch((e: unknown) => e);
    expect((err as ApiError).code).toBe("UNAUTHORIZED");
    expect(events).toEqual([401]);
    off();
    await request("/api/v1/setup").catch(() => undefined);
    expect(events).toEqual([401]); // unsubscribed: no second event
  });

  it("403 does NOT raise the 401 event", async () => {
    const events: number[] = [];
    const off = on401((status) => events.push(status));
    fetchMock.mockImplementation(async () => jsonResponse(403, { error: { code: "PERMISSION_DENIED", message: "no" } }));
    await request("/x").catch(() => undefined);
    expect(events).toEqual([]);
    off();
  });

  it("skip401Event exempts a single call (NX-0455 lesson)", async () => {
    const events: number[] = [];
    const off = on401((status) => events.push(status));
    fetchMock.mockImplementation(async () => jsonResponse(401, { error: { code: "UNAUTHORIZED", message: "bad token" } }));
    // bootstrap's 401 is a credential refusal, not session death:
    await bootstrap({ token: "d".repeat(64) }).catch(() => undefined);
    expect(events).toEqual([]);
    off();
  });
});

describe("requestRaw escape hatch", () => {
  it("hands back the live Response for streaming on success", async () => {
    const payload = new TextEncoder().encode("download-bytes");
    fetchMock.mockImplementation(async () => new Response(payload, { status: 200, headers: { "Content-Type": "application/octet-stream" } }));
    const res = await requestRaw("/api/v1/files/export");
    expect(res.status).toBe(200);
    const text = await res.text();
    expect(text).toBe("download-bytes");
  });

  it("decodes the envelope on failure (same typed ApiError)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(404, { error: { code: "NOT_FOUND", message: "gone" } }));
    const err = await requestRaw("/x").catch((e: unknown) => e);
    expect(isApiError(err)).toBe(true);
    expect((err as ApiError).code).toBe("NOT_FOUND");
  });
});
