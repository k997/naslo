//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class FilesListRequest {
  /// Returns a new [FilesListRequest] instance.
  FilesListRequest({
    required this.rootId,
    this.path,
    this.limit,
    this.cursor,
    this.sort,
    this.order,
    this.afterValue,
  });

  String rootId;

  /// 根相对;根本身为 \"\"
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? path;

  /// Minimum value: 1
  /// Maximum value: 500
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? limit;

  /// 签名续页游标(绑定 root+path+目录身份+排序词形)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? cursor;

  /// 列表排序键(naslo-nub6p);空词/缺省 = name(字节序)
  FilesListRequestSortEnum? sort;

  /// 排序方向;空词/缺省 = asc。size/mtime 按 (键值
  FilesListRequestOrderEnum? order;

  /// 续页锚的键值回传——size/mtime 键的续页必带且逐字回传 nextCursorValue(0 是合法锚值
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? afterValue;

  @override
  bool operator ==(Object other) => identical(this, other) || other is FilesListRequest &&
    other.rootId == rootId &&
    other.path == path &&
    other.limit == limit &&
    other.cursor == cursor &&
    other.sort == sort &&
    other.order == order &&
    other.afterValue == afterValue;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (rootId.hashCode) +
    (path == null ? 0 : path!.hashCode) +
    (limit == null ? 0 : limit!.hashCode) +
    (cursor == null ? 0 : cursor!.hashCode) +
    (sort == null ? 0 : sort!.hashCode) +
    (order == null ? 0 : order!.hashCode) +
    (afterValue == null ? 0 : afterValue!.hashCode);

  @override
  String toString() => 'FilesListRequest[rootId=$rootId, path=$path, limit=$limit, cursor=$cursor, sort=$sort, order=$order, afterValue=$afterValue]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'rootId'] = this.rootId;
    if (this.path != null) {
      json[r'path'] = this.path;
    } else {
      json[r'path'] = null;
    }
    if (this.limit != null) {
      json[r'limit'] = this.limit;
    } else {
      json[r'limit'] = null;
    }
    if (this.cursor != null) {
      json[r'cursor'] = this.cursor;
    } else {
      json[r'cursor'] = null;
    }
    if (this.sort != null) {
      json[r'sort'] = this.sort;
    } else {
      json[r'sort'] = null;
    }
    if (this.order != null) {
      json[r'order'] = this.order;
    } else {
      json[r'order'] = null;
    }
    if (this.afterValue != null) {
      json[r'afterValue'] = this.afterValue;
    } else {
      json[r'afterValue'] = null;
    }
    return json;
  }

  /// Returns a new [FilesListRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static FilesListRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'rootId'), 'Required key "FilesListRequest[rootId]" is missing from JSON.');
        assert(json[r'rootId'] != null, 'Required key "FilesListRequest[rootId]" has a null value in JSON.');
        return true;
      }());

      return FilesListRequest(
        rootId: mapValueOfType<String>(json, r'rootId')!,
        path: mapValueOfType<String>(json, r'path'),
        limit: mapValueOfType<int>(json, r'limit'),
        cursor: mapValueOfType<String>(json, r'cursor'),
        sort: FilesListRequestSortEnum.fromJson(json[r'sort']),
        order: FilesListRequestOrderEnum.fromJson(json[r'order']),
        afterValue: mapValueOfType<int>(json, r'afterValue'),
      );
    }
    return null;
  }

  static List<FilesListRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesListRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesListRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, FilesListRequest> mapFromJson(dynamic json) {
    final map = <String, FilesListRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = FilesListRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of FilesListRequest-objects as value to a dart map
  static Map<String, List<FilesListRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<FilesListRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = FilesListRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'rootId',
  };
}

/// 列表排序键(naslo-nub6p);空词/缺省 = name(字节序)
enum FilesListRequestSortEnum {
  name._(r'name'),
  size._(r'size'),
  mtime._(r'mtime'),
  ;

  /// Instantiate a new enum with the provided value.
  const FilesListRequestSortEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [FilesListRequestSortEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static FilesListRequestSortEnum? fromJson(dynamic value) => FilesListRequestSortEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [FilesListRequestSortEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<FilesListRequestSortEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesListRequestSortEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesListRequestSortEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [FilesListRequestSortEnum] to String,
/// and [decode] dynamic data back to [FilesListRequestSortEnum].
class FilesListRequestSortEnumTypeTransformer {
  factory FilesListRequestSortEnumTypeTransformer() => _instance ??= const FilesListRequestSortEnumTypeTransformer._();

  const FilesListRequestSortEnumTypeTransformer._();

  String encode(FilesListRequestSortEnum data) => data._value;

  /// Returns the instance of [FilesListRequestSortEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  FilesListRequestSortEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is FilesListRequestSortEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'name': return FilesListRequestSortEnum.name;
        case r'size': return FilesListRequestSortEnum.size;
        case r'mtime': return FilesListRequestSortEnum.mtime;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static FilesListRequestSortEnumTypeTransformer? _instance;
}


/// 排序方向;空词/缺省 = asc。size/mtime 按 (键值
enum FilesListRequestOrderEnum {
  asc._(r'asc'),
  desc._(r'desc'),
  ;

  /// Instantiate a new enum with the provided value.
  const FilesListRequestOrderEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [FilesListRequestOrderEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static FilesListRequestOrderEnum? fromJson(dynamic value) => FilesListRequestOrderEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [FilesListRequestOrderEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<FilesListRequestOrderEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesListRequestOrderEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesListRequestOrderEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [FilesListRequestOrderEnum] to String,
/// and [decode] dynamic data back to [FilesListRequestOrderEnum].
class FilesListRequestOrderEnumTypeTransformer {
  factory FilesListRequestOrderEnumTypeTransformer() => _instance ??= const FilesListRequestOrderEnumTypeTransformer._();

  const FilesListRequestOrderEnumTypeTransformer._();

  String encode(FilesListRequestOrderEnum data) => data._value;

  /// Returns the instance of [FilesListRequestOrderEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  FilesListRequestOrderEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is FilesListRequestOrderEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'asc': return FilesListRequestOrderEnum.asc;
        case r'desc': return FilesListRequestOrderEnum.desc;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static FilesListRequestOrderEnumTypeTransformer? _instance;
}
