//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SyncRebaselineCoverage {
  /// Returns a new [SyncRebaselineCoverage] instance.
  SyncRebaselineCoverage({
    this.scanIds = const [],
    required this.complete,
    required this.sourceItems,
    required this.destItems,
  });

  List<String> scanIds;

  bool complete;

  int sourceItems;

  int destItems;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SyncRebaselineCoverage &&
    _deepEquality.equals(other.scanIds, scanIds) &&
    other.complete == complete &&
    other.sourceItems == sourceItems &&
    other.destItems == destItems;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (scanIds.hashCode) +
    (complete.hashCode) +
    (sourceItems.hashCode) +
    (destItems.hashCode);

  @override
  String toString() => 'SyncRebaselineCoverage[scanIds=$scanIds, complete=$complete, sourceItems=$sourceItems, destItems=$destItems]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'scanIds'] = this.scanIds;
      json[r'complete'] = this.complete;
      json[r'sourceItems'] = this.sourceItems;
      json[r'destItems'] = this.destItems;
    return json;
  }

  /// Returns a new [SyncRebaselineCoverage] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SyncRebaselineCoverage? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'complete'), 'Required key "SyncRebaselineCoverage[complete]" is missing from JSON.');
        assert(json[r'complete'] != null, 'Required key "SyncRebaselineCoverage[complete]" has a null value in JSON.');
        assert(json.containsKey(r'sourceItems'), 'Required key "SyncRebaselineCoverage[sourceItems]" is missing from JSON.');
        assert(json[r'sourceItems'] != null, 'Required key "SyncRebaselineCoverage[sourceItems]" has a null value in JSON.');
        assert(json.containsKey(r'destItems'), 'Required key "SyncRebaselineCoverage[destItems]" is missing from JSON.');
        assert(json[r'destItems'] != null, 'Required key "SyncRebaselineCoverage[destItems]" has a null value in JSON.');
        return true;
      }());

      return SyncRebaselineCoverage(
        scanIds: json[r'scanIds'] is Iterable
            ? (json[r'scanIds'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        complete: mapValueOfType<bool>(json, r'complete')!,
        sourceItems: mapValueOfType<int>(json, r'sourceItems')!,
        destItems: mapValueOfType<int>(json, r'destItems')!,
      );
    }
    return null;
  }

  static List<SyncRebaselineCoverage> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncRebaselineCoverage>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncRebaselineCoverage.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SyncRebaselineCoverage> mapFromJson(dynamic json) {
    final map = <String, SyncRebaselineCoverage>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SyncRebaselineCoverage.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SyncRebaselineCoverage-objects as value to a dart map
  static Map<String, List<SyncRebaselineCoverage>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SyncRebaselineCoverage>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SyncRebaselineCoverage.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'complete',
    'sourceItems',
    'destItems',
  };
}
