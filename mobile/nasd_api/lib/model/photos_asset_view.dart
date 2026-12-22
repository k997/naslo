//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class PhotosAssetView {
  /// Returns a new [PhotosAssetView] instance.
  PhotosAssetView({
    required this.id,
    required this.type,
    this.originalFileName,
    this.fileCreatedAt,
    this.fileModifiedAt,
    this.duration,
    required this.isFavorite,
    required this.isTrashed,
    required this.isArchived,
    this.takenAt,
    this.city,
    this.country,
    this.description,
    this.ocr,
    this.people = const [],
  });

  String id;

  String type;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? originalFileName;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? fileCreatedAt;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? fileModifiedAt;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? duration;

  bool isFavorite;

  /// 回收站事实(naslo-6xx.18)
  bool isTrashed;

  /// 归档事实(naslo-6xx.18)
  bool isArchived;

  /// 拍摄时间
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? takenAt;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? city;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? country;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? description;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? ocr;

  List<PhotosPersonRef> people;

  @override
  bool operator ==(Object other) => identical(this, other) || other is PhotosAssetView &&
    other.id == id &&
    other.type == type &&
    other.originalFileName == originalFileName &&
    other.fileCreatedAt == fileCreatedAt &&
    other.fileModifiedAt == fileModifiedAt &&
    other.duration == duration &&
    other.isFavorite == isFavorite &&
    other.isTrashed == isTrashed &&
    other.isArchived == isArchived &&
    other.takenAt == takenAt &&
    other.city == city &&
    other.country == country &&
    other.description == description &&
    other.ocr == ocr &&
    _deepEquality.equals(other.people, people);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (id.hashCode) +
    (type.hashCode) +
    (originalFileName == null ? 0 : originalFileName!.hashCode) +
    (fileCreatedAt == null ? 0 : fileCreatedAt!.hashCode) +
    (fileModifiedAt == null ? 0 : fileModifiedAt!.hashCode) +
    (duration == null ? 0 : duration!.hashCode) +
    (isFavorite.hashCode) +
    (isTrashed.hashCode) +
    (isArchived.hashCode) +
    (takenAt == null ? 0 : takenAt!.hashCode) +
    (city == null ? 0 : city!.hashCode) +
    (country == null ? 0 : country!.hashCode) +
    (description == null ? 0 : description!.hashCode) +
    (ocr == null ? 0 : ocr!.hashCode) +
    (people.hashCode);

  @override
  String toString() => 'PhotosAssetView[id=$id, type=$type, originalFileName=$originalFileName, fileCreatedAt=$fileCreatedAt, fileModifiedAt=$fileModifiedAt, duration=$duration, isFavorite=$isFavorite, isTrashed=$isTrashed, isArchived=$isArchived, takenAt=$takenAt, city=$city, country=$country, description=$description, ocr=$ocr, people=$people]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'id'] = this.id;
      json[r'type'] = this.type;
    if (this.originalFileName != null) {
      json[r'originalFileName'] = this.originalFileName;
    } else {
      json[r'originalFileName'] = null;
    }
    if (this.fileCreatedAt != null) {
      json[r'fileCreatedAt'] = this.fileCreatedAt;
    } else {
      json[r'fileCreatedAt'] = null;
    }
    if (this.fileModifiedAt != null) {
      json[r'fileModifiedAt'] = this.fileModifiedAt;
    } else {
      json[r'fileModifiedAt'] = null;
    }
    if (this.duration != null) {
      json[r'duration'] = this.duration;
    } else {
      json[r'duration'] = null;
    }
      json[r'isFavorite'] = this.isFavorite;
      json[r'isTrashed'] = this.isTrashed;
      json[r'isArchived'] = this.isArchived;
    if (this.takenAt != null) {
      json[r'takenAt'] = this.takenAt;
    } else {
      json[r'takenAt'] = null;
    }
    if (this.city != null) {
      json[r'city'] = this.city;
    } else {
      json[r'city'] = null;
    }
    if (this.country != null) {
      json[r'country'] = this.country;
    } else {
      json[r'country'] = null;
    }
    if (this.description != null) {
      json[r'description'] = this.description;
    } else {
      json[r'description'] = null;
    }
    if (this.ocr != null) {
      json[r'ocr'] = this.ocr;
    } else {
      json[r'ocr'] = null;
    }
      json[r'people'] = this.people;
    return json;
  }

  /// Returns a new [PhotosAssetView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static PhotosAssetView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'id'), 'Required key "PhotosAssetView[id]" is missing from JSON.');
        assert(json[r'id'] != null, 'Required key "PhotosAssetView[id]" has a null value in JSON.');
        assert(json.containsKey(r'type'), 'Required key "PhotosAssetView[type]" is missing from JSON.');
        assert(json[r'type'] != null, 'Required key "PhotosAssetView[type]" has a null value in JSON.');
        assert(json.containsKey(r'isFavorite'), 'Required key "PhotosAssetView[isFavorite]" is missing from JSON.');
        assert(json[r'isFavorite'] != null, 'Required key "PhotosAssetView[isFavorite]" has a null value in JSON.');
        assert(json.containsKey(r'isTrashed'), 'Required key "PhotosAssetView[isTrashed]" is missing from JSON.');
        assert(json[r'isTrashed'] != null, 'Required key "PhotosAssetView[isTrashed]" has a null value in JSON.');
        assert(json.containsKey(r'isArchived'), 'Required key "PhotosAssetView[isArchived]" is missing from JSON.');
        assert(json[r'isArchived'] != null, 'Required key "PhotosAssetView[isArchived]" has a null value in JSON.');
        return true;
      }());

      return PhotosAssetView(
        id: mapValueOfType<String>(json, r'id')!,
        type: mapValueOfType<String>(json, r'type')!,
        originalFileName: mapValueOfType<String>(json, r'originalFileName'),
        fileCreatedAt: mapValueOfType<String>(json, r'fileCreatedAt'),
        fileModifiedAt: mapValueOfType<String>(json, r'fileModifiedAt'),
        duration: mapValueOfType<String>(json, r'duration'),
        isFavorite: mapValueOfType<bool>(json, r'isFavorite')!,
        isTrashed: mapValueOfType<bool>(json, r'isTrashed')!,
        isArchived: mapValueOfType<bool>(json, r'isArchived')!,
        takenAt: mapValueOfType<String>(json, r'takenAt'),
        city: mapValueOfType<String>(json, r'city'),
        country: mapValueOfType<String>(json, r'country'),
        description: mapValueOfType<String>(json, r'description'),
        ocr: mapValueOfType<String>(json, r'ocr'),
        people: PhotosPersonRef.listFromJson(json[r'people']),
      );
    }
    return null;
  }

  static List<PhotosAssetView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PhotosAssetView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PhotosAssetView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, PhotosAssetView> mapFromJson(dynamic json) {
    final map = <String, PhotosAssetView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = PhotosAssetView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of PhotosAssetView-objects as value to a dart map
  static Map<String, List<PhotosAssetView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<PhotosAssetView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = PhotosAssetView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'id',
    'type',
    'isFavorite',
    'isTrashed',
    'isArchived',
  };
}
