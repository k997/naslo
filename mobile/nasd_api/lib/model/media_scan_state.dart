//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class MediaScanState {
  /// Returns a new [MediaScanState] instance.
  MediaScanState({
    required this.running,
    this.progressPercentage,
  });

  bool running;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  double? progressPercentage;

  @override
  bool operator ==(Object other) => identical(this, other) || other is MediaScanState &&
    other.running == running &&
    other.progressPercentage == progressPercentage;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (running.hashCode) +
    (progressPercentage == null ? 0 : progressPercentage!.hashCode);

  @override
  String toString() => 'MediaScanState[running=$running, progressPercentage=$progressPercentage]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'running'] = this.running;
    if (this.progressPercentage != null) {
      json[r'progressPercentage'] = this.progressPercentage;
    } else {
      json[r'progressPercentage'] = null;
    }
    return json;
  }

  /// Returns a new [MediaScanState] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static MediaScanState? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'running'), 'Required key "MediaScanState[running]" is missing from JSON.');
        assert(json[r'running'] != null, 'Required key "MediaScanState[running]" has a null value in JSON.');
        return true;
      }());

      return MediaScanState(
        running: mapValueOfType<bool>(json, r'running')!,
        progressPercentage: mapValueOfType<double>(json, r'progressPercentage'),
      );
    }
    return null;
  }

  static List<MediaScanState> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <MediaScanState>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = MediaScanState.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, MediaScanState> mapFromJson(dynamic json) {
    final map = <String, MediaScanState>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = MediaScanState.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of MediaScanState-objects as value to a dart map
  static Map<String, List<MediaScanState>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<MediaScanState>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = MediaScanState.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'running',
  };
}
