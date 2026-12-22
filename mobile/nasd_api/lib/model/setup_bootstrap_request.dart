//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SetupBootstrapRequest {
  /// Returns a new [SetupBootstrapRequest] instance.
  SetupBootstrapRequest({
    required this.token,
    this.password,
  });

  /// 64 位小写 hex(形状在 schema 边拒绝)
  String token;

  /// 可选;收编路径不携带
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? password;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SetupBootstrapRequest &&
    other.token == token &&
    other.password == password;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (token.hashCode) +
    (password == null ? 0 : password!.hashCode);

  @override
  String toString() => 'SetupBootstrapRequest[token=$token, password=<redacted>]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'token'] = this.token;
    if (this.password != null) {
      json[r'password'] = this.password;
    } else {
      json[r'password'] = null;
    }
    return json;
  }

  /// Returns a new [SetupBootstrapRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SetupBootstrapRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'token'), 'Required key "SetupBootstrapRequest[token]" is missing from JSON.');
        assert(json[r'token'] != null, 'Required key "SetupBootstrapRequest[token]" has a null value in JSON.');
        return true;
      }());

      return SetupBootstrapRequest(
        token: mapValueOfType<String>(json, r'token')!,
        password: mapValueOfType<String>(json, r'password'),
      );
    }
    return null;
  }

  static List<SetupBootstrapRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SetupBootstrapRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SetupBootstrapRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SetupBootstrapRequest> mapFromJson(dynamic json) {
    final map = <String, SetupBootstrapRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SetupBootstrapRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SetupBootstrapRequest-objects as value to a dart map
  static Map<String, List<SetupBootstrapRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SetupBootstrapRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SetupBootstrapRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'token',
  };
}
