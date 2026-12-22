//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AccountSensitiveReauthPasskeyOptions200ResponseOptions {
  /// Returns a new [AccountSensitiveReauthPasskeyOptions200ResponseOptions] instance.
  AccountSensitiveReauthPasskeyOptions200ResponseOptions({
    this.publicKey = const {},
  });

  Map<String, Object?> publicKey;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AccountSensitiveReauthPasskeyOptions200ResponseOptions &&
    _deepEquality.equals(other.publicKey, publicKey);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (publicKey.hashCode);

  @override
  String toString() => 'AccountSensitiveReauthPasskeyOptions200ResponseOptions[publicKey=$publicKey]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'publicKey'] = this.publicKey;
    return json;
  }

  /// Returns a new [AccountSensitiveReauthPasskeyOptions200ResponseOptions] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AccountSensitiveReauthPasskeyOptions200ResponseOptions? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'publicKey'), 'Required key "AccountSensitiveReauthPasskeyOptions200ResponseOptions[publicKey]" is missing from JSON.');
        assert(json[r'publicKey'] != null, 'Required key "AccountSensitiveReauthPasskeyOptions200ResponseOptions[publicKey]" has a null value in JSON.');
        return true;
      }());

      return AccountSensitiveReauthPasskeyOptions200ResponseOptions(
        publicKey: mapCastOfType<String, Object>(json, r'publicKey')!,
      );
    }
    return null;
  }

  static List<AccountSensitiveReauthPasskeyOptions200ResponseOptions> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AccountSensitiveReauthPasskeyOptions200ResponseOptions>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AccountSensitiveReauthPasskeyOptions200ResponseOptions.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AccountSensitiveReauthPasskeyOptions200ResponseOptions> mapFromJson(dynamic json) {
    final map = <String, AccountSensitiveReauthPasskeyOptions200ResponseOptions>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AccountSensitiveReauthPasskeyOptions200ResponseOptions.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AccountSensitiveReauthPasskeyOptions200ResponseOptions-objects as value to a dart map
  static Map<String, List<AccountSensitiveReauthPasskeyOptions200ResponseOptions>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AccountSensitiveReauthPasskeyOptions200ResponseOptions>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AccountSensitiveReauthPasskeyOptions200ResponseOptions.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'publicKey',
  };
}
