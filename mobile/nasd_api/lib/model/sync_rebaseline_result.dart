//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SyncRebaselineResult {
  /// Returns a new [SyncRebaselineResult] instance.
  SyncRebaselineResult({
    required this.jobUid,
    required this.head,
    this.supersededHead,
    required this.accepted,
    required this.coverage,
  });

  String jobUid;

  /// 新落库的 VALID 基线头
  String head;

  /// 首次基线化没有旧头,省略
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? supersededHead;

  /// 读不出的对象不接纳
  int accepted;

  SyncRebaselineCoverage coverage;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SyncRebaselineResult &&
    other.jobUid == jobUid &&
    other.head == head &&
    other.supersededHead == supersededHead &&
    other.accepted == accepted &&
    other.coverage == coverage;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (jobUid.hashCode) +
    (head.hashCode) +
    (supersededHead == null ? 0 : supersededHead!.hashCode) +
    (accepted.hashCode) +
    (coverage.hashCode);

  @override
  String toString() => 'SyncRebaselineResult[jobUid=$jobUid, head=$head, supersededHead=$supersededHead, accepted=$accepted, coverage=$coverage]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'jobUid'] = this.jobUid;
      json[r'head'] = this.head;
    if (this.supersededHead != null) {
      json[r'supersededHead'] = this.supersededHead;
    } else {
      json[r'supersededHead'] = null;
    }
      json[r'accepted'] = this.accepted;
      json[r'coverage'] = this.coverage;
    return json;
  }

  /// Returns a new [SyncRebaselineResult] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SyncRebaselineResult? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'jobUid'), 'Required key "SyncRebaselineResult[jobUid]" is missing from JSON.');
        assert(json[r'jobUid'] != null, 'Required key "SyncRebaselineResult[jobUid]" has a null value in JSON.');
        assert(json.containsKey(r'head'), 'Required key "SyncRebaselineResult[head]" is missing from JSON.');
        assert(json[r'head'] != null, 'Required key "SyncRebaselineResult[head]" has a null value in JSON.');
        assert(json.containsKey(r'accepted'), 'Required key "SyncRebaselineResult[accepted]" is missing from JSON.');
        assert(json[r'accepted'] != null, 'Required key "SyncRebaselineResult[accepted]" has a null value in JSON.');
        assert(json.containsKey(r'coverage'), 'Required key "SyncRebaselineResult[coverage]" is missing from JSON.');
        assert(json[r'coverage'] != null, 'Required key "SyncRebaselineResult[coverage]" has a null value in JSON.');
        return true;
      }());

      return SyncRebaselineResult(
        jobUid: mapValueOfType<String>(json, r'jobUid')!,
        head: mapValueOfType<String>(json, r'head')!,
        supersededHead: mapValueOfType<String>(json, r'supersededHead'),
        accepted: mapValueOfType<int>(json, r'accepted')!,
        coverage: SyncRebaselineCoverage.fromJson(json[r'coverage'])!,
      );
    }
    return null;
  }

  static List<SyncRebaselineResult> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncRebaselineResult>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncRebaselineResult.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SyncRebaselineResult> mapFromJson(dynamic json) {
    final map = <String, SyncRebaselineResult>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SyncRebaselineResult.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SyncRebaselineResult-objects as value to a dart map
  static Map<String, List<SyncRebaselineResult>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SyncRebaselineResult>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SyncRebaselineResult.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'jobUid',
    'head',
    'accepted',
    'coverage',
  };
}
