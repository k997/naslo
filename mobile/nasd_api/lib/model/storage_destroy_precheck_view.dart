//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageDestroyPrecheckView {
  /// Returns a new [StorageDestroyPrecheckView] instance.
  StorageDestroyPrecheckView({
    required this.spaceUid,
    required this.bindingUid,
    required this.deviceName,
    required this.deviceMajorMinor,
    this.fsUuid,
    required this.identity,
    this.deviceClass,
    this.sharedAccess,
  });

  String spaceUid;

  String bindingUid;

  String deviceName;

  String deviceMajorMinor;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? fsUuid;

  String identity;

  /// 设备分类呈现词(风险提示;分类不构成拒绝条件)
  StorageDestroyPrecheckViewDeviceClassEnum? deviceClass;

  /// 目标可能被多个主机访问(iscsi/nvme-fabric),确认对话必须提示共享访问风险
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? sharedAccess;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageDestroyPrecheckView &&
    other.spaceUid == spaceUid &&
    other.bindingUid == bindingUid &&
    other.deviceName == deviceName &&
    other.deviceMajorMinor == deviceMajorMinor &&
    other.fsUuid == fsUuid &&
    other.identity == identity &&
    other.deviceClass == deviceClass &&
    other.sharedAccess == sharedAccess;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (spaceUid.hashCode) +
    (bindingUid.hashCode) +
    (deviceName.hashCode) +
    (deviceMajorMinor.hashCode) +
    (fsUuid == null ? 0 : fsUuid!.hashCode) +
    (identity.hashCode) +
    (deviceClass == null ? 0 : deviceClass!.hashCode) +
    (sharedAccess == null ? 0 : sharedAccess!.hashCode);

  @override
  String toString() => 'StorageDestroyPrecheckView[spaceUid=$spaceUid, bindingUid=$bindingUid, deviceName=$deviceName, deviceMajorMinor=$deviceMajorMinor, fsUuid=$fsUuid, identity=$identity, deviceClass=$deviceClass, sharedAccess=$sharedAccess]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'spaceUid'] = this.spaceUid;
      json[r'bindingUid'] = this.bindingUid;
      json[r'deviceName'] = this.deviceName;
      json[r'deviceMajorMinor'] = this.deviceMajorMinor;
    if (this.fsUuid != null) {
      json[r'fsUuid'] = this.fsUuid;
    } else {
      json[r'fsUuid'] = null;
    }
      json[r'identity'] = this.identity;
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
    return json;
  }

  /// Returns a new [StorageDestroyPrecheckView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageDestroyPrecheckView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'spaceUid'), 'Required key "StorageDestroyPrecheckView[spaceUid]" is missing from JSON.');
        assert(json[r'spaceUid'] != null, 'Required key "StorageDestroyPrecheckView[spaceUid]" has a null value in JSON.');
        assert(json.containsKey(r'bindingUid'), 'Required key "StorageDestroyPrecheckView[bindingUid]" is missing from JSON.');
        assert(json[r'bindingUid'] != null, 'Required key "StorageDestroyPrecheckView[bindingUid]" has a null value in JSON.');
        assert(json.containsKey(r'deviceName'), 'Required key "StorageDestroyPrecheckView[deviceName]" is missing from JSON.');
        assert(json[r'deviceName'] != null, 'Required key "StorageDestroyPrecheckView[deviceName]" has a null value in JSON.');
        assert(json.containsKey(r'deviceMajorMinor'), 'Required key "StorageDestroyPrecheckView[deviceMajorMinor]" is missing from JSON.');
        assert(json[r'deviceMajorMinor'] != null, 'Required key "StorageDestroyPrecheckView[deviceMajorMinor]" has a null value in JSON.');
        assert(json.containsKey(r'identity'), 'Required key "StorageDestroyPrecheckView[identity]" is missing from JSON.');
        assert(json[r'identity'] != null, 'Required key "StorageDestroyPrecheckView[identity]" has a null value in JSON.');
        return true;
      }());

      return StorageDestroyPrecheckView(
        spaceUid: mapValueOfType<String>(json, r'spaceUid')!,
        bindingUid: mapValueOfType<String>(json, r'bindingUid')!,
        deviceName: mapValueOfType<String>(json, r'deviceName')!,
        deviceMajorMinor: mapValueOfType<String>(json, r'deviceMajorMinor')!,
        fsUuid: mapValueOfType<String>(json, r'fsUuid'),
        identity: mapValueOfType<String>(json, r'identity')!,
        deviceClass: StorageDestroyPrecheckViewDeviceClassEnum.fromJson(json[r'deviceClass']),
        sharedAccess: mapValueOfType<bool>(json, r'sharedAccess'),
      );
    }
    return null;
  }

  static List<StorageDestroyPrecheckView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageDestroyPrecheckView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageDestroyPrecheckView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageDestroyPrecheckView> mapFromJson(dynamic json) {
    final map = <String, StorageDestroyPrecheckView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageDestroyPrecheckView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageDestroyPrecheckView-objects as value to a dart map
  static Map<String, List<StorageDestroyPrecheckView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageDestroyPrecheckView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageDestroyPrecheckView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'spaceUid',
    'bindingUid',
    'deviceName',
    'deviceMajorMinor',
    'identity',
  };
}

/// 设备分类呈现词(风险提示;分类不构成拒绝条件)
enum StorageDestroyPrecheckViewDeviceClassEnum {
  standard._(r'standard'),
  advanced._(r'advanced'),
  unknown._(r'unknown'),
  ;

  /// Instantiate a new enum with the provided value.
  const StorageDestroyPrecheckViewDeviceClassEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [StorageDestroyPrecheckViewDeviceClassEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static StorageDestroyPrecheckViewDeviceClassEnum? fromJson(dynamic value) => StorageDestroyPrecheckViewDeviceClassEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [StorageDestroyPrecheckViewDeviceClassEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<StorageDestroyPrecheckViewDeviceClassEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageDestroyPrecheckViewDeviceClassEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageDestroyPrecheckViewDeviceClassEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [StorageDestroyPrecheckViewDeviceClassEnum] to String,
/// and [decode] dynamic data back to [StorageDestroyPrecheckViewDeviceClassEnum].
class StorageDestroyPrecheckViewDeviceClassEnumTypeTransformer {
  factory StorageDestroyPrecheckViewDeviceClassEnumTypeTransformer() => _instance ??= const StorageDestroyPrecheckViewDeviceClassEnumTypeTransformer._();

  const StorageDestroyPrecheckViewDeviceClassEnumTypeTransformer._();

  String encode(StorageDestroyPrecheckViewDeviceClassEnum data) => data._value;

  /// Returns the instance of [StorageDestroyPrecheckViewDeviceClassEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  StorageDestroyPrecheckViewDeviceClassEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is StorageDestroyPrecheckViewDeviceClassEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'standard': return StorageDestroyPrecheckViewDeviceClassEnum.standard;
        case r'advanced': return StorageDestroyPrecheckViewDeviceClassEnum.advanced;
        case r'unknown': return StorageDestroyPrecheckViewDeviceClassEnum.unknown;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static StorageDestroyPrecheckViewDeviceClassEnumTypeTransformer? _instance;
}
