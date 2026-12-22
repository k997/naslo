//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ObjectRestorePlan {
  /// Returns a new [ObjectRestorePlan] instance.
  ObjectRestorePlan({
    required this.source_,
    required this.rootId,
    required this.rel,
    this.pointUid,
    this.snapshotName,
    required this.targetMode,
    this.targetRel,
    this.overwrite,
  });

  ObjectRestorePlanSource_Enum source_;

  String rootId;

  /// 恢复对象(rootId 根内相对路径)
  String rel;

  /// backup 来源必填
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? pointUid;

  /// snapshot 来源必填
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? snapshotName;

  ObjectRestorePlanTargetModeEnum targetMode;

  /// explicit 模式必填(显式目标位置
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? targetRel;

  /// 仅 snapshot 来源;true = DANGEROUS 停 queued 等确认
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? overwrite;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ObjectRestorePlan &&
    other.source_ == source_ &&
    other.rootId == rootId &&
    other.rel == rel &&
    other.pointUid == pointUid &&
    other.snapshotName == snapshotName &&
    other.targetMode == targetMode &&
    other.targetRel == targetRel &&
    other.overwrite == overwrite;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (source_.hashCode) +
    (rootId.hashCode) +
    (rel.hashCode) +
    (pointUid == null ? 0 : pointUid!.hashCode) +
    (snapshotName == null ? 0 : snapshotName!.hashCode) +
    (targetMode.hashCode) +
    (targetRel == null ? 0 : targetRel!.hashCode) +
    (overwrite == null ? 0 : overwrite!.hashCode);

  @override
  String toString() => 'ObjectRestorePlan[source_=$source_, rootId=$rootId, rel=$rel, pointUid=$pointUid, snapshotName=$snapshotName, targetMode=$targetMode, targetRel=$targetRel, overwrite=$overwrite]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'source'] = this.source_;
      json[r'rootId'] = this.rootId;
      json[r'rel'] = this.rel;
    if (this.pointUid != null) {
      json[r'pointUid'] = this.pointUid;
    } else {
      json[r'pointUid'] = null;
    }
    if (this.snapshotName != null) {
      json[r'snapshotName'] = this.snapshotName;
    } else {
      json[r'snapshotName'] = null;
    }
      json[r'targetMode'] = this.targetMode;
    if (this.targetRel != null) {
      json[r'targetRel'] = this.targetRel;
    } else {
      json[r'targetRel'] = null;
    }
    if (this.overwrite != null) {
      json[r'overwrite'] = this.overwrite;
    } else {
      json[r'overwrite'] = null;
    }
    return json;
  }

  /// Returns a new [ObjectRestorePlan] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ObjectRestorePlan? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'source'), 'Required key "ObjectRestorePlan[source]" is missing from JSON.');
        assert(json[r'source'] != null, 'Required key "ObjectRestorePlan[source]" has a null value in JSON.');
        assert(json.containsKey(r'rootId'), 'Required key "ObjectRestorePlan[rootId]" is missing from JSON.');
        assert(json[r'rootId'] != null, 'Required key "ObjectRestorePlan[rootId]" has a null value in JSON.');
        assert(json.containsKey(r'rel'), 'Required key "ObjectRestorePlan[rel]" is missing from JSON.');
        assert(json[r'rel'] != null, 'Required key "ObjectRestorePlan[rel]" has a null value in JSON.');
        assert(json.containsKey(r'targetMode'), 'Required key "ObjectRestorePlan[targetMode]" is missing from JSON.');
        assert(json[r'targetMode'] != null, 'Required key "ObjectRestorePlan[targetMode]" has a null value in JSON.');
        return true;
      }());

      return ObjectRestorePlan(
        source_: ObjectRestorePlanSource_Enum.fromJson(json[r'source'])!,
        rootId: mapValueOfType<String>(json, r'rootId')!,
        rel: mapValueOfType<String>(json, r'rel')!,
        pointUid: mapValueOfType<String>(json, r'pointUid'),
        snapshotName: mapValueOfType<String>(json, r'snapshotName'),
        targetMode: ObjectRestorePlanTargetModeEnum.fromJson(json[r'targetMode'])!,
        targetRel: mapValueOfType<String>(json, r'targetRel'),
        overwrite: mapValueOfType<bool>(json, r'overwrite'),
      );
    }
    return null;
  }

  static List<ObjectRestorePlan> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ObjectRestorePlan>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ObjectRestorePlan.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ObjectRestorePlan> mapFromJson(dynamic json) {
    final map = <String, ObjectRestorePlan>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ObjectRestorePlan.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ObjectRestorePlan-objects as value to a dart map
  static Map<String, List<ObjectRestorePlan>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ObjectRestorePlan>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ObjectRestorePlan.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'source',
    'rootId',
    'rel',
    'targetMode',
  };
}


