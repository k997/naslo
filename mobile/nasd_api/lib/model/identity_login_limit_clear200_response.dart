//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class IdentityLoginLimitClear200Response {
  /// Returns a new [IdentityLoginLimitClear200Response] instance.
  IdentityLoginLimitClear200Response({
    required this.cleared,
  });

  int cleared;

  @override
  bool operator ==(Object other) => identical(this, other) || other is IdentityLoginLimitClear200Response &&
    other.cleared == cleared;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (cleared.hashCode);

  @override
  String toString() => 'IdentityLoginLimitClear200Response[cleared=$cleared]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'cleared'] = this.cleared;
    return json;
  }

  /// Returns a new [IdentityLoginLimitClear200Response] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static IdentityLoginLimitClear200Response? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'cleared'), 'Required key "IdentityLoginLimitClear200Response[cleared]" is missing from JSON.');
        assert(json[r'cleared'] != null, 'Required key "IdentityLoginLimitClear200Response[cleared]" has a null value in JSON.');
        return true;
      }());

      return IdentityLoginLimitClear200Response(
        cleared: mapValueOfType<int>(json, r'cleared')!,
      );
    }
    return null;
  }

  static List<IdentityLoginLimitClear200Response> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <IdentityLoginLimitClear200Response>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = IdentityLoginLimitClear200Response.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, IdentityLoginLimitClear200Response> mapFromJson(dynamic json) {
    final map = <String, IdentityLoginLimitClear200Response>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = IdentityLoginLimitClear200Response.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of IdentityLoginLimitClear200Response-objects as value to a dart map
  static Map<String, List<IdentityLoginLimitClear200Response>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<IdentityLoginLimitClear200Response>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = IdentityLoginLimitClear200Response.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'cleared',
  };
}
