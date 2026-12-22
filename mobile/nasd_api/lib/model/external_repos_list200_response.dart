//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ExternalReposList200Response {
  /// Returns a new [ExternalReposList200Response] instance.
  ExternalReposList200Response({
    this.repos = const [],
  });

  List<ExternalRepoView> repos;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ExternalReposList200Response &&
    _deepEquality.equals(other.repos, repos);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (repos.hashCode);

  @override
  String toString() => 'ExternalReposList200Response[repos=$repos]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'repos'] = this.repos;
    return json;
  }

  /// Returns a new [ExternalReposList200Response] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ExternalReposList200Response? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'repos'), 'Required key "ExternalReposList200Response[repos]" is missing from JSON.');
        assert(json[r'repos'] != null, 'Required key "ExternalReposList200Response[repos]" has a null value in JSON.');
        return true;
      }());

      return ExternalReposList200Response(
        repos: ExternalRepoView.listFromJson(json[r'repos']),
      );
    }
    return null;
  }

  static List<ExternalReposList200Response> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ExternalReposList200Response>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ExternalReposList200Response.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ExternalReposList200Response> mapFromJson(dynamic json) {
    final map = <String, ExternalReposList200Response>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ExternalReposList200Response.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ExternalReposList200Response-objects as value to a dart map
  static Map<String, List<ExternalReposList200Response>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ExternalReposList200Response>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ExternalReposList200Response.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'repos',
  };
}
