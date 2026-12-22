//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class FilesStatRequest {
  /// Returns a new [FilesStatRequest] instance.
  FilesStatRequest({
    required this.rootId,
    this.path,
    this.objectToken,
  });

  String rootId;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? path;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? objectToken;

  @override
  bool operator ==(Object other) => identical(this, other) || other is FilesStatRequest &&
    other.rootId == rootId &&
    other.path == path &&
    other.objectToken == objectToken;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (rootId.hashCode) +
    (path == null ? 0 : path!.hashCode) +
    (objectToken == null ? 0 : objectToken!.hashCode);

  @override
  String toString() => 'FilesStatRequest[rootId=$rootId, path=$path, objectToken=$objectToken]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'rootId'] = this.rootId;
    if (this.path != null) {
      json[r'path'] = this.path;
    } else {
      json[r'path'] = null;
    }
    if (this.objectToken != null) {
      json[r'objectToken'] = this.objectToken;
    } else {
      json[r'objectToken'] = null;
    }
    return json;
  }

  /// Returns a new [FilesStatRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static FilesStatRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'rootId'), 'Required key "FilesStatRequest[rootId]" is missing from JSON.');
        assert(json[r'rootId'] != null, 'Required key "FilesStatRequest[rootId]" has a null value in JSON.');
        return true;
      }());

      return FilesStatRequest(
        rootId: mapValueOfType<String>(json, r'rootId')!,
        path: mapValueOfType<String>(json, r'path'),
        objectToken: mapValueOfType<String>(json, r'objectToken'),
      );
    }
    return null;
  }

  static List<FilesStatRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesStatRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesStatRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, FilesStatRequest> mapFromJson(dynamic json) {
    final map = <String, FilesStatRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = FilesStatRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of FilesStatRequest-objects as value to a dart map
  static Map<String, List<FilesStatRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<FilesStatRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = FilesStatRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'rootId',
  };
}
