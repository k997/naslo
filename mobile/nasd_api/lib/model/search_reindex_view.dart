//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SearchReindexView {
  /// Returns a new [SearchReindexView] instance.
  SearchReindexView({
    this.folders = const [],
  });

  List<SearchFolderPassView> folders;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SearchReindexView &&
    _deepEquality.equals(other.folders, folders);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (folders.hashCode);

  @override
  String toString() => 'SearchReindexView[folders=$folders]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'folders'] = this.folders;
    return json;
  }

  /// Returns a new [SearchReindexView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SearchReindexView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'folders'), 'Required key "SearchReindexView[folders]" is missing from JSON.');
        assert(json[r'folders'] != null, 'Required key "SearchReindexView[folders]" has a null value in JSON.');
        return true;
      }());

      return SearchReindexView(
        folders: SearchFolderPassView.listFromJson(json[r'folders']),
      );
    }
    return null;
  }

  static List<SearchReindexView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SearchReindexView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SearchReindexView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SearchReindexView> mapFromJson(dynamic json) {
    final map = <String, SearchReindexView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SearchReindexView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SearchReindexView-objects as value to a dart map
  static Map<String, List<SearchReindexView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SearchReindexView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SearchReindexView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'folders',
  };
}
