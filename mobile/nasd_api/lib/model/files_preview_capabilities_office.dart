//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class FilesPreviewCapabilitiesOffice {
  /// Returns a new [FilesPreviewCapabilitiesOffice] instance.
  FilesPreviewCapabilitiesOffice({
    required this.available,
    this.formats = const [],
  });

  /// DS 已连接(实例行在场)
  bool available;

  /// 可编辑扩展名词表(docx/doc/odt/rtf/xlsx/xls/xlsm/ods/pptx/ppt/odp;小写,无点)
  List<String> formats;

  @override
  bool operator ==(Object other) => identical(this, other) || other is FilesPreviewCapabilitiesOffice &&
    other.available == available &&
    _deepEquality.equals(other.formats, formats);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (available.hashCode) +
    (formats.hashCode);

  @override
  String toString() => 'FilesPreviewCapabilitiesOffice[available=$available, formats=$formats]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'available'] = this.available;
      json[r'formats'] = this.formats;
    return json;
  }

  /// Returns a new [FilesPreviewCapabilitiesOffice] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static FilesPreviewCapabilitiesOffice? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'available'), 'Required key "FilesPreviewCapabilitiesOffice[available]" is missing from JSON.');
        assert(json[r'available'] != null, 'Required key "FilesPreviewCapabilitiesOffice[available]" has a null value in JSON.');
        assert(json.containsKey(r'formats'), 'Required key "FilesPreviewCapabilitiesOffice[formats]" is missing from JSON.');
        assert(json[r'formats'] != null, 'Required key "FilesPreviewCapabilitiesOffice[formats]" has a null value in JSON.');
        return true;
      }());

      return FilesPreviewCapabilitiesOffice(
        available: mapValueOfType<bool>(json, r'available')!,
        formats: json[r'formats'] is Iterable
            ? (json[r'formats'] as Iterable).cast<String>().toList(growable: false)
            : const [],
      );
    }
    return null;
  }

  static List<FilesPreviewCapabilitiesOffice> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesPreviewCapabilitiesOffice>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesPreviewCapabilitiesOffice.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, FilesPreviewCapabilitiesOffice> mapFromJson(dynamic json) {
    final map = <String, FilesPreviewCapabilitiesOffice>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = FilesPreviewCapabilitiesOffice.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of FilesPreviewCapabilitiesOffice-objects as value to a dart map
  static Map<String, List<FilesPreviewCapabilitiesOffice>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<FilesPreviewCapabilitiesOffice>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = FilesPreviewCapabilitiesOffice.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'available',
    'formats',
  };
}
