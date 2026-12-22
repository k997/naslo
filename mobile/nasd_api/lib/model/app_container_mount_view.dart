//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AppContainerMountView {
  /// Returns a new [AppContainerMountView] instance.
  AppContainerMountView({
    required this.type,
    this.name,
    required this.source_,
    required this.destination,
    this.mode,
    required this.rw,
    this.propagation,
  });

  /// 引擎词(bind/volume/…)
  String type;

  /// 卷名(仅 volume 挂载携带)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? name;

  /// 宿主源(bind 源或卷挂载点
  String source_;

  /// 容器挂载点
  String destination;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? mode;

  bool rw;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? propagation;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AppContainerMountView &&
    other.type == type &&
    other.name == name &&
    other.source_ == source_ &&
    other.destination == destination &&
    other.mode == mode &&
    other.rw == rw &&
    other.propagation == propagation;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (type.hashCode) +
    (name == null ? 0 : name!.hashCode) +
    (source_.hashCode) +
    (destination.hashCode) +
    (mode == null ? 0 : mode!.hashCode) +
    (rw.hashCode) +
    (propagation == null ? 0 : propagation!.hashCode);

  @override
  String toString() => 'AppContainerMountView[type=$type, name=$name, source_=$source_, destination=$destination, mode=$mode, rw=$rw, propagation=$propagation]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'type'] = this.type;
    if (this.name != null) {
      json[r'name'] = this.name;
    } else {
      json[r'name'] = null;
    }
      json[r'source'] = this.source_;
      json[r'destination'] = this.destination;
    if (this.mode != null) {
      json[r'mode'] = this.mode;
    } else {
      json[r'mode'] = null;
    }
      json[r'rw'] = this.rw;
    if (this.propagation != null) {
      json[r'propagation'] = this.propagation;
    } else {
      json[r'propagation'] = null;
    }
    return json;
  }

  /// Returns a new [AppContainerMountView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AppContainerMountView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'type'), 'Required key "AppContainerMountView[type]" is missing from JSON.');
        assert(json[r'type'] != null, 'Required key "AppContainerMountView[type]" has a null value in JSON.');
        assert(json.containsKey(r'source'), 'Required key "AppContainerMountView[source]" is missing from JSON.');
        assert(json[r'source'] != null, 'Required key "AppContainerMountView[source]" has a null value in JSON.');
        assert(json.containsKey(r'destination'), 'Required key "AppContainerMountView[destination]" is missing from JSON.');
        assert(json[r'destination'] != null, 'Required key "AppContainerMountView[destination]" has a null value in JSON.');
        assert(json.containsKey(r'rw'), 'Required key "AppContainerMountView[rw]" is missing from JSON.');
        assert(json[r'rw'] != null, 'Required key "AppContainerMountView[rw]" has a null value in JSON.');
        return true;
      }());

      return AppContainerMountView(
        type: mapValueOfType<String>(json, r'type')!,
        name: mapValueOfType<String>(json, r'name'),
        source_: mapValueOfType<String>(json, r'source')!,
        destination: mapValueOfType<String>(json, r'destination')!,
        mode: mapValueOfType<String>(json, r'mode'),
        rw: mapValueOfType<bool>(json, r'rw')!,
        propagation: mapValueOfType<String>(json, r'propagation'),
      );
    }
    return null;
  }

  static List<AppContainerMountView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AppContainerMountView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AppContainerMountView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AppContainerMountView> mapFromJson(dynamic json) {
    final map = <String, AppContainerMountView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AppContainerMountView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AppContainerMountView-objects as value to a dart map
  static Map<String, List<AppContainerMountView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AppContainerMountView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AppContainerMountView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'type',
    'source',
    'destination',
    'rw',
  };
}
