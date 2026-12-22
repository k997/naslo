//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SyncJobView {
  /// Returns a new [SyncJobView] instance.
  SyncJobView({
    required this.uid,
    required this.source_,
    required this.destination,
    required this.direction,
    required this.conflictPolicy,
    required this.deletePolicy,
    required this.filterRevision,
  });

  String uid;

  SyncEndpointRef source_;

  SyncEndpointRef destination;

  String direction;

  String conflictPolicy;

  String deletePolicy;

  int filterRevision;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SyncJobView &&
    other.uid == uid &&
    other.source_ == source_ &&
    other.destination == destination &&
    other.direction == direction &&
    other.conflictPolicy == conflictPolicy &&
    other.deletePolicy == deletePolicy &&
    other.filterRevision == filterRevision;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (source_.hashCode) +
    (destination.hashCode) +
    (direction.hashCode) +
    (conflictPolicy.hashCode) +
    (deletePolicy.hashCode) +
    (filterRevision.hashCode);

  @override
  String toString() => 'SyncJobView[uid=$uid, source_=$source_, destination=$destination, direction=$direction, conflictPolicy=$conflictPolicy, deletePolicy=$deletePolicy, filterRevision=$filterRevision]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'source'] = this.source_;
      json[r'destination'] = this.destination;
      json[r'direction'] = this.direction;
      json[r'conflictPolicy'] = this.conflictPolicy;
      json[r'deletePolicy'] = this.deletePolicy;
      json[r'filterRevision'] = this.filterRevision;
    return json;
  }

  /// Returns a new [SyncJobView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SyncJobView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "SyncJobView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "SyncJobView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'source'), 'Required key "SyncJobView[source]" is missing from JSON.');
        assert(json[r'source'] != null, 'Required key "SyncJobView[source]" has a null value in JSON.');
        assert(json.containsKey(r'destination'), 'Required key "SyncJobView[destination]" is missing from JSON.');
        assert(json[r'destination'] != null, 'Required key "SyncJobView[destination]" has a null value in JSON.');
        assert(json.containsKey(r'direction'), 'Required key "SyncJobView[direction]" is missing from JSON.');
        assert(json[r'direction'] != null, 'Required key "SyncJobView[direction]" has a null value in JSON.');
        assert(json.containsKey(r'conflictPolicy'), 'Required key "SyncJobView[conflictPolicy]" is missing from JSON.');
        assert(json[r'conflictPolicy'] != null, 'Required key "SyncJobView[conflictPolicy]" has a null value in JSON.');
        assert(json.containsKey(r'deletePolicy'), 'Required key "SyncJobView[deletePolicy]" is missing from JSON.');
        assert(json[r'deletePolicy'] != null, 'Required key "SyncJobView[deletePolicy]" has a null value in JSON.');
        assert(json.containsKey(r'filterRevision'), 'Required key "SyncJobView[filterRevision]" is missing from JSON.');
        assert(json[r'filterRevision'] != null, 'Required key "SyncJobView[filterRevision]" has a null value in JSON.');
        return true;
      }());

      return SyncJobView(
        uid: mapValueOfType<String>(json, r'uid')!,
        source_: SyncEndpointRef.fromJson(json[r'source'])!,
        destination: SyncEndpointRef.fromJson(json[r'destination'])!,
        direction: mapValueOfType<String>(json, r'direction')!,
        conflictPolicy: mapValueOfType<String>(json, r'conflictPolicy')!,
        deletePolicy: mapValueOfType<String>(json, r'deletePolicy')!,
        filterRevision: mapValueOfType<int>(json, r'filterRevision')!,
      );
    }
    return null;
  }

  static List<SyncJobView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncJobView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncJobView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SyncJobView> mapFromJson(dynamic json) {
    final map = <String, SyncJobView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SyncJobView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SyncJobView-objects as value to a dart map
  static Map<String, List<SyncJobView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SyncJobView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SyncJobView.listFromJson(entry.value, growable: growable,);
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
  };
}
