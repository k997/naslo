//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class IntegrationsOnlyOfficeStatus200Response {
  /// Returns a new [IntegrationsOnlyOfficeStatus200Response] instance.
  IntegrationsOnlyOfficeStatus200Response({
    required this.connected,
    this.instance,
  });

  bool connected;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  OnlyOfficeInstance? instance;

  @override
  bool operator ==(Object other) => identical(this, other) || other is IntegrationsOnlyOfficeStatus200Response &&
    other.connected == connected &&
    other.instance == instance;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (connected.hashCode) +
    (instance == null ? 0 : instance!.hashCode);

  @override
  String toString() => 'IntegrationsOnlyOfficeStatus200Response[connected=$connected, instance=$instance]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'connected'] = this.connected;
    if (this.instance != null) {
      json[r'instance'] = this.instance;
    } else {
      json[r'instance'] = null;
    }
    return json;
  }

  /// Returns a new [IntegrationsOnlyOfficeStatus200Response] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static IntegrationsOnlyOfficeStatus200Response? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'connected'), 'Required key "IntegrationsOnlyOfficeStatus200Response[connected]" is missing from JSON.');
        assert(json[r'connected'] != null, 'Required key "IntegrationsOnlyOfficeStatus200Response[connected]" has a null value in JSON.');
        return true;
      }());

      return IntegrationsOnlyOfficeStatus200Response(
        connected: mapValueOfType<bool>(json, r'connected')!,
        instance: OnlyOfficeInstance.fromJson(json[r'instance']),
      );
    }
    return null;
  }

  static List<IntegrationsOnlyOfficeStatus200Response> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <IntegrationsOnlyOfficeStatus200Response>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = IntegrationsOnlyOfficeStatus200Response.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, IntegrationsOnlyOfficeStatus200Response> mapFromJson(dynamic json) {
    final map = <String, IntegrationsOnlyOfficeStatus200Response>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = IntegrationsOnlyOfficeStatus200Response.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of IntegrationsOnlyOfficeStatus200Response-objects as value to a dart map
  static Map<String, List<IntegrationsOnlyOfficeStatus200Response>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<IntegrationsOnlyOfficeStatus200Response>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = IntegrationsOnlyOfficeStatus200Response.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'connected',
  };
}
