//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AppVolumeMappingRequest {
  /// Returns a new [AppVolumeMappingRequest] instance.
  AppVolumeMappingRequest({
    required this.target,
    required this.refKind,
    required this.refUid,
    this.refPath,
  });

  /// 容器内挂载点(绝对路径
  String target;

  AppVolumeMappingRequestRefKindEnum refKind;

  String refUid;

  /// 空间内相对路径(空 = 整空间;Folder 携带即 422)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? refPath;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AppVolumeMappingRequest &&
    other.target == target &&
    other.refKind == refKind &&
    other.refUid == refUid &&
    other.refPath == refPath;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (target.hashCode) +
    (refKind.hashCode) +
    (refUid.hashCode) +
    (refPath == null ? 0 : refPath!.hashCode);

  @override
  String toString() => 'AppVolumeMappingRequest[target=$target, refKind=$refKind, refUid=$refUid, refPath=$refPath]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'target'] = this.target;
      json[r'refKind'] = this.refKind;
      json[r'refUid'] = this.refUid;
    if (this.refPath != null) {
      json[r'refPath'] = this.refPath;
    } else {
      json[r'refPath'] = null;
    }
    return json;
  }

  /// Returns a new [AppVolumeMappingRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AppVolumeMappingRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'target'), 'Required key "AppVolumeMappingRequest[target]" is missing from JSON.');
        assert(json[r'target'] != null, 'Required key "AppVolumeMappingRequest[target]" has a null value in JSON.');
        assert(json.containsKey(r'refKind'), 'Required key "AppVolumeMappingRequest[refKind]" is missing from JSON.');
        assert(json[r'refKind'] != null, 'Required key "AppVolumeMappingRequest[refKind]" has a null value in JSON.');
        assert(json.containsKey(r'refUid'), 'Required key "AppVolumeMappingRequest[refUid]" is missing from JSON.');
        assert(json[r'refUid'] != null, 'Required key "AppVolumeMappingRequest[refUid]" has a null value in JSON.');
        return true;
      }());

      return AppVolumeMappingRequest(
        target: mapValueOfType<String>(json, r'target')!,
        refKind: AppVolumeMappingRequestRefKindEnum.fromJson(json[r'refKind'])!,
        refUid: mapValueOfType<String>(json, r'refUid')!,
        refPath: mapValueOfType<String>(json, r'refPath'),
      );
    }
    return null;
  }

  static List<AppVolumeMappingRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AppVolumeMappingRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AppVolumeMappingRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AppVolumeMappingRequest> mapFromJson(dynamic json) {
    final map = <String, AppVolumeMappingRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AppVolumeMappingRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AppVolumeMappingRequest-objects as value to a dart map
  static Map<String, List<AppVolumeMappingRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AppVolumeMappingRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AppVolumeMappingRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'target',
    'refKind',
    'refUid',
  };
}


enum AppVolumeMappingRequestRefKindEnum {
  space._(r'Space'),
  folder._(r'Folder'),
  ;

  /// Instantiate a new enum with the provided value.
  const AppVolumeMappingRequestRefKindEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [AppVolumeMappingRequestRefKindEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static AppVolumeMappingRequestRefKindEnum? fromJson(dynamic value) => AppVolumeMappingRequestRefKindEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [AppVolumeMappingRequestRefKindEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<AppVolumeMappingRequestRefKindEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AppVolumeMappingRequestRefKindEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AppVolumeMappingRequestRefKindEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [AppVolumeMappingRequestRefKindEnum] to String,
/// and [decode] dynamic data back to [AppVolumeMappingRequestRefKindEnum].
class AppVolumeMappingRequestRefKindEnumTypeTransformer {
  factory AppVolumeMappingRequestRefKindEnumTypeTransformer() => _instance ??= const AppVolumeMappingRequestRefKindEnumTypeTransformer._();

  const AppVolumeMappingRequestRefKindEnumTypeTransformer._();

  String encode(AppVolumeMappingRequestRefKindEnum data) => data._value;

  /// Returns the instance of [AppVolumeMappingRequestRefKindEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  AppVolumeMappingRequestRefKindEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is AppVolumeMappingRequestRefKindEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'Space': return AppVolumeMappingRequestRefKindEnum.space;
        case r'Folder': return AppVolumeMappingRequestRefKindEnum.folder;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static AppVolumeMappingRequestRefKindEnumTypeTransformer? _instance;
}
