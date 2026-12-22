//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AppComposeView {
  /// Returns a new [AppComposeView] instance.
  AppComposeView({
    required this.uid,
    this.services = const [],
    this.dataMappings = const [],
  });

  String uid;

  /// 启用的服务(被 profiles 排除的不在内),按名字排序
  List<AppComposeServiceView> services;

  /// 数据映射表当前行(app 级产品引用;空 = 无映射声明)
  List<AppDataMappingView> dataMappings;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AppComposeView &&
    other.uid == uid &&
    _deepEquality.equals(other.services, services) &&
    _deepEquality.equals(other.dataMappings, dataMappings);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (services.hashCode) +
    (dataMappings.hashCode);

  @override
  String toString() => 'AppComposeView[uid=$uid, services=$services, dataMappings=$dataMappings]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'services'] = this.services;
      json[r'dataMappings'] = this.dataMappings;
    return json;
  }

  /// Returns a new [AppComposeView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AppComposeView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "AppComposeView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "AppComposeView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'services'), 'Required key "AppComposeView[services]" is missing from JSON.');
        assert(json[r'services'] != null, 'Required key "AppComposeView[services]" has a null value in JSON.');
        return true;
      }());

      return AppComposeView(
        uid: mapValueOfType<String>(json, r'uid')!,
        services: AppComposeServiceView.listFromJson(json[r'services']),
        dataMappings: AppDataMappingView.listFromJson(json[r'dataMappings']),
      );
    }
    return null;
  }

  static List<AppComposeView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AppComposeView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AppComposeView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AppComposeView> mapFromJson(dynamic json) {
    final map = <String, AppComposeView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AppComposeView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AppComposeView-objects as value to a dart map
  static Map<String, List<AppComposeView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AppComposeView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AppComposeView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'services',
  };
}
