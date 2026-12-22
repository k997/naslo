//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ObjectVersionsView {
  /// Returns a new [ObjectVersionsView] instance.
  ObjectVersionsView({
    required this.rootId,
    required this.rel,
    required this.path,
    required this.spaceUid,
    this.sources = const [],
    this.versions = const [],
    this.notes = const [],
    required this.truncated,
  });

  String rootId;

  String rel;

  /// 装配解析的绝对路径
  String path;

  /// 装配解析的快照空间;未解析为空
  String spaceUid;

  List<VersionSourceView> sources;

  List<ObjectVersionView> versions;

  List<VersionNoteView> notes;

  /// examined 预算截断披露
  bool truncated;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ObjectVersionsView &&
    other.rootId == rootId &&
    other.rel == rel &&
    other.path == path &&
    other.spaceUid == spaceUid &&
    _deepEquality.equals(other.sources, sources) &&
    _deepEquality.equals(other.versions, versions) &&
    _deepEquality.equals(other.notes, notes) &&
    other.truncated == truncated;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (rootId.hashCode) +
    (rel.hashCode) +
    (path.hashCode) +
    (spaceUid.hashCode) +
    (sources.hashCode) +
    (versions.hashCode) +
    (notes.hashCode) +
    (truncated.hashCode);

  @override
  String toString() => 'ObjectVersionsView[rootId=$rootId, rel=$rel, path=$path, spaceUid=$spaceUid, sources=$sources, versions=$versions, notes=$notes, truncated=$truncated]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'rootId'] = this.rootId;
      json[r'rel'] = this.rel;
      json[r'path'] = this.path;
      json[r'spaceUid'] = this.spaceUid;
      json[r'sources'] = this.sources;
      json[r'versions'] = this.versions;
      json[r'notes'] = this.notes;
      json[r'truncated'] = this.truncated;
    return json;
  }

  /// Returns a new [ObjectVersionsView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ObjectVersionsView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'rootId'), 'Required key "ObjectVersionsView[rootId]" is missing from JSON.');
        assert(json[r'rootId'] != null, 'Required key "ObjectVersionsView[rootId]" has a null value in JSON.');
        assert(json.containsKey(r'rel'), 'Required key "ObjectVersionsView[rel]" is missing from JSON.');
        assert(json[r'rel'] != null, 'Required key "ObjectVersionsView[rel]" has a null value in JSON.');
        assert(json.containsKey(r'path'), 'Required key "ObjectVersionsView[path]" is missing from JSON.');
        assert(json[r'path'] != null, 'Required key "ObjectVersionsView[path]" has a null value in JSON.');
        assert(json.containsKey(r'spaceUid'), 'Required key "ObjectVersionsView[spaceUid]" is missing from JSON.');
        assert(json[r'spaceUid'] != null, 'Required key "ObjectVersionsView[spaceUid]" has a null value in JSON.');
        assert(json.containsKey(r'sources'), 'Required key "ObjectVersionsView[sources]" is missing from JSON.');
        assert(json[r'sources'] != null, 'Required key "ObjectVersionsView[sources]" has a null value in JSON.');
        assert(json.containsKey(r'versions'), 'Required key "ObjectVersionsView[versions]" is missing from JSON.');
        assert(json[r'versions'] != null, 'Required key "ObjectVersionsView[versions]" has a null value in JSON.');
        assert(json.containsKey(r'notes'), 'Required key "ObjectVersionsView[notes]" is missing from JSON.');
        assert(json[r'notes'] != null, 'Required key "ObjectVersionsView[notes]" has a null value in JSON.');
        assert(json.containsKey(r'truncated'), 'Required key "ObjectVersionsView[truncated]" is missing from JSON.');
        assert(json[r'truncated'] != null, 'Required key "ObjectVersionsView[truncated]" has a null value in JSON.');
        return true;
      }());

      return ObjectVersionsView(
        rootId: mapValueOfType<String>(json, r'rootId')!,
        rel: mapValueOfType<String>(json, r'rel')!,
        path: mapValueOfType<String>(json, r'path')!,
        spaceUid: mapValueOfType<String>(json, r'spaceUid')!,
        sources: VersionSourceView.listFromJson(json[r'sources']),
        versions: ObjectVersionView.listFromJson(json[r'versions']),
        notes: VersionNoteView.listFromJson(json[r'notes']),
        truncated: mapValueOfType<bool>(json, r'truncated')!,
      );
    }
    return null;
  }

  static List<ObjectVersionsView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ObjectVersionsView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ObjectVersionsView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ObjectVersionsView> mapFromJson(dynamic json) {
    final map = <String, ObjectVersionsView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ObjectVersionsView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ObjectVersionsView-objects as value to a dart map
  static Map<String, List<ObjectVersionsView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ObjectVersionsView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ObjectVersionsView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'rootId',
    'rel',
    'path',
    'spaceUid',
    'sources',
    'versions',
    'notes',
    'truncated',
  };
}
