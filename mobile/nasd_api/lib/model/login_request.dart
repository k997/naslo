//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class LoginRequest {
  /// Returns a new [LoginRequest] instance.
  LoginRequest({
    required this.loginName,
    required this.password,
    this.totp,
  });

  String loginName;

  String password;

  /// 恰 6 位数字;可选;无第二因子的主体携带时被静默忽略
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? totp;

  @override
  bool operator ==(Object other) => identical(this, other) || other is LoginRequest &&
    other.loginName == loginName &&
    other.password == password &&
    other.totp == totp;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (loginName.hashCode) +
    (password.hashCode) +
    (totp == null ? 0 : totp!.hashCode);

  @override
  String toString() => 'LoginRequest[loginName=$loginName, password=<redacted>, totp=$totp]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'loginName'] = this.loginName;
      json[r'password'] = this.password;
    if (this.totp != null) {
      json[r'totp'] = this.totp;
    } else {
      json[r'totp'] = null;
    }
    return json;
  }

  /// Returns a new [LoginRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static LoginRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'loginName'), 'Required key "LoginRequest[loginName]" is missing from JSON.');
        assert(json[r'loginName'] != null, 'Required key "LoginRequest[loginName]" has a null value in JSON.');
        assert(json.containsKey(r'password'), 'Required key "LoginRequest[password]" is missing from JSON.');
        assert(json[r'password'] != null, 'Required key "LoginRequest[password]" has a null value in JSON.');
        return true;
      }());

      return LoginRequest(
        loginName: mapValueOfType<String>(json, r'loginName')!,
        password: mapValueOfType<String>(json, r'password')!,
        totp: mapValueOfType<String>(json, r'totp'),
      );
    }
    return null;
  }

  static List<LoginRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <LoginRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = LoginRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, LoginRequest> mapFromJson(dynamic json) {
    final map = <String, LoginRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = LoginRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of LoginRequest-objects as value to a dart map
  static Map<String, List<LoginRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<LoginRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = LoginRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'loginName',
    'password',
  };
}
