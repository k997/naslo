//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ExternalImportRequest {
  /// Returns a new [ExternalImportRequest] instance.
  ExternalImportRequest({
    required this.name,
    required this.composePath,
    required this.project,
    this.containerIds = const [],
    this.acceptSecurityDeviations = false,
  });

  /// 新管理实例的应用名
  String name;

  /// 候选的 compose 声明绝对路径(用户原文件)
  String composePath;

  /// 候选的 compose 项目名
  String project;

  /// 用户确认的容器 ID 全集(发现应答逐字回传;现场精确重验)
  List<String> containerIds;

  /// 高危安全姿态显式豁免(naslo-41uf1,语义同 CatalogInstallRequest 同名字段):用户原 compose 默认拒绝 privileged/敏感树 bind 等 姿态,true = 显式接受,清单落审计。
  bool acceptSecurityDeviations;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ExternalImportRequest &&
    other.name == name &&
    other.composePath == composePath &&
    other.project == project &&
    _deepEquality.equals(other.containerIds, containerIds) &&
    other.acceptSecurityDeviations == acceptSecurityDeviations;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (name.hashCode) +
    (composePath.hashCode) +
    (project.hashCode) +
    (containerIds.hashCode) +
    (acceptSecurityDeviations.hashCode);

  @override
  String toString() => 'ExternalImportRequest[name=$name, composePath=$composePath, project=$project, containerIds=$containerIds, acceptSecurityDeviations=$acceptSecurityDeviations]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'name'] = this.name;
      json[r'composePath'] = this.composePath;
      json[r'project'] = this.project;
      json[r'containerIds'] = this.containerIds;
      json[r'acceptSecurityDeviations'] = this.acceptSecurityDeviations;
    return json;
  }

  /// Returns a new [ExternalImportRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ExternalImportRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'name'), 'Required key "ExternalImportRequest[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "ExternalImportRequest[name]" has a null value in JSON.');
        assert(json.containsKey(r'composePath'), 'Required key "ExternalImportRequest[composePath]" is missing from JSON.');
        assert(json[r'composePath'] != null, 'Required key "ExternalImportRequest[composePath]" has a null value in JSON.');
        assert(json.containsKey(r'project'), 'Required key "ExternalImportRequest[project]" is missing from JSON.');
        assert(json[r'project'] != null, 'Required key "ExternalImportRequest[project]" has a null value in JSON.');
        assert(json.containsKey(r'containerIds'), 'Required key "ExternalImportRequest[containerIds]" is missing from JSON.');
        assert(json[r'containerIds'] != null, 'Required key "ExternalImportRequest[containerIds]" has a null value in JSON.');
        return true;
      }());

      return ExternalImportRequest(
        name: mapValueOfType<String>(json, r'name')!,
        composePath: mapValueOfType<String>(json, r'composePath')!,
        project: mapValueOfType<String>(json, r'project')!,
        containerIds: json[r'containerIds'] is Iterable
            ? (json[r'containerIds'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        acceptSecurityDeviations: mapValueOfType<bool>(json, r'acceptSecurityDeviations') ?? false,
      );
    }
    return null;
  }

  static List<ExternalImportRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ExternalImportRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ExternalImportRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ExternalImportRequest> mapFromJson(dynamic json) {
    final map = <String, ExternalImportRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ExternalImportRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ExternalImportRequest-objects as value to a dart map
  static Map<String, List<ExternalImportRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ExternalImportRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ExternalImportRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'name',
    'composePath',
    'project',
    'containerIds',
  };
}
