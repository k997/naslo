//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class MediaPlaybackReport {
  /// Returns a new [MediaPlaybackReport] instance.
  MediaPlaybackReport({
    required this.playSessionId,
    this.positionTicks,
    this.isPaused,
    this.volumeLevel,
    this.audioStreamIndex,
    this.subtitleStreamIndex,
    this.playMethod,
  });

  String playSessionId;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? positionTicks;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? isPaused;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? volumeLevel;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? audioStreamIndex;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? subtitleStreamIndex;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? playMethod;

  @override
  bool operator ==(Object other) => identical(this, other) || other is MediaPlaybackReport &&
    other.playSessionId == playSessionId &&
    other.positionTicks == positionTicks &&
    other.isPaused == isPaused &&
    other.volumeLevel == volumeLevel &&
    other.audioStreamIndex == audioStreamIndex &&
    other.subtitleStreamIndex == subtitleStreamIndex &&
    other.playMethod == playMethod;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (playSessionId.hashCode) +
    (positionTicks == null ? 0 : positionTicks!.hashCode) +
    (isPaused == null ? 0 : isPaused!.hashCode) +
    (volumeLevel == null ? 0 : volumeLevel!.hashCode) +
    (audioStreamIndex == null ? 0 : audioStreamIndex!.hashCode) +
    (subtitleStreamIndex == null ? 0 : subtitleStreamIndex!.hashCode) +
    (playMethod == null ? 0 : playMethod!.hashCode);

  @override
  String toString() => 'MediaPlaybackReport[playSessionId=$playSessionId, positionTicks=$positionTicks, isPaused=$isPaused, volumeLevel=$volumeLevel, audioStreamIndex=$audioStreamIndex, subtitleStreamIndex=$subtitleStreamIndex, playMethod=$playMethod]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'playSessionId'] = this.playSessionId;
    if (this.positionTicks != null) {
      json[r'positionTicks'] = this.positionTicks;
    } else {
      json[r'positionTicks'] = null;
    }
    if (this.isPaused != null) {
      json[r'isPaused'] = this.isPaused;
    } else {
      json[r'isPaused'] = null;
    }
    if (this.volumeLevel != null) {
      json[r'volumeLevel'] = this.volumeLevel;
    } else {
      json[r'volumeLevel'] = null;
    }
    if (this.audioStreamIndex != null) {
      json[r'audioStreamIndex'] = this.audioStreamIndex;
    } else {
      json[r'audioStreamIndex'] = null;
    }
    if (this.subtitleStreamIndex != null) {
      json[r'subtitleStreamIndex'] = this.subtitleStreamIndex;
    } else {
      json[r'subtitleStreamIndex'] = null;
    }
    if (this.playMethod != null) {
      json[r'playMethod'] = this.playMethod;
    } else {
      json[r'playMethod'] = null;
    }
    return json;
  }

  /// Returns a new [MediaPlaybackReport] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static MediaPlaybackReport? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'playSessionId'), 'Required key "MediaPlaybackReport[playSessionId]" is missing from JSON.');
        assert(json[r'playSessionId'] != null, 'Required key "MediaPlaybackReport[playSessionId]" has a null value in JSON.');
        return true;
      }());

      return MediaPlaybackReport(
        playSessionId: mapValueOfType<String>(json, r'playSessionId')!,
        positionTicks: mapValueOfType<int>(json, r'positionTicks'),
        isPaused: mapValueOfType<bool>(json, r'isPaused'),
        volumeLevel: mapValueOfType<int>(json, r'volumeLevel'),
        audioStreamIndex: mapValueOfType<int>(json, r'audioStreamIndex'),
        subtitleStreamIndex: mapValueOfType<int>(json, r'subtitleStreamIndex'),
        playMethod: mapValueOfType<String>(json, r'playMethod'),
      );
    }
    return null;
  }

  static List<MediaPlaybackReport> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <MediaPlaybackReport>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = MediaPlaybackReport.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, MediaPlaybackReport> mapFromJson(dynamic json) {
    final map = <String, MediaPlaybackReport>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = MediaPlaybackReport.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of MediaPlaybackReport-objects as value to a dart map
  static Map<String, List<MediaPlaybackReport>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<MediaPlaybackReport>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = MediaPlaybackReport.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'playSessionId',
  };
}
