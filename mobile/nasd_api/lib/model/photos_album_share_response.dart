//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class PhotosAlbumShareResponse {
  /// Returns a new [PhotosAlbumShareResponse] instance.
  PhotosAlbumShareResponse({
    required this.album,
    required this.status,
  });

  PhotosAlbumView album;

  PhotosAlbumShareResponseStatusEnum status;

  @override
  bool operator ==(Object other) => identical(this, other) || other is PhotosAlbumShareResponse &&
    other.album == album &&
    other.status == status;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (album.hashCode) +
    (status.hashCode);

  @override
  String toString() => 'PhotosAlbumShareResponse[album=$album, status=$status]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'album'] = this.album;
      json[r'status'] = this.status;
    return json;
  }

  /// Returns a new [PhotosAlbumShareResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static PhotosAlbumShareResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'album'), 'Required key "PhotosAlbumShareResponse[album]" is missing from JSON.');
        assert(json[r'album'] != null, 'Required key "PhotosAlbumShareResponse[album]" has a null value in JSON.');
        assert(json.containsKey(r'status'), 'Required key "PhotosAlbumShareResponse[status]" is missing from JSON.');
        assert(json[r'status'] != null, 'Required key "PhotosAlbumShareResponse[status]" has a null value in JSON.');
        return true;
      }());

      return PhotosAlbumShareResponse(
        album: PhotosAlbumView.fromJson(json[r'album'])!,
        status: PhotosAlbumShareResponseStatusEnum.fromJson(json[r'status'])!,
      );
    }
    return null;
  }

  static List<PhotosAlbumShareResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PhotosAlbumShareResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PhotosAlbumShareResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, PhotosAlbumShareResponse> mapFromJson(dynamic json) {
    final map = <String, PhotosAlbumShareResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = PhotosAlbumShareResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of PhotosAlbumShareResponse-objects as value to a dart map
  static Map<String, List<PhotosAlbumShareResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<PhotosAlbumShareResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = PhotosAlbumShareResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'album',
    'status',
  };
}


enum PhotosAlbumShareResponseStatusEnum {
  success._(r'success'),
  duplicate._(r'duplicate'),
  notShared._(r'not_shared'),
  ;

  /// Instantiate a new enum with the provided value.
  const PhotosAlbumShareResponseStatusEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [PhotosAlbumShareResponseStatusEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static PhotosAlbumShareResponseStatusEnum? fromJson(dynamic value) => PhotosAlbumShareResponseStatusEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [PhotosAlbumShareResponseStatusEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<PhotosAlbumShareResponseStatusEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PhotosAlbumShareResponseStatusEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PhotosAlbumShareResponseStatusEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [PhotosAlbumShareResponseStatusEnum] to String,
/// and [decode] dynamic data back to [PhotosAlbumShareResponseStatusEnum].
class PhotosAlbumShareResponseStatusEnumTypeTransformer {
  factory PhotosAlbumShareResponseStatusEnumTypeTransformer() => _instance ??= const PhotosAlbumShareResponseStatusEnumTypeTransformer._();

  const PhotosAlbumShareResponseStatusEnumTypeTransformer._();

  String encode(PhotosAlbumShareResponseStatusEnum data) => data._value;

  /// Returns the instance of [PhotosAlbumShareResponseStatusEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  PhotosAlbumShareResponseStatusEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is PhotosAlbumShareResponseStatusEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'success': return PhotosAlbumShareResponseStatusEnum.success;
        case r'duplicate': return PhotosAlbumShareResponseStatusEnum.duplicate;
        case r'not_shared': return PhotosAlbumShareResponseStatusEnum.notShared;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static PhotosAlbumShareResponseStatusEnumTypeTransformer? _instance;
}
