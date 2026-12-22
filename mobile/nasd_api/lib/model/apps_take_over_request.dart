//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AppsTakeOverRequest {
  /// Returns a new [AppsTakeOverRequest] instance.
  AppsTakeOverRequest({
    required this.confirmTakeover,
    this.acceptSecurityDeviations = false,
  });

  /// 显式确认(缺席/false typed 拒绝)
  bool confirmTakeover;

  /// 高危安全姿态显式豁免(语义同 CatalogInstallRequest 同名字段): 接管时现解析用户原文件重过姿态门,声明被外部改成 privileged/ 敏感树 bind 等时需显式接受,清单落审计。
  bool acceptSecurityDeviations;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AppsTakeOverRequest &&
    other.confirmTakeover == confirmTakeover &&
    other.acceptSecurityDeviations == acceptSecurityDeviations;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (confirmTakeover.hashCode) +
    (acceptSecurityDeviations.hashCode);

  @override
  String toString() => 'AppsTakeOverRequest[confirmTakeover=$confirmTakeover, acceptSecurityDeviations=$acceptSecurityDeviations]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'confirmTakeover'] = this.confirmTakeover;
      json[r'acceptSecurityDeviations'] = this.acceptSecurityDeviations;
    return json;
  }

  /// Returns a new [AppsTakeOverRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AppsTakeOverRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'confirmTakeover'), 'Required key "AppsTakeOverRequest[confirmTakeover]" is missing from JSON.');
        assert(json[r'confirmTakeover'] != null, 'Required key "AppsTakeOverRequest[confirmTakeover]" has a null value in JSON.');
        return true;
      }());

      return AppsTakeOverRequest(
        confirmTakeover: mapValueOfType<bool>(json, r'confirmTakeover')!,
        acceptSecurityDeviations: mapValueOfType<bool>(json, r'acceptSecurityDeviations') ?? false,
      );
    }
    return null;
  }

  static List<AppsTakeOverRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AppsTakeOverRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AppsTakeOverRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AppsTakeOverRequest> mapFromJson(dynamic json) {
    final map = <String, AppsTakeOverRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AppsTakeOverRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AppsTakeOverRequest-objects as value to a dart map
  static Map<String, List<AppsTakeOverRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AppsTakeOverRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AppsTakeOverRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'confirmTakeover',
  };
}
