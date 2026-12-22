//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class FilesMoveRequest {
  /// Returns a new [FilesMoveRequest] instance.
  FilesMoveRequest({
    required this.rootId,
    required this.src,
    this.dstRootId,
    required this.dst,
  });

  String rootId;

  String src;

  /// 目标根(缺省 = 同根)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? dstRootId;

  String dst;

  @override
  bool operator ==(Object other) => identical(this, other) || other is FilesMoveRequest &&
    other.rootId == rootId &&
    other.src == src &&
    other.dstRootId == dstRootId &&
    other.dst == dst;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (rootId.hashCode) +
    (src.hashCode) +
    (dstRootId == null ? 0 : dstRootId!.hashCode) +
    (dst.hashCode);

  @override
  String toString() => 'FilesMoveRequest[rootId=$rootId, src=$src, dstRootId=$dstRootId, dst=$dst]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'rootId'] = this.rootId;
      json[r'src'] = this.src;
    if (this.dstRootId != null) {
      json[r'dstRootId'] = this.dstRootId;
    } else {
      json[r'dstRootId'] = null;
    }
      json[r'dst'] = this.dst;
    return json;
  }

  /// Returns a new [FilesMoveRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static FilesMoveRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'rootId'), 'Required key "FilesMoveRequest[rootId]" is missing from JSON.');
        assert(json[r'rootId'] != null, 'Required key "FilesMoveRequest[rootId]" has a null value in JSON.');
        assert(json.containsKey(r'src'), 'Required key "FilesMoveRequest[src]" is missing from JSON.');
        assert(json[r'src'] != null, 'Required key "FilesMoveRequest[src]" has a null value in JSON.');
        assert(json.containsKey(r'dst'), 'Required key "FilesMoveRequest[dst]" is missing from JSON.');
        assert(json[r'dst'] != null, 'Required key "FilesMoveRequest[dst]" has a null value in JSON.');
        return true;
      }());

      return FilesMoveRequest(
        rootId: mapValueOfType<String>(json, r'rootId')!,
        src: mapValueOfType<String>(json, r'src')!,
        dstRootId: mapValueOfType<String>(json, r'dstRootId'),
        dst: mapValueOfType<String>(json, r'dst')!,
      );
    }
    return null;
  }

  static List<FilesMoveRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesMoveRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesMoveRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, FilesMoveRequest> mapFromJson(dynamic json) {
    final map = <String, FilesMoveRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = FilesMoveRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of FilesMoveRequest-objects as value to a dart map
  static Map<String, List<FilesMoveRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<FilesMoveRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = FilesMoveRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'rootId',
    'src',
    'dst',
  };
}
