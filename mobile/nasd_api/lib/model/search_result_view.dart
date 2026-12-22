//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SearchResultView {
  /// Returns a new [SearchResultView] instance.
  SearchResultView({
    this.hits = const [],
    required this.deniedCount,
    required this.candidatesExamined,
    required this.limited,
  });

  List<SearchHitView> hits;

  /// 无权命中呈现(不静默消失)
  int deniedCount;

  int candidatesExamined;

  bool limited;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SearchResultView &&
    _deepEquality.equals(other.hits, hits) &&
    other.deniedCount == deniedCount &&
    other.candidatesExamined == candidatesExamined &&
    other.limited == limited;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (hits.hashCode) +
    (deniedCount.hashCode) +
    (candidatesExamined.hashCode) +
    (limited.hashCode);

  @override
  String toString() => 'SearchResultView[hits=$hits, deniedCount=$deniedCount, candidatesExamined=$candidatesExamined, limited=$limited]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'hits'] = this.hits;
      json[r'deniedCount'] = this.deniedCount;
      json[r'candidatesExamined'] = this.candidatesExamined;
      json[r'limited'] = this.limited;
    return json;
  }

  /// Returns a new [SearchResultView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SearchResultView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'hits'), 'Required key "SearchResultView[hits]" is missing from JSON.');
        assert(json[r'hits'] != null, 'Required key "SearchResultView[hits]" has a null value in JSON.');
        assert(json.containsKey(r'deniedCount'), 'Required key "SearchResultView[deniedCount]" is missing from JSON.');
        assert(json[r'deniedCount'] != null, 'Required key "SearchResultView[deniedCount]" has a null value in JSON.');
        assert(json.containsKey(r'candidatesExamined'), 'Required key "SearchResultView[candidatesExamined]" is missing from JSON.');
        assert(json[r'candidatesExamined'] != null, 'Required key "SearchResultView[candidatesExamined]" has a null value in JSON.');
        assert(json.containsKey(r'limited'), 'Required key "SearchResultView[limited]" is missing from JSON.');
        assert(json[r'limited'] != null, 'Required key "SearchResultView[limited]" has a null value in JSON.');
        return true;
      }());

      return SearchResultView(
        hits: SearchHitView.listFromJson(json[r'hits']),
        deniedCount: mapValueOfType<int>(json, r'deniedCount')!,
        candidatesExamined: mapValueOfType<int>(json, r'candidatesExamined')!,
        limited: mapValueOfType<bool>(json, r'limited')!,
      );
    }
    return null;
  }

  static List<SearchResultView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SearchResultView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SearchResultView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SearchResultView> mapFromJson(dynamic json) {
    final map = <String, SearchResultView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SearchResultView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SearchResultView-objects as value to a dart map
  static Map<String, List<SearchResultView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SearchResultView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SearchResultView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'hits',
    'deniedCount',
    'candidatesExamined',
    'limited',
  };
}
