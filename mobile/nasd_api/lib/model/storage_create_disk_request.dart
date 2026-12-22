//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageCreateDiskRequest {
  /// Returns a new [StorageCreateDiskRequest] instance.
  StorageCreateDiskRequest({
    required this.name,
    required this.deviceMajorMinor,
    required this.deviceRef,
    this.expectedWwn,
    this.expectedSerial,
    this.expectedSizeBytes,
    required this.mountPoint,
    required this.fsType,
    this.mountOptions,
    this.advancedStorage,
    this.sharedOwnershipConfirmed,
  });

  String name;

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

  String mountPoint;

  String fsType;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? mountOptions;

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

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageCreateDiskRequest &&
    other.name == name &&
    other.deviceMajorMinor == deviceMajorMinor &&
    other.deviceRef == deviceRef &&
    other.expectedWwn == expectedWwn &&
    other.expectedSerial == expectedSerial &&
    other.expectedSizeBytes == expectedSizeBytes &&
    other.mountPoint == mountPoint &&
    other.fsType == fsType &&
    other.mountOptions == mountOptions &&
    other.advancedStorage == advancedStorage &&
    other.sharedOwnershipConfirmed == sharedOwnershipConfirmed;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (name.hashCode) +
    (deviceMajorMinor.hashCode) +
    (deviceRef.hashCode) +
    (expectedWwn == null ? 0 : expectedWwn!.hashCode) +
    (expectedSerial == null ? 0 : expectedSerial!.hashCode) +
    (expectedSizeBytes == null ? 0 : expectedSizeBytes!.hashCode) +
    (mountPoint.hashCode) +
    (fsType.hashCode) +
    (mountOptions == null ? 0 : mountOptions!.hashCode) +
    (advancedStorage == null ? 0 : advancedStorage!.hashCode) +
    (sharedOwnershipConfirmed == null ? 0 : sharedOwnershipConfirmed!.hashCode);

  @override
  String toString() => 'StorageCreateDiskRequest[name=$name, deviceMajorMinor=$deviceMajorMinor, deviceRef=$deviceRef, expectedWwn=$expectedWwn, expectedSerial=$expectedSerial, expectedSizeBytes=$expectedSizeBytes, mountPoint=$mountPoint, fsType=$fsType, mountOptions=$mountOptions, advancedStorage=$advancedStorage, sharedOwnershipConfirmed=$sharedOwnershipConfirmed]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'name'] = this.name;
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
      json[r'mountPoint'] = this.mountPoint;
      json[r'fsType'] = this.fsType;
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

  /// Returns a new [StorageCreateDiskRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageCreateDiskRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'name'), 'Required key "StorageCreateDiskRequest[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "StorageCreateDiskRequest[name]" has a null value in JSON.');
        assert(json.containsKey(r'deviceMajorMinor'), 'Required key "StorageCreateDiskRequest[deviceMajorMinor]" is missing from JSON.');
        assert(json[r'deviceMajorMinor'] != null, 'Required key "StorageCreateDiskRequest[deviceMajorMinor]" has a null value in JSON.');
        assert(json.containsKey(r'deviceRef'), 'Required key "StorageCreateDiskRequest[deviceRef]" is missing from JSON.');
        assert(json[r'deviceRef'] != null, 'Required key "StorageCreateDiskRequest[deviceRef]" has a null value in JSON.');
        assert(json.containsKey(r'mountPoint'), 'Required key "StorageCreateDiskRequest[mountPoint]" is missing from JSON.');
        assert(json[r'mountPoint'] != null, 'Required key "StorageCreateDiskRequest[mountPoint]" has a null value in JSON.');
        assert(json.containsKey(r'fsType'), 'Required key "StorageCreateDiskRequest[fsType]" is missing from JSON.');
        assert(json[r'fsType'] != null, 'Required key "StorageCreateDiskRequest[fsType]" has a null value in JSON.');
        return true;
      }());

      return StorageCreateDiskRequest(
        name: mapValueOfType<String>(json, r'name')!,
        deviceMajorMinor: mapValueOfType<String>(json, r'deviceMajorMinor')!,
        deviceRef: mapValueOfType<String>(json, r'deviceRef')!,
        expectedWwn: mapValueOfType<String>(json, r'expectedWwn'),
        expectedSerial: mapValueOfType<String>(json, r'expectedSerial'),
        expectedSizeBytes: mapValueOfType<int>(json, r'expectedSizeBytes'),
        mountPoint: mapValueOfType<String>(json, r'mountPoint')!,
        fsType: mapValueOfType<String>(json, r'fsType')!,
        mountOptions: mapValueOfType<String>(json, r'mountOptions'),
        advancedStorage: mapValueOfType<bool>(json, r'advancedStorage'),
        sharedOwnershipConfirmed: mapValueOfType<bool>(json, r'sharedOwnershipConfirmed'),
      );
    }
    return null;
  }

  static List<StorageCreateDiskRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageCreateDiskRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageCreateDiskRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageCreateDiskRequest> mapFromJson(dynamic json) {
    final map = <String, StorageCreateDiskRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageCreateDiskRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageCreateDiskRequest-objects as value to a dart map
  static Map<String, List<StorageCreateDiskRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageCreateDiskRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageCreateDiskRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'name',
    'deviceMajorMinor',
    'deviceRef',
    'mountPoint',
    'fsType',
  };
}
