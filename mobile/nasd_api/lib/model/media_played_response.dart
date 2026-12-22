//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class MediaPlayedResponse {
  /// Returns a new [MediaPlayedResponse] instance.
  MediaPlayedResponse({
    required this.id,
    required this.played,
  });

  String id;

  bool played;

  @override
  bool operator ==(Object other) => identical(this, other) || other is MediaPlayedResponse &&
    other.id == id &&
    other.played == played;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (id.hashCode) +
    (played.hashCode);

  @override
  String toString() => 'MediaPlayedResponse[id=$id, played=$played]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'id'] = this.id;
      json[r'played'] = this.played;
    return json;
  }

  /// Returns a new [MediaPlayedResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static MediaPlayedResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'id'), 'Required key "MediaPlayedResponse[id]" is missing from JSON.');
        assert(json[r'id'] != null, 'Required key "MediaPlayedResponse[id]" has a null value in JSON.');
        assert(json.containsKey(r'played'), 'Required key "MediaPlayedResponse[played]" is missing from JSON.');
        assert(json[r'played'] != null, 'Required key "MediaPlayedResponse[played]" has a null value in JSON.');
        return true;
      }());

      return MediaPlayedResponse(
        id: mapValueOfType<String>(json, r'id')!,
        played: mapValueOfType<bool>(json, r'played')!,
      );
    }
    return null;
  }

  static List<MediaPlayedResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <MediaPlayedResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = MediaPlayedResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, MediaPlayedResponse> mapFromJson(dynamic json) {
    final map = <String, MediaPlayedResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = MediaPlayedResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of MediaPlayedResponse-objects as value to a dart map
  static Map<String, List<MediaPlayedResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<MediaPlayedResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = MediaPlayedResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'id',
    'played',
  };
}
