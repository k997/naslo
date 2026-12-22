//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class IdentityUserStateSetRequest {
  /// Returns a new [IdentityUserStateSetRequest] instance.
  IdentityUserStateSetRequest({
    required this.state,
  });

  IdentityUserStateSetRequestStateEnum state;

  @override
  bool operator ==(Object other) => identical(this, other) || other is IdentityUserStateSetRequest &&
    other.state == state;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (state.hashCode);

  @override
  String toString() => 'IdentityUserStateSetRequest[state=$state]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'state'] = this.state;
    return json;
  }

  /// Returns a new [IdentityUserStateSetRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static IdentityUserStateSetRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'state'), 'Required key "IdentityUserStateSetRequest[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "IdentityUserStateSetRequest[state]" has a null value in JSON.');
        return true;
      }());

      return IdentityUserStateSetRequest(
        state: IdentityUserStateSetRequestStateEnum.fromJson(json[r'state'])!,
      );
    }
    return null;
  }

  static List<IdentityUserStateSetRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <IdentityUserStateSetRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = IdentityUserStateSetRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, IdentityUserStateSetRequest> mapFromJson(dynamic json) {
    final map = <String, IdentityUserStateSetRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = IdentityUserStateSetRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of IdentityUserStateSetRequest-objects as value to a dart map
  static Map<String, List<IdentityUserStateSetRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<IdentityUserStateSetRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = IdentityUserStateSetRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'state',
  };
}


enum IdentityUserStateSetRequestStateEnum {
  ACTIVE._(r'ACTIVE'),
  DISABLED._(r'DISABLED'),
  ;

  /// Instantiate a new enum with the provided value.
  const IdentityUserStateSetRequestStateEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [IdentityUserStateSetRequestStateEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static IdentityUserStateSetRequestStateEnum? fromJson(dynamic value) => IdentityUserStateSetRequestStateEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [IdentityUserStateSetRequestStateEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<IdentityUserStateSetRequestStateEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <IdentityUserStateSetRequestStateEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = IdentityUserStateSetRequestStateEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [IdentityUserStateSetRequestStateEnum] to String,
/// and [decode] dynamic data back to [IdentityUserStateSetRequestStateEnum].
class IdentityUserStateSetRequestStateEnumTypeTransformer {
  factory IdentityUserStateSetRequestStateEnumTypeTransformer() => _instance ??= const IdentityUserStateSetRequestStateEnumTypeTransformer._();

  const IdentityUserStateSetRequestStateEnumTypeTransformer._();

  String encode(IdentityUserStateSetRequestStateEnum data) => data._value;

  /// Returns the instance of [IdentityUserStateSetRequestStateEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  IdentityUserStateSetRequestStateEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is IdentityUserStateSetRequestStateEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'ACTIVE': return IdentityUserStateSetRequestStateEnum.ACTIVE;
        case r'DISABLED': return IdentityUserStateSetRequestStateEnum.DISABLED;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static IdentityUserStateSetRequestStateEnumTypeTransformer? _instance;
}
