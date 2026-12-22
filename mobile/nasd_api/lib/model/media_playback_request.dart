//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class MediaPlaybackRequest {
  /// Returns a new [MediaPlaybackRequest] instance.
  MediaPlaybackRequest({
    this.containers = const [],
    this.videoCodecs = const [],
    this.audioCodecs = const [],
    required this.hls,
    this.subtitleFormats = const [],
    required this.maxWidth,
    required this.maxHeight,
    required this.maxBitrate,
    required this.maxAudioChannels,
    required this.startTimeTicks,
    this.mediaSourceId,
    this.audioStreamIndex,
    this.subtitleStreamIndex,
  });

  List<String> containers;

  List<String> videoCodecs;

  List<String> audioCodecs;

  bool hls;

  List<String> subtitleFormats;

  int maxWidth;

  int maxHeight;

  int maxBitrate;

  int maxAudioChannels;

  int startTimeTicks;

  /// 多版本条目的版本选择(MediaSourceView.id);缺席 = 上游缺省序首源
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? mediaSourceId;

  /// 下次播放准备的音轨索引(MediaStreamView.index 取值域);缺席 = 不携带
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? audioStreamIndex;

  /// 下次播放准备的字幕索引(-1 = 关
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? subtitleStreamIndex;

  @override
  bool operator ==(Object other) => identical(this, other) || other is MediaPlaybackRequest &&
    _deepEquality.equals(other.containers, containers) &&
    _deepEquality.equals(other.videoCodecs, videoCodecs) &&
    _deepEquality.equals(other.audioCodecs, audioCodecs) &&
    other.hls == hls &&
    _deepEquality.equals(other.subtitleFormats, subtitleFormats) &&
    other.maxWidth == maxWidth &&
    other.maxHeight == maxHeight &&
    other.maxBitrate == maxBitrate &&
    other.maxAudioChannels == maxAudioChannels &&
    other.startTimeTicks == startTimeTicks &&
    other.mediaSourceId == mediaSourceId &&
    other.audioStreamIndex == audioStreamIndex &&
    other.subtitleStreamIndex == subtitleStreamIndex;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (containers.hashCode) +
    (videoCodecs.hashCode) +
    (audioCodecs.hashCode) +
    (hls.hashCode) +
    (subtitleFormats.hashCode) +
    (maxWidth.hashCode) +
    (maxHeight.hashCode) +
    (maxBitrate.hashCode) +
    (maxAudioChannels.hashCode) +
    (startTimeTicks.hashCode) +
    (mediaSourceId == null ? 0 : mediaSourceId!.hashCode) +
    (audioStreamIndex == null ? 0 : audioStreamIndex!.hashCode) +
    (subtitleStreamIndex == null ? 0 : subtitleStreamIndex!.hashCode);

  @override
  String toString() => 'MediaPlaybackRequest[containers=$containers, videoCodecs=$videoCodecs, audioCodecs=$audioCodecs, hls=$hls, subtitleFormats=$subtitleFormats, maxWidth=$maxWidth, maxHeight=$maxHeight, maxBitrate=$maxBitrate, maxAudioChannels=$maxAudioChannels, startTimeTicks=$startTimeTicks, mediaSourceId=$mediaSourceId, audioStreamIndex=$audioStreamIndex, subtitleStreamIndex=$subtitleStreamIndex]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'containers'] = this.containers;
      json[r'videoCodecs'] = this.videoCodecs;
      json[r'audioCodecs'] = this.audioCodecs;
      json[r'hls'] = this.hls;
      json[r'subtitleFormats'] = this.subtitleFormats;
      json[r'maxWidth'] = this.maxWidth;
      json[r'maxHeight'] = this.maxHeight;
      json[r'maxBitrate'] = this.maxBitrate;
      json[r'maxAudioChannels'] = this.maxAudioChannels;
      json[r'startTimeTicks'] = this.startTimeTicks;
    if (this.mediaSourceId != null) {
      json[r'mediaSourceId'] = this.mediaSourceId;
    } else {
      json[r'mediaSourceId'] = null;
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
    return json;
  }

  /// Returns a new [MediaPlaybackRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static MediaPlaybackRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'containers'), 'Required key "MediaPlaybackRequest[containers]" is missing from JSON.');
        assert(json[r'containers'] != null, 'Required key "MediaPlaybackRequest[containers]" has a null value in JSON.');
        assert(json.containsKey(r'videoCodecs'), 'Required key "MediaPlaybackRequest[videoCodecs]" is missing from JSON.');
        assert(json[r'videoCodecs'] != null, 'Required key "MediaPlaybackRequest[videoCodecs]" has a null value in JSON.');
        assert(json.containsKey(r'audioCodecs'), 'Required key "MediaPlaybackRequest[audioCodecs]" is missing from JSON.');
        assert(json[r'audioCodecs'] != null, 'Required key "MediaPlaybackRequest[audioCodecs]" has a null value in JSON.');
        assert(json.containsKey(r'hls'), 'Required key "MediaPlaybackRequest[hls]" is missing from JSON.');
        assert(json[r'hls'] != null, 'Required key "MediaPlaybackRequest[hls]" has a null value in JSON.');
        assert(json.containsKey(r'subtitleFormats'), 'Required key "MediaPlaybackRequest[subtitleFormats]" is missing from JSON.');
        assert(json[r'subtitleFormats'] != null, 'Required key "MediaPlaybackRequest[subtitleFormats]" has a null value in JSON.');
        assert(json.containsKey(r'maxWidth'), 'Required key "MediaPlaybackRequest[maxWidth]" is missing from JSON.');
        assert(json[r'maxWidth'] != null, 'Required key "MediaPlaybackRequest[maxWidth]" has a null value in JSON.');
        assert(json.containsKey(r'maxHeight'), 'Required key "MediaPlaybackRequest[maxHeight]" is missing from JSON.');
        assert(json[r'maxHeight'] != null, 'Required key "MediaPlaybackRequest[maxHeight]" has a null value in JSON.');
        assert(json.containsKey(r'maxBitrate'), 'Required key "MediaPlaybackRequest[maxBitrate]" is missing from JSON.');
        assert(json[r'maxBitrate'] != null, 'Required key "MediaPlaybackRequest[maxBitrate]" has a null value in JSON.');
        assert(json.containsKey(r'maxAudioChannels'), 'Required key "MediaPlaybackRequest[maxAudioChannels]" is missing from JSON.');
        assert(json[r'maxAudioChannels'] != null, 'Required key "MediaPlaybackRequest[maxAudioChannels]" has a null value in JSON.');
        assert(json.containsKey(r'startTimeTicks'), 'Required key "MediaPlaybackRequest[startTimeTicks]" is missing from JSON.');
        assert(json[r'startTimeTicks'] != null, 'Required key "MediaPlaybackRequest[startTimeTicks]" has a null value in JSON.');
        return true;
      }());

      return MediaPlaybackRequest(
        containers: json[r'containers'] is Iterable
            ? (json[r'containers'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        videoCodecs: json[r'videoCodecs'] is Iterable
            ? (json[r'videoCodecs'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        audioCodecs: json[r'audioCodecs'] is Iterable
            ? (json[r'audioCodecs'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        hls: mapValueOfType<bool>(json, r'hls')!,
        subtitleFormats: json[r'subtitleFormats'] is Iterable
            ? (json[r'subtitleFormats'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        maxWidth: mapValueOfType<int>(json, r'maxWidth')!,
        maxHeight: mapValueOfType<int>(json, r'maxHeight')!,
        maxBitrate: mapValueOfType<int>(json, r'maxBitrate')!,
        maxAudioChannels: mapValueOfType<int>(json, r'maxAudioChannels')!,
        startTimeTicks: mapValueOfType<int>(json, r'startTimeTicks')!,
        mediaSourceId: mapValueOfType<String>(json, r'mediaSourceId'),
        audioStreamIndex: mapValueOfType<int>(json, r'audioStreamIndex'),
        subtitleStreamIndex: mapValueOfType<int>(json, r'subtitleStreamIndex'),
      );
    }
    return null;
  }

  static List<MediaPlaybackRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <MediaPlaybackRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = MediaPlaybackRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, MediaPlaybackRequest> mapFromJson(dynamic json) {
    final map = <String, MediaPlaybackRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = MediaPlaybackRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of MediaPlaybackRequest-objects as value to a dart map
  static Map<String, List<MediaPlaybackRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<MediaPlaybackRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = MediaPlaybackRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'containers',
    'videoCodecs',
    'audioCodecs',
    'hls',
    'subtitleFormats',
    'maxWidth',
    'maxHeight',
    'maxBitrate',
    'maxAudioChannels',
    'startTimeTicks',
  };
}
