//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SyncConflictSelection {
  /// Returns a new [SyncConflictSelection] instance.
  SyncConflictSelection({
    required this.conflictUid,
    required this.decision,
    required this.sourceVersion,
    this.sourceDigest,
    required this.destinationVersion,
    this.destinationDigest,
  });

  String conflictUid;

  /// KEEP_REMOTE/KEEP_BOTH/MANUAL 词汇(校验在域)
  String decision;

  /// 空钉\"源对象缺失\"
  String sourceVersion;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? sourceDigest;

  /// KEEP_REMOTE/KEEP_BOTH 必携
  String destinationVersion;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? destinationDigest;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SyncConflictSelection &&
    other.conflictUid == conflictUid &&
    other.decision == decision &&
    other.sourceVersion == sourceVersion &&
    other.sourceDigest == sourceDigest &&
    other.destinationVersion == destinationVersion &&
    other.destinationDigest == destinationDigest;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (conflictUid.hashCode) +
    (decision.hashCode) +
    (sourceVersion.hashCode) +
    (sourceDigest == null ? 0 : sourceDigest!.hashCode) +
    (destinationVersion.hashCode) +
    (destinationDigest == null ? 0 : destinationDigest!.hashCode);

  @override
  String toString() => 'SyncConflictSelection[conflictUid=$conflictUid, decision=$decision, sourceVersion=$sourceVersion, sourceDigest=$sourceDigest, destinationVersion=$destinationVersion, destinationDigest=$destinationDigest]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'conflictUid'] = this.conflictUid;
      json[r'decision'] = this.decision;
      json[r'sourceVersion'] = this.sourceVersion;
    if (this.sourceDigest != null) {
      json[r'sourceDigest'] = this.sourceDigest;
    } else {
      json[r'sourceDigest'] = null;
    }
      json[r'destinationVersion'] = this.destinationVersion;
    if (this.destinationDigest != null) {
      json[r'destinationDigest'] = this.destinationDigest;
    } else {
      json[r'destinationDigest'] = null;
    }
    return json;
  }

  /// Returns a new [SyncConflictSelection] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SyncConflictSelection? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'conflictUid'), 'Required key "SyncConflictSelection[conflictUid]" is missing from JSON.');
        assert(json[r'conflictUid'] != null, 'Required key "SyncConflictSelection[conflictUid]" has a null value in JSON.');
        assert(json.containsKey(r'decision'), 'Required key "SyncConflictSelection[decision]" is missing from JSON.');
        assert(json[r'decision'] != null, 'Required key "SyncConflictSelection[decision]" has a null value in JSON.');
        assert(json.containsKey(r'sourceVersion'), 'Required key "SyncConflictSelection[sourceVersion]" is missing from JSON.');
        assert(json[r'sourceVersion'] != null, 'Required key "SyncConflictSelection[sourceVersion]" has a null value in JSON.');
        assert(json.containsKey(r'destinationVersion'), 'Required key "SyncConflictSelection[destinationVersion]" is missing from JSON.');
        assert(json[r'destinationVersion'] != null, 'Required key "SyncConflictSelection[destinationVersion]" has a null value in JSON.');
        return true;
      }());

      return SyncConflictSelection(
        conflictUid: mapValueOfType<String>(json, r'conflictUid')!,
        decision: mapValueOfType<String>(json, r'decision')!,
        sourceVersion: mapValueOfType<String>(json, r'sourceVersion')!,
        sourceDigest: mapValueOfType<String>(json, r'sourceDigest'),
        destinationVersion: mapValueOfType<String>(json, r'destinationVersion')!,
        destinationDigest: mapValueOfType<String>(json, r'destinationDigest'),
      );
    }
    return null;
  }

  static List<SyncConflictSelection> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncConflictSelection>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncConflictSelection.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SyncConflictSelection> mapFromJson(dynamic json) {
    final map = <String, SyncConflictSelection>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SyncConflictSelection.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SyncConflictSelection-objects as value to a dart map
  static Map<String, List<SyncConflictSelection>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SyncConflictSelection>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SyncConflictSelection.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'conflictUid',
    'decision',
    'sourceVersion',
    'destinationVersion',
  };
}
