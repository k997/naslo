//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageGrantDelete200Response {
  /// Returns a new [StorageGrantDelete200Response] instance.
  StorageGrantDelete200Response({
    this.spaceUid,
    this.subject,
  });

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? spaceUid;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? subject;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageGrantDelete200Response &&
    other.spaceUid == spaceUid &&
    other.subject == subject;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (spaceUid == null ? 0 : spaceUid!.hashCode) +
    (subject == null ? 0 : subject!.hashCode);

  @override
  String toString() => 'StorageGrantDelete200Response[spaceUid=$spaceUid, subject=$subject]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
    if (this.spaceUid != null) {
      json[r'spaceUid'] = this.spaceUid;
    } else {
      json[r'spaceUid'] = null;
    }
    if (this.subject != null) {
      json[r'subject'] = this.subject;
    } else {
      json[r'subject'] = null;
    }
    return json;
  }

  /// Returns a new [StorageGrantDelete200Response] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageGrantDelete200Response? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        return true;
      }());

      return StorageGrantDelete200Response(
        spaceUid: mapValueOfType<String>(json, r'spaceUid'),
        subject: mapValueOfType<String>(json, r'subject'),
      );
    }
    return null;
  }

  static List<StorageGrantDelete200Response> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageGrantDelete200Response>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageGrantDelete200Response.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageGrantDelete200Response> mapFromJson(dynamic json) {
    final map = <String, StorageGrantDelete200Response>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageGrantDelete200Response.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageGrantDelete200Response-objects as value to a dart map
  static Map<String, List<StorageGrantDelete200Response>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageGrantDelete200Response>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageGrantDelete200Response.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
  };
}
