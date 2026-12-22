//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SetupStep {
  /// Returns a new [SetupStep] instance.
  SetupStep({
    required this.source_,
    this.value,
  });

  SetupStepSource_Enum source_;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? value;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SetupStep &&
    other.source_ == source_ &&
    other.value == value;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (source_.hashCode) +
    (value == null ? 0 : value!.hashCode);

  @override
  String toString() => 'SetupStep[source_=$source_, value=$value]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'source'] = this.source_;
    if (this.value != null) {
      json[r'value'] = this.value;
    } else {
      json[r'value'] = null;
    }
    return json;
  }

  /// Returns a new [SetupStep] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SetupStep? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'source'), 'Required key "SetupStep[source]" is missing from JSON.');
        assert(json[r'source'] != null, 'Required key "SetupStep[source]" has a null value in JSON.');
        return true;
      }());

      return SetupStep(
        source_: SetupStepSource_Enum.fromJson(json[r'source'])!,
        value: mapValueOfType<String>(json, r'value'),
      );
    }
    return null;
  }

  static List<SetupStep> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SetupStep>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SetupStep.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SetupStep> mapFromJson(dynamic json) {
    final map = <String, SetupStep>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SetupStep.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SetupStep-objects as value to a dart map
  static Map<String, List<SetupStep>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SetupStep>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SetupStep.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'source',
  };
}


enum SetupStepSource_Enum {
  SET._(r'SET'),
  SKIPPED._(r'SKIPPED'),
  DEFAULT._(r'DEFAULT'),
  ;

  /// Instantiate a new enum with the provided value.
  const SetupStepSource_Enum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SetupStepSource_Enum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SetupStepSource_Enum? fromJson(dynamic value) => SetupStepSource_EnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SetupStepSource_Enum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SetupStepSource_Enum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SetupStepSource_Enum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SetupStepSource_Enum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SetupStepSource_Enum] to String,
/// and [decode] dynamic data back to [SetupStepSource_Enum].
class SetupStepSource_EnumTypeTransformer {
  factory SetupStepSource_EnumTypeTransformer() => _instance ??= const SetupStepSource_EnumTypeTransformer._();

  const SetupStepSource_EnumTypeTransformer._();

  String encode(SetupStepSource_Enum data) => data._value;

  /// Returns the instance of [SetupStepSource_Enum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SetupStepSource_Enum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SetupStepSource_Enum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'SET': return SetupStepSource_Enum.SET;
        case r'SKIPPED': return SetupStepSource_Enum.SKIPPED;
        case r'DEFAULT': return SetupStepSource_Enum.DEFAULT;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SetupStepSource_EnumTypeTransformer? _instance;
}
