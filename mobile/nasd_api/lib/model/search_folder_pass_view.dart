//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SearchFolderPassView {
  /// Returns a new [SearchFolderPassView] instance.
  SearchFolderPassView({
    required this.folderUid,
    required this.indexed,
    required this.unchanged,
    required this.skippedType,
    required this.skippedOversize,
    required this.removed,
    required this.swept,
    required this.windowExhausted,
    required this.walkCapped,
    this.error,
  });

  String folderUid;

  int indexed;

  int unchanged;

  int skippedType;

  int skippedOversize;

  int removed;

  bool swept;

  bool windowExhausted;

  /// 走查条目上限触顶的诚实 partial 标记:与 windowExhausted 并列的 两道独立预算,本拍因走查条目上限(而非读窗)停止;已处理子段 已清扫、游标已推进,下一拍续走。
  bool walkCapped;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? error;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SearchFolderPassView &&
    other.folderUid == folderUid &&
    other.indexed == indexed &&
    other.unchanged == unchanged &&
    other.skippedType == skippedType &&
    other.skippedOversize == skippedOversize &&
    other.removed == removed &&
    other.swept == swept &&
    other.windowExhausted == windowExhausted &&
    other.walkCapped == walkCapped &&
    other.error == error;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (folderUid.hashCode) +
    (indexed.hashCode) +
    (unchanged.hashCode) +
    (skippedType.hashCode) +
    (skippedOversize.hashCode) +
    (removed.hashCode) +
    (swept.hashCode) +
    (windowExhausted.hashCode) +
    (walkCapped.hashCode) +
    (error == null ? 0 : error!.hashCode);

  @override
  String toString() => 'SearchFolderPassView[folderUid=$folderUid, indexed=$indexed, unchanged=$unchanged, skippedType=$skippedType, skippedOversize=$skippedOversize, removed=$removed, swept=$swept, windowExhausted=$windowExhausted, walkCapped=$walkCapped, error=$error]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'folderUid'] = this.folderUid;
      json[r'indexed'] = this.indexed;
      json[r'unchanged'] = this.unchanged;
      json[r'skippedType'] = this.skippedType;
      json[r'skippedOversize'] = this.skippedOversize;
      json[r'removed'] = this.removed;
      json[r'swept'] = this.swept;
      json[r'windowExhausted'] = this.windowExhausted;
      json[r'walkCapped'] = this.walkCapped;
    if (this.error != null) {
      json[r'error'] = this.error;
    } else {
      json[r'error'] = null;
    }
    return json;
  }

  /// Returns a new [SearchFolderPassView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SearchFolderPassView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'folderUid'), 'Required key "SearchFolderPassView[folderUid]" is missing from JSON.');
        assert(json[r'folderUid'] != null, 'Required key "SearchFolderPassView[folderUid]" has a null value in JSON.');
        assert(json.containsKey(r'indexed'), 'Required key "SearchFolderPassView[indexed]" is missing from JSON.');
        assert(json[r'indexed'] != null, 'Required key "SearchFolderPassView[indexed]" has a null value in JSON.');
        assert(json.containsKey(r'unchanged'), 'Required key "SearchFolderPassView[unchanged]" is missing from JSON.');
        assert(json[r'unchanged'] != null, 'Required key "SearchFolderPassView[unchanged]" has a null value in JSON.');
        assert(json.containsKey(r'skippedType'), 'Required key "SearchFolderPassView[skippedType]" is missing from JSON.');
        assert(json[r'skippedType'] != null, 'Required key "SearchFolderPassView[skippedType]" has a null value in JSON.');
        assert(json.containsKey(r'skippedOversize'), 'Required key "SearchFolderPassView[skippedOversize]" is missing from JSON.');
        assert(json[r'skippedOversize'] != null, 'Required key "SearchFolderPassView[skippedOversize]" has a null value in JSON.');
        assert(json.containsKey(r'removed'), 'Required key "SearchFolderPassView[removed]" is missing from JSON.');
        assert(json[r'removed'] != null, 'Required key "SearchFolderPassView[removed]" has a null value in JSON.');
        assert(json.containsKey(r'swept'), 'Required key "SearchFolderPassView[swept]" is missing from JSON.');
        assert(json[r'swept'] != null, 'Required key "SearchFolderPassView[swept]" has a null value in JSON.');
        assert(json.containsKey(r'windowExhausted'), 'Required key "SearchFolderPassView[windowExhausted]" is missing from JSON.');
        assert(json[r'windowExhausted'] != null, 'Required key "SearchFolderPassView[windowExhausted]" has a null value in JSON.');
        assert(json.containsKey(r'walkCapped'), 'Required key "SearchFolderPassView[walkCapped]" is missing from JSON.');
        assert(json[r'walkCapped'] != null, 'Required key "SearchFolderPassView[walkCapped]" has a null value in JSON.');
        return true;
      }());

      return SearchFolderPassView(
        folderUid: mapValueOfType<String>(json, r'folderUid')!,
        indexed: mapValueOfType<int>(json, r'indexed')!,
        unchanged: mapValueOfType<int>(json, r'unchanged')!,
        skippedType: mapValueOfType<int>(json, r'skippedType')!,
        skippedOversize: mapValueOfType<int>(json, r'skippedOversize')!,
        removed: mapValueOfType<int>(json, r'removed')!,
        swept: mapValueOfType<bool>(json, r'swept')!,
        windowExhausted: mapValueOfType<bool>(json, r'windowExhausted')!,
        walkCapped: mapValueOfType<bool>(json, r'walkCapped')!,
        error: mapValueOfType<String>(json, r'error'),
      );
    }
    return null;
  }

  static List<SearchFolderPassView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SearchFolderPassView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SearchFolderPassView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SearchFolderPassView> mapFromJson(dynamic json) {
    final map = <String, SearchFolderPassView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SearchFolderPassView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SearchFolderPassView-objects as value to a dart map
  static Map<String, List<SearchFolderPassView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SearchFolderPassView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SearchFolderPassView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'folderUid',
    'indexed',
    'unchanged',
    'skippedType',
    'skippedOversize',
    'removed',
    'swept',
    'windowExhausted',
    'walkCapped',
  };
}
