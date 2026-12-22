//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class PhotosUploadCheckRequest {
  /// Returns a new [PhotosUploadCheckRequest] instance.
  PhotosUploadCheckRequest({
    this.assets = const [],
  });

  List<PhotosUploadCheckRequestAssetsInner> assets;

  @override
  bool operator ==(Object other) => identical(this, other) || other is PhotosUploadCheckRequest &&
    _deepEquality.equals(other.assets, assets);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (assets.hashCode);

  @override
  String toString() => 'PhotosUploadCheckRequest[assets=$assets]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'assets'] = this.assets;
    return json;
  }

  /// Returns a new [PhotosUploadCheckRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static PhotosUploadCheckRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'assets'), 'Required key "PhotosUploadCheckRequest[assets]" is missing from JSON.');
        assert(json[r'assets'] != null, 'Required key "PhotosUploadCheckRequest[assets]" has a null value in JSON.');
        return true;
      }());

      return PhotosUploadCheckRequest(
        assets: PhotosUploadCheckRequestAssetsInner.listFromJson(json[r'assets']),
      );
    }
    return null;
  }

  static List<PhotosUploadCheckRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PhotosUploadCheckRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PhotosUploadCheckRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, PhotosUploadCheckRequest> mapFromJson(dynamic json) {
    final map = <String, PhotosUploadCheckRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = PhotosUploadCheckRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of PhotosUploadCheckRequest-objects as value to a dart map
  static Map<String, List<PhotosUploadCheckRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<PhotosUploadCheckRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = PhotosUploadCheckRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'assets',
  };
}
