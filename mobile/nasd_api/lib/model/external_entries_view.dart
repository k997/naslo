//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ExternalEntriesView {
  /// Returns a new [ExternalEntriesView] instance.
  ExternalEntriesView({
    required this.repoUid,
    required this.snapshotId,
    required this.path,
    this.entries = const [],
    required this.skipped,
  });

  String repoUid;

  String snapshotId;

  String path;

  List<ExternalEntryView> entries;

  /// 本目录不投影的特殊节点计数(不静默消失)
  int skipped;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ExternalEntriesView &&
    other.repoUid == repoUid &&
    other.snapshotId == snapshotId &&
    other.path == path &&
    _deepEquality.equals(other.entries, entries) &&
    other.skipped == skipped;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (repoUid.hashCode) +
    (snapshotId.hashCode) +
    (path.hashCode) +
    (entries.hashCode) +
    (skipped.hashCode);

  @override
  String toString() => 'ExternalEntriesView[repoUid=$repoUid, snapshotId=$snapshotId, path=$path, entries=$entries, skipped=$skipped]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'repoUid'] = this.repoUid;
      json[r'snapshotId'] = this.snapshotId;
      json[r'path'] = this.path;
      json[r'entries'] = this.entries;
      json[r'skipped'] = this.skipped;
    return json;
  }

  /// Returns a new [ExternalEntriesView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ExternalEntriesView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'repoUid'), 'Required key "ExternalEntriesView[repoUid]" is missing from JSON.');
        assert(json[r'repoUid'] != null, 'Required key "ExternalEntriesView[repoUid]" has a null value in JSON.');
        assert(json.containsKey(r'snapshotId'), 'Required key "ExternalEntriesView[snapshotId]" is missing from JSON.');
        assert(json[r'snapshotId'] != null, 'Required key "ExternalEntriesView[snapshotId]" has a null value in JSON.');
        assert(json.containsKey(r'path'), 'Required key "ExternalEntriesView[path]" is missing from JSON.');
        assert(json[r'path'] != null, 'Required key "ExternalEntriesView[path]" has a null value in JSON.');
        assert(json.containsKey(r'entries'), 'Required key "ExternalEntriesView[entries]" is missing from JSON.');
        assert(json[r'entries'] != null, 'Required key "ExternalEntriesView[entries]" has a null value in JSON.');
        assert(json.containsKey(r'skipped'), 'Required key "ExternalEntriesView[skipped]" is missing from JSON.');
        assert(json[r'skipped'] != null, 'Required key "ExternalEntriesView[skipped]" has a null value in JSON.');
        return true;
      }());

      return ExternalEntriesView(
        repoUid: mapValueOfType<String>(json, r'repoUid')!,
        snapshotId: mapValueOfType<String>(json, r'snapshotId')!,
        path: mapValueOfType<String>(json, r'path')!,
        entries: ExternalEntryView.listFromJson(json[r'entries']),
        skipped: mapValueOfType<int>(json, r'skipped')!,
      );
    }
    return null;
  }

  static List<ExternalEntriesView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ExternalEntriesView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ExternalEntriesView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ExternalEntriesView> mapFromJson(dynamic json) {
    final map = <String, ExternalEntriesView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ExternalEntriesView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ExternalEntriesView-objects as value to a dart map
  static Map<String, List<ExternalEntriesView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ExternalEntriesView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ExternalEntriesView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'repoUid',
    'snapshotId',
    'path',
    'entries',
    'skipped',
  };
}
