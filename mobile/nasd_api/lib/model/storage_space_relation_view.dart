//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageSpaceRelationView {
  /// Returns a new [StorageSpaceRelationView] instance.
  StorageSpaceRelationView({
    required this.otherSpaceUid,
    required this.kind,
  });

  String otherSpaceUid;

  /// 冻结关系词表 token(域 space_topology.go)
  StorageSpaceRelationViewKindEnum kind;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageSpaceRelationView &&
    other.otherSpaceUid == otherSpaceUid &&
    other.kind == kind;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (otherSpaceUid.hashCode) +
    (kind.hashCode);

  @override
  String toString() => 'StorageSpaceRelationView[otherSpaceUid=$otherSpaceUid, kind=$kind]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'otherSpaceUid'] = this.otherSpaceUid;
      json[r'kind'] = this.kind;
    return json;
  }

  /// Returns a new [StorageSpaceRelationView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageSpaceRelationView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'otherSpaceUid'), 'Required key "StorageSpaceRelationView[otherSpaceUid]" is missing from JSON.');
        assert(json[r'otherSpaceUid'] != null, 'Required key "StorageSpaceRelationView[otherSpaceUid]" has a null value in JSON.');
        assert(json.containsKey(r'kind'), 'Required key "StorageSpaceRelationView[kind]" is missing from JSON.');
        assert(json[r'kind'] != null, 'Required key "StorageSpaceRelationView[kind]" has a null value in JSON.');
        return true;
      }());

      return StorageSpaceRelationView(
        otherSpaceUid: mapValueOfType<String>(json, r'otherSpaceUid')!,
        kind: StorageSpaceRelationViewKindEnum.fromJson(json[r'kind'])!,
      );
    }
    return null;
  }

  static List<StorageSpaceRelationView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageSpaceRelationView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageSpaceRelationView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageSpaceRelationView> mapFromJson(dynamic json) {
    final map = <String, StorageSpaceRelationView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageSpaceRelationView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageSpaceRelationView-objects as value to a dart map
  static Map<String, List<StorageSpaceRelationView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageSpaceRelationView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageSpaceRelationView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'otherSpaceUid',
    'kind',
  };
}

/// 冻结关系词表 token(域 space_topology.go)
enum StorageSpaceRelationViewKindEnum {
  NESTED_UNDER._(r'NESTED_UNDER'),
  CARRIES._(r'CARRIES'),
  SHARED_BACKEND_FS._(r'SHARED_BACKEND_FS'),
  SHARED_DISK._(r'SHARED_DISK'),
  ;

  /// Instantiate a new enum with the provided value.
  const StorageSpaceRelationViewKindEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [StorageSpaceRelationViewKindEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static StorageSpaceRelationViewKindEnum? fromJson(dynamic value) => StorageSpaceRelationViewKindEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [StorageSpaceRelationViewKindEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<StorageSpaceRelationViewKindEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageSpaceRelationViewKindEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageSpaceRelationViewKindEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [StorageSpaceRelationViewKindEnum] to String,
/// and [decode] dynamic data back to [StorageSpaceRelationViewKindEnum].
class StorageSpaceRelationViewKindEnumTypeTransformer {
  factory StorageSpaceRelationViewKindEnumTypeTransformer() => _instance ??= const StorageSpaceRelationViewKindEnumTypeTransformer._();

  const StorageSpaceRelationViewKindEnumTypeTransformer._();

  String encode(StorageSpaceRelationViewKindEnum data) => data._value;

  /// Returns the instance of [StorageSpaceRelationViewKindEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  StorageSpaceRelationViewKindEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is StorageSpaceRelationViewKindEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'NESTED_UNDER': return StorageSpaceRelationViewKindEnum.NESTED_UNDER;
        case r'CARRIES': return StorageSpaceRelationViewKindEnum.CARRIES;
        case r'SHARED_BACKEND_FS': return StorageSpaceRelationViewKindEnum.SHARED_BACKEND_FS;
        case r'SHARED_DISK': return StorageSpaceRelationViewKindEnum.SHARED_DISK;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static StorageSpaceRelationViewKindEnumTypeTransformer? _instance;
}
