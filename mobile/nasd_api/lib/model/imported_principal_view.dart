//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ImportedPrincipalView {
  /// Returns a new [ImportedPrincipalView] instance.
  ImportedPrincipalView({
    required this.uid,
    required this.source_,
    required this.type,
    required this.name,
    required this.state,
    required this.createdAt,
  });

  /// NAS 铸的新稳定 uid(usr- 前缀;从不借用 OS uid)
  String uid;

  ImportedPrincipalViewSource_Enum source_;

  ImportedPrincipalViewTypeEnum type;

  String name;

  ImportedPrincipalViewStateEnum state;

  /// 定宽 jsonx UTC
  String createdAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ImportedPrincipalView &&
    other.uid == uid &&
    other.source_ == source_ &&
    other.type == type &&
    other.name == name &&
    other.state == state &&
    other.createdAt == createdAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (source_.hashCode) +
    (type.hashCode) +
    (name.hashCode) +
    (state.hashCode) +
    (createdAt.hashCode);

  @override
  String toString() => 'ImportedPrincipalView[uid=$uid, source_=$source_, type=$type, name=$name, state=$state, createdAt=$createdAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'source'] = this.source_;
      json[r'type'] = this.type;
      json[r'name'] = this.name;
      json[r'state'] = this.state;
      json[r'createdAt'] = this.createdAt;
    return json;
  }

  /// Returns a new [ImportedPrincipalView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ImportedPrincipalView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "ImportedPrincipalView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "ImportedPrincipalView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'source'), 'Required key "ImportedPrincipalView[source]" is missing from JSON.');
        assert(json[r'source'] != null, 'Required key "ImportedPrincipalView[source]" has a null value in JSON.');
        assert(json.containsKey(r'type'), 'Required key "ImportedPrincipalView[type]" is missing from JSON.');
        assert(json[r'type'] != null, 'Required key "ImportedPrincipalView[type]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "ImportedPrincipalView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "ImportedPrincipalView[name]" has a null value in JSON.');
        assert(json.containsKey(r'state'), 'Required key "ImportedPrincipalView[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "ImportedPrincipalView[state]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "ImportedPrincipalView[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "ImportedPrincipalView[createdAt]" has a null value in JSON.');
        return true;
      }());

      return ImportedPrincipalView(
        uid: mapValueOfType<String>(json, r'uid')!,
        source_: ImportedPrincipalViewSource_Enum.fromJson(json[r'source'])!,
        type: ImportedPrincipalViewTypeEnum.fromJson(json[r'type'])!,
        name: mapValueOfType<String>(json, r'name')!,
        state: ImportedPrincipalViewStateEnum.fromJson(json[r'state'])!,
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
      );
    }
    return null;
  }

  static List<ImportedPrincipalView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ImportedPrincipalView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ImportedPrincipalView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ImportedPrincipalView> mapFromJson(dynamic json) {
    final map = <String, ImportedPrincipalView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ImportedPrincipalView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ImportedPrincipalView-objects as value to a dart map
  static Map<String, List<ImportedPrincipalView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ImportedPrincipalView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ImportedPrincipalView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'source',
    'type',
    'name',
    'state',
    'createdAt',
  };
}


enum ImportedPrincipalViewSource_Enum {
  LINUX_LOCAL._(r'LINUX_LOCAL'),
  ;

  /// Instantiate a new enum with the provided value.
  const ImportedPrincipalViewSource_Enum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [ImportedPrincipalViewSource_Enum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static ImportedPrincipalViewSource_Enum? fromJson(dynamic value) => ImportedPrincipalViewSource_EnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [ImportedPrincipalViewSource_Enum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<ImportedPrincipalViewSource_Enum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ImportedPrincipalViewSource_Enum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ImportedPrincipalViewSource_Enum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [ImportedPrincipalViewSource_Enum] to String,
/// and [decode] dynamic data back to [ImportedPrincipalViewSource_Enum].
class ImportedPrincipalViewSource_EnumTypeTransformer {
  factory ImportedPrincipalViewSource_EnumTypeTransformer() => _instance ??= const ImportedPrincipalViewSource_EnumTypeTransformer._();

  const ImportedPrincipalViewSource_EnumTypeTransformer._();

  String encode(ImportedPrincipalViewSource_Enum data) => data._value;

  /// Returns the instance of [ImportedPrincipalViewSource_Enum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  ImportedPrincipalViewSource_Enum? decode(dynamic data, {bool allowNull = true}) {
    if (data is ImportedPrincipalViewSource_Enum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'LINUX_LOCAL': return ImportedPrincipalViewSource_Enum.LINUX_LOCAL;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static ImportedPrincipalViewSource_EnumTypeTransformer? _instance;
}



enum ImportedPrincipalViewTypeEnum {
  USER._(r'USER'),
  ;

  /// Instantiate a new enum with the provided value.
  const ImportedPrincipalViewTypeEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [ImportedPrincipalViewTypeEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static ImportedPrincipalViewTypeEnum? fromJson(dynamic value) => ImportedPrincipalViewTypeEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [ImportedPrincipalViewTypeEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<ImportedPrincipalViewTypeEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ImportedPrincipalViewTypeEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ImportedPrincipalViewTypeEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [ImportedPrincipalViewTypeEnum] to String,
/// and [decode] dynamic data back to [ImportedPrincipalViewTypeEnum].
class ImportedPrincipalViewTypeEnumTypeTransformer {
  factory ImportedPrincipalViewTypeEnumTypeTransformer() => _instance ??= const ImportedPrincipalViewTypeEnumTypeTransformer._();

  const ImportedPrincipalViewTypeEnumTypeTransformer._();

  String encode(ImportedPrincipalViewTypeEnum data) => data._value;

  /// Returns the instance of [ImportedPrincipalViewTypeEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  ImportedPrincipalViewTypeEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is ImportedPrincipalViewTypeEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'USER': return ImportedPrincipalViewTypeEnum.USER;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static ImportedPrincipalViewTypeEnumTypeTransformer? _instance;
}



enum ImportedPrincipalViewStateEnum {
  ACTIVE._(r'ACTIVE'),
  ;

  /// Instantiate a new enum with the provided value.
  const ImportedPrincipalViewStateEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [ImportedPrincipalViewStateEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static ImportedPrincipalViewStateEnum? fromJson(dynamic value) => ImportedPrincipalViewStateEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [ImportedPrincipalViewStateEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<ImportedPrincipalViewStateEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ImportedPrincipalViewStateEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ImportedPrincipalViewStateEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [ImportedPrincipalViewStateEnum] to String,
/// and [decode] dynamic data back to [ImportedPrincipalViewStateEnum].
class ImportedPrincipalViewStateEnumTypeTransformer {
  factory ImportedPrincipalViewStateEnumTypeTransformer() => _instance ??= const ImportedPrincipalViewStateEnumTypeTransformer._();

  const ImportedPrincipalViewStateEnumTypeTransformer._();

  String encode(ImportedPrincipalViewStateEnum data) => data._value;

  /// Returns the instance of [ImportedPrincipalViewStateEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  ImportedPrincipalViewStateEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is ImportedPrincipalViewStateEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'ACTIVE': return ImportedPrincipalViewStateEnum.ACTIVE;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static ImportedPrincipalViewStateEnumTypeTransformer? _instance;
}
