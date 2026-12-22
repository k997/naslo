//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SetupBootstrapResponse {
  /// Returns a new [SetupBootstrapResponse] instance.
  SetupBootstrapResponse({
    required this.path,
    required this.uid,
    required this.name,
    required this.sessionExpiresAt,
  });

  SetupBootstrapResponsePathEnum path;

  String uid;

  String name;

  /// jsonx UTC 定宽布局;cookie courtesy 过期镜像,服务端门是权威
  String sessionExpiresAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SetupBootstrapResponse &&
    other.path == path &&
    other.uid == uid &&
    other.name == name &&
    other.sessionExpiresAt == sessionExpiresAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (path.hashCode) +
    (uid.hashCode) +
    (name.hashCode) +
    (sessionExpiresAt.hashCode);

  @override
  String toString() => 'SetupBootstrapResponse[path=$path, uid=$uid, name=$name, sessionExpiresAt=$sessionExpiresAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'path'] = this.path;
      json[r'uid'] = this.uid;
      json[r'name'] = this.name;
      json[r'sessionExpiresAt'] = this.sessionExpiresAt;
    return json;
  }

  /// Returns a new [SetupBootstrapResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SetupBootstrapResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'path'), 'Required key "SetupBootstrapResponse[path]" is missing from JSON.');
        assert(json[r'path'] != null, 'Required key "SetupBootstrapResponse[path]" has a null value in JSON.');
        assert(json.containsKey(r'uid'), 'Required key "SetupBootstrapResponse[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "SetupBootstrapResponse[uid]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "SetupBootstrapResponse[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "SetupBootstrapResponse[name]" has a null value in JSON.');
        assert(json.containsKey(r'sessionExpiresAt'), 'Required key "SetupBootstrapResponse[sessionExpiresAt]" is missing from JSON.');
        assert(json[r'sessionExpiresAt'] != null, 'Required key "SetupBootstrapResponse[sessionExpiresAt]" has a null value in JSON.');
        return true;
      }());

      return SetupBootstrapResponse(
        path: SetupBootstrapResponsePathEnum.fromJson(json[r'path'])!,
        uid: mapValueOfType<String>(json, r'uid')!,
        name: mapValueOfType<String>(json, r'name')!,
        sessionExpiresAt: mapValueOfType<String>(json, r'sessionExpiresAt')!,
      );
    }
    return null;
  }

  static List<SetupBootstrapResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SetupBootstrapResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SetupBootstrapResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SetupBootstrapResponse> mapFromJson(dynamic json) {
    final map = <String, SetupBootstrapResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SetupBootstrapResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SetupBootstrapResponse-objects as value to a dart map
  static Map<String, List<SetupBootstrapResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SetupBootstrapResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SetupBootstrapResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'path',
    'uid',
    'name',
    'sessionExpiresAt',
  };
}


enum SetupBootstrapResponsePathEnum {
  FIRST_INSTALL._(r'FIRST_INSTALL'),
  ADOPT_EXISTED._(r'ADOPT_EXISTED'),
  ;

  /// Instantiate a new enum with the provided value.
  const SetupBootstrapResponsePathEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SetupBootstrapResponsePathEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SetupBootstrapResponsePathEnum? fromJson(dynamic value) => SetupBootstrapResponsePathEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SetupBootstrapResponsePathEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SetupBootstrapResponsePathEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SetupBootstrapResponsePathEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SetupBootstrapResponsePathEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SetupBootstrapResponsePathEnum] to String,
/// and [decode] dynamic data back to [SetupBootstrapResponsePathEnum].
class SetupBootstrapResponsePathEnumTypeTransformer {
  factory SetupBootstrapResponsePathEnumTypeTransformer() => _instance ??= const SetupBootstrapResponsePathEnumTypeTransformer._();

  const SetupBootstrapResponsePathEnumTypeTransformer._();

  String encode(SetupBootstrapResponsePathEnum data) => data._value;

  /// Returns the instance of [SetupBootstrapResponsePathEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SetupBootstrapResponsePathEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SetupBootstrapResponsePathEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'FIRST_INSTALL': return SetupBootstrapResponsePathEnum.FIRST_INSTALL;
        case r'ADOPT_EXISTED': return SetupBootstrapResponsePathEnum.ADOPT_EXISTED;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SetupBootstrapResponsePathEnumTypeTransformer? _instance;
}
