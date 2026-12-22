//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageRedundantSpaceOutcomeView {
  /// Returns a new [StorageRedundantSpaceOutcomeView] instance.
  StorageRedundantSpaceOutcomeView({
    required this.spaceUid,
    required this.name,
    required this.management,
    required this.bindingUid,
    required this.fsUuid,
    required this.mountUid,
    required this.mountState,
    required this.mountPoint,
    required this.fstabBackupPath,
    required this.backend,
    required this.layout,
    required this.backendIdentity,
    required this.deviceRef,
    this.members = const [],
  });

  String spaceUid;

  String name;

  String management;

  String bindingUid;

  /// 上层文件系统身份(块设备布局)、Btrfs FS UUID、mergerfs fsname 或 ZFS 池 GUID(身份语义见审计 identity_kind)
  String fsUuid;

  String mountUid;

  /// PENDING/APPLIED(fstab 台账)或 MOUNTED(ZFS 数据集挂载结算
  String mountState;

  String mountPoint;

  String fstabBackupPath;

  /// 效应收据后端身份(mdadm/lvm/btrfs/mergerfs/zfs)
  String backend;

  String layout;

  /// 新后端对象自观察身份(mdadm ARRAY UUID / vg_uuid:lv_uuid / Btrfs FS UUID / mergerfs fsname / ZFS 池 GUID 十进制串)
  String backendIdentity;

  /// 聚合产物稳定引用(/dev/mdN、/dev/<vg>/<lv>、by-uuid、mergerfs 分支表、ZFS 数据集名 <pool>/<leaf>)
  String deviceRef;

  /// 收据读回的成员引用(域面钉死必须覆盖请求全集,少一个拒绝落账)
  List<String> members;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageRedundantSpaceOutcomeView &&
    other.spaceUid == spaceUid &&
    other.name == name &&
    other.management == management &&
    other.bindingUid == bindingUid &&
    other.fsUuid == fsUuid &&
    other.mountUid == mountUid &&
    other.mountState == mountState &&
    other.mountPoint == mountPoint &&
    other.fstabBackupPath == fstabBackupPath &&
    other.backend == backend &&
    other.layout == layout &&
    other.backendIdentity == backendIdentity &&
    other.deviceRef == deviceRef &&
    _deepEquality.equals(other.members, members);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (spaceUid.hashCode) +
    (name.hashCode) +
    (management.hashCode) +
    (bindingUid.hashCode) +
    (fsUuid.hashCode) +
    (mountUid.hashCode) +
    (mountState.hashCode) +
    (mountPoint.hashCode) +
    (fstabBackupPath.hashCode) +
    (backend.hashCode) +
    (layout.hashCode) +
    (backendIdentity.hashCode) +
    (deviceRef.hashCode) +
    (members.hashCode);

  @override
  String toString() => 'StorageRedundantSpaceOutcomeView[spaceUid=$spaceUid, name=$name, management=$management, bindingUid=$bindingUid, fsUuid=$fsUuid, mountUid=$mountUid, mountState=$mountState, mountPoint=$mountPoint, fstabBackupPath=$fstabBackupPath, backend=$backend, layout=$layout, backendIdentity=$backendIdentity, deviceRef=$deviceRef, members=$members]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'spaceUid'] = this.spaceUid;
      json[r'name'] = this.name;
      json[r'management'] = this.management;
      json[r'bindingUid'] = this.bindingUid;
      json[r'fsUuid'] = this.fsUuid;
      json[r'mountUid'] = this.mountUid;
      json[r'mountState'] = this.mountState;
      json[r'mountPoint'] = this.mountPoint;
      json[r'fstabBackupPath'] = this.fstabBackupPath;
      json[r'backend'] = this.backend;
      json[r'layout'] = this.layout;
      json[r'backendIdentity'] = this.backendIdentity;
      json[r'deviceRef'] = this.deviceRef;
      json[r'members'] = this.members;
    return json;
  }

  /// Returns a new [StorageRedundantSpaceOutcomeView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageRedundantSpaceOutcomeView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'spaceUid'), 'Required key "StorageRedundantSpaceOutcomeView[spaceUid]" is missing from JSON.');
        assert(json[r'spaceUid'] != null, 'Required key "StorageRedundantSpaceOutcomeView[spaceUid]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "StorageRedundantSpaceOutcomeView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "StorageRedundantSpaceOutcomeView[name]" has a null value in JSON.');
        assert(json.containsKey(r'management'), 'Required key "StorageRedundantSpaceOutcomeView[management]" is missing from JSON.');
        assert(json[r'management'] != null, 'Required key "StorageRedundantSpaceOutcomeView[management]" has a null value in JSON.');
        assert(json.containsKey(r'bindingUid'), 'Required key "StorageRedundantSpaceOutcomeView[bindingUid]" is missing from JSON.');
        assert(json[r'bindingUid'] != null, 'Required key "StorageRedundantSpaceOutcomeView[bindingUid]" has a null value in JSON.');
        assert(json.containsKey(r'fsUuid'), 'Required key "StorageRedundantSpaceOutcomeView[fsUuid]" is missing from JSON.');
        assert(json[r'fsUuid'] != null, 'Required key "StorageRedundantSpaceOutcomeView[fsUuid]" has a null value in JSON.');
        assert(json.containsKey(r'mountUid'), 'Required key "StorageRedundantSpaceOutcomeView[mountUid]" is missing from JSON.');
        assert(json[r'mountUid'] != null, 'Required key "StorageRedundantSpaceOutcomeView[mountUid]" has a null value in JSON.');
        assert(json.containsKey(r'mountState'), 'Required key "StorageRedundantSpaceOutcomeView[mountState]" is missing from JSON.');
        assert(json[r'mountState'] != null, 'Required key "StorageRedundantSpaceOutcomeView[mountState]" has a null value in JSON.');
        assert(json.containsKey(r'mountPoint'), 'Required key "StorageRedundantSpaceOutcomeView[mountPoint]" is missing from JSON.');
        assert(json[r'mountPoint'] != null, 'Required key "StorageRedundantSpaceOutcomeView[mountPoint]" has a null value in JSON.');
        assert(json.containsKey(r'fstabBackupPath'), 'Required key "StorageRedundantSpaceOutcomeView[fstabBackupPath]" is missing from JSON.');
        assert(json[r'fstabBackupPath'] != null, 'Required key "StorageRedundantSpaceOutcomeView[fstabBackupPath]" has a null value in JSON.');
        assert(json.containsKey(r'backend'), 'Required key "StorageRedundantSpaceOutcomeView[backend]" is missing from JSON.');
        assert(json[r'backend'] != null, 'Required key "StorageRedundantSpaceOutcomeView[backend]" has a null value in JSON.');
        assert(json.containsKey(r'layout'), 'Required key "StorageRedundantSpaceOutcomeView[layout]" is missing from JSON.');
        assert(json[r'layout'] != null, 'Required key "StorageRedundantSpaceOutcomeView[layout]" has a null value in JSON.');
        assert(json.containsKey(r'backendIdentity'), 'Required key "StorageRedundantSpaceOutcomeView[backendIdentity]" is missing from JSON.');
        assert(json[r'backendIdentity'] != null, 'Required key "StorageRedundantSpaceOutcomeView[backendIdentity]" has a null value in JSON.');
        assert(json.containsKey(r'deviceRef'), 'Required key "StorageRedundantSpaceOutcomeView[deviceRef]" is missing from JSON.');
        assert(json[r'deviceRef'] != null, 'Required key "StorageRedundantSpaceOutcomeView[deviceRef]" has a null value in JSON.');
        assert(json.containsKey(r'members'), 'Required key "StorageRedundantSpaceOutcomeView[members]" is missing from JSON.');
        assert(json[r'members'] != null, 'Required key "StorageRedundantSpaceOutcomeView[members]" has a null value in JSON.');
        return true;
      }());

      return StorageRedundantSpaceOutcomeView(
        spaceUid: mapValueOfType<String>(json, r'spaceUid')!,
        name: mapValueOfType<String>(json, r'name')!,
        management: mapValueOfType<String>(json, r'management')!,
        bindingUid: mapValueOfType<String>(json, r'bindingUid')!,
        fsUuid: mapValueOfType<String>(json, r'fsUuid')!,
        mountUid: mapValueOfType<String>(json, r'mountUid')!,
        mountState: mapValueOfType<String>(json, r'mountState')!,
        mountPoint: mapValueOfType<String>(json, r'mountPoint')!,
        fstabBackupPath: mapValueOfType<String>(json, r'fstabBackupPath')!,
        backend: mapValueOfType<String>(json, r'backend')!,
        layout: mapValueOfType<String>(json, r'layout')!,
        backendIdentity: mapValueOfType<String>(json, r'backendIdentity')!,
        deviceRef: mapValueOfType<String>(json, r'deviceRef')!,
        members: json[r'members'] is Iterable
            ? (json[r'members'] as Iterable).cast<String>().toList(growable: false)
            : const [],
      );
    }
    return null;
  }

  static List<StorageRedundantSpaceOutcomeView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageRedundantSpaceOutcomeView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageRedundantSpaceOutcomeView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageRedundantSpaceOutcomeView> mapFromJson(dynamic json) {
    final map = <String, StorageRedundantSpaceOutcomeView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageRedundantSpaceOutcomeView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageRedundantSpaceOutcomeView-objects as value to a dart map
  static Map<String, List<StorageRedundantSpaceOutcomeView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageRedundantSpaceOutcomeView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageRedundantSpaceOutcomeView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'spaceUid',
    'name',
    'management',
    'bindingUid',
    'fsUuid',
    'mountUid',
    'mountState',
    'mountPoint',
    'fstabBackupPath',
    'backend',
    'layout',
    'backendIdentity',
    'deviceRef',
    'members',
  };
}
