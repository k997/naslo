//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ExternalDiscoveryImportRequest {
  /// Returns a new [ExternalDiscoveryImportRequest] instance.
  ExternalDiscoveryImportRequest({
    required this.name,
  });

  /// 任务名(1–256 字节受理门在域);源/目标/日程/保留全部取自发现行现场
  String name;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ExternalDiscoveryImportRequest &&
    other.name == name;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (name.hashCode);

  @override
  String toString() => 'ExternalDiscoveryImportRequest[name=$name]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'name'] = this.name;
    return json;
  }

  /// Returns a new [ExternalDiscoveryImportRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ExternalDiscoveryImportRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'name'), 'Required key "ExternalDiscoveryImportRequest[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "ExternalDiscoveryImportRequest[name]" has a null value in JSON.');
        return true;
      }());

      return ExternalDiscoveryImportRequest(
        name: mapValueOfType<String>(json, r'name')!,
      );
    }
    return null;
  }

  static List<ExternalDiscoveryImportRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ExternalDiscoveryImportRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ExternalDiscoveryImportRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ExternalDiscoveryImportRequest> mapFromJson(dynamic json) {
    final map = <String, ExternalDiscoveryImportRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ExternalDiscoveryImportRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ExternalDiscoveryImportRequest-objects as value to a dart map
  static Map<String, List<ExternalDiscoveryImportRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ExternalDiscoveryImportRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ExternalDiscoveryImportRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'name',
  };
}
