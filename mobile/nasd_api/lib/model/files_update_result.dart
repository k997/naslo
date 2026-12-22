//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class FilesUpdateResult {
  /// Returns a new [FilesUpdateResult] instance.
  FilesUpdateResult({
    required this.rootId,
    required this.path,
    required this.size,
    required this.objectToken,
    required this.etag,
    required this.modTime,
  });

  /// Storage 空间 UID(spc-*)
  String rootId;

  /// 更新对象的视根相对路径
  String path;

  /// 更新后的对象尺寸
  int size;

  /// 更新后对象的新版本凭据(list/stat 同一词汇)
  String objectToken;

  /// 更后对象的强 ETag(read 面同一形状)
  String etag;

  /// 更新后 mtime(RFC3339)
  DateTime modTime;

  @override
  bool operator ==(Object other) => identical(this, other) || other is FilesUpdateResult &&
    other.rootId == rootId &&
    other.path == path &&
    other.size == size &&
    other.objectToken == objectToken &&
    other.etag == etag &&
    other.modTime == modTime;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (rootId.hashCode) +
    (path.hashCode) +
    (size.hashCode) +
    (objectToken.hashCode) +
    (etag.hashCode) +
    (modTime.hashCode);

  @override
  String toString() => 'FilesUpdateResult[rootId=$rootId, path=$path, size=$size, objectToken=$objectToken, etag=$etag, modTime=$modTime]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'rootId'] = this.rootId;
      json[r'path'] = this.path;
      json[r'size'] = this.size;
      json[r'objectToken'] = this.objectToken;
      json[r'etag'] = this.etag;
      json[r'modTime'] = this.modTime.toUtc().toIso8601String();
    return json;
  }

  /// Returns a new [FilesUpdateResult] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static FilesUpdateResult? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'rootId'), 'Required key "FilesUpdateResult[rootId]" is missing from JSON.');
        assert(json[r'rootId'] != null, 'Required key "FilesUpdateResult[rootId]" has a null value in JSON.');
        assert(json.containsKey(r'path'), 'Required key "FilesUpdateResult[path]" is missing from JSON.');
        assert(json[r'path'] != null, 'Required key "FilesUpdateResult[path]" has a null value in JSON.');
        assert(json.containsKey(r'size'), 'Required key "FilesUpdateResult[size]" is missing from JSON.');
        assert(json[r'size'] != null, 'Required key "FilesUpdateResult[size]" has a null value in JSON.');
        assert(json.containsKey(r'objectToken'), 'Required key "FilesUpdateResult[objectToken]" is missing from JSON.');
        assert(json[r'objectToken'] != null, 'Required key "FilesUpdateResult[objectToken]" has a null value in JSON.');
        assert(json.containsKey(r'etag'), 'Required key "FilesUpdateResult[etag]" is missing from JSON.');
        assert(json[r'etag'] != null, 'Required key "FilesUpdateResult[etag]" has a null value in JSON.');
        assert(json.containsKey(r'modTime'), 'Required key "FilesUpdateResult[modTime]" is missing from JSON.');
        assert(json[r'modTime'] != null, 'Required key "FilesUpdateResult[modTime]" has a null value in JSON.');
        return true;
      }());

      return FilesUpdateResult(
        rootId: mapValueOfType<String>(json, r'rootId')!,
        path: mapValueOfType<String>(json, r'path')!,
        size: mapValueOfType<int>(json, r'size')!,
        objectToken: mapValueOfType<String>(json, r'objectToken')!,
        etag: mapValueOfType<String>(json, r'etag')!,
        modTime: mapDateTime(json, r'modTime', r'')!,
      );
    }
    return null;
  }

  static List<FilesUpdateResult> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesUpdateResult>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesUpdateResult.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, FilesUpdateResult> mapFromJson(dynamic json) {
    final map = <String, FilesUpdateResult>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = FilesUpdateResult.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of FilesUpdateResult-objects as value to a dart map
  static Map<String, List<FilesUpdateResult>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<FilesUpdateResult>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = FilesUpdateResult.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'rootId',
    'path',
    'size',
    'objectToken',
    'etag',
    'modTime',
  };
}
