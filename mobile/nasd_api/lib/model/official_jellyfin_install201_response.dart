//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class OfficialJellyfinInstall201Response {
  /// Returns a new [OfficialJellyfinInstall201Response] instance.
  OfficialJellyfinInstall201Response({
    required this.app,
    required this.instance,
  });

  AppView app;

  OfficialInstanceView instance;

  @override
  bool operator ==(Object other) => identical(this, other) || other is OfficialJellyfinInstall201Response &&
    other.app == app &&
    other.instance == instance;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (app.hashCode) +
    (instance.hashCode);

  @override
  String toString() => 'OfficialJellyfinInstall201Response[app=$app, instance=$instance]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'app'] = this.app;
      json[r'instance'] = this.instance;
    return json;
  }

  /// Returns a new [OfficialJellyfinInstall201Response] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static OfficialJellyfinInstall201Response? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'app'), 'Required key "OfficialJellyfinInstall201Response[app]" is missing from JSON.');
        assert(json[r'app'] != null, 'Required key "OfficialJellyfinInstall201Response[app]" has a null value in JSON.');
        assert(json.containsKey(r'instance'), 'Required key "OfficialJellyfinInstall201Response[instance]" is missing from JSON.');
        assert(json[r'instance'] != null, 'Required key "OfficialJellyfinInstall201Response[instance]" has a null value in JSON.');
        return true;
      }());

      return OfficialJellyfinInstall201Response(
        app: AppView.fromJson(json[r'app'])!,
        instance: OfficialInstanceView.fromJson(json[r'instance'])!,
      );
    }
    return null;
  }

  static List<OfficialJellyfinInstall201Response> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <OfficialJellyfinInstall201Response>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = OfficialJellyfinInstall201Response.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, OfficialJellyfinInstall201Response> mapFromJson(dynamic json) {
    final map = <String, OfficialJellyfinInstall201Response>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = OfficialJellyfinInstall201Response.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of OfficialJellyfinInstall201Response-objects as value to a dart map
  static Map<String, List<OfficialJellyfinInstall201Response>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<OfficialJellyfinInstall201Response>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = OfficialJellyfinInstall201Response.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'app',
    'instance',
  };
}
