//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class IntegrationsOnlyOfficeConnect201Response {
  /// Returns a new [IntegrationsOnlyOfficeConnect201Response] instance.
  IntegrationsOnlyOfficeConnect201Response({
    required this.instance,
  });

  OnlyOfficeInstance instance;

  @override
  bool operator ==(Object other) => identical(this, other) || other is IntegrationsOnlyOfficeConnect201Response &&
    other.instance == instance;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (instance.hashCode);

  @override
  String toString() => 'IntegrationsOnlyOfficeConnect201Response[instance=$instance]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'instance'] = this.instance;
    return json;
  }

  /// Returns a new [IntegrationsOnlyOfficeConnect201Response] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static IntegrationsOnlyOfficeConnect201Response? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'instance'), 'Required key "IntegrationsOnlyOfficeConnect201Response[instance]" is missing from JSON.');
        assert(json[r'instance'] != null, 'Required key "IntegrationsOnlyOfficeConnect201Response[instance]" has a null value in JSON.');
        return true;
      }());

      return IntegrationsOnlyOfficeConnect201Response(
        instance: OnlyOfficeInstance.fromJson(json[r'instance'])!,
      );
    }
    return null;
  }

  static List<IntegrationsOnlyOfficeConnect201Response> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <IntegrationsOnlyOfficeConnect201Response>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = IntegrationsOnlyOfficeConnect201Response.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, IntegrationsOnlyOfficeConnect201Response> mapFromJson(dynamic json) {
    final map = <String, IntegrationsOnlyOfficeConnect201Response>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = IntegrationsOnlyOfficeConnect201Response.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of IntegrationsOnlyOfficeConnect201Response-objects as value to a dart map
  static Map<String, List<IntegrationsOnlyOfficeConnect201Response>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<IntegrationsOnlyOfficeConnect201Response>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = IntegrationsOnlyOfficeConnect201Response.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'instance',
  };
}
