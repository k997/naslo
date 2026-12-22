/*
 * Error-code → user copy map (naslo-nts, docs/qna/07 §I.2): every shared
 * ApiErrorCode from api/client.ts maps to a localized user message plus
 * an executable suggested action. This is the presentation layer's
 * dispatch TABLE ONLY — it never rewrites the server's answer: the raw
 * code/message/details render verbatim in the refusal fold (ui/refusal
 * .ts) and in the legacy in-place alert line.
 *
 * media/photos nine-state error mapping (apps/mediaApp|photosApp/
 * errorStates.ts) is a separate, standing surface — untouched here (§I.2
 * keeps it as the precedent, not a merge target).
 */
import type { ApiErrorCode } from "../api/client.ts";
import type { CatalogKey } from "../i18n.ts";

/** One code's presentation copy: message (what happened to the user's
 * action) + action (what to do next). Both are fragment catalog keys —
 * en/zh parity is enforced by the fragment's own type. */
export interface ErrorCodeCopy {
  readonly messageKey: CatalogKey;
  readonly actionKey: CatalogKey;
}

/** The full shared-code vocabulary, one row per ApiErrorCode declared in
 * client.ts (the union is exhaustive: a new backend code must land here
 * AND in ERROR_STATUS together, or the type error blocks the build).
 * `unknownCodeCopy` covers codes outside the declared set (wire drift
 * collapses to INTERNAL client-side, but the table lookup stays honest
 * for any string). */
