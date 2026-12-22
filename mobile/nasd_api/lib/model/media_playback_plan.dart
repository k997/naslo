//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class MediaPlaybackPlan {
  /// Returns a new [MediaPlaybackPlan] instance.
  MediaPlaybackPlan({
    required this.playSessionId,
    required this.method,
    required this.resourceUrl,
    this.container,
    this.runtimeTicks,
  });

  String playSessionId;

  String method;

  /// /api/media/resources/{ticket};上游 URL 不出网关
  String resourceUrl;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? container;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? runtimeTicks;

  @override
  bool operator ==(Object other) => identical(this, other) || other is MediaPlaybackPlan &&
    other.playSessionId == playSessionId &&
    other.method == method &&
    other.resourceUrl == resourceUrl &&
    other.container == container &&
    other.runtimeTicks == runtimeTicks;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (playSessionId.hashCode) +
    (method.hashCode) +
    (resourceUrl.hashCode) +
    (container == null ? 0 : container!.hashCode) +
    (runtimeTicks == null ? 0 : runtimeTicks!.hashCode);

  @override
  String toString() => 'MediaPlaybackPlan[playSessionId=$playSessionId, method=$method, resourceUrl=$resourceUrl, container=$container, runtimeTicks=$runtimeTicks]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'playSessionId'] = this.playSessionId;
      json[r'method'] = this.method;
      json[r'resourceUrl'] = this.resourceUrl;
    if (this.container != null) {
      json[r'container'] = this.container;
    } else {
      json[r'container'] = null;
    }
    if (this.runtimeTicks != null) {
      json[r'runtimeTicks'] = this.runtimeTicks;
    } else {
      json[r'runtimeTicks'] = null;
    }
    return json;
  }

  /// Returns a new [MediaPlaybackPlan] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static MediaPlaybackPlan? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'playSessionId'), 'Required key "MediaPlaybackPlan[playSessionId]" is missing from JSON.');
        assert(json[r'playSessionId'] != null, 'Required key "MediaPlaybackPlan[playSessionId]" has a null value in JSON.');
        assert(json.containsKey(r'method'), 'Required key "MediaPlaybackPlan[method]" is missing from JSON.');
        assert(json[r'method'] != null, 'Required key "MediaPlaybackPlan[method]" has a null value in JSON.');
        assert(json.containsKey(r'resourceUrl'), 'Required key "MediaPlaybackPlan[resourceUrl]" is missing from JSON.');
        assert(json[r'resourceUrl'] != null, 'Required key "MediaPlaybackPlan[resourceUrl]" has a null value in JSON.');
        return true;
      }());

      return MediaPlaybackPlan(
        playSessionId: mapValueOfType<String>(json, r'playSessionId')!,
        method: mapValueOfType<String>(json, r'method')!,
        resourceUrl: mapValueOfType<String>(json, r'resourceUrl')!,
        container: mapValueOfType<String>(json, r'container'),
        runtimeTicks: mapValueOfType<int>(json, r'runtimeTicks'),
      );
    }
    return null;
  }

  static List<MediaPlaybackPlan> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <MediaPlaybackPlan>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = MediaPlaybackPlan.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, MediaPlaybackPlan> mapFromJson(dynamic json) {
    final map = <String, MediaPlaybackPlan>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = MediaPlaybackPlan.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of MediaPlaybackPlan-objects as value to a dart map
  static Map<String, List<MediaPlaybackPlan>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<MediaPlaybackPlan>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = MediaPlaybackPlan.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'playSessionId',
    'method',
    'resourceUrl',
  };
}
