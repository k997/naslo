//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageZFSImportExported200Response {
  /// Returns a new [StorageZFSImportExported200Response] instance.
  StorageZFSImportExported200Response({
    required this.spaceUid,
    required this.recordUid,
    required this.poolName,
    required this.poolGuid,
    required this.state,
    required this.mountPoint,
  });

  String spaceUid;

  String recordUid;

  String poolName;

  String poolGuid;

  StorageZFSImportExported200ResponseStateEnum state;

  String mountPoint;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageZFSImportExported200Response &&
    other.spaceUid == spaceUid &&
    other.recordUid == recordUid &&
    other.poolName == poolName &&
    other.poolGuid == poolGuid &&
    other.state == state &&
    other.mountPoint == mountPoint;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (spaceUid.hashCode) +
    (recordUid.hashCode) +
    (poolName.hashCode) +
    (poolGuid.hashCode) +
    (state.hashCode) +
    (mountPoint.hashCode);

  @override
  String toString() => 'StorageZFSImportExported200Response[spaceUid=$spaceUid, recordUid=$recordUid, poolName=$poolName, poolGuid=$poolGuid, state=$state, mountPoint=$mountPoint]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'spaceUid'] = this.spaceUid;
      json[r'recordUid'] = this.recordUid;
      json[r'poolName'] = this.poolName;
      json[r'poolGuid'] = this.poolGuid;
      json[r'state'] = this.state;
      json[r'mountPoint'] = this.mountPoint;
    return json;
  }

  /// Returns a new [StorageZFSImportExported200Response] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageZFSImportExported200Response? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'spaceUid'), 'Required key "StorageZFSImportExported200Response[spaceUid]" is missing from JSON.');
        assert(json[r'spaceUid'] != null, 'Required key "StorageZFSImportExported200Response[spaceUid]" has a null value in JSON.');
        assert(json.containsKey(r'recordUid'), 'Required key "StorageZFSImportExported200Response[recordUid]" is missing from JSON.');
        assert(json[r'recordUid'] != null, 'Required key "StorageZFSImportExported200Response[recordUid]" has a null value in JSON.');
        assert(json.containsKey(r'poolName'), 'Required key "StorageZFSImportExported200Response[poolName]" is missing from JSON.');
        assert(json[r'poolName'] != null, 'Required key "StorageZFSImportExported200Response[poolName]" has a null value in JSON.');
        assert(json.containsKey(r'poolGuid'), 'Required key "StorageZFSImportExported200Response[poolGuid]" is missing from JSON.');
        assert(json[r'poolGuid'] != null, 'Required key "StorageZFSImportExported200Response[poolGuid]" has a null value in JSON.');
        assert(json.containsKey(r'state'), 'Required key "StorageZFSImportExported200Response[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "StorageZFSImportExported200Response[state]" has a null value in JSON.');
        assert(json.containsKey(r'mountPoint'), 'Required key "StorageZFSImportExported200Response[mountPoint]" is missing from JSON.');
        assert(json[r'mountPoint'] != null, 'Required key "StorageZFSImportExported200Response[mountPoint]" has a null value in JSON.');
        return true;
      }());

      return StorageZFSImportExported200Response(
        spaceUid: mapValueOfType<String>(json, r'spaceUid')!,
        recordUid: mapValueOfType<String>(json, r'recordUid')!,
        poolName: mapValueOfType<String>(json, r'poolName')!,
        poolGuid: mapValueOfType<String>(json, r'poolGuid')!,
        state: StorageZFSImportExported200ResponseStateEnum.fromJson(json[r'state'])!,
        mountPoint: mapValueOfType<String>(json, r'mountPoint')!,
      );
    }
    return null;
  }

  static List<StorageZFSImportExported200Response> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageZFSImportExported200Response>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageZFSImportExported200Response.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageZFSImportExported200Response> mapFromJson(dynamic json) {
    final map = <String, StorageZFSImportExported200Response>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageZFSImportExported200Response.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageZFSImportExported200Response-objects as value to a dart map
  static Map<String, List<StorageZFSImportExported200Response>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageZFSImportExported200Response>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageZFSImportExported200Response.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'spaceUid',
    'recordUid',
    'poolName',
    'poolGuid',
    'state',
    'mountPoint',
  };
}


enum StorageZFSImportExported200ResponseStateEnum {
  PENDING._(r'PENDING'),
  MOUNTED._(r'MOUNTED'),
  ;

  /// Instantiate a new enum with the provided value.
  const StorageZFSImportExported200ResponseStateEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [StorageZFSImportExported200ResponseStateEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static StorageZFSImportExported200ResponseStateEnum? fromJson(dynamic value) => StorageZFSImportExported200ResponseStateEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [StorageZFSImportExported200ResponseStateEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<StorageZFSImportExported200ResponseStateEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageZFSImportExported200ResponseStateEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageZFSImportExported200ResponseStateEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [StorageZFSImportExported200ResponseStateEnum] to String,
/// and [decode] dynamic data back to [StorageZFSImportExported200ResponseStateEnum].
class StorageZFSImportExported200ResponseStateEnumTypeTransformer {
  factory StorageZFSImportExported200ResponseStateEnumTypeTransformer() => _instance ??= const StorageZFSImportExported200ResponseStateEnumTypeTransformer._();

  const StorageZFSImportExported200ResponseStateEnumTypeTransformer._();

  String encode(StorageZFSImportExported200ResponseStateEnum data) => data._value;

  /// Returns the instance of [StorageZFSImportExported200ResponseStateEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  StorageZFSImportExported200ResponseStateEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is StorageZFSImportExported200ResponseStateEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'PENDING': return StorageZFSImportExported200ResponseStateEnum.PENDING;
        case r'MOUNTED': return StorageZFSImportExported200ResponseStateEnum.MOUNTED;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static StorageZFSImportExported200ResponseStateEnumTypeTransformer? _instance;
}
