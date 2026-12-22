//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class UserAccountView {
  /// Returns a new [UserAccountView] instance.
  UserAccountView({
    required this.uid,
    required this.source_,
    required this.type,
    required this.name,
    required this.state,
    this.role,
    required this.createdAt,
    required this.credentialEstablished,
    required this.smbSupplied,
    this.unixName,
    this.unixUid,
    this.unixGid,
    this.smbGateState,
    this.smbOperation,
    this.smbOutcome,
    this.smbDetail,
  });

  String uid;

  /// 来源如实呈现(§C6;LDAP/AD 为预留词汇)
  UserAccountViewSource_Enum source_;

  /// USER 与 PROTOCOL 为统一账户列表;APP 行只在 includeApp=true 的高级视图(§B14)
  UserAccountViewTypeEnum type;

  String name;

  UserAccountViewStateEnum state;

  /// 缺席 = 未授予(与 USER 角色是两个事实)
  UserAccountViewRoleEnum? role;

  /// 定宽 jsonx UTC
  String createdAt;

  /// false = 无本地口令凭据(不能密码登录)
  bool credentialEstablished;

  /// PROTOCOL SMB 凭据供给事实;不代表密码材料存于 Naslo
  bool smbSupplied;

  /// 持久绑定的宿主 Unix 名
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? unixName;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? unixUid;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? unixGid;

  UserAccountViewSmbGateStateEnum? smbGateState;

  UserAccountViewSmbOperationEnum? smbOperation;

  UserAccountViewSmbOutcomeEnum? smbOutcome;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? smbDetail;

  @override
  bool operator ==(Object other) => identical(this, other) || other is UserAccountView &&
    other.uid == uid &&
    other.source_ == source_ &&
    other.type == type &&
    other.name == name &&
    other.state == state &&
    other.role == role &&
    other.createdAt == createdAt &&
    other.credentialEstablished == credentialEstablished &&
    other.smbSupplied == smbSupplied &&
    other.unixName == unixName &&
    other.unixUid == unixUid &&
    other.unixGid == unixGid &&
    other.smbGateState == smbGateState &&
    other.smbOperation == smbOperation &&
    other.smbOutcome == smbOutcome &&
    other.smbDetail == smbDetail;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (source_.hashCode) +
    (type.hashCode) +
    (name.hashCode) +
    (state.hashCode) +
    (role == null ? 0 : role!.hashCode) +
    (createdAt.hashCode) +
    (credentialEstablished.hashCode) +
    (smbSupplied.hashCode) +
    (unixName == null ? 0 : unixName!.hashCode) +
    (unixUid == null ? 0 : unixUid!.hashCode) +
    (unixGid == null ? 0 : unixGid!.hashCode) +
    (smbGateState == null ? 0 : smbGateState!.hashCode) +
    (smbOperation == null ? 0 : smbOperation!.hashCode) +
    (smbOutcome == null ? 0 : smbOutcome!.hashCode) +
    (smbDetail == null ? 0 : smbDetail!.hashCode);

  @override
  String toString() => 'UserAccountView[uid=$uid, source_=$source_, type=$type, name=$name, state=$state, role=$role, createdAt=$createdAt, credentialEstablished=$credentialEstablished, smbSupplied=$smbSupplied, unixName=$unixName, unixUid=$unixUid, unixGid=$unixGid, smbGateState=$smbGateState, smbOperation=$smbOperation, smbOutcome=$smbOutcome, smbDetail=$smbDetail]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'source'] = this.source_;
      json[r'type'] = this.type;
      json[r'name'] = this.name;
      json[r'state'] = this.state;
    if (this.role != null) {
      json[r'role'] = this.role;
    } else {
      json[r'role'] = null;
    }
      json[r'createdAt'] = this.createdAt;
      json[r'credentialEstablished'] = this.credentialEstablished;
      json[r'smbSupplied'] = this.smbSupplied;
    if (this.unixName != null) {
      json[r'unixName'] = this.unixName;
    } else {
      json[r'unixName'] = null;
    }
    if (this.unixUid != null) {
      json[r'unixUid'] = this.unixUid;
    } else {
      json[r'unixUid'] = null;
    }
    if (this.unixGid != null) {
      json[r'unixGid'] = this.unixGid;
    } else {
      json[r'unixGid'] = null;
    }
    if (this.smbGateState != null) {
      json[r'smbGateState'] = this.smbGateState;
    } else {
      json[r'smbGateState'] = null;
    }
    if (this.smbOperation != null) {
      json[r'smbOperation'] = this.smbOperation;
    } else {
      json[r'smbOperation'] = null;
    }
    if (this.smbOutcome != null) {
      json[r'smbOutcome'] = this.smbOutcome;
    } else {
      json[r'smbOutcome'] = null;
    }
    if (this.smbDetail != null) {
      json[r'smbDetail'] = this.smbDetail;
    } else {
      json[r'smbDetail'] = null;
    }
    return json;
  }

  /// Returns a new [UserAccountView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static UserAccountView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "UserAccountView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "UserAccountView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'source'), 'Required key "UserAccountView[source]" is missing from JSON.');
        assert(json[r'source'] != null, 'Required key "UserAccountView[source]" has a null value in JSON.');
        assert(json.containsKey(r'type'), 'Required key "UserAccountView[type]" is missing from JSON.');
        assert(json[r'type'] != null, 'Required key "UserAccountView[type]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "UserAccountView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "UserAccountView[name]" has a null value in JSON.');
        assert(json.containsKey(r'state'), 'Required key "UserAccountView[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "UserAccountView[state]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "UserAccountView[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "UserAccountView[createdAt]" has a null value in JSON.');
        assert(json.containsKey(r'credentialEstablished'), 'Required key "UserAccountView[credentialEstablished]" is missing from JSON.');
        assert(json[r'credentialEstablished'] != null, 'Required key "UserAccountView[credentialEstablished]" has a null value in JSON.');
        assert(json.containsKey(r'smbSupplied'), 'Required key "UserAccountView[smbSupplied]" is missing from JSON.');
        assert(json[r'smbSupplied'] != null, 'Required key "UserAccountView[smbSupplied]" has a null value in JSON.');
        return true;
      }());

      return UserAccountView(
        uid: mapValueOfType<String>(json, r'uid')!,
        source_: UserAccountViewSource_Enum.fromJson(json[r'source'])!,
        type: UserAccountViewTypeEnum.fromJson(json[r'type'])!,
        name: mapValueOfType<String>(json, r'name')!,
        state: UserAccountViewStateEnum.fromJson(json[r'state'])!,
        role: UserAccountViewRoleEnum.fromJson(json[r'role']),
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
        credentialEstablished: mapValueOfType<bool>(json, r'credentialEstablished')!,
        smbSupplied: mapValueOfType<bool>(json, r'smbSupplied')!,
        unixName: mapValueOfType<String>(json, r'unixName'),
        unixUid: mapValueOfType<int>(json, r'unixUid'),
        unixGid: mapValueOfType<int>(json, r'unixGid'),
        smbGateState: UserAccountViewSmbGateStateEnum.fromJson(json[r'smbGateState']),
        smbOperation: UserAccountViewSmbOperationEnum.fromJson(json[r'smbOperation']),
        smbOutcome: UserAccountViewSmbOutcomeEnum.fromJson(json[r'smbOutcome']),
        smbDetail: mapValueOfType<String>(json, r'smbDetail'),
      );
    }
    return null;
  }

  static List<UserAccountView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <UserAccountView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = UserAccountView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, UserAccountView> mapFromJson(dynamic json) {
    final map = <String, UserAccountView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = UserAccountView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of UserAccountView-objects as value to a dart map
  static Map<String, List<UserAccountView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<UserAccountView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = UserAccountView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'source',
    'type',
    'name',
    'state',
    'createdAt',
    'credentialEstablished',
    'smbSupplied',
  };
}

