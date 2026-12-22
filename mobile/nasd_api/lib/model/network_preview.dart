//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NetworkPreview {
  /// Returns a new [NetworkPreview] instance.
  NetworkPreview({
    this.intents = const [],
    required this.blocked,
    required this.refusals,
    required this.survives,
    this.survivingPaths = const [],
  });

  List<NetworkIntentVerdict> intents;

  bool blocked;

  int refusals;

  bool survives;

  List<NetworkAdminPath> survivingPaths;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NetworkPreview &&
    _deepEquality.equals(other.intents, intents) &&
    other.blocked == blocked &&
    other.refusals == refusals &&
    other.survives == survives &&
    _deepEquality.equals(other.survivingPaths, survivingPaths);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (intents.hashCode) +
    (blocked.hashCode) +
    (refusals.hashCode) +
    (survives.hashCode) +
    (survivingPaths.hashCode);

  @override
  String toString() => 'NetworkPreview[intents=$intents, blocked=$blocked, refusals=$refusals, survives=$survives, survivingPaths=$survivingPaths]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'intents'] = this.intents;
      json[r'blocked'] = this.blocked;
      json[r'refusals'] = this.refusals;
      json[r'survives'] = this.survives;
      json[r'survivingPaths'] = this.survivingPaths;
    return json;
  }

  /// Returns a new [NetworkPreview] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NetworkPreview? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'intents'), 'Required key "NetworkPreview[intents]" is missing from JSON.');
        assert(json[r'intents'] != null, 'Required key "NetworkPreview[intents]" has a null value in JSON.');
        assert(json.containsKey(r'blocked'), 'Required key "NetworkPreview[blocked]" is missing from JSON.');
        assert(json[r'blocked'] != null, 'Required key "NetworkPreview[blocked]" has a null value in JSON.');
        assert(json.containsKey(r'refusals'), 'Required key "NetworkPreview[refusals]" is missing from JSON.');
        assert(json[r'refusals'] != null, 'Required key "NetworkPreview[refusals]" has a null value in JSON.');
        assert(json.containsKey(r'survives'), 'Required key "NetworkPreview[survives]" is missing from JSON.');
        assert(json[r'survives'] != null, 'Required key "NetworkPreview[survives]" has a null value in JSON.');
        assert(json.containsKey(r'survivingPaths'), 'Required key "NetworkPreview[survivingPaths]" is missing from JSON.');
        assert(json[r'survivingPaths'] != null, 'Required key "NetworkPreview[survivingPaths]" has a null value in JSON.');
        return true;
      }());

      return NetworkPreview(
        intents: NetworkIntentVerdict.listFromJson(json[r'intents']),
        blocked: mapValueOfType<bool>(json, r'blocked')!,
        refusals: mapValueOfType<int>(json, r'refusals')!,
        survives: mapValueOfType<bool>(json, r'survives')!,
        survivingPaths: NetworkAdminPath.listFromJson(json[r'survivingPaths']),
      );
    }
    return null;
  }

  static List<NetworkPreview> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NetworkPreview>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NetworkPreview.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NetworkPreview> mapFromJson(dynamic json) {
    final map = <String, NetworkPreview>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NetworkPreview.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NetworkPreview-objects as value to a dart map
  static Map<String, List<NetworkPreview>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NetworkPreview>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NetworkPreview.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'intents',
    'blocked',
    'refusals',
    'survives',
    'survivingPaths',
  };
}
