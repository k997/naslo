//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class OfficialUpgradeRequestMediaMountsInner {
  /// Returns a new [OfficialUpgradeRequestMediaMountsInner] instance.
  OfficialUpgradeRequestMediaMountsInner({
    required this.sharedFolderId,
    required this.hostPath,
  });

  /// Naslo Shared Folder 稳定 ID(进容器路径段)
  String sharedFolderId;

  /// Shared Folder 的宿主绝对路径(原文件树,恒 :ro)
  String hostPath;

  @override
  bool operator ==(Object other) => identical(this, other) || other is OfficialUpgradeRequestMediaMountsInner &&
    other.sharedFolderId == sharedFolderId &&
    other.hostPath == hostPath;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (sharedFolderId.hashCode) +
    (hostPath.hashCode);

  @override
  String toString() => 'OfficialUpgradeRequestMediaMountsInner[sharedFolderId=$sharedFolderId, hostPath=$hostPath]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'sharedFolderId'] = this.sharedFolderId;
      json[r'hostPath'] = this.hostPath;
    return json;
  }

  /// Returns a new [OfficialUpgradeRequestMediaMountsInner] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static OfficialUpgradeRequestMediaMountsInner? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'sharedFolderId'), 'Required key "OfficialUpgradeRequestMediaMountsInner[sharedFolderId]" is missing from JSON.');
        assert(json[r'sharedFolderId'] != null, 'Required key "OfficialUpgradeRequestMediaMountsInner[sharedFolderId]" has a null value in JSON.');
        assert(json.containsKey(r'hostPath'), 'Required key "OfficialUpgradeRequestMediaMountsInner[hostPath]" is missing from JSON.');
        assert(json[r'hostPath'] != null, 'Required key "OfficialUpgradeRequestMediaMountsInner[hostPath]" has a null value in JSON.');
        return true;
      }());

      return OfficialUpgradeRequestMediaMountsInner(
        sharedFolderId: mapValueOfType<String>(json, r'sharedFolderId')!,
        hostPath: mapValueOfType<String>(json, r'hostPath')!,
      );
    }
    return null;
  }

  static List<OfficialUpgradeRequestMediaMountsInner> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <OfficialUpgradeRequestMediaMountsInner>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = OfficialUpgradeRequestMediaMountsInner.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, OfficialUpgradeRequestMediaMountsInner> mapFromJson(dynamic json) {
    final map = <String, OfficialUpgradeRequestMediaMountsInner>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = OfficialUpgradeRequestMediaMountsInner.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of OfficialUpgradeRequestMediaMountsInner-objects as value to a dart map
  static Map<String, List<OfficialUpgradeRequestMediaMountsInner>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<OfficialUpgradeRequestMediaMountsInner>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = OfficialUpgradeRequestMediaMountsInner.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'sharedFolderId',
    'hostPath',
  };
}
