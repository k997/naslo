//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

/// internal/errs Declare/Define 词表逐字镜像(internal/apidoc ErrorCodes 同源钉测)
enum ApiErrorCode {
  RESOURCE_VERSION_CONFLICT._(r'RESOURCE_VERSION_CONFLICT'),
  DEPENDENCY_BLOCKED._(r'DEPENDENCY_BLOCKED'),
  ALREADY_EXISTS._(r'ALREADY_EXISTS'),
  OPERATION_IN_PROGRESS._(r'OPERATION_IN_PROGRESS'),
  NOT_FOUND._(r'NOT_FOUND'),
  PERMISSION_DENIED._(r'PERMISSION_DENIED'),
  SCHEMA_INVALID._(r'SCHEMA_INVALID'),
  UNSUPPORTED._(r'UNSUPPORTED'),
  NOT_IMPLEMENTED._(r'NOT_IMPLEMENTED'),
  OBSERVATION_STALE._(r'OBSERVATION_STALE'),
  OPERATION_UNCERTAIN._(r'OPERATION_UNCERTAIN'),
  PRECONDITION_REQUIRED._(r'PRECONDITION_REQUIRED'),
  IDEMPOTENCY_KEY_REQUIRED._(r'IDEMPOTENCY_KEY_REQUIRED'),
  IDEMPOTENCY_KEY_REUSED._(r'IDEMPOTENCY_KEY_REUSED'),
  PAYLOAD_TOO_LARGE._(r'PAYLOAD_TOO_LARGE'),
  MALFORMED_BODY._(r'MALFORMED_BODY'),
  UNAUTHORIZED._(r'UNAUTHORIZED'),
  UNSUPPORTED_MEDIA_TYPE._(r'UNSUPPORTED_MEDIA_TYPE'),
  METHOD_NOT_ALLOWED._(r'METHOD_NOT_ALLOWED'),
  TIMEOUT._(r'TIMEOUT'),
  SERVER_BUSY._(r'SERVER_BUSY'),
  INTERNAL._(r'INTERNAL'),
  RESCAN_REQUIRED._(r'RESCAN_REQUIRED'),
  OBJECT_TOKEN_EXPIRED._(r'OBJECT_TOKEN_EXPIRED'),
  OBJECT_GONE._(r'OBJECT_GONE'),
  OBJECT_DRIFTED._(r'OBJECT_DRIFTED'),
  RANGE_NOT_SATISFIABLE._(r'RANGE_NOT_SATISFIABLE'),
  CHUNK_OFFSET_CONFLICT._(r'CHUNK_OFFSET_CONFLICT'),
  QUOTA_EXCEEDED._(r'QUOTA_EXCEEDED'),
  TARGET_OCCUPIED._(r'TARGET_OCCUPIED'),
  COMMIT_UNCERTAIN._(r'COMMIT_UNCERTAIN'),
  STAGING_DRIFTED._(r'STAGING_DRIFTED'),
  TRASH_DISABLED._(r'TRASH_DISABLED'),
  TRASH_UNSETTLED._(r'TRASH_UNSETTLED'),
  TRASH_NOT_ACTIVE._(r'TRASH_NOT_ACTIVE'),
  TRASH_DRIFT._(r'TRASH_DRIFT'),
  SOURCE_MISSING._(r'SOURCE_MISSING'),
  OBJECT_UNREACHABLE._(r'OBJECT_UNREACHABLE'),
  MOUNT_BOUNDARY._(r'MOUNT_BOUNDARY'),
  ARCHIVE_ESCAPE._(r'ARCHIVE_ESCAPE'),
  SNAPSHOT_UNSUPPORTED._(r'SNAPSHOT_UNSUPPORTED'),
  RESTORE_CONFLICT._(r'RESTORE_CONFLICT'),
  EXTERNAL_UNSUPPORTED._(r'EXTERNAL_UNSUPPORTED'),
  CONFIG_ARCHIVE_INVALID._(r'CONFIG_ARCHIVE_INVALID'),
  DESTINATION_CHANGED._(r'DESTINATION_CHANGED'),
  DESTINATION_MISSING._(r'DESTINATION_MISSING'),
  SOURCE_UNSTABLE._(r'SOURCE_UNSTABLE'),
  PASS_CANCELED._(r'PASS_CANCELED'),
  CAPABILITY_UNSUPPORTED._(r'CAPABILITY_UNSUPPORTED'),
  SFTP_HOST_KEY_MISMATCH._(r'SFTP_HOST_KEY_MISMATCH'),
  IDENTITY_AMBIGUOUS._(r'IDENTITY_AMBIGUOUS'),
  SPACE_NOT_MANAGED._(r'SPACE_NOT_MANAGED'),
  MOUNT_TARGET_UNRESOLVED._(r'MOUNT_TARGET_UNRESOLVED'),
  MIGRATION_WRITE_WINDOW_OPEN._(r'MIGRATION_WRITE_WINDOW_OPEN'),
  MIGRATION_VERIFY_FAILED._(r'MIGRATION_VERIFY_FAILED'),
  MIGRATION_NOT_ADJUDICABLE._(r'MIGRATION_NOT_ADJUDICABLE'),
  IMPORT_BLOCKED._(r'IMPORT_BLOCKED'),
  DEVICE_IDENTITY_MISMATCH._(r'DEVICE_IDENTITY_MISMATCH'),
  SYSTEM_DEVICE_PROTECTED._(r'SYSTEM_DEVICE_PROTECTED'),
  DEVICE_REFERENCED._(r'DEVICE_REFERENCED'),
  STORAGE_QUOTA_EXCEEDED._(r'STORAGE_QUOTA_EXCEEDED'),
  NESTED_MOUNTS._(r'NESTED_MOUNTS'),
  CREDENTIAL_INVALID._(r'CREDENTIAL_INVALID'),
  BOOTSTRAP_CLAIM_ESTABLISHED._(r'BOOTSTRAP_CLAIM_ESTABLISHED'),
  SECRET_KEY_INVALID._(r'SECRET_KEY_INVALID'),
  ALLOCATOR_FROZEN._(r'ALLOCATOR_FROZEN'),
  CERT_MATERIAL_INVALID._(r'CERT_MATERIAL_INVALID'),
  CERT_ANCHOR_DAMAGED._(r'CERT_ANCHOR_DAMAGED'),
  SETTING_INVALID._(r'SETTING_INVALID'),
  HOST_COMMAND_FAILED._(r'HOST_COMMAND_FAILED'),
  NETWORK_SOURCE_FAILED._(r'NETWORK_SOURCE_FAILED'),
  NETWORK_OBSERVATION_MALFORMED._(r'NETWORK_OBSERVATION_MALFORMED'),
  NETWORK_INTENT_INVALID._(r'NETWORK_INTENT_INVALID'),
  NETWORK_APPLY_BLOCKED._(r'NETWORK_APPLY_BLOCKED'),
  RECOVERY_ARCHIVE_INVALID._(r'RECOVERY_ARCHIVE_INVALID'),
  LIFECYCLE_CONFLICT._(r'LIFECYCLE_CONFLICT'),
  UPGRADE_FAILED._(r'UPGRADE_FAILED'),
  UPGRADE_PACKAGE_INVALID._(r'UPGRADE_PACKAGE_INVALID'),
  PROBE_UNAVAILABLE._(r'PROBE_UNAVAILABLE'),
  REMOTE_MOUNT_UNRESOLVED._(r'REMOTE_MOUNT_UNRESOLVED'),
  SUPPORT_GRANT_CONSUMED._(r'SUPPORT_GRANT_CONSUMED'),
  SUPPORT_GRANT_EXPIRED._(r'SUPPORT_GRANT_EXPIRED'),
  PKG_CONFIRMATION_REQUIRED._(r'PKG_CONFIRMATION_REQUIRED'),
  CONTAINER_RUNTIME_UNAVAILABLE._(r'CONTAINER_RUNTIME_UNAVAILABLE'),
  CONTAINER_ENGINE_UNSUPPORTED._(r'CONTAINER_ENGINE_UNSUPPORTED'),
  RESTIC_HISTORY_UNKNOWN._(r'RESTIC_HISTORY_UNKNOWN'),
  RESTIC_SOURCE_ERRORS._(r'RESTIC_SOURCE_ERRORS'),
  CONFIG_VAULT_AUTH_FAILED._(r'CONFIG_VAULT_AUTH_FAILED'),
  CONFIG_VAULT_ENCRYPT_FAILED._(r'CONFIG_VAULT_ENCRYPT_FAILED'),
  RESOURCE_CONFLICT._(r'RESOURCE_CONFLICT'),
  IDENTITY_CHANGED._(r'IDENTITY_CHANGED'),
  IDENTITY_DISPUTED._(r'IDENTITY_DISPUTED'),
  IDENTITY_UNVERIFIED._(r'IDENTITY_UNVERIFIED'),
  POOL_BUSY._(r'POOL_BUSY'),
  POOL_IDENTITY_MISMATCH._(r'POOL_IDENTITY_MISMATCH'),
  HELPER_CONFIG_INVALID._(r'HELPER_CONFIG_INVALID'),
  HELPER_IDENTITY_REFUSED._(r'HELPER_IDENTITY_REFUSED'),
  ACTION_UNKNOWN._(r'ACTION_UNKNOWN'),
  HELPER_GATE_REFUSED._(r'HELPER_GATE_REFUSED'),
  INVOCATION_FAILED._(r'INVOCATION_FAILED'),
  INVOCATION_UNCERTAIN._(r'INVOCATION_UNCERTAIN'),
  HELPER_IN_USE._(r'HELPER_IN_USE'),
  HELPER_GUARD_UNAVAILABLE._(r'HELPER_GUARD_UNAVAILABLE'),
  EXEC_CLASS_UNREGISTERED._(r'EXEC_CLASS_UNREGISTERED'),
  EXEC_ARGV_REJECTED._(r'EXEC_ARGV_REJECTED'),
  EXEC_ENV_REJECTED._(r'EXEC_ENV_REJECTED'),
  EXEC_START_FAILED._(r'EXEC_START_FAILED'),
  EXEC_CANCELLED._(r'EXEC_CANCELLED'),
  EXEC_TIMEOUT._(r'EXEC_TIMEOUT'),
  EXEC_KILLED._(r'EXEC_KILLED'),
  EXEC_UNCERTAIN._(r'EXEC_UNCERTAIN'),
  RECOVERY_REQUIRED._(r'RECOVERY_REQUIRED'),
  INSTANCE_HELD._(r'INSTANCE_HELD'),
  ;

