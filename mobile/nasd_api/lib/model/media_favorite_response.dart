//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class MediaFavoriteResponse {
  /// Returns a new [MediaFavoriteResponse] instance.
  MediaFavoriteResponse({
    required this.id,
    required this.isFavorite,
  });

  String id;

  bool isFavorite;

  @override
  bool operator ==(Object other) => identical(this, other) || other is MediaFavoriteResponse &&
    other.id == id &&
    other.isFavorite == isFavorite;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (id.hashCode) +
    (isFavorite.hashCode);

  @override
  String toString() => 'MediaFavoriteResponse[id=$id, isFavorite=$isFavorite]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'id'] = this.id;
      json[r'isFavorite'] = this.isFavorite;
    return json;
  }

  /// Returns a new [MediaFavoriteResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static MediaFavoriteResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'id'), 'Required key "MediaFavoriteResponse[id]" is missing from JSON.');
        assert(json[r'id'] != null, 'Required key "MediaFavoriteResponse[id]" has a null value in JSON.');
        assert(json.containsKey(r'isFavorite'), 'Required key "MediaFavoriteResponse[isFavorite]" is missing from JSON.');
        assert(json[r'isFavorite'] != null, 'Required key "MediaFavoriteResponse[isFavorite]" has a null value in JSON.');
        return true;
      }());

      return MediaFavoriteResponse(
        id: mapValueOfType<String>(json, r'id')!,
        isFavorite: mapValueOfType<bool>(json, r'isFavorite')!,
      );
    }
    return null;
  }

  static List<MediaFavoriteResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <MediaFavoriteResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = MediaFavoriteResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, MediaFavoriteResponse> mapFromJson(dynamic json) {
    final map = <String, MediaFavoriteResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = MediaFavoriteResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of MediaFavoriteResponse-objects as value to a dart map
  static Map<String, List<MediaFavoriteResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<MediaFavoriteResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = MediaFavoriteResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'id',
    'isFavorite',
  };
}
