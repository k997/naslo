//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class PhotosLibraryView {
  /// Returns a new [PhotosLibraryView] instance.
  PhotosLibraryView({
    required this.id,
    required this.name,
    required this.ownerId,
    this.importPaths = const [],
    this.exclusionPatterns = const [],
    required this.assetCount,
  });

  String id;

  String name;

  String ownerId;

  List<String> importPaths;

  List<String> exclusionPatterns;

  int assetCount;

  @override
  bool operator ==(Object other) => identical(this, other) || other is PhotosLibraryView &&
    other.id == id &&
    other.name == name &&
    other.ownerId == ownerId &&
    _deepEquality.equals(other.importPaths, importPaths) &&
    _deepEquality.equals(other.exclusionPatterns, exclusionPatterns) &&
    other.assetCount == assetCount;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (id.hashCode) +
    (name.hashCode) +
    (ownerId.hashCode) +
    (importPaths.hashCode) +
    (exclusionPatterns.hashCode) +
    (assetCount.hashCode);

  @override
  String toString() => 'PhotosLibraryView[id=$id, name=$name, ownerId=$ownerId, importPaths=$importPaths, exclusionPatterns=$exclusionPatterns, assetCount=$assetCount]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'id'] = this.id;
      json[r'name'] = this.name;
      json[r'ownerId'] = this.ownerId;
      json[r'importPaths'] = this.importPaths;
      json[r'exclusionPatterns'] = this.exclusionPatterns;
      json[r'assetCount'] = this.assetCount;
    return json;
  }

  /// Returns a new [PhotosLibraryView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static PhotosLibraryView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'id'), 'Required key "PhotosLibraryView[id]" is missing from JSON.');
        assert(json[r'id'] != null, 'Required key "PhotosLibraryView[id]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "PhotosLibraryView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "PhotosLibraryView[name]" has a null value in JSON.');
        assert(json.containsKey(r'ownerId'), 'Required key "PhotosLibraryView[ownerId]" is missing from JSON.');
        assert(json[r'ownerId'] != null, 'Required key "PhotosLibraryView[ownerId]" has a null value in JSON.');
        assert(json.containsKey(r'importPaths'), 'Required key "PhotosLibraryView[importPaths]" is missing from JSON.');
        assert(json[r'importPaths'] != null, 'Required key "PhotosLibraryView[importPaths]" has a null value in JSON.');
        assert(json.containsKey(r'assetCount'), 'Required key "PhotosLibraryView[assetCount]" is missing from JSON.');
        assert(json[r'assetCount'] != null, 'Required key "PhotosLibraryView[assetCount]" has a null value in JSON.');
        return true;
      }());

      return PhotosLibraryView(
        id: mapValueOfType<String>(json, r'id')!,
        name: mapValueOfType<String>(json, r'name')!,
        ownerId: mapValueOfType<String>(json, r'ownerId')!,
        importPaths: json[r'importPaths'] is Iterable
            ? (json[r'importPaths'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        exclusionPatterns: json[r'exclusionPatterns'] is Iterable
            ? (json[r'exclusionPatterns'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        assetCount: mapValueOfType<int>(json, r'assetCount')!,
      );
    }
    return null;
  }

  static List<PhotosLibraryView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PhotosLibraryView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PhotosLibraryView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, PhotosLibraryView> mapFromJson(dynamic json) {
    final map = <String, PhotosLibraryView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = PhotosLibraryView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of PhotosLibraryView-objects as value to a dart map
  static Map<String, List<PhotosLibraryView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<PhotosLibraryView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = PhotosLibraryView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'id',
    'name',
    'ownerId',
    'importPaths',
    'assetCount',
  };
}
