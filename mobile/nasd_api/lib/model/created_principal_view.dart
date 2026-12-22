//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class CreatedPrincipalView {
  /// Returns a new [CreatedPrincipalView] instance.
  CreatedPrincipalView({
    required this.uid,
    required this.source_,
    required this.type,
    required this.name,
    required this.state,
    required this.createdAt,
  });

  /// NAS 铸的新稳定 uid(usr-/grp- 前缀)
  String uid;

  /// NAS-managed 创建恒 LOCAL
  CreatedPrincipalViewSource_Enum source_;

  CreatedPrincipalViewTypeEnum type;

  String name;

  CreatedPrincipalViewStateEnum state;

  /// 定宽 jsonx UTC
  String createdAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is CreatedPrincipalView &&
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
  String toString() => 'CreatedPrincipalView[uid=$uid, source_=$source_, type=$type, name=$name, state=$state, createdAt=$createdAt]';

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

  /// Returns a new [CreatedPrincipalView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static CreatedPrincipalView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "CreatedPrincipalView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "CreatedPrincipalView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'source'), 'Required key "CreatedPrincipalView[source]" is missing from JSON.');
        assert(json[r'source'] != null, 'Required key "CreatedPrincipalView[source]" has a null value in JSON.');
        assert(json.containsKey(r'type'), 'Required key "CreatedPrincipalView[type]" is missing from JSON.');
        assert(json[r'type'] != null, 'Required key "CreatedPrincipalView[type]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "CreatedPrincipalView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "CreatedPrincipalView[name]" has a null value in JSON.');
        assert(json.containsKey(r'state'), 'Required key "CreatedPrincipalView[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "CreatedPrincipalView[state]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "CreatedPrincipalView[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "CreatedPrincipalView[createdAt]" has a null value in JSON.');
        return true;
      }());

      return CreatedPrincipalView(
        uid: mapValueOfType<String>(json, r'uid')!,
        source_: CreatedPrincipalViewSource_Enum.fromJson(json[r'source'])!,
        type: CreatedPrincipalViewTypeEnum.fromJson(json[r'type'])!,
        name: mapValueOfType<String>(json, r'name')!,
        state: CreatedPrincipalViewStateEnum.fromJson(json[r'state'])!,
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
      );
    }
    return null;
  }

  static List<CreatedPrincipalView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <CreatedPrincipalView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = CreatedPrincipalView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, CreatedPrincipalView> mapFromJson(dynamic json) {
    final map = <String, CreatedPrincipalView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = CreatedPrincipalView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of CreatedPrincipalView-objects as value to a dart map
  static Map<String, List<CreatedPrincipalView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<CreatedPrincipalView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = CreatedPrincipalView.listFromJson(entry.value, growable: growable,);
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

/// NAS-managed 创建恒 LOCAL
enum CreatedPrincipalViewSource_Enum {
  LOCAL._(r'LOCAL'),
  ;

  /// Instantiate a new enum with the provided value.
  const CreatedPrincipalViewSource_Enum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [CreatedPrincipalViewSource_Enum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static CreatedPrincipalViewSource_Enum? fromJson(dynamic value) => CreatedPrincipalViewSource_EnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [CreatedPrincipalViewSource_Enum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<CreatedPrincipalViewSource_Enum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <CreatedPrincipalViewSource_Enum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = CreatedPrincipalViewSource_Enum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [CreatedPrincipalViewSource_Enum] to String,
/// and [decode] dynamic data back to [CreatedPrincipalViewSource_Enum].
class CreatedPrincipalViewSource_EnumTypeTransformer {
  factory CreatedPrincipalViewSource_EnumTypeTransformer() => _instance ??= const CreatedPrincipalViewSource_EnumTypeTransformer._();

  const CreatedPrincipalViewSource_EnumTypeTransformer._();

  String encode(CreatedPrincipalViewSource_Enum data) => data._value;

  /// Returns the instance of [CreatedPrincipalViewSource_Enum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  CreatedPrincipalViewSource_Enum? decode(dynamic data, {bool allowNull = true}) {
    if (data is CreatedPrincipalViewSource_Enum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'LOCAL': return CreatedPrincipalViewSource_Enum.LOCAL;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static CreatedPrincipalViewSource_EnumTypeTransformer? _instance;
}



enum CreatedPrincipalViewTypeEnum {
  USER._(r'USER'),
  GROUP._(r'GROUP'),
  ;

  /// Instantiate a new enum with the provided value.
  const CreatedPrincipalViewTypeEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [CreatedPrincipalViewTypeEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static CreatedPrincipalViewTypeEnum? fromJson(dynamic value) => CreatedPrincipalViewTypeEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [CreatedPrincipalViewTypeEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<CreatedPrincipalViewTypeEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <CreatedPrincipalViewTypeEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = CreatedPrincipalViewTypeEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [CreatedPrincipalViewTypeEnum] to String,
/// and [decode] dynamic data back to [CreatedPrincipalViewTypeEnum].
class CreatedPrincipalViewTypeEnumTypeTransformer {
  factory CreatedPrincipalViewTypeEnumTypeTransformer() => _instance ??= const CreatedPrincipalViewTypeEnumTypeTransformer._();

  const CreatedPrincipalViewTypeEnumTypeTransformer._();

  String encode(CreatedPrincipalViewTypeEnum data) => data._value;

  /// Returns the instance of [CreatedPrincipalViewTypeEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  CreatedPrincipalViewTypeEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is CreatedPrincipalViewTypeEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'USER': return CreatedPrincipalViewTypeEnum.USER;
        case r'GROUP': return CreatedPrincipalViewTypeEnum.GROUP;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static CreatedPrincipalViewTypeEnumTypeTransformer? _instance;
}



enum CreatedPrincipalViewStateEnum {
  ACTIVE._(r'ACTIVE'),
  ;

  /// Instantiate a new enum with the provided value.
  const CreatedPrincipalViewStateEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [CreatedPrincipalViewStateEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static CreatedPrincipalViewStateEnum? fromJson(dynamic value) => CreatedPrincipalViewStateEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [CreatedPrincipalViewStateEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<CreatedPrincipalViewStateEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <CreatedPrincipalViewStateEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = CreatedPrincipalViewStateEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [CreatedPrincipalViewStateEnum] to String,
/// and [decode] dynamic data back to [CreatedPrincipalViewStateEnum].
class CreatedPrincipalViewStateEnumTypeTransformer {
  factory CreatedPrincipalViewStateEnumTypeTransformer() => _instance ??= const CreatedPrincipalViewStateEnumTypeTransformer._();

  const CreatedPrincipalViewStateEnumTypeTransformer._();

  String encode(CreatedPrincipalViewStateEnum data) => data._value;

  /// Returns the instance of [CreatedPrincipalViewStateEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  CreatedPrincipalViewStateEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is CreatedPrincipalViewStateEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'ACTIVE': return CreatedPrincipalViewStateEnum.ACTIVE;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static CreatedPrincipalViewStateEnumTypeTransformer? _instance;
}
