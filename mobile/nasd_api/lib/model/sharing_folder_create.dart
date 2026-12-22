//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingFolderCreate {
  /// Returns a new [SharingFolderCreate] instance.
  SharingFolderCreate({
    required this.name,
    required this.spaceUid,
    required this.path,
    this.readOnly,
    this.protocolHidden,
    this.uiHidden,
  });

  /// 产品显示名(UNIQUE
  String name;

  /// 所属存储空间(必填;一个共享不跨多个空间)
  String spaceUid;

  /// 空间视图根内相对路径(域 NormalizePath 规范化;重叠准入与更新同一把尺)
  String path;

  /// 产品级只读收窄位
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? readOnly;

  /// 隐藏两维之一(协议侧)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? protocolHidden;

  /// 隐藏两维之一(UI 侧)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? uiHidden;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingFolderCreate &&
    other.name == name &&
    other.spaceUid == spaceUid &&
    other.path == path &&
    other.readOnly == readOnly &&
    other.protocolHidden == protocolHidden &&
    other.uiHidden == uiHidden;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (name.hashCode) +
    (spaceUid.hashCode) +
    (path.hashCode) +
    (readOnly == null ? 0 : readOnly!.hashCode) +
    (protocolHidden == null ? 0 : protocolHidden!.hashCode) +
    (uiHidden == null ? 0 : uiHidden!.hashCode);

  @override
  String toString() => 'SharingFolderCreate[name=$name, spaceUid=$spaceUid, path=$path, readOnly=$readOnly, protocolHidden=$protocolHidden, uiHidden=$uiHidden]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'name'] = this.name;
      json[r'spaceUid'] = this.spaceUid;
      json[r'path'] = this.path;
    if (this.readOnly != null) {
      json[r'readOnly'] = this.readOnly;
    } else {
      json[r'readOnly'] = null;
    }
    if (this.protocolHidden != null) {
      json[r'protocolHidden'] = this.protocolHidden;
    } else {
      json[r'protocolHidden'] = null;
    }
    if (this.uiHidden != null) {
      json[r'uiHidden'] = this.uiHidden;
    } else {
      json[r'uiHidden'] = null;
    }
    return json;
  }

  /// Returns a new [SharingFolderCreate] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingFolderCreate? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'name'), 'Required key "SharingFolderCreate[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "SharingFolderCreate[name]" has a null value in JSON.');
        assert(json.containsKey(r'spaceUid'), 'Required key "SharingFolderCreate[spaceUid]" is missing from JSON.');
        assert(json[r'spaceUid'] != null, 'Required key "SharingFolderCreate[spaceUid]" has a null value in JSON.');
        assert(json.containsKey(r'path'), 'Required key "SharingFolderCreate[path]" is missing from JSON.');
        assert(json[r'path'] != null, 'Required key "SharingFolderCreate[path]" has a null value in JSON.');
        return true;
      }());

      return SharingFolderCreate(
        name: mapValueOfType<String>(json, r'name')!,
        spaceUid: mapValueOfType<String>(json, r'spaceUid')!,
        path: mapValueOfType<String>(json, r'path')!,
        readOnly: mapValueOfType<bool>(json, r'readOnly'),
        protocolHidden: mapValueOfType<bool>(json, r'protocolHidden'),
        uiHidden: mapValueOfType<bool>(json, r'uiHidden'),
      );
    }
    return null;
  }

  static List<SharingFolderCreate> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingFolderCreate>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingFolderCreate.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingFolderCreate> mapFromJson(dynamic json) {
    final map = <String, SharingFolderCreate>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingFolderCreate.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingFolderCreate-objects as value to a dart map
  static Map<String, List<SharingFolderCreate>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingFolderCreate>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingFolderCreate.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'name',
    'spaceUid',
    'path',
  };
}
