//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ObjectVersionView {
  /// Returns a new [ObjectVersionView] instance.
  ObjectVersionView({
    required this.source_,
    required this.name,
    this.time,
    required this.itemType,
    required this.size,
    required this.accessibility,
    this.taskUid,
    this.taskName,
    this.snapshotId,
  });

  ObjectVersionViewSource_Enum source_;

  /// 工件寻址(快照名/恢复点 uid)
  String name;

  /// 工件自身捕获时刻;后端未报告时省略
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? time;

  ObjectVersionViewItemTypeEnum itemType;

  int size;

  ObjectVersionViewAccessibilityEnum accessibility;

  /// 仅 backup 来源
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? taskUid;

  /// 仅 backup 来源
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? taskName;

  /// 仅 backup 来源(引擎快照 id)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? snapshotId;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ObjectVersionView &&
    other.source_ == source_ &&
    other.name == name &&
    other.time == time &&
    other.itemType == itemType &&
    other.size == size &&
    other.accessibility == accessibility &&
    other.taskUid == taskUid &&
    other.taskName == taskName &&
    other.snapshotId == snapshotId;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (source_.hashCode) +
    (name.hashCode) +
    (time == null ? 0 : time!.hashCode) +
    (itemType.hashCode) +
    (size.hashCode) +
    (accessibility.hashCode) +
    (taskUid == null ? 0 : taskUid!.hashCode) +
    (taskName == null ? 0 : taskName!.hashCode) +
    (snapshotId == null ? 0 : snapshotId!.hashCode);

  @override
  String toString() => 'ObjectVersionView[source_=$source_, name=$name, time=$time, itemType=$itemType, size=$size, accessibility=$accessibility, taskUid=$taskUid, taskName=$taskName, snapshotId=$snapshotId]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'source'] = this.source_;
      json[r'name'] = this.name;
    if (this.time != null) {
      json[r'time'] = this.time;
    } else {
      json[r'time'] = null;
    }
      json[r'itemType'] = this.itemType;
      json[r'size'] = this.size;
      json[r'accessibility'] = this.accessibility;
    if (this.taskUid != null) {
      json[r'taskUid'] = this.taskUid;
    } else {
      json[r'taskUid'] = null;
    }
    if (this.taskName != null) {
      json[r'taskName'] = this.taskName;
    } else {
      json[r'taskName'] = null;
    }
    if (this.snapshotId != null) {
      json[r'snapshotId'] = this.snapshotId;
    } else {
      json[r'snapshotId'] = null;
    }
    return json;
  }

  /// Returns a new [ObjectVersionView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ObjectVersionView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'source'), 'Required key "ObjectVersionView[source]" is missing from JSON.');
        assert(json[r'source'] != null, 'Required key "ObjectVersionView[source]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "ObjectVersionView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "ObjectVersionView[name]" has a null value in JSON.');
        assert(json.containsKey(r'itemType'), 'Required key "ObjectVersionView[itemType]" is missing from JSON.');
        assert(json[r'itemType'] != null, 'Required key "ObjectVersionView[itemType]" has a null value in JSON.');
        assert(json.containsKey(r'size'), 'Required key "ObjectVersionView[size]" is missing from JSON.');
        assert(json[r'size'] != null, 'Required key "ObjectVersionView[size]" has a null value in JSON.');
        assert(json.containsKey(r'accessibility'), 'Required key "ObjectVersionView[accessibility]" is missing from JSON.');
        assert(json[r'accessibility'] != null, 'Required key "ObjectVersionView[accessibility]" has a null value in JSON.');
        return true;
      }());

      return ObjectVersionView(
        source_: ObjectVersionViewSource_Enum.fromJson(json[r'source'])!,
        name: mapValueOfType<String>(json, r'name')!,
        time: mapValueOfType<String>(json, r'time'),
        itemType: ObjectVersionViewItemTypeEnum.fromJson(json[r'itemType'])!,
        size: mapValueOfType<int>(json, r'size')!,
        accessibility: ObjectVersionViewAccessibilityEnum.fromJson(json[r'accessibility'])!,
        taskUid: mapValueOfType<String>(json, r'taskUid'),
        taskName: mapValueOfType<String>(json, r'taskName'),
        snapshotId: mapValueOfType<String>(json, r'snapshotId'),
      );
    }
    return null;
  }

  static List<ObjectVersionView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ObjectVersionView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ObjectVersionView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ObjectVersionView> mapFromJson(dynamic json) {
    final map = <String, ObjectVersionView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ObjectVersionView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ObjectVersionView-objects as value to a dart map
  static Map<String, List<ObjectVersionView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ObjectVersionView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ObjectVersionView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'source',
    'name',
    'itemType',
    'size',
    'accessibility',
  };
}


