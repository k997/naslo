//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageDiskInitRequest {
  /// Returns a new [StorageDiskInitRequest] instance.
  StorageDiskInitRequest({
    this.name,
    required this.deviceMajorMinor,
    required this.deviceRef,
    this.expectedWwn,
    this.expectedSerial,
    this.expectedSizeBytes,
    required this.table,
    required this.fsType,
    this.registerSpace,
    this.mountPoint,
    this.advancedStorage,
    this.sharedOwnershipConfirmed,
    required this.confirm,
  });

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? name;

  String deviceMajorMinor;

  String deviceRef;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? expectedWwn;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? expectedSerial;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? expectedSizeBytes;

  /// 分区表产品词 GPT|MBR
  String table;

  String fsType;

  /// 初始化后按分区登记存储空间(仅 GPT)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? registerSpace;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? mountPoint;

  /// 高级准入授权(目标为高级类设备时必携,缺席=typed 428)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? advancedStorage;

  /// 共享访问归属确认(目标为 iscsi/nvme-fabric 类设备时必携)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? sharedOwnershipConfirmed;

  /// 破坏性确认门,false=typed 428 零效应
  bool confirm;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageDiskInitRequest &&
    other.name == name &&
    other.deviceMajorMinor == deviceMajorMinor &&
    other.deviceRef == deviceRef &&
    other.expectedWwn == expectedWwn &&
    other.expectedSerial == expectedSerial &&
    other.expectedSizeBytes == expectedSizeBytes &&
    other.table == table &&
    other.fsType == fsType &&
    other.registerSpace == registerSpace &&
    other.mountPoint == mountPoint &&
    other.advancedStorage == advancedStorage &&
    other.sharedOwnershipConfirmed == sharedOwnershipConfirmed &&
    other.confirm == confirm;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (name == null ? 0 : name!.hashCode) +
    (deviceMajorMinor.hashCode) +
    (deviceRef.hashCode) +
    (expectedWwn == null ? 0 : expectedWwn!.hashCode) +
    (expectedSerial == null ? 0 : expectedSerial!.hashCode) +
    (expectedSizeBytes == null ? 0 : expectedSizeBytes!.hashCode) +
    (table.hashCode) +
    (fsType.hashCode) +
    (registerSpace == null ? 0 : registerSpace!.hashCode) +
    (mountPoint == null ? 0 : mountPoint!.hashCode) +
    (advancedStorage == null ? 0 : advancedStorage!.hashCode) +
    (sharedOwnershipConfirmed == null ? 0 : sharedOwnershipConfirmed!.hashCode) +
    (confirm.hashCode);

  @override
  String toString() => 'StorageDiskInitRequest[name=$name, deviceMajorMinor=$deviceMajorMinor, deviceRef=$deviceRef, expectedWwn=$expectedWwn, expectedSerial=$expectedSerial, expectedSizeBytes=$expectedSizeBytes, table=$table, fsType=$fsType, registerSpace=$registerSpace, mountPoint=$mountPoint, advancedStorage=$advancedStorage, sharedOwnershipConfirmed=$sharedOwnershipConfirmed, confirm=$confirm]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
    if (this.name != null) {
      json[r'name'] = this.name;
    } else {
      json[r'name'] = null;
    }
      json[r'deviceMajorMinor'] = this.deviceMajorMinor;
      json[r'deviceRef'] = this.deviceRef;
    if (this.expectedWwn != null) {
      json[r'expectedWwn'] = this.expectedWwn;
    } else {
      json[r'expectedWwn'] = null;
    }
    if (this.expectedSerial != null) {
      json[r'expectedSerial'] = this.expectedSerial;
    } else {
      json[r'expectedSerial'] = null;
    }
    if (this.expectedSizeBytes != null) {
      json[r'expectedSizeBytes'] = this.expectedSizeBytes;
    } else {
      json[r'expectedSizeBytes'] = null;
    }
      json[r'table'] = this.table;
      json[r'fsType'] = this.fsType;
    if (this.registerSpace != null) {
      json[r'registerSpace'] = this.registerSpace;
    } else {
      json[r'registerSpace'] = null;
    }
    if (this.mountPoint != null) {
      json[r'mountPoint'] = this.mountPoint;
    } else {
      json[r'mountPoint'] = null;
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
      json[r'confirm'] = this.confirm;
    return json;
  }

  /// Returns a new [StorageDiskInitRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageDiskInitRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'deviceMajorMinor'), 'Required key "StorageDiskInitRequest[deviceMajorMinor]" is missing from JSON.');
        assert(json[r'deviceMajorMinor'] != null, 'Required key "StorageDiskInitRequest[deviceMajorMinor]" has a null value in JSON.');
        assert(json.containsKey(r'deviceRef'), 'Required key "StorageDiskInitRequest[deviceRef]" is missing from JSON.');
        assert(json[r'deviceRef'] != null, 'Required key "StorageDiskInitRequest[deviceRef]" has a null value in JSON.');
        assert(json.containsKey(r'table'), 'Required key "StorageDiskInitRequest[table]" is missing from JSON.');
        assert(json[r'table'] != null, 'Required key "StorageDiskInitRequest[table]" has a null value in JSON.');
        assert(json.containsKey(r'fsType'), 'Required key "StorageDiskInitRequest[fsType]" is missing from JSON.');
        assert(json[r'fsType'] != null, 'Required key "StorageDiskInitRequest[fsType]" has a null value in JSON.');
        assert(json.containsKey(r'confirm'), 'Required key "StorageDiskInitRequest[confirm]" is missing from JSON.');
        assert(json[r'confirm'] != null, 'Required key "StorageDiskInitRequest[confirm]" has a null value in JSON.');
        return true;
      }());

      return StorageDiskInitRequest(
        name: mapValueOfType<String>(json, r'name'),
        deviceMajorMinor: mapValueOfType<String>(json, r'deviceMajorMinor')!,
        deviceRef: mapValueOfType<String>(json, r'deviceRef')!,
        expectedWwn: mapValueOfType<String>(json, r'expectedWwn'),
        expectedSerial: mapValueOfType<String>(json, r'expectedSerial'),
        expectedSizeBytes: mapValueOfType<int>(json, r'expectedSizeBytes'),
        table: mapValueOfType<String>(json, r'table')!,
        fsType: mapValueOfType<String>(json, r'fsType')!,
        registerSpace: mapValueOfType<bool>(json, r'registerSpace'),
        mountPoint: mapValueOfType<String>(json, r'mountPoint'),
        advancedStorage: mapValueOfType<bool>(json, r'advancedStorage'),
        sharedOwnershipConfirmed: mapValueOfType<bool>(json, r'sharedOwnershipConfirmed'),
        confirm: mapValueOfType<bool>(json, r'confirm')!,
      );
    }
    return null;
  }

  static List<StorageDiskInitRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageDiskInitRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageDiskInitRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageDiskInitRequest> mapFromJson(dynamic json) {
    final map = <String, StorageDiskInitRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageDiskInitRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageDiskInitRequest-objects as value to a dart map
  static Map<String, List<StorageDiskInitRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageDiskInitRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageDiskInitRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'deviceMajorMinor',
    'deviceRef',
    'table',
    'fsType',
    'confirm',
  };
}
