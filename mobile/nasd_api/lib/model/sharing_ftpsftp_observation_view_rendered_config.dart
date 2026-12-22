//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingFTPSFTPObservationViewRenderedConfig {
  /// Returns a new [SharingFTPSFTPObservationViewRenderedConfig] instance.
  SharingFTPSFTPObservationViewRenderedConfig({
    required this.outcome,
    this.diagnosis,
    this.expectedDigest,
    this.observedDigest,
  });

  SharingFTPSFTPObservationViewRenderedConfigOutcomeEnum outcome;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? diagnosis;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? expectedDigest;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? observedDigest;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingFTPSFTPObservationViewRenderedConfig &&
    other.outcome == outcome &&
    other.diagnosis == diagnosis &&
    other.expectedDigest == expectedDigest &&
    other.observedDigest == observedDigest;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (outcome.hashCode) +
    (diagnosis == null ? 0 : diagnosis!.hashCode) +
    (expectedDigest == null ? 0 : expectedDigest!.hashCode) +
    (observedDigest == null ? 0 : observedDigest!.hashCode);

  @override
  String toString() => 'SharingFTPSFTPObservationViewRenderedConfig[outcome=$outcome, diagnosis=$diagnosis, expectedDigest=$expectedDigest, observedDigest=$observedDigest]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'outcome'] = this.outcome;
    if (this.diagnosis != null) {
      json[r'diagnosis'] = this.diagnosis;
    } else {
      json[r'diagnosis'] = null;
    }
    if (this.expectedDigest != null) {
      json[r'expectedDigest'] = this.expectedDigest;
    } else {
      json[r'expectedDigest'] = null;
    }
    if (this.observedDigest != null) {
      json[r'observedDigest'] = this.observedDigest;
    } else {
      json[r'observedDigest'] = null;
    }
    return json;
  }

  /// Returns a new [SharingFTPSFTPObservationViewRenderedConfig] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingFTPSFTPObservationViewRenderedConfig? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'outcome'), 'Required key "SharingFTPSFTPObservationViewRenderedConfig[outcome]" is missing from JSON.');
        assert(json[r'outcome'] != null, 'Required key "SharingFTPSFTPObservationViewRenderedConfig[outcome]" has a null value in JSON.');
        return true;
      }());

      return SharingFTPSFTPObservationViewRenderedConfig(
        outcome: SharingFTPSFTPObservationViewRenderedConfigOutcomeEnum.fromJson(json[r'outcome'])!,
        diagnosis: mapValueOfType<String>(json, r'diagnosis'),
        expectedDigest: mapValueOfType<String>(json, r'expectedDigest'),
        observedDigest: mapValueOfType<String>(json, r'observedDigest'),
      );
    }
    return null;
  }

  static List<SharingFTPSFTPObservationViewRenderedConfig> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingFTPSFTPObservationViewRenderedConfig>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingFTPSFTPObservationViewRenderedConfig.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingFTPSFTPObservationViewRenderedConfig> mapFromJson(dynamic json) {
    final map = <String, SharingFTPSFTPObservationViewRenderedConfig>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingFTPSFTPObservationViewRenderedConfig.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingFTPSFTPObservationViewRenderedConfig-objects as value to a dart map
  static Map<String, List<SharingFTPSFTPObservationViewRenderedConfig>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingFTPSFTPObservationViewRenderedConfig>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingFTPSFTPObservationViewRenderedConfig.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'outcome',
  };
}


enum SharingFTPSFTPObservationViewRenderedConfigOutcomeEnum {
  match._(r'Match'),
  drift._(r'Drift'),
  unknown._(r'Unknown'),
  ;

  /// Instantiate a new enum with the provided value.
  const SharingFTPSFTPObservationViewRenderedConfigOutcomeEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SharingFTPSFTPObservationViewRenderedConfigOutcomeEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SharingFTPSFTPObservationViewRenderedConfigOutcomeEnum? fromJson(dynamic value) => SharingFTPSFTPObservationViewRenderedConfigOutcomeEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SharingFTPSFTPObservationViewRenderedConfigOutcomeEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SharingFTPSFTPObservationViewRenderedConfigOutcomeEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingFTPSFTPObservationViewRenderedConfigOutcomeEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingFTPSFTPObservationViewRenderedConfigOutcomeEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SharingFTPSFTPObservationViewRenderedConfigOutcomeEnum] to String,
/// and [decode] dynamic data back to [SharingFTPSFTPObservationViewRenderedConfigOutcomeEnum].
class SharingFTPSFTPObservationViewRenderedConfigOutcomeEnumTypeTransformer {
  factory SharingFTPSFTPObservationViewRenderedConfigOutcomeEnumTypeTransformer() => _instance ??= const SharingFTPSFTPObservationViewRenderedConfigOutcomeEnumTypeTransformer._();

  const SharingFTPSFTPObservationViewRenderedConfigOutcomeEnumTypeTransformer._();

  String encode(SharingFTPSFTPObservationViewRenderedConfigOutcomeEnum data) => data._value;

  /// Returns the instance of [SharingFTPSFTPObservationViewRenderedConfigOutcomeEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SharingFTPSFTPObservationViewRenderedConfigOutcomeEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SharingFTPSFTPObservationViewRenderedConfigOutcomeEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'Match': return SharingFTPSFTPObservationViewRenderedConfigOutcomeEnum.match;
        case r'Drift': return SharingFTPSFTPObservationViewRenderedConfigOutcomeEnum.drift;
        case r'Unknown': return SharingFTPSFTPObservationViewRenderedConfigOutcomeEnum.unknown;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SharingFTPSFTPObservationViewRenderedConfigOutcomeEnumTypeTransformer? _instance;
}
