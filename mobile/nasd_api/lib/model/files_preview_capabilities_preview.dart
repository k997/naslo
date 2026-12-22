//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class FilesPreviewCapabilitiesPreview {
  /// Returns a new [FilesPreviewCapabilitiesPreview] instance.
  FilesPreviewCapabilitiesPreview({
    required this.image,
    required this.text,
    required this.video,
  });

  /// 图片字节流预览(嗅探 image/_*)
  bool image;

  /// 文本抽样预览(嗅探 text/plain)
  bool text;

  /// 视频字节流预览(本构建无宿主能力探测缝
  bool video;

  @override
  bool operator ==(Object other) => identical(this, other) || other is FilesPreviewCapabilitiesPreview &&
    other.image == image &&
    other.text == text &&
    other.video == video;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (image.hashCode) +
    (text.hashCode) +
    (video.hashCode);

  @override
  String toString() => 'FilesPreviewCapabilitiesPreview[image=$image, text=$text, video=$video]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'image'] = this.image;
      json[r'text'] = this.text;
      json[r'video'] = this.video;
    return json;
  }

  /// Returns a new [FilesPreviewCapabilitiesPreview] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static FilesPreviewCapabilitiesPreview? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'image'), 'Required key "FilesPreviewCapabilitiesPreview[image]" is missing from JSON.');
        assert(json[r'image'] != null, 'Required key "FilesPreviewCapabilitiesPreview[image]" has a null value in JSON.');
        assert(json.containsKey(r'text'), 'Required key "FilesPreviewCapabilitiesPreview[text]" is missing from JSON.');
        assert(json[r'text'] != null, 'Required key "FilesPreviewCapabilitiesPreview[text]" has a null value in JSON.');
        assert(json.containsKey(r'video'), 'Required key "FilesPreviewCapabilitiesPreview[video]" is missing from JSON.');
        assert(json[r'video'] != null, 'Required key "FilesPreviewCapabilitiesPreview[video]" has a null value in JSON.');
        return true;
      }());

      return FilesPreviewCapabilitiesPreview(
        image: mapValueOfType<bool>(json, r'image')!,
        text: mapValueOfType<bool>(json, r'text')!,
        video: mapValueOfType<bool>(json, r'video')!,
      );
    }
    return null;
  }

  static List<FilesPreviewCapabilitiesPreview> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesPreviewCapabilitiesPreview>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesPreviewCapabilitiesPreview.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, FilesPreviewCapabilitiesPreview> mapFromJson(dynamic json) {
    final map = <String, FilesPreviewCapabilitiesPreview>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = FilesPreviewCapabilitiesPreview.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of FilesPreviewCapabilitiesPreview-objects as value to a dart map
  static Map<String, List<FilesPreviewCapabilitiesPreview>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<FilesPreviewCapabilitiesPreview>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = FilesPreviewCapabilitiesPreview.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'image',
    'text',
    'video',
  };
}
