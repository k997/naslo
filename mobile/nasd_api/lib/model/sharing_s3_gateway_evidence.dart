//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingS3GatewayEvidence {
  /// Returns a new [SharingS3GatewayEvidence] instance.
  SharingS3GatewayEvidence({
    required this.availability,
    this.reachability,
    this.face,
    this.plan,
  });

  SharingS3GatewayEvidenceAvailabilityEnum availability;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  SharingS3GatewayL1? reachability;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  SharingS3GatewayL2? face;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  SharingS3GatewayL3? plan;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingS3GatewayEvidence &&
    other.availability == availability &&
    other.reachability == reachability &&
    other.face == face &&
    other.plan == plan;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (availability.hashCode) +
    (reachability == null ? 0 : reachability!.hashCode) +
    (face == null ? 0 : face!.hashCode) +
    (plan == null ? 0 : plan!.hashCode);

  @override
  String toString() => 'SharingS3GatewayEvidence[availability=$availability, reachability=$reachability, face=$face, plan=$plan]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'availability'] = this.availability;
    if (this.reachability != null) {
      json[r'reachability'] = this.reachability;
    } else {
      json[r'reachability'] = null;
    }
    if (this.face != null) {
      json[r'face'] = this.face;
    } else {
      json[r'face'] = null;
    }
    if (this.plan != null) {
      json[r'plan'] = this.plan;
    } else {
      json[r'plan'] = null;
    }
    return json;
  }

  /// Returns a new [SharingS3GatewayEvidence] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingS3GatewayEvidence? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'availability'), 'Required key "SharingS3GatewayEvidence[availability]" is missing from JSON.');
        assert(json[r'availability'] != null, 'Required key "SharingS3GatewayEvidence[availability]" has a null value in JSON.');
        return true;
      }());

      return SharingS3GatewayEvidence(
        availability: SharingS3GatewayEvidenceAvailabilityEnum.fromJson(json[r'availability'])!,
        reachability: SharingS3GatewayL1.fromJson(json[r'reachability']),
        face: SharingS3GatewayL2.fromJson(json[r'face']),
        plan: SharingS3GatewayL3.fromJson(json[r'plan']),
      );
    }
    return null;
  }

  static List<SharingS3GatewayEvidence> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingS3GatewayEvidence>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingS3GatewayEvidence.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingS3GatewayEvidence> mapFromJson(dynamic json) {
    final map = <String, SharingS3GatewayEvidence>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingS3GatewayEvidence.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingS3GatewayEvidence-objects as value to a dart map
  static Map<String, List<SharingS3GatewayEvidence>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingS3GatewayEvidence>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingS3GatewayEvidence.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'availability',
  };
}


enum SharingS3GatewayEvidenceAvailabilityEnum {
  available._(r'Available'),
  unavailable._(r'Unavailable'),
  unknown._(r'Unknown'),
  ;

  /// Instantiate a new enum with the provided value.
  const SharingS3GatewayEvidenceAvailabilityEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SharingS3GatewayEvidenceAvailabilityEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SharingS3GatewayEvidenceAvailabilityEnum? fromJson(dynamic value) => SharingS3GatewayEvidenceAvailabilityEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SharingS3GatewayEvidenceAvailabilityEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SharingS3GatewayEvidenceAvailabilityEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingS3GatewayEvidenceAvailabilityEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingS3GatewayEvidenceAvailabilityEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SharingS3GatewayEvidenceAvailabilityEnum] to String,
/// and [decode] dynamic data back to [SharingS3GatewayEvidenceAvailabilityEnum].
class SharingS3GatewayEvidenceAvailabilityEnumTypeTransformer {
  factory SharingS3GatewayEvidenceAvailabilityEnumTypeTransformer() => _instance ??= const SharingS3GatewayEvidenceAvailabilityEnumTypeTransformer._();

  const SharingS3GatewayEvidenceAvailabilityEnumTypeTransformer._();

  String encode(SharingS3GatewayEvidenceAvailabilityEnum data) => data._value;

  /// Returns the instance of [SharingS3GatewayEvidenceAvailabilityEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SharingS3GatewayEvidenceAvailabilityEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SharingS3GatewayEvidenceAvailabilityEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'Available': return SharingS3GatewayEvidenceAvailabilityEnum.available;
        case r'Unavailable': return SharingS3GatewayEvidenceAvailabilityEnum.unavailable;
        case r'Unknown': return SharingS3GatewayEvidenceAvailabilityEnum.unknown;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SharingS3GatewayEvidenceAvailabilityEnumTypeTransformer? _instance;
}
