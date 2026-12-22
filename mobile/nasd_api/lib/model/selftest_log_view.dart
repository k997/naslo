//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SelftestLogView {
  /// Returns a new [SelftestLogView] instance.
  SelftestLogView({
    required this.device,
    required this.output,
    required this.exitCode,
    required this.observedAt,
  });

  String device;

  /// smartctl 原文
  String output;

  int exitCode;

  String observedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SelftestLogView &&
    other.device == device &&
    other.output == output &&
    other.exitCode == exitCode &&
    other.observedAt == observedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (device.hashCode) +
    (output.hashCode) +
    (exitCode.hashCode) +
    (observedAt.hashCode);

  @override
  String toString() => 'SelftestLogView[device=$device, output=$output, exitCode=$exitCode, observedAt=$observedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'device'] = this.device;
      json[r'output'] = this.output;
      json[r'exitCode'] = this.exitCode;
      json[r'observedAt'] = this.observedAt;
    return json;
  }

  /// Returns a new [SelftestLogView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SelftestLogView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'device'), 'Required key "SelftestLogView[device]" is missing from JSON.');
        assert(json[r'device'] != null, 'Required key "SelftestLogView[device]" has a null value in JSON.');
        assert(json.containsKey(r'output'), 'Required key "SelftestLogView[output]" is missing from JSON.');
        assert(json[r'output'] != null, 'Required key "SelftestLogView[output]" has a null value in JSON.');
        assert(json.containsKey(r'exitCode'), 'Required key "SelftestLogView[exitCode]" is missing from JSON.');
        assert(json[r'exitCode'] != null, 'Required key "SelftestLogView[exitCode]" has a null value in JSON.');
        assert(json.containsKey(r'observedAt'), 'Required key "SelftestLogView[observedAt]" is missing from JSON.');
        assert(json[r'observedAt'] != null, 'Required key "SelftestLogView[observedAt]" has a null value in JSON.');
        return true;
      }());

      return SelftestLogView(
        device: mapValueOfType<String>(json, r'device')!,
        output: mapValueOfType<String>(json, r'output')!,
        exitCode: mapValueOfType<int>(json, r'exitCode')!,
        observedAt: mapValueOfType<String>(json, r'observedAt')!,
      );
    }
    return null;
  }

  static List<SelftestLogView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SelftestLogView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SelftestLogView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SelftestLogView> mapFromJson(dynamic json) {
    final map = <String, SelftestLogView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SelftestLogView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SelftestLogView-objects as value to a dart map
  static Map<String, List<SelftestLogView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SelftestLogView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SelftestLogView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'device',
    'output',
    'exitCode',
    'observedAt',
  };
}
