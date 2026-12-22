//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class MediaLibraryFolder {
  /// Returns a new [MediaLibraryFolder] instance.
  MediaLibraryFolder({
    required this.id,
    required this.mountPath,
    this.allowedPrincipals = const [],
  });

  String id;

  String mountPath;

  List<String> allowedPrincipals;

  @override
  bool operator ==(Object other) => identical(this, other) || other is MediaLibraryFolder &&
    other.id == id &&
    other.mountPath == mountPath &&
    _deepEquality.equals(other.allowedPrincipals, allowedPrincipals);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (id.hashCode) +
    (mountPath.hashCode) +
    (allowedPrincipals.hashCode);

  @override
  String toString() => 'MediaLibraryFolder[id=$id, mountPath=$mountPath, allowedPrincipals=$allowedPrincipals]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'id'] = this.id;
      json[r'mountPath'] = this.mountPath;
      json[r'allowedPrincipals'] = this.allowedPrincipals;
    return json;
  }

  /// Returns a new [MediaLibraryFolder] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static MediaLibraryFolder? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'id'), 'Required key "MediaLibraryFolder[id]" is missing from JSON.');
        assert(json[r'id'] != null, 'Required key "MediaLibraryFolder[id]" has a null value in JSON.');
        assert(json.containsKey(r'mountPath'), 'Required key "MediaLibraryFolder[mountPath]" is missing from JSON.');
        assert(json[r'mountPath'] != null, 'Required key "MediaLibraryFolder[mountPath]" has a null value in JSON.');
        assert(json.containsKey(r'allowedPrincipals'), 'Required key "MediaLibraryFolder[allowedPrincipals]" is missing from JSON.');
        assert(json[r'allowedPrincipals'] != null, 'Required key "MediaLibraryFolder[allowedPrincipals]" has a null value in JSON.');
        return true;
      }());

      return MediaLibraryFolder(
        id: mapValueOfType<String>(json, r'id')!,
        mountPath: mapValueOfType<String>(json, r'mountPath')!,
        allowedPrincipals: json[r'allowedPrincipals'] is Iterable
            ? (json[r'allowedPrincipals'] as Iterable).cast<String>().toList(growable: false)
            : const [],
      );
    }
    return null;
  }

  static List<MediaLibraryFolder> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <MediaLibraryFolder>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = MediaLibraryFolder.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, MediaLibraryFolder> mapFromJson(dynamic json) {
    final map = <String, MediaLibraryFolder>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = MediaLibraryFolder.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of MediaLibraryFolder-objects as value to a dart map
  static Map<String, List<MediaLibraryFolder>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<MediaLibraryFolder>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = MediaLibraryFolder.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'id',
    'mountPath',
    'allowedPrincipals',
  };
}
