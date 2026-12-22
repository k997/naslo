//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AppRuntimeView {
  /// Returns a new [AppRuntimeView] instance.
  AppRuntimeView({
    required this.command,
    required this.uid,
    this.services = const [],
    required this.redriven,
    required this.adjudicated,
    required this.parked,
  });

  /// 域生命周期词汇
  AppRuntimeViewCommandEnum command;

  String uid;

  List<AppRuntimeServiceState> services;

  /// settle 同腿重驱计数(不可证腿的重发次数)
  int redriven;

  /// 结局由权威读回裁决证明(命令回执本身未观察到)
  bool adjudicated;

  /// 结局不可证
  bool parked;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AppRuntimeView &&
    other.command == command &&
    other.uid == uid &&
    _deepEquality.equals(other.services, services) &&
    other.redriven == redriven &&
    other.adjudicated == adjudicated &&
    other.parked == parked;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (command.hashCode) +
    (uid.hashCode) +
    (services.hashCode) +
    (redriven.hashCode) +
    (adjudicated.hashCode) +
    (parked.hashCode);

  @override
  String toString() => 'AppRuntimeView[command=$command, uid=$uid, services=$services, redriven=$redriven, adjudicated=$adjudicated, parked=$parked]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'command'] = this.command;
      json[r'uid'] = this.uid;
      json[r'services'] = this.services;
      json[r'redriven'] = this.redriven;
      json[r'adjudicated'] = this.adjudicated;
      json[r'parked'] = this.parked;
    return json;
  }

  /// Returns a new [AppRuntimeView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AppRuntimeView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'command'), 'Required key "AppRuntimeView[command]" is missing from JSON.');
        assert(json[r'command'] != null, 'Required key "AppRuntimeView[command]" has a null value in JSON.');
        assert(json.containsKey(r'uid'), 'Required key "AppRuntimeView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "AppRuntimeView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'services'), 'Required key "AppRuntimeView[services]" is missing from JSON.');
        assert(json[r'services'] != null, 'Required key "AppRuntimeView[services]" has a null value in JSON.');
        assert(json.containsKey(r'redriven'), 'Required key "AppRuntimeView[redriven]" is missing from JSON.');
        assert(json[r'redriven'] != null, 'Required key "AppRuntimeView[redriven]" has a null value in JSON.');
        assert(json.containsKey(r'adjudicated'), 'Required key "AppRuntimeView[adjudicated]" is missing from JSON.');
        assert(json[r'adjudicated'] != null, 'Required key "AppRuntimeView[adjudicated]" has a null value in JSON.');
        assert(json.containsKey(r'parked'), 'Required key "AppRuntimeView[parked]" is missing from JSON.');
        assert(json[r'parked'] != null, 'Required key "AppRuntimeView[parked]" has a null value in JSON.');
        return true;
      }());

      return AppRuntimeView(
        command: AppRuntimeViewCommandEnum.fromJson(json[r'command'])!,
        uid: mapValueOfType<String>(json, r'uid')!,
        services: AppRuntimeServiceState.listFromJson(json[r'services']),
        redriven: mapValueOfType<int>(json, r'redriven')!,
        adjudicated: mapValueOfType<bool>(json, r'adjudicated')!,
        parked: mapValueOfType<bool>(json, r'parked')!,
      );
    }
    return null;
  }

  static List<AppRuntimeView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AppRuntimeView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AppRuntimeView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AppRuntimeView> mapFromJson(dynamic json) {
    final map = <String, AppRuntimeView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AppRuntimeView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AppRuntimeView-objects as value to a dart map
  static Map<String, List<AppRuntimeView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AppRuntimeView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AppRuntimeView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'command',
    'uid',
    'services',
    'redriven',
    'adjudicated',
    'parked',
  };
}

/// 域生命周期词汇
enum AppRuntimeViewCommandEnum {
  up._(r'up'),
  down._(r'down'),
  ps._(r'ps'),
  upgrade._(r'upgrade'),
  ;

  /// Instantiate a new enum with the provided value.
  const AppRuntimeViewCommandEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [AppRuntimeViewCommandEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static AppRuntimeViewCommandEnum? fromJson(dynamic value) => AppRuntimeViewCommandEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [AppRuntimeViewCommandEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<AppRuntimeViewCommandEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AppRuntimeViewCommandEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AppRuntimeViewCommandEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [AppRuntimeViewCommandEnum] to String,
/// and [decode] dynamic data back to [AppRuntimeViewCommandEnum].
class AppRuntimeViewCommandEnumTypeTransformer {
  factory AppRuntimeViewCommandEnumTypeTransformer() => _instance ??= const AppRuntimeViewCommandEnumTypeTransformer._();

  const AppRuntimeViewCommandEnumTypeTransformer._();

  String encode(AppRuntimeViewCommandEnum data) => data._value;

  /// Returns the instance of [AppRuntimeViewCommandEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  AppRuntimeViewCommandEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is AppRuntimeViewCommandEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'up': return AppRuntimeViewCommandEnum.up;
        case r'down': return AppRuntimeViewCommandEnum.down;
        case r'ps': return AppRuntimeViewCommandEnum.ps;
        case r'upgrade': return AppRuntimeViewCommandEnum.upgrade;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static AppRuntimeViewCommandEnumTypeTransformer? _instance;
}
