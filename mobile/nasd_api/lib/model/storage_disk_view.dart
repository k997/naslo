//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageDiskView {
  /// Returns a new [StorageDiskView] instance.
  StorageDiskView({
    required this.majorMinor,
    required this.name,
    required this.deviceType,
    required this.sizeBytes,
    this.readOnly,
    this.fstype,
    this.uuid,
    this.label,
    this.wwn,
    this.serial,
    this.transport,
    this.deviceClass,
    this.sharedAccess,
    this.ioErrCount,
    required this.judgement,
    this.reasons = const [],
  });

  /// boot 期身份 major:minor
  String majorMinor;

  String name;

  String deviceType;

  int sizeBytes;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? readOnly;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? fstype;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? uuid;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? label;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? wwn;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? serial;

  /// 传输层证据词(sata/sas/nvme/nvme-fabric/virtio/usb/iscsi/mmc;none=虚拟块设备;unknown=不可分类)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? transport;

  /// 设备分类呈现词(与判定分开报告,不构成拒绝条件)
  StorageDiskViewDeviceClassEnum? deviceClass;

  /// 传输层证据表明设备可能被多个主机访问(iscsi/nvme-fabric)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? sharedAccess;

  /// null = 计数缺席或不可读
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? ioErrCount;

  /// 五级判定
  String judgement;

  List<String> reasons;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageDiskView &&
    other.majorMinor == majorMinor &&
    other.name == name &&
    other.deviceType == deviceType &&
    other.sizeBytes == sizeBytes &&
    other.readOnly == readOnly &&
    other.fstype == fstype &&
    other.uuid == uuid &&
    other.label == label &&
    other.wwn == wwn &&
    other.serial == serial &&
    other.transport == transport &&
    other.deviceClass == deviceClass &&
    other.sharedAccess == sharedAccess &&
    other.ioErrCount == ioErrCount &&
    other.judgement == judgement &&
    _deepEquality.equals(other.reasons, reasons);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (majorMinor.hashCode) +
    (name.hashCode) +
    (deviceType.hashCode) +
    (sizeBytes.hashCode) +
    (readOnly == null ? 0 : readOnly!.hashCode) +
    (fstype == null ? 0 : fstype!.hashCode) +
    (uuid == null ? 0 : uuid!.hashCode) +
    (label == null ? 0 : label!.hashCode) +
    (wwn == null ? 0 : wwn!.hashCode) +
    (serial == null ? 0 : serial!.hashCode) +
    (transport == null ? 0 : transport!.hashCode) +
    (deviceClass == null ? 0 : deviceClass!.hashCode) +
    (sharedAccess == null ? 0 : sharedAccess!.hashCode) +
    (ioErrCount == null ? 0 : ioErrCount!.hashCode) +
    (judgement.hashCode) +
    (reasons.hashCode);

  @override
  String toString() => 'StorageDiskView[majorMinor=$majorMinor, name=$name, deviceType=$deviceType, sizeBytes=$sizeBytes, readOnly=$readOnly, fstype=$fstype, uuid=$uuid, label=$label, wwn=$wwn, serial=$serial, transport=$transport, deviceClass=$deviceClass, sharedAccess=$sharedAccess, ioErrCount=$ioErrCount, judgement=$judgement, reasons=$reasons]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'majorMinor'] = this.majorMinor;
      json[r'name'] = this.name;
      json[r'deviceType'] = this.deviceType;
      json[r'sizeBytes'] = this.sizeBytes;
    if (this.readOnly != null) {
      json[r'readOnly'] = this.readOnly;
    } else {
      json[r'readOnly'] = null;
    }
    if (this.fstype != null) {
      json[r'fstype'] = this.fstype;
    } else {
      json[r'fstype'] = null;
    }
    if (this.uuid != null) {
      json[r'uuid'] = this.uuid;
    } else {
      json[r'uuid'] = null;
    }
    if (this.label != null) {
      json[r'label'] = this.label;
    } else {
      json[r'label'] = null;
    }
    if (this.wwn != null) {
      json[r'wwn'] = this.wwn;
    } else {
      json[r'wwn'] = null;
    }
    if (this.serial != null) {
      json[r'serial'] = this.serial;
    } else {
      json[r'serial'] = null;
    }
    if (this.transport != null) {
      json[r'transport'] = this.transport;
    } else {
      json[r'transport'] = null;
    }
    if (this.deviceClass != null) {
      json[r'deviceClass'] = this.deviceClass;
    } else {
      json[r'deviceClass'] = null;
    }
    if (this.sharedAccess != null) {
      json[r'sharedAccess'] = this.sharedAccess;
    } else {
      json[r'sharedAccess'] = null;
    }
    if (this.ioErrCount != null) {
      json[r'ioErrCount'] = this.ioErrCount;
    } else {
      json[r'ioErrCount'] = null;
    }
      json[r'judgement'] = this.judgement;
      json[r'reasons'] = this.reasons;
    return json;
  }

  /// Returns a new [StorageDiskView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageDiskView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'majorMinor'), 'Required key "StorageDiskView[majorMinor]" is missing from JSON.');
        assert(json[r'majorMinor'] != null, 'Required key "StorageDiskView[majorMinor]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "StorageDiskView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "StorageDiskView[name]" has a null value in JSON.');
        assert(json.containsKey(r'deviceType'), 'Required key "StorageDiskView[deviceType]" is missing from JSON.');
        assert(json[r'deviceType'] != null, 'Required key "StorageDiskView[deviceType]" has a null value in JSON.');
        assert(json.containsKey(r'sizeBytes'), 'Required key "StorageDiskView[sizeBytes]" is missing from JSON.');
        assert(json[r'sizeBytes'] != null, 'Required key "StorageDiskView[sizeBytes]" has a null value in JSON.');
        assert(json.containsKey(r'judgement'), 'Required key "StorageDiskView[judgement]" is missing from JSON.');
        assert(json[r'judgement'] != null, 'Required key "StorageDiskView[judgement]" has a null value in JSON.');
        assert(json.containsKey(r'reasons'), 'Required key "StorageDiskView[reasons]" is missing from JSON.');
        assert(json[r'reasons'] != null, 'Required key "StorageDiskView[reasons]" has a null value in JSON.');
        return true;
      }());

      return StorageDiskView(
        majorMinor: mapValueOfType<String>(json, r'majorMinor')!,
        name: mapValueOfType<String>(json, r'name')!,
        deviceType: mapValueOfType<String>(json, r'deviceType')!,
        sizeBytes: mapValueOfType<int>(json, r'sizeBytes')!,
        readOnly: mapValueOfType<bool>(json, r'readOnly'),
        fstype: mapValueOfType<String>(json, r'fstype'),
        uuid: mapValueOfType<String>(json, r'uuid'),
        label: mapValueOfType<String>(json, r'label'),
        wwn: mapValueOfType<String>(json, r'wwn'),
        serial: mapValueOfType<String>(json, r'serial'),
        transport: mapValueOfType<String>(json, r'transport'),
        deviceClass: StorageDiskViewDeviceClassEnum.fromJson(json[r'deviceClass']),
        sharedAccess: mapValueOfType<bool>(json, r'sharedAccess'),
        ioErrCount: mapValueOfType<int>(json, r'ioErrCount'),
        judgement: mapValueOfType<String>(json, r'judgement')!,
        reasons: json[r'reasons'] is Iterable
            ? (json[r'reasons'] as Iterable).cast<String>().toList(growable: false)
            : const [],
      );
    }
    return null;
  }

  static List<StorageDiskView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageDiskView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageDiskView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageDiskView> mapFromJson(dynamic json) {
    final map = <String, StorageDiskView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageDiskView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageDiskView-objects as value to a dart map
  static Map<String, List<StorageDiskView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageDiskView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageDiskView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'majorMinor',
    'name',
    'deviceType',
    'sizeBytes',
    'judgement',
    'reasons',
  };
}

