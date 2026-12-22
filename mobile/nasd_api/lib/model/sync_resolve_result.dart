//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SyncResolveResult {
  /// Returns a new [SyncResolveResult] instance.
  SyncResolveResult({
    required this.jobUid,
    this.applied = const [],
  });

  String jobUid;

  List<SyncResolvedConflict> applied;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SyncResolveResult &&
    other.jobUid == jobUid &&
    _deepEquality.equals(other.applied, applied);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (jobUid.hashCode) +
    (applied.hashCode);

  @override
  String toString() => 'SyncResolveResult[jobUid=$jobUid, applied=$applied]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'jobUid'] = this.jobUid;
      json[r'applied'] = this.applied;
    return json;
  }

  /// Returns a new [SyncResolveResult] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SyncResolveResult? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'jobUid'), 'Required key "SyncResolveResult[jobUid]" is missing from JSON.');
        assert(json[r'jobUid'] != null, 'Required key "SyncResolveResult[jobUid]" has a null value in JSON.');
        assert(json.containsKey(r'applied'), 'Required key "SyncResolveResult[applied]" is missing from JSON.');
        assert(json[r'applied'] != null, 'Required key "SyncResolveResult[applied]" has a null value in JSON.');
        return true;
      }());

      return SyncResolveResult(
        jobUid: mapValueOfType<String>(json, r'jobUid')!,
        applied: SyncResolvedConflict.listFromJson(json[r'applied']),
      );
    }
    return null;
  }

  static List<SyncResolveResult> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncResolveResult>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncResolveResult.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SyncResolveResult> mapFromJson(dynamic json) {
    final map = <String, SyncResolveResult>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SyncResolveResult.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SyncResolveResult-objects as value to a dart map
  static Map<String, List<SyncResolveResult>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SyncResolveResult>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SyncResolveResult.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'jobUid',
    'applied',
  };
}
