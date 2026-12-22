//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ExternalSnapshotListResponse {
  /// Returns a new [ExternalSnapshotListResponse] instance.
  ExternalSnapshotListResponse({
    required this.repoUid,
    this.snapshots = const [],
  });

  String repoUid;

  List<ExternalSnapshotView> snapshots;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ExternalSnapshotListResponse &&
    other.repoUid == repoUid &&
    _deepEquality.equals(other.snapshots, snapshots);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (repoUid.hashCode) +
    (snapshots.hashCode);

  @override
  String toString() => 'ExternalSnapshotListResponse[repoUid=$repoUid, snapshots=$snapshots]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'repoUid'] = this.repoUid;
      json[r'snapshots'] = this.snapshots;
    return json;
  }

  /// Returns a new [ExternalSnapshotListResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ExternalSnapshotListResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'repoUid'), 'Required key "ExternalSnapshotListResponse[repoUid]" is missing from JSON.');
        assert(json[r'repoUid'] != null, 'Required key "ExternalSnapshotListResponse[repoUid]" has a null value in JSON.');
        assert(json.containsKey(r'snapshots'), 'Required key "ExternalSnapshotListResponse[snapshots]" is missing from JSON.');
        assert(json[r'snapshots'] != null, 'Required key "ExternalSnapshotListResponse[snapshots]" has a null value in JSON.');
        return true;
      }());

      return ExternalSnapshotListResponse(
        repoUid: mapValueOfType<String>(json, r'repoUid')!,
        snapshots: ExternalSnapshotView.listFromJson(json[r'snapshots']),
      );
    }
    return null;
  }

  static List<ExternalSnapshotListResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ExternalSnapshotListResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ExternalSnapshotListResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ExternalSnapshotListResponse> mapFromJson(dynamic json) {
    final map = <String, ExternalSnapshotListResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ExternalSnapshotListResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ExternalSnapshotListResponse-objects as value to a dart map
  static Map<String, List<ExternalSnapshotListResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ExternalSnapshotListResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ExternalSnapshotListResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'repoUid',
    'snapshots',
  };
}
