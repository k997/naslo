//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SetupNetworkStep {
  /// Returns a new [SetupNetworkStep] instance.
  SetupNetworkStep({
    required this.source_,
    this.mode,
    this.address,
  });

  SetupNetworkStepSource_Enum source_;

  /// 缺省 applied 词为 unconfirmed
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? mode;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? address;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SetupNetworkStep &&
    other.source_ == source_ &&
    other.mode == mode &&
    other.address == address;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (source_.hashCode) +
    (mode == null ? 0 : mode!.hashCode) +
    (address == null ? 0 : address!.hashCode);

  @override
  String toString() => 'SetupNetworkStep[source_=$source_, mode=$mode, address=$address]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'source'] = this.source_;
    if (this.mode != null) {
      json[r'mode'] = this.mode;
    } else {
      json[r'mode'] = null;
    }
    if (this.address != null) {
      json[r'address'] = this.address;
    } else {
      json[r'address'] = null;
    }
    return json;
  }

  /// Returns a new [SetupNetworkStep] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SetupNetworkStep? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'source'), 'Required key "SetupNetworkStep[source]" is missing from JSON.');
        assert(json[r'source'] != null, 'Required key "SetupNetworkStep[source]" has a null value in JSON.');
        return true;
      }());

      return SetupNetworkStep(
        source_: SetupNetworkStepSource_Enum.fromJson(json[r'source'])!,
        mode: mapValueOfType<String>(json, r'mode'),
        address: mapValueOfType<String>(json, r'address'),
      );
    }
    return null;
  }

  static List<SetupNetworkStep> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SetupNetworkStep>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SetupNetworkStep.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SetupNetworkStep> mapFromJson(dynamic json) {
    final map = <String, SetupNetworkStep>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SetupNetworkStep.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SetupNetworkStep-objects as value to a dart map
  static Map<String, List<SetupNetworkStep>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SetupNetworkStep>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SetupNetworkStep.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'source',
  };
}


enum SetupNetworkStepSource_Enum {
  SET._(r'SET'),
  SKIPPED._(r'SKIPPED'),
  DEFAULT._(r'DEFAULT'),
  ;

  /// Instantiate a new enum with the provided value.
  const SetupNetworkStepSource_Enum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SetupNetworkStepSource_Enum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SetupNetworkStepSource_Enum? fromJson(dynamic value) => SetupNetworkStepSource_EnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SetupNetworkStepSource_Enum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SetupNetworkStepSource_Enum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SetupNetworkStepSource_Enum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SetupNetworkStepSource_Enum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SetupNetworkStepSource_Enum] to String,
/// and [decode] dynamic data back to [SetupNetworkStepSource_Enum].
class SetupNetworkStepSource_EnumTypeTransformer {
  factory SetupNetworkStepSource_EnumTypeTransformer() => _instance ??= const SetupNetworkStepSource_EnumTypeTransformer._();

  const SetupNetworkStepSource_EnumTypeTransformer._();

  String encode(SetupNetworkStepSource_Enum data) => data._value;

  /// Returns the instance of [SetupNetworkStepSource_Enum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SetupNetworkStepSource_Enum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SetupNetworkStepSource_Enum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'SET': return SetupNetworkStepSource_Enum.SET;
        case r'SKIPPED': return SetupNetworkStepSource_Enum.SKIPPED;
        case r'DEFAULT': return SetupNetworkStepSource_Enum.DEFAULT;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SetupNetworkStepSource_EnumTypeTransformer? _instance;
}
