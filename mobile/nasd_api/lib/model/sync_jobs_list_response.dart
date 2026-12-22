//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SyncJobsListResponse {
  /// Returns a new [SyncJobsListResponse] instance.
  SyncJobsListResponse({
    this.jobs = const [],
    this.nextCursor,
    required this.complete,
  });

  List<SyncJobSummary> jobs;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? nextCursor;

  bool complete;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SyncJobsListResponse &&
    _deepEquality.equals(other.jobs, jobs) &&
    other.nextCursor == nextCursor &&
    other.complete == complete;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (jobs.hashCode) +
    (nextCursor == null ? 0 : nextCursor!.hashCode) +
    (complete.hashCode);

  @override
  String toString() => 'SyncJobsListResponse[jobs=$jobs, nextCursor=$nextCursor, complete=$complete]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'jobs'] = this.jobs;
    if (this.nextCursor != null) {
      json[r'nextCursor'] = this.nextCursor;
    } else {
      json[r'nextCursor'] = null;
    }
      json[r'complete'] = this.complete;
    return json;
  }

  /// Returns a new [SyncJobsListResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SyncJobsListResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'jobs'), 'Required key "SyncJobsListResponse[jobs]" is missing from JSON.');
        assert(json[r'jobs'] != null, 'Required key "SyncJobsListResponse[jobs]" has a null value in JSON.');
        assert(json.containsKey(r'complete'), 'Required key "SyncJobsListResponse[complete]" is missing from JSON.');
        assert(json[r'complete'] != null, 'Required key "SyncJobsListResponse[complete]" has a null value in JSON.');
        return true;
      }());

      return SyncJobsListResponse(
        jobs: SyncJobSummary.listFromJson(json[r'jobs']),
        nextCursor: mapValueOfType<String>(json, r'nextCursor'),
        complete: mapValueOfType<bool>(json, r'complete')!,
      );
    }
    return null;
  }

  static List<SyncJobsListResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncJobsListResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncJobsListResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SyncJobsListResponse> mapFromJson(dynamic json) {
    final map = <String, SyncJobsListResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SyncJobsListResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SyncJobsListResponse-objects as value to a dart map
  static Map<String, List<SyncJobsListResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SyncJobsListResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SyncJobsListResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'jobs',
    'complete',
  };
}
