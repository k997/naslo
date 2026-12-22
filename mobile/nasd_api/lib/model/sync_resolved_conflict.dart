//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SyncResolvedConflict {
  /// Returns a new [SyncResolvedConflict] instance.
  SyncResolvedConflict({
    required this.conflictUid,
    required this.pathKey,
    required this.decision,
    required this.outcome,
    this.conflictObject,
    this.detail,
  });

  String conflictUid;

  String pathKey;

  String decision;

  SyncResolvedConflictOutcomeEnum outcome;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? conflictObject;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? detail;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SyncResolvedConflict &&
    other.conflictUid == conflictUid &&
    other.pathKey == pathKey &&
    other.decision == decision &&
    other.outcome == outcome &&
    other.conflictObject == conflictObject &&
    other.detail == detail;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (conflictUid.hashCode) +
    (pathKey.hashCode) +
    (decision.hashCode) +
    (outcome.hashCode) +
    (conflictObject == null ? 0 : conflictObject!.hashCode) +
    (detail == null ? 0 : detail!.hashCode);

  @override
  String toString() => 'SyncResolvedConflict[conflictUid=$conflictUid, pathKey=$pathKey, decision=$decision, outcome=$outcome, conflictObject=$conflictObject, detail=$detail]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'conflictUid'] = this.conflictUid;
      json[r'pathKey'] = this.pathKey;
      json[r'decision'] = this.decision;
      json[r'outcome'] = this.outcome;
    if (this.conflictObject != null) {
      json[r'conflictObject'] = this.conflictObject;
    } else {
      json[r'conflictObject'] = null;
    }
    if (this.detail != null) {
      json[r'detail'] = this.detail;
    } else {
      json[r'detail'] = null;
    }
    return json;
  }

  /// Returns a new [SyncResolvedConflict] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SyncResolvedConflict? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'conflictUid'), 'Required key "SyncResolvedConflict[conflictUid]" is missing from JSON.');
        assert(json[r'conflictUid'] != null, 'Required key "SyncResolvedConflict[conflictUid]" has a null value in JSON.');
        assert(json.containsKey(r'pathKey'), 'Required key "SyncResolvedConflict[pathKey]" is missing from JSON.');
        assert(json[r'pathKey'] != null, 'Required key "SyncResolvedConflict[pathKey]" has a null value in JSON.');
        assert(json.containsKey(r'decision'), 'Required key "SyncResolvedConflict[decision]" is missing from JSON.');
        assert(json[r'decision'] != null, 'Required key "SyncResolvedConflict[decision]" has a null value in JSON.');
        assert(json.containsKey(r'outcome'), 'Required key "SyncResolvedConflict[outcome]" is missing from JSON.');
        assert(json[r'outcome'] != null, 'Required key "SyncResolvedConflict[outcome]" has a null value in JSON.');
        return true;
      }());

      return SyncResolvedConflict(
        conflictUid: mapValueOfType<String>(json, r'conflictUid')!,
        pathKey: mapValueOfType<String>(json, r'pathKey')!,
        decision: mapValueOfType<String>(json, r'decision')!,
        outcome: SyncResolvedConflictOutcomeEnum.fromJson(json[r'outcome'])!,
        conflictObject: mapValueOfType<String>(json, r'conflictObject'),
        detail: mapValueOfType<String>(json, r'detail'),
      );
    }
    return null;
  }

  static List<SyncResolvedConflict> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncResolvedConflict>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncResolvedConflict.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SyncResolvedConflict> mapFromJson(dynamic json) {
    final map = <String, SyncResolvedConflict>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SyncResolvedConflict.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SyncResolvedConflict-objects as value to a dart map
  static Map<String, List<SyncResolvedConflict>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SyncResolvedConflict>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SyncResolvedConflict.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'conflictUid',
    'pathKey',
    'decision',
    'outcome',
  };
}


enum SyncResolvedConflictOutcomeEnum {
  RESOLVED._(r'RESOLVED'),
  PENDING._(r'PENDING'),
  FAILED._(r'FAILED'),
  ;

  /// Instantiate a new enum with the provided value.
  const SyncResolvedConflictOutcomeEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SyncResolvedConflictOutcomeEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SyncResolvedConflictOutcomeEnum? fromJson(dynamic value) => SyncResolvedConflictOutcomeEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SyncResolvedConflictOutcomeEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SyncResolvedConflictOutcomeEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncResolvedConflictOutcomeEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncResolvedConflictOutcomeEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SyncResolvedConflictOutcomeEnum] to String,
/// and [decode] dynamic data back to [SyncResolvedConflictOutcomeEnum].
class SyncResolvedConflictOutcomeEnumTypeTransformer {
  factory SyncResolvedConflictOutcomeEnumTypeTransformer() => _instance ??= const SyncResolvedConflictOutcomeEnumTypeTransformer._();

  const SyncResolvedConflictOutcomeEnumTypeTransformer._();

  String encode(SyncResolvedConflictOutcomeEnum data) => data._value;

  /// Returns the instance of [SyncResolvedConflictOutcomeEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SyncResolvedConflictOutcomeEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SyncResolvedConflictOutcomeEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'RESOLVED': return SyncResolvedConflictOutcomeEnum.RESOLVED;
        case r'PENDING': return SyncResolvedConflictOutcomeEnum.PENDING;
        case r'FAILED': return SyncResolvedConflictOutcomeEnum.FAILED;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SyncResolvedConflictOutcomeEnumTypeTransformer? _instance;
}
