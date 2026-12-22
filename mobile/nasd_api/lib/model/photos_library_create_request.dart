//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class PhotosLibraryCreateRequest {
  /// Returns a new [PhotosLibraryCreateRequest] instance.
  PhotosLibraryCreateRequest({
    required this.name,
    required this.folderId,
    this.exclusionPatterns = const [],
  });

  String name;

  String folderId;

  List<String> exclusionPatterns;

  @override
  bool operator ==(Object other) => identical(this, other) || other is PhotosLibraryCreateRequest &&
    other.name == name &&
    other.folderId == folderId &&
    _deepEquality.equals(other.exclusionPatterns, exclusionPatterns);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (name.hashCode) +
    (folderId.hashCode) +
    (exclusionPatterns.hashCode);

  @override
  String toString() => 'PhotosLibraryCreateRequest[name=$name, folderId=$folderId, exclusionPatterns=$exclusionPatterns]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'name'] = this.name;
      json[r'folderId'] = this.folderId;
      json[r'exclusionPatterns'] = this.exclusionPatterns;
    return json;
  }

  /// Returns a new [PhotosLibraryCreateRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static PhotosLibraryCreateRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'name'), 'Required key "PhotosLibraryCreateRequest[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "PhotosLibraryCreateRequest[name]" has a null value in JSON.');
        assert(json.containsKey(r'folderId'), 'Required key "PhotosLibraryCreateRequest[folderId]" is missing from JSON.');
        assert(json[r'folderId'] != null, 'Required key "PhotosLibraryCreateRequest[folderId]" has a null value in JSON.');
        return true;
      }());

      return PhotosLibraryCreateRequest(
        name: mapValueOfType<String>(json, r'name')!,
        folderId: mapValueOfType<String>(json, r'folderId')!,
        exclusionPatterns: json[r'exclusionPatterns'] is Iterable
            ? (json[r'exclusionPatterns'] as Iterable).cast<String>().toList(growable: false)
            : const [],
      );
    }
    return null;
  }

  static List<PhotosLibraryCreateRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PhotosLibraryCreateRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PhotosLibraryCreateRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, PhotosLibraryCreateRequest> mapFromJson(dynamic json) {
    final map = <String, PhotosLibraryCreateRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = PhotosLibraryCreateRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of PhotosLibraryCreateRequest-objects as value to a dart map
  static Map<String, List<PhotosLibraryCreateRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<PhotosLibraryCreateRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = PhotosLibraryCreateRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'name',
    'folderId',
  };
}
