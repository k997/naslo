//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SMBAccountEffectView {
  /// Returns a new [SMBAccountEffectView] instance.
  SMBAccountEffectView({
    this.operation,
    required this.generation,
    required this.outcome,
    required this.supplyOutcome,
    required this.configurationOutcome,
    required this.connectionOutcome,
    this.completed = const [],
    this.detail,
  });

  /// 已观察到的 SMB 动作类型
  SMBAccountEffectViewOperationEnum? operation;

  int generation;

  SMBAccountEffectViewOutcomeEnum outcome;

  SMBAccountEffectViewSupplyOutcomeEnum supplyOutcome;

  SMBAccountEffectViewConfigurationOutcomeEnum configurationOutcome;

  SMBAccountEffectViewConnectionOutcomeEnum connectionOutcome;

  /// 已完成且有读回证据的效果范围
  List<String> completed;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? detail;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SMBAccountEffectView &&
    other.operation == operation &&
    other.generation == generation &&
    other.outcome == outcome &&
    other.supplyOutcome == supplyOutcome &&
    other.configurationOutcome == configurationOutcome &&
    other.connectionOutcome == connectionOutcome &&
    _deepEquality.equals(other.completed, completed) &&
    other.detail == detail;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (operation == null ? 0 : operation!.hashCode) +
    (generation.hashCode) +
    (outcome.hashCode) +
    (supplyOutcome.hashCode) +
    (configurationOutcome.hashCode) +
    (connectionOutcome.hashCode) +
    (completed.hashCode) +
    (detail == null ? 0 : detail!.hashCode);

  @override
  String toString() => 'SMBAccountEffectView[operation=$operation, generation=$generation, outcome=$outcome, supplyOutcome=$supplyOutcome, configurationOutcome=$configurationOutcome, connectionOutcome=$connectionOutcome, completed=$completed, detail=$detail]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
    if (this.operation != null) {
      json[r'operation'] = this.operation;
    } else {
      json[r'operation'] = null;
    }
      json[r'generation'] = this.generation;
      json[r'outcome'] = this.outcome;
      json[r'supplyOutcome'] = this.supplyOutcome;
      json[r'configurationOutcome'] = this.configurationOutcome;
      json[r'connectionOutcome'] = this.connectionOutcome;
      json[r'completed'] = this.completed;
    if (this.detail != null) {
      json[r'detail'] = this.detail;
    } else {
      json[r'detail'] = null;
    }
    return json;
  }

  /// Returns a new [SMBAccountEffectView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SMBAccountEffectView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'generation'), 'Required key "SMBAccountEffectView[generation]" is missing from JSON.');
        assert(json[r'generation'] != null, 'Required key "SMBAccountEffectView[generation]" has a null value in JSON.');
        assert(json.containsKey(r'outcome'), 'Required key "SMBAccountEffectView[outcome]" is missing from JSON.');
        assert(json[r'outcome'] != null, 'Required key "SMBAccountEffectView[outcome]" has a null value in JSON.');
        assert(json.containsKey(r'supplyOutcome'), 'Required key "SMBAccountEffectView[supplyOutcome]" is missing from JSON.');
        assert(json[r'supplyOutcome'] != null, 'Required key "SMBAccountEffectView[supplyOutcome]" has a null value in JSON.');
        assert(json.containsKey(r'configurationOutcome'), 'Required key "SMBAccountEffectView[configurationOutcome]" is missing from JSON.');
        assert(json[r'configurationOutcome'] != null, 'Required key "SMBAccountEffectView[configurationOutcome]" has a null value in JSON.');
        assert(json.containsKey(r'connectionOutcome'), 'Required key "SMBAccountEffectView[connectionOutcome]" is missing from JSON.');
        assert(json[r'connectionOutcome'] != null, 'Required key "SMBAccountEffectView[connectionOutcome]" has a null value in JSON.');
        assert(json.containsKey(r'completed'), 'Required key "SMBAccountEffectView[completed]" is missing from JSON.');
        assert(json[r'completed'] != null, 'Required key "SMBAccountEffectView[completed]" has a null value in JSON.');
        return true;
      }());

      return SMBAccountEffectView(
        operation: SMBAccountEffectViewOperationEnum.fromJson(json[r'operation']),
        generation: mapValueOfType<int>(json, r'generation')!,
        outcome: SMBAccountEffectViewOutcomeEnum.fromJson(json[r'outcome'])!,
        supplyOutcome: SMBAccountEffectViewSupplyOutcomeEnum.fromJson(json[r'supplyOutcome'])!,
        configurationOutcome: SMBAccountEffectViewConfigurationOutcomeEnum.fromJson(json[r'configurationOutcome'])!,
        connectionOutcome: SMBAccountEffectViewConnectionOutcomeEnum.fromJson(json[r'connectionOutcome'])!,
        completed: json[r'completed'] is Iterable
            ? (json[r'completed'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        detail: mapValueOfType<String>(json, r'detail'),
      );
    }
    return null;
  }

  static List<SMBAccountEffectView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SMBAccountEffectView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SMBAccountEffectView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SMBAccountEffectView> mapFromJson(dynamic json) {
    final map = <String, SMBAccountEffectView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SMBAccountEffectView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SMBAccountEffectView-objects as value to a dart map
  static Map<String, List<SMBAccountEffectView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SMBAccountEffectView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SMBAccountEffectView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'generation',
    'outcome',
    'supplyOutcome',
    'configurationOutcome',
    'connectionOutcome',
    'completed',
  };
}

