//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingGerberaSource {
  /// Returns a new [SharingGerberaSource] instance.
  SharingGerberaSource({
    required this.folderUid,
    required this.name,
  });

  /// Shared Folder 的稳定产品身份
  String folderUid;

  /// 容器内挂载段名(保守字母表 [a-z0-9] 开头随后 [a-z0-9-];越形 422)
  String name;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingGerberaSource &&
    other.folderUid == folderUid &&
    other.name == name;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (folderUid.hashCode) +
    (name.hashCode);

  @override
  String toString() => 'SharingGerberaSource[folderUid=$folderUid, name=$name]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'folderUid'] = this.folderUid;
      json[r'name'] = this.name;
    return json;
  }

  /// Returns a new [SharingGerberaSource] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingGerberaSource? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'folderUid'), 'Required key "SharingGerberaSource[folderUid]" is missing from JSON.');
        assert(json[r'folderUid'] != null, 'Required key "SharingGerberaSource[folderUid]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "SharingGerberaSource[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "SharingGerberaSource[name]" has a null value in JSON.');
        return true;
      }());

      return SharingGerberaSource(
        folderUid: mapValueOfType<String>(json, r'folderUid')!,
        name: mapValueOfType<String>(json, r'name')!,
      );
    }
    return null;
  }

  static List<SharingGerberaSource> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingGerberaSource>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingGerberaSource.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingGerberaSource> mapFromJson(dynamic json) {
    final map = <String, SharingGerberaSource>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingGerberaSource.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingGerberaSource-objects as value to a dart map
  static Map<String, List<SharingGerberaSource>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingGerberaSource>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingGerberaSource.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'folderUid',
    'name',
  };
}
