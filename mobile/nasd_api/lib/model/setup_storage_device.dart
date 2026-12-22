//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SetupStorageDevice {
  /// Returns a new [SetupStorageDevice] instance.
  SetupStorageDevice({
    required this.id,
    required this.name,
    required this.type,
    required this.sizeBytes,
    this.model,
    this.filesystem,
    required this.mounted,
  });

  String id;

  String name;

  String type;

  int sizeBytes;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? model;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? filesystem;

  bool mounted;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SetupStorageDevice &&
    other.id == id &&
    other.name == name &&
    other.type == type &&
    other.sizeBytes == sizeBytes &&
    other.model == model &&
    other.filesystem == filesystem &&
    other.mounted == mounted;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (id.hashCode) +
    (name.hashCode) +
    (type.hashCode) +
    (sizeBytes.hashCode) +
    (model == null ? 0 : model!.hashCode) +
    (filesystem == null ? 0 : filesystem!.hashCode) +
    (mounted.hashCode);

  @override
  String toString() => 'SetupStorageDevice[id=$id, name=$name, type=$type, sizeBytes=$sizeBytes, model=$model, filesystem=$filesystem, mounted=$mounted]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'id'] = this.id;
      json[r'name'] = this.name;
      json[r'type'] = this.type;
      json[r'sizeBytes'] = this.sizeBytes;
    if (this.model != null) {
      json[r'model'] = this.model;
    } else {
      json[r'model'] = null;
    }
    if (this.filesystem != null) {
      json[r'filesystem'] = this.filesystem;
    } else {
      json[r'filesystem'] = null;
    }
      json[r'mounted'] = this.mounted;
    return json;
  }

  /// Returns a new [SetupStorageDevice] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SetupStorageDevice? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'id'), 'Required key "SetupStorageDevice[id]" is missing from JSON.');
        assert(json[r'id'] != null, 'Required key "SetupStorageDevice[id]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "SetupStorageDevice[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "SetupStorageDevice[name]" has a null value in JSON.');
        assert(json.containsKey(r'type'), 'Required key "SetupStorageDevice[type]" is missing from JSON.');
        assert(json[r'type'] != null, 'Required key "SetupStorageDevice[type]" has a null value in JSON.');
        assert(json.containsKey(r'sizeBytes'), 'Required key "SetupStorageDevice[sizeBytes]" is missing from JSON.');
        assert(json[r'sizeBytes'] != null, 'Required key "SetupStorageDevice[sizeBytes]" has a null value in JSON.');
        assert(json.containsKey(r'mounted'), 'Required key "SetupStorageDevice[mounted]" is missing from JSON.');
        assert(json[r'mounted'] != null, 'Required key "SetupStorageDevice[mounted]" has a null value in JSON.');
        return true;
      }());

      return SetupStorageDevice(
        id: mapValueOfType<String>(json, r'id')!,
        name: mapValueOfType<String>(json, r'name')!,
        type: mapValueOfType<String>(json, r'type')!,
        sizeBytes: mapValueOfType<int>(json, r'sizeBytes')!,
        model: mapValueOfType<String>(json, r'model'),
        filesystem: mapValueOfType<String>(json, r'filesystem'),
        mounted: mapValueOfType<bool>(json, r'mounted')!,
      );
    }
    return null;
  }

  static List<SetupStorageDevice> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SetupStorageDevice>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SetupStorageDevice.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SetupStorageDevice> mapFromJson(dynamic json) {
    final map = <String, SetupStorageDevice>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SetupStorageDevice.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SetupStorageDevice-objects as value to a dart map
  static Map<String, List<SetupStorageDevice>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SetupStorageDevice>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SetupStorageDevice.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'id',
    'name',
    'type',
    'sizeBytes',
    'mounted',
  };
}
