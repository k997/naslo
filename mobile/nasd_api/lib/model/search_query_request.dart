//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SearchQueryRequest {
  /// Returns a new [SearchQueryRequest] instance.
  SearchQueryRequest({
    required this.query,
    this.folderUids = const [],
    this.limit,
  });

  String query;

  List<String> folderUids;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? limit;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SearchQueryRequest &&
    other.query == query &&
    _deepEquality.equals(other.folderUids, folderUids) &&
    other.limit == limit;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (query.hashCode) +
    (folderUids.hashCode) +
    (limit == null ? 0 : limit!.hashCode);

  @override
  String toString() => 'SearchQueryRequest[query=$query, folderUids=$folderUids, limit=$limit]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'query'] = this.query;
      json[r'folderUids'] = this.folderUids;
    if (this.limit != null) {
      json[r'limit'] = this.limit;
    } else {
      json[r'limit'] = null;
    }
    return json;
  }

  /// Returns a new [SearchQueryRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SearchQueryRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'query'), 'Required key "SearchQueryRequest[query]" is missing from JSON.');
        assert(json[r'query'] != null, 'Required key "SearchQueryRequest[query]" has a null value in JSON.');
        return true;
      }());

      return SearchQueryRequest(
        query: mapValueOfType<String>(json, r'query')!,
        folderUids: json[r'folderUids'] is Iterable
            ? (json[r'folderUids'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        limit: mapValueOfType<int>(json, r'limit'),
      );
    }
    return null;
  }

  static List<SearchQueryRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SearchQueryRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SearchQueryRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SearchQueryRequest> mapFromJson(dynamic json) {
    final map = <String, SearchQueryRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SearchQueryRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SearchQueryRequest-objects as value to a dart map
  static Map<String, List<SearchQueryRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SearchQueryRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SearchQueryRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'query',
  };
}
