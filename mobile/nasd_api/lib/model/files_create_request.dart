//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class FilesCreateRequest {
  /// Returns a new [FilesCreateRequest] instance.
  FilesCreateRequest({
    required this.rootId,
    required this.path,
  });

  String rootId;

  /// 新建文件的视根相对路径
  String path;

  @override
  bool operator ==(Object other) => identical(this, other) || other is FilesCreateRequest &&
    other.rootId == rootId &&
    other.path == path;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (rootId.hashCode) +
    (path.hashCode);

  @override
  String toString() => 'FilesCreateRequest[rootId=$rootId, path=$path]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'rootId'] = this.rootId;
      json[r'path'] = this.path;
    return json;
  }

  /// Returns a new [FilesCreateRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static FilesCreateRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'rootId'), 'Required key "FilesCreateRequest[rootId]" is missing from JSON.');
        assert(json[r'rootId'] != null, 'Required key "FilesCreateRequest[rootId]" has a null value in JSON.');
        assert(json.containsKey(r'path'), 'Required key "FilesCreateRequest[path]" is missing from JSON.');
        assert(json[r'path'] != null, 'Required key "FilesCreateRequest[path]" has a null value in JSON.');
        return true;
      }());

      return FilesCreateRequest(
        rootId: mapValueOfType<String>(json, r'rootId')!,
        path: mapValueOfType<String>(json, r'path')!,
      );
    }
    return null;
  }

  static List<FilesCreateRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesCreateRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesCreateRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, FilesCreateRequest> mapFromJson(dynamic json) {
    final map = <String, FilesCreateRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = FilesCreateRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of FilesCreateRequest-objects as value to a dart map
  static Map<String, List<FilesCreateRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<FilesCreateRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = FilesCreateRequest.listFromJson(entry.value, growable: growable,);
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
