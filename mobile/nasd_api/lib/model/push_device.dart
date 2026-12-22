//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class PushDevice {
  /// Returns a new [PushDevice] instance.
  PushDevice({
    required this.id,
    required this.principal,
    required this.token,
    required this.label,
    required this.createdAt,
    required this.updatedAt,
  });

  String id;

  String principal;

  /// 完整回显(设备标识非凭据,§11.3)
  String token;

  String label;

  String createdAt;

  String updatedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is PushDevice &&
    other.id == id &&
    other.principal == principal &&
    other.token == token &&
    other.label == label &&
    other.createdAt == createdAt &&
    other.updatedAt == updatedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (id.hashCode) +
    (principal.hashCode) +
    (token.hashCode) +
    (label.hashCode) +
    (createdAt.hashCode) +
    (updatedAt.hashCode);

  @override
  String toString() => 'PushDevice[id=$id, principal=$principal, token=$token, label=$label, createdAt=$createdAt, updatedAt=$updatedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'id'] = this.id;
      json[r'principal'] = this.principal;
      json[r'token'] = this.token;
      json[r'label'] = this.label;
      json[r'createdAt'] = this.createdAt;
      json[r'updatedAt'] = this.updatedAt;
    return json;
  }

  /// Returns a new [PushDevice] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static PushDevice? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'id'), 'Required key "PushDevice[id]" is missing from JSON.');
        assert(json[r'id'] != null, 'Required key "PushDevice[id]" has a null value in JSON.');
        assert(json.containsKey(r'principal'), 'Required key "PushDevice[principal]" is missing from JSON.');
        assert(json[r'principal'] != null, 'Required key "PushDevice[principal]" has a null value in JSON.');
        assert(json.containsKey(r'token'), 'Required key "PushDevice[token]" is missing from JSON.');
        assert(json[r'token'] != null, 'Required key "PushDevice[token]" has a null value in JSON.');
        assert(json.containsKey(r'label'), 'Required key "PushDevice[label]" is missing from JSON.');
        assert(json[r'label'] != null, 'Required key "PushDevice[label]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "PushDevice[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "PushDevice[createdAt]" has a null value in JSON.');
        assert(json.containsKey(r'updatedAt'), 'Required key "PushDevice[updatedAt]" is missing from JSON.');
        assert(json[r'updatedAt'] != null, 'Required key "PushDevice[updatedAt]" has a null value in JSON.');
        return true;
      }());

      return PushDevice(
        id: mapValueOfType<String>(json, r'id')!,
        principal: mapValueOfType<String>(json, r'principal')!,
        token: mapValueOfType<String>(json, r'token')!,
        label: mapValueOfType<String>(json, r'label')!,
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
        updatedAt: mapValueOfType<String>(json, r'updatedAt')!,
      );
    }
    return null;
  }

  static List<PushDevice> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PushDevice>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PushDevice.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, PushDevice> mapFromJson(dynamic json) {
    final map = <String, PushDevice>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = PushDevice.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of PushDevice-objects as value to a dart map
  static Map<String, List<PushDevice>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<PushDevice>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = PushDevice.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'id',
    'principal',
    'token',
    'label',
    'createdAt',
    'updatedAt',
  };
}
