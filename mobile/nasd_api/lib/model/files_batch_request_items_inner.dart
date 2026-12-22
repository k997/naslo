//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class FilesBatchRequestItemsInner {
  /// Returns a new [FilesBatchRequestItemsInner] instance.
  FilesBatchRequestItemsInner({
    required this.src,
    this.dst,
  });

  String src;

  /// copy/move 必需;delete 必须缺席
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? dst;

  @override
  bool operator ==(Object other) => identical(this, other) || other is FilesBatchRequestItemsInner &&
    other.src == src &&
    other.dst == dst;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (src.hashCode) +
    (dst == null ? 0 : dst!.hashCode);

  @override
  String toString() => 'FilesBatchRequestItemsInner[src=$src, dst=$dst]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'src'] = this.src;
    if (this.dst != null) {
      json[r'dst'] = this.dst;
    } else {
      json[r'dst'] = null;
    }
    return json;
  }

  /// Returns a new [FilesBatchRequestItemsInner] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static FilesBatchRequestItemsInner? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'src'), 'Required key "FilesBatchRequestItemsInner[src]" is missing from JSON.');
        assert(json[r'src'] != null, 'Required key "FilesBatchRequestItemsInner[src]" has a null value in JSON.');
        return true;
      }());

      return FilesBatchRequestItemsInner(
        src: mapValueOfType<String>(json, r'src')!,
        dst: mapValueOfType<String>(json, r'dst'),
      );
    }
    return null;
  }

  static List<FilesBatchRequestItemsInner> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesBatchRequestItemsInner>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesBatchRequestItemsInner.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, FilesBatchRequestItemsInner> mapFromJson(dynamic json) {
    final map = <String, FilesBatchRequestItemsInner>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = FilesBatchRequestItemsInner.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of FilesBatchRequestItemsInner-objects as value to a dart map
  static Map<String, List<FilesBatchRequestItemsInner>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<FilesBatchRequestItemsInner>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = FilesBatchRequestItemsInner.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'src',
  };
}
