//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AppVolumeMountsView {
  /// Returns a new [AppVolumeMountsView] instance.
  AppVolumeMountsView({
    required this.uid,
    this.mounts = const [],
    this.check = const [],
    this.unmappedTargets = const [],
  });

  String uid;

  /// 引擎读回的逐容器真实挂载(空 = 可证的无挂载/无容器)
  List<AppContainerMountsView> mounts;

  /// 与映射表逐行对照的结论(与映射同序)
  List<AppVolumeMountCheckView> check;

  /// 读回挂载里映射表未声明的容器 target(compose 自带声明如实呈报;升序)
  List<String> unmappedTargets;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AppVolumeMountsView &&
    other.uid == uid &&
    _deepEquality.equals(other.mounts, mounts) &&
    _deepEquality.equals(other.check, check) &&
    _deepEquality.equals(other.unmappedTargets, unmappedTargets);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (mounts.hashCode) +
    (check.hashCode) +
    (unmappedTargets.hashCode);

  @override
  String toString() => 'AppVolumeMountsView[uid=$uid, mounts=$mounts, check=$check, unmappedTargets=$unmappedTargets]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'mounts'] = this.mounts;
      json[r'check'] = this.check;
      json[r'unmappedTargets'] = this.unmappedTargets;
    return json;
  }

  /// Returns a new [AppVolumeMountsView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AppVolumeMountsView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "AppVolumeMountsView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "AppVolumeMountsView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'mounts'), 'Required key "AppVolumeMountsView[mounts]" is missing from JSON.');
        assert(json[r'mounts'] != null, 'Required key "AppVolumeMountsView[mounts]" has a null value in JSON.');
        assert(json.containsKey(r'check'), 'Required key "AppVolumeMountsView[check]" is missing from JSON.');
        assert(json[r'check'] != null, 'Required key "AppVolumeMountsView[check]" has a null value in JSON.');
        return true;
      }());

      return AppVolumeMountsView(
        uid: mapValueOfType<String>(json, r'uid')!,
        mounts: AppContainerMountsView.listFromJson(json[r'mounts']),
        check: AppVolumeMountCheckView.listFromJson(json[r'check']),
        unmappedTargets: json[r'unmappedTargets'] is Iterable
            ? (json[r'unmappedTargets'] as Iterable).cast<String>().toList(growable: false)
            : const [],
      );
    }
    return null;
  }

  static List<AppVolumeMountsView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AppVolumeMountsView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AppVolumeMountsView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AppVolumeMountsView> mapFromJson(dynamic json) {
    final map = <String, AppVolumeMountsView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AppVolumeMountsView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AppVolumeMountsView-objects as value to a dart map
  static Map<String, List<AppVolumeMountsView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AppVolumeMountsView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AppVolumeMountsView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'mounts',
    'check',
  };
}
