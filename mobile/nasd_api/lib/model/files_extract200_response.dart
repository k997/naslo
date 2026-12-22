//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class FilesExtract200Response {
  /// Returns a new [FilesExtract200Response] instance.
  FilesExtract200Response({
    this.uid,
    this.state,
    this.total,
    this.done,
    this.failed,
    this.unresolved,
    this.failures = const [],
    this.failuresTruncated,
    this.errors = const [],
  });

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? uid;

  FilesExtract200ResponseStateEnum? state;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? total;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? done;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? failed;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? unresolved;

  List<FilesExtract200ResponseFailuresInner> failures;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? failuresTruncated;

  List<String> errors;

  @override
  bool operator ==(Object other) => identical(this, other) || other is FilesExtract200Response &&
    other.uid == uid &&
    other.state == state &&
    other.total == total &&
    other.done == done &&
    other.failed == failed &&
    other.unresolved == unresolved &&
    _deepEquality.equals(other.failures, failures) &&
    other.failuresTruncated == failuresTruncated &&
    _deepEquality.equals(other.errors, errors);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid == null ? 0 : uid!.hashCode) +
    (state == null ? 0 : state!.hashCode) +
    (total == null ? 0 : total!.hashCode) +
    (done == null ? 0 : done!.hashCode) +
    (failed == null ? 0 : failed!.hashCode) +
    (unresolved == null ? 0 : unresolved!.hashCode) +
    (failures.hashCode) +
    (failuresTruncated == null ? 0 : failuresTruncated!.hashCode) +
    (errors.hashCode);

  @override
  String toString() => 'FilesExtract200Response[uid=$uid, state=$state, total=$total, done=$done, failed=$failed, unresolved=$unresolved, failures=$failures, failuresTruncated=$failuresTruncated, errors=$errors]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
    if (this.uid != null) {
      json[r'uid'] = this.uid;
    } else {
      json[r'uid'] = null;
    }
    if (this.state != null) {
      json[r'state'] = this.state;
    } else {
      json[r'state'] = null;
    }
    if (this.total != null) {
      json[r'total'] = this.total;
    } else {
      json[r'total'] = null;
    }
    if (this.done != null) {
      json[r'done'] = this.done;
    } else {
      json[r'done'] = null;
    }
    if (this.failed != null) {
      json[r'failed'] = this.failed;
    } else {
      json[r'failed'] = null;
    }
    if (this.unresolved != null) {
      json[r'unresolved'] = this.unresolved;
    } else {
      json[r'unresolved'] = null;
    }
      json[r'failures'] = this.failures;
    if (this.failuresTruncated != null) {
      json[r'failuresTruncated'] = this.failuresTruncated;
    } else {
      json[r'failuresTruncated'] = null;
    }
      json[r'errors'] = this.errors;
    return json;
  }

  /// Returns a new [FilesExtract200Response] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static FilesExtract200Response? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        return true;
      }());

      return FilesExtract200Response(
        uid: mapValueOfType<String>(json, r'uid'),
        state: FilesExtract200ResponseStateEnum.fromJson(json[r'state']),
        total: mapValueOfType<int>(json, r'total'),
        done: mapValueOfType<int>(json, r'done'),
        failed: mapValueOfType<int>(json, r'failed'),
        unresolved: mapValueOfType<int>(json, r'unresolved'),
        failures: FilesExtract200ResponseFailuresInner.listFromJson(json[r'failures']),
        failuresTruncated: mapValueOfType<bool>(json, r'failuresTruncated'),
        errors: json[r'errors'] is Iterable
            ? (json[r'errors'] as Iterable).cast<String>().toList(growable: false)
            : const [],
      );
    }
    return null;
  }

  static List<FilesExtract200Response> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesExtract200Response>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesExtract200Response.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, FilesExtract200Response> mapFromJson(dynamic json) {
    final map = <String, FilesExtract200Response>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = FilesExtract200Response.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of FilesExtract200Response-objects as value to a dart map
  static Map<String, List<FilesExtract200Response>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<FilesExtract200Response>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = FilesExtract200Response.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
  };
}


enum FilesExtract200ResponseStateEnum {
  SUCCEEDED._(r'SUCCEEDED'),
  FAILED._(r'FAILED'),
  UNCERTAIN._(r'UNCERTAIN'),
  ;

  /// Instantiate a new enum with the provided value.
  const FilesExtract200ResponseStateEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [FilesExtract200ResponseStateEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static FilesExtract200ResponseStateEnum? fromJson(dynamic value) => FilesExtract200ResponseStateEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [FilesExtract200ResponseStateEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<FilesExtract200ResponseStateEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <FilesExtract200ResponseStateEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = FilesExtract200ResponseStateEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [FilesExtract200ResponseStateEnum] to String,
/// and [decode] dynamic data back to [FilesExtract200ResponseStateEnum].
class FilesExtract200ResponseStateEnumTypeTransformer {
  factory FilesExtract200ResponseStateEnumTypeTransformer() => _instance ??= const FilesExtract200ResponseStateEnumTypeTransformer._();

  const FilesExtract200ResponseStateEnumTypeTransformer._();

  String encode(FilesExtract200ResponseStateEnum data) => data._value;

  /// Returns the instance of [FilesExtract200ResponseStateEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  FilesExtract200ResponseStateEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is FilesExtract200ResponseStateEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'SUCCEEDED': return FilesExtract200ResponseStateEnum.SUCCEEDED;
        case r'FAILED': return FilesExtract200ResponseStateEnum.FAILED;
        case r'UNCERTAIN': return FilesExtract200ResponseStateEnum.UNCERTAIN;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static FilesExtract200ResponseStateEnumTypeTransformer? _instance;
}
