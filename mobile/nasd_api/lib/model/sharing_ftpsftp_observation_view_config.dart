//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingFTPSFTPObservationViewConfig {
  /// Returns a new [SharingFTPSFTPObservationViewConfig] instance.
  SharingFTPSFTPObservationViewConfig({
    required this.outcome,
    this.detail,
  });

  SharingFTPSFTPObservationViewConfigOutcomeEnum outcome;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? detail;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingFTPSFTPObservationViewConfig &&
    other.outcome == outcome &&
    other.detail == detail;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (outcome.hashCode) +
    (detail == null ? 0 : detail!.hashCode);

  @override
  String toString() => 'SharingFTPSFTPObservationViewConfig[outcome=$outcome, detail=$detail]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'outcome'] = this.outcome;
    if (this.detail != null) {
      json[r'detail'] = this.detail;
    } else {
      json[r'detail'] = null;
    }
    return json;
  }

  /// Returns a new [SharingFTPSFTPObservationViewConfig] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingFTPSFTPObservationViewConfig? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'outcome'), 'Required key "SharingFTPSFTPObservationViewConfig[outcome]" is missing from JSON.');
        assert(json[r'outcome'] != null, 'Required key "SharingFTPSFTPObservationViewConfig[outcome]" has a null value in JSON.');
        return true;
      }());

      return SharingFTPSFTPObservationViewConfig(
        outcome: SharingFTPSFTPObservationViewConfigOutcomeEnum.fromJson(json[r'outcome'])!,
        detail: mapValueOfType<String>(json, r'detail'),
      );
    }
    return null;
  }

  static List<SharingFTPSFTPObservationViewConfig> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingFTPSFTPObservationViewConfig>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingFTPSFTPObservationViewConfig.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingFTPSFTPObservationViewConfig> mapFromJson(dynamic json) {
    final map = <String, SharingFTPSFTPObservationViewConfig>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingFTPSFTPObservationViewConfig.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingFTPSFTPObservationViewConfig-objects as value to a dart map
  static Map<String, List<SharingFTPSFTPObservationViewConfig>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingFTPSFTPObservationViewConfig>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingFTPSFTPObservationViewConfig.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'outcome',
  };
}


enum SharingFTPSFTPObservationViewConfigOutcomeEnum {
  valid._(r'Valid'),
  invalid._(r'Invalid'),
  unknown._(r'Unknown'),
  ;

  /// Instantiate a new enum with the provided value.
  const SharingFTPSFTPObservationViewConfigOutcomeEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SharingFTPSFTPObservationViewConfigOutcomeEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SharingFTPSFTPObservationViewConfigOutcomeEnum? fromJson(dynamic value) => SharingFTPSFTPObservationViewConfigOutcomeEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SharingFTPSFTPObservationViewConfigOutcomeEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SharingFTPSFTPObservationViewConfigOutcomeEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingFTPSFTPObservationViewConfigOutcomeEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingFTPSFTPObservationViewConfigOutcomeEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SharingFTPSFTPObservationViewConfigOutcomeEnum] to String,
/// and [decode] dynamic data back to [SharingFTPSFTPObservationViewConfigOutcomeEnum].
class SharingFTPSFTPObservationViewConfigOutcomeEnumTypeTransformer {
  factory SharingFTPSFTPObservationViewConfigOutcomeEnumTypeTransformer() => _instance ??= const SharingFTPSFTPObservationViewConfigOutcomeEnumTypeTransformer._();

  const SharingFTPSFTPObservationViewConfigOutcomeEnumTypeTransformer._();

  String encode(SharingFTPSFTPObservationViewConfigOutcomeEnum data) => data._value;

  /// Returns the instance of [SharingFTPSFTPObservationViewConfigOutcomeEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SharingFTPSFTPObservationViewConfigOutcomeEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SharingFTPSFTPObservationViewConfigOutcomeEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'Valid': return SharingFTPSFTPObservationViewConfigOutcomeEnum.valid;
        case r'Invalid': return SharingFTPSFTPObservationViewConfigOutcomeEnum.invalid;
        case r'Unknown': return SharingFTPSFTPObservationViewConfigOutcomeEnum.unknown;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SharingFTPSFTPObservationViewConfigOutcomeEnumTypeTransformer? _instance;
}
