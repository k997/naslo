//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class PhotosAlbumShareRequest {
  /// Returns a new [PhotosAlbumShareRequest] instance.
  PhotosAlbumShareRequest({
    required this.userId,
    required this.role,
  });

  /// Naslo principal UID
  String userId;

  /// Immich v3.2.4 AlbumUserRole; owner is reserved for the album owner
  PhotosAlbumShareRequestRoleEnum role;

  @override
  bool operator ==(Object other) => identical(this, other) || other is PhotosAlbumShareRequest &&
    other.userId == userId &&
    other.role == role;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (userId.hashCode) +
    (role.hashCode);

  @override
  String toString() => 'PhotosAlbumShareRequest[userId=$userId, role=$role]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'userId'] = this.userId;
      json[r'role'] = this.role;
    return json;
  }

  /// Returns a new [PhotosAlbumShareRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static PhotosAlbumShareRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'userId'), 'Required key "PhotosAlbumShareRequest[userId]" is missing from JSON.');
        assert(json[r'userId'] != null, 'Required key "PhotosAlbumShareRequest[userId]" has a null value in JSON.');
        assert(json.containsKey(r'role'), 'Required key "PhotosAlbumShareRequest[role]" is missing from JSON.');
        assert(json[r'role'] != null, 'Required key "PhotosAlbumShareRequest[role]" has a null value in JSON.');
        return true;
      }());

      return PhotosAlbumShareRequest(
        userId: mapValueOfType<String>(json, r'userId')!,
        role: PhotosAlbumShareRequestRoleEnum.fromJson(json[r'role'])!,
      );
    }
    return null;
  }

  static List<PhotosAlbumShareRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PhotosAlbumShareRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PhotosAlbumShareRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, PhotosAlbumShareRequest> mapFromJson(dynamic json) {
    final map = <String, PhotosAlbumShareRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = PhotosAlbumShareRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of PhotosAlbumShareRequest-objects as value to a dart map
  static Map<String, List<PhotosAlbumShareRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<PhotosAlbumShareRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = PhotosAlbumShareRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'userId',
    'role',
  };
}

/// Immich v3.2.4 AlbumUserRole; owner is reserved for the album owner
enum PhotosAlbumShareRequestRoleEnum {
  editor._(r'editor'),
  viewer._(r'viewer'),
  ;

  /// Instantiate a new enum with the provided value.
  const PhotosAlbumShareRequestRoleEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [PhotosAlbumShareRequestRoleEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static PhotosAlbumShareRequestRoleEnum? fromJson(dynamic value) => PhotosAlbumShareRequestRoleEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [PhotosAlbumShareRequestRoleEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<PhotosAlbumShareRequestRoleEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PhotosAlbumShareRequestRoleEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PhotosAlbumShareRequestRoleEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [PhotosAlbumShareRequestRoleEnum] to String,
/// and [decode] dynamic data back to [PhotosAlbumShareRequestRoleEnum].
class PhotosAlbumShareRequestRoleEnumTypeTransformer {
  factory PhotosAlbumShareRequestRoleEnumTypeTransformer() => _instance ??= const PhotosAlbumShareRequestRoleEnumTypeTransformer._();

  const PhotosAlbumShareRequestRoleEnumTypeTransformer._();

  String encode(PhotosAlbumShareRequestRoleEnum data) => data._value;

  /// Returns the instance of [PhotosAlbumShareRequestRoleEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  PhotosAlbumShareRequestRoleEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is PhotosAlbumShareRequestRoleEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'editor': return PhotosAlbumShareRequestRoleEnum.editor;
        case r'viewer': return PhotosAlbumShareRequestRoleEnum.viewer;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static PhotosAlbumShareRequestRoleEnumTypeTransformer? _instance;
}
