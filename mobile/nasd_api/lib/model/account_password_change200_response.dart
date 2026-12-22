//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AccountPasswordChange200Response {
  /// Returns a new [AccountPasswordChange200Response] instance.
  AccountPasswordChange200Response({
    required this.credentialEpoch,
    required this.reloginRequired,
  });

  int credentialEpoch;

  bool reloginRequired;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AccountPasswordChange200Response &&
    other.credentialEpoch == credentialEpoch &&
    other.reloginRequired == reloginRequired;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (credentialEpoch.hashCode) +
    (reloginRequired.hashCode);

  @override
  String toString() => 'AccountPasswordChange200Response[credentialEpoch=$credentialEpoch, reloginRequired=$reloginRequired]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'credentialEpoch'] = this.credentialEpoch;
      json[r'reloginRequired'] = this.reloginRequired;
    return json;
  }

  /// Returns a new [AccountPasswordChange200Response] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AccountPasswordChange200Response? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'credentialEpoch'), 'Required key "AccountPasswordChange200Response[credentialEpoch]" is missing from JSON.');
        assert(json[r'credentialEpoch'] != null, 'Required key "AccountPasswordChange200Response[credentialEpoch]" has a null value in JSON.');
        assert(json.containsKey(r'reloginRequired'), 'Required key "AccountPasswordChange200Response[reloginRequired]" is missing from JSON.');
        assert(json[r'reloginRequired'] != null, 'Required key "AccountPasswordChange200Response[reloginRequired]" has a null value in JSON.');
        return true;
      }());

      return AccountPasswordChange200Response(
        credentialEpoch: mapValueOfType<int>(json, r'credentialEpoch')!,
        reloginRequired: mapValueOfType<bool>(json, r'reloginRequired')!,
      );
    }
    return null;
  }

  static List<AccountPasswordChange200Response> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AccountPasswordChange200Response>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AccountPasswordChange200Response.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AccountPasswordChange200Response> mapFromJson(dynamic json) {
    final map = <String, AccountPasswordChange200Response>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AccountPasswordChange200Response.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AccountPasswordChange200Response-objects as value to a dart map
  static Map<String, List<AccountPasswordChange200Response>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AccountPasswordChange200Response>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AccountPasswordChange200Response.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'credentialEpoch',
    'reloginRequired',
  };
}
