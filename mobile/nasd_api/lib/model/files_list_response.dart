//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class FilesListResponse {
  /// Returns a new [FilesListResponse] instance.
  FilesListResponse({
    this.entries = const [],
    this.nextCursor,
    this.nextCursorValue,
    required this.complete,
  });

  List<FileEntry> entries;

  /// 穷尽页不带(complete 钉边界)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? nextCursor;

  /// 页窗口边界条目的排序键值——size/mtime 键的续页必带(size 字节/mtime Unix 纳秒)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? nextCursorValue;

  bool complete;

  @override
  bool operator ==(Object other) => identical(this, other) || other is FilesListResponse &&
    _deepEquality.equals(other.entries, entries) &&
    other.nextCursor == nextCursor &&
    other.nextCursorValue == nextCursorValue &&
    other.complete == complete;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (entries.hashCode) +
    (nextCursor == null ? 0 : nextCursor!.hashCode) +
    (nextCursorValue == null ? 0 : nextCursorValue!.hashCode) +
    (complete.hashCode);

  @override
  String toString() => 'FilesListResponse[entries=$entries, nextCursor=$nextCursor, nextCursorValue=$nextCursorValue, complete=$complete]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'entries'] = this.entries;
    if (this.nextCursor != null) {
      json[r'nextCursor'] = this.nextCursor;
    } else {
      json[r'nextCursor'] = null;
    }
    if (this.nextCursorValue != null) {
      json[r'nextCursorValue'] = this.nextCursorValue;
    } else {
      json[r'nextCursorValue'] = null;
    }
      json[r'complete'] = this.complete;
    return json;
  }

  /// Returns a new [FilesListResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static FilesListResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'entries'), 'Required key "FilesListResponse[entries]" is missing from JSON.');
        assert(json[r'entries'] != null, 'Required key "FilesListResponse[entries]" has a null value in JSON.');
        assert(json.containsKey(r'complete'), 'Required key "FilesListResponse[complete]" is missing from JSON.');
        assert(json[r'complete'] != null, 'Required key "FilesListResponse[complete]" has a null value in JSON.');
        return true;
      }());

      return FilesListResponse(
        entries: FileEntry.listFromJson(json[r'entries']),
        nextCursor: mapValueOfType<String>(json, r'nextCursor'),
        nextCursorValue: mapValueOfType<int>(json, r'nextCursorValue'),
        complete: mapValueOfType<bool>(json, r'complete')!,
      );
    }
    return null;
  }

  static List<FilesListResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesListResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesListResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, FilesListResponse> mapFromJson(dynamic json) {
    final map = <String, FilesListResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = FilesListResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of FilesListResponse-objects as value to a dart map
  static Map<String, List<FilesListResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<FilesListResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = FilesListResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'entries',
    'complete',
  };
}
