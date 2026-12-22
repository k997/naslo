//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class FilesArchiveCreateRequest {
  /// Returns a new [FilesArchiveCreateRequest] instance.
  FilesArchiveCreateRequest({
    required this.rootId,
    this.items = const [],
    required this.format,
    required this.output,
  });

  /// 源 Storage UID
  String rootId;

  List<FilesArchiveCreateItem> items;

  FilesArchiveCreateRequestFormatEnum format;

  FilesArchiveOutput output;

  @override
  bool operator ==(Object other) => identical(this, other) || other is FilesArchiveCreateRequest &&
    other.rootId == rootId &&
    _deepEquality.equals(other.items, items) &&
    other.format == format &&
    other.output == output;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (rootId.hashCode) +
    (items.hashCode) +
    (format.hashCode) +
    (output.hashCode);

  @override
  String toString() => 'FilesArchiveCreateRequest[rootId=$rootId, items=$items, format=$format, output=$output]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'rootId'] = this.rootId;
      json[r'items'] = this.items;
      json[r'format'] = this.format;
      json[r'output'] = this.output;
    return json;
  }

  /// Returns a new [FilesArchiveCreateRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static FilesArchiveCreateRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'rootId'), 'Required key "FilesArchiveCreateRequest[rootId]" is missing from JSON.');
        assert(json[r'rootId'] != null, 'Required key "FilesArchiveCreateRequest[rootId]" has a null value in JSON.');
        assert(json.containsKey(r'items'), 'Required key "FilesArchiveCreateRequest[items]" is missing from JSON.');
        assert(json[r'items'] != null, 'Required key "FilesArchiveCreateRequest[items]" has a null value in JSON.');
        assert(json.containsKey(r'format'), 'Required key "FilesArchiveCreateRequest[format]" is missing from JSON.');
        assert(json[r'format'] != null, 'Required key "FilesArchiveCreateRequest[format]" has a null value in JSON.');
        assert(json.containsKey(r'output'), 'Required key "FilesArchiveCreateRequest[output]" is missing from JSON.');
        assert(json[r'output'] != null, 'Required key "FilesArchiveCreateRequest[output]" has a null value in JSON.');
        return true;
      }());

      return FilesArchiveCreateRequest(
        rootId: mapValueOfType<String>(json, r'rootId')!,
        items: FilesArchiveCreateItem.listFromJson(json[r'items']),
        format: FilesArchiveCreateRequestFormatEnum.fromJson(json[r'format'])!,
        output: FilesArchiveOutput.fromJson(json[r'output'])!,
      );
    }
    return null;
  }

  static List<FilesArchiveCreateRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesArchiveCreateRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesArchiveCreateRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, FilesArchiveCreateRequest> mapFromJson(dynamic json) {
    final map = <String, FilesArchiveCreateRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = FilesArchiveCreateRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of FilesArchiveCreateRequest-objects as value to a dart map
  static Map<String, List<FilesArchiveCreateRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<FilesArchiveCreateRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = FilesArchiveCreateRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'rootId',
    'items',
    'format',
    'output',
  };
}


enum FilesArchiveCreateRequestFormatEnum {
  zip._(r'zip'),
  tarPeriodGz._(r'tar.gz'),
  ;

  /// Instantiate a new enum with the provided value.
  const FilesArchiveCreateRequestFormatEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [FilesArchiveCreateRequestFormatEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static FilesArchiveCreateRequestFormatEnum? fromJson(dynamic value) => FilesArchiveCreateRequestFormatEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [FilesArchiveCreateRequestFormatEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<FilesArchiveCreateRequestFormatEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesArchiveCreateRequestFormatEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesArchiveCreateRequestFormatEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [FilesArchiveCreateRequestFormatEnum] to String,
/// and [decode] dynamic data back to [FilesArchiveCreateRequestFormatEnum].
class FilesArchiveCreateRequestFormatEnumTypeTransformer {
  factory FilesArchiveCreateRequestFormatEnumTypeTransformer() => _instance ??= const FilesArchiveCreateRequestFormatEnumTypeTransformer._();

  const FilesArchiveCreateRequestFormatEnumTypeTransformer._();

  String encode(FilesArchiveCreateRequestFormatEnum data) => data._value;

  /// Returns the instance of [FilesArchiveCreateRequestFormatEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  FilesArchiveCreateRequestFormatEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is FilesArchiveCreateRequestFormatEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'zip': return FilesArchiveCreateRequestFormatEnum.zip;
        case r'tar.gz': return FilesArchiveCreateRequestFormatEnum.tarPeriodGz;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static FilesArchiveCreateRequestFormatEnumTypeTransformer? _instance;
}
