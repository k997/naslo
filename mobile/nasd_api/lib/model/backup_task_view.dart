//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class BackupTaskView {
  /// Returns a new [BackupTaskView] instance.
  BackupTaskView({
    required this.uid,
    required this.name,
    required this.source_,
    required this.target,
    required this.schedule,
    required this.retention,
    required this.enabled,
    this.lastScheduledSlot,
    this.appSource,
    required this.createdAt,
    required this.updatedAt,
  });

  String uid;

  String name;

  /// 绝对路径
  String source_;

  String target;

  /// 任务行 ScheduleJSON 逐字(canonical 单行 JSON)
  String schedule;

  /// RetentionJSON 逐字
  String retention;

  bool enabled;

  /// 8 位 UTC 日期 slot 词;\"\" = 从未消费,省略
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? lastScheduledSlot;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  BackupTaskAppSource? appSource;

  String createdAt;

  String updatedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is BackupTaskView &&
    other.uid == uid &&
    other.name == name &&
    other.source_ == source_ &&
    other.target == target &&
    other.schedule == schedule &&
    other.retention == retention &&
    other.enabled == enabled &&
    other.lastScheduledSlot == lastScheduledSlot &&
    other.appSource == appSource &&
    other.createdAt == createdAt &&
    other.updatedAt == updatedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (name.hashCode) +
    (source_.hashCode) +
    (target.hashCode) +
    (schedule.hashCode) +
    (retention.hashCode) +
    (enabled.hashCode) +
    (lastScheduledSlot == null ? 0 : lastScheduledSlot!.hashCode) +
    (appSource == null ? 0 : appSource!.hashCode) +
    (createdAt.hashCode) +
    (updatedAt.hashCode);

  @override
  String toString() => 'BackupTaskView[uid=$uid, name=$name, source_=$source_, target=$target, schedule=$schedule, retention=$retention, enabled=$enabled, lastScheduledSlot=$lastScheduledSlot, appSource=$appSource, createdAt=$createdAt, updatedAt=$updatedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'name'] = this.name;
      json[r'source'] = this.source_;
      json[r'target'] = this.target;
      json[r'schedule'] = this.schedule;
      json[r'retention'] = this.retention;
      json[r'enabled'] = this.enabled;
    if (this.lastScheduledSlot != null) {
      json[r'lastScheduledSlot'] = this.lastScheduledSlot;
    } else {
      json[r'lastScheduledSlot'] = null;
    }
    if (this.appSource != null) {
      json[r'appSource'] = this.appSource;
    } else {
      json[r'appSource'] = null;
    }
      json[r'createdAt'] = this.createdAt;
      json[r'updatedAt'] = this.updatedAt;
    return json;
  }

  /// Returns a new [BackupTaskView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static BackupTaskView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "BackupTaskView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "BackupTaskView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "BackupTaskView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "BackupTaskView[name]" has a null value in JSON.');
        assert(json.containsKey(r'source'), 'Required key "BackupTaskView[source]" is missing from JSON.');
        assert(json[r'source'] != null, 'Required key "BackupTaskView[source]" has a null value in JSON.');
        assert(json.containsKey(r'target'), 'Required key "BackupTaskView[target]" is missing from JSON.');
        assert(json[r'target'] != null, 'Required key "BackupTaskView[target]" has a null value in JSON.');
        assert(json.containsKey(r'schedule'), 'Required key "BackupTaskView[schedule]" is missing from JSON.');
        assert(json[r'schedule'] != null, 'Required key "BackupTaskView[schedule]" has a null value in JSON.');
        assert(json.containsKey(r'retention'), 'Required key "BackupTaskView[retention]" is missing from JSON.');
        assert(json[r'retention'] != null, 'Required key "BackupTaskView[retention]" has a null value in JSON.');
        assert(json.containsKey(r'enabled'), 'Required key "BackupTaskView[enabled]" is missing from JSON.');
        assert(json[r'enabled'] != null, 'Required key "BackupTaskView[enabled]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "BackupTaskView[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "BackupTaskView[createdAt]" has a null value in JSON.');
        assert(json.containsKey(r'updatedAt'), 'Required key "BackupTaskView[updatedAt]" is missing from JSON.');
        assert(json[r'updatedAt'] != null, 'Required key "BackupTaskView[updatedAt]" has a null value in JSON.');
        return true;
      }());

      return BackupTaskView(
        uid: mapValueOfType<String>(json, r'uid')!,
        name: mapValueOfType<String>(json, r'name')!,
        source_: mapValueOfType<String>(json, r'source')!,
        target: mapValueOfType<String>(json, r'target')!,
        schedule: mapValueOfType<String>(json, r'schedule')!,
        retention: mapValueOfType<String>(json, r'retention')!,
        enabled: mapValueOfType<bool>(json, r'enabled')!,
        lastScheduledSlot: mapValueOfType<String>(json, r'lastScheduledSlot'),
        appSource: BackupTaskAppSource.fromJson(json[r'appSource']),
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
        updatedAt: mapValueOfType<String>(json, r'updatedAt')!,
      );
    }
    return null;
  }

  static List<BackupTaskView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <BackupTaskView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = BackupTaskView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, BackupTaskView> mapFromJson(dynamic json) {
    final map = <String, BackupTaskView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = BackupTaskView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of BackupTaskView-objects as value to a dart map
  static Map<String, List<BackupTaskView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<BackupTaskView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = BackupTaskView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'name',
    'source',
    'target',
    'schedule',
    'retention',
    'enabled',
    'createdAt',
    'updatedAt',
  };
}
