//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class RootsFoldersList200Response {
  /// Returns a new [RootsFoldersList200Response] instance.
  RootsFoldersList200Response({
    this.folders = const [],
  });

  List<FolderView> folders;

  @override
  bool operator ==(Object other) => identical(this, other) || other is RootsFoldersList200Response &&
    _deepEquality.equals(other.folders, folders);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (folders.hashCode);

  @override
  String toString() => 'RootsFoldersList200Response[folders=$folders]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'folders'] = this.folders;
    return json;
  }

  /// Returns a new [RootsFoldersList200Response] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static RootsFoldersList200Response? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'folders'), 'Required key "RootsFoldersList200Response[folders]" is missing from JSON.');
        assert(json[r'folders'] != null, 'Required key "RootsFoldersList200Response[folders]" has a null value in JSON.');
        return true;
      }());

      return RootsFoldersList200Response(
        folders: FolderView.listFromJson(json[r'folders']),
      );
    }
    return null;
  }

  static List<RootsFoldersList200Response> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <RootsFoldersList200Response>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = RootsFoldersList200Response.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, RootsFoldersList200Response> mapFromJson(dynamic json) {
    final map = <String, RootsFoldersList200Response>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = RootsFoldersList200Response.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of RootsFoldersList200Response-objects as value to a dart map
  static Map<String, List<RootsFoldersList200Response>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<RootsFoldersList200Response>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = RootsFoldersList200Response.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'folders',
  };
}
