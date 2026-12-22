//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingFolderView {
  /// Returns a new [SharingFolderView] instance.
  SharingFolderView({
    required this.uid,
    required this.name,
    required this.spaceUid,
    required this.path,
    required this.readOnly,
    required this.status,
    required this.entityVersion,
    required this.createdAt,
    required this.updatedAt,
  });

  String uid;

  String name;

  String spaceUid;

  /// 空间视图根内相对路径
  String path;

  /// 产品级只读收窄位(PUT 更新可改;求值时与授权行合取
  bool readOnly;

  /// Active/Deleted(墓碑可读)
  String status;

  /// If-Match 删除/更新前置
  int entityVersion;

  String createdAt;

  String updatedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingFolderView &&
    other.uid == uid &&
    other.name == name &&
    other.spaceUid == spaceUid &&
    other.path == path &&
    other.readOnly == readOnly &&
    other.status == status &&
    other.entityVersion == entityVersion &&
    other.createdAt == createdAt &&
    other.updatedAt == updatedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (name.hashCode) +
    (spaceUid.hashCode) +
    (path.hashCode) +
    (readOnly.hashCode) +
    (status.hashCode) +
    (entityVersion.hashCode) +
    (createdAt.hashCode) +
    (updatedAt.hashCode);

  @override
  String toString() => 'SharingFolderView[uid=$uid, name=$name, spaceUid=$spaceUid, path=$path, readOnly=$readOnly, status=$status, entityVersion=$entityVersion, createdAt=$createdAt, updatedAt=$updatedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'name'] = this.name;
      json[r'spaceUid'] = this.spaceUid;
      json[r'path'] = this.path;
      json[r'readOnly'] = this.readOnly;
      json[r'status'] = this.status;
      json[r'entityVersion'] = this.entityVersion;
      json[r'createdAt'] = this.createdAt;
      json[r'updatedAt'] = this.updatedAt;
    return json;
  }

  /// Returns a new [SharingFolderView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingFolderView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "SharingFolderView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "SharingFolderView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "SharingFolderView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "SharingFolderView[name]" has a null value in JSON.');
        assert(json.containsKey(r'spaceUid'), 'Required key "SharingFolderView[spaceUid]" is missing from JSON.');
        assert(json[r'spaceUid'] != null, 'Required key "SharingFolderView[spaceUid]" has a null value in JSON.');
        assert(json.containsKey(r'path'), 'Required key "SharingFolderView[path]" is missing from JSON.');
        assert(json[r'path'] != null, 'Required key "SharingFolderView[path]" has a null value in JSON.');
        assert(json.containsKey(r'readOnly'), 'Required key "SharingFolderView[readOnly]" is missing from JSON.');
        assert(json[r'readOnly'] != null, 'Required key "SharingFolderView[readOnly]" has a null value in JSON.');
        assert(json.containsKey(r'status'), 'Required key "SharingFolderView[status]" is missing from JSON.');
        assert(json[r'status'] != null, 'Required key "SharingFolderView[status]" has a null value in JSON.');
        assert(json.containsKey(r'entityVersion'), 'Required key "SharingFolderView[entityVersion]" is missing from JSON.');
        assert(json[r'entityVersion'] != null, 'Required key "SharingFolderView[entityVersion]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "SharingFolderView[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "SharingFolderView[createdAt]" has a null value in JSON.');
        assert(json.containsKey(r'updatedAt'), 'Required key "SharingFolderView[updatedAt]" is missing from JSON.');
        assert(json[r'updatedAt'] != null, 'Required key "SharingFolderView[updatedAt]" has a null value in JSON.');
        return true;
      }());

      return SharingFolderView(
        uid: mapValueOfType<String>(json, r'uid')!,
        name: mapValueOfType<String>(json, r'name')!,
        spaceUid: mapValueOfType<String>(json, r'spaceUid')!,
        path: mapValueOfType<String>(json, r'path')!,
        readOnly: mapValueOfType<bool>(json, r'readOnly')!,
        status: mapValueOfType<String>(json, r'status')!,
        entityVersion: mapValueOfType<int>(json, r'entityVersion')!,
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
        updatedAt: mapValueOfType<String>(json, r'updatedAt')!,
      );
    }
    return null;
  }

  static List<SharingFolderView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingFolderView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingFolderView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingFolderView> mapFromJson(dynamic json) {
    final map = <String, SharingFolderView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingFolderView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingFolderView-objects as value to a dart map
  static Map<String, List<SharingFolderView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingFolderView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingFolderView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'name',
    'spaceUid',
    'path',
    'readOnly',
    'status',
    'entityVersion',
    'createdAt',
    'updatedAt',
  };
}
