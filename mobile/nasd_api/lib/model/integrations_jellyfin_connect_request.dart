//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class IntegrationsJellyfinConnectRequest {
  /// Returns a new [IntegrationsJellyfinConnectRequest] instance.
  IntegrationsJellyfinConnectRequest({
    required this.baseUrl,
    required this.username,
    required this.password,
  });

  /// 实例可达基址(绝对 http(s),任意主机——用户自有实例可在任何主机;托管安装面的回环-only 规则不适用于本面)
  String baseUrl;

  /// 实例上的管理员账户名(Jellyfin 按 username+password 认证;Immich 腿同一字段承载 email)
  String username;

  /// 管理员口令(只用于换取长期管理 key,之后不再依赖;不进日志、不落库、不进错误信封)
  String password;

  @override
  bool operator ==(Object other) => identical(this, other) || other is IntegrationsJellyfinConnectRequest &&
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
  String toString() => 'IntegrationsJellyfinConnectRequest[baseUrl=$baseUrl, username=$username, password=$password]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'baseUrl'] = this.baseUrl;
      json[r'username'] = this.username;
      json[r'password'] = this.password;
    return json;
  }

  /// Returns a new [IntegrationsJellyfinConnectRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static IntegrationsJellyfinConnectRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'baseUrl'), 'Required key "IntegrationsJellyfinConnectRequest[baseUrl]" is missing from JSON.');
        assert(json[r'baseUrl'] != null, 'Required key "IntegrationsJellyfinConnectRequest[baseUrl]" has a null value in JSON.');
        assert(json.containsKey(r'username'), 'Required key "IntegrationsJellyfinConnectRequest[username]" is missing from JSON.');
        assert(json[r'username'] != null, 'Required key "IntegrationsJellyfinConnectRequest[username]" has a null value in JSON.');
        assert(json.containsKey(r'password'), 'Required key "IntegrationsJellyfinConnectRequest[password]" is missing from JSON.');
        assert(json[r'password'] != null, 'Required key "IntegrationsJellyfinConnectRequest[password]" has a null value in JSON.');
        return true;
      }());

      return IntegrationsJellyfinConnectRequest(
        baseUrl: mapValueOfType<String>(json, r'baseUrl')!,
        username: mapValueOfType<String>(json, r'username')!,
        password: mapValueOfType<String>(json, r'password')!,
      );
    }
    return null;
  }

  static List<IntegrationsJellyfinConnectRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <IntegrationsJellyfinConnectRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = IntegrationsJellyfinConnectRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, IntegrationsJellyfinConnectRequest> mapFromJson(dynamic json) {
    final map = <String, IntegrationsJellyfinConnectRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = IntegrationsJellyfinConnectRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of IntegrationsJellyfinConnectRequest-objects as value to a dart map
  static Map<String, List<IntegrationsJellyfinConnectRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<IntegrationsJellyfinConnectRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = IntegrationsJellyfinConnectRequest.listFromJson(entry.value, growable: growable,);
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