/// 来源如实呈现(§C6;LDAP/AD 为预留词汇)
enum UserAccountViewSource_Enum {
  LOCAL._(r'LOCAL'),
  LINUX_LOCAL._(r'LINUX_LOCAL'),
  LDAP._(r'LDAP'),
  AD._(r'AD'),
  ;

  /// Instantiate a new enum with the provided value.
  const UserAccountViewSource_Enum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [UserAccountViewSource_Enum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static UserAccountViewSource_Enum? fromJson(dynamic value) => UserAccountViewSource_EnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [UserAccountViewSource_Enum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<UserAccountViewSource_Enum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <UserAccountViewSource_Enum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = UserAccountViewSource_Enum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [UserAccountViewSource_Enum] to String,
/// and [decode] dynamic data back to [UserAccountViewSource_Enum].
class UserAccountViewSource_EnumTypeTransformer {
  factory UserAccountViewSource_EnumTypeTransformer() => _instance ??= const UserAccountViewSource_EnumTypeTransformer._();

  const UserAccountViewSource_EnumTypeTransformer._();

  String encode(UserAccountViewSource_Enum data) => data._value;

  /// Returns the instance of [UserAccountViewSource_Enum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  UserAccountViewSource_Enum? decode(dynamic data, {bool allowNull = true}) {
    if (data is UserAccountViewSource_Enum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'LOCAL': return UserAccountViewSource_Enum.LOCAL;
        case r'LINUX_LOCAL': return UserAccountViewSource_Enum.LINUX_LOCAL;
        case r'LDAP': return UserAccountViewSource_Enum.LDAP;
        case r'AD': return UserAccountViewSource_Enum.AD;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static UserAccountViewSource_EnumTypeTransformer? _instance;
}


/// USER 与 PROTOCOL 为统一账户列表;APP 行只在 includeApp=true 的高级视图(§B14)
enum UserAccountViewTypeEnum {
  USER._(r'USER'),
  PROTOCOL._(r'PROTOCOL'),
  APP._(r'APP'),
  ;

  /// Instantiate a new enum with the provided value.
  const UserAccountViewTypeEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [UserAccountViewTypeEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static UserAccountViewTypeEnum? fromJson(dynamic value) => UserAccountViewTypeEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [UserAccountViewTypeEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<UserAccountViewTypeEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <UserAccountViewTypeEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = UserAccountViewTypeEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [UserAccountViewTypeEnum] to String,
/// and [decode] dynamic data back to [UserAccountViewTypeEnum].
class UserAccountViewTypeEnumTypeTransformer {
  factory UserAccountViewTypeEnumTypeTransformer() => _instance ??= const UserAccountViewTypeEnumTypeTransformer._();

  const UserAccountViewTypeEnumTypeTransformer._();

  String encode(UserAccountViewTypeEnum data) => data._value;

  /// Returns the instance of [UserAccountViewTypeEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  UserAccountViewTypeEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is UserAccountViewTypeEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'USER': return UserAccountViewTypeEnum.USER;
        case r'PROTOCOL': return UserAccountViewTypeEnum.PROTOCOL;
        case r'APP': return UserAccountViewTypeEnum.APP;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static UserAccountViewTypeEnumTypeTransformer? _instance;
}



enum UserAccountViewStateEnum {
  PROVISIONING._(r'PROVISIONING'),
  ACTIVE._(r'ACTIVE'),
  DISABLED._(r'DISABLED'),
  DELETING._(r'DELETING'),
  TOMBSTONED._(r'TOMBSTONED'),
  ;

  /// Instantiate a new enum with the provided value.
  const UserAccountViewStateEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [UserAccountViewStateEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static UserAccountViewStateEnum? fromJson(dynamic value) => UserAccountViewStateEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [UserAccountViewStateEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<UserAccountViewStateEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <UserAccountViewStateEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = UserAccountViewStateEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [UserAccountViewStateEnum] to String,
/// and [decode] dynamic data back to [UserAccountViewStateEnum].
class UserAccountViewStateEnumTypeTransformer {
  factory UserAccountViewStateEnumTypeTransformer() => _instance ??= const UserAccountViewStateEnumTypeTransformer._();

  const UserAccountViewStateEnumTypeTransformer._();

  String encode(UserAccountViewStateEnum data) => data._value;

  /// Returns the instance of [UserAccountViewStateEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  UserAccountViewStateEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is UserAccountViewStateEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'PROVISIONING': return UserAccountViewStateEnum.PROVISIONING;
        case r'ACTIVE': return UserAccountViewStateEnum.ACTIVE;
        case r'DISABLED': return UserAccountViewStateEnum.DISABLED;
        case r'DELETING': return UserAccountViewStateEnum.DELETING;
        case r'TOMBSTONED': return UserAccountViewStateEnum.TOMBSTONED;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static UserAccountViewStateEnumTypeTransformer? _instance;
}


/// 缺席 = 未授予(与 USER 角色是两个事实)
enum UserAccountViewRoleEnum {
  USER._(r'USER'),
  ADMIN._(r'ADMIN'),
  ;

  /// Instantiate a new enum with the provided value.
  const UserAccountViewRoleEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [UserAccountViewRoleEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static UserAccountViewRoleEnum? fromJson(dynamic value) => UserAccountViewRoleEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [UserAccountViewRoleEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<UserAccountViewRoleEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <UserAccountViewRoleEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = UserAccountViewRoleEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [UserAccountViewRoleEnum] to String,
/// and [decode] dynamic data back to [UserAccountViewRoleEnum].
class UserAccountViewRoleEnumTypeTransformer {
  factory UserAccountViewRoleEnumTypeTransformer() => _instance ??= const UserAccountViewRoleEnumTypeTransformer._();

  const UserAccountViewRoleEnumTypeTransformer._();

  String encode(UserAccountViewRoleEnum data) => data._value;

  /// Returns the instance of [UserAccountViewRoleEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  UserAccountViewRoleEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is UserAccountViewRoleEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'USER': return UserAccountViewRoleEnum.USER;
        case r'ADMIN': return UserAccountViewRoleEnum.ADMIN;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static UserAccountViewRoleEnumTypeTransformer? _instance;
}



enum UserAccountViewSmbGateStateEnum {
  placeholder._(r'placeholder'),
  established._(r'established'),
  uncertain._(r'uncertain'),
  disabled._(r'disabled'),
  withdrawn._(r'withdrawn'),
  ;

  /// Instantiate a new enum with the provided value.
  const UserAccountViewSmbGateStateEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [UserAccountViewSmbGateStateEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static UserAccountViewSmbGateStateEnum? fromJson(dynamic value) => UserAccountViewSmbGateStateEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [UserAccountViewSmbGateStateEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<UserAccountViewSmbGateStateEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <UserAccountViewSmbGateStateEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = UserAccountViewSmbGateStateEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [UserAccountViewSmbGateStateEnum] to String,
/// and [decode] dynamic data back to [UserAccountViewSmbGateStateEnum].
class UserAccountViewSmbGateStateEnumTypeTransformer {
  factory UserAccountViewSmbGateStateEnumTypeTransformer() => _instance ??= const UserAccountViewSmbGateStateEnumTypeTransformer._();

  const UserAccountViewSmbGateStateEnumTypeTransformer._();

  String encode(UserAccountViewSmbGateStateEnum data) => data._value;

  /// Returns the instance of [UserAccountViewSmbGateStateEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  UserAccountViewSmbGateStateEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is UserAccountViewSmbGateStateEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'placeholder': return UserAccountViewSmbGateStateEnum.placeholder;
        case r'established': return UserAccountViewSmbGateStateEnum.established;
        case r'uncertain': return UserAccountViewSmbGateStateEnum.uncertain;
        case r'disabled': return UserAccountViewSmbGateStateEnum.disabled;
        case r'withdrawn': return UserAccountViewSmbGateStateEnum.withdrawn;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static UserAccountViewSmbGateStateEnumTypeTransformer? _instance;
}



enum UserAccountViewSmbOperationEnum {
  SUPPLY._(r'SUPPLY'),
  RESET._(r'RESET'),
  DISABLE._(r'DISABLE'),
  ENABLE._(r'ENABLE'),
  WITHDRAW._(r'WITHDRAW'),
  ;

  /// Instantiate a new enum with the provided value.
  const UserAccountViewSmbOperationEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [UserAccountViewSmbOperationEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static UserAccountViewSmbOperationEnum? fromJson(dynamic value) => UserAccountViewSmbOperationEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [UserAccountViewSmbOperationEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<UserAccountViewSmbOperationEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <UserAccountViewSmbOperationEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = UserAccountViewSmbOperationEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [UserAccountViewSmbOperationEnum] to String,
/// and [decode] dynamic data back to [UserAccountViewSmbOperationEnum].
class UserAccountViewSmbOperationEnumTypeTransformer {
  factory UserAccountViewSmbOperationEnumTypeTransformer() => _instance ??= const UserAccountViewSmbOperationEnumTypeTransformer._();

  const UserAccountViewSmbOperationEnumTypeTransformer._();

  String encode(UserAccountViewSmbOperationEnum data) => data._value;

  /// Returns the instance of [UserAccountViewSmbOperationEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  UserAccountViewSmbOperationEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is UserAccountViewSmbOperationEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'SUPPLY': return UserAccountViewSmbOperationEnum.SUPPLY;
        case r'RESET': return UserAccountViewSmbOperationEnum.RESET;
        case r'DISABLE': return UserAccountViewSmbOperationEnum.DISABLE;
        case r'ENABLE': return UserAccountViewSmbOperationEnum.ENABLE;
        case r'WITHDRAW': return UserAccountViewSmbOperationEnum.WITHDRAW;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static UserAccountViewSmbOperationEnumTypeTransformer? _instance;
}



enum UserAccountViewSmbOutcomeEnum {
  SUCCEEDED._(r'SUCCEEDED'),
  FAILED._(r'FAILED'),
  UNCERTAIN._(r'UNCERTAIN'),
  ;

  /// Instantiate a new enum with the provided value.
  const UserAccountViewSmbOutcomeEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [UserAccountViewSmbOutcomeEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static UserAccountViewSmbOutcomeEnum? fromJson(dynamic value) => UserAccountViewSmbOutcomeEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [UserAccountViewSmbOutcomeEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<UserAccountViewSmbOutcomeEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <UserAccountViewSmbOutcomeEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = UserAccountViewSmbOutcomeEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [UserAccountViewSmbOutcomeEnum] to String,
/// and [decode] dynamic data back to [UserAccountViewSmbOutcomeEnum].
class UserAccountViewSmbOutcomeEnumTypeTransformer {
  factory UserAccountViewSmbOutcomeEnumTypeTransformer() => _instance ??= const UserAccountViewSmbOutcomeEnumTypeTransformer._();

  const UserAccountViewSmbOutcomeEnumTypeTransformer._();

  String encode(UserAccountViewSmbOutcomeEnum data) => data._value;

  /// Returns the instance of [UserAccountViewSmbOutcomeEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  UserAccountViewSmbOutcomeEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is UserAccountViewSmbOutcomeEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'SUCCEEDED': return UserAccountViewSmbOutcomeEnum.SUCCEEDED;
        case r'FAILED': return UserAccountViewSmbOutcomeEnum.FAILED;
        case r'UNCERTAIN': return UserAccountViewSmbOutcomeEnum.UNCERTAIN;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static UserAccountViewSmbOutcomeEnumTypeTransformer? _instance;
}
