//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class CertGeneration {
  /// Returns a new [CertGeneration] instance.
  CertGeneration({
    required this.id,
    this.fingerprint,
    this.notAfter,
    this.problem,
  });

  String id;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? fingerprint;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? notAfter;

  /// 非空 = 该代际不可加载(列表诚实呈现)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? problem;

  @override
  bool operator ==(Object other) => identical(this, other) || other is CertGeneration &&
    other.id == id &&
    other.fingerprint == fingerprint &&
    other.notAfter == notAfter &&
    other.problem == problem;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (id.hashCode) +
    (fingerprint == null ? 0 : fingerprint!.hashCode) +
    (notAfter == null ? 0 : notAfter!.hashCode) +
    (problem == null ? 0 : problem!.hashCode);

  @override
  String toString() => 'CertGeneration[id=$id, fingerprint=$fingerprint, notAfter=$notAfter, problem=$problem]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'id'] = this.id;
    if (this.fingerprint != null) {
      json[r'fingerprint'] = this.fingerprint;
    } else {
      json[r'fingerprint'] = null;
    }
    if (this.notAfter != null) {
      json[r'notAfter'] = this.notAfter;
    } else {
      json[r'notAfter'] = null;
    }
    if (this.problem != null) {
      json[r'problem'] = this.problem;
    } else {
      json[r'problem'] = null;
    }
    return json;
  }

  /// Returns a new [CertGeneration] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static CertGeneration? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'id'), 'Required key "CertGeneration[id]" is missing from JSON.');
        assert(json[r'id'] != null, 'Required key "CertGeneration[id]" has a null value in JSON.');
        return true;
      }());

      return CertGeneration(
        id: mapValueOfType<String>(json, r'id')!,
        fingerprint: mapValueOfType<String>(json, r'fingerprint'),
        notAfter: mapValueOfType<String>(json, r'notAfter'),
        problem: mapValueOfType<String>(json, r'problem'),
      );
    }
    return null;
  }

  static List<CertGeneration> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <CertGeneration>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = CertGeneration.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, CertGeneration> mapFromJson(dynamic json) {
    final map = <String, CertGeneration>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = CertGeneration.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of CertGeneration-objects as value to a dart map
  static Map<String, List<CertGeneration>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<CertGeneration>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = CertGeneration.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'id',
  };
}
