//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class PasskeyList200Response {
  /// Returns a new [PasskeyList200Response] instance.
  PasskeyList200Response({
    this.passkeys = const [],
  });

  List<PasskeyList200ResponsePasskeysInner> passkeys;

  @override
  bool operator ==(Object other) => identical(this, other) || other is PasskeyList200Response &&
    _deepEquality.equals(other.passkeys, passkeys);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (passkeys.hashCode);

  @override
  String toString() => 'PasskeyList200Response[passkeys=$passkeys]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'passkeys'] = this.passkeys;
    return json;
  }

  /// Returns a new [PasskeyList200Response] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static PasskeyList200Response? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        return true;
      }());

      return PasskeyList200Response(
        passkeys: PasskeyList200ResponsePasskeysInner.listFromJson(json[r'passkeys']),
      );
    }
    return null;
  }

  static List<PasskeyList200Response> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PasskeyList200Response>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PasskeyList200Response.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, PasskeyList200Response> mapFromJson(dynamic json) {
    final map = <String, PasskeyList200Response>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = PasskeyList200Response.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of PasskeyList200Response-objects as value to a dart map
  static Map<String, List<PasskeyList200Response>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<PasskeyList200Response>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = PasskeyList200Response.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
  };
}
