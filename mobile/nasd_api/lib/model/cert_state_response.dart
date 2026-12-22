//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class CertStateResponse {
  /// Returns a new [CertStateResponse] instance.
  CertStateResponse({
    required this.present,
    required this.active,
    this.retained = const [],
    required this.hasPointer,
    required this.trust,
  });

  bool present;

  CertIdentity? active;

  List<CertGeneration> retained;

  bool hasPointer;

  CertTrustGuidance trust;

  @override
  bool operator ==(Object other) => identical(this, other) || other is CertStateResponse &&
    other.present == present &&
    other.active == active &&
    _deepEquality.equals(other.retained, retained) &&
    other.hasPointer == hasPointer &&
    other.trust == trust;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (present.hashCode) +
    (active == null ? 0 : active!.hashCode) +
    (retained.hashCode) +
    (hasPointer.hashCode) +
    (trust.hashCode);

  @override
  String toString() => 'CertStateResponse[present=$present, active=$active, retained=$retained, hasPointer=$hasPointer, trust=$trust]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'present'] = this.present;
    if (this.active != null) {
      json[r'active'] = this.active;
    } else {
      json[r'active'] = null;
    }
      json[r'retained'] = this.retained;
      json[r'hasPointer'] = this.hasPointer;
      json[r'trust'] = this.trust;
    return json;
  }

  /// Returns a new [CertStateResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static CertStateResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'present'), 'Required key "CertStateResponse[present]" is missing from JSON.');
        assert(json[r'present'] != null, 'Required key "CertStateResponse[present]" has a null value in JSON.');
        assert(json.containsKey(r'active'), 'Required key "CertStateResponse[active]" is missing from JSON.');
        assert(json.containsKey(r'retained'), 'Required key "CertStateResponse[retained]" is missing from JSON.');
        assert(json[r'retained'] != null, 'Required key "CertStateResponse[retained]" has a null value in JSON.');
        assert(json.containsKey(r'hasPointer'), 'Required key "CertStateResponse[hasPointer]" is missing from JSON.');
        assert(json[r'hasPointer'] != null, 'Required key "CertStateResponse[hasPointer]" has a null value in JSON.');
        assert(json.containsKey(r'trust'), 'Required key "CertStateResponse[trust]" is missing from JSON.');
        assert(json[r'trust'] != null, 'Required key "CertStateResponse[trust]" has a null value in JSON.');
        return true;
      }());

      return CertStateResponse(
        present: mapValueOfType<bool>(json, r'present')!,
        active: CertIdentity.fromJson(json[r'active']),
        retained: CertGeneration.listFromJson(json[r'retained']),
        hasPointer: mapValueOfType<bool>(json, r'hasPointer')!,
        trust: CertTrustGuidance.fromJson(json[r'trust'])!,
      );
    }
    return null;
  }

  static List<CertStateResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <CertStateResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = CertStateResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, CertStateResponse> mapFromJson(dynamic json) {
    final map = <String, CertStateResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = CertStateResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of CertStateResponse-objects as value to a dart map
  static Map<String, List<CertStateResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<CertStateResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = CertStateResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'present',
    'active',
    'retained',
    'hasPointer',
    'trust',
  };
}
