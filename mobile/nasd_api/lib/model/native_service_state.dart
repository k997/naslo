//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NativeServiceState {
  /// Returns a new [NativeServiceState] instance.
  NativeServiceState({
    required this.uid,
    required this.unit,
    required this.active,
    required this.enabled,
  });

  String uid;

  String unit;

  NativeServiceStateWord active;

  NativeServiceStateWord enabled;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NativeServiceState &&
    other.uid == uid &&
    other.unit == unit &&
    other.active == active &&
    other.enabled == enabled;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (unit.hashCode) +
    (active.hashCode) +
    (enabled.hashCode);

  @override
  String toString() => 'NativeServiceState[uid=$uid, unit=$unit, active=$active, enabled=$enabled]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'unit'] = this.unit;
      json[r'active'] = this.active;
      json[r'enabled'] = this.enabled;
    return json;
  }

  /// Returns a new [NativeServiceState] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NativeServiceState? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "NativeServiceState[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "NativeServiceState[uid]" has a null value in JSON.');
        assert(json.containsKey(r'unit'), 'Required key "NativeServiceState[unit]" is missing from JSON.');
        assert(json[r'unit'] != null, 'Required key "NativeServiceState[unit]" has a null value in JSON.');
        assert(json.containsKey(r'active'), 'Required key "NativeServiceState[active]" is missing from JSON.');
        assert(json[r'active'] != null, 'Required key "NativeServiceState[active]" has a null value in JSON.');
        assert(json.containsKey(r'enabled'), 'Required key "NativeServiceState[enabled]" is missing from JSON.');
        assert(json[r'enabled'] != null, 'Required key "NativeServiceState[enabled]" has a null value in JSON.');
        return true;
      }());

      return NativeServiceState(
        uid: mapValueOfType<String>(json, r'uid')!,
        unit: mapValueOfType<String>(json, r'unit')!,
        active: NativeServiceStateWord.fromJson(json[r'active'])!,
        enabled: NativeServiceStateWord.fromJson(json[r'enabled'])!,
      );
    }
    return null;
  }

  static List<NativeServiceState> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NativeServiceState>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NativeServiceState.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NativeServiceState> mapFromJson(dynamic json) {
    final map = <String, NativeServiceState>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NativeServiceState.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NativeServiceState-objects as value to a dart map
  static Map<String, List<NativeServiceState>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NativeServiceState>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NativeServiceState.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'unit',
    'active',
    'enabled',
  };
}
