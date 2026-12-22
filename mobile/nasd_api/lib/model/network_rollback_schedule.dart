//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NetworkRollbackSchedule {
  /// Returns a new [NetworkRollbackSchedule] instance.
  NetworkRollbackSchedule({
    required this.planDigest,
    required this.deadline,
    required this.delaySeconds,
    required this.timerUnit,
    required this.scriptPath,
    this.partialNote,
  });

  String planDigest;

  String deadline;

  int delaySeconds;

  String timerUnit;

  String scriptPath;

  /// apply 部分落地后的改期事实(空 = 全批落地)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? partialNote;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NetworkRollbackSchedule &&
    other.planDigest == planDigest &&
    other.deadline == deadline &&
    other.delaySeconds == delaySeconds &&
    other.timerUnit == timerUnit &&
    other.scriptPath == scriptPath &&
    other.partialNote == partialNote;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (planDigest.hashCode) +
    (deadline.hashCode) +
    (delaySeconds.hashCode) +
    (timerUnit.hashCode) +
    (scriptPath.hashCode) +
    (partialNote == null ? 0 : partialNote!.hashCode);

  @override
  String toString() => 'NetworkRollbackSchedule[planDigest=$planDigest, deadline=$deadline, delaySeconds=$delaySeconds, timerUnit=$timerUnit, scriptPath=$scriptPath, partialNote=$partialNote]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'planDigest'] = this.planDigest;
      json[r'deadline'] = this.deadline;
      json[r'delaySeconds'] = this.delaySeconds;
      json[r'timerUnit'] = this.timerUnit;
      json[r'scriptPath'] = this.scriptPath;
    if (this.partialNote != null) {
      json[r'partialNote'] = this.partialNote;
    } else {
      json[r'partialNote'] = null;
    }
    return json;
  }

  /// Returns a new [NetworkRollbackSchedule] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NetworkRollbackSchedule? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'planDigest'), 'Required key "NetworkRollbackSchedule[planDigest]" is missing from JSON.');
        assert(json[r'planDigest'] != null, 'Required key "NetworkRollbackSchedule[planDigest]" has a null value in JSON.');
        assert(json.containsKey(r'deadline'), 'Required key "NetworkRollbackSchedule[deadline]" is missing from JSON.');
        assert(json[r'deadline'] != null, 'Required key "NetworkRollbackSchedule[deadline]" has a null value in JSON.');
        assert(json.containsKey(r'delaySeconds'), 'Required key "NetworkRollbackSchedule[delaySeconds]" is missing from JSON.');
        assert(json[r'delaySeconds'] != null, 'Required key "NetworkRollbackSchedule[delaySeconds]" has a null value in JSON.');
        assert(json.containsKey(r'timerUnit'), 'Required key "NetworkRollbackSchedule[timerUnit]" is missing from JSON.');
        assert(json[r'timerUnit'] != null, 'Required key "NetworkRollbackSchedule[timerUnit]" has a null value in JSON.');
        assert(json.containsKey(r'scriptPath'), 'Required key "NetworkRollbackSchedule[scriptPath]" is missing from JSON.');
        assert(json[r'scriptPath'] != null, 'Required key "NetworkRollbackSchedule[scriptPath]" has a null value in JSON.');
        return true;
      }());

      return NetworkRollbackSchedule(
        planDigest: mapValueOfType<String>(json, r'planDigest')!,
        deadline: mapValueOfType<String>(json, r'deadline')!,
        delaySeconds: mapValueOfType<int>(json, r'delaySeconds')!,
        timerUnit: mapValueOfType<String>(json, r'timerUnit')!,
        scriptPath: mapValueOfType<String>(json, r'scriptPath')!,
        partialNote: mapValueOfType<String>(json, r'partialNote'),
      );
    }
    return null;
  }

  static List<NetworkRollbackSchedule> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NetworkRollbackSchedule>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NetworkRollbackSchedule.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NetworkRollbackSchedule> mapFromJson(dynamic json) {
    final map = <String, NetworkRollbackSchedule>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NetworkRollbackSchedule.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NetworkRollbackSchedule-objects as value to a dart map
  static Map<String, List<NetworkRollbackSchedule>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NetworkRollbackSchedule>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NetworkRollbackSchedule.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'planDigest',
    'deadline',
    'delaySeconds',
    'timerUnit',
    'scriptPath',
  };
}
