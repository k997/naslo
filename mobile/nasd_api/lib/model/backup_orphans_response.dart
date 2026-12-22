//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class BackupOrphansResponse {
  /// Returns a new [BackupOrphansResponse] instance.
  BackupOrphansResponse({
    required this.taskUid,
    this.orphans = const [],
    required this.openCount,
  });

  String taskUid;

  List<BackupOrphanView> orphans;

  /// OPEN 行数(活泄漏计数;孤儿回收动词见 /orphans/reclaim)
  int openCount;

  @override
  bool operator ==(Object other) => identical(this, other) || other is BackupOrphansResponse &&
    other.taskUid == taskUid &&
    _deepEquality.equals(other.orphans, orphans) &&
    other.openCount == openCount;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (taskUid.hashCode) +
    (orphans.hashCode) +
    (openCount.hashCode);

  @override
  String toString() => 'BackupOrphansResponse[taskUid=$taskUid, orphans=$orphans, openCount=$openCount]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'taskUid'] = this.taskUid;
      json[r'orphans'] = this.orphans;
      json[r'openCount'] = this.openCount;
    return json;
  }

  /// Returns a new [BackupOrphansResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static BackupOrphansResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'taskUid'), 'Required key "BackupOrphansResponse[taskUid]" is missing from JSON.');
        assert(json[r'taskUid'] != null, 'Required key "BackupOrphansResponse[taskUid]" has a null value in JSON.');
        assert(json.containsKey(r'orphans'), 'Required key "BackupOrphansResponse[orphans]" is missing from JSON.');
        assert(json[r'orphans'] != null, 'Required key "BackupOrphansResponse[orphans]" has a null value in JSON.');
        assert(json.containsKey(r'openCount'), 'Required key "BackupOrphansResponse[openCount]" is missing from JSON.');
        assert(json[r'openCount'] != null, 'Required key "BackupOrphansResponse[openCount]" has a null value in JSON.');
        return true;
      }());

      return BackupOrphansResponse(
        taskUid: mapValueOfType<String>(json, r'taskUid')!,
        orphans: BackupOrphanView.listFromJson(json[r'orphans']),
        openCount: mapValueOfType<int>(json, r'openCount')!,
      );
    }
    return null;
  }

  static List<BackupOrphansResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <BackupOrphansResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = BackupOrphansResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, BackupOrphansResponse> mapFromJson(dynamic json) {
    final map = <String, BackupOrphansResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = BackupOrphansResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of BackupOrphansResponse-objects as value to a dart map
  static Map<String, List<BackupOrphansResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<BackupOrphansResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = BackupOrphansResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'taskUid',
    'orphans',
    'openCount',
  };
}
