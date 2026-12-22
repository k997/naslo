//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class IntegrationsImmichConnectRequest {
  /// Returns a new [IntegrationsImmichConnectRequest] instance.
  IntegrationsImmichConnectRequest({
    required this.baseUrl,
    required this.username,
    required this.password,
  });

  /// 实例可达基址(绝对 http(s),任意主机——用户自有实例可在任何主机;托管安装面的回环-only 规则不适用于本面)
  String baseUrl;

  /// 实例上的管理员账户 email(username 字段承载;Immich 按 email+password 认证)
  String username;

  /// 管理员口令(只用于换取长期管理 key,之后不再依赖;不进日志、不落库、不进错误信封)
  String password;

  @override
  bool operator ==(Object other) => identical(this, other) || other is IntegrationsImmichConnectRequest &&
    other.baseUrl == baseUrl &&
    other.username == username &&
    other.password == password;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (baseUrl.hashCode) +
    (username.hashCode) +
    (password.hashCode);

  @override
  String toString() => 'IntegrationsImmichConnectRequest[baseUrl=$baseUrl, username=$username, password=$password]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'baseUrl'] = this.baseUrl;
      json[r'username'] = this.username;
      json[r'password'] = this.password;
    return json;
  }

  /// Returns a new [IntegrationsImmichConnectRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static IntegrationsImmichConnectRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'baseUrl'), 'Required key "IntegrationsImmichConnectRequest[baseUrl]" is missing from JSON.');
        assert(json[r'baseUrl'] != null, 'Required key "IntegrationsImmichConnectRequest[baseUrl]" has a null value in JSON.');
        assert(json.containsKey(r'username'), 'Required key "IntegrationsImmichConnectRequest[username]" is missing from JSON.');
        assert(json[r'username'] != null, 'Required key "IntegrationsImmichConnectRequest[username]" has a null value in JSON.');
        assert(json.containsKey(r'password'), 'Required key "IntegrationsImmichConnectRequest[password]" is missing from JSON.');
        assert(json[r'password'] != null, 'Required key "IntegrationsImmichConnectRequest[password]" has a null value in JSON.');
        return true;
      }());

      return IntegrationsImmichConnectRequest(
        baseUrl: mapValueOfType<String>(json, r'baseUrl')!,
        username: mapValueOfType<String>(json, r'username')!,
        password: mapValueOfType<String>(json, r'password')!,
      );
    }
    return null;
  }

  static List<IntegrationsImmichConnectRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <IntegrationsImmichConnectRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = IntegrationsImmichConnectRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, IntegrationsImmichConnectRequest> mapFromJson(dynamic json) {
    final map = <String, IntegrationsImmichConnectRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = IntegrationsImmichConnectRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of IntegrationsImmichConnectRequest-objects as value to a dart map
  static Map<String, List<IntegrationsImmichConnectRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<IntegrationsImmichConnectRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = IntegrationsImmichConnectRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'baseUrl',
    'username',
    'password',
  };
}