  /// Instantiate a new enum with the provided value.
  const ApiErrorCode._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [ApiErrorCode] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static ApiErrorCode? fromJson(dynamic value) => ApiErrorCodeTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [ApiErrorCode]
  /// that were successfully decoded from the passed [JSON][json].
  static List<ApiErrorCode> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ApiErrorCode>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ApiErrorCode.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [ApiErrorCode] to String,
/// and [decode] dynamic data back to [ApiErrorCode].
class ApiErrorCodeTypeTransformer {
  factory ApiErrorCodeTypeTransformer() => _instance ??= const ApiErrorCodeTypeTransformer._();

  const ApiErrorCodeTypeTransformer._();

  /// Encodes this enum as a value suitable for JSON.
  String encode(ApiErrorCode data) => data._value;

  /// Returns the instance of [ApiErrorCode] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  ApiErrorCode? decode(dynamic data, {bool allowNull = true}) {
    if (data is ApiErrorCode) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'RESOURCE_VERSION_CONFLICT': return ApiErrorCode.RESOURCE_VERSION_CONFLICT;
        case r'DEPENDENCY_BLOCKED': return ApiErrorCode.DEPENDENCY_BLOCKED;
        case r'ALREADY_EXISTS': return ApiErrorCode.ALREADY_EXISTS;
        case r'OPERATION_IN_PROGRESS': return ApiErrorCode.OPERATION_IN_PROGRESS;
        case r'NOT_FOUND': return ApiErrorCode.NOT_FOUND;
        case r'PERMISSION_DENIED': return ApiErrorCode.PERMISSION_DENIED;
        case r'SCHEMA_INVALID': return ApiErrorCode.SCHEMA_INVALID;
        case r'UNSUPPORTED': return ApiErrorCode.UNSUPPORTED;
        case r'NOT_IMPLEMENTED': return ApiErrorCode.NOT_IMPLEMENTED;
        case r'OBSERVATION_STALE': return ApiErrorCode.OBSERVATION_STALE;
        case r'OPERATION_UNCERTAIN': return ApiErrorCode.OPERATION_UNCERTAIN;
        case r'PRECONDITION_REQUIRED': return ApiErrorCode.PRECONDITION_REQUIRED;
        case r'IDEMPOTENCY_KEY_REQUIRED': return ApiErrorCode.IDEMPOTENCY_KEY_REQUIRED;
        case r'IDEMPOTENCY_KEY_REUSED': return ApiErrorCode.IDEMPOTENCY_KEY_REUSED;
        case r'PAYLOAD_TOO_LARGE': return ApiErrorCode.PAYLOAD_TOO_LARGE;
        case r'MALFORMED_BODY': return ApiErrorCode.MALFORMED_BODY;
        case r'UNAUTHORIZED': return ApiErrorCode.UNAUTHORIZED;
        case r'UNSUPPORTED_MEDIA_TYPE': return ApiErrorCode.UNSUPPORTED_MEDIA_TYPE;
        case r'METHOD_NOT_ALLOWED': return ApiErrorCode.METHOD_NOT_ALLOWED;
        case r'TIMEOUT': return ApiErrorCode.TIMEOUT;
        case r'SERVER_BUSY': return ApiErrorCode.SERVER_BUSY;
        case r'INTERNAL': return ApiErrorCode.INTERNAL;
        case r'RESCAN_REQUIRED': return ApiErrorCode.RESCAN_REQUIRED;
        case r'OBJECT_TOKEN_EXPIRED': return ApiErrorCode.OBJECT_TOKEN_EXPIRED;
        case r'OBJECT_GONE': return ApiErrorCode.OBJECT_GONE;
        case r'OBJECT_DRIFTED': return ApiErrorCode.OBJECT_DRIFTED;
        case r'RANGE_NOT_SATISFIABLE': return ApiErrorCode.RANGE_NOT_SATISFIABLE;
        case r'CHUNK_OFFSET_CONFLICT': return ApiErrorCode.CHUNK_OFFSET_CONFLICT;
        case r'QUOTA_EXCEEDED': return ApiErrorCode.QUOTA_EXCEEDED;
        case r'TARGET_OCCUPIED': return ApiErrorCode.TARGET_OCCUPIED;
        case r'COMMIT_UNCERTAIN': return ApiErrorCode.COMMIT_UNCERTAIN;
        case r'STAGING_DRIFTED': return ApiErrorCode.STAGING_DRIFTED;
        case r'TRASH_DISABLED': return ApiErrorCode.TRASH_DISABLED;
        case r'TRASH_UNSETTLED': return ApiErrorCode.TRASH_UNSETTLED;
        case r'TRASH_NOT_ACTIVE': return ApiErrorCode.TRASH_NOT_ACTIVE;
        case r'TRASH_DRIFT': return ApiErrorCode.TRASH_DRIFT;
        case r'SOURCE_MISSING': return ApiErrorCode.SOURCE_MISSING;
        case r'OBJECT_UNREACHABLE': return ApiErrorCode.OBJECT_UNREACHABLE;
        case r'MOUNT_BOUNDARY': return ApiErrorCode.MOUNT_BOUNDARY;
        case r'ARCHIVE_ESCAPE': return ApiErrorCode.ARCHIVE_ESCAPE;
        case r'SNAPSHOT_UNSUPPORTED': return ApiErrorCode.SNAPSHOT_UNSUPPORTED;
        case r'RESTORE_CONFLICT': return ApiErrorCode.RESTORE_CONFLICT;
        case r'EXTERNAL_UNSUPPORTED': return ApiErrorCode.EXTERNAL_UNSUPPORTED;
        case r'CONFIG_ARCHIVE_INVALID': return ApiErrorCode.CONFIG_ARCHIVE_INVALID;
        case r'DESTINATION_CHANGED': return ApiErrorCode.DESTINATION_CHANGED;
        case r'DESTINATION_MISSING': return ApiErrorCode.DESTINATION_MISSING;
        case r'SOURCE_UNSTABLE': return ApiErrorCode.SOURCE_UNSTABLE;
        case r'PASS_CANCELED': return ApiErrorCode.PASS_CANCELED;
        case r'CAPABILITY_UNSUPPORTED': return ApiErrorCode.CAPABILITY_UNSUPPORTED;
        case r'SFTP_HOST_KEY_MISMATCH': return ApiErrorCode.SFTP_HOST_KEY_MISMATCH;
        case r'IDENTITY_AMBIGUOUS': return ApiErrorCode.IDENTITY_AMBIGUOUS;
        case r'SPACE_NOT_MANAGED': return ApiErrorCode.SPACE_NOT_MANAGED;
        case r'MOUNT_TARGET_UNRESOLVED': return ApiErrorCode.MOUNT_TARGET_UNRESOLVED;
        case r'MIGRATION_WRITE_WINDOW_OPEN': return ApiErrorCode.MIGRATION_WRITE_WINDOW_OPEN;
        case r'MIGRATION_VERIFY_FAILED': return ApiErrorCode.MIGRATION_VERIFY_FAILED;
        case r'MIGRATION_NOT_ADJUDICABLE': return ApiErrorCode.MIGRATION_NOT_ADJUDICABLE;
        case r'IMPORT_BLOCKED': return ApiErrorCode.IMPORT_BLOCKED;
        case r'DEVICE_IDENTITY_MISMATCH': return ApiErrorCode.DEVICE_IDENTITY_MISMATCH;
        case r'SYSTEM_DEVICE_PROTECTED': return ApiErrorCode.SYSTEM_DEVICE_PROTECTED;
        case r'DEVICE_REFERENCED': return ApiErrorCode.DEVICE_REFERENCED;
        case r'STORAGE_QUOTA_EXCEEDED': return ApiErrorCode.STORAGE_QUOTA_EXCEEDED;
        case r'NESTED_MOUNTS': return ApiErrorCode.NESTED_MOUNTS;
        case r'CREDENTIAL_INVALID': return ApiErrorCode.CREDENTIAL_INVALID;
        case r'BOOTSTRAP_CLAIM_ESTABLISHED': return ApiErrorCode.BOOTSTRAP_CLAIM_ESTABLISHED;
        case r'SECRET_KEY_INVALID': return ApiErrorCode.SECRET_KEY_INVALID;
        case r'ALLOCATOR_FROZEN': return ApiErrorCode.ALLOCATOR_FROZEN;
        case r'CERT_MATERIAL_INVALID': return ApiErrorCode.CERT_MATERIAL_INVALID;
        case r'CERT_ANCHOR_DAMAGED': return ApiErrorCode.CERT_ANCHOR_DAMAGED;
        case r'SETTING_INVALID': return ApiErrorCode.SETTING_INVALID;
        case r'HOST_COMMAND_FAILED': return ApiErrorCode.HOST_COMMAND_FAILED;
        case r'NETWORK_SOURCE_FAILED': return ApiErrorCode.NETWORK_SOURCE_FAILED;
        case r'NETWORK_OBSERVATION_MALFORMED': return ApiErrorCode.NETWORK_OBSERVATION_MALFORMED;
        case r'NETWORK_INTENT_INVALID': return ApiErrorCode.NETWORK_INTENT_INVALID;
        case r'NETWORK_APPLY_BLOCKED': return ApiErrorCode.NETWORK_APPLY_BLOCKED;
        case r'RECOVERY_ARCHIVE_INVALID': return ApiErrorCode.RECOVERY_ARCHIVE_INVALID;
        case r'LIFECYCLE_CONFLICT': return ApiErrorCode.LIFECYCLE_CONFLICT;
        case r'UPGRADE_FAILED': return ApiErrorCode.UPGRADE_FAILED;
        case r'UPGRADE_PACKAGE_INVALID': return ApiErrorCode.UPGRADE_PACKAGE_INVALID;
        case r'PROBE_UNAVAILABLE': return ApiErrorCode.PROBE_UNAVAILABLE;
        case r'REMOTE_MOUNT_UNRESOLVED': return ApiErrorCode.REMOTE_MOUNT_UNRESOLVED;
        case r'SUPPORT_GRANT_CONSUMED': return ApiErrorCode.SUPPORT_GRANT_CONSUMED;
        case r'SUPPORT_GRANT_EXPIRED': return ApiErrorCode.SUPPORT_GRANT_EXPIRED;
        case r'PKG_CONFIRMATION_REQUIRED': return ApiErrorCode.PKG_CONFIRMATION_REQUIRED;
        case r'CONTAINER_RUNTIME_UNAVAILABLE': return ApiErrorCode.CONTAINER_RUNTIME_UNAVAILABLE;
        case r'CONTAINER_ENGINE_UNSUPPORTED': return ApiErrorCode.CONTAINER_ENGINE_UNSUPPORTED;
        case r'RESTIC_HISTORY_UNKNOWN': return ApiErrorCode.RESTIC_HISTORY_UNKNOWN;
        case r'RESTIC_SOURCE_ERRORS': return ApiErrorCode.RESTIC_SOURCE_ERRORS;
        case r'CONFIG_VAULT_AUTH_FAILED': return ApiErrorCode.CONFIG_VAULT_AUTH_FAILED;
        case r'CONFIG_VAULT_ENCRYPT_FAILED': return ApiErrorCode.CONFIG_VAULT_ENCRYPT_FAILED;
        case r'RESOURCE_CONFLICT': return ApiErrorCode.RESOURCE_CONFLICT;
        case r'IDENTITY_CHANGED': return ApiErrorCode.IDENTITY_CHANGED;
        case r'IDENTITY_DISPUTED': return ApiErrorCode.IDENTITY_DISPUTED;
        case r'IDENTITY_UNVERIFIED': return ApiErrorCode.IDENTITY_UNVERIFIED;
        case r'POOL_BUSY': return ApiErrorCode.POOL_BUSY;
        case r'POOL_IDENTITY_MISMATCH': return ApiErrorCode.POOL_IDENTITY_MISMATCH;
        case r'HELPER_CONFIG_INVALID': return ApiErrorCode.HELPER_CONFIG_INVALID;
        case r'HELPER_IDENTITY_REFUSED': return ApiErrorCode.HELPER_IDENTITY_REFUSED;
        case r'ACTION_UNKNOWN': return ApiErrorCode.ACTION_UNKNOWN;
        case r'HELPER_GATE_REFUSED': return ApiErrorCode.HELPER_GATE_REFUSED;
        case r'INVOCATION_FAILED': return ApiErrorCode.INVOCATION_FAILED;
        case r'INVOCATION_UNCERTAIN': return ApiErrorCode.INVOCATION_UNCERTAIN;
        case r'HELPER_IN_USE': return ApiErrorCode.HELPER_IN_USE;
        case r'HELPER_GUARD_UNAVAILABLE': return ApiErrorCode.HELPER_GUARD_UNAVAILABLE;
        case r'EXEC_CLASS_UNREGISTERED': return ApiErrorCode.EXEC_CLASS_UNREGISTERED;
        case r'EXEC_ARGV_REJECTED': return ApiErrorCode.EXEC_ARGV_REJECTED;
        case r'EXEC_ENV_REJECTED': return ApiErrorCode.EXEC_ENV_REJECTED;
        case r'EXEC_START_FAILED': return ApiErrorCode.EXEC_START_FAILED;
        case r'EXEC_CANCELLED': return ApiErrorCode.EXEC_CANCELLED;
        case r'EXEC_TIMEOUT': return ApiErrorCode.EXEC_TIMEOUT;
        case r'EXEC_KILLED': return ApiErrorCode.EXEC_KILLED;
        case r'EXEC_UNCERTAIN': return ApiErrorCode.EXEC_UNCERTAIN;
        case r'RECOVERY_REQUIRED': return ApiErrorCode.RECOVERY_REQUIRED;
        case r'INSTANCE_HELD': return ApiErrorCode.INSTANCE_HELD;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static ApiErrorCodeTypeTransformer? _instance;
}
