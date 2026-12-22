//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageZFSExport200Response {
  /// Returns a new [StorageZFSExport200Response] instance.
  StorageZFSExport200Response({
    required this.spaceUid,
    required this.recordUid,
    required this.poolName,
    required this.poolGuid,
    required this.state,
    required this.availability,
  });

  String spaceUid;

  String recordUid;

  String poolName;

  String poolGuid;

  StorageZFSExport200ResponseStateEnum state;

  StorageZFSExport200ResponseAvailabilityEnum availability;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageZFSExport200Response &&
    other.spaceUid == spaceUid &&
    other.recordUid == recordUid &&
    other.poolName == poolName &&
    other.poolGuid == poolGuid &&
    other.state == state &&
    other.availability == availability;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (spaceUid.hashCode) +
    (recordUid.hashCode) +
    (poolName.hashCode) +
    (poolGuid.hashCode) +
    (state.hashCode) +
    (availability.hashCode);

  @override
  String toString() => 'StorageZFSExport200Response[spaceUid=$spaceUid, recordUid=$recordUid, poolName=$poolName, poolGuid=$poolGuid, state=$state, availability=$availability]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'spaceUid'] = this.spaceUid;
      json[r'recordUid'] = this.recordUid;
      json[r'poolName'] = this.poolName;
      json[r'poolGuid'] = this.poolGuid;
      json[r'state'] = this.state;
      json[r'availability'] = this.availability;
    return json;
  }

  /// Returns a new [StorageZFSExport200Response] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageZFSExport200Response? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'spaceUid'), 'Required key "StorageZFSExport200Response[spaceUid]" is missing from JSON.');
        assert(json[r'spaceUid'] != null, 'Required key "StorageZFSExport200Response[spaceUid]" has a null value in JSON.');
        assert(json.containsKey(r'recordUid'), 'Required key "StorageZFSExport200Response[recordUid]" is missing from JSON.');
        assert(json[r'recordUid'] != null, 'Required key "StorageZFSExport200Response[recordUid]" has a null value in JSON.');
        assert(json.containsKey(r'poolName'), 'Required key "StorageZFSExport200Response[poolName]" is missing from JSON.');
        assert(json[r'poolName'] != null, 'Required key "StorageZFSExport200Response[poolName]" has a null value in JSON.');
        assert(json.containsKey(r'poolGuid'), 'Required key "StorageZFSExport200Response[poolGuid]" is missing from JSON.');
        assert(json[r'poolGuid'] != null, 'Required key "StorageZFSExport200Response[poolGuid]" has a null value in JSON.');
        assert(json.containsKey(r'state'), 'Required key "StorageZFSExport200Response[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "StorageZFSExport200Response[state]" has a null value in JSON.');
        assert(json.containsKey(r'availability'), 'Required key "StorageZFSExport200Response[availability]" is missing from JSON.');
        assert(json[r'availability'] != null, 'Required key "StorageZFSExport200Response[availability]" has a null value in JSON.');
        return true;
      }());

      return StorageZFSExport200Response(
        spaceUid: mapValueOfType<String>(json, r'spaceUid')!,
        recordUid: mapValueOfType<String>(json, r'recordUid')!,
        poolName: mapValueOfType<String>(json, r'poolName')!,
        poolGuid: mapValueOfType<String>(json, r'poolGuid')!,
        state: StorageZFSExport200ResponseStateEnum.fromJson(json[r'state'])!,
        availability: StorageZFSExport200ResponseAvailabilityEnum.fromJson(json[r'availability'])!,
      );
    }
    return null;
  }

  static List<StorageZFSExport200Response> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageZFSExport200Response>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageZFSExport200Response.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageZFSExport200Response> mapFromJson(dynamic json) {
    final map = <String, StorageZFSExport200Response>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageZFSExport200Response.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageZFSExport200Response-objects as value to a dart map
  static Map<String, List<StorageZFSExport200Response>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageZFSExport200Response>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageZFSExport200Response.listFromJson(entry.value, growable: growable,);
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
    'availability',
  };
}


enum StorageZFSExport200ResponseStateEnum {
  EXPORTED._(r'EXPORTED'),
  ;

  /// Instantiate a new enum with the provided value.
  const StorageZFSExport200ResponseStateEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [StorageZFSExport200ResponseStateEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static StorageZFSExport200ResponseStateEnum? fromJson(dynamic value) => StorageZFSExport200ResponseStateEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [StorageZFSExport200ResponseStateEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<StorageZFSExport200ResponseStateEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageZFSExport200ResponseStateEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageZFSExport200ResponseStateEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [StorageZFSExport200ResponseStateEnum] to String,
/// and [decode] dynamic data back to [StorageZFSExport200ResponseStateEnum].
class StorageZFSExport200ResponseStateEnumTypeTransformer {
  factory StorageZFSExport200ResponseStateEnumTypeTransformer() => _instance ??= const StorageZFSExport200ResponseStateEnumTypeTransformer._();

  const StorageZFSExport200ResponseStateEnumTypeTransformer._();

  String encode(StorageZFSExport200ResponseStateEnum data) => data._value;

  /// Returns the instance of [StorageZFSExport200ResponseStateEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  StorageZFSExport200ResponseStateEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is StorageZFSExport200ResponseStateEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'EXPORTED': return StorageZFSExport200ResponseStateEnum.EXPORTED;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static StorageZFSExport200ResponseStateEnumTypeTransformer? _instance;
}



enum StorageZFSExport200ResponseAvailabilityEnum {
  unavailable._(r'Unavailable'),
  ;

  /// Instantiate a new enum with the provided value.
  const StorageZFSExport200ResponseAvailabilityEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [StorageZFSExport200ResponseAvailabilityEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static StorageZFSExport200ResponseAvailabilityEnum? fromJson(dynamic value) => StorageZFSExport200ResponseAvailabilityEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [StorageZFSExport200ResponseAvailabilityEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<StorageZFSExport200ResponseAvailabilityEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageZFSExport200ResponseAvailabilityEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageZFSExport200ResponseAvailabilityEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [StorageZFSExport200ResponseAvailabilityEnum] to String,
/// and [decode] dynamic data back to [StorageZFSExport200ResponseAvailabilityEnum].
class StorageZFSExport200ResponseAvailabilityEnumTypeTransformer {
  factory StorageZFSExport200ResponseAvailabilityEnumTypeTransformer() => _instance ??= const StorageZFSExport200ResponseAvailabilityEnumTypeTransformer._();

  const StorageZFSExport200ResponseAvailabilityEnumTypeTransformer._();

  String encode(StorageZFSExport200ResponseAvailabilityEnum data) => data._value;

  /// Returns the instance of [StorageZFSExport200ResponseAvailabilityEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  StorageZFSExport200ResponseAvailabilityEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is StorageZFSExport200ResponseAvailabilityEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'Unavailable': return StorageZFSExport200ResponseAvailabilityEnum.unavailable;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static StorageZFSExport200ResponseAvailabilityEnumTypeTransformer? _instance;
}
