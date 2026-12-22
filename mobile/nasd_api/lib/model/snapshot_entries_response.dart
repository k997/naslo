//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SnapshotEntriesResponse {
  /// Returns a new [SnapshotEntriesResponse] instance.
  SnapshotEntriesResponse({
    required this.spaceUid,
    required this.snapshotName,
    required this.path,
    this.entries = const [],
  });

  String spaceUid;

  String snapshotName;

  String path;

  List<SnapshotNodeView> entries;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SnapshotEntriesResponse &&
    other.spaceUid == spaceUid &&
    other.snapshotName == snapshotName &&
    other.path == path &&
    _deepEquality.equals(other.entries, entries);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (spaceUid.hashCode) +
    (snapshotName.hashCode) +
    (path.hashCode) +
    (entries.hashCode);

  @override
  String toString() => 'SnapshotEntriesResponse[spaceUid=$spaceUid, snapshotName=$snapshotName, path=$path, entries=$entries]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'spaceUid'] = this.spaceUid;
      json[r'snapshotName'] = this.snapshotName;
      json[r'path'] = this.path;
      json[r'entries'] = this.entries;
    return json;
  }

  /// Returns a new [SnapshotEntriesResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SnapshotEntriesResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'spaceUid'), 'Required key "SnapshotEntriesResponse[spaceUid]" is missing from JSON.');
        assert(json[r'spaceUid'] != null, 'Required key "SnapshotEntriesResponse[spaceUid]" has a null value in JSON.');
        assert(json.containsKey(r'snapshotName'), 'Required key "SnapshotEntriesResponse[snapshotName]" is missing from JSON.');
        assert(json[r'snapshotName'] != null, 'Required key "SnapshotEntriesResponse[snapshotName]" has a null value in JSON.');
        assert(json.containsKey(r'path'), 'Required key "SnapshotEntriesResponse[path]" is missing from JSON.');
        assert(json[r'path'] != null, 'Required key "SnapshotEntriesResponse[path]" has a null value in JSON.');
        assert(json.containsKey(r'entries'), 'Required key "SnapshotEntriesResponse[entries]" is missing from JSON.');
        assert(json[r'entries'] != null, 'Required key "SnapshotEntriesResponse[entries]" has a null value in JSON.');
        return true;
      }());

      return SnapshotEntriesResponse(
        spaceUid: mapValueOfType<String>(json, r'spaceUid')!,
        snapshotName: mapValueOfType<String>(json, r'snapshotName')!,
        path: mapValueOfType<String>(json, r'path')!,
        entries: SnapshotNodeView.listFromJson(json[r'entries']),
      );
    }
    return null;
  }

  static List<SnapshotEntriesResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SnapshotEntriesResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SnapshotEntriesResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SnapshotEntriesResponse> mapFromJson(dynamic json) {
    final map = <String, SnapshotEntriesResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SnapshotEntriesResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SnapshotEntriesResponse-objects as value to a dart map
  static Map<String, List<SnapshotEntriesResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SnapshotEntriesResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SnapshotEntriesResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'spaceUid',
    'snapshotName',
    'path',
    'entries',
  };
}
