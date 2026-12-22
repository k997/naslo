//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SetupStorageSpaceStep {
  /// Returns a new [SetupStorageSpaceStep] instance.
  SetupStorageSpaceStep({
    required this.source_,
    this.spaceUid,
    this.name,
  });

  SetupStorageSpaceStepSource_Enum source_;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? spaceUid;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? name;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SetupStorageSpaceStep &&
    other.source_ == source_ &&
    other.spaceUid == spaceUid &&
    other.name == name;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (source_.hashCode) +
    (spaceUid == null ? 0 : spaceUid!.hashCode) +
    (name == null ? 0 : name!.hashCode);

  @override
  String toString() => 'SetupStorageSpaceStep[source_=$source_, spaceUid=$spaceUid, name=$name]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'source'] = this.source_;
    if (this.spaceUid != null) {
      json[r'spaceUid'] = this.spaceUid;
    } else {
      json[r'spaceUid'] = null;
    }
    if (this.name != null) {
      json[r'name'] = this.name;
    } else {
      json[r'name'] = null;
    }
    return json;
  }

  /// Returns a new [SetupStorageSpaceStep] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SetupStorageSpaceStep? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'source'), 'Required key "SetupStorageSpaceStep[source]" is missing from JSON.');
        assert(json[r'source'] != null, 'Required key "SetupStorageSpaceStep[source]" has a null value in JSON.');
        return true;
      }());

      return SetupStorageSpaceStep(
        source_: SetupStorageSpaceStepSource_Enum.fromJson(json[r'source'])!,
        spaceUid: mapValueOfType<String>(json, r'spaceUid'),
        name: mapValueOfType<String>(json, r'name'),
      );
    }
    return null;
  }

  static List<SetupStorageSpaceStep> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SetupStorageSpaceStep>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SetupStorageSpaceStep.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SetupStorageSpaceStep> mapFromJson(dynamic json) {
    final map = <String, SetupStorageSpaceStep>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SetupStorageSpaceStep.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SetupStorageSpaceStep-objects as value to a dart map
  static Map<String, List<SetupStorageSpaceStep>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SetupStorageSpaceStep>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SetupStorageSpaceStep.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'source',
  };
}


enum SetupStorageSpaceStepSource_Enum {
  SET._(r'SET'),
  SKIPPED._(r'SKIPPED'),
  ;

  /// Instantiate a new enum with the provided value.
  const SetupStorageSpaceStepSource_Enum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SetupStorageSpaceStepSource_Enum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SetupStorageSpaceStepSource_Enum? fromJson(dynamic value) => SetupStorageSpaceStepSource_EnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SetupStorageSpaceStepSource_Enum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SetupStorageSpaceStepSource_Enum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SetupStorageSpaceStepSource_Enum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SetupStorageSpaceStepSource_Enum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SetupStorageSpaceStepSource_Enum] to String,
/// and [decode] dynamic data back to [SetupStorageSpaceStepSource_Enum].
class SetupStorageSpaceStepSource_EnumTypeTransformer {
  factory SetupStorageSpaceStepSource_EnumTypeTransformer() => _instance ??= const SetupStorageSpaceStepSource_EnumTypeTransformer._();

  const SetupStorageSpaceStepSource_EnumTypeTransformer._();

  String encode(SetupStorageSpaceStepSource_Enum data) => data._value;

  /// Returns the instance of [SetupStorageSpaceStepSource_Enum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SetupStorageSpaceStepSource_Enum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SetupStorageSpaceStepSource_Enum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'SET': return SetupStorageSpaceStepSource_Enum.SET;
        case r'SKIPPED': return SetupStorageSpaceStepSource_Enum.SKIPPED;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SetupStorageSpaceStepSource_EnumTypeTransformer? _instance;
}
