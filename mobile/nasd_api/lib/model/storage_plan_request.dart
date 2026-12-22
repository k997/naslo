//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StoragePlanRequest {
  /// Returns a new [StoragePlanRequest] instance.
  StoragePlanRequest({
    required this.goal,
  });

  StoragePlanRequestGoalEnum goal;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StoragePlanRequest &&
    other.goal == goal;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (goal.hashCode);

  @override
  String toString() => 'StoragePlanRequest[goal=$goal]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'goal'] = this.goal;
    return json;
  }

  /// Returns a new [StoragePlanRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StoragePlanRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'goal'), 'Required key "StoragePlanRequest[goal]" is missing from JSON.');
        assert(json[r'goal'] != null, 'Required key "StoragePlanRequest[goal]" has a null value in JSON.');
        return true;
      }());

      return StoragePlanRequest(
        goal: StoragePlanRequestGoalEnum.fromJson(json[r'goal'])!,
      );
    }
    return null;
  }

  static List<StoragePlanRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StoragePlanRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StoragePlanRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StoragePlanRequest> mapFromJson(dynamic json) {
    final map = <String, StoragePlanRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StoragePlanRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StoragePlanRequest-objects as value to a dart map
  static Map<String, List<StoragePlanRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StoragePlanRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StoragePlanRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'goal',
  };
}


enum StoragePlanRequestGoalEnum {
  SINGLE_DISK._(r'SINGLE_DISK'),
  CAPACITY_FIRST._(r'CAPACITY_FIRST'),
  SINGLE_DISK_PROTECTION._(r'SINGLE_DISK_PROTECTION'),
  DUAL_DISK_PROTECTION._(r'DUAL_DISK_PROTECTION'),
  EXISTING_DIRECTORY._(r'EXISTING_DIRECTORY'),
  ;

  /// Instantiate a new enum with the provided value.
  const StoragePlanRequestGoalEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [StoragePlanRequestGoalEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static StoragePlanRequestGoalEnum? fromJson(dynamic value) => StoragePlanRequestGoalEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [StoragePlanRequestGoalEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<StoragePlanRequestGoalEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StoragePlanRequestGoalEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StoragePlanRequestGoalEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [StoragePlanRequestGoalEnum] to String,
/// and [decode] dynamic data back to [StoragePlanRequestGoalEnum].
class StoragePlanRequestGoalEnumTypeTransformer {
  factory StoragePlanRequestGoalEnumTypeTransformer() => _instance ??= const StoragePlanRequestGoalEnumTypeTransformer._();

  const StoragePlanRequestGoalEnumTypeTransformer._();

  String encode(StoragePlanRequestGoalEnum data) => data._value;

  /// Returns the instance of [StoragePlanRequestGoalEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  StoragePlanRequestGoalEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is StoragePlanRequestGoalEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'SINGLE_DISK': return StoragePlanRequestGoalEnum.SINGLE_DISK;
        case r'CAPACITY_FIRST': return StoragePlanRequestGoalEnum.CAPACITY_FIRST;
        case r'SINGLE_DISK_PROTECTION': return StoragePlanRequestGoalEnum.SINGLE_DISK_PROTECTION;
        case r'DUAL_DISK_PROTECTION': return StoragePlanRequestGoalEnum.DUAL_DISK_PROTECTION;
        case r'EXISTING_DIRECTORY': return StoragePlanRequestGoalEnum.EXISTING_DIRECTORY;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static StoragePlanRequestGoalEnumTypeTransformer? _instance;
}
