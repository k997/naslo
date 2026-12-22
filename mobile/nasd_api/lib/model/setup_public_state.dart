//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SetupPublicState {
  /// Returns a new [SetupPublicState] instance.
  SetupPublicState({
    required this.initialized,
  });

  bool initialized;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SetupPublicState &&
    other.initialized == initialized;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (initialized.hashCode);

  @override
  String toString() => 'SetupPublicState[initialized=$initialized]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'initialized'] = this.initialized;
    return json;
  }

  /// Returns a new [SetupPublicState] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SetupPublicState? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'initialized'), 'Required key "SetupPublicState[initialized]" is missing from JSON.');
        assert(json[r'initialized'] != null, 'Required key "SetupPublicState[initialized]" has a null value in JSON.');
        return true;
      }());

      return SetupPublicState(
        initialized: mapValueOfType<bool>(json, r'initialized')!,
      );
    }
    return null;
  }

  static List<SetupPublicState> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SetupPublicState>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SetupPublicState.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SetupPublicState> mapFromJson(dynamic json) {
    final map = <String, SetupPublicState>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SetupPublicState.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SetupPublicState-objects as value to a dart map
  static Map<String, List<SetupPublicState>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SetupPublicState>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SetupPublicState.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'initialized',
  };
}
