//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class IdentityGroupMemberAddRequest {
  /// Returns a new [IdentityGroupMemberAddRequest] instance.
  IdentityGroupMemberAddRequest({
    required this.uid,
  });

  /// 成员主体 uid(必须 USER 型)
  String uid;

  @override
  bool operator ==(Object other) => identical(this, other) || other is IdentityGroupMemberAddRequest &&
    other.uid == uid;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode);

  @override
  String toString() => 'IdentityGroupMemberAddRequest[uid=$uid]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
    return json;
  }

  /// Returns a new [IdentityGroupMemberAddRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static IdentityGroupMemberAddRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "IdentityGroupMemberAddRequest[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "IdentityGroupMemberAddRequest[uid]" has a null value in JSON.');
        return true;
      }());

      return IdentityGroupMemberAddRequest(
        uid: mapValueOfType<String>(json, r'uid')!,
      );
    }
    return null;
  }

  static List<IdentityGroupMemberAddRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <IdentityGroupMemberAddRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = IdentityGroupMemberAddRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, IdentityGroupMemberAddRequest> mapFromJson(dynamic json) {
    final map = <String, IdentityGroupMemberAddRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = IdentityGroupMemberAddRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of IdentityGroupMemberAddRequest-objects as value to a dart map
  static Map<String, List<IdentityGroupMemberAddRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<IdentityGroupMemberAddRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = IdentityGroupMemberAddRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
  };
}
