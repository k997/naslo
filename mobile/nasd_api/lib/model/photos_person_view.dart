//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class PhotosPersonView {
  /// Returns a new [PhotosPersonView] instance.
  PhotosPersonView({
    required this.id,
    required this.name,
    required this.assetCount,
  });

  String id;

  String name;

  int assetCount;

  @override
  bool operator ==(Object other) => identical(this, other) || other is PhotosPersonView &&
    other.id == id &&
    other.name == name &&
    other.assetCount == assetCount;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (id.hashCode) +
    (name.hashCode) +
    (assetCount.hashCode);

  @override
  String toString() => 'PhotosPersonView[id=$id, name=$name, assetCount=$assetCount]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'id'] = this.id;
      json[r'name'] = this.name;
      json[r'assetCount'] = this.assetCount;
    return json;
  }

  /// Returns a new [PhotosPersonView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static PhotosPersonView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'id'), 'Required key "PhotosPersonView[id]" is missing from JSON.');
        assert(json[r'id'] != null, 'Required key "PhotosPersonView[id]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "PhotosPersonView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "PhotosPersonView[name]" has a null value in JSON.');
        assert(json.containsKey(r'assetCount'), 'Required key "PhotosPersonView[assetCount]" is missing from JSON.');
        assert(json[r'assetCount'] != null, 'Required key "PhotosPersonView[assetCount]" has a null value in JSON.');
        return true;
      }());

      return PhotosPersonView(
        id: mapValueOfType<String>(json, r'id')!,
        name: mapValueOfType<String>(json, r'name')!,
        assetCount: mapValueOfType<int>(json, r'assetCount')!,
      );
    }
    return null;
  }

  static List<PhotosPersonView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PhotosPersonView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PhotosPersonView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, PhotosPersonView> mapFromJson(dynamic json) {
    final map = <String, PhotosPersonView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = PhotosPersonView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of PhotosPersonView-objects as value to a dart map
  static Map<String, List<PhotosPersonView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<PhotosPersonView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = PhotosPersonView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'id',
    'name',
    'assetCount',
  };
}
