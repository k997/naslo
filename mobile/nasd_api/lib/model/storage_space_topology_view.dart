//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageSpaceTopologyView {
  /// Returns a new [StorageSpaceTopologyView] instance.
  StorageSpaceTopologyView({
    this.spaces = const [],
    required this.aggregate,
  });

  List<StorageSpaceTopologyEntryView> spaces;

  StorageCapacityAggregateView aggregate;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageSpaceTopologyView &&
    _deepEquality.equals(other.spaces, spaces) &&
    other.aggregate == aggregate;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (spaces.hashCode) +
    (aggregate.hashCode);

  @override
  String toString() => 'StorageSpaceTopologyView[spaces=$spaces, aggregate=$aggregate]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'spaces'] = this.spaces;
      json[r'aggregate'] = this.aggregate;
    return json;
  }

  /// Returns a new [StorageSpaceTopologyView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageSpaceTopologyView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'spaces'), 'Required key "StorageSpaceTopologyView[spaces]" is missing from JSON.');
        assert(json[r'spaces'] != null, 'Required key "StorageSpaceTopologyView[spaces]" has a null value in JSON.');
        assert(json.containsKey(r'aggregate'), 'Required key "StorageSpaceTopologyView[aggregate]" is missing from JSON.');
        assert(json[r'aggregate'] != null, 'Required key "StorageSpaceTopologyView[aggregate]" has a null value in JSON.');
        return true;
      }());

      return StorageSpaceTopologyView(
        spaces: StorageSpaceTopologyEntryView.listFromJson(json[r'spaces']),
        aggregate: StorageCapacityAggregateView.fromJson(json[r'aggregate'])!,
      );
    }
    return null;
  }

  static List<StorageSpaceTopologyView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageSpaceTopologyView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageSpaceTopologyView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageSpaceTopologyView> mapFromJson(dynamic json) {
    final map = <String, StorageSpaceTopologyView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageSpaceTopologyView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageSpaceTopologyView-objects as value to a dart map
  static Map<String, List<StorageSpaceTopologyView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageSpaceTopologyView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageSpaceTopologyView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'spaces',
    'aggregate',
  };
}
