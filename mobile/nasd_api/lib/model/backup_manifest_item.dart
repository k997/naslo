//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class BackupManifestItem {
  /// Returns a new [BackupManifestItem] instance.
  BackupManifestItem({
    required this.relativePath,
    required this.type,
    required this.size,
  });

  String relativePath;

  BackupManifestItemTypeEnum type;

  int size;

  @override
  bool operator ==(Object other) => identical(this, other) || other is BackupManifestItem &&
    other.relativePath == relativePath &&
    other.type == type &&
    other.size == size;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (relativePath.hashCode) +
    (type.hashCode) +
    (size.hashCode);

  @override
  String toString() => 'BackupManifestItem[relativePath=$relativePath, type=$type, size=$size]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'relativePath'] = this.relativePath;
      json[r'type'] = this.type;
      json[r'size'] = this.size;
    return json;
  }

  /// Returns a new [BackupManifestItem] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static BackupManifestItem? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'relativePath'), 'Required key "BackupManifestItem[relativePath]" is missing from JSON.');
        assert(json[r'relativePath'] != null, 'Required key "BackupManifestItem[relativePath]" has a null value in JSON.');
        assert(json.containsKey(r'type'), 'Required key "BackupManifestItem[type]" is missing from JSON.');
        assert(json[r'type'] != null, 'Required key "BackupManifestItem[type]" has a null value in JSON.');
        assert(json.containsKey(r'size'), 'Required key "BackupManifestItem[size]" is missing from JSON.');
        assert(json[r'size'] != null, 'Required key "BackupManifestItem[size]" has a null value in JSON.');
        return true;
      }());

      return BackupManifestItem(
        relativePath: mapValueOfType<String>(json, r'relativePath')!,
        type: BackupManifestItemTypeEnum.fromJson(json[r'type'])!,
        size: mapValueOfType<int>(json, r'size')!,
      );
    }
    return null;
  }

  static List<BackupManifestItem> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <BackupManifestItem>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = BackupManifestItem.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, BackupManifestItem> mapFromJson(dynamic json) {
    final map = <String, BackupManifestItem>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = BackupManifestItem.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of BackupManifestItem-objects as value to a dart map
  static Map<String, List<BackupManifestItem>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<BackupManifestItem>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = BackupManifestItem.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'relativePath',
    'type',
    'size',
  };
}


enum BackupManifestItemTypeEnum {
  file._(r'file'),
  dir._(r'dir'),
  ;

  /// Instantiate a new enum with the provided value.
  const BackupManifestItemTypeEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [BackupManifestItemTypeEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static BackupManifestItemTypeEnum? fromJson(dynamic value) => BackupManifestItemTypeEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [BackupManifestItemTypeEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<BackupManifestItemTypeEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <BackupManifestItemTypeEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = BackupManifestItemTypeEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [BackupManifestItemTypeEnum] to String,
/// and [decode] dynamic data back to [BackupManifestItemTypeEnum].
class BackupManifestItemTypeEnumTypeTransformer {
  factory BackupManifestItemTypeEnumTypeTransformer() => _instance ??= const BackupManifestItemTypeEnumTypeTransformer._();

  const BackupManifestItemTypeEnumTypeTransformer._();

  String encode(BackupManifestItemTypeEnum data) => data._value;

  /// Returns the instance of [BackupManifestItemTypeEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  BackupManifestItemTypeEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is BackupManifestItemTypeEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'file': return BackupManifestItemTypeEnum.file;
        case r'dir': return BackupManifestItemTypeEnum.dir;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static BackupManifestItemTypeEnumTypeTransformer? _instance;
}
