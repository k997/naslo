//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class OfficeSessionResponse {
  /// Returns a new [OfficeSessionResponse] instance.
  OfficeSessionResponse({
    required this.apiScriptUrl,
    required this.editor,
    required this.token,
    required this.documentServerVersion,
  });

  /// DS 的 api.js 加载地址(跨源 script)
  String apiScriptUrl;

  /// DS 编辑配置对象(document/fileType/key/url/permissions + editorConfig/callbackUrl/lang/mode;逐字传给 DocEditor)
  Object editor;

  /// 编辑配置的 HS256 JWT(DS 核对配置未被篡改)
  String token;

  /// 连接时实测的 DS 版本(诊断呈现)
  String documentServerVersion;

  @override
  bool operator ==(Object other) => identical(this, other) || other is OfficeSessionResponse &&
    other.apiScriptUrl == apiScriptUrl &&
    other.editor == editor &&
    other.token == token &&
    other.documentServerVersion == documentServerVersion;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (apiScriptUrl.hashCode) +
    (editor.hashCode) +
    (token.hashCode) +
    (documentServerVersion.hashCode);

  @override
  String toString() => 'OfficeSessionResponse[apiScriptUrl=$apiScriptUrl, editor=$editor, token=$token, documentServerVersion=$documentServerVersion]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'apiScriptUrl'] = this.apiScriptUrl;
      json[r'editor'] = this.editor;
      json[r'token'] = this.token;
      json[r'documentServerVersion'] = this.documentServerVersion;
    return json;
  }

  /// Returns a new [OfficeSessionResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static OfficeSessionResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'apiScriptUrl'), 'Required key "OfficeSessionResponse[apiScriptUrl]" is missing from JSON.');
        assert(json[r'apiScriptUrl'] != null, 'Required key "OfficeSessionResponse[apiScriptUrl]" has a null value in JSON.');
        assert(json.containsKey(r'editor'), 'Required key "OfficeSessionResponse[editor]" is missing from JSON.');
        assert(json[r'editor'] != null, 'Required key "OfficeSessionResponse[editor]" has a null value in JSON.');
        assert(json.containsKey(r'token'), 'Required key "OfficeSessionResponse[token]" is missing from JSON.');
        assert(json[r'token'] != null, 'Required key "OfficeSessionResponse[token]" has a null value in JSON.');
        assert(json.containsKey(r'documentServerVersion'), 'Required key "OfficeSessionResponse[documentServerVersion]" is missing from JSON.');
        assert(json[r'documentServerVersion'] != null, 'Required key "OfficeSessionResponse[documentServerVersion]" has a null value in JSON.');
        return true;
      }());

      return OfficeSessionResponse(
        apiScriptUrl: mapValueOfType<String>(json, r'apiScriptUrl')!,
        editor: mapValueOfType<Object>(json, r'editor')!,
        token: mapValueOfType<String>(json, r'token')!,
        documentServerVersion: mapValueOfType<String>(json, r'documentServerVersion')!,
      );
    }
    return null;
  }

  static List<OfficeSessionResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <OfficeSessionResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = OfficeSessionResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, OfficeSessionResponse> mapFromJson(dynamic json) {
    final map = <String, OfficeSessionResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = OfficeSessionResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of OfficeSessionResponse-objects as value to a dart map
  static Map<String, List<OfficeSessionResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<OfficeSessionResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = OfficeSessionResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'apiScriptUrl',
    'editor',
    'token',
    'documentServerVersion',
  };
}
