//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SetupStorageSpaceRequest {
  /// Returns a new [SetupStorageSpaceRequest] instance.
  SetupStorageSpaceRequest({
    this.skip,
    this.spaceUid,
  });

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? skip;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? spaceUid;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SetupStorageSpaceRequest &&
    other.skip == skip &&
    other.spaceUid == spaceUid;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (skip == null ? 0 : skip!.hashCode) +
    (spaceUid == null ? 0 : spaceUid!.hashCode);

  @override
  String toString() => 'SetupStorageSpaceRequest[skip=$skip, spaceUid=$spaceUid]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
    if (this.skip != null) {
      json[r'skip'] = this.skip;
    } else {
      json[r'skip'] = null;
    }
    if (this.spaceUid != null) {
      json[r'spaceUid'] = this.spaceUid;
    } else {
      json[r'spaceUid'] = null;
    }
    return json;
  }

  /// Returns a new [SetupStorageSpaceRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SetupStorageSpaceRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        return true;
      }());

      return SetupStorageSpaceRequest(
        skip: mapValueOfType<bool>(json, r'skip'),
        spaceUid: mapValueOfType<String>(json, r'spaceUid'),
      );
    }
    return null;
  }

  static List<SetupStorageSpaceRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SetupStorageSpaceRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SetupStorageSpaceRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SetupStorageSpaceRequest> mapFromJson(dynamic json) {
    final map = <String, SetupStorageSpaceRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SetupStorageSpaceRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SetupStorageSpaceRequest-objects as value to a dart map
  static Map<String, List<SetupStorageSpaceRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SetupStorageSpaceRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SetupStorageSpaceRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
  };
}
