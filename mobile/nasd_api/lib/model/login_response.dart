//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class LoginResponse {
  /// Returns a new [LoginResponse] instance.
  LoginResponse({
    required this.uid,
    required this.name,
    required this.sessionExpiresAt,
  });

  String uid;

  String name;

  String sessionExpiresAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is LoginResponse &&
    other.uid == uid &&
    other.name == name &&
    other.sessionExpiresAt == sessionExpiresAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (name.hashCode) +
    (sessionExpiresAt.hashCode);

  @override
  String toString() => 'LoginResponse[uid=$uid, name=$name, sessionExpiresAt=$sessionExpiresAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'name'] = this.name;
      json[r'sessionExpiresAt'] = this.sessionExpiresAt;
    return json;
  }

  /// Returns a new [LoginResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static LoginResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "LoginResponse[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "LoginResponse[uid]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "LoginResponse[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "LoginResponse[name]" has a null value in JSON.');
        assert(json.containsKey(r'sessionExpiresAt'), 'Required key "LoginResponse[sessionExpiresAt]" is missing from JSON.');
        assert(json[r'sessionExpiresAt'] != null, 'Required key "LoginResponse[sessionExpiresAt]" has a null value in JSON.');
        return true;
      }());

      return LoginResponse(
        uid: mapValueOfType<String>(json, r'uid')!,
        name: mapValueOfType<String>(json, r'name')!,
        sessionExpiresAt: mapValueOfType<String>(json, r'sessionExpiresAt')!,
      );
    }
    return null;
  }

  static List<LoginResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <LoginResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = LoginResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, LoginResponse> mapFromJson(dynamic json) {
    final map = <String, LoginResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = LoginResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of LoginResponse-objects as value to a dart map
  static Map<String, List<LoginResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<LoginResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = LoginResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'name',
    'sessionExpiresAt',
  };
}
