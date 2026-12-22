//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class OnlyOfficeInstance {
  /// Returns a new [OnlyOfficeInstance] instance.
  OnlyOfficeInstance({
    required this.appInstanceUid,
    required this.baseUrl,
    this.callbackBaseUrl,
    required this.backendVersion,
    required this.supportedContract,
  });

  /// 定值行键(app-onlyoffice-external)
  String appInstanceUid;

  /// DS 基址
  String baseUrl;

  /// DS→Naslo 基址(空=会话期推导)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? callbackBaseUrl;

  /// 连接时实测的 DS 版本
  String backendVersion;

  /// 已验收契约标识
  String supportedContract;

  @override
  bool operator ==(Object other) => identical(this, other) || other is OnlyOfficeInstance &&
    other.appInstanceUid == appInstanceUid &&
    other.baseUrl == baseUrl &&
    other.callbackBaseUrl == callbackBaseUrl &&
    other.backendVersion == backendVersion &&
    other.supportedContract == supportedContract;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (appInstanceUid.hashCode) +
    (baseUrl.hashCode) +
    (callbackBaseUrl == null ? 0 : callbackBaseUrl!.hashCode) +
    (backendVersion.hashCode) +
    (supportedContract.hashCode);

  @override
  String toString() => 'OnlyOfficeInstance[appInstanceUid=$appInstanceUid, baseUrl=$baseUrl, callbackBaseUrl=$callbackBaseUrl, backendVersion=$backendVersion, supportedContract=$supportedContract]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'appInstanceUid'] = this.appInstanceUid;
      json[r'baseUrl'] = this.baseUrl;
    if (this.callbackBaseUrl != null) {
      json[r'callbackBaseUrl'] = this.callbackBaseUrl;
    } else {
      json[r'callbackBaseUrl'] = null;
    }
      json[r'backendVersion'] = this.backendVersion;
      json[r'supportedContract'] = this.supportedContract;
    return json;
  }

  /// Returns a new [OnlyOfficeInstance] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static OnlyOfficeInstance? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'appInstanceUid'), 'Required key "OnlyOfficeInstance[appInstanceUid]" is missing from JSON.');
        assert(json[r'appInstanceUid'] != null, 'Required key "OnlyOfficeInstance[appInstanceUid]" has a null value in JSON.');
        assert(json.containsKey(r'baseUrl'), 'Required key "OnlyOfficeInstance[baseUrl]" is missing from JSON.');
        assert(json[r'baseUrl'] != null, 'Required key "OnlyOfficeInstance[baseUrl]" has a null value in JSON.');
        assert(json.containsKey(r'backendVersion'), 'Required key "OnlyOfficeInstance[backendVersion]" is missing from JSON.');
        assert(json[r'backendVersion'] != null, 'Required key "OnlyOfficeInstance[backendVersion]" has a null value in JSON.');
        assert(json.containsKey(r'supportedContract'), 'Required key "OnlyOfficeInstance[supportedContract]" is missing from JSON.');
        assert(json[r'supportedContract'] != null, 'Required key "OnlyOfficeInstance[supportedContract]" has a null value in JSON.');
        return true;
      }());

      return OnlyOfficeInstance(
        appInstanceUid: mapValueOfType<String>(json, r'appInstanceUid')!,
        baseUrl: mapValueOfType<String>(json, r'baseUrl')!,
        callbackBaseUrl: mapValueOfType<String>(json, r'callbackBaseUrl'),
        backendVersion: mapValueOfType<String>(json, r'backendVersion')!,
        supportedContract: mapValueOfType<String>(json, r'supportedContract')!,
      );
    }
    return null;
  }

  static List<OnlyOfficeInstance> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <OnlyOfficeInstance>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = OnlyOfficeInstance.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, OnlyOfficeInstance> mapFromJson(dynamic json) {
    final map = <String, OnlyOfficeInstance>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = OnlyOfficeInstance.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of OnlyOfficeInstance-objects as value to a dart map
  static Map<String, List<OnlyOfficeInstance>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<OnlyOfficeInstance>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = OnlyOfficeInstance.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'appInstanceUid',
    'baseUrl',
    'backendVersion',
    'supportedContract',
  };
}
