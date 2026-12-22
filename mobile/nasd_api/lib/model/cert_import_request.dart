//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class CertImportRequest {
  /// Returns a new [CertImportRequest] instance.
  CertImportRequest({
    required this.certificatePem,
    required this.privateKeyPem,
  });

  String certificatePem;

  String privateKeyPem;

  @override
  bool operator ==(Object other) => identical(this, other) || other is CertImportRequest &&
    other.certificatePem == certificatePem &&
    other.privateKeyPem == privateKeyPem;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (certificatePem.hashCode) +
    (privateKeyPem.hashCode);

  @override
  String toString() => 'CertImportRequest[certificatePem=$certificatePem, privateKeyPem=<redacted>]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'certificatePem'] = this.certificatePem;
      json[r'privateKeyPem'] = this.privateKeyPem;
    return json;
  }

  /// Returns a new [CertImportRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static CertImportRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'certificatePem'), 'Required key "CertImportRequest[certificatePem]" is missing from JSON.');
        assert(json[r'certificatePem'] != null, 'Required key "CertImportRequest[certificatePem]" has a null value in JSON.');
        assert(json.containsKey(r'privateKeyPem'), 'Required key "CertImportRequest[privateKeyPem]" is missing from JSON.');
        assert(json[r'privateKeyPem'] != null, 'Required key "CertImportRequest[privateKeyPem]" has a null value in JSON.');
        return true;
      }());

      return CertImportRequest(
        certificatePem: mapValueOfType<String>(json, r'certificatePem')!,
        privateKeyPem: mapValueOfType<String>(json, r'privateKeyPem')!,
      );
    }
    return null;
  }

  static List<CertImportRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <CertImportRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = CertImportRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, CertImportRequest> mapFromJson(dynamic json) {
    final map = <String, CertImportRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = CertImportRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of CertImportRequest-objects as value to a dart map
  static Map<String, List<CertImportRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<CertImportRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = CertImportRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'certificatePem',
    'privateKeyPem',
  };
}
