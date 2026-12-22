//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class BackupVerifyPlan {
  /// Returns a new [BackupVerifyPlan] instance.
  BackupVerifyPlan({
    required this.level,
  });

  BackupVerifyPlanLevelEnum level;

  @override
  bool operator ==(Object other) => identical(this, other) || other is BackupVerifyPlan &&
    other.level == level;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (level.hashCode);

  @override
  String toString() => 'BackupVerifyPlan[level=$level]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'level'] = this.level;
    return json;
  }

  /// Returns a new [BackupVerifyPlan] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static BackupVerifyPlan? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'level'), 'Required key "BackupVerifyPlan[level]" is missing from JSON.');
        assert(json[r'level'] != null, 'Required key "BackupVerifyPlan[level]" has a null value in JSON.');
        return true;
      }());

      return BackupVerifyPlan(
        level: BackupVerifyPlanLevelEnum.fromJson(json[r'level'])!,
      );
    }
    return null;
  }

  static List<BackupVerifyPlan> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <BackupVerifyPlan>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = BackupVerifyPlan.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, BackupVerifyPlan> mapFromJson(dynamic json) {
    final map = <String, BackupVerifyPlan>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = BackupVerifyPlan.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of BackupVerifyPlan-objects as value to a dart map
  static Map<String, List<BackupVerifyPlan>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<BackupVerifyPlan>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = BackupVerifyPlan.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'level',
  };
}


enum BackupVerifyPlanLevelEnum {
  CONTENT_METADATA._(r'CONTENT_METADATA'),
  RESTORE_DRILL._(r'RESTORE_DRILL'),
  ;

  /// Instantiate a new enum with the provided value.
  const BackupVerifyPlanLevelEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [BackupVerifyPlanLevelEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static BackupVerifyPlanLevelEnum? fromJson(dynamic value) => BackupVerifyPlanLevelEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [BackupVerifyPlanLevelEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<BackupVerifyPlanLevelEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <BackupVerifyPlanLevelEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = BackupVerifyPlanLevelEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [BackupVerifyPlanLevelEnum] to String,
/// and [decode] dynamic data back to [BackupVerifyPlanLevelEnum].
class BackupVerifyPlanLevelEnumTypeTransformer {
  factory BackupVerifyPlanLevelEnumTypeTransformer() => _instance ??= const BackupVerifyPlanLevelEnumTypeTransformer._();

  const BackupVerifyPlanLevelEnumTypeTransformer._();

  String encode(BackupVerifyPlanLevelEnum data) => data._value;

  /// Returns the instance of [BackupVerifyPlanLevelEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  BackupVerifyPlanLevelEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is BackupVerifyPlanLevelEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'CONTENT_METADATA': return BackupVerifyPlanLevelEnum.CONTENT_METADATA;
        case r'RESTORE_DRILL': return BackupVerifyPlanLevelEnum.RESTORE_DRILL;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static BackupVerifyPlanLevelEnumTypeTransformer? _instance;
}
