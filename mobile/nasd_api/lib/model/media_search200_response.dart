//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class MediaSearch200Response {
  /// Returns a new [MediaSearch200Response] instance.
  MediaSearch200Response({
    this.items = const [],
  });

  List<MediaItemView> items;

  @override
  bool operator ==(Object other) => identical(this, other) || other is MediaSearch200Response &&
    _deepEquality.equals(other.items, items);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (items.hashCode);

  @override
  String toString() => 'MediaSearch200Response[items=$items]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'items'] = this.items;
    return json;
  }

  /// Returns a new [MediaSearch200Response] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static MediaSearch200Response? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'items'), 'Required key "MediaSearch200Response[items]" is missing from JSON.');
        assert(json[r'items'] != null, 'Required key "MediaSearch200Response[items]" has a null value in JSON.');
        return true;
      }());

      return MediaSearch200Response(
        items: MediaItemView.listFromJson(json[r'items']),
      );
    }
    return null;
  }

  static List<MediaSearch200Response> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <MediaSearch200Response>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = MediaSearch200Response.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, MediaSearch200Response> mapFromJson(dynamic json) {
    final map = <String, MediaSearch200Response>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = MediaSearch200Response.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of MediaSearch200Response-objects as value to a dart map
  static Map<String, List<MediaSearch200Response>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<MediaSearch200Response>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = MediaSearch200Response.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'items',
  };
}
