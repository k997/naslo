//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AccountSensitiveReauthPasskeyVerifyRequest {
  /// Returns a new [AccountSensitiveReauthPasskeyVerifyRequest] instance.
  AccountSensitiveReauthPasskeyVerifyRequest({
    required this.attemptId,
    this.credential = const {},
    this.totp,
  });

  String attemptId;

  Map<String, Object> credential;

  /// 保留当前第二因素策略
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? totp;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AccountSensitiveReauthPasskeyVerifyRequest &&
    other.attemptId == attemptId &&
    _deepEquality.equals(other.credential, credential) &&
    other.totp == totp;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (attemptId.hashCode) +
    (credential.hashCode) +
    (totp == null ? 0 : totp!.hashCode);

  @override
  String toString() => 'AccountSensitiveReauthPasskeyVerifyRequest[attemptId=$attemptId, credential=$credential, totp=$totp]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'attemptId'] = this.attemptId;
      json[r'credential'] = this.credential;
    if (this.totp != null) {
      json[r'totp'] = this.totp;
    } else {
      json[r'totp'] = null;
    }
    return json;
  }

  /// Returns a new [AccountSensitiveReauthPasskeyVerifyRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AccountSensitiveReauthPasskeyVerifyRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'attemptId'), 'Required key "AccountSensitiveReauthPasskeyVerifyRequest[attemptId]" is missing from JSON.');
        assert(json[r'attemptId'] != null, 'Required key "AccountSensitiveReauthPasskeyVerifyRequest[attemptId]" has a null value in JSON.');
        assert(json.containsKey(r'credential'), 'Required key "AccountSensitiveReauthPasskeyVerifyRequest[credential]" is missing from JSON.');
        assert(json[r'credential'] != null, 'Required key "AccountSensitiveReauthPasskeyVerifyRequest[credential]" has a null value in JSON.');
        return true;
      }());

      return AccountSensitiveReauthPasskeyVerifyRequest(
        attemptId: mapValueOfType<String>(json, r'attemptId')!,
        credential: mapCastOfType<String, Object>(json, r'credential')!,
        totp: mapValueOfType<String>(json, r'totp'),
      );
    }
    return null;
  }

  static List<AccountSensitiveReauthPasskeyVerifyRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AccountSensitiveReauthPasskeyVerifyRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AccountSensitiveReauthPasskeyVerifyRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AccountSensitiveReauthPasskeyVerifyRequest> mapFromJson(dynamic json) {
    final map = <String, AccountSensitiveReauthPasskeyVerifyRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AccountSensitiveReauthPasskeyVerifyRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AccountSensitiveReauthPasskeyVerifyRequest-objects as value to a dart map
  static Map<String, List<AccountSensitiveReauthPasskeyVerifyRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AccountSensitiveReauthPasskeyVerifyRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AccountSensitiveReauthPasskeyVerifyRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'attemptId',
    'credential',
  };
}
