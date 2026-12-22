//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class PasskeyRemove200Response {
  /// Returns a new [PasskeyRemove200Response] instance.
  PasskeyRemove200Response({
    this.removed,
    this.credentialEpoch,
  });

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? removed;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? credentialEpoch;

  @override
  bool operator ==(Object other) => identical(this, other) || other is PasskeyRemove200Response &&
    other.removed == removed &&
    other.credentialEpoch == credentialEpoch;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (removed == null ? 0 : removed!.hashCode) +
    (credentialEpoch == null ? 0 : credentialEpoch!.hashCode);

  @override
  String toString() => 'PasskeyRemove200Response[removed=$removed, credentialEpoch=$credentialEpoch]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
    if (this.removed != null) {
      json[r'removed'] = this.removed;
    } else {
      json[r'removed'] = null;
    }
    if (this.credentialEpoch != null) {
      json[r'credentialEpoch'] = this.credentialEpoch;
    } else {
      json[r'credentialEpoch'] = null;
    }
    return json;
  }

  /// Returns a new [PasskeyRemove200Response] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static PasskeyRemove200Response? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        return true;
      }());

      return PasskeyRemove200Response(
        removed: mapValueOfType<bool>(json, r'removed'),
        credentialEpoch: mapValueOfType<int>(json, r'credentialEpoch'),
      );
    }
    return null;
  }

  static List<PasskeyRemove200Response> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PasskeyRemove200Response>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PasskeyRemove200Response.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, PasskeyRemove200Response> mapFromJson(dynamic json) {
    final map = <String, PasskeyRemove200Response>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = PasskeyRemove200Response.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of PasskeyRemove200Response-objects as value to a dart map
  static Map<String, List<PasskeyRemove200Response>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<PasskeyRemove200Response>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = PasskeyRemove200Response.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
  };
}
