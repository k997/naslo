//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NativeService {
  /// Returns a new [NativeService] instance.
  NativeService({
    required this.uid,
    this.unit,
    this.binary,
    required this.identityState,
    this.disputeReason,
    this.active,
    this.enabled,
    required this.creation,
    required this.createdAt,
    required this.updatedAt,
  });

  /// 登记面铸造的实例 ID(pin-*)
  String uid;

  /// 宿主 systemd service unit 名(记录缺席的孤儿行如实空缺)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? unit;

  /// 登记的二进制路径(可省——已有服务导入不发明数据)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? binary;

  /// 身份连续性两态;Disputed 时管理写入已被域闸暂停
  NativeServiceIdentityStateEnum identityState;

  /// typed 争执原因(UPPER_SNAKE;无争执则缺席)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? disputeReason;

  /// is-active 观察;列表未能观察时缺席
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  NativeServiceStateWord? active;

  /// is-enabled 观察;列表未能观察时缺席
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  NativeServiceStateWord? enabled;

  /// 创建归属——登记的是已有服务
  NativeServiceCreationEnum creation;

  String createdAt;

  String updatedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NativeService &&
    other.uid == uid &&
    other.unit == unit &&
    other.binary == binary &&
    other.identityState == identityState &&
    other.disputeReason == disputeReason &&
    other.active == active &&
    other.enabled == enabled &&
    other.creation == creation &&
    other.createdAt == createdAt &&
    other.updatedAt == updatedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (unit == null ? 0 : unit!.hashCode) +
    (binary == null ? 0 : binary!.hashCode) +
    (identityState.hashCode) +
    (disputeReason == null ? 0 : disputeReason!.hashCode) +
    (active == null ? 0 : active!.hashCode) +
    (enabled == null ? 0 : enabled!.hashCode) +
    (creation.hashCode) +
    (createdAt.hashCode) +
    (updatedAt.hashCode);

  @override
  String toString() => 'NativeService[uid=$uid, unit=$unit, binary=$binary, identityState=$identityState, disputeReason=$disputeReason, active=$active, enabled=$enabled, creation=$creation, createdAt=$createdAt, updatedAt=$updatedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
    if (this.unit != null) {
      json[r'unit'] = this.unit;
    } else {
      json[r'unit'] = null;
    }
    if (this.binary != null) {
      json[r'binary'] = this.binary;
    } else {
      json[r'binary'] = null;
    }
      json[r'identityState'] = this.identityState;
    if (this.disputeReason != null) {
      json[r'disputeReason'] = this.disputeReason;
    } else {
      json[r'disputeReason'] = null;
    }
    if (this.active != null) {
      json[r'active'] = this.active;
    } else {
      json[r'active'] = null;
    }
    if (this.enabled != null) {
      json[r'enabled'] = this.enabled;
    } else {
      json[r'enabled'] = null;
    }
      json[r'creation'] = this.creation;
      json[r'createdAt'] = this.createdAt;
      json[r'updatedAt'] = this.updatedAt;
    return json;
  }

  /// Returns a new [NativeService] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NativeService? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "NativeService[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "NativeService[uid]" has a null value in JSON.');
        assert(json.containsKey(r'identityState'), 'Required key "NativeService[identityState]" is missing from JSON.');
        assert(json[r'identityState'] != null, 'Required key "NativeService[identityState]" has a null value in JSON.');
        assert(json.containsKey(r'creation'), 'Required key "NativeService[creation]" is missing from JSON.');
        assert(json[r'creation'] != null, 'Required key "NativeService[creation]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "NativeService[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "NativeService[createdAt]" has a null value in JSON.');
        assert(json.containsKey(r'updatedAt'), 'Required key "NativeService[updatedAt]" is missing from JSON.');
        assert(json[r'updatedAt'] != null, 'Required key "NativeService[updatedAt]" has a null value in JSON.');
        return true;
      }());

      return NativeService(
        uid: mapValueOfType<String>(json, r'uid')!,
        unit: mapValueOfType<String>(json, r'unit'),
        binary: mapValueOfType<String>(json, r'binary'),
        identityState: NativeServiceIdentityStateEnum.fromJson(json[r'identityState'])!,
        disputeReason: mapValueOfType<String>(json, r'disputeReason'),
        active: NativeServiceStateWord.fromJson(json[r'active']),
        enabled: NativeServiceStateWord.fromJson(json[r'enabled']),
        creation: NativeServiceCreationEnum.fromJson(json[r'creation'])!,
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
        updatedAt: mapValueOfType<String>(json, r'updatedAt')!,
      );
    }
    return null;
  }

  static List<NativeService> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NativeService>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NativeService.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NativeService> mapFromJson(dynamic json) {
    final map = <String, NativeService>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NativeService.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NativeService-objects as value to a dart map
  static Map<String, List<NativeService>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NativeService>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NativeService.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'identityState',
    'creation',
    'createdAt',
    'updatedAt',
  };
}

/// 身份连续性两态;Disputed 时管理写入已被域闸暂停
enum NativeServiceIdentityStateEnum {
  confirmed._(r'Confirmed'),
  disputed._(r'Disputed'),
  ;

  /// Instantiate a new enum with the provided value.
  const NativeServiceIdentityStateEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [NativeServiceIdentityStateEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static NativeServiceIdentityStateEnum? fromJson(dynamic value) => NativeServiceIdentityStateEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [NativeServiceIdentityStateEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<NativeServiceIdentityStateEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NativeServiceIdentityStateEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NativeServiceIdentityStateEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [NativeServiceIdentityStateEnum] to String,
/// and [decode] dynamic data back to [NativeServiceIdentityStateEnum].
class NativeServiceIdentityStateEnumTypeTransformer {
  factory NativeServiceIdentityStateEnumTypeTransformer() => _instance ??= const NativeServiceIdentityStateEnumTypeTransformer._();

  const NativeServiceIdentityStateEnumTypeTransformer._();

  String encode(NativeServiceIdentityStateEnum data) => data._value;

  /// Returns the instance of [NativeServiceIdentityStateEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  NativeServiceIdentityStateEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is NativeServiceIdentityStateEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'Confirmed': return NativeServiceIdentityStateEnum.confirmed;
        case r'Disputed': return NativeServiceIdentityStateEnum.disputed;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static NativeServiceIdentityStateEnumTypeTransformer? _instance;
}


/// 创建归属——登记的是已有服务
enum NativeServiceCreationEnum {
  external_._(r'External'),
  ;

  /// Instantiate a new enum with the provided value.
  const NativeServiceCreationEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [NativeServiceCreationEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static NativeServiceCreationEnum? fromJson(dynamic value) => NativeServiceCreationEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [NativeServiceCreationEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<NativeServiceCreationEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NativeServiceCreationEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NativeServiceCreationEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [NativeServiceCreationEnum] to String,
/// and [decode] dynamic data back to [NativeServiceCreationEnum].
class NativeServiceCreationEnumTypeTransformer {
  factory NativeServiceCreationEnumTypeTransformer() => _instance ??= const NativeServiceCreationEnumTypeTransformer._();

  const NativeServiceCreationEnumTypeTransformer._();

  String encode(NativeServiceCreationEnum data) => data._value;

  /// Returns the instance of [NativeServiceCreationEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  NativeServiceCreationEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is NativeServiceCreationEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'External': return NativeServiceCreationEnum.external_;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static NativeServiceCreationEnumTypeTransformer? _instance;
}