/// 已观察到的 SMB 动作类型
enum SMBAccountEffectViewOperationEnum {
  SUPPLY._(r'SUPPLY'),
  RESET._(r'RESET'),
  DISABLE._(r'DISABLE'),
  ENABLE._(r'ENABLE'),
  WITHDRAW._(r'WITHDRAW'),
  ;

  /// Instantiate a new enum with the provided value.
  const SMBAccountEffectViewOperationEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SMBAccountEffectViewOperationEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SMBAccountEffectViewOperationEnum? fromJson(dynamic value) => SMBAccountEffectViewOperationEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SMBAccountEffectViewOperationEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SMBAccountEffectViewOperationEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SMBAccountEffectViewOperationEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SMBAccountEffectViewOperationEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SMBAccountEffectViewOperationEnum] to String,
/// and [decode] dynamic data back to [SMBAccountEffectViewOperationEnum].
class SMBAccountEffectViewOperationEnumTypeTransformer {
  factory SMBAccountEffectViewOperationEnumTypeTransformer() => _instance ??= const SMBAccountEffectViewOperationEnumTypeTransformer._();

  const SMBAccountEffectViewOperationEnumTypeTransformer._();

  String encode(SMBAccountEffectViewOperationEnum data) => data._value;

  /// Returns the instance of [SMBAccountEffectViewOperationEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SMBAccountEffectViewOperationEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SMBAccountEffectViewOperationEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'SUPPLY': return SMBAccountEffectViewOperationEnum.SUPPLY;
        case r'RESET': return SMBAccountEffectViewOperationEnum.RESET;
        case r'DISABLE': return SMBAccountEffectViewOperationEnum.DISABLE;
        case r'ENABLE': return SMBAccountEffectViewOperationEnum.ENABLE;
        case r'WITHDRAW': return SMBAccountEffectViewOperationEnum.WITHDRAW;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SMBAccountEffectViewOperationEnumTypeTransformer? _instance;
}



enum SMBAccountEffectViewOutcomeEnum {
  SUCCEEDED._(r'SUCCEEDED'),
  FAILED._(r'FAILED'),
  UNCERTAIN._(r'UNCERTAIN'),
  ;

  /// Instantiate a new enum with the provided value.
  const SMBAccountEffectViewOutcomeEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SMBAccountEffectViewOutcomeEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SMBAccountEffectViewOutcomeEnum? fromJson(dynamic value) => SMBAccountEffectViewOutcomeEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SMBAccountEffectViewOutcomeEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SMBAccountEffectViewOutcomeEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SMBAccountEffectViewOutcomeEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SMBAccountEffectViewOutcomeEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SMBAccountEffectViewOutcomeEnum] to String,
/// and [decode] dynamic data back to [SMBAccountEffectViewOutcomeEnum].
class SMBAccountEffectViewOutcomeEnumTypeTransformer {
  factory SMBAccountEffectViewOutcomeEnumTypeTransformer() => _instance ??= const SMBAccountEffectViewOutcomeEnumTypeTransformer._();

  const SMBAccountEffectViewOutcomeEnumTypeTransformer._();

  String encode(SMBAccountEffectViewOutcomeEnum data) => data._value;

  /// Returns the instance of [SMBAccountEffectViewOutcomeEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SMBAccountEffectViewOutcomeEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SMBAccountEffectViewOutcomeEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'SUCCEEDED': return SMBAccountEffectViewOutcomeEnum.SUCCEEDED;
        case r'FAILED': return SMBAccountEffectViewOutcomeEnum.FAILED;
        case r'UNCERTAIN': return SMBAccountEffectViewOutcomeEnum.UNCERTAIN;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SMBAccountEffectViewOutcomeEnumTypeTransformer? _instance;
}



enum SMBAccountEffectViewSupplyOutcomeEnum {
  SUCCEEDED._(r'SUCCEEDED'),
  FAILED._(r'FAILED'),
  UNCERTAIN._(r'UNCERTAIN'),
  ;

  /// Instantiate a new enum with the provided value.
  const SMBAccountEffectViewSupplyOutcomeEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SMBAccountEffectViewSupplyOutcomeEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SMBAccountEffectViewSupplyOutcomeEnum? fromJson(dynamic value) => SMBAccountEffectViewSupplyOutcomeEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SMBAccountEffectViewSupplyOutcomeEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SMBAccountEffectViewSupplyOutcomeEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SMBAccountEffectViewSupplyOutcomeEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SMBAccountEffectViewSupplyOutcomeEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SMBAccountEffectViewSupplyOutcomeEnum] to String,
