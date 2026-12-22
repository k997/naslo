//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AppDataMappingList {
  /// Returns a new [AppDataMappingList] instance.
  AppDataMappingList({
    required this.uid,
    this.mappings = const [],
  });

  String uid;

  List<AppDataMappingView> mappings;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AppDataMappingList &&
    other.uid == uid &&
    _deepEquality.equals(other.mappings, mappings);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (mappings.hashCode);

  @override
  String toString() => 'AppDataMappingList[uid=$uid, mappings=$mappings]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'mappings'] = this.mappings;
    return json;
  }

  /// Returns a new [AppDataMappingList] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AppDataMappingList? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "AppDataMappingList[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "AppDataMappingList[uid]" has a null value in JSON.');
        assert(json.containsKey(r'mappings'), 'Required key "AppDataMappingList[mappings]" is missing from JSON.');
        assert(json[r'mappings'] != null, 'Required key "AppDataMappingList[mappings]" has a null value in JSON.');
        return true;
      }());

      return AppDataMappingList(
        uid: mapValueOfType<String>(json, r'uid')!,
        mappings: AppDataMappingView.listFromJson(json[r'mappings']),
      );
    }
    return null;
  }

  static List<AppDataMappingList> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AppDataMappingList>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AppDataMappingList.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AppDataMappingList> mapFromJson(dynamic json) {
    final map = <String, AppDataMappingList>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AppDataMappingList.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AppDataMappingList-objects as value to a dart map
  static Map<String, List<AppDataMappingList>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AppDataMappingList>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AppDataMappingList.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'mappings',
  };
}
