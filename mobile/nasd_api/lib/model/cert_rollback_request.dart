//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class CertRollbackRequest {
  /// Returns a new [CertRollbackRequest] instance.
  CertRollbackRequest({
    required this.target,
  });

  /// 保留代次 id
  String target;

  @override
  bool operator ==(Object other) => identical(this, other) || other is CertRollbackRequest &&
    other.target == target;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (target.hashCode);

  @override
  String toString() => 'CertRollbackRequest[target=$target]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'target'] = this.target;
    return json;
  }

  /// Returns a new [CertRollbackRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static CertRollbackRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'target'), 'Required key "CertRollbackRequest[target]" is missing from JSON.');
        assert(json[r'target'] != null, 'Required key "CertRollbackRequest[target]" has a null value in JSON.');
        return true;
      }());

      return CertRollbackRequest(
        target: mapValueOfType<String>(json, r'target')!,
      );
    }
    return null;
  }

  static List<CertRollbackRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <CertRollbackRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = CertRollbackRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, CertRollbackRequest> mapFromJson(dynamic json) {
    final map = <String, CertRollbackRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = CertRollbackRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of CertRollbackRequest-objects as value to a dart map
  static Map<String, List<CertRollbackRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<CertRollbackRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = CertRollbackRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'target',
  };
}
