//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SetupState {
  /// Returns a new [SetupState] instance.
  SetupState({
    required this.bootstrap,
    this.adminUid,
    this.adminName,
    this.role,
    this.managerPlane,
    this.unavailableSteps = const [],
    required this.nasName,
    required this.timezone,
    required this.network,
    required this.storage,
    required this.storageSpace,
    required this.completed,
    this.completedAt,
    required this.updatedAt,
  });

  SetupStateBootstrapEnum bootstrap;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? adminUid;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? adminName;

  /// 调用方自己的产品角色
  SetupStateRoleEnum? role;

  /// 本部署提供 Manager 面(naslo-q0k1t 存储单一入口)——存储入口的形状判据:true 全目标
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? managerPlane;

  /// 本部署不提供的向导步骤键(naslo-7unim;architecture.md §13「网络、 存储池、协议共享及其他高权限设置仅在启用 Manager 时出现」)。 逐请求的装配事实投影,永不落盘;缺失 = 全部步骤可用(旧二进制 行为)。被裁步骤既不进完成门缺项,也不在完成时记账。
  List<SetupStateUnavailableStepsEnum> unavailableSteps;

  SetupStep nasName;

  /// manager 条件步(naslo-w7pju)——仅在启用 Manager 的部署询问;core-only 恒零值,旧装机已记录事实原样保留
  SetupStep timezone;

  /// manager 条件步(naslo-w7pju)——仅在启用 Manager 的部署询问;core-only 恒零值,旧装机已记录事实原样保留
  SetupNetworkStep network;

  SetupStorageStep storage;

  SetupStorageSpaceStep storageSpace;

  bool completed;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? completedAt;

  String updatedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SetupState &&
    other.bootstrap == bootstrap &&
    other.adminUid == adminUid &&
    other.adminName == adminName &&
    other.role == role &&
    other.managerPlane == managerPlane &&
    _deepEquality.equals(other.unavailableSteps, unavailableSteps) &&
    other.nasName == nasName &&
    other.timezone == timezone &&
    other.network == network &&
    other.storage == storage &&
    other.storageSpace == storageSpace &&
    other.completed == completed &&
    other.completedAt == completedAt &&
    other.updatedAt == updatedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (bootstrap.hashCode) +
    (adminUid == null ? 0 : adminUid!.hashCode) +
    (adminName == null ? 0 : adminName!.hashCode) +
    (role == null ? 0 : role!.hashCode) +
    (managerPlane == null ? 0 : managerPlane!.hashCode) +
    (unavailableSteps.hashCode) +
    (nasName.hashCode) +
    (timezone.hashCode) +
    (network.hashCode) +
    (storage.hashCode) +
    (storageSpace.hashCode) +
    (completed.hashCode) +
    (completedAt == null ? 0 : completedAt!.hashCode) +
    (updatedAt.hashCode);

  @override
  String toString() => 'SetupState[bootstrap=$bootstrap, adminUid=$adminUid, adminName=$adminName, role=$role, managerPlane=$managerPlane, unavailableSteps=$unavailableSteps, nasName=$nasName, timezone=$timezone, network=$network, storage=$storage, storageSpace=$storageSpace, completed=$completed, completedAt=$completedAt, updatedAt=$updatedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'bootstrap'] = this.bootstrap;
    if (this.adminUid != null) {
      json[r'adminUid'] = this.adminUid;
    } else {
      json[r'adminUid'] = null;
    }
    if (this.adminName != null) {
      json[r'adminName'] = this.adminName;
    } else {
      json[r'adminName'] = null;
    }
    if (this.role != null) {
      json[r'role'] = this.role;
    } else {
      json[r'role'] = null;
    }
    if (this.managerPlane != null) {
      json[r'managerPlane'] = this.managerPlane;
    } else {
      json[r'managerPlane'] = null;
    }
      json[r'unavailableSteps'] = this.unavailableSteps;
      json[r'nasName'] = this.nasName;
      json[r'timezone'] = this.timezone;
      json[r'network'] = this.network;
      json[r'storage'] = this.storage;
      json[r'storageSpace'] = this.storageSpace;
      json[r'completed'] = this.completed;
    if (this.completedAt != null) {
      json[r'completedAt'] = this.completedAt;
    } else {
      json[r'completedAt'] = null;
    }
      json[r'updatedAt'] = this.updatedAt;
    return json;
  }

  /// Returns a new [SetupState] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SetupState? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'bootstrap'), 'Required key "SetupState[bootstrap]" is missing from JSON.');
        assert(json[r'bootstrap'] != null, 'Required key "SetupState[bootstrap]" has a null value in JSON.');
        assert(json.containsKey(r'nasName'), 'Required key "SetupState[nasName]" is missing from JSON.');
        assert(json[r'nasName'] != null, 'Required key "SetupState[nasName]" has a null value in JSON.');
        assert(json.containsKey(r'timezone'), 'Required key "SetupState[timezone]" is missing from JSON.');
        assert(json[r'timezone'] != null, 'Required key "SetupState[timezone]" has a null value in JSON.');
        assert(json.containsKey(r'network'), 'Required key "SetupState[network]" is missing from JSON.');
        assert(json[r'network'] != null, 'Required key "SetupState[network]" has a null value in JSON.');
        assert(json.containsKey(r'storage'), 'Required key "SetupState[storage]" is missing from JSON.');
        assert(json[r'storage'] != null, 'Required key "SetupState[storage]" has a null value in JSON.');
        assert(json.containsKey(r'storageSpace'), 'Required key "SetupState[storageSpace]" is missing from JSON.');
        assert(json[r'storageSpace'] != null, 'Required key "SetupState[storageSpace]" has a null value in JSON.');
        assert(json.containsKey(r'completed'), 'Required key "SetupState[completed]" is missing from JSON.');
        assert(json[r'completed'] != null, 'Required key "SetupState[completed]" has a null value in JSON.');
        assert(json.containsKey(r'updatedAt'), 'Required key "SetupState[updatedAt]" is missing from JSON.');
        assert(json[r'updatedAt'] != null, 'Required key "SetupState[updatedAt]" has a null value in JSON.');
        return true;
      }());

      return SetupState(
        bootstrap: SetupStateBootstrapEnum.fromJson(json[r'bootstrap'])!,
        adminUid: mapValueOfType<String>(json, r'adminUid'),
        adminName: mapValueOfType<String>(json, r'adminName'),
        role: SetupStateRoleEnum.fromJson(json[r'role']),
        managerPlane: mapValueOfType<bool>(json, r'managerPlane'),
        unavailableSteps: SetupStateUnavailableStepsEnum.listFromJson(json[r'unavailableSteps']),
        nasName: SetupStep.fromJson(json[r'nasName'])!,
        timezone: SetupStep.fromJson(json[r'timezone'])!,
        network: SetupNetworkStep.fromJson(json[r'network'])!,
        storage: SetupStorageStep.fromJson(json[r'storage'])!,
        storageSpace: SetupStorageSpaceStep.fromJson(json[r'storageSpace'])!,
        completed: mapValueOfType<bool>(json, r'completed')!,
        completedAt: mapValueOfType<String>(json, r'completedAt'),
        updatedAt: mapValueOfType<String>(json, r'updatedAt')!,
      );
    }
    return null;
  }

  static List<SetupState> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SetupState>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SetupState.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SetupState> mapFromJson(dynamic json) {
    final map = <String, SetupState>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SetupState.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SetupState-objects as value to a dart map
  static Map<String, List<SetupState>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SetupState>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SetupState.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'bootstrap',
    'nasName',
    'timezone',
    'network',
    'storage',
    'storageSpace',
    'completed',
    'updatedAt',
  };
}


