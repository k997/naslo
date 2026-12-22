//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class RootsList200Response {
  /// Returns a new [RootsList200Response] instance.
  RootsList200Response({
    this.roots = const [],
  });

  List<RootView> roots;

  @override
  bool operator ==(Object other) => identical(this, other) || other is RootsList200Response &&
    _deepEquality.equals(other.roots, roots);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (roots.hashCode);

  @override
  String toString() => 'RootsList200Response[roots=$roots]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'roots'] = this.roots;
    return json;
  }

  /// Returns a new [RootsList200Response] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static RootsList200Response? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'roots'), 'Required key "RootsList200Response[roots]" is missing from JSON.');
        assert(json[r'roots'] != null, 'Required key "RootsList200Response[roots]" has a null value in JSON.');
        return true;
      }());

      return RootsList200Response(
        roots: RootView.listFromJson(json[r'roots']),
      );
    }
    return null;
  }

  static List<RootsList200Response> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <RootsList200Response>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = RootsList200Response.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, RootsList200Response> mapFromJson(dynamic json) {
    final map = <String, RootsList200Response>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = RootsList200Response.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of RootsList200Response-objects as value to a dart map
  static Map<String, List<RootsList200Response>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<RootsList200Response>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = RootsList200Response.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'roots',
  };
}
