//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class OfficialInstanceView {
  /// Returns a new [OfficialInstanceView] instance.
  OfficialInstanceView({
    required this.appInstanceUid,
    required this.baseUrl,
    required this.backendVersion,
    required this.supportedContract,
  });

  String appInstanceUid;

  /// 实例行登记的回环可达基址
  String baseUrl;

  String backendVersion;

  String supportedContract;

  @override
  bool operator ==(Object other) => identical(this, other) || other is OfficialInstanceView &&
    other.appInstanceUid == appInstanceUid &&
    other.baseUrl == baseUrl &&
    other.backendVersion == backendVersion &&
    other.supportedContract == supportedContract;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (appInstanceUid.hashCode) +
    (baseUrl.hashCode) +
    (backendVersion.hashCode) +
    (supportedContract.hashCode);

  @override
  String toString() => 'OfficialInstanceView[appInstanceUid=$appInstanceUid, baseUrl=$baseUrl, backendVersion=$backendVersion, supportedContract=$supportedContract]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'appInstanceUid'] = this.appInstanceUid;
      json[r'baseUrl'] = this.baseUrl;
      json[r'backendVersion'] = this.backendVersion;
      json[r'supportedContract'] = this.supportedContract;
    return json;
  }

  /// Returns a new [OfficialInstanceView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static OfficialInstanceView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'appInstanceUid'), 'Required key "OfficialInstanceView[appInstanceUid]" is missing from JSON.');
        assert(json[r'appInstanceUid'] != null, 'Required key "OfficialInstanceView[appInstanceUid]" has a null value in JSON.');
        assert(json.containsKey(r'baseUrl'), 'Required key "OfficialInstanceView[baseUrl]" is missing from JSON.');
        assert(json[r'baseUrl'] != null, 'Required key "OfficialInstanceView[baseUrl]" has a null value in JSON.');
        assert(json.containsKey(r'backendVersion'), 'Required key "OfficialInstanceView[backendVersion]" is missing from JSON.');
        assert(json[r'backendVersion'] != null, 'Required key "OfficialInstanceView[backendVersion]" has a null value in JSON.');
        assert(json.containsKey(r'supportedContract'), 'Required key "OfficialInstanceView[supportedContract]" is missing from JSON.');
        assert(json[r'supportedContract'] != null, 'Required key "OfficialInstanceView[supportedContract]" has a null value in JSON.');
        return true;
      }());

      return OfficialInstanceView(
        appInstanceUid: mapValueOfType<String>(json, r'appInstanceUid')!,
        baseUrl: mapValueOfType<String>(json, r'baseUrl')!,
        backendVersion: mapValueOfType<String>(json, r'backendVersion')!,
        supportedContract: mapValueOfType<String>(json, r'supportedContract')!,
      );
    }
    return null;
  }

  static List<OfficialInstanceView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <OfficialInstanceView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = OfficialInstanceView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, OfficialInstanceView> mapFromJson(dynamic json) {
    final map = <String, OfficialInstanceView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = OfficialInstanceView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of OfficialInstanceView-objects as value to a dart map
  static Map<String, List<OfficialInstanceView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<OfficialInstanceView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = OfficialInstanceView.listFromJson(entry.value, growable: growable,);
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
