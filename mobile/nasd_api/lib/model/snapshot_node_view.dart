//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SnapshotNodeView {
  /// Returns a new [SnapshotNodeView] instance.
  SnapshotNodeView({
    required this.relativePath,
    required this.type,
    required this.size,
  });

  String relativePath;

  SnapshotNodeViewTypeEnum type;

  int size;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SnapshotNodeView &&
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
  String toString() => 'SnapshotNodeView[relativePath=$relativePath, type=$type, size=$size]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'relativePath'] = this.relativePath;
      json[r'type'] = this.type;
      json[r'size'] = this.size;
    return json;
  }

  /// Returns a new [SnapshotNodeView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SnapshotNodeView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'relativePath'), 'Required key "SnapshotNodeView[relativePath]" is missing from JSON.');
        assert(json[r'relativePath'] != null, 'Required key "SnapshotNodeView[relativePath]" has a null value in JSON.');
        assert(json.containsKey(r'type'), 'Required key "SnapshotNodeView[type]" is missing from JSON.');
        assert(json[r'type'] != null, 'Required key "SnapshotNodeView[type]" has a null value in JSON.');
        assert(json.containsKey(r'size'), 'Required key "SnapshotNodeView[size]" is missing from JSON.');
        assert(json[r'size'] != null, 'Required key "SnapshotNodeView[size]" has a null value in JSON.');
        return true;
      }());

      return SnapshotNodeView(
        relativePath: mapValueOfType<String>(json, r'relativePath')!,
        type: SnapshotNodeViewTypeEnum.fromJson(json[r'type'])!,
        size: mapValueOfType<int>(json, r'size')!,
      );
    }
    return null;
  }

  static List<SnapshotNodeView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SnapshotNodeView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SnapshotNodeView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SnapshotNodeView> mapFromJson(dynamic json) {
    final map = <String, SnapshotNodeView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SnapshotNodeView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SnapshotNodeView-objects as value to a dart map
  static Map<String, List<SnapshotNodeView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SnapshotNodeView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SnapshotNodeView.listFromJson(entry.value, growable: growable,);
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


enum SnapshotNodeViewTypeEnum {
  file._(r'file'),
  dir._(r'dir'),
  ;

  /// Instantiate a new enum with the provided value.
  const SnapshotNodeViewTypeEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [SnapshotNodeViewTypeEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static SnapshotNodeViewTypeEnum? fromJson(dynamic value) => SnapshotNodeViewTypeEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [SnapshotNodeViewTypeEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<SnapshotNodeViewTypeEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SnapshotNodeViewTypeEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SnapshotNodeViewTypeEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [SnapshotNodeViewTypeEnum] to String,
/// and [decode] dynamic data back to [SnapshotNodeViewTypeEnum].
class SnapshotNodeViewTypeEnumTypeTransformer {
  factory SnapshotNodeViewTypeEnumTypeTransformer() => _instance ??= const SnapshotNodeViewTypeEnumTypeTransformer._();

  const SnapshotNodeViewTypeEnumTypeTransformer._();

  String encode(SnapshotNodeViewTypeEnum data) => data._value;

  /// Returns the instance of [SnapshotNodeViewTypeEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  SnapshotNodeViewTypeEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is SnapshotNodeViewTypeEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'file': return SnapshotNodeViewTypeEnum.file;
        case r'dir': return SnapshotNodeViewTypeEnum.dir;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static SnapshotNodeViewTypeEnumTypeTransformer? _instance;
}
