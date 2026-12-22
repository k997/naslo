//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageSpaceOutcomeView {
  /// Returns a new [StorageSpaceOutcomeView] instance.
  StorageSpaceOutcomeView({
    required this.spaceUid,
    required this.name,
    required this.management,
    required this.bindingUid,
    required this.fsUuid,
    required this.mountUid,
    required this.mountState,
    required this.mountPoint,
    required this.fstabBackupPath,
  });

  String spaceUid;

  String name;

  String management;

  String bindingUid;

  String fsUuid;

  String mountUid;

  /// PENDING/APPLIED(fstab 台账)或 MOUNTED(ZFS 数据集挂载结算
  String mountState;

  String mountPoint;

  String fstabBackupPath;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageSpaceOutcomeView &&
    other.spaceUid == spaceUid &&
    other.name == name &&
    other.management == management &&
    other.bindingUid == bindingUid &&
    other.fsUuid == fsUuid &&
    other.mountUid == mountUid &&
    other.mountState == mountState &&
    other.mountPoint == mountPoint &&
    other.fstabBackupPath == fstabBackupPath;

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
    (fstabBackupPath.hashCode);

  @override
  String toString() => 'StorageSpaceOutcomeView[spaceUid=$spaceUid, name=$name, management=$management, bindingUid=$bindingUid, fsUuid=$fsUuid, mountUid=$mountUid, mountState=$mountState, mountPoint=$mountPoint, fstabBackupPath=$fstabBackupPath]';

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
    return json;
  }

  /// Returns a new [StorageSpaceOutcomeView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageSpaceOutcomeView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'spaceUid'), 'Required key "StorageSpaceOutcomeView[spaceUid]" is missing from JSON.');
        assert(json[r'spaceUid'] != null, 'Required key "StorageSpaceOutcomeView[spaceUid]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "StorageSpaceOutcomeView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "StorageSpaceOutcomeView[name]" has a null value in JSON.');
        assert(json.containsKey(r'management'), 'Required key "StorageSpaceOutcomeView[management]" is missing from JSON.');
        assert(json[r'management'] != null, 'Required key "StorageSpaceOutcomeView[management]" has a null value in JSON.');
        assert(json.containsKey(r'bindingUid'), 'Required key "StorageSpaceOutcomeView[bindingUid]" is missing from JSON.');
        assert(json[r'bindingUid'] != null, 'Required key "StorageSpaceOutcomeView[bindingUid]" has a null value in JSON.');
        assert(json.containsKey(r'fsUuid'), 'Required key "StorageSpaceOutcomeView[fsUuid]" is missing from JSON.');
        assert(json[r'fsUuid'] != null, 'Required key "StorageSpaceOutcomeView[fsUuid]" has a null value in JSON.');
        assert(json.containsKey(r'mountUid'), 'Required key "StorageSpaceOutcomeView[mountUid]" is missing from JSON.');
        assert(json[r'mountUid'] != null, 'Required key "StorageSpaceOutcomeView[mountUid]" has a null value in JSON.');
        assert(json.containsKey(r'mountState'), 'Required key "StorageSpaceOutcomeView[mountState]" is missing from JSON.');
        assert(json[r'mountState'] != null, 'Required key "StorageSpaceOutcomeView[mountState]" has a null value in JSON.');
        assert(json.containsKey(r'mountPoint'), 'Required key "StorageSpaceOutcomeView[mountPoint]" is missing from JSON.');
        assert(json[r'mountPoint'] != null, 'Required key "StorageSpaceOutcomeView[mountPoint]" has a null value in JSON.');
        assert(json.containsKey(r'fstabBackupPath'), 'Required key "StorageSpaceOutcomeView[fstabBackupPath]" is missing from JSON.');
        assert(json[r'fstabBackupPath'] != null, 'Required key "StorageSpaceOutcomeView[fstabBackupPath]" has a null value in JSON.');
        return true;
      }());

      return StorageSpaceOutcomeView(
        spaceUid: mapValueOfType<String>(json, r'spaceUid')!,
        name: mapValueOfType<String>(json, r'name')!,
        management: mapValueOfType<String>(json, r'management')!,
        bindingUid: mapValueOfType<String>(json, r'bindingUid')!,
        fsUuid: mapValueOfType<String>(json, r'fsUuid')!,
        mountUid: mapValueOfType<String>(json, r'mountUid')!,
        mountState: mapValueOfType<String>(json, r'mountState')!,
        mountPoint: mapValueOfType<String>(json, r'mountPoint')!,
        fstabBackupPath: mapValueOfType<String>(json, r'fstabBackupPath')!,
      );
    }
    return null;
  }

  static List<StorageSpaceOutcomeView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageSpaceOutcomeView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageSpaceOutcomeView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageSpaceOutcomeView> mapFromJson(dynamic json) {
    final map = <String, StorageSpaceOutcomeView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageSpaceOutcomeView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageSpaceOutcomeView-objects as value to a dart map
  static Map<String, List<StorageSpaceOutcomeView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageSpaceOutcomeView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageSpaceOutcomeView.listFromJson(entry.value, growable: growable,);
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
  };
}
