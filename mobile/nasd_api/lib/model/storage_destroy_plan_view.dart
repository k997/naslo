//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageDestroyPlanView {
  /// Returns a new [StorageDestroyPlanView] instance.
  StorageDestroyPlanView({
    required this.spaceUid,
    required this.bindingUid,
    required this.deviceName,
    required this.deviceMajorMinor,
    this.fsUuid,
    required this.identity,
    required this.anchor,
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

  /// 决策锚(sha256;destroy 请求必须原样携带
  String anchor;

  /// 设备分类呈现词(风险提示)
  StorageDestroyPlanViewDeviceClassEnum? deviceClass;

  /// 目标可能被多个主机访问,确认对话必须提示共享访问风险
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? sharedAccess;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageDestroyPlanView &&
    other.spaceUid == spaceUid &&
    other.bindingUid == bindingUid &&
    other.deviceName == deviceName &&
    other.deviceMajorMinor == deviceMajorMinor &&
    other.fsUuid == fsUuid &&
    other.identity == identity &&
    other.anchor == anchor &&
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
    (anchor.hashCode) +
    (deviceClass == null ? 0 : deviceClass!.hashCode) +
    (sharedAccess == null ? 0 : sharedAccess!.hashCode);

  @override
  String toString() => 'StorageDestroyPlanView[spaceUid=$spaceUid, bindingUid=$bindingUid, deviceName=$deviceName, deviceMajorMinor=$deviceMajorMinor, fsUuid=$fsUuid, identity=$identity, anchor=$anchor, deviceClass=$deviceClass, sharedAccess=$sharedAccess]';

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
      json[r'anchor'] = this.anchor;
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

  /// Returns a new [StorageDestroyPlanView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageDestroyPlanView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'spaceUid'), 'Required key "StorageDestroyPlanView[spaceUid]" is missing from JSON.');
        assert(json[r'spaceUid'] != null, 'Required key "StorageDestroyPlanView[spaceUid]" has a null value in JSON.');
        assert(json.containsKey(r'bindingUid'), 'Required key "StorageDestroyPlanView[bindingUid]" is missing from JSON.');
        assert(json[r'bindingUid'] != null, 'Required key "StorageDestroyPlanView[bindingUid]" has a null value in JSON.');
        assert(json.containsKey(r'deviceName'), 'Required key "StorageDestroyPlanView[deviceName]" is missing from JSON.');
        assert(json[r'deviceName'] != null, 'Required key "StorageDestroyPlanView[deviceName]" has a null value in JSON.');
        assert(json.containsKey(r'deviceMajorMinor'), 'Required key "StorageDestroyPlanView[deviceMajorMinor]" is missing from JSON.');
        assert(json[r'deviceMajorMinor'] != null, 'Required key "StorageDestroyPlanView[deviceMajorMinor]" has a null value in JSON.');
        assert(json.containsKey(r'identity'), 'Required key "StorageDestroyPlanView[identity]" is missing from JSON.');
        assert(json[r'identity'] != null, 'Required key "StorageDestroyPlanView[identity]" has a null value in JSON.');
        assert(json.containsKey(r'anchor'), 'Required key "StorageDestroyPlanView[anchor]" is missing from JSON.');
        assert(json[r'anchor'] != null, 'Required key "StorageDestroyPlanView[anchor]" has a null value in JSON.');
        return true;
      }());

      return StorageDestroyPlanView(
        spaceUid: mapValueOfType<String>(json, r'spaceUid')!,
        bindingUid: mapValueOfType<String>(json, r'bindingUid')!,
        deviceName: mapValueOfType<String>(json, r'deviceName')!,
        deviceMajorMinor: mapValueOfType<String>(json, r'deviceMajorMinor')!,
        fsUuid: mapValueOfType<String>(json, r'fsUuid'),
        identity: mapValueOfType<String>(json, r'identity')!,
        anchor: mapValueOfType<String>(json, r'anchor')!,
        deviceClass: StorageDestroyPlanViewDeviceClassEnum.fromJson(json[r'deviceClass']),
        sharedAccess: mapValueOfType<bool>(json, r'sharedAccess'),
      );
    }
    return null;
  }

  static List<StorageDestroyPlanView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageDestroyPlanView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageDestroyPlanView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageDestroyPlanView> mapFromJson(dynamic json) {
    final map = <String, StorageDestroyPlanView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageDestroyPlanView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageDestroyPlanView-objects as value to a dart map
  static Map<String, List<StorageDestroyPlanView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageDestroyPlanView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageDestroyPlanView.listFromJson(entry.value, growable: growable,);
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
    'anchor',
  };
}

/// 设备分类呈现词(风险提示)
enum StorageDestroyPlanViewDeviceClassEnum {
  standard._(r'standard'),
  advanced._(r'advanced'),
  unknown._(r'unknown'),
  ;

  /// Instantiate a new enum with the provided value.
  const StorageDestroyPlanViewDeviceClassEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [StorageDestroyPlanViewDeviceClassEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static StorageDestroyPlanViewDeviceClassEnum? fromJson(dynamic value) => StorageDestroyPlanViewDeviceClassEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [StorageDestroyPlanViewDeviceClassEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<StorageDestroyPlanViewDeviceClassEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageDestroyPlanViewDeviceClassEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageDestroyPlanViewDeviceClassEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [StorageDestroyPlanViewDeviceClassEnum] to String,
/// and [decode] dynamic data back to [StorageDestroyPlanViewDeviceClassEnum].
class StorageDestroyPlanViewDeviceClassEnumTypeTransformer {
  factory StorageDestroyPlanViewDeviceClassEnumTypeTransformer() => _instance ??= const StorageDestroyPlanViewDeviceClassEnumTypeTransformer._();

  const StorageDestroyPlanViewDeviceClassEnumTypeTransformer._();

  String encode(StorageDestroyPlanViewDeviceClassEnum data) => data._value;

  /// Returns the instance of [StorageDestroyPlanViewDeviceClassEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  StorageDestroyPlanViewDeviceClassEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is StorageDestroyPlanViewDeviceClassEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'standard': return StorageDestroyPlanViewDeviceClassEnum.standard;
        case r'advanced': return StorageDestroyPlanViewDeviceClassEnum.advanced;
        case r'unknown': return StorageDestroyPlanViewDeviceClassEnum.unknown;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static StorageDestroyPlanViewDeviceClassEnumTypeTransformer? _instance;
}