export const ERROR_CODE_COPY: Record<ApiErrorCode, ErrorCodeCopy> = {
  RESOURCE_VERSION_CONFLICT: {
    messageKey: "errmap.RESOURCE_VERSION_CONFLICT.message",
    actionKey: "errmap.RESOURCE_VERSION_CONFLICT.action",
  },
  DEPENDENCY_BLOCKED: {
    messageKey: "errmap.DEPENDENCY_BLOCKED.message",
    actionKey: "errmap.DEPENDENCY_BLOCKED.action",
  },
  ALREADY_EXISTS: {
    messageKey: "errmap.ALREADY_EXISTS.message",
    actionKey: "errmap.ALREADY_EXISTS.action",
  },
  OPERATION_IN_PROGRESS: {
    messageKey: "errmap.OPERATION_IN_PROGRESS.message",
    actionKey: "errmap.OPERATION_IN_PROGRESS.action",
  },
  NOT_FOUND: {
    messageKey: "errmap.NOT_FOUND.message",
    actionKey: "errmap.NOT_FOUND.action",
  },
  PERMISSION_DENIED: {
    messageKey: "errmap.PERMISSION_DENIED.message",
    actionKey: "errmap.PERMISSION_DENIED.action",
  },
  SCHEMA_INVALID: {
    messageKey: "errmap.SCHEMA_INVALID.message",
    actionKey: "errmap.SCHEMA_INVALID.action",
  },
  UNSUPPORTED: {
    messageKey: "errmap.UNSUPPORTED.message",
    actionKey: "errmap.UNSUPPORTED.action",
  },
  NOT_IMPLEMENTED: {
    messageKey: "errmap.NOT_IMPLEMENTED.message",
    actionKey: "errmap.NOT_IMPLEMENTED.action",
  },
  OBSERVATION_STALE: {
    messageKey: "errmap.OBSERVATION_STALE.message",
    actionKey: "errmap.OBSERVATION_STALE.action",
  },
  OPERATION_UNCERTAIN: {
    messageKey: "errmap.OPERATION_UNCERTAIN.message",
    actionKey: "errmap.OPERATION_UNCERTAIN.action",
  },
  PRECONDITION_REQUIRED: {
    messageKey: "errmap.PRECONDITION_REQUIRED.message",
    actionKey: "errmap.PRECONDITION_REQUIRED.action",
  },
  IDEMPOTENCY_KEY_REQUIRED: {
    messageKey: "errmap.IDEMPOTENCY_KEY_REQUIRED.message",
    actionKey: "errmap.IDEMPOTENCY_KEY_REQUIRED.action",
  },
  IDEMPOTENCY_KEY_REUSED: {
    messageKey: "errmap.IDEMPOTENCY_KEY_REUSED.message",
    actionKey: "errmap.IDEMPOTENCY_KEY_REUSED.action",
  },
  PAYLOAD_TOO_LARGE: {
    messageKey: "errmap.PAYLOAD_TOO_LARGE.message",
    actionKey: "errmap.PAYLOAD_TOO_LARGE.action",
  },
  MALFORMED_BODY: {
    messageKey: "errmap.MALFORMED_BODY.message",
    actionKey: "errmap.MALFORMED_BODY.action",
  },
  UNAUTHORIZED: {
    messageKey: "errmap.UNAUTHORIZED.message",
    actionKey: "errmap.UNAUTHORIZED.action",
  },
  UNSUPPORTED_MEDIA_TYPE: {
    messageKey: "errmap.UNSUPPORTED_MEDIA_TYPE.message",
    actionKey: "errmap.UNSUPPORTED_MEDIA_TYPE.action",
  },
  METHOD_NOT_ALLOWED: {
    messageKey: "errmap.METHOD_NOT_ALLOWED.message",
    actionKey: "errmap.METHOD_NOT_ALLOWED.action",
  },
  TIMEOUT: {
    messageKey: "errmap.TIMEOUT.message",
    actionKey: "errmap.TIMEOUT.action",
  },
  SERVER_BUSY: {
    messageKey: "errmap.SERVER_BUSY.message",
    actionKey: "errmap.SERVER_BUSY.action",
  },
  INTERNAL: {
    messageKey: "errmap.INTERNAL.message",
    actionKey: "errmap.INTERNAL.action",
  },
  CHUNK_OFFSET_CONFLICT: {
    messageKey: "errmap.CHUNK_OFFSET_CONFLICT.message",
    actionKey: "errmap.CHUNK_OFFSET_CONFLICT.action",
  },
  TARGET_OCCUPIED: {
    messageKey: "errmap.TARGET_OCCUPIED.message",
    actionKey: "errmap.TARGET_OCCUPIED.action",
  },
  QUOTA_EXCEEDED: {
    messageKey: "errmap.QUOTA_EXCEEDED.message",
    actionKey: "errmap.QUOTA_EXCEEDED.action",
  },
  STAGING_DRIFTED: {
    messageKey: "errmap.STAGING_DRIFTED.message",
    actionKey: "errmap.STAGING_DRIFTED.action",
  },
  RESCAN_REQUIRED: {
    messageKey: "errmap.RESCAN_REQUIRED.message",
    actionKey: "errmap.RESCAN_REQUIRED.action",
  },
  OBJECT_TOKEN_EXPIRED: {
    messageKey: "errmap.OBJECT_TOKEN_EXPIRED.message",
    actionKey: "errmap.OBJECT_TOKEN_EXPIRED.action",
  },
  OBJECT_GONE: {
    messageKey: "errmap.OBJECT_GONE.message",
    actionKey: "errmap.OBJECT_GONE.action",
  },
  OBJECT_DRIFTED: {
    messageKey: "errmap.OBJECT_DRIFTED.message",
    actionKey: "errmap.OBJECT_DRIFTED.action",
  },
  RANGE_NOT_SATISFIABLE: {
    messageKey: "errmap.RANGE_NOT_SATISFIABLE.message",
    actionKey: "errmap.RANGE_NOT_SATISFIABLE.action",
  },
  RESTORE_CONFLICT: {
    messageKey: "errmap.RESTORE_CONFLICT.message",
    actionKey: "errmap.RESTORE_CONFLICT.action",
  },
  SNAPSHOT_UNSUPPORTED: {
    messageKey: "errmap.SNAPSHOT_UNSUPPORTED.message",
    actionKey: "errmap.SNAPSHOT_UNSUPPORTED.action",
  },
  // Protection external face (naslo-gc83; internal/domain/protection/
  // external.go — 409 BLOCKED, details.reason carries the verbatim
  // disable word). The raw code + reason render verbatim alongside.
  EXTERNAL_UNSUPPORTED: {
    messageKey: "errmap.EXTERNAL_UNSUPPORTED.message",
    actionKey: "errmap.EXTERNAL_UNSUPPORTED.action",
  },
  // Storage destructive/migration codes (naslo-gnrp; the destructive
  // gate's identity legs and migrate's refusals — the gate's fourth leg
  // OBSERVATION_STALE is mapped above). The raw verdict code + message
  // always render verbatim alongside; this layer only adds the human
  // lead + the executable next step.
  DEVICE_IDENTITY_MISMATCH: {
    messageKey: "errmap.DEVICE_IDENTITY_MISMATCH.message",
    actionKey: "errmap.DEVICE_IDENTITY_MISMATCH.action",
  },
  SYSTEM_DEVICE_PROTECTED: {
    messageKey: "errmap.SYSTEM_DEVICE_PROTECTED.message",
    actionKey: "errmap.SYSTEM_DEVICE_PROTECTED.action",
  },
  DEVICE_REFERENCED: {
    messageKey: "errmap.DEVICE_REFERENCED.message",
    actionKey: "errmap.DEVICE_REFERENCED.action",
  },
  MIGRATION_WRITE_WINDOW_OPEN: {
    messageKey: "errmap.MIGRATION_WRITE_WINDOW_OPEN.message",
    actionKey: "errmap.MIGRATION_WRITE_WINDOW_OPEN.action",
  },
  MIGRATION_VERIFY_FAILED: {
    messageKey: "errmap.MIGRATION_VERIFY_FAILED.message",
    actionKey: "errmap.MIGRATION_VERIFY_FAILED.action",
  },
  SPACE_NOT_MANAGED: {
    messageKey: "errmap.SPACE_NOT_MANAGED.message",
    actionKey: "errmap.SPACE_NOT_MANAGED.action",
  },
  // Adjudication refusal (naslo-62zc; migration.go): the row itself
  // states why it cannot be settled now — terminal rows are evidence,
  // never revived; an active runner must finish first. The raw verdict
  // renders verbatim alongside.
  MIGRATION_NOT_ADJUDICABLE: {
    messageKey: "errmap.MIGRATION_NOT_ADJUDICABLE.message",
    actionKey: "errmap.MIGRATION_NOT_ADJUDICABLE.action",
  },
  // Trash domain (naslo-5ms8; internal/domain/files/trash.go). The raw
  // code renders verbatim alongside — the copy explains, never maps away.
  TRASH_DISABLED: {
    messageKey: "errmap.TRASH_DISABLED.message",
    actionKey: "errmap.TRASH_DISABLED.action",
  },
  TRASH_UNSETTLED: {
    messageKey: "errmap.TRASH_UNSETTLED.message",
    actionKey: "errmap.TRASH_UNSETTLED.action",
  },
  TRASH_NOT_ACTIVE: {
    messageKey: "errmap.TRASH_NOT_ACTIVE.message",
    actionKey: "errmap.TRASH_NOT_ACTIVE.action",
  },
  TRASH_DRIFT: {
    messageKey: "errmap.TRASH_DRIFT.message",
    actionKey: "errmap.TRASH_DRIFT.action",
  },
  // ── naslo-kz5cj 补齐:Go 全量镜像新增码的呈现行(message/action
  // 与服务端 verbatim 词并行渲染,此处是本地化标题与建议动作)。 ──
  EXEC_ARGV_REJECTED: {
    messageKey: "errmap.EXEC_ARGV_REJECTED.message",
    actionKey: "errmap.EXEC_ARGV_REJECTED.action",
  },
  EXEC_ENV_REJECTED: {
    messageKey: "errmap.EXEC_ENV_REJECTED.message",
    actionKey: "errmap.EXEC_ENV_REJECTED.action",
  },
  EXEC_CANCELLED: {
    messageKey: "errmap.EXEC_CANCELLED.message",
    actionKey: "errmap.EXEC_CANCELLED.action",
  },
  EXEC_KILLED: {
    messageKey: "errmap.EXEC_KILLED.message",
    actionKey: "errmap.EXEC_KILLED.action",
  },
  EXEC_TIMEOUT: {
    messageKey: "errmap.EXEC_TIMEOUT.message",
    actionKey: "errmap.EXEC_TIMEOUT.action",
  },
  EXEC_UNCERTAIN: {
    messageKey: "errmap.EXEC_UNCERTAIN.message",
    actionKey: "errmap.EXEC_UNCERTAIN.action",
  },
  EXEC_START_FAILED: {
    messageKey: "errmap.EXEC_START_FAILED.message",
    actionKey: "errmap.EXEC_START_FAILED.action",
  },
  EXEC_CLASS_UNREGISTERED: {
    messageKey: "errmap.EXEC_CLASS_UNREGISTERED.message",
    actionKey: "errmap.EXEC_CLASS_UNREGISTERED.action",
  },
  ACTION_UNKNOWN: {
    messageKey: "errmap.ACTION_UNKNOWN.message",
    actionKey: "errmap.ACTION_UNKNOWN.action",
  },
  HELPER_GATE_REFUSED: {
    messageKey: "errmap.HELPER_GATE_REFUSED.message",
    actionKey: "errmap.HELPER_GATE_REFUSED.action",
  },
  HELPER_IDENTITY_REFUSED: {
    messageKey: "errmap.HELPER_IDENTITY_REFUSED.message",
    actionKey: "errmap.HELPER_IDENTITY_REFUSED.action",
  },
  HELPER_IN_USE: {
    messageKey: "errmap.HELPER_IN_USE.message",
    actionKey: "errmap.HELPER_IN_USE.action",
  },
  HELPER_CONFIG_INVALID: {
    messageKey: "errmap.HELPER_CONFIG_INVALID.message",
    actionKey: "errmap.HELPER_CONFIG_INVALID.action",
  },
  HELPER_GUARD_UNAVAILABLE: {
    messageKey: "errmap.HELPER_GUARD_UNAVAILABLE.message",
    actionKey: "errmap.HELPER_GUARD_UNAVAILABLE.action",
  },
  INVOCATION_FAILED: {
    messageKey: "errmap.INVOCATION_FAILED.message",
    actionKey: "errmap.INVOCATION_FAILED.action",
  },
  INVOCATION_UNCERTAIN: {
    messageKey: "errmap.INVOCATION_UNCERTAIN.message",
    actionKey: "errmap.INVOCATION_UNCERTAIN.action",
  },
  HOST_COMMAND_FAILED: {
    messageKey: "errmap.HOST_COMMAND_FAILED.message",
    actionKey: "errmap.HOST_COMMAND_FAILED.action",
  },
  MOUNT_TARGET_UNRESOLVED: {
    messageKey: "errmap.MOUNT_TARGET_UNRESOLVED.message",
    actionKey: "errmap.MOUNT_TARGET_UNRESOLVED.action",
  },
  NESTED_MOUNTS: {
    messageKey: "errmap.NESTED_MOUNTS.message",
    actionKey: "errmap.NESTED_MOUNTS.action",
  },
  OBJECT_UNREACHABLE: {
    messageKey: "errmap.OBJECT_UNREACHABLE.message",
    actionKey: "errmap.OBJECT_UNREACHABLE.action",
  },
  MOUNT_BOUNDARY: {
    messageKey: "errmap.MOUNT_BOUNDARY.message",
    actionKey: "errmap.MOUNT_BOUNDARY.action",
  },
  ARCHIVE_ESCAPE: {
    messageKey: "errmap.ARCHIVE_ESCAPE.message",
    actionKey: "errmap.ARCHIVE_ESCAPE.action",
  },
  STORAGE_QUOTA_EXCEEDED: {
    messageKey: "errmap.STORAGE_QUOTA_EXCEEDED.message",
    actionKey: "errmap.STORAGE_QUOTA_EXCEEDED.action",
  },
  INSTANCE_HELD: {
    messageKey: "errmap.INSTANCE_HELD.message",
    actionKey: "errmap.INSTANCE_HELD.action",
  },
  RECOVERY_REQUIRED: {
    messageKey: "errmap.RECOVERY_REQUIRED.message",
    actionKey: "errmap.RECOVERY_REQUIRED.action",
  },
  POOL_BUSY: {
    messageKey: "errmap.POOL_BUSY.message",
    actionKey: "errmap.POOL_BUSY.action",
  },
  POOL_IDENTITY_MISMATCH: {
    messageKey: "errmap.POOL_IDENTITY_MISMATCH.message",
    actionKey: "errmap.POOL_IDENTITY_MISMATCH.action",
  },
  REMOTE_MOUNT_UNRESOLVED: {
    messageKey: "errmap.REMOTE_MOUNT_UNRESOLVED.message",
    actionKey: "errmap.REMOTE_MOUNT_UNRESOLVED.action",
  },
  PROBE_UNAVAILABLE: {
    messageKey: "errmap.PROBE_UNAVAILABLE.message",
    actionKey: "errmap.PROBE_UNAVAILABLE.action",
  },
  RESOURCE_CONFLICT: {
    messageKey: "errmap.RESOURCE_CONFLICT.message",
    actionKey: "errmap.RESOURCE_CONFLICT.action",
  },
  IDENTITY_AMBIGUOUS: {
    messageKey: "errmap.IDENTITY_AMBIGUOUS.message",
    actionKey: "errmap.IDENTITY_AMBIGUOUS.action",
  },
  IMPORT_BLOCKED: {
    messageKey: "errmap.IMPORT_BLOCKED.message",
    actionKey: "errmap.IMPORT_BLOCKED.action",
  },
  NETWORK_APPLY_BLOCKED: {
    messageKey: "errmap.NETWORK_APPLY_BLOCKED.message",
    actionKey: "errmap.NETWORK_APPLY_BLOCKED.action",
  },
  NETWORK_INTENT_INVALID: {
    messageKey: "errmap.NETWORK_INTENT_INVALID.message",
    actionKey: "errmap.NETWORK_INTENT_INVALID.action",
  },
  NETWORK_OBSERVATION_MALFORMED: {
    messageKey: "errmap.NETWORK_OBSERVATION_MALFORMED.message",
    actionKey: "errmap.NETWORK_OBSERVATION_MALFORMED.action",
  },
  NETWORK_SOURCE_FAILED: {
    messageKey: "errmap.NETWORK_SOURCE_FAILED.message",
    actionKey: "errmap.NETWORK_SOURCE_FAILED.action",
  },
  SOURCE_MISSING: {
    messageKey: "errmap.SOURCE_MISSING.message",
    actionKey: "errmap.SOURCE_MISSING.action",
  },
  SOURCE_UNSTABLE: {
    messageKey: "errmap.SOURCE_UNSTABLE.message",
    actionKey: "errmap.SOURCE_UNSTABLE.action",
  },
  DESTINATION_CHANGED: {
    messageKey: "errmap.DESTINATION_CHANGED.message",
    actionKey: "errmap.DESTINATION_CHANGED.action",
  },
  DESTINATION_MISSING: {
    messageKey: "errmap.DESTINATION_MISSING.message",
    actionKey: "errmap.DESTINATION_MISSING.action",
  },
  SFTP_HOST_KEY_MISMATCH: {
    messageKey: "errmap.SFTP_HOST_KEY_MISMATCH.message",
    actionKey: "errmap.SFTP_HOST_KEY_MISMATCH.action",
  },
  LIFECYCLE_CONFLICT: {
    messageKey: "errmap.LIFECYCLE_CONFLICT.message",
    actionKey: "errmap.LIFECYCLE_CONFLICT.action",
  },
  COMMIT_UNCERTAIN: {
    messageKey: "errmap.COMMIT_UNCERTAIN.message",
    actionKey: "errmap.COMMIT_UNCERTAIN.action",
  },
  RESTIC_HISTORY_UNKNOWN: {
    messageKey: "errmap.RESTIC_HISTORY_UNKNOWN.message",
    actionKey: "errmap.RESTIC_HISTORY_UNKNOWN.action",
  },
  RESTIC_SOURCE_ERRORS: {
    messageKey: "errmap.RESTIC_SOURCE_ERRORS.message",
    actionKey: "errmap.RESTIC_SOURCE_ERRORS.action",
  },
  CONFIG_ARCHIVE_INVALID: {
    messageKey: "errmap.CONFIG_ARCHIVE_INVALID.message",
    actionKey: "errmap.CONFIG_ARCHIVE_INVALID.action",
  },
  CONFIG_ARCHIVE_TEST_INVALID: {
    messageKey: "errmap.CONFIG_ARCHIVE_TEST_INVALID.message",
    actionKey: "errmap.CONFIG_ARCHIVE_TEST_INVALID.action",
  },
  RECOVERY_ARCHIVE_INVALID: {
    messageKey: "errmap.RECOVERY_ARCHIVE_INVALID.message",
    actionKey: "errmap.RECOVERY_ARCHIVE_INVALID.action",
  },
  UPGRADE_PACKAGE_INVALID: {
    messageKey: "errmap.UPGRADE_PACKAGE_INVALID.message",
    actionKey: "errmap.UPGRADE_PACKAGE_INVALID.action",
  },
  UPGRADE_FAILED: {
    messageKey: "errmap.UPGRADE_FAILED.message",
    actionKey: "errmap.UPGRADE_FAILED.action",
  },
  CONTAINER_ENGINE_UNSUPPORTED: {
    messageKey: "errmap.CONTAINER_ENGINE_UNSUPPORTED.message",
    actionKey: "errmap.CONTAINER_ENGINE_UNSUPPORTED.action",
  },
  CONTAINER_RUNTIME_UNAVAILABLE: {
    messageKey: "errmap.CONTAINER_RUNTIME_UNAVAILABLE.message",
    actionKey: "errmap.CONTAINER_RUNTIME_UNAVAILABLE.action",
  },
  CAPABILITY_UNSUPPORTED: {
    messageKey: "errmap.CAPABILITY_UNSUPPORTED.message",
    actionKey: "errmap.CAPABILITY_UNSUPPORTED.action",
  },
  SETTING_INVALID: {
    messageKey: "errmap.SETTING_INVALID.message",
    actionKey: "errmap.SETTING_INVALID.action",
  },
  PKG_CONFIRMATION_REQUIRED: {
    messageKey: "errmap.PKG_CONFIRMATION_REQUIRED.message",
    actionKey: "errmap.PKG_CONFIRMATION_REQUIRED.action",
  },
  BOOTSTRAP_CLAIM_ESTABLISHED: {
    messageKey: "errmap.BOOTSTRAP_CLAIM_ESTABLISHED.message",
    actionKey: "errmap.BOOTSTRAP_CLAIM_ESTABLISHED.action",
  },
  CREDENTIAL_INVALID: {
    messageKey: "errmap.CREDENTIAL_INVALID.message",
    actionKey: "errmap.CREDENTIAL_INVALID.action",
  },
  SECRET_KEY_INVALID: {
    messageKey: "errmap.SECRET_KEY_INVALID.message",
    actionKey: "errmap.SECRET_KEY_INVALID.action",
  },
  IDENTITY_CHANGED: {
    messageKey: "errmap.IDENTITY_CHANGED.message",
    actionKey: "errmap.IDENTITY_CHANGED.action",
  },
  IDENTITY_DISPUTED: {
    messageKey: "errmap.IDENTITY_DISPUTED.message",
    actionKey: "errmap.IDENTITY_DISPUTED.action",
  },
  IDENTITY_UNVERIFIED: {
    messageKey: "errmap.IDENTITY_UNVERIFIED.message",
    actionKey: "errmap.IDENTITY_UNVERIFIED.action",
  },
  ALLOCATOR_FROZEN: {
    messageKey: "errmap.ALLOCATOR_FROZEN.message",
    actionKey: "errmap.ALLOCATOR_FROZEN.action",
  },
  CERT_MATERIAL_INVALID: {
    messageKey: "errmap.CERT_MATERIAL_INVALID.message",
    actionKey: "errmap.CERT_MATERIAL_INVALID.action",
  },
  CERT_ANCHOR_DAMAGED: {
    messageKey: "errmap.CERT_ANCHOR_DAMAGED.message",
    actionKey: "errmap.CERT_ANCHOR_DAMAGED.action",
  },
  CONFIG_VAULT_AUTH_FAILED: {
    messageKey: "errmap.CONFIG_VAULT_AUTH_FAILED.message",
    actionKey: "errmap.CONFIG_VAULT_AUTH_FAILED.action",
  },
  CONFIG_VAULT_ENCRYPT_FAILED: {
    messageKey: "errmap.CONFIG_VAULT_ENCRYPT_FAILED.message",
    actionKey: "errmap.CONFIG_VAULT_ENCRYPT_FAILED.action",
  },
  SUPPORT_GRANT_CONSUMED: {
    messageKey: "errmap.SUPPORT_GRANT_CONSUMED.message",
    actionKey: "errmap.SUPPORT_GRANT_CONSUMED.action",
  },
  SUPPORT_GRANT_EXPIRED: {
    messageKey: "errmap.SUPPORT_GRANT_EXPIRED.message",
    actionKey: "errmap.SUPPORT_GRANT_EXPIRED.action",
  },
};

/** Copy for a code OUTSIDE the declared set (honest fallback — the raw
 * code still renders verbatim in the alert line and the fold; §I.2 forbids
 * disguising it as a familiar error). */
export const UNKNOWN_CODE_COPY: ErrorCodeCopy = {
  messageKey: "errmap.fallback.message",
  actionKey: "errmap.fallback.action",
};

/** Resolves the copy for one wire code: the mapped row when the code is
 * declared, the honest fallback otherwise. */
export function errorCodeCopy(code: string): ErrorCodeCopy {
  if (code in ERROR_CODE_COPY) return ERROR_CODE_COPY[code as ApiErrorCode];
  return UNKNOWN_CODE_COPY;
}
