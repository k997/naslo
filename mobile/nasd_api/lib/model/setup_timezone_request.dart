//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SetupTimezoneRequest {
  /// Returns a new [SetupTimezoneRequest] instance.
  SetupTimezoneRequest({
    this.timezone,
    this.skip,
  });

  /// IANA 标识
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? timezone;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? skip;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SetupTimezoneRequest &&
    other.timezone == timezone &&
    other.skip == skip;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (timezone == null ? 0 : timezone!.hashCode) +
    (skip == null ? 0 : skip!.hashCode);

  @override
  String toString() => 'SetupTimezoneRequest[timezone=$timezone, skip=$skip]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
    if (this.timezone != null) {
      json[r'timezone'] = this.timezone;
    } else {
      json[r'timezone'] = null;
    }
    if (this.skip != null) {
      json[r'skip'] = this.skip;
    } else {
      json[r'skip'] = null;
    }
    return json;
  }

  /// Returns a new [SetupTimezoneRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SetupTimezoneRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        return true;
      }());

      return SetupTimezoneRequest(
        timezone: mapValueOfType<String>(json, r'timezone'),
        skip: mapValueOfType<bool>(json, r'skip'),
      );
    }
    return null;
  }

  static List<SetupTimezoneRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SetupTimezoneRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SetupTimezoneRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SetupTimezoneRequest> mapFromJson(dynamic json) {
    final map = <String, SetupTimezoneRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SetupTimezoneRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SetupTimezoneRequest-objects as value to a dart map
  static Map<String, List<SetupTimezoneRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SetupTimezoneRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SetupTimezoneRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
  };
}
