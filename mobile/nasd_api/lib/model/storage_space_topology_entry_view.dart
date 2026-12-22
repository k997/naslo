//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageSpaceTopologyEntryView {
  /// Returns a new [StorageSpaceTopologyEntryView] instance.
  StorageSpaceTopologyEntryView({
    required this.spaceUid,
    this.relations = const [],
  });

  String spaceUid;

  List<StorageSpaceRelationView> relations;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageSpaceTopologyEntryView &&
    other.spaceUid == spaceUid &&
    _deepEquality.equals(other.relations, relations);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (spaceUid.hashCode) +
    (relations.hashCode);

  @override
  String toString() => 'StorageSpaceTopologyEntryView[spaceUid=$spaceUid, relations=$relations]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'spaceUid'] = this.spaceUid;
      json[r'relations'] = this.relations;
    return json;
  }

  /// Returns a new [StorageSpaceTopologyEntryView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageSpaceTopologyEntryView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'spaceUid'), 'Required key "StorageSpaceTopologyEntryView[spaceUid]" is missing from JSON.');
        assert(json[r'spaceUid'] != null, 'Required key "StorageSpaceTopologyEntryView[spaceUid]" has a null value in JSON.');
        assert(json.containsKey(r'relations'), 'Required key "StorageSpaceTopologyEntryView[relations]" is missing from JSON.');
        assert(json[r'relations'] != null, 'Required key "StorageSpaceTopologyEntryView[relations]" has a null value in JSON.');
        return true;
      }());

      return StorageSpaceTopologyEntryView(
        spaceUid: mapValueOfType<String>(json, r'spaceUid')!,
        relations: StorageSpaceRelationView.listFromJson(json[r'relations']),
      );
    }
    return null;
  }

  static List<StorageSpaceTopologyEntryView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageSpaceTopologyEntryView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageSpaceTopologyEntryView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageSpaceTopologyEntryView> mapFromJson(dynamic json) {
    final map = <String, StorageSpaceTopologyEntryView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageSpaceTopologyEntryView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageSpaceTopologyEntryView-objects as value to a dart map
  static Map<String, List<StorageSpaceTopologyEntryView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageSpaceTopologyEntryView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageSpaceTopologyEntryView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'spaceUid',
    'relations',
  };
}
