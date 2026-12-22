//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NetworkPendingRollback {
  /// Returns a new [NetworkPendingRollback] instance.
  NetworkPendingRollback({
    required this.state,
    required this.planDigest,
    this.deadline,
    this.secondsRemaining,
    this.timerPending,
    this.timerUnit,
    this.scriptPath,
    this.outcome,
    this.partialNote,
    this.settledAt,
  });

  NetworkPendingRollbackStateEnum state;

  String planDigest;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? deadline;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? secondsRemaining;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? timerPending;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? timerUnit;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? scriptPath;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? outcome;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? partialNote;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? settledAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NetworkPendingRollback &&
    other.state == state &&
    other.planDigest == planDigest &&
    other.deadline == deadline &&
    other.secondsRemaining == secondsRemaining &&
    other.timerPending == timerPending &&
    other.timerUnit == timerUnit &&
    other.scriptPath == scriptPath &&
    other.outcome == outcome &&
    other.partialNote == partialNote &&
    other.settledAt == settledAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (state.hashCode) +
    (planDigest.hashCode) +
    (deadline == null ? 0 : deadline!.hashCode) +
    (secondsRemaining == null ? 0 : secondsRemaining!.hashCode) +
    (timerPending == null ? 0 : timerPending!.hashCode) +
    (timerUnit == null ? 0 : timerUnit!.hashCode) +
    (scriptPath == null ? 0 : scriptPath!.hashCode) +
    (outcome == null ? 0 : outcome!.hashCode) +
    (partialNote == null ? 0 : partialNote!.hashCode) +
    (settledAt == null ? 0 : settledAt!.hashCode);

  @override
  String toString() => 'NetworkPendingRollback[state=$state, planDigest=$planDigest, deadline=$deadline, secondsRemaining=$secondsRemaining, timerPending=$timerPending, timerUnit=$timerUnit, scriptPath=$scriptPath, outcome=$outcome, partialNote=$partialNote, settledAt=$settledAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'state'] = this.state;
      json[r'planDigest'] = this.planDigest;
    if (this.deadline != null) {
      json[r'deadline'] = this.deadline;
    } else {
      json[r'deadline'] = null;
    }
    if (this.secondsRemaining != null) {
      json[r'secondsRemaining'] = this.secondsRemaining;
    } else {
      json[r'secondsRemaining'] = null;
    }
    if (this.timerPending != null) {
      json[r'timerPending'] = this.timerPending;
    } else {
      json[r'timerPending'] = null;
    }
    if (this.timerUnit != null) {
      json[r'timerUnit'] = this.timerUnit;
    } else {
      json[r'timerUnit'] = null;
    }
    if (this.scriptPath != null) {
      json[r'scriptPath'] = this.scriptPath;
    } else {
      json[r'scriptPath'] = null;
    }
    if (this.outcome != null) {
      json[r'outcome'] = this.outcome;
    } else {
      json[r'outcome'] = null;
    }
    if (this.partialNote != null) {
      json[r'partialNote'] = this.partialNote;
    } else {
      json[r'partialNote'] = null;
    }
    if (this.settledAt != null) {
      json[r'settledAt'] = this.settledAt;
    } else {
      json[r'settledAt'] = null;
    }
    return json;
  }

  /// Returns a new [NetworkPendingRollback] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NetworkPendingRollback? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'state'), 'Required key "NetworkPendingRollback[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "NetworkPendingRollback[state]" has a null value in JSON.');
        assert(json.containsKey(r'planDigest'), 'Required key "NetworkPendingRollback[planDigest]" is missing from JSON.');
        assert(json[r'planDigest'] != null, 'Required key "NetworkPendingRollback[planDigest]" has a null value in JSON.');
        return true;
      }());

      return NetworkPendingRollback(
        state: NetworkPendingRollbackStateEnum.fromJson(json[r'state'])!,
        planDigest: mapValueOfType<String>(json, r'planDigest')!,
        deadline: mapValueOfType<String>(json, r'deadline'),
        secondsRemaining: mapValueOfType<int>(json, r'secondsRemaining'),
        timerPending: mapValueOfType<bool>(json, r'timerPending'),
        timerUnit: mapValueOfType<String>(json, r'timerUnit'),
        scriptPath: mapValueOfType<String>(json, r'scriptPath'),
        outcome: mapValueOfType<String>(json, r'outcome'),
        partialNote: mapValueOfType<String>(json, r'partialNote'),
        settledAt: mapValueOfType<String>(json, r'settledAt'),
      );
    }
    return null;
  }

  static List<NetworkPendingRollback> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NetworkPendingRollback>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NetworkPendingRollback.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NetworkPendingRollback> mapFromJson(dynamic json) {
    final map = <String, NetworkPendingRollback>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NetworkPendingRollback.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NetworkPendingRollback-objects as value to a dart map
  static Map<String, List<NetworkPendingRollback>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NetworkPendingRollback>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NetworkPendingRollback.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'state',
    'planDigest',
  };
}


enum NetworkPendingRollbackStateEnum {
  scheduled._(r'scheduled'),
  confirmed._(r'confirmed'),
  rolledBack._(r'rolled-back'),
  skippedDrift._(r'skipped-drift'),
  unknown._(r'unknown'),
  ;

  /// Instantiate a new enum with the provided value.
  const NetworkPendingRollbackStateEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [NetworkPendingRollbackStateEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static NetworkPendingRollbackStateEnum? fromJson(dynamic value) => NetworkPendingRollbackStateEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [NetworkPendingRollbackStateEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<NetworkPendingRollbackStateEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NetworkPendingRollbackStateEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NetworkPendingRollbackStateEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [NetworkPendingRollbackStateEnum] to String,
/// and [decode] dynamic data back to [NetworkPendingRollbackStateEnum].
class NetworkPendingRollbackStateEnumTypeTransformer {
  factory NetworkPendingRollbackStateEnumTypeTransformer() => _instance ??= const NetworkPendingRollbackStateEnumTypeTransformer._();

  const NetworkPendingRollbackStateEnumTypeTransformer._();

  String encode(NetworkPendingRollbackStateEnum data) => data._value;

  /// Returns the instance of [NetworkPendingRollbackStateEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  NetworkPendingRollbackStateEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is NetworkPendingRollbackStateEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'scheduled': return NetworkPendingRollbackStateEnum.scheduled;
        case r'confirmed': return NetworkPendingRollbackStateEnum.confirmed;
        case r'rolled-back': return NetworkPendingRollbackStateEnum.rolledBack;
        case r'skipped-drift': return NetworkPendingRollbackStateEnum.skippedDrift;
        case r'unknown': return NetworkPendingRollbackStateEnum.unknown;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static NetworkPendingRollbackStateEnumTypeTransformer? _instance;
}
