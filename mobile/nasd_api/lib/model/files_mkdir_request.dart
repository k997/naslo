//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class FilesMkdirRequest {
  /// Returns a new [FilesMkdirRequest] instance.
  FilesMkdirRequest({
    required this.rootId,
    required this.path,
  });

  String rootId;

  /// 新建目录的视根相对路径
  String path;

  @override
  bool operator ==(Object other) => identical(this, other) || other is FilesMkdirRequest &&
    other.rootId == rootId &&
    other.path == path;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (rootId.hashCode) +
    (path.hashCode);

  @override
  String toString() => 'FilesMkdirRequest[rootId=$rootId, path=$path]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'rootId'] = this.rootId;
      json[r'path'] = this.path;
    return json;
  }

  /// Returns a new [FilesMkdirRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static FilesMkdirRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'rootId'), 'Required key "FilesMkdirRequest[rootId]" is missing from JSON.');
        assert(json[r'rootId'] != null, 'Required key "FilesMkdirRequest[rootId]" has a null value in JSON.');
        assert(json.containsKey(r'path'), 'Required key "FilesMkdirRequest[path]" is missing from JSON.');
        assert(json[r'path'] != null, 'Required key "FilesMkdirRequest[path]" has a null value in JSON.');
        return true;
      }());

      return FilesMkdirRequest(
        rootId: mapValueOfType<String>(json, r'rootId')!,
        path: mapValueOfType<String>(json, r'path')!,
      );
    }
    return null;
  }

  static List<FilesMkdirRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesMkdirRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesMkdirRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, FilesMkdirRequest> mapFromJson(dynamic json) {
    final map = <String, FilesMkdirRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = FilesMkdirRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of FilesMkdirRequest-objects as value to a dart map
  static Map<String, List<FilesMkdirRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<FilesMkdirRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = FilesMkdirRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'rootId',
    'path',
  };
}
