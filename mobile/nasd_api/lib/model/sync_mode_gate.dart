//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SyncModeGate {
  /// Returns a new [SyncModeGate] instance.
  SyncModeGate({
    required this.mode,
    required this.enabled,
    this.reason,
  });

  /// 词汇:''(legacy)/MIRROR_UPDATE/MIRROR_MIRROR
  String mode;

  bool enabled;

  /// Enabled=false 时的禁用词(域单一判定投影)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? reason;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SyncModeGate &&
    other.mode == mode &&
    other.enabled == enabled &&
    other.reason == reason;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (mode.hashCode) +
    (enabled.hashCode) +
    (reason == null ? 0 : reason!.hashCode);

  @override
  String toString() => 'SyncModeGate[mode=$mode, enabled=$enabled, reason=$reason]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'mode'] = this.mode;
      json[r'enabled'] = this.enabled;
    if (this.reason != null) {
      json[r'reason'] = this.reason;
    } else {
      json[r'reason'] = null;
    }
    return json;
  }

  /// Returns a new [SyncModeGate] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SyncModeGate? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'mode'), 'Required key "SyncModeGate[mode]" is missing from JSON.');
        assert(json[r'mode'] != null, 'Required key "SyncModeGate[mode]" has a null value in JSON.');
        assert(json.containsKey(r'enabled'), 'Required key "SyncModeGate[enabled]" is missing from JSON.');
        assert(json[r'enabled'] != null, 'Required key "SyncModeGate[enabled]" has a null value in JSON.');
        return true;
      }());

      return SyncModeGate(
        mode: mapValueOfType<String>(json, r'mode')!,
        enabled: mapValueOfType<bool>(json, r'enabled')!,
        reason: mapValueOfType<String>(json, r'reason'),
      );
    }
    return null;
  }

  static List<SyncModeGate> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncModeGate>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncModeGate.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SyncModeGate> mapFromJson(dynamic json) {
    final map = <String, SyncModeGate>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SyncModeGate.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SyncModeGate-objects as value to a dart map
  static Map<String, List<SyncModeGate>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SyncModeGate>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SyncModeGate.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'mode',
    'enabled',
  };
}
