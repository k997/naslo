//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SyncOverviewView {
  /// Returns a new [SyncOverviewView] instance.
  SyncOverviewView({
    required this.status,
    this.jobs = const [],
  });

  ProtectionPartitionView status;

  /// 全域问法全列;folder 问法只携带覆盖该 folder 的任务
  List<SyncJobFactView> jobs;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SyncOverviewView &&
    other.status == status &&
    _deepEquality.equals(other.jobs, jobs);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (status.hashCode) +
    (jobs.hashCode);

  @override
  String toString() => 'SyncOverviewView[status=$status, jobs=$jobs]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'status'] = this.status;
      json[r'jobs'] = this.jobs;
    return json;
  }

  /// Returns a new [SyncOverviewView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SyncOverviewView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'status'), 'Required key "SyncOverviewView[status]" is missing from JSON.');
        assert(json[r'status'] != null, 'Required key "SyncOverviewView[status]" has a null value in JSON.');
        assert(json.containsKey(r'jobs'), 'Required key "SyncOverviewView[jobs]" is missing from JSON.');
        assert(json[r'jobs'] != null, 'Required key "SyncOverviewView[jobs]" has a null value in JSON.');
        return true;
      }());

      return SyncOverviewView(
        status: ProtectionPartitionView.fromJson(json[r'status'])!,
        jobs: SyncJobFactView.listFromJson(json[r'jobs']),
      );
    }
    return null;
  }

  static List<SyncOverviewView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncOverviewView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncOverviewView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SyncOverviewView> mapFromJson(dynamic json) {
    final map = <String, SyncOverviewView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SyncOverviewView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SyncOverviewView-objects as value to a dart map
  static Map<String, List<SyncOverviewView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SyncOverviewView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SyncOverviewView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'status',
    'jobs',
  };
}
