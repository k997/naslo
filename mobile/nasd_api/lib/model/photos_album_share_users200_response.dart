//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class PhotosAlbumShareUsers200Response {
  /// Returns a new [PhotosAlbumShareUsers200Response] instance.
  PhotosAlbumShareUsers200Response({
    this.users = const [],
  });

  List<PhotosAlbumShareUserView> users;

  @override
  bool operator ==(Object other) => identical(this, other) || other is PhotosAlbumShareUsers200Response &&
    _deepEquality.equals(other.users, users);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (users.hashCode);

  @override
  String toString() => 'PhotosAlbumShareUsers200Response[users=$users]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'users'] = this.users;
    return json;
  }

  /// Returns a new [PhotosAlbumShareUsers200Response] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static PhotosAlbumShareUsers200Response? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'users'), 'Required key "PhotosAlbumShareUsers200Response[users]" is missing from JSON.');
        assert(json[r'users'] != null, 'Required key "PhotosAlbumShareUsers200Response[users]" has a null value in JSON.');
        return true;
      }());

      return PhotosAlbumShareUsers200Response(
        users: PhotosAlbumShareUserView.listFromJson(json[r'users']),
      );
    }
    return null;
  }

  static List<PhotosAlbumShareUsers200Response> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PhotosAlbumShareUsers200Response>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PhotosAlbumShareUsers200Response.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, PhotosAlbumShareUsers200Response> mapFromJson(dynamic json) {
    final map = <String, PhotosAlbumShareUsers200Response>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = PhotosAlbumShareUsers200Response.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of PhotosAlbumShareUsers200Response-objects as value to a dart map
  static Map<String, List<PhotosAlbumShareUsers200Response>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<PhotosAlbumShareUsers200Response>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = PhotosAlbumShareUsers200Response.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'users',
  };
}