/// and [decode] dynamic data back to [SMBAccountEffectViewSupplyOutcomeEnum].
class SMBAccountEffectViewSupplyOutcomeEnumTypeTransformer {
  factory SMBAccountEffectViewSupplyOutcomeEnumTypeTransformer() => _instance ??= const SMBAccountEffectViewSupplyOutcomeEnumTypeTransformer._();

  const SMBAccountEffectViewSupplyOutcomeEnumTypeTransformer._();

  String encode(SMBAccountEffectViewSupplyOutcomeEnum data) => data._value;

  /// Returns the instance of [SMBAccountEffectViewSupplyOutcomeEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SMBAccountEffectViewSupplyOutcomeEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SMBAccountEffectViewSupplyOutcomeEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'SUCCEEDED': return SMBAccountEffectViewSupplyOutcomeEnum.SUCCEEDED;
        case r'FAILED': return SMBAccountEffectViewSupplyOutcomeEnum.FAILED;
        case r'UNCERTAIN': return SMBAccountEffectViewSupplyOutcomeEnum.UNCERTAIN;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SMBAccountEffectViewSupplyOutcomeEnumTypeTransformer? _instance;
}



enum SMBAccountEffectViewConfigurationOutcomeEnum {
  SUCCEEDED._(r'SUCCEEDED'),
  FAILED._(r'FAILED'),
  UNCERTAIN._(r'UNCERTAIN'),
  ;

  /// Instantiate a new enum with the provided value.
  const SMBAccountEffectViewConfigurationOutcomeEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SMBAccountEffectViewConfigurationOutcomeEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SMBAccountEffectViewConfigurationOutcomeEnum? fromJson(dynamic value) => SMBAccountEffectViewConfigurationOutcomeEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SMBAccountEffectViewConfigurationOutcomeEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SMBAccountEffectViewConfigurationOutcomeEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SMBAccountEffectViewConfigurationOutcomeEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SMBAccountEffectViewConfigurationOutcomeEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SMBAccountEffectViewConfigurationOutcomeEnum] to String,
/// and [decode] dynamic data back to [SMBAccountEffectViewConfigurationOutcomeEnum].
class SMBAccountEffectViewConfigurationOutcomeEnumTypeTransformer {
  factory SMBAccountEffectViewConfigurationOutcomeEnumTypeTransformer() => _instance ??= const SMBAccountEffectViewConfigurationOutcomeEnumTypeTransformer._();

  const SMBAccountEffectViewConfigurationOutcomeEnumTypeTransformer._();

  String encode(SMBAccountEffectViewConfigurationOutcomeEnum data) => data._value;

  /// Returns the instance of [SMBAccountEffectViewConfigurationOutcomeEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SMBAccountEffectViewConfigurationOutcomeEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SMBAccountEffectViewConfigurationOutcomeEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'SUCCEEDED': return SMBAccountEffectViewConfigurationOutcomeEnum.SUCCEEDED;
        case r'FAILED': return SMBAccountEffectViewConfigurationOutcomeEnum.FAILED;
        case r'UNCERTAIN': return SMBAccountEffectViewConfigurationOutcomeEnum.UNCERTAIN;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SMBAccountEffectViewConfigurationOutcomeEnumTypeTransformer? _instance;
}



enum SMBAccountEffectViewConnectionOutcomeEnum {
  SUCCEEDED._(r'SUCCEEDED'),
  FAILED._(r'FAILED'),
  UNCERTAIN._(r'UNCERTAIN'),
  ;

  /// Instantiate a new enum with the provided value.
  const SMBAccountEffectViewConnectionOutcomeEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SMBAccountEffectViewConnectionOutcomeEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SMBAccountEffectViewConnectionOutcomeEnum? fromJson(dynamic value) => SMBAccountEffectViewConnectionOutcomeEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SMBAccountEffectViewConnectionOutcomeEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SMBAccountEffectViewConnectionOutcomeEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SMBAccountEffectViewConnectionOutcomeEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SMBAccountEffectViewConnectionOutcomeEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SMBAccountEffectViewConnectionOutcomeEnum] to String,
/// and [decode] dynamic data back to [SMBAccountEffectViewConnectionOutcomeEnum].
class SMBAccountEffectViewConnectionOutcomeEnumTypeTransformer {
  factory SMBAccountEffectViewConnectionOutcomeEnumTypeTransformer() => _instance ??= const SMBAccountEffectViewConnectionOutcomeEnumTypeTransformer._();

  const SMBAccountEffectViewConnectionOutcomeEnumTypeTransformer._();

  String encode(SMBAccountEffectViewConnectionOutcomeEnum data) => data._value;

  /// Returns the instance of [SMBAccountEffectViewConnectionOutcomeEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SMBAccountEffectViewConnectionOutcomeEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SMBAccountEffectViewConnectionOutcomeEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'SUCCEEDED': return SMBAccountEffectViewConnectionOutcomeEnum.SUCCEEDED;
        case r'FAILED': return SMBAccountEffectViewConnectionOutcomeEnum.FAILED;
        case r'UNCERTAIN': return SMBAccountEffectViewConnectionOutcomeEnum.UNCERTAIN;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SMBAccountEffectViewConnectionOutcomeEnumTypeTransformer? _instance;
}
