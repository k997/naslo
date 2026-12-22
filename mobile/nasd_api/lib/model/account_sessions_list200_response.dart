//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AccountSessionsList200Response {
  /// Returns a new [AccountSessionsList200Response] instance.
  AccountSessionsList200Response({
    this.sessions = const [],
  });

  List<AccountSession> sessions;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AccountSessionsList200Response &&
    _deepEquality.equals(other.sessions, sessions);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (sessions.hashCode);

  @override
  String toString() => 'AccountSessionsList200Response[sessions=$sessions]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'sessions'] = this.sessions;
    return json;
  }

  /// Returns a new [AccountSessionsList200Response] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AccountSessionsList200Response? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'sessions'), 'Required key "AccountSessionsList200Response[sessions]" is missing from JSON.');
        assert(json[r'sessions'] != null, 'Required key "AccountSessionsList200Response[sessions]" has a null value in JSON.');
        return true;
      }());

      return AccountSessionsList200Response(
        sessions: AccountSession.listFromJson(json[r'sessions']),
      );
    }
    return null;
  }

  static List<AccountSessionsList200Response> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AccountSessionsList200Response>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AccountSessionsList200Response.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AccountSessionsList200Response> mapFromJson(dynamic json) {
    final map = <String, AccountSessionsList200Response>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AccountSessionsList200Response.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AccountSessionsList200Response-objects as value to a dart map
  static Map<String, List<AccountSessionsList200Response>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AccountSessionsList200Response>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AccountSessionsList200Response.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'sessions',
  };
}
