//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class FolderView {
  /// Returns a new [FolderView] instance.
  FolderView({
    required this.uid,
    required this.rootUid,
    required this.name,
    required this.path,
    required this.readOnly,
    required this.protocolHidden,
    required this.uiHidden,
    required this.entityVersion,
    required this.createdAt,
    required this.updatedAt,
  });

  String uid;

  /// 所属目录资源 uid
  String rootUid;

  String name;

  String path;

  bool readOnly;

  bool protocolHidden;

  bool uiHidden;

  /// 删除动词 If-Match 的实体版本基线
  int entityVersion;

  String createdAt;

  String updatedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is FolderView &&
    other.uid == uid &&
    other.rootUid == rootUid &&
    other.name == name &&
    other.path == path &&
    other.readOnly == readOnly &&
    other.protocolHidden == protocolHidden &&
    other.uiHidden == uiHidden &&
    other.entityVersion == entityVersion &&
    other.createdAt == createdAt &&
    other.updatedAt == updatedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (rootUid.hashCode) +
    (name.hashCode) +
    (path.hashCode) +
    (readOnly.hashCode) +
    (protocolHidden.hashCode) +
    (uiHidden.hashCode) +
    (entityVersion.hashCode) +
    (createdAt.hashCode) +
    (updatedAt.hashCode);

  @override
  String toString() => 'FolderView[uid=$uid, rootUid=$rootUid, name=$name, path=$path, readOnly=$readOnly, protocolHidden=$protocolHidden, uiHidden=$uiHidden, entityVersion=$entityVersion, createdAt=$createdAt, updatedAt=$updatedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'rootUid'] = this.rootUid;
      json[r'name'] = this.name;
      json[r'path'] = this.path;
      json[r'readOnly'] = this.readOnly;
      json[r'protocolHidden'] = this.protocolHidden;
      json[r'uiHidden'] = this.uiHidden;
      json[r'entityVersion'] = this.entityVersion;
      json[r'createdAt'] = this.createdAt;
      json[r'updatedAt'] = this.updatedAt;
    return json;
  }

  /// Returns a new [FolderView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static FolderView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "FolderView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "FolderView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'rootUid'), 'Required key "FolderView[rootUid]" is missing from JSON.');
        assert(json[r'rootUid'] != null, 'Required key "FolderView[rootUid]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "FolderView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "FolderView[name]" has a null value in JSON.');
        assert(json.containsKey(r'path'), 'Required key "FolderView[path]" is missing from JSON.');
        assert(json[r'path'] != null, 'Required key "FolderView[path]" has a null value in JSON.');
        assert(json.containsKey(r'readOnly'), 'Required key "FolderView[readOnly]" is missing from JSON.');
        assert(json[r'readOnly'] != null, 'Required key "FolderView[readOnly]" has a null value in JSON.');
        assert(json.containsKey(r'protocolHidden'), 'Required key "FolderView[protocolHidden]" is missing from JSON.');
        assert(json[r'protocolHidden'] != null, 'Required key "FolderView[protocolHidden]" has a null value in JSON.');
        assert(json.containsKey(r'uiHidden'), 'Required key "FolderView[uiHidden]" is missing from JSON.');
        assert(json[r'uiHidden'] != null, 'Required key "FolderView[uiHidden]" has a null value in JSON.');
        assert(json.containsKey(r'entityVersion'), 'Required key "FolderView[entityVersion]" is missing from JSON.');
        assert(json[r'entityVersion'] != null, 'Required key "FolderView[entityVersion]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "FolderView[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "FolderView[createdAt]" has a null value in JSON.');
        assert(json.containsKey(r'updatedAt'), 'Required key "FolderView[updatedAt]" is missing from JSON.');
        assert(json[r'updatedAt'] != null, 'Required key "FolderView[updatedAt]" has a null value in JSON.');
        return true;
      }());

      return FolderView(
        uid: mapValueOfType<String>(json, r'uid')!,
        rootUid: mapValueOfType<String>(json, r'rootUid')!,
        name: mapValueOfType<String>(json, r'name')!,
        path: mapValueOfType<String>(json, r'path')!,
        readOnly: mapValueOfType<bool>(json, r'readOnly')!,
        protocolHidden: mapValueOfType<bool>(json, r'protocolHidden')!,
        uiHidden: mapValueOfType<bool>(json, r'uiHidden')!,
        entityVersion: mapValueOfType<int>(json, r'entityVersion')!,
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
        updatedAt: mapValueOfType<String>(json, r'updatedAt')!,
      );
    }
    return null;
  }

  static List<FolderView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FolderView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FolderView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, FolderView> mapFromJson(dynamic json) {
    final map = <String, FolderView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = FolderView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of FolderView-objects as value to a dart map
  static Map<String, List<FolderView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<FolderView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = FolderView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'rootUid',
    'name',
    'path',
    'readOnly',
    'protocolHidden',
    'uiHidden',
    'entityVersion',
    'createdAt',
    'updatedAt',
  };
}