/// 设备分类呈现词(与判定分开报告,不构成拒绝条件)
enum StorageDiskViewDeviceClassEnum {
  standard._(r'standard'),
  advanced._(r'advanced'),
  unknown._(r'unknown'),
  ;

  /// Instantiate a new enum with the provided value.
  const StorageDiskViewDeviceClassEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [StorageDiskViewDeviceClassEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static StorageDiskViewDeviceClassEnum? fromJson(dynamic value) => StorageDiskViewDeviceClassEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [StorageDiskViewDeviceClassEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<StorageDiskViewDeviceClassEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageDiskViewDeviceClassEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageDiskViewDeviceClassEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [StorageDiskViewDeviceClassEnum] to String,
/// and [decode] dynamic data back to [StorageDiskViewDeviceClassEnum].
class StorageDiskViewDeviceClassEnumTypeTransformer {
  factory StorageDiskViewDeviceClassEnumTypeTransformer() => _instance ??= const StorageDiskViewDeviceClassEnumTypeTransformer._();

  const StorageDiskViewDeviceClassEnumTypeTransformer._();

  String encode(StorageDiskViewDeviceClassEnum data) => data._value;

  /// Returns the instance of [StorageDiskViewDeviceClassEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  StorageDiskViewDeviceClassEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is StorageDiskViewDeviceClassEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'standard': return StorageDiskViewDeviceClassEnum.standard;
        case r'advanced': return StorageDiskViewDeviceClassEnum.advanced;
        case r'unknown': return StorageDiskViewDeviceClassEnum.unknown;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static StorageDiskViewDeviceClassEnumTypeTransformer? _instance;
}
