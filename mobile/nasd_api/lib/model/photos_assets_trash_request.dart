//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class PhotosAssetsTrashRequest {
  /// Returns a new [PhotosAssetsTrashRequest] instance.
  PhotosAssetsTrashRequest({
    this.ids = const [],
  });

  /// 至少一项,否则 422
  List<String> ids;

  @override
  bool operator ==(Object other) => identical(this, other) || other is PhotosAssetsTrashRequest &&
    _deepEquality.equals(other.ids, ids);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (ids.hashCode);

  @override
  String toString() => 'PhotosAssetsTrashRequest[ids=$ids]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'ids'] = this.ids;
    return json;
  }

  /// Returns a new [PhotosAssetsTrashRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static PhotosAssetsTrashRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'ids'), 'Required key "PhotosAssetsTrashRequest[ids]" is missing from JSON.');
        assert(json[r'ids'] != null, 'Required key "PhotosAssetsTrashRequest[ids]" has a null value in JSON.');
        return true;
      }());

      return PhotosAssetsTrashRequest(
        ids: json[r'ids'] is Iterable
            ? (json[r'ids'] as Iterable).cast<String>().toList(growable: false)
            : const [],
      );
    }
    return null;
  }

  static List<PhotosAssetsTrashRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PhotosAssetsTrashRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PhotosAssetsTrashRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, PhotosAssetsTrashRequest> mapFromJson(dynamic json) {
    final map = <String, PhotosAssetsTrashRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = PhotosAssetsTrashRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of PhotosAssetsTrashRequest-objects as value to a dart map
  static Map<String, List<PhotosAssetsTrashRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<PhotosAssetsTrashRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = PhotosAssetsTrashRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'ids',
  };
}
