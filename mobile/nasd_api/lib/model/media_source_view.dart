//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class MediaSourceView {
  /// Returns a new [MediaSourceView] instance.
  MediaSourceView({
    required this.id,
    this.name,
    this.container,
    this.runtimeTicks,
  });

  /// MediaPlaybackRequest.mediaSourceId 的取值域
  String id;

  /// 版本名(上游 MediaSourceInfo.Name)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? name;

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
  bool operator ==(Object other) => identical(this, other) || other is MediaSourceView &&
    other.id == id &&
    other.name == name &&
    other.container == container &&
    other.runtimeTicks == runtimeTicks;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (id.hashCode) +
    (name == null ? 0 : name!.hashCode) +
    (container == null ? 0 : container!.hashCode) +
    (runtimeTicks == null ? 0 : runtimeTicks!.hashCode);

  @override
  String toString() => 'MediaSourceView[id=$id, name=$name, container=$container, runtimeTicks=$runtimeTicks]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'id'] = this.id;
    if (this.name != null) {
      json[r'name'] = this.name;
    } else {
      json[r'name'] = null;
    }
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

  /// Returns a new [MediaSourceView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static MediaSourceView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'id'), 'Required key "MediaSourceView[id]" is missing from JSON.');
        assert(json[r'id'] != null, 'Required key "MediaSourceView[id]" has a null value in JSON.');
        return true;
      }());

      return MediaSourceView(
        id: mapValueOfType<String>(json, r'id')!,
        name: mapValueOfType<String>(json, r'name'),
        container: mapValueOfType<String>(json, r'container'),
        runtimeTicks: mapValueOfType<int>(json, r'runtimeTicks'),
      );
    }
    return null;
  }

  static List<MediaSourceView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <MediaSourceView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = MediaSourceView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, MediaSourceView> mapFromJson(dynamic json) {
    final map = <String, MediaSourceView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = MediaSourceView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of MediaSourceView-objects as value to a dart map
  static Map<String, List<MediaSourceView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<MediaSourceView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = MediaSourceView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'id',
  };
}
