//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AccountSensitiveReauth200Response {
  /// Returns a new [AccountSensitiveReauth200Response] instance.
  AccountSensitiveReauth200Response({
    required this.ticket,
    required this.expiresAt,
  });

  String ticket;

  DateTime expiresAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AccountSensitiveReauth200Response &&
    other.ticket == ticket &&
    other.expiresAt == expiresAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (ticket.hashCode) +
    (expiresAt.hashCode);

  @override
  String toString() => 'AccountSensitiveReauth200Response[ticket=$ticket, expiresAt=$expiresAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'ticket'] = this.ticket;
      json[r'expiresAt'] = this.expiresAt.toUtc().toIso8601String();
    return json;
  }

  /// Returns a new [AccountSensitiveReauth200Response] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AccountSensitiveReauth200Response? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'ticket'), 'Required key "AccountSensitiveReauth200Response[ticket]" is missing from JSON.');
        assert(json[r'ticket'] != null, 'Required key "AccountSensitiveReauth200Response[ticket]" has a null value in JSON.');
        assert(json.containsKey(r'expiresAt'), 'Required key "AccountSensitiveReauth200Response[expiresAt]" is missing from JSON.');
        assert(json[r'expiresAt'] != null, 'Required key "AccountSensitiveReauth200Response[expiresAt]" has a null value in JSON.');
        return true;
      }());

      return AccountSensitiveReauth200Response(
        ticket: mapValueOfType<String>(json, r'ticket')!,
        expiresAt: mapDateTime(json, r'expiresAt', r'')!,
      );
    }
    return null;
  }

  static List<AccountSensitiveReauth200Response> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AccountSensitiveReauth200Response>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AccountSensitiveReauth200Response.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AccountSensitiveReauth200Response> mapFromJson(dynamic json) {
    final map = <String, AccountSensitiveReauth200Response>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AccountSensitiveReauth200Response.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AccountSensitiveReauth200Response-objects as value to a dart map
  static Map<String, List<AccountSensitiveReauth200Response>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AccountSensitiveReauth200Response>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AccountSensitiveReauth200Response.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'ticket',
    'expiresAt',
  };
}
