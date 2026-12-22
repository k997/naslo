//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class CatalogInstallRequest {
  /// Returns a new [CatalogInstallRequest] instance.
  CatalogInstallRequest({
    required this.sourceUid,
    required this.entryId,
    this.name,
    this.params = const {},
    this.compose,
    this.customDataDir,
    this.volumes = const [],
    this.acceptSecurityDeviations = false,
  });

  String sourceUid;

  String entryId;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? name;

  Map<String, String> params;

  /// 高级模式透传的真实声明(预算 1 MiB+64 KiB)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? compose;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? customDataDir;

  /// 可选数据映射声明批(naslo-0g55d,QNA 02 F6=A:Generic 安装时选择 Storage Space/Shared Folder;稳定产品引用而非宿主路径)。与 apps 行同一单写事务落定,引用缺席/墓碑 typed NOT_FOUND 整体回滚; ExternalCompose 导入不携带。映射绝不改写 compose 声明(逐字节 放置纪律)。
  List<AppVolumeMappingRequest> volumes;

  /// 高危安全姿态显式豁免(naslo-41uf1):privileged/cap_add/ security_opt/devices/pid|ipc|uts 共享/group_add/userns_mode/ sysctls 与宿主敏感树 bind(/etc、/proc、/sys、/dev、/run、 /var/run、/var/lib/naslo*、/)默认 typed 428 拒绝,逐条偏差在 错误 details.deviations;true = 操作员显式接受,清单落审计。
  bool acceptSecurityDeviations;

  @override
  bool operator ==(Object other) => identical(this, other) || other is CatalogInstallRequest &&
    other.sourceUid == sourceUid &&
    other.entryId == entryId &&
    other.name == name &&
    _deepEquality.equals(other.params, params) &&
    other.compose == compose &&
    other.customDataDir == customDataDir &&
    _deepEquality.equals(other.volumes, volumes) &&
    other.acceptSecurityDeviations == acceptSecurityDeviations;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (sourceUid.hashCode) +
    (entryId.hashCode) +
    (name == null ? 0 : name!.hashCode) +
    (params.hashCode) +
    (compose == null ? 0 : compose!.hashCode) +
    (customDataDir == null ? 0 : customDataDir!.hashCode) +
    (volumes.hashCode) +
    (acceptSecurityDeviations.hashCode);

  @override
  String toString() => 'CatalogInstallRequest[sourceUid=$sourceUid, entryId=$entryId, name=$name, params=$params, compose=$compose, customDataDir=$customDataDir, volumes=$volumes, acceptSecurityDeviations=$acceptSecurityDeviations]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'sourceUid'] = this.sourceUid;
      json[r'entryId'] = this.entryId;
    if (this.name != null) {
      json[r'name'] = this.name;
    } else {
      json[r'name'] = null;
    }
      json[r'params'] = this.params;
    if (this.compose != null) {
      json[r'compose'] = this.compose;
    } else {
      json[r'compose'] = null;
    }
    if (this.customDataDir != null) {
      json[r'customDataDir'] = this.customDataDir;
    } else {
      json[r'customDataDir'] = null;
    }
      json[r'volumes'] = this.volumes;
      json[r'acceptSecurityDeviations'] = this.acceptSecurityDeviations;
    return json;
  }

  /// Returns a new [CatalogInstallRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static CatalogInstallRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'sourceUid'), 'Required key "CatalogInstallRequest[sourceUid]" is missing from JSON.');
        assert(json[r'sourceUid'] != null, 'Required key "CatalogInstallRequest[sourceUid]" has a null value in JSON.');
        assert(json.containsKey(r'entryId'), 'Required key "CatalogInstallRequest[entryId]" is missing from JSON.');
        assert(json[r'entryId'] != null, 'Required key "CatalogInstallRequest[entryId]" has a null value in JSON.');
        return true;
      }());

      return CatalogInstallRequest(
        sourceUid: mapValueOfType<String>(json, r'sourceUid')!,
        entryId: mapValueOfType<String>(json, r'entryId')!,
        name: mapValueOfType<String>(json, r'name'),
        params: mapCastOfType<String, String>(json, r'params') ?? const {},
        compose: mapValueOfType<String>(json, r'compose'),
        customDataDir: mapValueOfType<String>(json, r'customDataDir'),
        volumes: AppVolumeMappingRequest.listFromJson(json[r'volumes']),
        acceptSecurityDeviations: mapValueOfType<bool>(json, r'acceptSecurityDeviations') ?? false,
      );
    }
    return null;
  }

  static List<CatalogInstallRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <CatalogInstallRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = CatalogInstallRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, CatalogInstallRequest> mapFromJson(dynamic json) {
    final map = <String, CatalogInstallRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = CatalogInstallRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of CatalogInstallRequest-objects as value to a dart map
  static Map<String, List<CatalogInstallRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<CatalogInstallRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = CatalogInstallRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'sourceUid',
    'entryId',
  };
}
