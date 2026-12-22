//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SyncConflictsResponse {
  /// Returns a new [SyncConflictsResponse] instance.
  SyncConflictsResponse({
    required this.jobUid,
    this.conflicts = const [],
  });

  String jobUid;

  List<SyncConflictView> conflicts;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SyncConflictsResponse &&
    other.jobUid == jobUid &&
    _deepEquality.equals(other.conflicts, conflicts);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (jobUid.hashCode) +
    (conflicts.hashCode);

  @override
  String toString() => 'SyncConflictsResponse[jobUid=$jobUid, conflicts=$conflicts]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'jobUid'] = this.jobUid;
      json[r'conflicts'] = this.conflicts;
    return json;
  }

  /// Returns a new [SyncConflictsResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SyncConflictsResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'jobUid'), 'Required key "SyncConflictsResponse[jobUid]" is missing from JSON.');
        assert(json[r'jobUid'] != null, 'Required key "SyncConflictsResponse[jobUid]" has a null value in JSON.');
        assert(json.containsKey(r'conflicts'), 'Required key "SyncConflictsResponse[conflicts]" is missing from JSON.');
        assert(json[r'conflicts'] != null, 'Required key "SyncConflictsResponse[conflicts]" has a null value in JSON.');
        return true;
      }());

      return SyncConflictsResponse(
        jobUid: mapValueOfType<String>(json, r'jobUid')!,
        conflicts: SyncConflictView.listFromJson(json[r'conflicts']),
      );
    }
    return null;
  }

  static List<SyncConflictsResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncConflictsResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncConflictsResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SyncConflictsResponse> mapFromJson(dynamic json) {
    final map = <String, SyncConflictsResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SyncConflictsResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SyncConflictsResponse-objects as value to a dart map
  static Map<String, List<SyncConflictsResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SyncConflictsResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SyncConflictsResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'jobUid',
    'conflicts',
  };
}
