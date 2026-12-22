//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NetworkConfirmResult {
  /// Returns a new [NetworkConfirmResult] instance.
  NetworkConfirmResult({
    required this.planDigest,
    required this.outcome,
    required this.at,
  });

  String planDigest;

  NetworkConfirmResultOutcomeEnum outcome;

  String at;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NetworkConfirmResult &&
    other.planDigest == planDigest &&
    other.outcome == outcome &&
    other.at == at;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (planDigest.hashCode) +
    (outcome.hashCode) +
    (at.hashCode);

  @override
  String toString() => 'NetworkConfirmResult[planDigest=$planDigest, outcome=$outcome, at=$at]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'planDigest'] = this.planDigest;
      json[r'outcome'] = this.outcome;
      json[r'at'] = this.at;
    return json;
  }

  /// Returns a new [NetworkConfirmResult] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NetworkConfirmResult? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'planDigest'), 'Required key "NetworkConfirmResult[planDigest]" is missing from JSON.');
        assert(json[r'planDigest'] != null, 'Required key "NetworkConfirmResult[planDigest]" has a null value in JSON.');
        assert(json.containsKey(r'outcome'), 'Required key "NetworkConfirmResult[outcome]" is missing from JSON.');
        assert(json[r'outcome'] != null, 'Required key "NetworkConfirmResult[outcome]" has a null value in JSON.');
        assert(json.containsKey(r'at'), 'Required key "NetworkConfirmResult[at]" is missing from JSON.');
        assert(json[r'at'] != null, 'Required key "NetworkConfirmResult[at]" has a null value in JSON.');
        return true;
      }());

      return NetworkConfirmResult(
        planDigest: mapValueOfType<String>(json, r'planDigest')!,
        outcome: NetworkConfirmResultOutcomeEnum.fromJson(json[r'outcome'])!,
        at: mapValueOfType<String>(json, r'at')!,
      );
    }
    return null;
  }

  static List<NetworkConfirmResult> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NetworkConfirmResult>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NetworkConfirmResult.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NetworkConfirmResult> mapFromJson(dynamic json) {
    final map = <String, NetworkConfirmResult>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NetworkConfirmResult.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NetworkConfirmResult-objects as value to a dart map
  static Map<String, List<NetworkConfirmResult>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NetworkConfirmResult>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NetworkConfirmResult.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'planDigest',
    'outcome',
    'at',
  };
}


enum NetworkConfirmResultOutcomeEnum {
  rollbackCancelled._(r'rollback-cancelled'),
  driftAcknowledged._(r'drift-acknowledged'),
  ;

  /// Instantiate a new enum with the provided value.
  const NetworkConfirmResultOutcomeEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [NetworkConfirmResultOutcomeEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static NetworkConfirmResultOutcomeEnum? fromJson(dynamic value) => NetworkConfirmResultOutcomeEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [NetworkConfirmResultOutcomeEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<NetworkConfirmResultOutcomeEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NetworkConfirmResultOutcomeEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NetworkConfirmResultOutcomeEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [NetworkConfirmResultOutcomeEnum] to String,
/// and [decode] dynamic data back to [NetworkConfirmResultOutcomeEnum].
class NetworkConfirmResultOutcomeEnumTypeTransformer {
  factory NetworkConfirmResultOutcomeEnumTypeTransformer() => _instance ??= const NetworkConfirmResultOutcomeEnumTypeTransformer._();

  const NetworkConfirmResultOutcomeEnumTypeTransformer._();

  String encode(NetworkConfirmResultOutcomeEnum data) => data._value;

  /// Returns the instance of [NetworkConfirmResultOutcomeEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  NetworkConfirmResultOutcomeEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is NetworkConfirmResultOutcomeEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'rollback-cancelled': return NetworkConfirmResultOutcomeEnum.rollbackCancelled;
        case r'drift-acknowledged': return NetworkConfirmResultOutcomeEnum.driftAcknowledged;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static NetworkConfirmResultOutcomeEnumTypeTransformer? _instance;
}
