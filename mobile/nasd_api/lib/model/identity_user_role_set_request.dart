//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class IdentityUserRoleSetRequest {
  /// Returns a new [IdentityUserRoleSetRequest] instance.
  IdentityUserRoleSetRequest({
    required this.role,
  });

  IdentityUserRoleSetRequestRoleEnum role;

  @override
  bool operator ==(Object other) => identical(this, other) || other is IdentityUserRoleSetRequest &&
    other.role == role;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (role.hashCode);

  @override
  String toString() => 'IdentityUserRoleSetRequest[role=$role]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'role'] = this.role;
    return json;
  }

  /// Returns a new [IdentityUserRoleSetRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static IdentityUserRoleSetRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'role'), 'Required key "IdentityUserRoleSetRequest[role]" is missing from JSON.');
        assert(json[r'role'] != null, 'Required key "IdentityUserRoleSetRequest[role]" has a null value in JSON.');
        return true;
      }());

      return IdentityUserRoleSetRequest(
        role: IdentityUserRoleSetRequestRoleEnum.fromJson(json[r'role'])!,
      );
    }
    return null;
  }

  static List<IdentityUserRoleSetRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <IdentityUserRoleSetRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = IdentityUserRoleSetRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, IdentityUserRoleSetRequest> mapFromJson(dynamic json) {
    final map = <String, IdentityUserRoleSetRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = IdentityUserRoleSetRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of IdentityUserRoleSetRequest-objects as value to a dart map
  static Map<String, List<IdentityUserRoleSetRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<IdentityUserRoleSetRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = IdentityUserRoleSetRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'role',
  };
}


enum IdentityUserRoleSetRequestRoleEnum {
  USER._(r'USER'),
  ADMIN._(r'ADMIN'),
  ;

  /// Instantiate a new enum with the provided value.
  const IdentityUserRoleSetRequestRoleEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [IdentityUserRoleSetRequestRoleEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static IdentityUserRoleSetRequestRoleEnum? fromJson(dynamic value) => IdentityUserRoleSetRequestRoleEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [IdentityUserRoleSetRequestRoleEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<IdentityUserRoleSetRequestRoleEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <IdentityUserRoleSetRequestRoleEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = IdentityUserRoleSetRequestRoleEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [IdentityUserRoleSetRequestRoleEnum] to String,
/// and [decode] dynamic data back to [IdentityUserRoleSetRequestRoleEnum].
class IdentityUserRoleSetRequestRoleEnumTypeTransformer {
  factory IdentityUserRoleSetRequestRoleEnumTypeTransformer() => _instance ??= const IdentityUserRoleSetRequestRoleEnumTypeTransformer._();

  const IdentityUserRoleSetRequestRoleEnumTypeTransformer._();

  String encode(IdentityUserRoleSetRequestRoleEnum data) => data._value;

  /// Returns the instance of [IdentityUserRoleSetRequestRoleEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  IdentityUserRoleSetRequestRoleEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is IdentityUserRoleSetRequestRoleEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'USER': return IdentityUserRoleSetRequestRoleEnum.USER;
        case r'ADMIN': return IdentityUserRoleSetRequestRoleEnum.ADMIN;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static IdentityUserRoleSetRequestRoleEnumTypeTransformer? _instance;
}
