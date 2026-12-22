//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class FilesBatchRequest {
  /// Returns a new [FilesBatchRequest] instance.
  FilesBatchRequest({
    required this.kind,
    required this.rootId,
    this.dstRootId,
    this.items = const [],
  });

  FilesBatchRequestKindEnum kind;

  String rootId;

  /// copy/move 必需;delete 必须缺席
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? dstRootId;

  List<FilesBatchRequestItemsInner> items;

  @override
  bool operator ==(Object other) => identical(this, other) || other is FilesBatchRequest &&
    other.kind == kind &&
    other.rootId == rootId &&
    other.dstRootId == dstRootId &&
    _deepEquality.equals(other.items, items);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (kind.hashCode) +
    (rootId.hashCode) +
    (dstRootId == null ? 0 : dstRootId!.hashCode) +
    (items.hashCode);

  @override
  String toString() => 'FilesBatchRequest[kind=$kind, rootId=$rootId, dstRootId=$dstRootId, items=$items]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'kind'] = this.kind;
      json[r'rootId'] = this.rootId;
    if (this.dstRootId != null) {
      json[r'dstRootId'] = this.dstRootId;
    } else {
      json[r'dstRootId'] = null;
    }
      json[r'items'] = this.items;
    return json;
  }

  /// Returns a new [FilesBatchRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static FilesBatchRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'kind'), 'Required key "FilesBatchRequest[kind]" is missing from JSON.');
        assert(json[r'kind'] != null, 'Required key "FilesBatchRequest[kind]" has a null value in JSON.');
        assert(json.containsKey(r'rootId'), 'Required key "FilesBatchRequest[rootId]" is missing from JSON.');
        assert(json[r'rootId'] != null, 'Required key "FilesBatchRequest[rootId]" has a null value in JSON.');
        assert(json.containsKey(r'items'), 'Required key "FilesBatchRequest[items]" is missing from JSON.');
        assert(json[r'items'] != null, 'Required key "FilesBatchRequest[items]" has a null value in JSON.');
        return true;
      }());

      return FilesBatchRequest(
        kind: FilesBatchRequestKindEnum.fromJson(json[r'kind'])!,
        rootId: mapValueOfType<String>(json, r'rootId')!,
        dstRootId: mapValueOfType<String>(json, r'dstRootId'),
        items: FilesBatchRequestItemsInner.listFromJson(json[r'items']),
      );
    }
    return null;
  }

  static List<FilesBatchRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesBatchRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesBatchRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, FilesBatchRequest> mapFromJson(dynamic json) {
    final map = <String, FilesBatchRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = FilesBatchRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of FilesBatchRequest-objects as value to a dart map
  static Map<String, List<FilesBatchRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<FilesBatchRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = FilesBatchRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'kind',
    'rootId',
    'items',
  };
}


enum FilesBatchRequestKindEnum {
  filesPeriodCopy._(r'files.copy'),
  filesPeriodMove._(r'files.move'),
  filesPeriodDelete._(r'files.delete'),
  ;

  /// Instantiate a new enum with the provided value.
  const FilesBatchRequestKindEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [FilesBatchRequestKindEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static FilesBatchRequestKindEnum? fromJson(dynamic value) => FilesBatchRequestKindEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [FilesBatchRequestKindEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<FilesBatchRequestKindEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesBatchRequestKindEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesBatchRequestKindEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [FilesBatchRequestKindEnum] to String,
/// and [decode] dynamic data back to [FilesBatchRequestKindEnum].
class FilesBatchRequestKindEnumTypeTransformer {
  factory FilesBatchRequestKindEnumTypeTransformer() => _instance ??= const FilesBatchRequestKindEnumTypeTransformer._();

  const FilesBatchRequestKindEnumTypeTransformer._();

  String encode(FilesBatchRequestKindEnum data) => data._value;

  /// Returns the instance of [FilesBatchRequestKindEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  FilesBatchRequestKindEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is FilesBatchRequestKindEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'files.copy': return FilesBatchRequestKindEnum.filesPeriodCopy;
        case r'files.move': return FilesBatchRequestKindEnum.filesPeriodMove;
        case r'files.delete': return FilesBatchRequestKindEnum.filesPeriodDelete;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static FilesBatchRequestKindEnumTypeTransformer? _instance;
}
