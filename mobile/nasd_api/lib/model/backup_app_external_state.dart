//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class BackupAppExternalState {
  /// Returns a new [BackupAppExternalState] instance.
  BackupAppExternalState({
    required this.name,
    this.paths = const [],
    required this.state,
    this.taskUid,
    this.pointUid,
    this.capturedAt,
  });

  String name;

  List<String> paths;

  BackupAppExternalStateStateEnum state;

  /// state=COVERED 时携带
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? taskUid;

  /// state=COVERED 时携带
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? pointUid;

  /// state=COVERED 时携带
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? capturedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is BackupAppExternalState &&
    other.name == name &&
    _deepEquality.equals(other.paths, paths) &&
    other.state == state &&
    other.taskUid == taskUid &&
    other.pointUid == pointUid &&
    other.capturedAt == capturedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (name.hashCode) +
    (paths.hashCode) +
    (state.hashCode) +
    (taskUid == null ? 0 : taskUid!.hashCode) +
    (pointUid == null ? 0 : pointUid!.hashCode) +
    (capturedAt == null ? 0 : capturedAt!.hashCode);

  @override
  String toString() => 'BackupAppExternalState[name=$name, paths=$paths, state=$state, taskUid=$taskUid, pointUid=$pointUid, capturedAt=$capturedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'name'] = this.name;
      json[r'paths'] = this.paths;
      json[r'state'] = this.state;
    if (this.taskUid != null) {
      json[r'taskUid'] = this.taskUid;
    } else {
      json[r'taskUid'] = null;
    }
    if (this.pointUid != null) {
      json[r'pointUid'] = this.pointUid;
    } else {
      json[r'pointUid'] = null;
    }
    if (this.capturedAt != null) {
      json[r'capturedAt'] = this.capturedAt;
    } else {
      json[r'capturedAt'] = null;
    }
    return json;
  }

  /// Returns a new [BackupAppExternalState] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static BackupAppExternalState? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'name'), 'Required key "BackupAppExternalState[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "BackupAppExternalState[name]" has a null value in JSON.');
        assert(json.containsKey(r'paths'), 'Required key "BackupAppExternalState[paths]" is missing from JSON.');
        assert(json[r'paths'] != null, 'Required key "BackupAppExternalState[paths]" has a null value in JSON.');
        assert(json.containsKey(r'state'), 'Required key "BackupAppExternalState[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "BackupAppExternalState[state]" has a null value in JSON.');
        return true;
      }());

      return BackupAppExternalState(
        name: mapValueOfType<String>(json, r'name')!,
        paths: json[r'paths'] is Iterable
            ? (json[r'paths'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        state: BackupAppExternalStateStateEnum.fromJson(json[r'state'])!,
        taskUid: mapValueOfType<String>(json, r'taskUid'),
        pointUid: mapValueOfType<String>(json, r'pointUid'),
        capturedAt: mapValueOfType<String>(json, r'capturedAt'),
      );
    }
    return null;
  }

  static List<BackupAppExternalState> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <BackupAppExternalState>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = BackupAppExternalState.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, BackupAppExternalState> mapFromJson(dynamic json) {
    final map = <String, BackupAppExternalState>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = BackupAppExternalState.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of BackupAppExternalState-objects as value to a dart map
  static Map<String, List<BackupAppExternalState>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<BackupAppExternalState>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = BackupAppExternalState.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'name',
    'paths',
    'state',
  };
}


enum BackupAppExternalStateStateEnum {
  COVERED._(r'COVERED'),
  UNPROTECTED._(r'UNPROTECTED'),
  ;

  /// Instantiate a new enum with the provided value.
  const BackupAppExternalStateStateEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [BackupAppExternalStateStateEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static BackupAppExternalStateStateEnum? fromJson(dynamic value) => BackupAppExternalStateStateEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [BackupAppExternalStateStateEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<BackupAppExternalStateStateEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <BackupAppExternalStateStateEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = BackupAppExternalStateStateEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [BackupAppExternalStateStateEnum] to String,
/// and [decode] dynamic data back to [BackupAppExternalStateStateEnum].
class BackupAppExternalStateStateEnumTypeTransformer {
  factory BackupAppExternalStateStateEnumTypeTransformer() => _instance ??= const BackupAppExternalStateStateEnumTypeTransformer._();

  const BackupAppExternalStateStateEnumTypeTransformer._();

  String encode(BackupAppExternalStateStateEnum data) => data._value;

  /// Returns the instance of [BackupAppExternalStateStateEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  BackupAppExternalStateStateEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is BackupAppExternalStateStateEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'COVERED': return BackupAppExternalStateStateEnum.COVERED;
        case r'UNPROTECTED': return BackupAppExternalStateStateEnum.UNPROTECTED;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static BackupAppExternalStateStateEnumTypeTransformer? _instance;
}
