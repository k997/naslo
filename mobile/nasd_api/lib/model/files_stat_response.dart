//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class FilesStatResponse {
  /// Returns a new [FilesStatResponse] instance.
  FilesStatResponse({
    required this.name,
    required this.path,
    required this.isDir,
    required this.size,
    required this.modTime,
    required this.objectToken,
  });

  String name;

  String path;

  bool isDir;

  int size;

  String modTime;

  String objectToken;

  @override
  bool operator ==(Object other) => identical(this, other) || other is FilesStatResponse &&
    other.name == name &&
    other.path == path &&
    other.isDir == isDir &&
    other.size == size &&
    other.modTime == modTime &&
    other.objectToken == objectToken;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (name.hashCode) +
    (path.hashCode) +
    (isDir.hashCode) +
    (size.hashCode) +
    (modTime.hashCode) +
    (objectToken.hashCode);

  @override
  String toString() => 'FilesStatResponse[name=$name, path=$path, isDir=$isDir, size=$size, modTime=$modTime, objectToken=$objectToken]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'name'] = this.name;
      json[r'path'] = this.path;
      json[r'isDir'] = this.isDir;
      json[r'size'] = this.size;
      json[r'modTime'] = this.modTime;
      json[r'objectToken'] = this.objectToken;
    return json;
  }

  /// Returns a new [FilesStatResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static FilesStatResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'name'), 'Required key "FilesStatResponse[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "FilesStatResponse[name]" has a null value in JSON.');
        assert(json.containsKey(r'path'), 'Required key "FilesStatResponse[path]" is missing from JSON.');
        assert(json[r'path'] != null, 'Required key "FilesStatResponse[path]" has a null value in JSON.');
        assert(json.containsKey(r'isDir'), 'Required key "FilesStatResponse[isDir]" is missing from JSON.');
        assert(json[r'isDir'] != null, 'Required key "FilesStatResponse[isDir]" has a null value in JSON.');
        assert(json.containsKey(r'size'), 'Required key "FilesStatResponse[size]" is missing from JSON.');
        assert(json[r'size'] != null, 'Required key "FilesStatResponse[size]" has a null value in JSON.');
        assert(json.containsKey(r'modTime'), 'Required key "FilesStatResponse[modTime]" is missing from JSON.');
        assert(json[r'modTime'] != null, 'Required key "FilesStatResponse[modTime]" has a null value in JSON.');
        assert(json.containsKey(r'objectToken'), 'Required key "FilesStatResponse[objectToken]" is missing from JSON.');
        assert(json[r'objectToken'] != null, 'Required key "FilesStatResponse[objectToken]" has a null value in JSON.');
        return true;
      }());

      return FilesStatResponse(
        name: mapValueOfType<String>(json, r'name')!,
        path: mapValueOfType<String>(json, r'path')!,
        isDir: mapValueOfType<bool>(json, r'isDir')!,
        size: mapValueOfType<int>(json, r'size')!,
        modTime: mapValueOfType<String>(json, r'modTime')!,
        objectToken: mapValueOfType<String>(json, r'objectToken')!,
      );
    }
    return null;
  }

  static List<FilesStatResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesStatResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesStatResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, FilesStatResponse> mapFromJson(dynamic json) {
    final map = <String, FilesStatResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = FilesStatResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of FilesStatResponse-objects as value to a dart map
  static Map<String, List<FilesStatResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<FilesStatResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = FilesStatResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'name',
    'path',
    'isDir',
    'size',
    'modTime',
    'objectToken',
  };
}
