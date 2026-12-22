//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class PhotosTrashRestoreRequest {
  /// Returns a new [PhotosTrashRestoreRequest] instance.
  PhotosTrashRestoreRequest({
    this.assetIds = const [],
  });

  List<String> assetIds;

  @override
  bool operator ==(Object other) => identical(this, other) || other is PhotosTrashRestoreRequest &&
    _deepEquality.equals(other.assetIds, assetIds);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (assetIds.hashCode);

  @override
  String toString() => 'PhotosTrashRestoreRequest[assetIds=$assetIds]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'assetIds'] = this.assetIds;
    return json;
  }

  /// Returns a new [PhotosTrashRestoreRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static PhotosTrashRestoreRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'assetIds'), 'Required key "PhotosTrashRestoreRequest[assetIds]" is missing from JSON.');
        assert(json[r'assetIds'] != null, 'Required key "PhotosTrashRestoreRequest[assetIds]" has a null value in JSON.');
        return true;
      }());

      return PhotosTrashRestoreRequest(
        assetIds: json[r'assetIds'] is Iterable
            ? (json[r'assetIds'] as Iterable).cast<String>().toList(growable: false)
            : const [],
      );
    }
    return null;
  }

  static List<PhotosTrashRestoreRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PhotosTrashRestoreRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PhotosTrashRestoreRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, PhotosTrashRestoreRequest> mapFromJson(dynamic json) {
    final map = <String, PhotosTrashRestoreRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = PhotosTrashRestoreRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of PhotosTrashRestoreRequest-objects as value to a dart map
  static Map<String, List<PhotosTrashRestoreRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<PhotosTrashRestoreRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = PhotosTrashRestoreRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'assetIds',
  };
}
