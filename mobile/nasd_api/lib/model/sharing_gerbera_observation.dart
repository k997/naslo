//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingGerberaObservation {
  /// Returns a new [SharingGerberaObservation] instance.
  SharingGerberaObservation({
    required this.instanceUid,
    required this.planPersisted,
    this.planDigest,
    this.availability,
    this.face,
    this.plan,
    this.config,
    this.renderedPlan,
    this.renderedConfig,
    this.container,
    this.occupancy,
    this.detail,
  });

  String instanceUid;

  bool planPersisted;

  /// 落盘 plan 的 SHA-256 hex(确认基线锚)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? planDigest;

  SharingGerberaObservationAvailabilityEnum? availability;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  SharingGerberaFace? face;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  SharingGerberaL2? plan;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  SharingGerberaL2? config;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  SharingGerberaL3? renderedPlan;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  SharingGerberaL3? renderedConfig;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  SharingGerberaContainer? container;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  SharingGerberaOccupancy? occupancy;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? detail;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingGerberaObservation &&
    other.instanceUid == instanceUid &&
    other.planPersisted == planPersisted &&
    other.planDigest == planDigest &&
    other.availability == availability &&
    other.face == face &&
    other.plan == plan &&
    other.config == config &&
    other.renderedPlan == renderedPlan &&
    other.renderedConfig == renderedConfig &&
    other.container == container &&
    other.occupancy == occupancy &&
    other.detail == detail;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (instanceUid.hashCode) +
    (planPersisted.hashCode) +
    (planDigest == null ? 0 : planDigest!.hashCode) +
    (availability == null ? 0 : availability!.hashCode) +
    (face == null ? 0 : face!.hashCode) +
    (plan == null ? 0 : plan!.hashCode) +
    (config == null ? 0 : config!.hashCode) +
    (renderedPlan == null ? 0 : renderedPlan!.hashCode) +
    (renderedConfig == null ? 0 : renderedConfig!.hashCode) +
    (container == null ? 0 : container!.hashCode) +
    (occupancy == null ? 0 : occupancy!.hashCode) +
    (detail == null ? 0 : detail!.hashCode);

  @override
  String toString() => 'SharingGerberaObservation[instanceUid=$instanceUid, planPersisted=$planPersisted, planDigest=$planDigest, availability=$availability, face=$face, plan=$plan, config=$config, renderedPlan=$renderedPlan, renderedConfig=$renderedConfig, container=$container, occupancy=$occupancy, detail=$detail]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'instanceUid'] = this.instanceUid;
      json[r'planPersisted'] = this.planPersisted;
    if (this.planDigest != null) {
      json[r'planDigest'] = this.planDigest;
    } else {
      json[r'planDigest'] = null;
    }
    if (this.availability != null) {
      json[r'availability'] = this.availability;
    } else {
      json[r'availability'] = null;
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
    if (this.config != null) {
      json[r'config'] = this.config;
    } else {
      json[r'config'] = null;
    }
    if (this.renderedPlan != null) {
      json[r'renderedPlan'] = this.renderedPlan;
    } else {
      json[r'renderedPlan'] = null;
    }
    if (this.renderedConfig != null) {
      json[r'renderedConfig'] = this.renderedConfig;
    } else {
      json[r'renderedConfig'] = null;
    }
    if (this.container != null) {
      json[r'container'] = this.container;
    } else {
      json[r'container'] = null;
    }
    if (this.occupancy != null) {
      json[r'occupancy'] = this.occupancy;
    } else {
      json[r'occupancy'] = null;
    }
    if (this.detail != null) {
      json[r'detail'] = this.detail;
    } else {
      json[r'detail'] = null;
    }
    return json;
  }

  /// Returns a new [SharingGerberaObservation] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingGerberaObservation? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'instanceUid'), 'Required key "SharingGerberaObservation[instanceUid]" is missing from JSON.');
        assert(json[r'instanceUid'] != null, 'Required key "SharingGerberaObservation[instanceUid]" has a null value in JSON.');
        assert(json.containsKey(r'planPersisted'), 'Required key "SharingGerberaObservation[planPersisted]" is missing from JSON.');
        assert(json[r'planPersisted'] != null, 'Required key "SharingGerberaObservation[planPersisted]" has a null value in JSON.');
        return true;
      }());

      return SharingGerberaObservation(
        instanceUid: mapValueOfType<String>(json, r'instanceUid')!,
        planPersisted: mapValueOfType<bool>(json, r'planPersisted')!,
        planDigest: mapValueOfType<String>(json, r'planDigest'),
        availability: SharingGerberaObservationAvailabilityEnum.fromJson(json[r'availability']),
        face: SharingGerberaFace.fromJson(json[r'face']),
        plan: SharingGerberaL2.fromJson(json[r'plan']),
        config: SharingGerberaL2.fromJson(json[r'config']),
        renderedPlan: SharingGerberaL3.fromJson(json[r'renderedPlan']),
        renderedConfig: SharingGerberaL3.fromJson(json[r'renderedConfig']),
        container: SharingGerberaContainer.fromJson(json[r'container']),
        occupancy: SharingGerberaOccupancy.fromJson(json[r'occupancy']),
        detail: mapValueOfType<String>(json, r'detail'),
      );
    }
    return null;
  }

  static List<SharingGerberaObservation> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingGerberaObservation>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingGerberaObservation.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingGerberaObservation> mapFromJson(dynamic json) {
    final map = <String, SharingGerberaObservation>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingGerberaObservation.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingGerberaObservation-objects as value to a dart map
  static Map<String, List<SharingGerberaObservation>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingGerberaObservation>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingGerberaObservation.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'instanceUid',
    'planPersisted',
  };
}


enum SharingGerberaObservationAvailabilityEnum {
  available._(r'Available'),
  unavailable._(r'Unavailable'),
  unknown._(r'Unknown'),
  ;

  /// Instantiate a new enum with the provided value.
  const SharingGerberaObservationAvailabilityEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SharingGerberaObservationAvailabilityEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SharingGerberaObservationAvailabilityEnum? fromJson(dynamic value) => SharingGerberaObservationAvailabilityEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SharingGerberaObservationAvailabilityEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SharingGerberaObservationAvailabilityEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingGerberaObservationAvailabilityEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingGerberaObservationAvailabilityEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SharingGerberaObservationAvailabilityEnum] to String,
/// and [decode] dynamic data back to [SharingGerberaObservationAvailabilityEnum].
class SharingGerberaObservationAvailabilityEnumTypeTransformer {
  factory SharingGerberaObservationAvailabilityEnumTypeTransformer() => _instance ??= const SharingGerberaObservationAvailabilityEnumTypeTransformer._();

  const SharingGerberaObservationAvailabilityEnumTypeTransformer._();

  String encode(SharingGerberaObservationAvailabilityEnum data) => data._value;

  /// Returns the instance of [SharingGerberaObservationAvailabilityEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SharingGerberaObservationAvailabilityEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SharingGerberaObservationAvailabilityEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'Available': return SharingGerberaObservationAvailabilityEnum.available;
        case r'Unavailable': return SharingGerberaObservationAvailabilityEnum.unavailable;
        case r'Unknown': return SharingGerberaObservationAvailabilityEnum.unknown;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SharingGerberaObservationAvailabilityEnumTypeTransformer? _instance;
}
