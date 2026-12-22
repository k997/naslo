//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SyncJobSpec {
  /// Returns a new [SyncJobSpec] instance.
  SyncJobSpec({
    required this.source_,
    required this.destination,
    required this.direction,
    required this.conflictPolicy,
    required this.deletePolicy,
    required this.filterRevision,
  });

  SyncEndpointRef source_;

  SyncEndpointRef destination;

  /// MVP 词汇 ONE_WAY(准入在域)
  String direction;

  /// MVP 词汇 FAIL
  String conflictPolicy;

  /// MVP 词汇 KEEP_REMOTE
  String deletePolicy;

  int filterRevision;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SyncJobSpec &&
    other.source_ == source_ &&
    other.destination == destination &&
    other.direction == direction &&
    other.conflictPolicy == conflictPolicy &&
    other.deletePolicy == deletePolicy &&
    other.filterRevision == filterRevision;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (source_.hashCode) +
    (destination.hashCode) +
    (direction.hashCode) +
    (conflictPolicy.hashCode) +
    (deletePolicy.hashCode) +
    (filterRevision.hashCode);

  @override
  String toString() => 'SyncJobSpec[source_=$source_, destination=$destination, direction=$direction, conflictPolicy=$conflictPolicy, deletePolicy=$deletePolicy, filterRevision=$filterRevision]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'source'] = this.source_;
      json[r'destination'] = this.destination;
      json[r'direction'] = this.direction;
      json[r'conflictPolicy'] = this.conflictPolicy;
      json[r'deletePolicy'] = this.deletePolicy;
      json[r'filterRevision'] = this.filterRevision;
    return json;
  }

  /// Returns a new [SyncJobSpec] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SyncJobSpec? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'source'), 'Required key "SyncJobSpec[source]" is missing from JSON.');
        assert(json[r'source'] != null, 'Required key "SyncJobSpec[source]" has a null value in JSON.');
        assert(json.containsKey(r'destination'), 'Required key "SyncJobSpec[destination]" is missing from JSON.');
        assert(json[r'destination'] != null, 'Required key "SyncJobSpec[destination]" has a null value in JSON.');
        assert(json.containsKey(r'direction'), 'Required key "SyncJobSpec[direction]" is missing from JSON.');
        assert(json[r'direction'] != null, 'Required key "SyncJobSpec[direction]" has a null value in JSON.');
        assert(json.containsKey(r'conflictPolicy'), 'Required key "SyncJobSpec[conflictPolicy]" is missing from JSON.');
        assert(json[r'conflictPolicy'] != null, 'Required key "SyncJobSpec[conflictPolicy]" has a null value in JSON.');
        assert(json.containsKey(r'deletePolicy'), 'Required key "SyncJobSpec[deletePolicy]" is missing from JSON.');
        assert(json[r'deletePolicy'] != null, 'Required key "SyncJobSpec[deletePolicy]" has a null value in JSON.');
        assert(json.containsKey(r'filterRevision'), 'Required key "SyncJobSpec[filterRevision]" is missing from JSON.');
        assert(json[r'filterRevision'] != null, 'Required key "SyncJobSpec[filterRevision]" has a null value in JSON.');
        return true;
      }());

      return SyncJobSpec(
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

  static List<SyncJobSpec> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncJobSpec>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncJobSpec.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SyncJobSpec> mapFromJson(dynamic json) {
    final map = <String, SyncJobSpec>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SyncJobSpec.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SyncJobSpec-objects as value to a dart map
  static Map<String, List<SyncJobSpec>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SyncJobSpec>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SyncJobSpec.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'source',
    'destination',
    'direction',
    'conflictPolicy',
    'deletePolicy',
    'filterRevision',
  };
}
