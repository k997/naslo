//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class UpsView {
  /// Returns a new [UpsView] instance.
  UpsView({
    required this.condition,
    required this.onBattery,
    this.upsName,
    this.reason,
  });

  UpsViewConditionEnum condition;

  bool onBattery;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? upsName;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? reason;

  @override
  bool operator ==(Object other) => identical(this, other) || other is UpsView &&
    other.condition == condition &&
    other.onBattery == onBattery &&
    other.upsName == upsName &&
    other.reason == reason;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (condition.hashCode) +
    (onBattery.hashCode) +
    (upsName == null ? 0 : upsName!.hashCode) +
    (reason == null ? 0 : reason!.hashCode);

  @override
  String toString() => 'UpsView[condition=$condition, onBattery=$onBattery, upsName=$upsName, reason=$reason]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'condition'] = this.condition;
      json[r'onBattery'] = this.onBattery;
    if (this.upsName != null) {
      json[r'upsName'] = this.upsName;
    } else {
      json[r'upsName'] = null;
    }
    if (this.reason != null) {
      json[r'reason'] = this.reason;
    } else {
      json[r'reason'] = null;
    }
    return json;
  }

  /// Returns a new [UpsView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static UpsView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'condition'), 'Required key "UpsView[condition]" is missing from JSON.');
        assert(json[r'condition'] != null, 'Required key "UpsView[condition]" has a null value in JSON.');
        assert(json.containsKey(r'onBattery'), 'Required key "UpsView[onBattery]" is missing from JSON.');
        assert(json[r'onBattery'] != null, 'Required key "UpsView[onBattery]" has a null value in JSON.');
        return true;
      }());

      return UpsView(
        condition: UpsViewConditionEnum.fromJson(json[r'condition'])!,
        onBattery: mapValueOfType<bool>(json, r'onBattery')!,
        upsName: mapValueOfType<String>(json, r'upsName'),
        reason: mapValueOfType<String>(json, r'reason'),
      );
    }
    return null;
  }

  static List<UpsView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <UpsView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = UpsView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, UpsView> mapFromJson(dynamic json) {
    final map = <String, UpsView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = UpsView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of UpsView-objects as value to a dart map
  static Map<String, List<UpsView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<UpsView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = UpsView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'condition',
    'onBattery',
  };
}


enum UpsViewConditionEnum {
  ONLINE._(r'ONLINE'),
  ON_BATTERY._(r'ON_BATTERY'),
  LOW_BATTERY._(r'LOW_BATTERY'),
  FORCED_SHUTDOWN._(r'FORCED_SHUTDOWN'),
  UNKNOWN._(r'UNKNOWN'),
  ;

  /// Instantiate a new enum with the provided value.
  const UpsViewConditionEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [UpsViewConditionEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static UpsViewConditionEnum? fromJson(dynamic value) => UpsViewConditionEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [UpsViewConditionEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<UpsViewConditionEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <UpsViewConditionEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = UpsViewConditionEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [UpsViewConditionEnum] to String,
/// and [decode] dynamic data back to [UpsViewConditionEnum].
class UpsViewConditionEnumTypeTransformer {
  factory UpsViewConditionEnumTypeTransformer() => _instance ??= const UpsViewConditionEnumTypeTransformer._();

  const UpsViewConditionEnumTypeTransformer._();

  String encode(UpsViewConditionEnum data) => data._value;

  /// Returns the instance of [UpsViewConditionEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  UpsViewConditionEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is UpsViewConditionEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'ONLINE': return UpsViewConditionEnum.ONLINE;
        case r'ON_BATTERY': return UpsViewConditionEnum.ON_BATTERY;
        case r'LOW_BATTERY': return UpsViewConditionEnum.LOW_BATTERY;
        case r'FORCED_SHUTDOWN': return UpsViewConditionEnum.FORCED_SHUTDOWN;
        case r'UNKNOWN': return UpsViewConditionEnum.UNKNOWN;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static UpsViewConditionEnumTypeTransformer? _instance;
}
