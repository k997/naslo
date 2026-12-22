//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class TrashPolicyRequest {
  /// Returns a new [TrashPolicyRequest] instance.
  TrashPolicyRequest({
    required this.spaceUid,
    this.anchorRel,
  });

  String spaceUid;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? anchorRel;

  @override
  bool operator ==(Object other) => identical(this, other) || other is TrashPolicyRequest &&
    other.spaceUid == spaceUid &&
    other.anchorRel == anchorRel;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (spaceUid.hashCode) +
    (anchorRel == null ? 0 : anchorRel!.hashCode);

  @override
  String toString() => 'TrashPolicyRequest[spaceUid=$spaceUid, anchorRel=$anchorRel]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'spaceUid'] = this.spaceUid;
    if (this.anchorRel != null) {
      json[r'anchorRel'] = this.anchorRel;
    } else {
      json[r'anchorRel'] = null;
    }
    return json;
  }

  /// Returns a new [TrashPolicyRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static TrashPolicyRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'spaceUid'), 'Required key "TrashPolicyRequest[spaceUid]" is missing from JSON.');
        assert(json[r'spaceUid'] != null, 'Required key "TrashPolicyRequest[spaceUid]" has a null value in JSON.');
        return true;
      }());

      return TrashPolicyRequest(
        spaceUid: mapValueOfType<String>(json, r'spaceUid')!,
        anchorRel: mapValueOfType<String>(json, r'anchorRel'),
      );
    }
    return null;
  }

  static List<TrashPolicyRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <TrashPolicyRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = TrashPolicyRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, TrashPolicyRequest> mapFromJson(dynamic json) {
    final map = <String, TrashPolicyRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = TrashPolicyRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of TrashPolicyRequest-objects as value to a dart map
  static Map<String, List<TrashPolicyRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<TrashPolicyRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = TrashPolicyRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'spaceUid',
  };
}
