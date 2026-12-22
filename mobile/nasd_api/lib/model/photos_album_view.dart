//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class PhotosAlbumView {
  /// Returns a new [PhotosAlbumView] instance.
  PhotosAlbumView({
    required this.id,
    required this.name,
    this.description,
    required this.assetCount,
    this.ownerId,
    this.ownerName,
    required this.shared,
    required this.canManageSharing,
    this.members = const [],
  });

  String id;

  String name;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? description;

  int assetCount;

  /// Naslo principal UID
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? ownerId;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? ownerName;

  bool shared;

  bool canManageSharing;

  List<PhotosAlbumMemberView> members;

  @override
  bool operator ==(Object other) => identical(this, other) || other is PhotosAlbumView &&
    other.id == id &&
    other.name == name &&
    other.description == description &&
    other.assetCount == assetCount &&
    other.ownerId == ownerId &&
    other.ownerName == ownerName &&
    other.shared == shared &&
    other.canManageSharing == canManageSharing &&
    _deepEquality.equals(other.members, members);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (id.hashCode) +
    (name.hashCode) +
    (description == null ? 0 : description!.hashCode) +
    (assetCount.hashCode) +
    (ownerId == null ? 0 : ownerId!.hashCode) +
    (ownerName == null ? 0 : ownerName!.hashCode) +
    (shared.hashCode) +
    (canManageSharing.hashCode) +
    (members.hashCode);

  @override
  String toString() => 'PhotosAlbumView[id=$id, name=$name, description=$description, assetCount=$assetCount, ownerId=$ownerId, ownerName=$ownerName, shared=$shared, canManageSharing=$canManageSharing, members=$members]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'id'] = this.id;
      json[r'name'] = this.name;
    if (this.description != null) {
      json[r'description'] = this.description;
    } else {
      json[r'description'] = null;
    }
      json[r'assetCount'] = this.assetCount;
    if (this.ownerId != null) {
      json[r'ownerId'] = this.ownerId;
    } else {
      json[r'ownerId'] = null;
    }
    if (this.ownerName != null) {
      json[r'ownerName'] = this.ownerName;
    } else {
      json[r'ownerName'] = null;
    }
      json[r'shared'] = this.shared;
      json[r'canManageSharing'] = this.canManageSharing;
      json[r'members'] = this.members;
    return json;
  }

  /// Returns a new [PhotosAlbumView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static PhotosAlbumView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'id'), 'Required key "PhotosAlbumView[id]" is missing from JSON.');
        assert(json[r'id'] != null, 'Required key "PhotosAlbumView[id]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "PhotosAlbumView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "PhotosAlbumView[name]" has a null value in JSON.');
        assert(json.containsKey(r'assetCount'), 'Required key "PhotosAlbumView[assetCount]" is missing from JSON.');
        assert(json[r'assetCount'] != null, 'Required key "PhotosAlbumView[assetCount]" has a null value in JSON.');
        assert(json.containsKey(r'shared'), 'Required key "PhotosAlbumView[shared]" is missing from JSON.');
        assert(json[r'shared'] != null, 'Required key "PhotosAlbumView[shared]" has a null value in JSON.');
        assert(json.containsKey(r'canManageSharing'), 'Required key "PhotosAlbumView[canManageSharing]" is missing from JSON.');
        assert(json[r'canManageSharing'] != null, 'Required key "PhotosAlbumView[canManageSharing]" has a null value in JSON.');
        assert(json.containsKey(r'members'), 'Required key "PhotosAlbumView[members]" is missing from JSON.');
        assert(json[r'members'] != null, 'Required key "PhotosAlbumView[members]" has a null value in JSON.');
        return true;
      }());

      return PhotosAlbumView(
        id: mapValueOfType<String>(json, r'id')!,
        name: mapValueOfType<String>(json, r'name')!,
        description: mapValueOfType<String>(json, r'description'),
        assetCount: mapValueOfType<int>(json, r'assetCount')!,
        ownerId: mapValueOfType<String>(json, r'ownerId'),
        ownerName: mapValueOfType<String>(json, r'ownerName'),
        shared: mapValueOfType<bool>(json, r'shared')!,
        canManageSharing: mapValueOfType<bool>(json, r'canManageSharing')!,
        members: PhotosAlbumMemberView.listFromJson(json[r'members']),
      );
    }
    return null;
  }

  static List<PhotosAlbumView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PhotosAlbumView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PhotosAlbumView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, PhotosAlbumView> mapFromJson(dynamic json) {
    final map = <String, PhotosAlbumView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = PhotosAlbumView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of PhotosAlbumView-objects as value to a dart map
  static Map<String, List<PhotosAlbumView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<PhotosAlbumView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = PhotosAlbumView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'id',
    'name',
    'assetCount',
    'shared',
    'canManageSharing',
    'members',
  };
}
