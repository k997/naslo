//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ExternalSnapshotView {
  /// Returns a new [ExternalSnapshotView] instance.
  ExternalSnapshotView({
    required this.id,
    required this.shortId,
    required this.time,
    this.paths = const [],
    this.tags = const [],
    this.hostname,
    this.username,
  });

  String id;

  String shortId;

  String time;

  List<String> paths;

  List<String> tags;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? hostname;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? username;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ExternalSnapshotView &&
    other.id == id &&
    other.shortId == shortId &&
    other.time == time &&
    _deepEquality.equals(other.paths, paths) &&
    _deepEquality.equals(other.tags, tags) &&
    other.hostname == hostname &&
    other.username == username;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (id.hashCode) +
    (shortId.hashCode) +
    (time.hashCode) +
    (paths.hashCode) +
    (tags.hashCode) +
    (hostname == null ? 0 : hostname!.hashCode) +
    (username == null ? 0 : username!.hashCode);

  @override
  String toString() => 'ExternalSnapshotView[id=$id, shortId=$shortId, time=$time, paths=$paths, tags=$tags, hostname=$hostname, username=$username]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'id'] = this.id;
      json[r'shortId'] = this.shortId;
      json[r'time'] = this.time;
      json[r'paths'] = this.paths;
      json[r'tags'] = this.tags;
    if (this.hostname != null) {
      json[r'hostname'] = this.hostname;
    } else {
      json[r'hostname'] = null;
    }
    if (this.username != null) {
      json[r'username'] = this.username;
    } else {
      json[r'username'] = null;
    }
    return json;
  }

  /// Returns a new [ExternalSnapshotView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ExternalSnapshotView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'id'), 'Required key "ExternalSnapshotView[id]" is missing from JSON.');
        assert(json[r'id'] != null, 'Required key "ExternalSnapshotView[id]" has a null value in JSON.');
        assert(json.containsKey(r'shortId'), 'Required key "ExternalSnapshotView[shortId]" is missing from JSON.');
        assert(json[r'shortId'] != null, 'Required key "ExternalSnapshotView[shortId]" has a null value in JSON.');
        assert(json.containsKey(r'time'), 'Required key "ExternalSnapshotView[time]" is missing from JSON.');
        assert(json[r'time'] != null, 'Required key "ExternalSnapshotView[time]" has a null value in JSON.');
        return true;
      }());

      return ExternalSnapshotView(
        id: mapValueOfType<String>(json, r'id')!,
        shortId: mapValueOfType<String>(json, r'shortId')!,
        time: mapValueOfType<String>(json, r'time')!,
        paths: json[r'paths'] is Iterable
            ? (json[r'paths'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        tags: json[r'tags'] is Iterable
            ? (json[r'tags'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        hostname: mapValueOfType<String>(json, r'hostname'),
        username: mapValueOfType<String>(json, r'username'),
      );
    }
    return null;
  }

  static List<ExternalSnapshotView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ExternalSnapshotView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ExternalSnapshotView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ExternalSnapshotView> mapFromJson(dynamic json) {
    final map = <String, ExternalSnapshotView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ExternalSnapshotView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ExternalSnapshotView-objects as value to a dart map
  static Map<String, List<ExternalSnapshotView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ExternalSnapshotView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ExternalSnapshotView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'id',
    'shortId',
    'time',
  };
}
