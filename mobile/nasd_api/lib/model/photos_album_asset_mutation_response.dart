//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class PhotosAlbumAssetMutationResponse {
  /// Returns a new [PhotosAlbumAssetMutationResponse] instance.
  PhotosAlbumAssetMutationResponse({
    required this.album,
    this.results = const [],
  });

  PhotosAlbumView album;

  List<PhotosAlbumAssetMutationResult> results;

  @override
  bool operator ==(Object other) => identical(this, other) || other is PhotosAlbumAssetMutationResponse &&
    other.album == album &&
    _deepEquality.equals(other.results, results);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (album.hashCode) +
    (results.hashCode);

  @override
  String toString() => 'PhotosAlbumAssetMutationResponse[album=$album, results=$results]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'album'] = this.album;
      json[r'results'] = this.results;
    return json;
  }

  /// Returns a new [PhotosAlbumAssetMutationResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static PhotosAlbumAssetMutationResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'album'), 'Required key "PhotosAlbumAssetMutationResponse[album]" is missing from JSON.');
        assert(json[r'album'] != null, 'Required key "PhotosAlbumAssetMutationResponse[album]" has a null value in JSON.');
        assert(json.containsKey(r'results'), 'Required key "PhotosAlbumAssetMutationResponse[results]" is missing from JSON.');
        assert(json[r'results'] != null, 'Required key "PhotosAlbumAssetMutationResponse[results]" has a null value in JSON.');
        return true;
      }());

      return PhotosAlbumAssetMutationResponse(
        album: PhotosAlbumView.fromJson(json[r'album'])!,
        results: PhotosAlbumAssetMutationResult.listFromJson(json[r'results']),
      );
    }
    return null;
  }

  static List<PhotosAlbumAssetMutationResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PhotosAlbumAssetMutationResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PhotosAlbumAssetMutationResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, PhotosAlbumAssetMutationResponse> mapFromJson(dynamic json) {
    final map = <String, PhotosAlbumAssetMutationResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = PhotosAlbumAssetMutationResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of PhotosAlbumAssetMutationResponse-objects as value to a dart map
  static Map<String, List<PhotosAlbumAssetMutationResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<PhotosAlbumAssetMutationResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = PhotosAlbumAssetMutationResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'album',
    'results',
  };
}
