//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AppLogsView {
  /// Returns a new [AppLogsView] instance.
  AppLogsView({
    required this.command,
    required this.uid,
    required this.service,
    required this.tail,
    required this.text,
    required this.redriven,
    required this.adjudicated,
    required this.parked,
  });

  AppLogsViewCommandEnum command;

  String uid;

  /// 请求选择器的逐字回显(空 = 全部服务)
  String service;

  /// 请求预算的逐字回显(1..10000 行)
  int tail;

  /// 引擎读回的有界文本(空 = 安静项目的诚实事实)
  String text;

  int redriven;

  bool adjudicated;

  bool parked;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AppLogsView &&
    other.command == command &&
    other.uid == uid &&
    other.service == service &&
    other.tail == tail &&
    other.text == text &&
    other.redriven == redriven &&
    other.adjudicated == adjudicated &&
    other.parked == parked;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (command.hashCode) +
    (uid.hashCode) +
    (service.hashCode) +
    (tail.hashCode) +
    (text.hashCode) +
    (redriven.hashCode) +
    (adjudicated.hashCode) +
    (parked.hashCode);

  @override
  String toString() => 'AppLogsView[command=$command, uid=$uid, service=$service, tail=$tail, text=$text, redriven=$redriven, adjudicated=$adjudicated, parked=$parked]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'command'] = this.command;
      json[r'uid'] = this.uid;
      json[r'service'] = this.service;
      json[r'tail'] = this.tail;
      json[r'text'] = this.text;
      json[r'redriven'] = this.redriven;
      json[r'adjudicated'] = this.adjudicated;
      json[r'parked'] = this.parked;
    return json;
  }

  /// Returns a new [AppLogsView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AppLogsView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'command'), 'Required key "AppLogsView[command]" is missing from JSON.');
        assert(json[r'command'] != null, 'Required key "AppLogsView[command]" has a null value in JSON.');
        assert(json.containsKey(r'uid'), 'Required key "AppLogsView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "AppLogsView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'service'), 'Required key "AppLogsView[service]" is missing from JSON.');
        assert(json[r'service'] != null, 'Required key "AppLogsView[service]" has a null value in JSON.');
        assert(json.containsKey(r'tail'), 'Required key "AppLogsView[tail]" is missing from JSON.');
        assert(json[r'tail'] != null, 'Required key "AppLogsView[tail]" has a null value in JSON.');
        assert(json.containsKey(r'text'), 'Required key "AppLogsView[text]" is missing from JSON.');
        assert(json[r'text'] != null, 'Required key "AppLogsView[text]" has a null value in JSON.');
        assert(json.containsKey(r'redriven'), 'Required key "AppLogsView[redriven]" is missing from JSON.');
        assert(json[r'redriven'] != null, 'Required key "AppLogsView[redriven]" has a null value in JSON.');
        assert(json.containsKey(r'adjudicated'), 'Required key "AppLogsView[adjudicated]" is missing from JSON.');
        assert(json[r'adjudicated'] != null, 'Required key "AppLogsView[adjudicated]" has a null value in JSON.');
        assert(json.containsKey(r'parked'), 'Required key "AppLogsView[parked]" is missing from JSON.');
        assert(json[r'parked'] != null, 'Required key "AppLogsView[parked]" has a null value in JSON.');
        return true;
      }());

      return AppLogsView(
        command: AppLogsViewCommandEnum.fromJson(json[r'command'])!,
        uid: mapValueOfType<String>(json, r'uid')!,
        service: mapValueOfType<String>(json, r'service')!,
        tail: mapValueOfType<int>(json, r'tail')!,
        text: mapValueOfType<String>(json, r'text')!,
        redriven: mapValueOfType<int>(json, r'redriven')!,
        adjudicated: mapValueOfType<bool>(json, r'adjudicated')!,
        parked: mapValueOfType<bool>(json, r'parked')!,
      );
    }
    return null;
  }

  static List<AppLogsView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AppLogsView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AppLogsView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AppLogsView> mapFromJson(dynamic json) {
    final map = <String, AppLogsView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AppLogsView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AppLogsView-objects as value to a dart map
  static Map<String, List<AppLogsView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AppLogsView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AppLogsView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'command',
    'uid',
    'service',
    'tail',
    'text',
    'redriven',
    'adjudicated',
    'parked',
  };
}


enum AppLogsViewCommandEnum {
  logs._(r'logs'),
  ;

  /// Instantiate a new enum with the provided value.
  const AppLogsViewCommandEnum._(this._value);

  /// The underlying value of this enum member.
  final String _value;

  @override
  String toString() => _value;

  /// Encodes this enum as a value suitable for JSON.
  String toJson() => _value;

  /// Returns the instance of [AppLogsViewCommandEnum] that was successfully decoded
  /// from the passed [value] on success, null otherwise.
  static AppLogsViewCommandEnum? fromJson(dynamic value) => AppLogsViewCommandEnumTypeTransformer().decode(value);

  /// Returns a [List] containing instances of [AppLogsViewCommandEnum]
  /// that were successfully decoded from the passed [JSON][json].
  static List<AppLogsViewCommandEnum> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AppLogsViewCommandEnum>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AppLogsViewCommandEnum.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }
}

/// Transformation class that can [encode] an instance of [AppLogsViewCommandEnum] to String,
/// and [decode] dynamic data back to [AppLogsViewCommandEnum].
class AppLogsViewCommandEnumTypeTransformer {
  factory AppLogsViewCommandEnumTypeTransformer() => _instance ??= const AppLogsViewCommandEnumTypeTransformer._();

  const AppLogsViewCommandEnumTypeTransformer._();

  String encode(AppLogsViewCommandEnum data) => data._value;

  /// Returns the instance of [AppLogsViewCommandEnum] that was successfully decoded
  /// from the passed [data] value on success, null otherwise.
  ///
  /// If [allowNull] is true and the [dynamic value][data] cannot be decoded successfully,
  /// then null is returned. However, if [allowNull] is false and the [dynamic value][data]
  /// cannot be decoded successfully, then an [UnimplementedError] is thrown.
  ///
  /// The [allowNull] is very handy when an API changes and a new enum value is added or removed,
  /// and users are still using an old app with the old code.
  AppLogsViewCommandEnum? decode(dynamic data, {bool allowNull = true}) {
    if (data is AppLogsViewCommandEnum) {
      return data;
    }
    if (data != null) {
      switch (data) {
        case r'logs': return AppLogsViewCommandEnum.logs;
        default:
          if (!allowNull) {
            throw ArgumentError('Unknown enum value to decode: $data');
          }
      }
    }
    return null;
  }

  /// The singleton instance of this transformer.
  static AppLogsViewCommandEnumTypeTransformer? _instance;
}
