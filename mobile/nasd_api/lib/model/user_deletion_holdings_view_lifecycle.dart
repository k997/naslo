//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class UserDeletionHoldingsViewLifecycle {
  /// Returns a new [UserDeletionHoldingsViewLifecycle] instance.
  UserDeletionHoldingsViewLifecycle({
    required this.activeNasloSessions,
    required this.principalDisableRequired,
    required this.smbWithdrawalRequired,
    required this.smbSupplied,
    required this.smbGateState,
    required this.connectionTerminationScope,
    required this.otherClientTreesMayBeDisconnected,
    required this.unixIdentityBindingRetained,
    required this.hostUnixAccountDeleted,
    required this.filesDeleted,
  });

  /// Active Naslo sessions the disable lifecycle will revoke
  ///
  /// Minimum value: 0
  int activeNasloSessions;

  /// True when the principal is not already DISABLED
  bool principalDisableRequired;

  /// True when recorded SMB supply or gate state requires withdrawal
  bool smbWithdrawalRequired;

  /// Whether an SMB credential supply fact is recorded
  bool smbSupplied;

  UserDeletionHoldingsViewLifecycleSmbGateStateEnum smbGateState;

  /// Connection closure is observed at share scope
  UserDeletionHoldingsViewLifecycleConnectionTerminationScopeEnum connectionTerminationScope;

  /// Other client trees on an affected share may also be disconnected
  bool otherClientTreesMayBeDisconnected;

  /// The Unix name and numeric identity binding remain as a tombstone
  bool unixIdentityBindingRetained;

  /// Protocol deletion never calls host account deletion
  bool hostUnixAccountDeleted;

  /// Protocol account deletion does not delete files
  bool filesDeleted;

  @override
  bool operator ==(Object other) => identical(this, other) || other is UserDeletionHoldingsViewLifecycle &&
    other.activeNasloSessions == activeNasloSessions &&
    other.principalDisableRequired == principalDisableRequired &&
    other.smbWithdrawalRequired == smbWithdrawalRequired &&
    other.smbSupplied == smbSupplied &&
    other.smbGateState == smbGateState &&
    other.connectionTerminationScope == connectionTerminationScope &&
    other.otherClientTreesMayBeDisconnected == otherClientTreesMayBeDisconnected &&
    other.unixIdentityBindingRetained == unixIdentityBindingRetained &&
    other.hostUnixAccountDeleted == hostUnixAccountDeleted &&
    other.filesDeleted == filesDeleted;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (activeNasloSessions.hashCode) +
    (principalDisableRequired.hashCode) +
    (smbWithdrawalRequired.hashCode) +
    (smbSupplied.hashCode) +
    (smbGateState.hashCode) +
    (connectionTerminationScope.hashCode) +
    (otherClientTreesMayBeDisconnected.hashCode) +
    (unixIdentityBindingRetained.hashCode) +
    (hostUnixAccountDeleted.hashCode) +
    (filesDeleted.hashCode);

  @override
  String toString() => 'UserDeletionHoldingsViewLifecycle[activeNasloSessions=$activeNasloSessions, principalDisableRequired=$principalDisableRequired, smbWithdrawalRequired=$smbWithdrawalRequired, smbSupplied=$smbSupplied, smbGateState=$smbGateState, connectionTerminationScope=$connectionTerminationScope, otherClientTreesMayBeDisconnected=$otherClientTreesMayBeDisconnected, unixIdentityBindingRetained=$unixIdentityBindingRetained, hostUnixAccountDeleted=$hostUnixAccountDeleted, filesDeleted=$filesDeleted]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'activeNasloSessions'] = this.activeNasloSessions;
      json[r'principalDisableRequired'] = this.principalDisableRequired;
      json[r'smbWithdrawalRequired'] = this.smbWithdrawalRequired;
      json[r'smbSupplied'] = this.smbSupplied;
      json[r'smbGateState'] = this.smbGateState;
      json[r'connectionTerminationScope'] = this.connectionTerminationScope;
      json[r'otherClientTreesMayBeDisconnected'] = this.otherClientTreesMayBeDisconnected;
      json[r'unixIdentityBindingRetained'] = this.unixIdentityBindingRetained;
      json[r'hostUnixAccountDeleted'] = this.hostUnixAccountDeleted;
      json[r'filesDeleted'] = this.filesDeleted;
    return json;
  }

  /// Returns a new [UserDeletionHoldingsViewLifecycle] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static UserDeletionHoldingsViewLifecycle? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'activeNasloSessions'), 'Required key "UserDeletionHoldingsViewLifecycle[activeNasloSessions]" is missing from JSON.');
        assert(json[r'activeNasloSessions'] != null, 'Required key "UserDeletionHoldingsViewLifecycle[activeNasloSessions]" has a null value in JSON.');
        assert(json.containsKey(r'principalDisableRequired'), 'Required key "UserDeletionHoldingsViewLifecycle[principalDisableRequired]" is missing from JSON.');
        assert(json[r'principalDisableRequired'] != null, 'Required key "UserDeletionHoldingsViewLifecycle[principalDisableRequired]" has a null value in JSON.');
        assert(json.containsKey(r'smbWithdrawalRequired'), 'Required key "UserDeletionHoldingsViewLifecycle[smbWithdrawalRequired]" is missing from JSON.');
        assert(json[r'smbWithdrawalRequired'] != null, 'Required key "UserDeletionHoldingsViewLifecycle[smbWithdrawalRequired]" has a null value in JSON.');
        assert(json.containsKey(r'smbSupplied'), 'Required key "UserDeletionHoldingsViewLifecycle[smbSupplied]" is missing from JSON.');
        assert(json[r'smbSupplied'] != null, 'Required key "UserDeletionHoldingsViewLifecycle[smbSupplied]" has a null value in JSON.');
        assert(json.containsKey(r'smbGateState'), 'Required key "UserDeletionHoldingsViewLifecycle[smbGateState]" is missing from JSON.');
        assert(json[r'smbGateState'] != null, 'Required key "UserDeletionHoldingsViewLifecycle[smbGateState]" has a null value in JSON.');
        assert(json.containsKey(r'connectionTerminationScope'), 'Required key "UserDeletionHoldingsViewLifecycle[connectionTerminationScope]" is missing from JSON.');
        assert(json[r'connectionTerminationScope'] != null, 'Required key "UserDeletionHoldingsViewLifecycle[connectionTerminationScope]" has a null value in JSON.');
        assert(json.containsKey(r'otherClientTreesMayBeDisconnected'), 'Required key "UserDeletionHoldingsViewLifecycle[otherClientTreesMayBeDisconnected]" is missing from JSON.');
        assert(json[r'otherClientTreesMayBeDisconnected'] != null, 'Required key "UserDeletionHoldingsViewLifecycle[otherClientTreesMayBeDisconnected]" has a null value in JSON.');
        assert(json.containsKey(r'unixIdentityBindingRetained'), 'Required key "UserDeletionHoldingsViewLifecycle[unixIdentityBindingRetained]" is missing from JSON.');
        assert(json[r'unixIdentityBindingRetained'] != null, 'Required key "UserDeletionHoldingsViewLifecycle[unixIdentityBindingRetained]" has a null value in JSON.');
        assert(json.containsKey(r'hostUnixAccountDeleted'), 'Required key "UserDeletionHoldingsViewLifecycle[hostUnixAccountDeleted]" is missing from JSON.');
        assert(json[r'hostUnixAccountDeleted'] != null, 'Required key "UserDeletionHoldingsViewLifecycle[hostUnixAccountDeleted]" has a null value in JSON.');
        assert(json.containsKey(r'filesDeleted'), 'Required key "UserDeletionHoldingsViewLifecycle[filesDeleted]" is missing from JSON.');
        assert(json[r'filesDeleted'] != null, 'Required key "UserDeletionHoldingsViewLifecycle[filesDeleted]" has a null value in JSON.');
        return true;
      }());

      return UserDeletionHoldingsViewLifecycle(
        activeNasloSessions: mapValueOfType<int>(json, r'activeNasloSessions')!,
        principalDisableRequired: mapValueOfType<bool>(json, r'principalDisableRequired')!,
        smbWithdrawalRequired: mapValueOfType<bool>(json, r'smbWithdrawalRequired')!,
        smbSupplied: mapValueOfType<bool>(json, r'smbSupplied')!,
        smbGateState: UserDeletionHoldingsViewLifecycleSmbGateStateEnum.fromJson(json[r'smbGateState'])!,
        connectionTerminationScope: UserDeletionHoldingsViewLifecycleConnectionTerminationScopeEnum.fromJson(json[r'connectionTerminationScope'])!,
        otherClientTreesMayBeDisconnected: mapValueOfType<bool>(json, r'otherClientTreesMayBeDisconnected')!,
        unixIdentityBindingRetained: mapValueOfType<bool>(json, r'unixIdentityBindingRetained')!,
        hostUnixAccountDeleted: mapValueOfType<bool>(json, r'hostUnixAccountDeleted')!,
        filesDeleted: mapValueOfType<bool>(json, r'filesDeleted')!,
      );
    }
    return null;
  }

  static List<UserDeletionHoldingsViewLifecycle> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <UserDeletionHoldingsViewLifecycle>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = UserDeletionHoldingsViewLifecycle.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, UserDeletionHoldingsViewLifecycle> mapFromJson(dynamic json) {
    final map = <String, UserDeletionHoldingsViewLifecycle>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = UserDeletionHoldingsViewLifecycle.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of UserDeletionHoldingsViewLifecycle-objects as value to a dart map
  static Map<String, List<UserDeletionHoldingsViewLifecycle>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<UserDeletionHoldingsViewLifecycle>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = UserDeletionHoldingsViewLifecycle.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'activeNasloSessions',
    'principalDisableRequired',
    'smbWithdrawalRequired',
    'smbSupplied',
    'smbGateState',
    'connectionTerminationScope',
    'otherClientTreesMayBeDisconnected',
    'unixIdentityBindingRetained',
    'hostUnixAccountDeleted',
    'filesDeleted',
  };
}


