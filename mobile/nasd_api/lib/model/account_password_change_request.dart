//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AccountPasswordChangeRequest {
  /// Returns a new [AccountPasswordChangeRequest] instance.
  AccountPasswordChangeRequest({
    required this.currentPassword,
    required this.newPassword,
  });

  /// 当前口令;不记录、不持久化
  String currentPassword;

  /// 新口令;走域口令策略(≥12 字符
  String newPassword;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AccountPasswordChangeRequest &&
    other.currentPassword == currentPassword &&
    other.newPassword == newPassword;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (currentPassword.hashCode) +
    (newPassword.hashCode);

  @override
  String toString() => 'AccountPasswordChangeRequest[currentPassword=$currentPassword, newPassword=$newPassword]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'currentPassword'] = this.currentPassword;
      json[r'newPassword'] = this.newPassword;
    return json;
  }

  /// Returns a new [AccountPasswordChangeRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AccountPasswordChangeRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'currentPassword'), 'Required key "AccountPasswordChangeRequest[currentPassword]" is missing from JSON.');
        assert(json[r'currentPassword'] != null, 'Required key "AccountPasswordChangeRequest[currentPassword]" has a null value in JSON.');
        assert(json.containsKey(r'newPassword'), 'Required key "AccountPasswordChangeRequest[newPassword]" is missing from JSON.');
        assert(json[r'newPassword'] != null, 'Required key "AccountPasswordChangeRequest[newPassword]" has a null value in JSON.');
        return true;
      }());

      return AccountPasswordChangeRequest(
        currentPassword: mapValueOfType<String>(json, r'currentPassword')!,
        newPassword: mapValueOfType<String>(json, r'newPassword')!,
      );
    }
    return null;
  }

  static List<AccountPasswordChangeRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AccountPasswordChangeRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AccountPasswordChangeRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AccountPasswordChangeRequest> mapFromJson(dynamic json) {
    final map = <String, AccountPasswordChangeRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AccountPasswordChangeRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AccountPasswordChangeRequest-objects as value to a dart map
  static Map<String, List<AccountPasswordChangeRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AccountPasswordChangeRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AccountPasswordChangeRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'currentPassword',
    'newPassword',
  };
}
