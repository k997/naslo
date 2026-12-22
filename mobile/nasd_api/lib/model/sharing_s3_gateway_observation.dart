//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingS3GatewayObservation {
  /// Returns a new [SharingS3GatewayObservation] instance.
  SharingS3GatewayObservation({
    required this.instanceUid,
    required this.planPersisted,
    this.planDigest,
    this.evidence,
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

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  SharingS3GatewayEvidence? evidence;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? detail;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingS3GatewayObservation &&
    other.instanceUid == instanceUid &&
    other.planPersisted == planPersisted &&
    other.planDigest == planDigest &&
    other.evidence == evidence &&
    other.detail == detail;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (instanceUid.hashCode) +
    (planPersisted.hashCode) +
    (planDigest == null ? 0 : planDigest!.hashCode) +
    (evidence == null ? 0 : evidence!.hashCode) +
    (detail == null ? 0 : detail!.hashCode);

  @override
  String toString() => 'SharingS3GatewayObservation[instanceUid=$instanceUid, planPersisted=$planPersisted, planDigest=$planDigest, evidence=$evidence, detail=$detail]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'instanceUid'] = this.instanceUid;
      json[r'planPersisted'] = this.planPersisted;
    if (this.planDigest != null) {
      json[r'planDigest'] = this.planDigest;
    } else {
      json[r'planDigest'] = null;
    }
    if (this.evidence != null) {
      json[r'evidence'] = this.evidence;
    } else {
      json[r'evidence'] = null;
    }
    if (this.detail != null) {
      json[r'detail'] = this.detail;
    } else {
      json[r'detail'] = null;
    }
    return json;
  }

  /// Returns a new [SharingS3GatewayObservation] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingS3GatewayObservation? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'instanceUid'), 'Required key "SharingS3GatewayObservation[instanceUid]" is missing from JSON.');
        assert(json[r'instanceUid'] != null, 'Required key "SharingS3GatewayObservation[instanceUid]" has a null value in JSON.');
        assert(json.containsKey(r'planPersisted'), 'Required key "SharingS3GatewayObservation[planPersisted]" is missing from JSON.');
        assert(json[r'planPersisted'] != null, 'Required key "SharingS3GatewayObservation[planPersisted]" has a null value in JSON.');
        return true;
      }());

      return SharingS3GatewayObservation(
        instanceUid: mapValueOfType<String>(json, r'instanceUid')!,
        planPersisted: mapValueOfType<bool>(json, r'planPersisted')!,
        planDigest: mapValueOfType<String>(json, r'planDigest'),
        evidence: SharingS3GatewayEvidence.fromJson(json[r'evidence']),
        detail: mapValueOfType<String>(json, r'detail'),
      );
    }
    return null;
  }

  static List<SharingS3GatewayObservation> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingS3GatewayObservation>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingS3GatewayObservation.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingS3GatewayObservation> mapFromJson(dynamic json) {
    final map = <String, SharingS3GatewayObservation>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingS3GatewayObservation.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingS3GatewayObservation-objects as value to a dart map
  static Map<String, List<SharingS3GatewayObservation>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingS3GatewayObservation>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingS3GatewayObservation.listFromJson(entry.value, growable: growable,);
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
