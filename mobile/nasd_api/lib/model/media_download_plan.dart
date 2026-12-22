//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class MediaDownloadPlan {
  /// Returns a new [MediaDownloadPlan] instance.
  MediaDownloadPlan({
    required this.id,
    required this.resourceUrl,
  });

  String id;

  String resourceUrl;

  @override
  bool operator ==(Object other) => identical(this, other) || other is MediaDownloadPlan &&
    other.id == id &&
    other.resourceUrl == resourceUrl;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (id.hashCode) +
    (resourceUrl.hashCode);

  @override
  String toString() => 'MediaDownloadPlan[id=$id, resourceUrl=$resourceUrl]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'id'] = this.id;
      json[r'resourceUrl'] = this.resourceUrl;
    return json;
  }

  /// Returns a new [MediaDownloadPlan] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static MediaDownloadPlan? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'id'), 'Required key "MediaDownloadPlan[id]" is missing from JSON.');
        assert(json[r'id'] != null, 'Required key "MediaDownloadPlan[id]" has a null value in JSON.');
        assert(json.containsKey(r'resourceUrl'), 'Required key "MediaDownloadPlan[resourceUrl]" is missing from JSON.');
        assert(json[r'resourceUrl'] != null, 'Required key "MediaDownloadPlan[resourceUrl]" has a null value in JSON.');
        return true;
      }());

      return MediaDownloadPlan(
        id: mapValueOfType<String>(json, r'id')!,
        resourceUrl: mapValueOfType<String>(json, r'resourceUrl')!,
      );
    }
    return null;
  }

  static List<MediaDownloadPlan> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <MediaDownloadPlan>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = MediaDownloadPlan.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, MediaDownloadPlan> mapFromJson(dynamic json) {
    final map = <String, MediaDownloadPlan>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = MediaDownloadPlan.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of MediaDownloadPlan-objects as value to a dart map
  static Map<String, List<MediaDownloadPlan>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<MediaDownloadPlan>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = MediaDownloadPlan.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'id',
    'resourceUrl',
  };
}