enum ObjectRestorePlanSource_Enum {
  snapshot._(r'snapshot'),
  backup._(r'backup'),
  ;

  /// Instantiate a new enum with the provided value.
  const ObjectRestorePlanSource_Enum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [ObjectRestorePlanSource_Enum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static ObjectRestorePlanSource_Enum? fromJson(dynamic value) => ObjectRestorePlanSource_EnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [ObjectRestorePlanSource_Enum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<ObjectRestorePlanSource_Enum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ObjectRestorePlanSource_Enum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ObjectRestorePlanSource_Enum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [ObjectRestorePlanSource_Enum] to String,
/// and [decode] dynamic data back to [ObjectRestorePlanSource_Enum].
class ObjectRestorePlanSource_EnumTypeTransformer {
  factory ObjectRestorePlanSource_EnumTypeTransformer() => _instance ??= const ObjectRestorePlanSource_EnumTypeTransformer._();

  const ObjectRestorePlanSource_EnumTypeTransformer._();

  String encode(ObjectRestorePlanSource_Enum data) => data._value;

  /// Returns the instance of [ObjectRestorePlanSource_Enum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  ObjectRestorePlanSource_Enum? decode(dynamic data, {bool allowNull = true}) {
    if (data is ObjectRestorePlanSource_Enum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'snapshot': return ObjectRestorePlanSource_Enum.snapshot;
        case r'backup': return ObjectRestorePlanSource_Enum.backup;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static ObjectRestorePlanSource_EnumTypeTransformer? _instance;
}



enum ObjectRestorePlanTargetModeEnum {
  original._(r'original'),
  explicit._(r'explicit'),
  ;

  /// Instantiate a new enum with the provided value.
  const ObjectRestorePlanTargetModeEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [ObjectRestorePlanTargetModeEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static ObjectRestorePlanTargetModeEnum? fromJson(dynamic value) => ObjectRestorePlanTargetModeEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [ObjectRestorePlanTargetModeEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<ObjectRestorePlanTargetModeEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ObjectRestorePlanTargetModeEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ObjectRestorePlanTargetModeEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [ObjectRestorePlanTargetModeEnum] to String,
/// and [decode] dynamic data back to [ObjectRestorePlanTargetModeEnum].
class ObjectRestorePlanTargetModeEnumTypeTransformer {
  factory ObjectRestorePlanTargetModeEnumTypeTransformer() => _instance ??= const ObjectRestorePlanTargetModeEnumTypeTransformer._();

  const ObjectRestorePlanTargetModeEnumTypeTransformer._();

  String encode(ObjectRestorePlanTargetModeEnum data) => data._value;

  /// Returns the instance of [ObjectRestorePlanTargetModeEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  ObjectRestorePlanTargetModeEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is ObjectRestorePlanTargetModeEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'original': return ObjectRestorePlanTargetModeEnum.original;
        case r'explicit': return ObjectRestorePlanTargetModeEnum.explicit;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static ObjectRestorePlanTargetModeEnumTypeTransformer? _instance;
}
