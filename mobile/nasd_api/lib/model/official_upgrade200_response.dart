//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class OfficialUpgrade200Response {
  /// Returns a new [OfficialUpgrade200Response] instance.
  OfficialUpgrade200Response({
    required this.app,
    required this.runtime,
  });

  AppView app;

  AppRuntimeView runtime;

  @override
  bool operator ==(Object other) => identical(this, other) || other is OfficialUpgrade200Response &&
    other.app == app &&
    other.runtime == runtime;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (app.hashCode) +
    (runtime.hashCode);

  @override
  String toString() => 'OfficialUpgrade200Response[app=$app, runtime=$runtime]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'app'] = this.app;
      json[r'runtime'] = this.runtime;
    return json;
  }

  /// Returns a new [OfficialUpgrade200Response] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static OfficialUpgrade200Response? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'app'), 'Required key "OfficialUpgrade200Response[app]" is missing from JSON.');
        assert(json[r'app'] != null, 'Required key "OfficialUpgrade200Response[app]" has a null value in JSON.');
        assert(json.containsKey(r'runtime'), 'Required key "OfficialUpgrade200Response[runtime]" is missing from JSON.');
        assert(json[r'runtime'] != null, 'Required key "OfficialUpgrade200Response[runtime]" has a null value in JSON.');
        return true;
      }());

      return OfficialUpgrade200Response(
        app: AppView.fromJson(json[r'app'])!,
        runtime: AppRuntimeView.fromJson(json[r'runtime'])!,
      );
    }
    return null;
  }

  static List<OfficialUpgrade200Response> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <OfficialUpgrade200Response>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = OfficialUpgrade200Response.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, OfficialUpgrade200Response> mapFromJson(dynamic json) {
    final map = <String, OfficialUpgrade200Response>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = OfficialUpgrade200Response.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of OfficialUpgrade200Response-objects as value to a dart map
  static Map<String, List<OfficialUpgrade200Response>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<OfficialUpgrade200Response>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = OfficialUpgrade200Response.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'app',
    'runtime',
  };
}
