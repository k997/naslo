//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ExternalEntryView {
  /// Returns a new [ExternalEntryView] instance.
  ExternalEntryView({
    required this.name,
    required this.path,
    required this.type,
    required this.size,
  });

  String name;

  /// 快照内绝对地址
  String path;

  ExternalEntryViewTypeEnum type;

  int size;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ExternalEntryView &&
    other.name == name &&
    other.path == path &&
    other.type == type &&
    other.size == size;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (name.hashCode) +
    (path.hashCode) +
    (type.hashCode) +
    (size.hashCode);

  @override
  String toString() => 'ExternalEntryView[name=$name, path=$path, type=$type, size=$size]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'name'] = this.name;
      json[r'path'] = this.path;
      json[r'type'] = this.type;
      json[r'size'] = this.size;
    return json;
  }

  /// Returns a new [ExternalEntryView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ExternalEntryView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'name'), 'Required key "ExternalEntryView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "ExternalEntryView[name]" has a null value in JSON.');
        assert(json.containsKey(r'path'), 'Required key "ExternalEntryView[path]" is missing from JSON.');
        assert(json[r'path'] != null, 'Required key "ExternalEntryView[path]" has a null value in JSON.');
        assert(json.containsKey(r'type'), 'Required key "ExternalEntryView[type]" is missing from JSON.');
        assert(json[r'type'] != null, 'Required key "ExternalEntryView[type]" has a null value in JSON.');
        assert(json.containsKey(r'size'), 'Required key "ExternalEntryView[size]" is missing from JSON.');
        assert(json[r'size'] != null, 'Required key "ExternalEntryView[size]" has a null value in JSON.');
        return true;
      }());

      return ExternalEntryView(
        name: mapValueOfType<String>(json, r'name')!,
        path: mapValueOfType<String>(json, r'path')!,
        type: ExternalEntryViewTypeEnum.fromJson(json[r'type'])!,
        size: mapValueOfType<int>(json, r'size')!,
      );
    }
    return null;
  }

  static List<ExternalEntryView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ExternalEntryView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ExternalEntryView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ExternalEntryView> mapFromJson(dynamic json) {
    final map = <String, ExternalEntryView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ExternalEntryView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ExternalEntryView-objects as value to a dart map
  static Map<String, List<ExternalEntryView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ExternalEntryView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ExternalEntryView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'name',
    'path',
    'type',
    'size',
  };
}


enum ExternalEntryViewTypeEnum {
  file._(r'file'),
  dir._(r'dir'),
  ;

  /// Instantiate a new enum with the provided value.
  const ExternalEntryViewTypeEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [ExternalEntryViewTypeEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static ExternalEntryViewTypeEnum? fromJson(dynamic value) => ExternalEntryViewTypeEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [ExternalEntryViewTypeEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<ExternalEntryViewTypeEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ExternalEntryViewTypeEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ExternalEntryViewTypeEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [ExternalEntryViewTypeEnum] to String,
/// and [decode] dynamic data back to [ExternalEntryViewTypeEnum].
class ExternalEntryViewTypeEnumTypeTransformer {
  factory ExternalEntryViewTypeEnumTypeTransformer() => _instance ??= const ExternalEntryViewTypeEnumTypeTransformer._();

  const ExternalEntryViewTypeEnumTypeTransformer._();

  String encode(ExternalEntryViewTypeEnum data) => data._value;

  /// Returns the instance of [ExternalEntryViewTypeEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  ExternalEntryViewTypeEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is ExternalEntryViewTypeEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'file': return ExternalEntryViewTypeEnum.file;
        case r'dir': return ExternalEntryViewTypeEnum.dir;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static ExternalEntryViewTypeEnumTypeTransformer? _instance;
}
