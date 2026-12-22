//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SyncJobSummary {
  /// Returns a new [SyncJobSummary] instance.
  SyncJobSummary({
    required this.uid,
    required this.source_,
    required this.destination,
    required this.direction,
    required this.conflictPolicy,
    required this.deletePolicy,
    required this.filterRevision,
    this.dailyAtUtc,
    this.lastScheduledSlot,
    this.activeRunState,
    required this.openConflicts,
    required this.paused,
    required this.createdAt,
    required this.updatedAt,
  });

  String uid;

  SyncEndpointRef source_;

  SyncEndpointRef destination;

  String direction;

  String conflictPolicy;

  String deletePolicy;

  int filterRevision;

  /// 空串 = 手动任务,省略
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? dailyAtUtc;

  /// 8 位 UTC 日期 slot 词;从未消费省略
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? lastScheduledSlot;

  /// §9 在途词汇;无在途 run 省略
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? activeRunState;

  /// OPEN 冲突行数;0 = 无未决(恒在场)
  int openConflicts;

  /// 调度暂停位(naslo-y6b1):true = 自动调度已暂停,手动运行仍可用
  bool paused;

  String createdAt;

  String updatedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SyncJobSummary &&
    other.uid == uid &&
    other.source_ == source_ &&
    other.destination == destination &&
    other.direction == direction &&
    other.conflictPolicy == conflictPolicy &&
    other.deletePolicy == deletePolicy &&
    other.filterRevision == filterRevision &&
    other.dailyAtUtc == dailyAtUtc &&
    other.lastScheduledSlot == lastScheduledSlot &&
    other.activeRunState == activeRunState &&
    other.openConflicts == openConflicts &&
    other.paused == paused &&
    other.createdAt == createdAt &&
    other.updatedAt == updatedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (source_.hashCode) +
    (destination.hashCode) +
    (direction.hashCode) +
    (conflictPolicy.hashCode) +
    (deletePolicy.hashCode) +
    (filterRevision.hashCode) +
    (dailyAtUtc == null ? 0 : dailyAtUtc!.hashCode) +
    (lastScheduledSlot == null ? 0 : lastScheduledSlot!.hashCode) +
    (activeRunState == null ? 0 : activeRunState!.hashCode) +
    (openConflicts.hashCode) +
    (paused.hashCode) +
    (createdAt.hashCode) +
    (updatedAt.hashCode);

  @override
  String toString() => 'SyncJobSummary[uid=$uid, source_=$source_, destination=$destination, direction=$direction, conflictPolicy=$conflictPolicy, deletePolicy=$deletePolicy, filterRevision=$filterRevision, dailyAtUtc=$dailyAtUtc, lastScheduledSlot=$lastScheduledSlot, activeRunState=$activeRunState, openConflicts=$openConflicts, paused=$paused, createdAt=$createdAt, updatedAt=$updatedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'source'] = this.source_;
      json[r'destination'] = this.destination;
      json[r'direction'] = this.direction;
      json[r'conflictPolicy'] = this.conflictPolicy;
      json[r'deletePolicy'] = this.deletePolicy;
      json[r'filterRevision'] = this.filterRevision;
    if (this.dailyAtUtc != null) {
      json[r'dailyAtUtc'] = this.dailyAtUtc;
    } else {
      json[r'dailyAtUtc'] = null;
    }
    if (this.lastScheduledSlot != null) {
      json[r'lastScheduledSlot'] = this.lastScheduledSlot;
    } else {
      json[r'lastScheduledSlot'] = null;
    }
    if (this.activeRunState != null) {
      json[r'activeRunState'] = this.activeRunState;
    } else {
      json[r'activeRunState'] = null;
    }
      json[r'openConflicts'] = this.openConflicts;
      json[r'paused'] = this.paused;
      json[r'createdAt'] = this.createdAt;
      json[r'updatedAt'] = this.updatedAt;
    return json;
  }

  /// Returns a new [SyncJobSummary] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SyncJobSummary? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "SyncJobSummary[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "SyncJobSummary[uid]" has a null value in JSON.');
        assert(json.containsKey(r'source'), 'Required key "SyncJobSummary[source]" is missing from JSON.');
        assert(json[r'source'] != null, 'Required key "SyncJobSummary[source]" has a null value in JSON.');
        assert(json.containsKey(r'destination'), 'Required key "SyncJobSummary[destination]" is missing from JSON.');
        assert(json[r'destination'] != null, 'Required key "SyncJobSummary[destination]" has a null value in JSON.');
        assert(json.containsKey(r'direction'), 'Required key "SyncJobSummary[direction]" is missing from JSON.');
        assert(json[r'direction'] != null, 'Required key "SyncJobSummary[direction]" has a null value in JSON.');
        assert(json.containsKey(r'conflictPolicy'), 'Required key "SyncJobSummary[conflictPolicy]" is missing from JSON.');
        assert(json[r'conflictPolicy'] != null, 'Required key "SyncJobSummary[conflictPolicy]" has a null value in JSON.');
        assert(json.containsKey(r'deletePolicy'), 'Required key "SyncJobSummary[deletePolicy]" is missing from JSON.');
        assert(json[r'deletePolicy'] != null, 'Required key "SyncJobSummary[deletePolicy]" has a null value in JSON.');
        assert(json.containsKey(r'filterRevision'), 'Required key "SyncJobSummary[filterRevision]" is missing from JSON.');
        assert(json[r'filterRevision'] != null, 'Required key "SyncJobSummary[filterRevision]" has a null value in JSON.');
        assert(json.containsKey(r'openConflicts'), 'Required key "SyncJobSummary[openConflicts]" is missing from JSON.');
        assert(json[r'openConflicts'] != null, 'Required key "SyncJobSummary[openConflicts]" has a null value in JSON.');
        assert(json.containsKey(r'paused'), 'Required key "SyncJobSummary[paused]" is missing from JSON.');
        assert(json[r'paused'] != null, 'Required key "SyncJobSummary[paused]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "SyncJobSummary[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "SyncJobSummary[createdAt]" has a null value in JSON.');
        assert(json.containsKey(r'updatedAt'), 'Required key "SyncJobSummary[updatedAt]" is missing from JSON.');
        assert(json[r'updatedAt'] != null, 'Required key "SyncJobSummary[updatedAt]" has a null value in JSON.');
        return true;
      }());

      return SyncJobSummary(
        uid: mapValueOfType<String>(json, r'uid')!,
        source_: SyncEndpointRef.fromJson(json[r'source'])!,
        destination: SyncEndpointRef.fromJson(json[r'destination'])!,
        direction: mapValueOfType<String>(json, r'direction')!,
        conflictPolicy: mapValueOfType<String>(json, r'conflictPolicy')!,
        deletePolicy: mapValueOfType<String>(json, r'deletePolicy')!,
        filterRevision: mapValueOfType<int>(json, r'filterRevision')!,
        dailyAtUtc: mapValueOfType<String>(json, r'dailyAtUtc'),
        lastScheduledSlot: mapValueOfType<String>(json, r'lastScheduledSlot'),
        activeRunState: mapValueOfType<String>(json, r'activeRunState'),
        openConflicts: mapValueOfType<int>(json, r'openConflicts')!,
        paused: mapValueOfType<bool>(json, r'paused')!,
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
        updatedAt: mapValueOfType<String>(json, r'updatedAt')!,
      );
    }
    return null;
  }

  static List<SyncJobSummary> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncJobSummary>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncJobSummary.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SyncJobSummary> mapFromJson(dynamic json) {
    final map = <String, SyncJobSummary>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SyncJobSummary.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SyncJobSummary-objects as value to a dart map
  static Map<String, List<SyncJobSummary>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SyncJobSummary>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SyncJobSummary.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'source',
    'destination',
    'direction',
    'conflictPolicy',
    'deletePolicy',
    'filterRevision',
    'openConflicts',
    'paused',
    'createdAt',
    'updatedAt',
  };
}
