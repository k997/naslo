//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class MediaStreamView {
  /// Returns a new [MediaStreamView] instance.
  MediaStreamView({
    required this.index,
    required this.type,
    required this.codec,
    this.language,
    this.displayTitle,
    this.title,
    required this.isDefault,
    required this.isExternal,
    this.channels,
  });

  int index;

  MediaStreamViewTypeEnum type;

  String codec;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? language;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? displayTitle;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? title;

  bool isDefault;

  bool isExternal;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? channels;

  @override
  bool operator ==(Object other) => identical(this, other) || other is MediaStreamView &&
    other.index == index &&
    other.type == type &&
    other.codec == codec &&
    other.language == language &&
    other.displayTitle == displayTitle &&
    other.title == title &&
    other.isDefault == isDefault &&
    other.isExternal == isExternal &&
    other.channels == channels;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (index.hashCode) +
    (type.hashCode) +
    (codec.hashCode) +
    (language == null ? 0 : language!.hashCode) +
    (displayTitle == null ? 0 : displayTitle!.hashCode) +
    (title == null ? 0 : title!.hashCode) +
    (isDefault.hashCode) +
    (isExternal.hashCode) +
    (channels == null ? 0 : channels!.hashCode);

  @override
  String toString() => 'MediaStreamView[index=$index, type=$type, codec=$codec, language=$language, displayTitle=$displayTitle, title=$title, isDefault=$isDefault, isExternal=$isExternal, channels=$channels]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'index'] = this.index;
      json[r'type'] = this.type;
      json[r'codec'] = this.codec;
    if (this.language != null) {
      json[r'language'] = this.language;
    } else {
      json[r'language'] = null;
    }
    if (this.displayTitle != null) {
      json[r'displayTitle'] = this.displayTitle;
    } else {
      json[r'displayTitle'] = null;
    }
    if (this.title != null) {
      json[r'title'] = this.title;
    } else {
      json[r'title'] = null;
    }
      json[r'isDefault'] = this.isDefault;
      json[r'isExternal'] = this.isExternal;
    if (this.channels != null) {
      json[r'channels'] = this.channels;
    } else {
      json[r'channels'] = null;
    }
    return json;
  }

  /// Returns a new [MediaStreamView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static MediaStreamView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'index'), 'Required key "MediaStreamView[index]" is missing from JSON.');
        assert(json[r'index'] != null, 'Required key "MediaStreamView[index]" has a null value in JSON.');
        assert(json.containsKey(r'type'), 'Required key "MediaStreamView[type]" is missing from JSON.');
        assert(json[r'type'] != null, 'Required key "MediaStreamView[type]" has a null value in JSON.');
        assert(json.containsKey(r'codec'), 'Required key "MediaStreamView[codec]" is missing from JSON.');
        assert(json[r'codec'] != null, 'Required key "MediaStreamView[codec]" has a null value in JSON.');
        assert(json.containsKey(r'isDefault'), 'Required key "MediaStreamView[isDefault]" is missing from JSON.');
        assert(json[r'isDefault'] != null, 'Required key "MediaStreamView[isDefault]" has a null value in JSON.');
        assert(json.containsKey(r'isExternal'), 'Required key "MediaStreamView[isExternal]" is missing from JSON.');
        assert(json[r'isExternal'] != null, 'Required key "MediaStreamView[isExternal]" has a null value in JSON.');
        return true;
      }());

      return MediaStreamView(
        index: mapValueOfType<int>(json, r'index')!,
        type: MediaStreamViewTypeEnum.fromJson(json[r'type'])!,
        codec: mapValueOfType<String>(json, r'codec')!,
        language: mapValueOfType<String>(json, r'language'),
        displayTitle: mapValueOfType<String>(json, r'displayTitle'),
        title: mapValueOfType<String>(json, r'title'),
        isDefault: mapValueOfType<bool>(json, r'isDefault')!,
        isExternal: mapValueOfType<bool>(json, r'isExternal')!,
        channels: mapValueOfType<int>(json, r'channels'),
      );
    }
    return null;
  }

  static List<MediaStreamView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <MediaStreamView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = MediaStreamView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, MediaStreamView> mapFromJson(dynamic json) {
    final map = <String, MediaStreamView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = MediaStreamView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of MediaStreamView-objects as value to a dart map
  static Map<String, List<MediaStreamView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<MediaStreamView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = MediaStreamView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'index',
    'type',
    'codec',
    'isDefault',
    'isExternal',
  };
}


enum MediaStreamViewTypeEnum {
  video._(r'Video'),
  audio._(r'Audio'),
  subtitle._(r'Subtitle'),
  ;

  /// Instantiate a new enum with the provided value.
  const MediaStreamViewTypeEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [MediaStreamViewTypeEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static MediaStreamViewTypeEnum? fromJson(dynamic value) => MediaStreamViewTypeEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [MediaStreamViewTypeEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<MediaStreamViewTypeEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <MediaStreamViewTypeEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = MediaStreamViewTypeEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [MediaStreamViewTypeEnum] to String,
/// and [decode] dynamic data back to [MediaStreamViewTypeEnum].
class MediaStreamViewTypeEnumTypeTransformer {
  factory MediaStreamViewTypeEnumTypeTransformer() => _instance ??= const MediaStreamViewTypeEnumTypeTransformer._();

  const MediaStreamViewTypeEnumTypeTransformer._();

  String encode(MediaStreamViewTypeEnum data) => data._value;

  /// Returns the instance of [MediaStreamViewTypeEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  MediaStreamViewTypeEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is MediaStreamViewTypeEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'Video': return MediaStreamViewTypeEnum.video;
        case r'Audio': return MediaStreamViewTypeEnum.audio;
        case r'Subtitle': return MediaStreamViewTypeEnum.subtitle;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static MediaStreamViewTypeEnumTypeTransformer? _instance;
}
