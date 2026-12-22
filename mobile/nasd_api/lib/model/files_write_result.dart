//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class FilesWriteResult {
  /// Returns a new [FilesWriteResult] instance.
  FilesWriteResult({
    required this.rootId,
    required this.path,
    this.srcPath,
    required this.isDir,
    required this.size,
  });

  /// Storage 空间 UID(spc-*)
  String rootId;

  /// 生效后对象的视根相对路径
  String path;

  /// 重命名前的路径(仅 rename 携带)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? srcPath;

  bool isDir;

  int size;

  @override
  bool operator ==(Object other) => identical(this, other) || other is FilesWriteResult &&
    other.rootId == rootId &&
    other.path == path &&
    other.srcPath == srcPath &&
    other.isDir == isDir &&
    other.size == size;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (rootId.hashCode) +
    (path.hashCode) +
    (srcPath == null ? 0 : srcPath!.hashCode) +
    (isDir.hashCode) +
    (size.hashCode);

  @override
  String toString() => 'FilesWriteResult[rootId=$rootId, path=$path, srcPath=$srcPath, isDir=$isDir, size=$size]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'rootId'] = this.rootId;
      json[r'path'] = this.path;
    if (this.srcPath != null) {
      json[r'srcPath'] = this.srcPath;
    } else {
      json[r'srcPath'] = null;
    }
      json[r'isDir'] = this.isDir;
      json[r'size'] = this.size;
    return json;
  }

  /// Returns a new [FilesWriteResult] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static FilesWriteResult? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'rootId'), 'Required key "FilesWriteResult[rootId]" is missing from JSON.');
        assert(json[r'rootId'] != null, 'Required key "FilesWriteResult[rootId]" has a null value in JSON.');
        assert(json.containsKey(r'path'), 'Required key "FilesWriteResult[path]" is missing from JSON.');
        assert(json[r'path'] != null, 'Required key "FilesWriteResult[path]" has a null value in JSON.');
        assert(json.containsKey(r'isDir'), 'Required key "FilesWriteResult[isDir]" is missing from JSON.');
        assert(json[r'isDir'] != null, 'Required key "FilesWriteResult[isDir]" has a null value in JSON.');
        assert(json.containsKey(r'size'), 'Required key "FilesWriteResult[size]" is missing from JSON.');
        assert(json[r'size'] != null, 'Required key "FilesWriteResult[size]" has a null value in JSON.');
        return true;
      }());

      return FilesWriteResult(
        rootId: mapValueOfType<String>(json, r'rootId')!,
        path: mapValueOfType<String>(json, r'path')!,
        srcPath: mapValueOfType<String>(json, r'srcPath'),
        isDir: mapValueOfType<bool>(json, r'isDir')!,
        size: mapValueOfType<int>(json, r'size')!,
      );
    }
    return null;
  }

  static List<FilesWriteResult> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesWriteResult>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesWriteResult.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, FilesWriteResult> mapFromJson(dynamic json) {
    final map = <String, FilesWriteResult>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = FilesWriteResult.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of FilesWriteResult-objects as value to a dart map
  static Map<String, List<FilesWriteResult>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<FilesWriteResult>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = FilesWriteResult.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'rootId',
    'path',
    'isDir',
    'size',
  };
}
