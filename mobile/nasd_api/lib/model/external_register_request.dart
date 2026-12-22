//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ExternalRegisterRequest {
  /// Returns a new [ExternalRegisterRequest] instance.
  ExternalRegisterRequest({
    required this.engine,
    required this.location,
    required this.password,
    this.s3AccessKeyID,
    this.s3SecretAccessKey,
  });

  String engine;

  String location;

  /// 只在此刻穿越一次;响应与日志零出现
  String password;

  /// 仅 location 为 s3: URI 时需要;只在此刻穿越一次
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? s3AccessKeyID;

  /// 仅 location 为 s3: URI 时需要;只在此刻穿越一次
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? s3SecretAccessKey;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ExternalRegisterRequest &&
    other.engine == engine &&
    other.location == location &&
    other.password == password &&
    other.s3AccessKeyID == s3AccessKeyID &&
    other.s3SecretAccessKey == s3SecretAccessKey;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (engine.hashCode) +
    (location.hashCode) +
    (password.hashCode) +
    (s3AccessKeyID == null ? 0 : s3AccessKeyID!.hashCode) +
    (s3SecretAccessKey == null ? 0 : s3SecretAccessKey!.hashCode);

  @override
  String toString() => 'ExternalRegisterRequest[engine=$engine, location=$location, password=<redacted>, s3AccessKeyID=<redacted>, s3SecretAccessKey=<redacted>]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'engine'] = this.engine;
      json[r'location'] = this.location;
      json[r'password'] = this.password;
    if (this.s3AccessKeyID != null) {
      json[r's3AccessKeyID'] = this.s3AccessKeyID;
    } else {
      json[r's3AccessKeyID'] = null;
    }
    if (this.s3SecretAccessKey != null) {
      json[r's3SecretAccessKey'] = this.s3SecretAccessKey;
    } else {
      json[r's3SecretAccessKey'] = null;
    }
    return json;
  }

  /// Returns a new [ExternalRegisterRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ExternalRegisterRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'engine'), 'Required key "ExternalRegisterRequest[engine]" is missing from JSON.');
        assert(json[r'engine'] != null, 'Required key "ExternalRegisterRequest[engine]" has a null value in JSON.');
        assert(json.containsKey(r'location'), 'Required key "ExternalRegisterRequest[location]" is missing from JSON.');
        assert(json[r'location'] != null, 'Required key "ExternalRegisterRequest[location]" has a null value in JSON.');
        assert(json.containsKey(r'password'), 'Required key "ExternalRegisterRequest[password]" is missing from JSON.');
        assert(json[r'password'] != null, 'Required key "ExternalRegisterRequest[password]" has a null value in JSON.');
        return true;
      }());

      return ExternalRegisterRequest(
        engine: mapValueOfType<String>(json, r'engine')!,
        location: mapValueOfType<String>(json, r'location')!,
        password: mapValueOfType<String>(json, r'password')!,
        s3AccessKeyID: mapValueOfType<String>(json, r's3AccessKeyID'),
        s3SecretAccessKey: mapValueOfType<String>(json, r's3SecretAccessKey'),
      );
    }
    return null;
  }

  static List<ExternalRegisterRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ExternalRegisterRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ExternalRegisterRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ExternalRegisterRequest> mapFromJson(dynamic json) {
    final map = <String, ExternalRegisterRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ExternalRegisterRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ExternalRegisterRequest-objects as value to a dart map
  static Map<String, List<ExternalRegisterRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ExternalRegisterRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ExternalRegisterRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'engine',
    'location',
    'password',
  };
}
