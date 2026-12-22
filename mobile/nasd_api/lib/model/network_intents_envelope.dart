//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NetworkIntentsEnvelope {
  /// Returns a new [NetworkIntentsEnvelope] instance.
  NetworkIntentsEnvelope({
    this.intents = const [],
  });

  List<NetworkIntentSpec> intents;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NetworkIntentsEnvelope &&
    _deepEquality.equals(other.intents, intents);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (intents.hashCode);

  @override
  String toString() => 'NetworkIntentsEnvelope[intents=$intents]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'intents'] = this.intents;
    return json;
  }

  /// Returns a new [NetworkIntentsEnvelope] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NetworkIntentsEnvelope? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'intents'), 'Required key "NetworkIntentsEnvelope[intents]" is missing from JSON.');
        assert(json[r'intents'] != null, 'Required key "NetworkIntentsEnvelope[intents]" has a null value in JSON.');
        return true;
      }());

      return NetworkIntentsEnvelope(
        intents: NetworkIntentSpec.listFromJson(json[r'intents']),
      );
    }
    return null;
  }

  static List<NetworkIntentsEnvelope> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NetworkIntentsEnvelope>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NetworkIntentsEnvelope.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NetworkIntentsEnvelope> mapFromJson(dynamic json) {
    final map = <String, NetworkIntentsEnvelope>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NetworkIntentsEnvelope.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NetworkIntentsEnvelope-objects as value to a dart map
  static Map<String, List<NetworkIntentsEnvelope>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NetworkIntentsEnvelope>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NetworkIntentsEnvelope.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'intents',
  };
}
