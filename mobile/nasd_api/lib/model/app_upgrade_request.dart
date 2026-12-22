//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AppUpgradeRequest {
  /// Returns a new [AppUpgradeRequest] instance.
  AppUpgradeRequest({
    required this.confirmUpgrade,
  });

  /// 必须显式 true;false 是 428 零效应(§7 用户触发 + 破坏性面确认门)
  bool confirmUpgrade;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AppUpgradeRequest &&
    other.confirmUpgrade == confirmUpgrade;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (confirmUpgrade.hashCode);

  @override
  String toString() => 'AppUpgradeRequest[confirmUpgrade=$confirmUpgrade]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'confirmUpgrade'] = this.confirmUpgrade;
    return json;
  }

  /// Returns a new [AppUpgradeRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AppUpgradeRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'confirmUpgrade'), 'Required key "AppUpgradeRequest[confirmUpgrade]" is missing from JSON.');
        assert(json[r'confirmUpgrade'] != null, 'Required key "AppUpgradeRequest[confirmUpgrade]" has a null value in JSON.');
        return true;
      }());

      return AppUpgradeRequest(
        confirmUpgrade: mapValueOfType<bool>(json, r'confirmUpgrade')!,
      );
    }
    return null;
  }

  static List<AppUpgradeRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AppUpgradeRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AppUpgradeRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AppUpgradeRequest> mapFromJson(dynamic json) {
    final map = <String, AppUpgradeRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AppUpgradeRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AppUpgradeRequest-objects as value to a dart map
  static Map<String, List<AppUpgradeRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AppUpgradeRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AppUpgradeRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'confirmUpgrade',
  };
}
