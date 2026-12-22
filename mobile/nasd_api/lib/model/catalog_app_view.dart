//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class CatalogAppView {
  /// Returns a new [CatalogAppView] instance.
  CatalogAppView({
    required this.uid,
    required this.name,
    required this.kind,
    required this.status,
    required this.createdAt,
    required this.updatedAt,
    this.autostartWithheldBySafeMode,
  });

  String uid;

  String name;

  String kind;

  String status;

  String createdAt;

  String updatedAt;

  /// 安全模式开机门逐行事实(仅 NAS 管理的 Generic 应用)——marker 在场时 true;ExternalCompose 自主自启不被假装禁用、Official 归专用集成代码均不标;缺席即无断言(常态启动零变化)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? autostartWithheldBySafeMode;

  @override
  bool operator ==(Object other) => identical(this, other) || other is CatalogAppView &&
    other.uid == uid &&
    other.name == name &&
    other.kind == kind &&
    other.status == status &&
    other.createdAt == createdAt &&
    other.updatedAt == updatedAt &&
    other.autostartWithheldBySafeMode == autostartWithheldBySafeMode;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (name.hashCode) +
    (kind.hashCode) +
    (status.hashCode) +
    (createdAt.hashCode) +
    (updatedAt.hashCode) +
    (autostartWithheldBySafeMode == null ? 0 : autostartWithheldBySafeMode!.hashCode);

  @override
  String toString() => 'CatalogAppView[uid=$uid, name=$name, kind=$kind, status=$status, createdAt=$createdAt, updatedAt=$updatedAt, autostartWithheldBySafeMode=$autostartWithheldBySafeMode]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'name'] = this.name;
      json[r'kind'] = this.kind;
      json[r'status'] = this.status;
      json[r'createdAt'] = this.createdAt;
      json[r'updatedAt'] = this.updatedAt;
    if (this.autostartWithheldBySafeMode != null) {
      json[r'autostartWithheldBySafeMode'] = this.autostartWithheldBySafeMode;
    } else {
      json[r'autostartWithheldBySafeMode'] = null;
    }
    return json;
  }

  /// Returns a new [CatalogAppView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static CatalogAppView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "CatalogAppView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "CatalogAppView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "CatalogAppView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "CatalogAppView[name]" has a null value in JSON.');
        assert(json.containsKey(r'kind'), 'Required key "CatalogAppView[kind]" is missing from JSON.');
        assert(json[r'kind'] != null, 'Required key "CatalogAppView[kind]" has a null value in JSON.');
        assert(json.containsKey(r'status'), 'Required key "CatalogAppView[status]" is missing from JSON.');
        assert(json[r'status'] != null, 'Required key "CatalogAppView[status]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "CatalogAppView[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "CatalogAppView[createdAt]" has a null value in JSON.');
        assert(json.containsKey(r'updatedAt'), 'Required key "CatalogAppView[updatedAt]" is missing from JSON.');
        assert(json[r'updatedAt'] != null, 'Required key "CatalogAppView[updatedAt]" has a null value in JSON.');
        return true;
      }());

      return CatalogAppView(
        uid: mapValueOfType<String>(json, r'uid')!,
        name: mapValueOfType<String>(json, r'name')!,
        kind: mapValueOfType<String>(json, r'kind')!,
        status: mapValueOfType<String>(json, r'status')!,
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
        updatedAt: mapValueOfType<String>(json, r'updatedAt')!,
        autostartWithheldBySafeMode: mapValueOfType<bool>(json, r'autostartWithheldBySafeMode'),
      );
    }
    return null;
  }

  static List<CatalogAppView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <CatalogAppView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = CatalogAppView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, CatalogAppView> mapFromJson(dynamic json) {
    final map = <String, CatalogAppView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = CatalogAppView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of CatalogAppView-objects as value to a dart map
  static Map<String, List<CatalogAppView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<CatalogAppView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = CatalogAppView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'name',
    'kind',
    'status',
    'createdAt',
    'updatedAt',
  };
}
