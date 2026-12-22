//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SetupComplete200Response {
  /// Returns a new [SetupComplete200Response] instance.
  SetupComplete200Response({
    required this.state,
    this.defaultApplied = const [],
  });

  SetupState state;

  List<String> defaultApplied;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SetupComplete200Response &&
    other.state == state &&
    _deepEquality.equals(other.defaultApplied, defaultApplied);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (state.hashCode) +
    (defaultApplied.hashCode);

  @override
  String toString() => 'SetupComplete200Response[state=$state, defaultApplied=$defaultApplied]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'state'] = this.state;
      json[r'defaultApplied'] = this.defaultApplied;
    return json;
  }

  /// Returns a new [SetupComplete200Response] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SetupComplete200Response? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'state'), 'Required key "SetupComplete200Response[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "SetupComplete200Response[state]" has a null value in JSON.');
        assert(json.containsKey(r'defaultApplied'), 'Required key "SetupComplete200Response[defaultApplied]" is missing from JSON.');
        assert(json[r'defaultApplied'] != null, 'Required key "SetupComplete200Response[defaultApplied]" has a null value in JSON.');
        return true;
      }());

      return SetupComplete200Response(
        state: SetupState.fromJson(json[r'state'])!,
        defaultApplied: json[r'defaultApplied'] is Iterable
            ? (json[r'defaultApplied'] as Iterable).cast<String>().toList(growable: false)
            : const [],
      );
    }
    return null;
  }

  static List<SetupComplete200Response> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SetupComplete200Response>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SetupComplete200Response.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SetupComplete200Response> mapFromJson(dynamic json) {
    final map = <String, SetupComplete200Response>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SetupComplete200Response.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SetupComplete200Response-objects as value to a dart map
  static Map<String, List<SetupComplete200Response>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SetupComplete200Response>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SetupComplete200Response.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'state',
    'defaultApplied',
  };
}
