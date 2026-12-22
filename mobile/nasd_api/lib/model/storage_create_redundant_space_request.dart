//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageCreateRedundantSpaceRequest {
  /// Returns a new [StorageCreateRedundantSpaceRequest] instance.
  StorageCreateRedundantSpaceRequest({
    required this.name,
    required this.layout,
    this.members = const [],
    this.branches = const [],
    required this.mountPoint,
    this.fsType,
    this.mountOptions,
    this.advancedStorage,
    this.sharedOwnershipConfirmed,
  });

  String name;

  /// 冻结布局词表(MDADM_RAID0/1/5/6/10、LVM_LINEAR、BTRFS_RAID1、BTRFS_SINGLE、MERGERFS_AGGREGATE、ZFS_SINGLE/ZFS_MIRROR/ZFS_RAIDZ2;词表外 SCHEMA_INVALID)
  String layout;

  /// 成员盘(至少布局最小数;逐成员过闸重核;mergerfs 布局不得携带——其成员是分支不是盘;zfs 布局必携带——池消费空白成员盘)
  List<StorageRedundantMemberSpec> members;

  /// mergerfs 聚合的既有目录分支(仅 MERGERFS_AGGREGATE;绝对路径/归一词形/去重,域面写前观察腿钉存在性;至少布局最小数,naslo-bene)
  List<String> branches;

  String mountPoint;

  /// 仅块设备布局(mdadm/LVM)必填;Btrfs/mergerfs/ZFS 必须为空(mkfs.btrfs 即格式化;mergerfs 聚合零格式化;ZFS 池就是原生结构)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? fsType;

  /// mergerfs/ZFS 布局必须为空(挂载选项/数据集属性是产品词形
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? mountOptions;

  /// 高级准入授权(成员含高级类设备时必携,缺席=typed 428;mergerfs 分支不消费)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? advancedStorage;

  /// 共享访问归属确认(成员含 iscsi/nvme-fabric 类设备时必携)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? sharedOwnershipConfirmed;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageCreateRedundantSpaceRequest &&
    other.name == name &&
    other.layout == layout &&
    _deepEquality.equals(other.members, members) &&
    _deepEquality.equals(other.branches, branches) &&
    other.mountPoint == mountPoint &&
    other.fsType == fsType &&
    other.mountOptions == mountOptions &&
    other.advancedStorage == advancedStorage &&
    other.sharedOwnershipConfirmed == sharedOwnershipConfirmed;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (name.hashCode) +
    (layout.hashCode) +
    (members.hashCode) +
    (branches.hashCode) +
    (mountPoint.hashCode) +
    (fsType == null ? 0 : fsType!.hashCode) +
    (mountOptions == null ? 0 : mountOptions!.hashCode) +
    (advancedStorage == null ? 0 : advancedStorage!.hashCode) +
    (sharedOwnershipConfirmed == null ? 0 : sharedOwnershipConfirmed!.hashCode);

  @override
  String toString() => 'StorageCreateRedundantSpaceRequest[name=$name, layout=$layout, members=$members, branches=$branches, mountPoint=$mountPoint, fsType=$fsType, mountOptions=$mountOptions, advancedStorage=$advancedStorage, sharedOwnershipConfirmed=$sharedOwnershipConfirmed]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'name'] = this.name;
      json[r'layout'] = this.layout;
      json[r'members'] = this.members;
      json[r'branches'] = this.branches;
      json[r'mountPoint'] = this.mountPoint;
    if (this.fsType != null) {
      json[r'fsType'] = this.fsType;
    } else {
      json[r'fsType'] = null;
    }
    if (this.mountOptions != null) {
      json[r'mountOptions'] = this.mountOptions;
    } else {
      json[r'mountOptions'] = null;
    }
    if (this.advancedStorage != null) {
      json[r'advancedStorage'] = this.advancedStorage;
    } else {
      json[r'advancedStorage'] = null;
    }
    if (this.sharedOwnershipConfirmed != null) {
      json[r'sharedOwnershipConfirmed'] = this.sharedOwnershipConfirmed;
    } else {
      json[r'sharedOwnershipConfirmed'] = null;
    }
    return json;
  }

  /// Returns a new [StorageCreateRedundantSpaceRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageCreateRedundantSpaceRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'name'), 'Required key "StorageCreateRedundantSpaceRequest[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "StorageCreateRedundantSpaceRequest[name]" has a null value in JSON.');
        assert(json.containsKey(r'layout'), 'Required key "StorageCreateRedundantSpaceRequest[layout]" is missing from JSON.');
        assert(json[r'layout'] != null, 'Required key "StorageCreateRedundantSpaceRequest[layout]" has a null value in JSON.');
        assert(json.containsKey(r'mountPoint'), 'Required key "StorageCreateRedundantSpaceRequest[mountPoint]" is missing from JSON.');
        assert(json[r'mountPoint'] != null, 'Required key "StorageCreateRedundantSpaceRequest[mountPoint]" has a null value in JSON.');
        return true;
      }());

      return StorageCreateRedundantSpaceRequest(
        name: mapValueOfType<String>(json, r'name')!,
        layout: mapValueOfType<String>(json, r'layout')!,
        members: StorageRedundantMemberSpec.listFromJson(json[r'members']),
        branches: json[r'branches'] is Iterable
            ? (json[r'branches'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        mountPoint: mapValueOfType<String>(json, r'mountPoint')!,
        fsType: mapValueOfType<String>(json, r'fsType'),
        mountOptions: mapValueOfType<String>(json, r'mountOptions'),
        advancedStorage: mapValueOfType<bool>(json, r'advancedStorage'),
        sharedOwnershipConfirmed: mapValueOfType<bool>(json, r'sharedOwnershipConfirmed'),
      );
    }
    return null;
  }

  static List<StorageCreateRedundantSpaceRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageCreateRedundantSpaceRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageCreateRedundantSpaceRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageCreateRedundantSpaceRequest> mapFromJson(dynamic json) {
    final map = <String, StorageCreateRedundantSpaceRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageCreateRedundantSpaceRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageCreateRedundantSpaceRequest-objects as value to a dart map
  static Map<String, List<StorageCreateRedundantSpaceRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageCreateRedundantSpaceRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageCreateRedundantSpaceRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'name',
    'layout',
    'mountPoint',
  };
}
