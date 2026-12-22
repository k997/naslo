//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class CapabilityModule {
  /// Returns a new [CapabilityModule] instance.
  CapabilityModule({
    required this.id,
    required this.installed,
    required this.enabled,
    required this.available,
    required this.permitted,
  });

  /// 稳定 wire 词汇(files/photos/media/sync/backup/snapshots/external-backup/search/notify/manager)
  String id;

  /// 装配在场(路由挂载)
  bool installed;

  /// 部署配置启用
  bool enabled;

  /// 运行时真正可用(逐请求探针可覆盖)
  bool available;

  /// 当前主体有权(admin-only 面按角色求值;呈现轴
  bool permitted;

  @override
  bool operator ==(Object other) => identical(this, other) || other is CapabilityModule &&
    other.id == id &&
    other.installed == installed &&
    other.enabled == enabled &&
    other.available == available &&
    other.permitted == permitted;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (id.hashCode) +
    (installed.hashCode) +
    (enabled.hashCode) +
    (available.hashCode) +
    (permitted.hashCode);

  @override
  String toString() => 'CapabilityModule[id=$id, installed=$installed, enabled=$enabled, available=$available, permitted=$permitted]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'id'] = this.id;
      json[r'installed'] = this.installed;
      json[r'enabled'] = this.enabled;
      json[r'available'] = this.available;
      json[r'permitted'] = this.permitted;
    return json;
  }

  /// Returns a new [CapabilityModule] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static CapabilityModule? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'id'), 'Required key "CapabilityModule[id]" is missing from JSON.');
        assert(json[r'id'] != null, 'Required key "CapabilityModule[id]" has a null value in JSON.');
        assert(json.containsKey(r'installed'), 'Required key "CapabilityModule[installed]" is missing from JSON.');
        assert(json[r'installed'] != null, 'Required key "CapabilityModule[installed]" has a null value in JSON.');
        assert(json.containsKey(r'enabled'), 'Required key "CapabilityModule[enabled]" is missing from JSON.');
        assert(json[r'enabled'] != null, 'Required key "CapabilityModule[enabled]" has a null value in JSON.');
        assert(json.containsKey(r'available'), 'Required key "CapabilityModule[available]" is missing from JSON.');
        assert(json[r'available'] != null, 'Required key "CapabilityModule[available]" has a null value in JSON.');
        assert(json.containsKey(r'permitted'), 'Required key "CapabilityModule[permitted]" is missing from JSON.');
        assert(json[r'permitted'] != null, 'Required key "CapabilityModule[permitted]" has a null value in JSON.');
        return true;
      }());

      return CapabilityModule(
        id: mapValueOfType<String>(json, r'id')!,
        installed: mapValueOfType<bool>(json, r'installed')!,
        enabled: mapValueOfType<bool>(json, r'enabled')!,
        available: mapValueOfType<bool>(json, r'available')!,
        permitted: mapValueOfType<bool>(json, r'permitted')!,
      );
    }
    return null;
  }

  static List<CapabilityModule> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <CapabilityModule>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = CapabilityModule.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, CapabilityModule> mapFromJson(dynamic json) {
    final map = <String, CapabilityModule>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = CapabilityModule.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of CapabilityModule-objects as value to a dart map
  static Map<String, List<CapabilityModule>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<CapabilityModule>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = CapabilityModule.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'id',
    'installed',
    'enabled',
    'available',
    'permitted',
  };
}
