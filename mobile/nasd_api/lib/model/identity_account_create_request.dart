//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class IdentityAccountCreateRequest {
  /// Returns a new [IdentityAccountCreateRequest] instance.
  IdentityAccountCreateRequest({
    required this.type,
    required this.name,
    this.role,
  });

  IdentityAccountCreateRequestTypeEnum type;

  /// 账户名(1-256 字节无控制字符)
  String name;

  /// USER 专属可选产品角色
  IdentityAccountCreateRequestRoleEnum? role;

  @override
  bool operator ==(Object other) => identical(this, other) || other is IdentityAccountCreateRequest &&
    other.type == type &&
    other.name == name &&
    other.role == role;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (type.hashCode) +
    (name.hashCode) +
    (role == null ? 0 : role!.hashCode);

  @override
  String toString() => 'IdentityAccountCreateRequest[type=$type, name=$name, role=$role]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'type'] = this.type;
      json[r'name'] = this.name;
    if (this.role != null) {
      json[r'role'] = this.role;
    } else {
      json[r'role'] = null;
    }
    return json;
  }

  /// Returns a new [IdentityAccountCreateRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static IdentityAccountCreateRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'type'), 'Required key "IdentityAccountCreateRequest[type]" is missing from JSON.');
        assert(json[r'type'] != null, 'Required key "IdentityAccountCreateRequest[type]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "IdentityAccountCreateRequest[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "IdentityAccountCreateRequest[name]" has a null value in JSON.');
        return true;
      }());

      return IdentityAccountCreateRequest(
        type: IdentityAccountCreateRequestTypeEnum.fromJson(json[r'type'])!,
        name: mapValueOfType<String>(json, r'name')!,
        role: IdentityAccountCreateRequestRoleEnum.fromJson(json[r'role']),
      );
    }
    return null;
  }

  static List<IdentityAccountCreateRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <IdentityAccountCreateRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = IdentityAccountCreateRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, IdentityAccountCreateRequest> mapFromJson(dynamic json) {
    final map = <String, IdentityAccountCreateRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = IdentityAccountCreateRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of IdentityAccountCreateRequest-objects as value to a dart map
  static Map<String, List<IdentityAccountCreateRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<IdentityAccountCreateRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = IdentityAccountCreateRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'type',
    'name',
  };
}


enum IdentityAccountCreateRequestTypeEnum {
  USER._(r'USER'),
  PROTOCOL._(r'PROTOCOL'),
  ;

  /// Instantiate a new enum with the provided value.
  const IdentityAccountCreateRequestTypeEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [IdentityAccountCreateRequestTypeEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static IdentityAccountCreateRequestTypeEnum? fromJson(dynamic value) => IdentityAccountCreateRequestTypeEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [IdentityAccountCreateRequestTypeEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<IdentityAccountCreateRequestTypeEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <IdentityAccountCreateRequestTypeEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = IdentityAccountCreateRequestTypeEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [IdentityAccountCreateRequestTypeEnum] to String,
/// and [decode] dynamic data back to [IdentityAccountCreateRequestTypeEnum].
class IdentityAccountCreateRequestTypeEnumTypeTransformer {
  factory IdentityAccountCreateRequestTypeEnumTypeTransformer() => _instance ??= const IdentityAccountCreateRequestTypeEnumTypeTransformer._();

  const IdentityAccountCreateRequestTypeEnumTypeTransformer._();

  String encode(IdentityAccountCreateRequestTypeEnum data) => data._value;

  /// Returns the instance of [IdentityAccountCreateRequestTypeEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  IdentityAccountCreateRequestTypeEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is IdentityAccountCreateRequestTypeEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'USER': return IdentityAccountCreateRequestTypeEnum.USER;
        case r'PROTOCOL': return IdentityAccountCreateRequestTypeEnum.PROTOCOL;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static IdentityAccountCreateRequestTypeEnumTypeTransformer? _instance;
}


/// USER 专属可选产品角色
enum IdentityAccountCreateRequestRoleEnum {
  USER._(r'USER'),
  ADMIN._(r'ADMIN'),
  ;

  /// Instantiate a new enum with the provided value.
  const IdentityAccountCreateRequestRoleEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [IdentityAccountCreateRequestRoleEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static IdentityAccountCreateRequestRoleEnum? fromJson(dynamic value) => IdentityAccountCreateRequestRoleEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [IdentityAccountCreateRequestRoleEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<IdentityAccountCreateRequestRoleEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <IdentityAccountCreateRequestRoleEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = IdentityAccountCreateRequestRoleEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [IdentityAccountCreateRequestRoleEnum] to String,
/// and [decode] dynamic data back to [IdentityAccountCreateRequestRoleEnum].
class IdentityAccountCreateRequestRoleEnumTypeTransformer {
  factory IdentityAccountCreateRequestRoleEnumTypeTransformer() => _instance ??= const IdentityAccountCreateRequestRoleEnumTypeTransformer._();

  const IdentityAccountCreateRequestRoleEnumTypeTransformer._();

  String encode(IdentityAccountCreateRequestRoleEnum data) => data._value;

  /// Returns the instance of [IdentityAccountCreateRequestRoleEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  IdentityAccountCreateRequestRoleEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is IdentityAccountCreateRequestRoleEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'USER': return IdentityAccountCreateRequestRoleEnum.USER;
        case r'ADMIN': return IdentityAccountCreateRequestRoleEnum.ADMIN;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static IdentityAccountCreateRequestRoleEnumTypeTransformer? _instance;
}
