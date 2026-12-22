//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class DiskView {
  /// Returns a new [DiskView] instance.
  DiskView({
    required this.device,
    this.temperatureCelsius,
    this.healthPassed,
    this.detail,
  });

  String device;

  /// nil = 本次不可观察;0 是设备自报读数不是缺席
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  double? temperatureCelsius;

  /// nil = 本次不可观察
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? healthPassed;

  /// 不可观察的原因(诊断面)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? detail;

  @override
  bool operator ==(Object other) => identical(this, other) || other is DiskView &&
    other.device == device &&
    other.temperatureCelsius == temperatureCelsius &&
    other.healthPassed == healthPassed &&
    other.detail == detail;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (device.hashCode) +
    (temperatureCelsius == null ? 0 : temperatureCelsius!.hashCode) +
    (healthPassed == null ? 0 : healthPassed!.hashCode) +
    (detail == null ? 0 : detail!.hashCode);

  @override
  String toString() => 'DiskView[device=$device, temperatureCelsius=$temperatureCelsius, healthPassed=$healthPassed, detail=$detail]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'device'] = this.device;
    if (this.temperatureCelsius != null) {
      json[r'temperatureCelsius'] = this.temperatureCelsius;
    } else {
      json[r'temperatureCelsius'] = null;
    }
    if (this.healthPassed != null) {
      json[r'healthPassed'] = this.healthPassed;
    } else {
      json[r'healthPassed'] = null;
    }
    if (this.detail != null) {
      json[r'detail'] = this.detail;
    } else {
      json[r'detail'] = null;
    }
    return json;
  }

  /// Returns a new [DiskView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static DiskView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'device'), 'Required key "DiskView[device]" is missing from JSON.');
        assert(json[r'device'] != null, 'Required key "DiskView[device]" has a null value in JSON.');
        return true;
      }());

      return DiskView(
        device: mapValueOfType<String>(json, r'device')!,
        temperatureCelsius: mapValueOfType<double>(json, r'temperatureCelsius'),
        healthPassed: mapValueOfType<bool>(json, r'healthPassed'),
        detail: mapValueOfType<String>(json, r'detail'),
      );
    }
    return null;
  }

  static List<DiskView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <DiskView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = DiskView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, DiskView> mapFromJson(dynamic json) {
    final map = <String, DiskView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = DiskView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of DiskView-objects as value to a dart map
  static Map<String, List<DiskView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<DiskView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = DiskView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'device',
  };
}
