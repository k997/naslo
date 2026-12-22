//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AppDriftView {
  /// Returns a new [AppDriftView] instance.
  AppDriftView({
    required this.uid,
    required this.state,
    required this.baseline,
    this.current,
  });

  String uid;

  /// Clean = 现算指纹与基线一致;Changed = 文件在但内容与基线不同(外部修改生效,呈现,不回写);Missing = 文件已被外部删除(诚实呈现,不折算)
  AppDriftViewStateEnum state;

  /// 记录的基线指纹(空 = 从未记录)
  String baseline;

  /// 现算指纹;Missing 时缺席
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? current;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AppDriftView &&
    other.uid == uid &&
    other.state == state &&
    other.baseline == baseline &&
    other.current == current;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (state.hashCode) +
    (baseline.hashCode) +
    (current == null ? 0 : current!.hashCode);

  @override
  String toString() => 'AppDriftView[uid=$uid, state=$state, baseline=$baseline, current=$current]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'state'] = this.state;
      json[r'baseline'] = this.baseline;
    if (this.current != null) {
      json[r'current'] = this.current;
    } else {
      json[r'current'] = null;
    }
    return json;
  }

  /// Returns a new [AppDriftView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AppDriftView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "AppDriftView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "AppDriftView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'state'), 'Required key "AppDriftView[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "AppDriftView[state]" has a null value in JSON.');
        assert(json.containsKey(r'baseline'), 'Required key "AppDriftView[baseline]" is missing from JSON.');
        assert(json[r'baseline'] != null, 'Required key "AppDriftView[baseline]" has a null value in JSON.');
        return true;
      }());

      return AppDriftView(
        uid: mapValueOfType<String>(json, r'uid')!,
        state: AppDriftViewStateEnum.fromJson(json[r'state'])!,
        baseline: mapValueOfType<String>(json, r'baseline')!,
        current: mapValueOfType<String>(json, r'current'),
      );
    }
    return null;
  }

  static List<AppDriftView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AppDriftView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AppDriftView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AppDriftView> mapFromJson(dynamic json) {
    final map = <String, AppDriftView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AppDriftView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AppDriftView-objects as value to a dart map
  static Map<String, List<AppDriftView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AppDriftView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AppDriftView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'state',
    'baseline',
  };
}

/// Clean = 现算指纹与基线一致;Changed = 文件在但内容与基线不同(外部修改生效,呈现,不回写);Missing = 文件已被外部删除(诚实呈现,不折算)
enum AppDriftViewStateEnum {
  clean._(r'Clean'),
  changed._(r'Changed'),
  missing._(r'Missing'),
  ;

  /// Instantiate a new enum with the provided value.
  const AppDriftViewStateEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [AppDriftViewStateEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static AppDriftViewStateEnum? fromJson(dynamic value) => AppDriftViewStateEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [AppDriftViewStateEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<AppDriftViewStateEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AppDriftViewStateEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AppDriftViewStateEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [AppDriftViewStateEnum] to String,
/// and [decode] dynamic data back to [AppDriftViewStateEnum].
class AppDriftViewStateEnumTypeTransformer {
  factory AppDriftViewStateEnumTypeTransformer() => _instance ??= const AppDriftViewStateEnumTypeTransformer._();

  const AppDriftViewStateEnumTypeTransformer._();

  String encode(AppDriftViewStateEnum data) => data._value;

  /// Returns the instance of [AppDriftViewStateEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  AppDriftViewStateEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is AppDriftViewStateEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'Clean': return AppDriftViewStateEnum.clean;
        case r'Changed': return AppDriftViewStateEnum.changed;
        case r'Missing': return AppDriftViewStateEnum.missing;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static AppDriftViewStateEnumTypeTransformer? _instance;
}
