//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AppDataMappingView {
  /// Returns a new [AppDataMappingView] instance.
  AppDataMappingView({
    required this.uid,
    required this.target,
    required this.refKind,
    required this.refUid,
    this.refPath,
    required this.createdAt,
  });

  String uid;

  /// 容器内挂载点(绝对路径)
  String target;

  /// 被引用类别
  AppDataMappingViewRefKindEnum refKind;

  /// 被引用 Storage Space / Shared Folder 的稳定 UID
  String refUid;

  /// 空间内规范化相对路径(空 = 整空间;Folder 恒空)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? refPath;

  String createdAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AppDataMappingView &&
    other.uid == uid &&
    other.target == target &&
    other.refKind == refKind &&
    other.refUid == refUid &&
    other.refPath == refPath &&
    other.createdAt == createdAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (target.hashCode) +
    (refKind.hashCode) +
    (refUid.hashCode) +
    (refPath == null ? 0 : refPath!.hashCode) +
    (createdAt.hashCode);

  @override
  String toString() => 'AppDataMappingView[uid=$uid, target=$target, refKind=$refKind, refUid=$refUid, refPath=$refPath, createdAt=$createdAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'target'] = this.target;
      json[r'refKind'] = this.refKind;
      json[r'refUid'] = this.refUid;
    if (this.refPath != null) {
      json[r'refPath'] = this.refPath;
    } else {
      json[r'refPath'] = null;
    }
      json[r'createdAt'] = this.createdAt;
    return json;
  }

  /// Returns a new [AppDataMappingView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AppDataMappingView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "AppDataMappingView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "AppDataMappingView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'target'), 'Required key "AppDataMappingView[target]" is missing from JSON.');
        assert(json[r'target'] != null, 'Required key "AppDataMappingView[target]" has a null value in JSON.');
        assert(json.containsKey(r'refKind'), 'Required key "AppDataMappingView[refKind]" is missing from JSON.');
        assert(json[r'refKind'] != null, 'Required key "AppDataMappingView[refKind]" has a null value in JSON.');
        assert(json.containsKey(r'refUid'), 'Required key "AppDataMappingView[refUid]" is missing from JSON.');
        assert(json[r'refUid'] != null, 'Required key "AppDataMappingView[refUid]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "AppDataMappingView[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "AppDataMappingView[createdAt]" has a null value in JSON.');
        return true;
      }());

      return AppDataMappingView(
        uid: mapValueOfType<String>(json, r'uid')!,
        target: mapValueOfType<String>(json, r'target')!,
        refKind: AppDataMappingViewRefKindEnum.fromJson(json[r'refKind'])!,
        refUid: mapValueOfType<String>(json, r'refUid')!,
        refPath: mapValueOfType<String>(json, r'refPath'),
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
      );
    }
    return null;
  }

  static List<AppDataMappingView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AppDataMappingView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AppDataMappingView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AppDataMappingView> mapFromJson(dynamic json) {
    final map = <String, AppDataMappingView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AppDataMappingView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AppDataMappingView-objects as value to a dart map
  static Map<String, List<AppDataMappingView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AppDataMappingView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AppDataMappingView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'target',
    'refKind',
    'refUid',
    'createdAt',
  };
}

/// 被引用类别
enum AppDataMappingViewRefKindEnum {
  space._(r'Space'),
  folder._(r'Folder'),
  ;

  /// Instantiate a new enum with the provided value.
  const AppDataMappingViewRefKindEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [AppDataMappingViewRefKindEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static AppDataMappingViewRefKindEnum? fromJson(dynamic value) => AppDataMappingViewRefKindEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [AppDataMappingViewRefKindEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<AppDataMappingViewRefKindEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AppDataMappingViewRefKindEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AppDataMappingViewRefKindEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [AppDataMappingViewRefKindEnum] to String,
/// and [decode] dynamic data back to [AppDataMappingViewRefKindEnum].
class AppDataMappingViewRefKindEnumTypeTransformer {
  factory AppDataMappingViewRefKindEnumTypeTransformer() => _instance ??= const AppDataMappingViewRefKindEnumTypeTransformer._();

  const AppDataMappingViewRefKindEnumTypeTransformer._();

  String encode(AppDataMappingViewRefKindEnum data) => data._value;

  /// Returns the instance of [AppDataMappingViewRefKindEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  AppDataMappingViewRefKindEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is AppDataMappingViewRefKindEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'Space': return AppDataMappingViewRefKindEnum.space;
        case r'Folder': return AppDataMappingViewRefKindEnum.folder;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static AppDataMappingViewRefKindEnumTypeTransformer? _instance;
}
