//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SearchHitView {
  /// Returns a new [SearchHitView] instance.
  SearchHitView({
    required this.folderUid,
    required this.rel,
    required this.snippet,
    required this.folderPath,
    required this.anchored,
  });

  String folderUid;

  String rel;

  String snippet;

  /// 命中所属 folder 的视根相对锚(启用时钉入策略行的权威折算,与 sharing 行 canonical 路径一致);anchored=false 时本字段不可用。
  String folderPath;

  /// 锚路径折算的如实标记:折算得到为 true;false = 折算不到,客户端 丢弃该命中并计数,不得伪造打开目标。
  bool anchored;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SearchHitView &&
    other.folderUid == folderUid &&
    other.rel == rel &&
    other.snippet == snippet &&
    other.folderPath == folderPath &&
    other.anchored == anchored;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (folderUid.hashCode) +
    (rel.hashCode) +
    (snippet.hashCode) +
    (folderPath.hashCode) +
    (anchored.hashCode);

  @override
  String toString() => 'SearchHitView[folderUid=$folderUid, rel=$rel, snippet=$snippet, folderPath=$folderPath, anchored=$anchored]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'folderUid'] = this.folderUid;
      json[r'rel'] = this.rel;
      json[r'snippet'] = this.snippet;
      json[r'folderPath'] = this.folderPath;
      json[r'anchored'] = this.anchored;
    return json;
  }

  /// Returns a new [SearchHitView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SearchHitView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'folderUid'), 'Required key "SearchHitView[folderUid]" is missing from JSON.');
        assert(json[r'folderUid'] != null, 'Required key "SearchHitView[folderUid]" has a null value in JSON.');
        assert(json.containsKey(r'rel'), 'Required key "SearchHitView[rel]" is missing from JSON.');
        assert(json[r'rel'] != null, 'Required key "SearchHitView[rel]" has a null value in JSON.');
        assert(json.containsKey(r'snippet'), 'Required key "SearchHitView[snippet]" is missing from JSON.');
        assert(json[r'snippet'] != null, 'Required key "SearchHitView[snippet]" has a null value in JSON.');
        assert(json.containsKey(r'folderPath'), 'Required key "SearchHitView[folderPath]" is missing from JSON.');
        assert(json[r'folderPath'] != null, 'Required key "SearchHitView[folderPath]" has a null value in JSON.');
        assert(json.containsKey(r'anchored'), 'Required key "SearchHitView[anchored]" is missing from JSON.');
        assert(json[r'anchored'] != null, 'Required key "SearchHitView[anchored]" has a null value in JSON.');
        return true;
      }());

      return SearchHitView(
        folderUid: mapValueOfType<String>(json, r'folderUid')!,
        rel: mapValueOfType<String>(json, r'rel')!,
        snippet: mapValueOfType<String>(json, r'snippet')!,
        folderPath: mapValueOfType<String>(json, r'folderPath')!,
        anchored: mapValueOfType<bool>(json, r'anchored')!,
      );
    }
    return null;
  }

  static List<SearchHitView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SearchHitView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SearchHitView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SearchHitView> mapFromJson(dynamic json) {
    final map = <String, SearchHitView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SearchHitView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SearchHitView-objects as value to a dart map
  static Map<String, List<SearchHitView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SearchHitView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SearchHitView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'folderUid',
    'rel',
    'snippet',
    'folderPath',
    'anchored',
  };
}