enum UserDeletionHoldingsViewLifecycleSmbGateStateEnum {
  NONE._(r'NONE'),
  PLACEHOLDER._(r'PLACEHOLDER'),
  ESTABLISHED._(r'ESTABLISHED'),
  UNCERTAIN._(r'UNCERTAIN'),
  DISABLED._(r'DISABLED'),
  WITHDRAWN._(r'WITHDRAWN'),
  UNKNOWN._(r'UNKNOWN'),
  ;

  /// Instantiate a new enum with the provided value.
  const UserDeletionHoldingsViewLifecycleSmbGateStateEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [UserDeletionHoldingsViewLifecycleSmbGateStateEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static UserDeletionHoldingsViewLifecycleSmbGateStateEnum? fromJson(dynamic value) => UserDeletionHoldingsViewLifecycleSmbGateStateEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [UserDeletionHoldingsViewLifecycleSmbGateStateEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<UserDeletionHoldingsViewLifecycleSmbGateStateEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <UserDeletionHoldingsViewLifecycleSmbGateStateEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = UserDeletionHoldingsViewLifecycleSmbGateStateEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [UserDeletionHoldingsViewLifecycleSmbGateStateEnum] to String,
/// and [decode] dynamic data back to [UserDeletionHoldingsViewLifecycleSmbGateStateEnum].
class UserDeletionHoldingsViewLifecycleSmbGateStateEnumTypeTransformer {
  factory UserDeletionHoldingsViewLifecycleSmbGateStateEnumTypeTransformer() => _instance ??= const UserDeletionHoldingsViewLifecycleSmbGateStateEnumTypeTransformer._();

  const UserDeletionHoldingsViewLifecycleSmbGateStateEnumTypeTransformer._();

  String encode(UserDeletionHoldingsViewLifecycleSmbGateStateEnum data) => data._value;

  /// Returns the instance of [UserDeletionHoldingsViewLifecycleSmbGateStateEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  UserDeletionHoldingsViewLifecycleSmbGateStateEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is UserDeletionHoldingsViewLifecycleSmbGateStateEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'NONE': return UserDeletionHoldingsViewLifecycleSmbGateStateEnum.NONE;
        case r'PLACEHOLDER': return UserDeletionHoldingsViewLifecycleSmbGateStateEnum.PLACEHOLDER;
        case r'ESTABLISHED': return UserDeletionHoldingsViewLifecycleSmbGateStateEnum.ESTABLISHED;
        case r'UNCERTAIN': return UserDeletionHoldingsViewLifecycleSmbGateStateEnum.UNCERTAIN;
        case r'DISABLED': return UserDeletionHoldingsViewLifecycleSmbGateStateEnum.DISABLED;
        case r'WITHDRAWN': return UserDeletionHoldingsViewLifecycleSmbGateStateEnum.WITHDRAWN;
        case r'UNKNOWN': return UserDeletionHoldingsViewLifecycleSmbGateStateEnum.UNKNOWN;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static UserDeletionHoldingsViewLifecycleSmbGateStateEnumTypeTransformer? _instance;
}


/// Connection closure is observed at share scope
enum UserDeletionHoldingsViewLifecycleConnectionTerminationScopeEnum {
  SHARE._(r'SHARE'),
  UNKNOWN._(r'UNKNOWN'),
  ;

  /// Instantiate a new enum with the provided value.
  const UserDeletionHoldingsViewLifecycleConnectionTerminationScopeEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [UserDeletionHoldingsViewLifecycleConnectionTerminationScopeEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static UserDeletionHoldingsViewLifecycleConnectionTerminationScopeEnum? fromJson(dynamic value) => UserDeletionHoldingsViewLifecycleConnectionTerminationScopeEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [UserDeletionHoldingsViewLifecycleConnectionTerminationScopeEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<UserDeletionHoldingsViewLifecycleConnectionTerminationScopeEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <UserDeletionHoldingsViewLifecycleConnectionTerminationScopeEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = UserDeletionHoldingsViewLifecycleConnectionTerminationScopeEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [UserDeletionHoldingsViewLifecycleConnectionTerminationScopeEnum] to String,
/// and [decode] dynamic data back to [UserDeletionHoldingsViewLifecycleConnectionTerminationScopeEnum].
class UserDeletionHoldingsViewLifecycleConnectionTerminationScopeEnumTypeTransformer {
  factory UserDeletionHoldingsViewLifecycleConnectionTerminationScopeEnumTypeTransformer() => _instance ??= const UserDeletionHoldingsViewLifecycleConnectionTerminationScopeEnumTypeTransformer._();

  const UserDeletionHoldingsViewLifecycleConnectionTerminationScopeEnumTypeTransformer._();

  String encode(UserDeletionHoldingsViewLifecycleConnectionTerminationScopeEnum data) => data._value;

  /// Returns the instance of [UserDeletionHoldingsViewLifecycleConnectionTerminationScopeEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  UserDeletionHoldingsViewLifecycleConnectionTerminationScopeEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is UserDeletionHoldingsViewLifecycleConnectionTerminationScopeEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'SHARE': return UserDeletionHoldingsViewLifecycleConnectionTerminationScopeEnum.SHARE;
        case r'UNKNOWN': return UserDeletionHoldingsViewLifecycleConnectionTerminationScopeEnum.UNKNOWN;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static UserDeletionHoldingsViewLifecycleConnectionTerminationScopeEnumTypeTransformer? _instance;
}
