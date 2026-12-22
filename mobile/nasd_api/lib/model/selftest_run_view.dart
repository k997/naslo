//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SelftestRunView {
  /// Returns a new [SelftestRunView] instance.
  SelftestRunView({
    required this.device,
    required this.kind,
    required this.exitCode,
    this.output,
    this.readback,
    required this.observedAt,
  });

  String device;

  String kind;

  int exitCode;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? output;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  SelftestLogView? readback;

  String observedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SelftestRunView &&
    other.device == device &&
    other.kind == kind &&
    other.exitCode == exitCode &&
    other.output == output &&
    other.readback == readback &&
    other.observedAt == observedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (device.hashCode) +
    (kind.hashCode) +
    (exitCode.hashCode) +
    (output == null ? 0 : output!.hashCode) +
    (readback == null ? 0 : readback!.hashCode) +
    (observedAt.hashCode);

  @override
  String toString() => 'SelftestRunView[device=$device, kind=$kind, exitCode=$exitCode, output=$output, readback=$readback, observedAt=$observedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'device'] = this.device;
      json[r'kind'] = this.kind;
      json[r'exitCode'] = this.exitCode;
    if (this.output != null) {
      json[r'output'] = this.output;
    } else {
      json[r'output'] = null;
    }
    if (this.readback != null) {
      json[r'readback'] = this.readback;
    } else {
      json[r'readback'] = null;
    }
      json[r'observedAt'] = this.observedAt;
    return json;
  }

  /// Returns a new [SelftestRunView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SelftestRunView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'device'), 'Required key "SelftestRunView[device]" is missing from JSON.');
        assert(json[r'device'] != null, 'Required key "SelftestRunView[device]" has a null value in JSON.');
        assert(json.containsKey(r'kind'), 'Required key "SelftestRunView[kind]" is missing from JSON.');
        assert(json[r'kind'] != null, 'Required key "SelftestRunView[kind]" has a null value in JSON.');
        assert(json.containsKey(r'exitCode'), 'Required key "SelftestRunView[exitCode]" is missing from JSON.');
        assert(json[r'exitCode'] != null, 'Required key "SelftestRunView[exitCode]" has a null value in JSON.');
        assert(json.containsKey(r'observedAt'), 'Required key "SelftestRunView[observedAt]" is missing from JSON.');
        assert(json[r'observedAt'] != null, 'Required key "SelftestRunView[observedAt]" has a null value in JSON.');
        return true;
      }());

      return SelftestRunView(
        device: mapValueOfType<String>(json, r'device')!,
        kind: mapValueOfType<String>(json, r'kind')!,
        exitCode: mapValueOfType<int>(json, r'exitCode')!,
        output: mapValueOfType<String>(json, r'output'),
        readback: SelftestLogView.fromJson(json[r'readback']),
        observedAt: mapValueOfType<String>(json, r'observedAt')!,
      );
    }
    return null;
  }

  static List<SelftestRunView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SelftestRunView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SelftestRunView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SelftestRunView> mapFromJson(dynamic json) {
    final map = <String, SelftestRunView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SelftestRunView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SelftestRunView-objects as value to a dart map
  static Map<String, List<SelftestRunView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SelftestRunView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SelftestRunView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'device',
    'kind',
    'exitCode',
    'observedAt',
  };
}