enum SetupStateBootstrapEnum {
  PENDING._(r'PENDING'),
  ESTABLISHED._(r'ESTABLISHED'),
  ADOPTED._(r'ADOPTED'),
  ;

  /// Instantiate a new enum with the provided value.
  const SetupStateBootstrapEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SetupStateBootstrapEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SetupStateBootstrapEnum? fromJson(dynamic value) => SetupStateBootstrapEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SetupStateBootstrapEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SetupStateBootstrapEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SetupStateBootstrapEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SetupStateBootstrapEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SetupStateBootstrapEnum] to String,
/// and [decode] dynamic data back to [SetupStateBootstrapEnum].
class SetupStateBootstrapEnumTypeTransformer {
  factory SetupStateBootstrapEnumTypeTransformer() => _instance ??= const SetupStateBootstrapEnumTypeTransformer._();

  const SetupStateBootstrapEnumTypeTransformer._();

  String encode(SetupStateBootstrapEnum data) => data._value;

  /// Returns the instance of [SetupStateBootstrapEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SetupStateBootstrapEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SetupStateBootstrapEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'PENDING': return SetupStateBootstrapEnum.PENDING;
        case r'ESTABLISHED': return SetupStateBootstrapEnum.ESTABLISHED;
        case r'ADOPTED': return SetupStateBootstrapEnum.ADOPTED;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SetupStateBootstrapEnumTypeTransformer? _instance;
}


