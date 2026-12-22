//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class FileEntry {
  /// Returns a new [FileEntry] instance.
  FileEntry({
    required this.name,
    required this.isDir,
    required this.size,
    required this.modTime,
    required this.objectToken,
  });

  String name;

  bool isDir;

  int size;

  String modTime;

  /// 服务端签名观察证据(TTL 10 分钟),非授权
  String objectToken;

  @override
  bool operator ==(Object other) => identical(this, other) || other is FileEntry &&
    other.name == name &&
    other.isDir == isDir &&
    other.size == size &&
    other.modTime == modTime &&
    other.objectToken == objectToken;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (name.hashCode) +
    (isDir.hashCode) +
    (size.hashCode) +
    (modTime.hashCode) +
    (objectToken.hashCode);

  @override
  String toString() => 'FileEntry[name=$name, isDir=$isDir, size=$size, modTime=$modTime, objectToken=$objectToken]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'name'] = this.name;
      json[r'isDir'] = this.isDir;
      json[r'size'] = this.size;
      json[r'modTime'] = this.modTime;
      json[r'objectToken'] = this.objectToken;
    return json;
  }

  /// Returns a new [FileEntry] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static FileEntry? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'name'), 'Required key "FileEntry[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "FileEntry[name]" has a null value in JSON.');
        assert(json.containsKey(r'isDir'), 'Required key "FileEntry[isDir]" is missing from JSON.');
        assert(json[r'isDir'] != null, 'Required key "FileEntry[isDir]" has a null value in JSON.');
        assert(json.containsKey(r'size'), 'Required key "FileEntry[size]" is missing from JSON.');
        assert(json[r'size'] != null, 'Required key "FileEntry[size]" has a null value in JSON.');
        assert(json.containsKey(r'modTime'), 'Required key "FileEntry[modTime]" is missing from JSON.');
        assert(json[r'modTime'] != null, 'Required key "FileEntry[modTime]" has a null value in JSON.');
        assert(json.containsKey(r'objectToken'), 'Required key "FileEntry[objectToken]" is missing from JSON.');
        assert(json[r'objectToken'] != null, 'Required key "FileEntry[objectToken]" has a null value in JSON.');
        return true;
      }());

      return FileEntry(
        name: mapValueOfType<String>(json, r'name')!,
        isDir: mapValueOfType<bool>(json, r'isDir')!,
        size: mapValueOfType<int>(json, r'size')!,
        modTime: mapValueOfType<String>(json, r'modTime')!,
        objectToken: mapValueOfType<String>(json, r'objectToken')!,
      );
    }
    return null;
  }

  static List<FileEntry> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FileEntry>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FileEntry.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, FileEntry> mapFromJson(dynamic json) {
    final map = <String, FileEntry>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = FileEntry.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of FileEntry-objects as value to a dart map
  static Map<String, List<FileEntry>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<FileEntry>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = FileEntry.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'name',
    'isDir',
    'size',
    'modTime',
    'objectToken',
  };
}
