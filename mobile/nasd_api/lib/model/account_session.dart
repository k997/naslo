//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AccountSession {
  /// Returns a new [AccountSession] instance.
  AccountSession({
    required this.id,
    required this.current,
    required this.issuedAt,
    required this.idleExpiresAt,
    required this.absoluteExpiresAt,
  });

  /// token 哈希 12 hex 前缀(完整哈希不出面)
  String id;

  bool current;

  String issuedAt;

  String idleExpiresAt;

  String absoluteExpiresAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AccountSession &&
    other.id == id &&
    other.current == current &&
    other.issuedAt == issuedAt &&
    other.idleExpiresAt == idleExpiresAt &&
    other.absoluteExpiresAt == absoluteExpiresAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (id.hashCode) +
    (current.hashCode) +
    (issuedAt.hashCode) +
    (idleExpiresAt.hashCode) +
    (absoluteExpiresAt.hashCode);

  @override
  String toString() => 'AccountSession[id=$id, current=$current, issuedAt=$issuedAt, idleExpiresAt=$idleExpiresAt, absoluteExpiresAt=$absoluteExpiresAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'id'] = this.id;
      json[r'current'] = this.current;
      json[r'issuedAt'] = this.issuedAt;
      json[r'idleExpiresAt'] = this.idleExpiresAt;
      json[r'absoluteExpiresAt'] = this.absoluteExpiresAt;
    return json;
  }

  /// Returns a new [AccountSession] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AccountSession? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'id'), 'Required key "AccountSession[id]" is missing from JSON.');
        assert(json[r'id'] != null, 'Required key "AccountSession[id]" has a null value in JSON.');
        assert(json.containsKey(r'current'), 'Required key "AccountSession[current]" is missing from JSON.');
        assert(json[r'current'] != null, 'Required key "AccountSession[current]" has a null value in JSON.');
        assert(json.containsKey(r'issuedAt'), 'Required key "AccountSession[issuedAt]" is missing from JSON.');
        assert(json[r'issuedAt'] != null, 'Required key "AccountSession[issuedAt]" has a null value in JSON.');
        assert(json.containsKey(r'idleExpiresAt'), 'Required key "AccountSession[idleExpiresAt]" is missing from JSON.');
        assert(json[r'idleExpiresAt'] != null, 'Required key "AccountSession[idleExpiresAt]" has a null value in JSON.');
        assert(json.containsKey(r'absoluteExpiresAt'), 'Required key "AccountSession[absoluteExpiresAt]" is missing from JSON.');
        assert(json[r'absoluteExpiresAt'] != null, 'Required key "AccountSession[absoluteExpiresAt]" has a null value in JSON.');
        return true;
      }());

      return AccountSession(
        id: mapValueOfType<String>(json, r'id')!,
        current: mapValueOfType<bool>(json, r'current')!,
        issuedAt: mapValueOfType<String>(json, r'issuedAt')!,
        idleExpiresAt: mapValueOfType<String>(json, r'idleExpiresAt')!,
        absoluteExpiresAt: mapValueOfType<String>(json, r'absoluteExpiresAt')!,
      );
    }
    return null;
  }

  static List<AccountSession> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AccountSession>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AccountSession.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AccountSession> mapFromJson(dynamic json) {
    final map = <String, AccountSession>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AccountSession.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AccountSession-objects as value to a dart map
  static Map<String, List<AccountSession>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AccountSession>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AccountSession.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'id',
    'current',
    'issuedAt',
    'idleExpiresAt',
    'absoluteExpiresAt',
  };
}
