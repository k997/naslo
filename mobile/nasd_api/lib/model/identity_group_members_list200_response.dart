//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class IdentityGroupMembersList200Response {
  /// Returns a new [IdentityGroupMembersList200Response] instance.
  IdentityGroupMembersList200Response({
    this.members = const [],
  });

  List<GroupMemberView> members;

  @override
  bool operator ==(Object other) => identical(this, other) || other is IdentityGroupMembersList200Response &&
    _deepEquality.equals(other.members, members);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (members.hashCode);

  @override
  String toString() => 'IdentityGroupMembersList200Response[members=$members]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'members'] = this.members;
    return json;
  }

  /// Returns a new [IdentityGroupMembersList200Response] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static IdentityGroupMembersList200Response? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'members'), 'Required key "IdentityGroupMembersList200Response[members]" is missing from JSON.');
        assert(json[r'members'] != null, 'Required key "IdentityGroupMembersList200Response[members]" has a null value in JSON.');
        return true;
      }());

      return IdentityGroupMembersList200Response(
        members: GroupMemberView.listFromJson(json[r'members']),
      );
    }
    return null;
  }

  static List<IdentityGroupMembersList200Response> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <IdentityGroupMembersList200Response>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = IdentityGroupMembersList200Response.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, IdentityGroupMembersList200Response> mapFromJson(dynamic json) {
    final map = <String, IdentityGroupMembersList200Response>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = IdentityGroupMembersList200Response.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of IdentityGroupMembersList200Response-objects as value to a dart map
  static Map<String, List<IdentityGroupMembersList200Response>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<IdentityGroupMembersList200Response>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = IdentityGroupMembersList200Response.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'members',
  };
}
