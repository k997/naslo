//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class IntegrationsOnlyOfficeConnectRequest {
  /// Returns a new [IntegrationsOnlyOfficeConnectRequest] instance.
  IntegrationsOnlyOfficeConnectRequest({
    required this.baseUrl,
    required this.jwtSecret,
    this.callbackBaseUrl,
  });

  /// DS 基址(浏览器与 Naslo 出站都打它)
  String baseUrl;

  /// 与 DS 共享的 JWT 签名密钥(≥16 字节;凭据
  String jwtSecret;

  /// DS→Naslo 方向的 Naslo 基址(可选;空=按会话请求 Host 推导)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? callbackBaseUrl;

  @override
  bool operator ==(Object other) => identical(this, other) || other is IntegrationsOnlyOfficeConnectRequest &&
    other.baseUrl == baseUrl &&
    other.jwtSecret == jwtSecret &&
    other.callbackBaseUrl == callbackBaseUrl;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (baseUrl.hashCode) +
    (jwtSecret.hashCode) +
    (callbackBaseUrl == null ? 0 : callbackBaseUrl!.hashCode);

  @override
  String toString() => 'IntegrationsOnlyOfficeConnectRequest[baseUrl=$baseUrl, jwtSecret=$jwtSecret, callbackBaseUrl=$callbackBaseUrl]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'baseUrl'] = this.baseUrl;
      json[r'jwtSecret'] = this.jwtSecret;
    if (this.callbackBaseUrl != null) {
      json[r'callbackBaseUrl'] = this.callbackBaseUrl;
    } else {
      json[r'callbackBaseUrl'] = null;
    }
    return json;
  }

  /// Returns a new [IntegrationsOnlyOfficeConnectRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static IntegrationsOnlyOfficeConnectRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'baseUrl'), 'Required key "IntegrationsOnlyOfficeConnectRequest[baseUrl]" is missing from JSON.');
        assert(json[r'baseUrl'] != null, 'Required key "IntegrationsOnlyOfficeConnectRequest[baseUrl]" has a null value in JSON.');
        assert(json.containsKey(r'jwtSecret'), 'Required key "IntegrationsOnlyOfficeConnectRequest[jwtSecret]" is missing from JSON.');
        assert(json[r'jwtSecret'] != null, 'Required key "IntegrationsOnlyOfficeConnectRequest[jwtSecret]" has a null value in JSON.');
        return true;
      }());

      return IntegrationsOnlyOfficeConnectRequest(
        baseUrl: mapValueOfType<String>(json, r'baseUrl')!,
        jwtSecret: mapValueOfType<String>(json, r'jwtSecret')!,
        callbackBaseUrl: mapValueOfType<String>(json, r'callbackBaseUrl'),
      );
    }
    return null;
  }

  static List<IntegrationsOnlyOfficeConnectRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <IntegrationsOnlyOfficeConnectRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = IntegrationsOnlyOfficeConnectRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, IntegrationsOnlyOfficeConnectRequest> mapFromJson(dynamic json) {
    final map = <String, IntegrationsOnlyOfficeConnectRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = IntegrationsOnlyOfficeConnectRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of IntegrationsOnlyOfficeConnectRequest-objects as value to a dart map
  static Map<String, List<IntegrationsOnlyOfficeConnectRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<IntegrationsOnlyOfficeConnectRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = IntegrationsOnlyOfficeConnectRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'baseUrl',
    'jwtSecret',
  };
}
