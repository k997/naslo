//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AppVolumeMountCheckView {
  /// Returns a new [AppVolumeMountCheckView] instance.
  AppVolumeMountCheckView({
    required this.volumeUid,
    required this.target,
    required this.mounted,
    this.observedSource,
  });

  String volumeUid;

  /// 映射声明的容器内挂载点
  String target;

  /// 引擎读回证明该 target 在场 = true;缺席 = 此刻未挂载(诚实事实
  bool mounted;

  /// 证明在场的读回宿主源;未挂载时缺席
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? observedSource;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AppVolumeMountCheckView &&
    other.volumeUid == volumeUid &&
    other.target == target &&
    other.mounted == mounted &&
    other.observedSource == observedSource;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (volumeUid.hashCode) +
    (target.hashCode) +
    (mounted.hashCode) +
    (observedSource == null ? 0 : observedSource!.hashCode);

  @override
  String toString() => 'AppVolumeMountCheckView[volumeUid=$volumeUid, target=$target, mounted=$mounted, observedSource=$observedSource]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'volumeUid'] = this.volumeUid;
      json[r'target'] = this.target;
      json[r'mounted'] = this.mounted;
    if (this.observedSource != null) {
      json[r'observedSource'] = this.observedSource;
    } else {
      json[r'observedSource'] = null;
    }
    return json;
  }

  /// Returns a new [AppVolumeMountCheckView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AppVolumeMountCheckView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'volumeUid'), 'Required key "AppVolumeMountCheckView[volumeUid]" is missing from JSON.');
        assert(json[r'volumeUid'] != null, 'Required key "AppVolumeMountCheckView[volumeUid]" has a null value in JSON.');
        assert(json.containsKey(r'target'), 'Required key "AppVolumeMountCheckView[target]" is missing from JSON.');
        assert(json[r'target'] != null, 'Required key "AppVolumeMountCheckView[target]" has a null value in JSON.');
        assert(json.containsKey(r'mounted'), 'Required key "AppVolumeMountCheckView[mounted]" is missing from JSON.');
        assert(json[r'mounted'] != null, 'Required key "AppVolumeMountCheckView[mounted]" has a null value in JSON.');
        return true;
      }());

      return AppVolumeMountCheckView(
        volumeUid: mapValueOfType<String>(json, r'volumeUid')!,
        target: mapValueOfType<String>(json, r'target')!,
        mounted: mapValueOfType<bool>(json, r'mounted')!,
        observedSource: mapValueOfType<String>(json, r'observedSource'),
      );
    }
    return null;
  }

  static List<AppVolumeMountCheckView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AppVolumeMountCheckView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AppVolumeMountCheckView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AppVolumeMountCheckView> mapFromJson(dynamic json) {
    final map = <String, AppVolumeMountCheckView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AppVolumeMountCheckView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AppVolumeMountCheckView-objects as value to a dart map
  static Map<String, List<AppVolumeMountCheckView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AppVolumeMountCheckView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AppVolumeMountCheckView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'volumeUid',
    'target',
    'mounted',
  };
}
