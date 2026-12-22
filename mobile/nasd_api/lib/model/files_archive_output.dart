//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class FilesArchiveOutput {
  /// Returns a new [FilesArchiveOutput] instance.
  FilesArchiveOutput({
    required this.mode,
    this.rootId,
    this.path,
  });

  FilesArchiveOutputModeEnum mode;

  /// save 模式的目标 Storage UID
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? rootId;

  /// save 模式的 Storage 根相对目标路径;必须不存在
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? path;

  @override
  bool operator ==(Object other) => identical(this, other) || other is FilesArchiveOutput &&
    other.mode == mode &&
    other.rootId == rootId &&
    other.path == path;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (mode.hashCode) +
    (rootId == null ? 0 : rootId!.hashCode) +
    (path == null ? 0 : path!.hashCode);

  @override
  String toString() => 'FilesArchiveOutput[mode=$mode, rootId=$rootId, path=$path]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'mode'] = this.mode;
    if (this.rootId != null) {
      json[r'rootId'] = this.rootId;
    } else {
      json[r'rootId'] = null;
    }
    if (this.path != null) {
      json[r'path'] = this.path;
    } else {
      json[r'path'] = null;
    }
    return json;
  }

  /// Returns a new [FilesArchiveOutput] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static FilesArchiveOutput? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'mode'), 'Required key "FilesArchiveOutput[mode]" is missing from JSON.');
        assert(json[r'mode'] != null, 'Required key "FilesArchiveOutput[mode]" has a null value in JSON.');
        return true;
      }());

      return FilesArchiveOutput(
        mode: FilesArchiveOutputModeEnum.fromJson(json[r'mode'])!,
        rootId: mapValueOfType<String>(json, r'rootId'),
        path: mapValueOfType<String>(json, r'path'),
      );
    }
    return null;
  }

  static List<FilesArchiveOutput> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesArchiveOutput>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesArchiveOutput.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, FilesArchiveOutput> mapFromJson(dynamic json) {
    final map = <String, FilesArchiveOutput>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = FilesArchiveOutput.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of FilesArchiveOutput-objects as value to a dart map
  static Map<String, List<FilesArchiveOutput>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<FilesArchiveOutput>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = FilesArchiveOutput.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'mode',
  };
}


enum FilesArchiveOutputModeEnum {
  download._(r'download'),
  save._(r'save'),
  ;

  /// Instantiate a new enum with the provided value.
  const FilesArchiveOutputModeEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [FilesArchiveOutputModeEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static FilesArchiveOutputModeEnum? fromJson(dynamic value) => FilesArchiveOutputModeEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [FilesArchiveOutputModeEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<FilesArchiveOutputModeEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesArchiveOutputModeEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesArchiveOutputModeEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [FilesArchiveOutputModeEnum] to String,
/// and [decode] dynamic data back to [FilesArchiveOutputModeEnum].
class FilesArchiveOutputModeEnumTypeTransformer {
  factory FilesArchiveOutputModeEnumTypeTransformer() => _instance ??= const FilesArchiveOutputModeEnumTypeTransformer._();

  const FilesArchiveOutputModeEnumTypeTransformer._();

  String encode(FilesArchiveOutputModeEnum data) => data._value;

  /// Returns the instance of [FilesArchiveOutputModeEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  FilesArchiveOutputModeEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is FilesArchiveOutputModeEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'download': return FilesArchiveOutputModeEnum.download;
        case r'save': return FilesArchiveOutputModeEnum.save;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static FilesArchiveOutputModeEnumTypeTransformer? _instance;
}
