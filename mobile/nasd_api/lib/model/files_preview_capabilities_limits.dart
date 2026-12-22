//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class FilesPreviewCapabilitiesLimits {
  /// Returns a new [FilesPreviewCapabilitiesLimits] instance.
  FilesPreviewCapabilitiesLimits({
    required this.maxPreviewBytes,
    required this.maxTextSampleBytes,
    required this.maxThumbnailSourceBytes,
  });

  int maxPreviewBytes;

  int maxTextSampleBytes;

  int maxThumbnailSourceBytes;

  @override
  bool operator ==(Object other) => identical(this, other) || other is FilesPreviewCapabilitiesLimits &&
    other.maxPreviewBytes == maxPreviewBytes &&
    other.maxTextSampleBytes == maxTextSampleBytes &&
    other.maxThumbnailSourceBytes == maxThumbnailSourceBytes;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (maxPreviewBytes.hashCode) +
    (maxTextSampleBytes.hashCode) +
    (maxThumbnailSourceBytes.hashCode);

  @override
  String toString() => 'FilesPreviewCapabilitiesLimits[maxPreviewBytes=$maxPreviewBytes, maxTextSampleBytes=$maxTextSampleBytes, maxThumbnailSourceBytes=$maxThumbnailSourceBytes]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'maxPreviewBytes'] = this.maxPreviewBytes;
      json[r'maxTextSampleBytes'] = this.maxTextSampleBytes;
      json[r'maxThumbnailSourceBytes'] = this.maxThumbnailSourceBytes;
    return json;
  }

  /// Returns a new [FilesPreviewCapabilitiesLimits] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static FilesPreviewCapabilitiesLimits? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'maxPreviewBytes'), 'Required key "FilesPreviewCapabilitiesLimits[maxPreviewBytes]" is missing from JSON.');
        assert(json[r'maxPreviewBytes'] != null, 'Required key "FilesPreviewCapabilitiesLimits[maxPreviewBytes]" has a null value in JSON.');
        assert(json.containsKey(r'maxTextSampleBytes'), 'Required key "FilesPreviewCapabilitiesLimits[maxTextSampleBytes]" is missing from JSON.');
        assert(json[r'maxTextSampleBytes'] != null, 'Required key "FilesPreviewCapabilitiesLimits[maxTextSampleBytes]" has a null value in JSON.');
        assert(json.containsKey(r'maxThumbnailSourceBytes'), 'Required key "FilesPreviewCapabilitiesLimits[maxThumbnailSourceBytes]" is missing from JSON.');
        assert(json[r'maxThumbnailSourceBytes'] != null, 'Required key "FilesPreviewCapabilitiesLimits[maxThumbnailSourceBytes]" has a null value in JSON.');
        return true;
      }());

      return FilesPreviewCapabilitiesLimits(
        maxPreviewBytes: mapValueOfType<int>(json, r'maxPreviewBytes')!,
        maxTextSampleBytes: mapValueOfType<int>(json, r'maxTextSampleBytes')!,
        maxThumbnailSourceBytes: mapValueOfType<int>(json, r'maxThumbnailSourceBytes')!,
      );
    }
    return null;
  }

  static List<FilesPreviewCapabilitiesLimits> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesPreviewCapabilitiesLimits>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesPreviewCapabilitiesLimits.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, FilesPreviewCapabilitiesLimits> mapFromJson(dynamic json) {
    final map = <String, FilesPreviewCapabilitiesLimits>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = FilesPreviewCapabilitiesLimits.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of FilesPreviewCapabilitiesLimits-objects as value to a dart map
  static Map<String, List<FilesPreviewCapabilitiesLimits>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<FilesPreviewCapabilitiesLimits>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = FilesPreviewCapabilitiesLimits.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'maxPreviewBytes',
    'maxTextSampleBytes',
    'maxThumbnailSourceBytes',
  };
}