enum ObjectVersionViewSource_Enum {
  snapshot._(r'snapshot'),
  backup._(r'backup'),
  ;

  /// Instantiate a new enum with the provided value.
  const ObjectVersionViewSource_Enum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [ObjectVersionViewSource_Enum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static ObjectVersionViewSource_Enum? fromJson(dynamic value) => ObjectVersionViewSource_EnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [ObjectVersionViewSource_Enum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<ObjectVersionViewSource_Enum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ObjectVersionViewSource_Enum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ObjectVersionViewSource_Enum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [ObjectVersionViewSource_Enum] to String,
/// and [decode] dynamic data back to [ObjectVersionViewSource_Enum].
class ObjectVersionViewSource_EnumTypeTransformer {
  factory ObjectVersionViewSource_EnumTypeTransformer() => _instance ??= const ObjectVersionViewSource_EnumTypeTransformer._();

  const ObjectVersionViewSource_EnumTypeTransformer._();

  String encode(ObjectVersionViewSource_Enum data) => data._value;

  /// Returns the instance of [ObjectVersionViewSource_Enum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  ObjectVersionViewSource_Enum? decode(dynamic data, {bool allowNull = true}) {
    if (data is ObjectVersionViewSource_Enum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'snapshot': return ObjectVersionViewSource_Enum.snapshot;
        case r'backup': return ObjectVersionViewSource_Enum.backup;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static ObjectVersionViewSource_EnumTypeTransformer? _instance;
}



enum ObjectVersionViewItemTypeEnum {
  file._(r'file'),
  dir._(r'dir'),
  ;

  /// Instantiate a new enum with the provided value.
  const ObjectVersionViewItemTypeEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [ObjectVersionViewItemTypeEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static ObjectVersionViewItemTypeEnum? fromJson(dynamic value) => ObjectVersionViewItemTypeEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [ObjectVersionViewItemTypeEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<ObjectVersionViewItemTypeEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ObjectVersionViewItemTypeEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ObjectVersionViewItemTypeEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [ObjectVersionViewItemTypeEnum] to String,
/// and [decode] dynamic data back to [ObjectVersionViewItemTypeEnum].
class ObjectVersionViewItemTypeEnumTypeTransformer {
  factory ObjectVersionViewItemTypeEnumTypeTransformer() => _instance ??= const ObjectVersionViewItemTypeEnumTypeTransformer._();

  const ObjectVersionViewItemTypeEnumTypeTransformer._();

  String encode(ObjectVersionViewItemTypeEnum data) => data._value;

  /// Returns the instance of [ObjectVersionViewItemTypeEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  ObjectVersionViewItemTypeEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is ObjectVersionViewItemTypeEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'file': return ObjectVersionViewItemTypeEnum.file;
        case r'dir': return ObjectVersionViewItemTypeEnum.dir;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static ObjectVersionViewItemTypeEnumTypeTransformer? _instance;
}



enum ObjectVersionViewAccessibilityEnum {
  RESTORABLE._(r'RESTORABLE'),
  READ_ONLY._(r'READ_ONLY'),
  ;

  /// Instantiate a new enum with the provided value.
  const ObjectVersionViewAccessibilityEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [ObjectVersionViewAccessibilityEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static ObjectVersionViewAccessibilityEnum? fromJson(dynamic value) => ObjectVersionViewAccessibilityEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [ObjectVersionViewAccessibilityEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<ObjectVersionViewAccessibilityEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ObjectVersionViewAccessibilityEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ObjectVersionViewAccessibilityEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [ObjectVersionViewAccessibilityEnum] to String,
/// and [decode] dynamic data back to [ObjectVersionViewAccessibilityEnum].
class ObjectVersionViewAccessibilityEnumTypeTransformer {
  factory ObjectVersionViewAccessibilityEnumTypeTransformer() => _instance ??= const ObjectVersionViewAccessibilityEnumTypeTransformer._();

  const ObjectVersionViewAccessibilityEnumTypeTransformer._();

  String encode(ObjectVersionViewAccessibilityEnum data) => data._value;

  /// Returns the instance of [ObjectVersionViewAccessibilityEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  ObjectVersionViewAccessibilityEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is ObjectVersionViewAccessibilityEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'RESTORABLE': return ObjectVersionViewAccessibilityEnum.RESTORABLE;
        case r'READ_ONLY': return ObjectVersionViewAccessibilityEnum.READ_ONLY;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static ObjectVersionViewAccessibilityEnumTypeTransformer? _instance;
}
