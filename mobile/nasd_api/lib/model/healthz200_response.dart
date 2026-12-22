//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class Healthz200Response {
  /// Returns a new [Healthz200Response] instance.
  Healthz200Response({
    required this.status,
  });

  String status;

  @override
  bool operator ==(Object other) => identical(this, other) || other is Healthz200Response &&
    other.status == status;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (status.hashCode);

  @override
  String toString() => 'Healthz200Response[status=$status]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'status'] = this.status;
    return json;
  }

  /// Returns a new [Healthz200Response] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static Healthz200Response? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'status'), 'Required key "Healthz200Response[status]" is missing from JSON.');
        assert(json[r'status'] != null, 'Required key "Healthz200Response[status]" has a null value in JSON.');
        return true;
      }());

      return Healthz200Response(
        status: mapValueOfType<String>(json, r'status')!,
      );
    }
    return null;
  }

  static List<Healthz200Response> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <Healthz200Response>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = Healthz200Response.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, Healthz200Response> mapFromJson(dynamic json) {
    final map = <String, Healthz200Response>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = Healthz200Response.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of Healthz200Response-objects as value to a dart map
  static Map<String, List<Healthz200Response>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<Healthz200Response>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = Healthz200Response.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'status',
  };
}
