//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class FilesExtractRequest {
  /// Returns a new [FilesExtractRequest] instance.
  FilesExtractRequest({
    required this.rootId,
    required this.path,
    required this.destDir,
  });

  String rootId;

  /// 归档的视根相对路径
  String path;

  /// 目标目录(须为已存在的授权目录)
  String destDir;

  @override
  bool operator ==(Object other) => identical(this, other) || other is FilesExtractRequest &&
    other.rootId == rootId &&
    other.path == path &&
    other.destDir == destDir;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (rootId.hashCode) +
    (path.hashCode) +
    (destDir.hashCode);

  @override
  String toString() => 'FilesExtractRequest[rootId=$rootId, path=$path, destDir=$destDir]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'rootId'] = this.rootId;
      json[r'path'] = this.path;
      json[r'destDir'] = this.destDir;
    return json;
  }

  /// Returns a new [FilesExtractRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static FilesExtractRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'rootId'), 'Required key "FilesExtractRequest[rootId]" is missing from JSON.');
        assert(json[r'rootId'] != null, 'Required key "FilesExtractRequest[rootId]" has a null value in JSON.');
        assert(json.containsKey(r'path'), 'Required key "FilesExtractRequest[path]" is missing from JSON.');
        assert(json[r'path'] != null, 'Required key "FilesExtractRequest[path]" has a null value in JSON.');
        assert(json.containsKey(r'destDir'), 'Required key "FilesExtractRequest[destDir]" is missing from JSON.');
        assert(json[r'destDir'] != null, 'Required key "FilesExtractRequest[destDir]" has a null value in JSON.');
        return true;
      }());

      return FilesExtractRequest(
        rootId: mapValueOfType<String>(json, r'rootId')!,
        path: mapValueOfType<String>(json, r'path')!,
        destDir: mapValueOfType<String>(json, r'destDir')!,
      );
    }
    return null;
  }

  static List<FilesExtractRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesExtractRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesExtractRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, FilesExtractRequest> mapFromJson(dynamic json) {
    final map = <String, FilesExtractRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = FilesExtractRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of FilesExtractRequest-objects as value to a dart map
  static Map<String, List<FilesExtractRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<FilesExtractRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = FilesExtractRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'rootId',
    'path',
    'destDir',
  };
}
