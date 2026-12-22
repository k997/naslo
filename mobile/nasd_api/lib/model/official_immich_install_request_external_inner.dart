//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class OfficialImmichInstallRequestExternalInner {
  /// Returns a new [OfficialImmichInstallRequestExternalInner] instance.
  OfficialImmichInstallRequestExternalInner({
    required this.folderId,
    required this.hostDir,
  });

  /// Naslo Shared Folder 稳定 ID
  String folderId;

  /// External Library 的宿主绝对路径(恒 :ro)
  String hostDir;

  @override
  bool operator ==(Object other) => identical(this, other) || other is OfficialImmichInstallRequestExternalInner &&
    other.folderId == folderId &&
    other.hostDir == hostDir;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (folderId.hashCode) +
    (hostDir.hashCode);

  @override
  String toString() => 'OfficialImmichInstallRequestExternalInner[folderId=$folderId, hostDir=$hostDir]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'folderId'] = this.folderId;
      json[r'hostDir'] = this.hostDir;
    return json;
  }

  /// Returns a new [OfficialImmichInstallRequestExternalInner] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static OfficialImmichInstallRequestExternalInner? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'folderId'), 'Required key "OfficialImmichInstallRequestExternalInner[folderId]" is missing from JSON.');
        assert(json[r'folderId'] != null, 'Required key "OfficialImmichInstallRequestExternalInner[folderId]" has a null value in JSON.');
        assert(json.containsKey(r'hostDir'), 'Required key "OfficialImmichInstallRequestExternalInner[hostDir]" is missing from JSON.');
        assert(json[r'hostDir'] != null, 'Required key "OfficialImmichInstallRequestExternalInner[hostDir]" has a null value in JSON.');
        return true;
      }());

      return OfficialImmichInstallRequestExternalInner(
        folderId: mapValueOfType<String>(json, r'folderId')!,
        hostDir: mapValueOfType<String>(json, r'hostDir')!,
      );
    }
    return null;
  }

  static List<OfficialImmichInstallRequestExternalInner> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <OfficialImmichInstallRequestExternalInner>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = OfficialImmichInstallRequestExternalInner.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, OfficialImmichInstallRequestExternalInner> mapFromJson(dynamic json) {
    final map = <String, OfficialImmichInstallRequestExternalInner>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = OfficialImmichInstallRequestExternalInner.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of OfficialImmichInstallRequestExternalInner-objects as value to a dart map
  static Map<String, List<OfficialImmichInstallRequestExternalInner>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<OfficialImmichInstallRequestExternalInner>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = OfficialImmichInstallRequestExternalInner.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'folderId',
    'hostDir',
  };
}
