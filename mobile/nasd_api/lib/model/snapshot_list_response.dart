//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SnapshotListResponse {
  /// Returns a new [SnapshotListResponse] instance.
  SnapshotListResponse({
    required this.spaceUid,
    this.snapshots = const [],
  });

  String spaceUid;

  List<SnapshotEntryView> snapshots;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SnapshotListResponse &&
    other.spaceUid == spaceUid &&
    _deepEquality.equals(other.snapshots, snapshots);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (spaceUid.hashCode) +
    (snapshots.hashCode);

  @override
  String toString() => 'SnapshotListResponse[spaceUid=$spaceUid, snapshots=$snapshots]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'spaceUid'] = this.spaceUid;
      json[r'snapshots'] = this.snapshots;
    return json;
  }

  /// Returns a new [SnapshotListResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SnapshotListResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'spaceUid'), 'Required key "SnapshotListResponse[spaceUid]" is missing from JSON.');
        assert(json[r'spaceUid'] != null, 'Required key "SnapshotListResponse[spaceUid]" has a null value in JSON.');
        assert(json.containsKey(r'snapshots'), 'Required key "SnapshotListResponse[snapshots]" is missing from JSON.');
        assert(json[r'snapshots'] != null, 'Required key "SnapshotListResponse[snapshots]" has a null value in JSON.');
        return true;
      }());

      return SnapshotListResponse(
        spaceUid: mapValueOfType<String>(json, r'spaceUid')!,
        snapshots: SnapshotEntryView.listFromJson(json[r'snapshots']),
      );
    }
    return null;
  }

  static List<SnapshotListResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SnapshotListResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SnapshotListResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SnapshotListResponse> mapFromJson(dynamic json) {
    final map = <String, SnapshotListResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SnapshotListResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SnapshotListResponse-objects as value to a dart map
  static Map<String, List<SnapshotListResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SnapshotListResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SnapshotListResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'spaceUid',
    'snapshots',
  };
}
