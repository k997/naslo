//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class IdentityUserCredentialEstablishRequest {
  /// Returns a new [IdentityUserCredentialEstablishRequest] instance.
  IdentityUserCredentialEstablishRequest({
    required this.password,
  });

  /// 新口令(域策略 ≥12 字符;传输 ≤1024 字节无控制字符;永不入审计/日志)
  String password;

  @override
  bool operator ==(Object other) => identical(this, other) || other is IdentityUserCredentialEstablishRequest &&
    other.password == password;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (password.hashCode);

  @override
  String toString() => 'IdentityUserCredentialEstablishRequest[password=$password]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'password'] = this.password;
    return json;
  }

  /// Returns a new [IdentityUserCredentialEstablishRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static IdentityUserCredentialEstablishRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'password'), 'Required key "IdentityUserCredentialEstablishRequest[password]" is missing from JSON.');
        assert(json[r'password'] != null, 'Required key "IdentityUserCredentialEstablishRequest[password]" has a null value in JSON.');
        return true;
      }());

      return IdentityUserCredentialEstablishRequest(
        password: mapValueOfType<String>(json, r'password')!,
      );
    }
    return null;
  }

  static List<IdentityUserCredentialEstablishRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <IdentityUserCredentialEstablishRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = IdentityUserCredentialEstablishRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, IdentityUserCredentialEstablishRequest> mapFromJson(dynamic json) {
    final map = <String, IdentityUserCredentialEstablishRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = IdentityUserCredentialEstablishRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of IdentityUserCredentialEstablishRequest-objects as value to a dart map
  static Map<String, List<IdentityUserCredentialEstablishRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<IdentityUserCredentialEstablishRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = IdentityUserCredentialEstablishRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'password',
  };
}
