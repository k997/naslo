//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingConflictWarning {
  /// Returns a new [SharingConflictWarning] instance.
  SharingConflictWarning({
    required this.folderUid,
    required this.protocolA,
    required this.protocolB,
    required this.kind,
    required this.detail,
  });

  String folderUid;

  String protocolA;

  String protocolB;

  /// 固定 PERMISSION_SEMANTICS_MISMATCH
  String kind;

  String detail;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingConflictWarning &&
    other.folderUid == folderUid &&
    other.protocolA == protocolA &&
    other.protocolB == protocolB &&
    other.kind == kind &&
    other.detail == detail;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (folderUid.hashCode) +
    (protocolA.hashCode) +
    (protocolB.hashCode) +
    (kind.hashCode) +
    (detail.hashCode);

  @override
  String toString() => 'SharingConflictWarning[folderUid=$folderUid, protocolA=$protocolA, protocolB=$protocolB, kind=$kind, detail=$detail]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'folderUid'] = this.folderUid;
      json[r'protocolA'] = this.protocolA;
      json[r'protocolB'] = this.protocolB;
      json[r'kind'] = this.kind;
      json[r'detail'] = this.detail;
    return json;
  }

  /// Returns a new [SharingConflictWarning] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingConflictWarning? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'folderUid'), 'Required key "SharingConflictWarning[folderUid]" is missing from JSON.');
        assert(json[r'folderUid'] != null, 'Required key "SharingConflictWarning[folderUid]" has a null value in JSON.');
        assert(json.containsKey(r'protocolA'), 'Required key "SharingConflictWarning[protocolA]" is missing from JSON.');
        assert(json[r'protocolA'] != null, 'Required key "SharingConflictWarning[protocolA]" has a null value in JSON.');
        assert(json.containsKey(r'protocolB'), 'Required key "SharingConflictWarning[protocolB]" is missing from JSON.');
        assert(json[r'protocolB'] != null, 'Required key "SharingConflictWarning[protocolB]" has a null value in JSON.');
        assert(json.containsKey(r'kind'), 'Required key "SharingConflictWarning[kind]" is missing from JSON.');
        assert(json[r'kind'] != null, 'Required key "SharingConflictWarning[kind]" has a null value in JSON.');
        assert(json.containsKey(r'detail'), 'Required key "SharingConflictWarning[detail]" is missing from JSON.');
        assert(json[r'detail'] != null, 'Required key "SharingConflictWarning[detail]" has a null value in JSON.');
        return true;
      }());

      return SharingConflictWarning(
        folderUid: mapValueOfType<String>(json, r'folderUid')!,
        protocolA: mapValueOfType<String>(json, r'protocolA')!,
        protocolB: mapValueOfType<String>(json, r'protocolB')!,
        kind: mapValueOfType<String>(json, r'kind')!,
        detail: mapValueOfType<String>(json, r'detail')!,
      );
    }
    return null;
  }

  static List<SharingConflictWarning> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingConflictWarning>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingConflictWarning.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingConflictWarning> mapFromJson(dynamic json) {
    final map = <String, SharingConflictWarning>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingConflictWarning.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingConflictWarning-objects as value to a dart map
  static Map<String, List<SharingConflictWarning>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingConflictWarning>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingConflictWarning.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'folderUid',
    'protocolA',
    'protocolB',
    'kind',
    'detail',
  };
}
