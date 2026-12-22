//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AccountSensitiveReauthPasskeyOptionsRequest {
  /// Returns a new [AccountSensitiveReauthPasskeyOptionsRequest] instance.
  AccountSensitiveReauthPasskeyOptionsRequest({
    required this.operation,
    required this.target,
    required this.intent,
  });

  String operation;

  String target;

  Object intent;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AccountSensitiveReauthPasskeyOptionsRequest &&
    other.operation == operation &&
    other.target == target &&
    other.intent == intent;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (operation.hashCode) +
    (target.hashCode) +
    (intent.hashCode);

  @override
  String toString() => 'AccountSensitiveReauthPasskeyOptionsRequest[operation=$operation, target=$target, intent=$intent]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'operation'] = this.operation;
      json[r'target'] = this.target;
      json[r'intent'] = this.intent;
    return json;
  }

  /// Returns a new [AccountSensitiveReauthPasskeyOptionsRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AccountSensitiveReauthPasskeyOptionsRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'operation'), 'Required key "AccountSensitiveReauthPasskeyOptionsRequest[operation]" is missing from JSON.');
        assert(json[r'operation'] != null, 'Required key "AccountSensitiveReauthPasskeyOptionsRequest[operation]" has a null value in JSON.');
        assert(json.containsKey(r'target'), 'Required key "AccountSensitiveReauthPasskeyOptionsRequest[target]" is missing from JSON.');
        assert(json[r'target'] != null, 'Required key "AccountSensitiveReauthPasskeyOptionsRequest[target]" has a null value in JSON.');
        assert(json.containsKey(r'intent'), 'Required key "AccountSensitiveReauthPasskeyOptionsRequest[intent]" is missing from JSON.');
        assert(json[r'intent'] != null, 'Required key "AccountSensitiveReauthPasskeyOptionsRequest[intent]" has a null value in JSON.');
        return true;
      }());

      return AccountSensitiveReauthPasskeyOptionsRequest(
        operation: mapValueOfType<String>(json, r'operation')!,
        target: mapValueOfType<String>(json, r'target')!,
        intent: mapValueOfType<Object>(json, r'intent')!,
      );
    }
    return null;
  }

  static List<AccountSensitiveReauthPasskeyOptionsRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AccountSensitiveReauthPasskeyOptionsRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AccountSensitiveReauthPasskeyOptionsRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AccountSensitiveReauthPasskeyOptionsRequest> mapFromJson(dynamic json) {
    final map = <String, AccountSensitiveReauthPasskeyOptionsRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AccountSensitiveReauthPasskeyOptionsRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AccountSensitiveReauthPasskeyOptionsRequest-objects as value to a dart map
  static Map<String, List<AccountSensitiveReauthPasskeyOptionsRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AccountSensitiveReauthPasskeyOptionsRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AccountSensitiveReauthPasskeyOptionsRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'operation',
    'target',
    'intent',
  };
}
