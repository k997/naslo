//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class PhotosAlbumMemberView {
  /// Returns a new [PhotosAlbumMemberView] instance.
  PhotosAlbumMemberView({
    required this.userId,
    required this.name,
    required this.role,
  });

  /// Naslo principal UID
  String userId;

  /// Naslo display name
  String name;

  /// Immich v3.2.4 AlbumUserRole reflected after Naslo identity mapping
  PhotosAlbumMemberViewRoleEnum role;

  @override
  bool operator ==(Object other) => identical(this, other) || other is PhotosAlbumMemberView &&
    other.userId == userId &&
    other.name == name &&
    other.role == role;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (userId.hashCode) +
    (name.hashCode) +
    (role.hashCode);

  @override
  String toString() => 'PhotosAlbumMemberView[userId=$userId, name=$name, role=$role]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'userId'] = this.userId;
      json[r'name'] = this.name;
      json[r'role'] = this.role;
    return json;
  }

  /// Returns a new [PhotosAlbumMemberView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static PhotosAlbumMemberView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'userId'), 'Required key "PhotosAlbumMemberView[userId]" is missing from JSON.');
        assert(json[r'userId'] != null, 'Required key "PhotosAlbumMemberView[userId]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "PhotosAlbumMemberView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "PhotosAlbumMemberView[name]" has a null value in JSON.');
        assert(json.containsKey(r'role'), 'Required key "PhotosAlbumMemberView[role]" is missing from JSON.');
        assert(json[r'role'] != null, 'Required key "PhotosAlbumMemberView[role]" has a null value in JSON.');
        return true;
      }());

      return PhotosAlbumMemberView(
        userId: mapValueOfType<String>(json, r'userId')!,
        name: mapValueOfType<String>(json, r'name')!,
        role: PhotosAlbumMemberViewRoleEnum.fromJson(json[r'role'])!,
      );
    }
    return null;
  }

  static List<PhotosAlbumMemberView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PhotosAlbumMemberView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PhotosAlbumMemberView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, PhotosAlbumMemberView> mapFromJson(dynamic json) {
    final map = <String, PhotosAlbumMemberView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = PhotosAlbumMemberView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of PhotosAlbumMemberView-objects as value to a dart map
  static Map<String, List<PhotosAlbumMemberView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<PhotosAlbumMemberView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = PhotosAlbumMemberView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'userId',
    'name',
    'role',
  };
}

/// Immich v3.2.4 AlbumUserRole reflected after Naslo identity mapping
enum PhotosAlbumMemberViewRoleEnum {
  owner._(r'owner'),
  editor._(r'editor'),
  viewer._(r'viewer'),
  ;

  /// Instantiate a new enum with the provided value.
  const PhotosAlbumMemberViewRoleEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [PhotosAlbumMemberViewRoleEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static PhotosAlbumMemberViewRoleEnum? fromJson(dynamic value) => PhotosAlbumMemberViewRoleEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [PhotosAlbumMemberViewRoleEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<PhotosAlbumMemberViewRoleEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PhotosAlbumMemberViewRoleEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PhotosAlbumMemberViewRoleEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [PhotosAlbumMemberViewRoleEnum] to String,
/// and [decode] dynamic data back to [PhotosAlbumMemberViewRoleEnum].
class PhotosAlbumMemberViewRoleEnumTypeTransformer {
  factory PhotosAlbumMemberViewRoleEnumTypeTransformer() => _instance ??= const PhotosAlbumMemberViewRoleEnumTypeTransformer._();

  const PhotosAlbumMemberViewRoleEnumTypeTransformer._();

  String encode(PhotosAlbumMemberViewRoleEnum data) => data._value;

  /// Returns the instance of [PhotosAlbumMemberViewRoleEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  PhotosAlbumMemberViewRoleEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is PhotosAlbumMemberViewRoleEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'owner': return PhotosAlbumMemberViewRoleEnum.owner;
        case r'editor': return PhotosAlbumMemberViewRoleEnum.editor;
        case r'viewer': return PhotosAlbumMemberViewRoleEnum.viewer;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static PhotosAlbumMemberViewRoleEnumTypeTransformer? _instance;
}