/// 调用方自己的产品角色
enum SetupStateRoleEnum {
  ADMIN._(r'ADMIN'),
  USER._(r'USER'),
  ;

  /// Instantiate a new enum with the provided value.
  const SetupStateRoleEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SetupStateRoleEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SetupStateRoleEnum? fromJson(dynamic value) => SetupStateRoleEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SetupStateRoleEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SetupStateRoleEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SetupStateRoleEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SetupStateRoleEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SetupStateRoleEnum] to String,
/// and [decode] dynamic data back to [SetupStateRoleEnum].
class SetupStateRoleEnumTypeTransformer {
  factory SetupStateRoleEnumTypeTransformer() => _instance ??= const SetupStateRoleEnumTypeTransformer._();

  const SetupStateRoleEnumTypeTransformer._();

  String encode(SetupStateRoleEnum data) => data._value;

  /// Returns the instance of [SetupStateRoleEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SetupStateRoleEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SetupStateRoleEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'ADMIN': return SetupStateRoleEnum.ADMIN;
        case r'USER': return SetupStateRoleEnum.USER;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SetupStateRoleEnumTypeTransformer? _instance;
}



enum SetupStateUnavailableStepsEnum {
  timezone._(r'timezone'),
  network._(r'network'),
  storage._(r'storage'),
  storageSpace._(r'storageSpace'),
  users._(r'users'),
  ;

  /// Instantiate a new enum with the provided value.
  const SetupStateUnavailableStepsEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SetupStateUnavailableStepsEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SetupStateUnavailableStepsEnum? fromJson(dynamic value) => SetupStateUnavailableStepsEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SetupStateUnavailableStepsEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SetupStateUnavailableStepsEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SetupStateUnavailableStepsEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SetupStateUnavailableStepsEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SetupStateUnavailableStepsEnum] to String,
/// and [decode] dynamic data back to [SetupStateUnavailableStepsEnum].
class SetupStateUnavailableStepsEnumTypeTransformer {
  factory SetupStateUnavailableStepsEnumTypeTransformer() => _instance ??= const SetupStateUnavailableStepsEnumTypeTransformer._();

  const SetupStateUnavailableStepsEnumTypeTransformer._();

  String encode(SetupStateUnavailableStepsEnum data) => data._value;

  /// Returns the instance of [SetupStateUnavailableStepsEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SetupStateUnavailableStepsEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SetupStateUnavailableStepsEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'timezone': return SetupStateUnavailableStepsEnum.timezone;
        case r'network': return SetupStateUnavailableStepsEnum.network;
        case r'storage': return SetupStateUnavailableStepsEnum.storage;
        case r'storageSpace': return SetupStateUnavailableStepsEnum.storageSpace;
        case r'users': return SetupStateUnavailableStepsEnum.users;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SetupStateUnavailableStepsEnumTypeTransformer? _instance;
}
