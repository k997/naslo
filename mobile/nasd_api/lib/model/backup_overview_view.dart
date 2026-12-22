//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class BackupOverviewView {
  /// Returns a new [BackupOverviewView] instance.
  BackupOverviewView({
    required this.status,
    this.lastActivity,
    this.tasks = const [],
  });

  ProtectionPartitionView status;

  /// 任务集内最新接受点的捕获时刻;从未运行时省略
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? lastActivity;

  /// 全域问法全列;folder 问法只携带关联任务(缺席词说明哪个集合为空)
  List<BackupTaskFactView> tasks;

  @override
  bool operator ==(Object other) => identical(this, other) || other is BackupOverviewView &&
    other.status == status &&
    other.lastActivity == lastActivity &&
    _deepEquality.equals(other.tasks, tasks);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (status.hashCode) +
    (lastActivity == null ? 0 : lastActivity!.hashCode) +
    (tasks.hashCode);

  @override
  String toString() => 'BackupOverviewView[status=$status, lastActivity=$lastActivity, tasks=$tasks]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'status'] = this.status;
    if (this.lastActivity != null) {
      json[r'lastActivity'] = this.lastActivity;
    } else {
      json[r'lastActivity'] = null;
    }
      json[r'tasks'] = this.tasks;
    return json;
  }

  /// Returns a new [BackupOverviewView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static BackupOverviewView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'status'), 'Required key "BackupOverviewView[status]" is missing from JSON.');
        assert(json[r'status'] != null, 'Required key "BackupOverviewView[status]" has a null value in JSON.');
        assert(json.containsKey(r'tasks'), 'Required key "BackupOverviewView[tasks]" is missing from JSON.');
        assert(json[r'tasks'] != null, 'Required key "BackupOverviewView[tasks]" has a null value in JSON.');
        return true;
      }());

      return BackupOverviewView(
        status: ProtectionPartitionView.fromJson(json[r'status'])!,
        lastActivity: mapValueOfType<String>(json, r'lastActivity'),
        tasks: BackupTaskFactView.listFromJson(json[r'tasks']),
      );
    }
    return null;
  }

  static List<BackupOverviewView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <BackupOverviewView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = BackupOverviewView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, BackupOverviewView> mapFromJson(dynamic json) {
    final map = <String, BackupOverviewView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = BackupOverviewView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of BackupOverviewView-objects as value to a dart map
  static Map<String, List<BackupOverviewView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<BackupOverviewView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = BackupOverviewView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'status',
    'tasks',
  };
}
