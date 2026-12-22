//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class PhotosUploadCheckRequestAssetsInner {
  /// Returns a new [PhotosUploadCheckRequestAssetsInner] instance.
  PhotosUploadCheckRequestAssetsInner({
    required this.id,
    required this.checksum,
  });

  String id;

  /// SHA-1 hex(40 位)
  String checksum;

  @override
  bool operator ==(Object other) => identical(this, other) || other is PhotosUploadCheckRequestAssetsInner &&
    other.id == id &&
    other.checksum == checksum;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (id.hashCode) +
    (checksum.hashCode);

  @override
  String toString() => 'PhotosUploadCheckRequestAssetsInner[id=$id, checksum=$checksum]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'id'] = this.id;
      json[r'checksum'] = this.checksum;
    return json;
  }

  /// Returns a new [PhotosUploadCheckRequestAssetsInner] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static PhotosUploadCheckRequestAssetsInner? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'id'), 'Required key "PhotosUploadCheckRequestAssetsInner[id]" is missing from JSON.');
        assert(json[r'id'] != null, 'Required key "PhotosUploadCheckRequestAssetsInner[id]" has a null value in JSON.');
        assert(json.containsKey(r'checksum'), 'Required key "PhotosUploadCheckRequestAssetsInner[checksum]" is missing from JSON.');
        assert(json[r'checksum'] != null, 'Required key "PhotosUploadCheckRequestAssetsInner[checksum]" has a null value in JSON.');
        return true;
      }());

      return PhotosUploadCheckRequestAssetsInner(
        id: mapValueOfType<String>(json, r'id')!,
        checksum: mapValueOfType<String>(json, r'checksum')!,
      );
    }
    return null;
  }

  static List<PhotosUploadCheckRequestAssetsInner> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PhotosUploadCheckRequestAssetsInner>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PhotosUploadCheckRequestAssetsInner.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, PhotosUploadCheckRequestAssetsInner> mapFromJson(dynamic json) {
    final map = <String, PhotosUploadCheckRequestAssetsInner>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = PhotosUploadCheckRequestAssetsInner.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of PhotosUploadCheckRequestAssetsInner-objects as value to a dart map
  static Map<String, List<PhotosUploadCheckRequestAssetsInner>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<PhotosUploadCheckRequestAssetsInner>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = PhotosUploadCheckRequestAssetsInner.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'id',
    'checksum',
  };
}
