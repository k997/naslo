//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class TrashSubmitRequest {
  /// Returns a new [TrashSubmitRequest] instance.
  TrashSubmitRequest({
    required this.folderUid,
    required this.path,
  });

  String folderUid;

  String path;

  @override
  bool operator ==(Object other) => identical(this, other) || other is TrashSubmitRequest &&
    other.folderUid == folderUid &&
    other.path == path;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (folderUid.hashCode) +
    (path.hashCode);

  @override
  String toString() => 'TrashSubmitRequest[folderUid=$folderUid, path=$path]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'folderUid'] = this.folderUid;
      json[r'path'] = this.path;
    return json;
  }

  /// Returns a new [TrashSubmitRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static TrashSubmitRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'folderUid'), 'Required key "TrashSubmitRequest[folderUid]" is missing from JSON.');
        assert(json[r'folderUid'] != null, 'Required key "TrashSubmitRequest[folderUid]" has a null value in JSON.');
        assert(json.containsKey(r'path'), 'Required key "TrashSubmitRequest[path]" is missing from JSON.');
        assert(json[r'path'] != null, 'Required key "TrashSubmitRequest[path]" has a null value in JSON.');
        return true;
      }());

      return TrashSubmitRequest(
        folderUid: mapValueOfType<String>(json, r'folderUid')!,
        path: mapValueOfType<String>(json, r'path')!,
      );
    }
    return null;
  }

  static List<TrashSubmitRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <TrashSubmitRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = TrashSubmitRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, TrashSubmitRequest> mapFromJson(dynamic json) {
    final map = <String, TrashSubmitRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = TrashSubmitRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of TrashSubmitRequest-objects as value to a dart map
  static Map<String, List<TrashSubmitRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<TrashSubmitRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = TrashSubmitRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'folderUid',
    'path',
  };
}
