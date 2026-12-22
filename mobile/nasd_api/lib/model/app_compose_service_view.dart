//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AppComposeServiceView {
  /// Returns a new [AppComposeServiceView] instance.
  AppComposeServiceView({
    required this.name,
    this.image,
    this.ports = const [],
    this.volumes = const [],
    this.dependsOn = const [],
    this.healthcheck,
    this.profiles = const [],
  });

  String name;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? image;

  List<AppComposePortView> ports;

  List<AppComposeVolumeView> volumes;

  List<AppComposeDependencyView> dependsOn;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  AppComposeHealthcheckView? healthcheck;

  List<String> profiles;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AppComposeServiceView &&
    other.name == name &&
    other.image == image &&
    _deepEquality.equals(other.ports, ports) &&
    _deepEquality.equals(other.volumes, volumes) &&
    _deepEquality.equals(other.dependsOn, dependsOn) &&
    other.healthcheck == healthcheck &&
    _deepEquality.equals(other.profiles, profiles);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (name.hashCode) +
    (image == null ? 0 : image!.hashCode) +
    (ports.hashCode) +
    (volumes.hashCode) +
    (dependsOn.hashCode) +
    (healthcheck == null ? 0 : healthcheck!.hashCode) +
    (profiles.hashCode);

  @override
  String toString() => 'AppComposeServiceView[name=$name, image=$image, ports=$ports, volumes=$volumes, dependsOn=$dependsOn, healthcheck=$healthcheck, profiles=$profiles]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'name'] = this.name;
    if (this.image != null) {
      json[r'image'] = this.image;
    } else {
      json[r'image'] = null;
    }
      json[r'ports'] = this.ports;
      json[r'volumes'] = this.volumes;
      json[r'dependsOn'] = this.dependsOn;
    if (this.healthcheck != null) {
      json[r'healthcheck'] = this.healthcheck;
    } else {
      json[r'healthcheck'] = null;
    }
      json[r'profiles'] = this.profiles;
    return json;
  }

  /// Returns a new [AppComposeServiceView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AppComposeServiceView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'name'), 'Required key "AppComposeServiceView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "AppComposeServiceView[name]" has a null value in JSON.');
        return true;
      }());

      return AppComposeServiceView(
        name: mapValueOfType<String>(json, r'name')!,
        image: mapValueOfType<String>(json, r'image'),
        ports: AppComposePortView.listFromJson(json[r'ports']),
        volumes: AppComposeVolumeView.listFromJson(json[r'volumes']),
        dependsOn: AppComposeDependencyView.listFromJson(json[r'dependsOn']),
        healthcheck: AppComposeHealthcheckView.fromJson(json[r'healthcheck']),
        profiles: json[r'profiles'] is Iterable
            ? (json[r'profiles'] as Iterable).cast<String>().toList(growable: false)
            : const [],
      );
    }
    return null;
  }

  static List<AppComposeServiceView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AppComposeServiceView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AppComposeServiceView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AppComposeServiceView> mapFromJson(dynamic json) {
    final map = <String, AppComposeServiceView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AppComposeServiceView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AppComposeServiceView-objects as value to a dart map
  static Map<String, List<AppComposeServiceView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AppComposeServiceView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AppComposeServiceView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'name',
  };
}
