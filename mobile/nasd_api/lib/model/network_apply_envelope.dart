//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NetworkApplyEnvelope {
  /// Returns a new [NetworkApplyEnvelope] instance.
  NetworkApplyEnvelope({
    this.intents = const [],
    required this.confirm,
  });

  List<NetworkIntentSpec> intents;

  bool confirm;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NetworkApplyEnvelope &&
    _deepEquality.equals(other.intents, intents) &&
    other.confirm == confirm;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (intents.hashCode) +
    (confirm.hashCode);

  @override
  String toString() => 'NetworkApplyEnvelope[intents=$intents, confirm=$confirm]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'intents'] = this.intents;
      json[r'confirm'] = this.confirm;
    return json;
  }

  /// Returns a new [NetworkApplyEnvelope] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NetworkApplyEnvelope? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'intents'), 'Required key "NetworkApplyEnvelope[intents]" is missing from JSON.');
        assert(json[r'intents'] != null, 'Required key "NetworkApplyEnvelope[intents]" has a null value in JSON.');
        assert(json.containsKey(r'confirm'), 'Required key "NetworkApplyEnvelope[confirm]" is missing from JSON.');
        assert(json[r'confirm'] != null, 'Required key "NetworkApplyEnvelope[confirm]" has a null value in JSON.');
        return true;
      }());

      return NetworkApplyEnvelope(
        intents: NetworkIntentSpec.listFromJson(json[r'intents']),
        confirm: mapValueOfType<bool>(json, r'confirm')!,
      );
    }
    return null;
  }

  static List<NetworkApplyEnvelope> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NetworkApplyEnvelope>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NetworkApplyEnvelope.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NetworkApplyEnvelope> mapFromJson(dynamic json) {
    final map = <String, NetworkApplyEnvelope>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NetworkApplyEnvelope.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NetworkApplyEnvelope-objects as value to a dart map
  static Map<String, List<NetworkApplyEnvelope>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NetworkApplyEnvelope>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NetworkApplyEnvelope.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'intents',
    'confirm',
  };
}
