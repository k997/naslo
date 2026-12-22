//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class FilesReadRequest {
  /// Returns a new [FilesReadRequest] instance.
  FilesReadRequest({
    required this.rootId,
    required this.path,
    this.objectToken,
    this.range,
    this.ifRange,
  });

  String rootId;

  /// 必须是文件(根与目录 422)
  String path;

  /// 绑定签发时观察到的对象版本(dev/ino/mtime/size);原地改写后旧 token 得 OBJECT_DRIFTED,重新 stat 整读
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? objectToken;

  /// 单段 Range(如 \"bytes=0-1023\");多段回落整读
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? range;

  /// If-Range 头的 JSON 镜像——上次 read 应答的强 ETag;仅与 range 同现,失配时丢弃 range 返回完整 200(整读重启)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? ifRange;

  @override
  bool operator ==(Object other) => identical(this, other) || other is FilesReadRequest &&
    other.rootId == rootId &&
    other.path == path &&
    other.objectToken == objectToken &&
    other.range == range &&
    other.ifRange == ifRange;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (rootId.hashCode) +
    (path.hashCode) +
    (objectToken == null ? 0 : objectToken!.hashCode) +
    (range == null ? 0 : range!.hashCode) +
    (ifRange == null ? 0 : ifRange!.hashCode);

  @override
  String toString() => 'FilesReadRequest[rootId=$rootId, path=$path, objectToken=$objectToken, range=$range, ifRange=$ifRange]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'rootId'] = this.rootId;
      json[r'path'] = this.path;
    if (this.objectToken != null) {
      json[r'objectToken'] = this.objectToken;
    } else {
      json[r'objectToken'] = null;
    }
    if (this.range != null) {
      json[r'range'] = this.range;
    } else {
      json[r'range'] = null;
    }
    if (this.ifRange != null) {
      json[r'ifRange'] = this.ifRange;
    } else {
      json[r'ifRange'] = null;
    }
    return json;
  }

  /// Returns a new [FilesReadRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static FilesReadRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'rootId'), 'Required key "FilesReadRequest[rootId]" is missing from JSON.');
        assert(json[r'rootId'] != null, 'Required key "FilesReadRequest[rootId]" has a null value in JSON.');
        assert(json.containsKey(r'path'), 'Required key "FilesReadRequest[path]" is missing from JSON.');
        assert(json[r'path'] != null, 'Required key "FilesReadRequest[path]" has a null value in JSON.');
        return true;
      }());

      return FilesReadRequest(
        rootId: mapValueOfType<String>(json, r'rootId')!,
        path: mapValueOfType<String>(json, r'path')!,
        objectToken: mapValueOfType<String>(json, r'objectToken'),
        range: mapValueOfType<String>(json, r'range'),
        ifRange: mapValueOfType<String>(json, r'ifRange'),
      );
    }
    return null;
  }

  static List<FilesReadRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesReadRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesReadRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, FilesReadRequest> mapFromJson(dynamic json) {
    final map = <String, FilesReadRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = FilesReadRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of FilesReadRequest-objects as value to a dart map
  static Map<String, List<FilesReadRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<FilesReadRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = FilesReadRequest.listFromJson(entry.value, growable: growable,);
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
