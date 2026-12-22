//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AppRuntimeServiceState {
  /// Returns a new [AppRuntimeServiceState] instance.
  AppRuntimeServiceState({
    required this.service,
    required this.container,
    this.image,
    required this.state,
    required this.health,
    required this.exitCode,
  });

  String service;

  String container;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? image;

  /// 引擎原词(如 running/exited)
  String state;

  /// 引擎原词(ps 面);空 = 无 HEALTHCHECK 声明
  String health;

  int exitCode;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AppRuntimeServiceState &&
    other.service == service &&
    other.container == container &&
    other.image == image &&
    other.state == state &&
    other.health == health &&
    other.exitCode == exitCode;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (service.hashCode) +
    (container.hashCode) +
    (image == null ? 0 : image!.hashCode) +
    (state.hashCode) +
    (health.hashCode) +
    (exitCode.hashCode);

  @override
  String toString() => 'AppRuntimeServiceState[service=$service, container=$container, image=$image, state=$state, health=$health, exitCode=$exitCode]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'service'] = this.service;
      json[r'container'] = this.container;
    if (this.image != null) {
      json[r'image'] = this.image;
    } else {
      json[r'image'] = null;
    }
      json[r'state'] = this.state;
      json[r'health'] = this.health;
      json[r'exitCode'] = this.exitCode;
    return json;
  }

  /// Returns a new [AppRuntimeServiceState] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AppRuntimeServiceState? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'service'), 'Required key "AppRuntimeServiceState[service]" is missing from JSON.');
        assert(json[r'service'] != null, 'Required key "AppRuntimeServiceState[service]" has a null value in JSON.');
        assert(json.containsKey(r'container'), 'Required key "AppRuntimeServiceState[container]" is missing from JSON.');
        assert(json[r'container'] != null, 'Required key "AppRuntimeServiceState[container]" has a null value in JSON.');
        assert(json.containsKey(r'state'), 'Required key "AppRuntimeServiceState[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "AppRuntimeServiceState[state]" has a null value in JSON.');
        assert(json.containsKey(r'health'), 'Required key "AppRuntimeServiceState[health]" is missing from JSON.');
        assert(json[r'health'] != null, 'Required key "AppRuntimeServiceState[health]" has a null value in JSON.');
        assert(json.containsKey(r'exitCode'), 'Required key "AppRuntimeServiceState[exitCode]" is missing from JSON.');
        assert(json[r'exitCode'] != null, 'Required key "AppRuntimeServiceState[exitCode]" has a null value in JSON.');
        return true;
      }());

      return AppRuntimeServiceState(
        service: mapValueOfType<String>(json, r'service')!,
        container: mapValueOfType<String>(json, r'container')!,
        image: mapValueOfType<String>(json, r'image'),
        state: mapValueOfType<String>(json, r'state')!,
        health: mapValueOfType<String>(json, r'health')!,
        exitCode: mapValueOfType<int>(json, r'exitCode')!,
      );
    }
    return null;
  }

  static List<AppRuntimeServiceState> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AppRuntimeServiceState>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AppRuntimeServiceState.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AppRuntimeServiceState> mapFromJson(dynamic json) {
    final map = <String, AppRuntimeServiceState>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AppRuntimeServiceState.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AppRuntimeServiceState-objects as value to a dart map
  static Map<String, List<AppRuntimeServiceState>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AppRuntimeServiceState>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AppRuntimeServiceState.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'service',
    'container',
    'state',
    'health',
    'exitCode',
  };
}
