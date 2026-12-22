//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class FilesPreviewCapabilitiesThumbnail {
  /// Returns a new [FilesPreviewCapabilitiesThumbnail] instance.
  FilesPreviewCapabilitiesThumbnail({
    required this.image,
  });

  /// 服务端缩略图生成(png/jpeg/gif)
  bool image;

  @override
  bool operator ==(Object other) => identical(this, other) || other is FilesPreviewCapabilitiesThumbnail &&
    other.image == image;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (image.hashCode);

  @override
  String toString() => 'FilesPreviewCapabilitiesThumbnail[image=$image]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'image'] = this.image;
    return json;
  }

  /// Returns a new [FilesPreviewCapabilitiesThumbnail] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static FilesPreviewCapabilitiesThumbnail? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'image'), 'Required key "FilesPreviewCapabilitiesThumbnail[image]" is missing from JSON.');
        assert(json[r'image'] != null, 'Required key "FilesPreviewCapabilitiesThumbnail[image]" has a null value in JSON.');
        return true;
      }());

      return FilesPreviewCapabilitiesThumbnail(
        image: mapValueOfType<bool>(json, r'image')!,
      );
    }
    return null;
  }

  static List<FilesPreviewCapabilitiesThumbnail> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesPreviewCapabilitiesThumbnail>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesPreviewCapabilitiesThumbnail.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, FilesPreviewCapabilitiesThumbnail> mapFromJson(dynamic json) {
    final map = <String, FilesPreviewCapabilitiesThumbnail>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = FilesPreviewCapabilitiesThumbnail.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of FilesPreviewCapabilitiesThumbnail-objects as value to a dart map
  static Map<String, List<FilesPreviewCapabilitiesThumbnail>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<FilesPreviewCapabilitiesThumbnail>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = FilesPreviewCapabilitiesThumbnail.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'image',
  };
}
