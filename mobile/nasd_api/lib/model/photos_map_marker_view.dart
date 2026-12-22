//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class PhotosMapMarkerView {
  /// Returns a new [PhotosMapMarkerView] instance.
  PhotosMapMarkerView({
    required this.assetId,
    required this.lat,
    required this.lng,
    this.city,
  });

  String assetId;

  double lat;

  double lng;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? city;

  @override
  bool operator ==(Object other) => identical(this, other) || other is PhotosMapMarkerView &&
    other.assetId == assetId &&
    other.lat == lat &&
    other.lng == lng &&
    other.city == city;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (assetId.hashCode) +
    (lat.hashCode) +
    (lng.hashCode) +
    (city == null ? 0 : city!.hashCode);

  @override
  String toString() => 'PhotosMapMarkerView[assetId=$assetId, lat=$lat, lng=$lng, city=$city]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'assetId'] = this.assetId;
      json[r'lat'] = this.lat;
      json[r'lng'] = this.lng;
    if (this.city != null) {
      json[r'city'] = this.city;
    } else {
      json[r'city'] = null;
    }
    return json;
  }

  /// Returns a new [PhotosMapMarkerView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static PhotosMapMarkerView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'assetId'), 'Required key "PhotosMapMarkerView[assetId]" is missing from JSON.');
        assert(json[r'assetId'] != null, 'Required key "PhotosMapMarkerView[assetId]" has a null value in JSON.');
        assert(json.containsKey(r'lat'), 'Required key "PhotosMapMarkerView[lat]" is missing from JSON.');
        assert(json[r'lat'] != null, 'Required key "PhotosMapMarkerView[lat]" has a null value in JSON.');
        assert(json.containsKey(r'lng'), 'Required key "PhotosMapMarkerView[lng]" is missing from JSON.');
        assert(json[r'lng'] != null, 'Required key "PhotosMapMarkerView[lng]" has a null value in JSON.');
        return true;
      }());

      return PhotosMapMarkerView(
        assetId: mapValueOfType<String>(json, r'assetId')!,
        lat: mapValueOfType<double>(json, r'lat')!,
        lng: mapValueOfType<double>(json, r'lng')!,
        city: mapValueOfType<String>(json, r'city'),
      );
    }
    return null;
  }

  static List<PhotosMapMarkerView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PhotosMapMarkerView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PhotosMapMarkerView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, PhotosMapMarkerView> mapFromJson(dynamic json) {
    final map = <String, PhotosMapMarkerView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = PhotosMapMarkerView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of PhotosMapMarkerView-objects as value to a dart map
  static Map<String, List<PhotosMapMarkerView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<PhotosMapMarkerView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = PhotosMapMarkerView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'assetId',
    'lat',
    'lng',
  };
}
