//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NetworkApplyResult {
  /// Returns a new [NetworkApplyResult] instance.
  NetworkApplyResult({
    required this.planDigest,
    required this.appliedAt,
    this.rollback,
  });

  String planDigest;

  String appliedAt;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  NetworkRollbackSchedule? rollback;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NetworkApplyResult &&
    other.planDigest == planDigest &&
    other.appliedAt == appliedAt &&
    other.rollback == rollback;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (planDigest.hashCode) +
    (appliedAt.hashCode) +
    (rollback == null ? 0 : rollback!.hashCode);

  @override
  String toString() => 'NetworkApplyResult[planDigest=$planDigest, appliedAt=$appliedAt, rollback=$rollback]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'planDigest'] = this.planDigest;
      json[r'appliedAt'] = this.appliedAt;
    if (this.rollback != null) {
      json[r'rollback'] = this.rollback;
    } else {
      json[r'rollback'] = null;
    }
    return json;
  }

  /// Returns a new [NetworkApplyResult] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NetworkApplyResult? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'planDigest'), 'Required key "NetworkApplyResult[planDigest]" is missing from JSON.');
        assert(json[r'planDigest'] != null, 'Required key "NetworkApplyResult[planDigest]" has a null value in JSON.');
        assert(json.containsKey(r'appliedAt'), 'Required key "NetworkApplyResult[appliedAt]" is missing from JSON.');
        assert(json[r'appliedAt'] != null, 'Required key "NetworkApplyResult[appliedAt]" has a null value in JSON.');
        return true;
      }());

      return NetworkApplyResult(
        planDigest: mapValueOfType<String>(json, r'planDigest')!,
        appliedAt: mapValueOfType<String>(json, r'appliedAt')!,
        rollback: NetworkRollbackSchedule.fromJson(json[r'rollback']),
      );
    }
    return null;
  }

  static List<NetworkApplyResult> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NetworkApplyResult>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NetworkApplyResult.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NetworkApplyResult> mapFromJson(dynamic json) {
    final map = <String, NetworkApplyResult>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NetworkApplyResult.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NetworkApplyResult-objects as value to a dart map
  static Map<String, List<NetworkApplyResult>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NetworkApplyResult>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NetworkApplyResult.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'planDigest',
    'appliedAt',
  };
}
