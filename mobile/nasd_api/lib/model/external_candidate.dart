//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ExternalCandidate {
  /// Returns a new [ExternalCandidate] instance.
  ExternalCandidate({
    required this.project,
    this.composePath,
    this.multiFileCompose,
    required this.importable,
    this.notImportableReason,
    this.containers = const [],
    this.containerIds = const [],
  });

  /// compose 项目名;空串 = 独立容器候选
  String project;

  /// compose 声明证据(config_files);缺席 = 无可靠证据
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? composePath;

  /// 声明证据记录了多个文件(单路径不可证)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? multiFileCompose;

  /// 可导入性如实标注;导入动词另有现场重验身份闸
  bool importable;

  /// 不可导入的诚实原因(importable=false 时在)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? notImportableReason;

  List<ExternalCandidateContainer> containers;

  /// 身份确认锚(与 containers 同序;导入请求逐字回传,域层现场精确重验)
  List<String> containerIds;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ExternalCandidate &&
    other.project == project &&
    other.composePath == composePath &&
    other.multiFileCompose == multiFileCompose &&
    other.importable == importable &&
    other.notImportableReason == notImportableReason &&
    _deepEquality.equals(other.containers, containers) &&
    _deepEquality.equals(other.containerIds, containerIds);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (project.hashCode) +
    (composePath == null ? 0 : composePath!.hashCode) +
    (multiFileCompose == null ? 0 : multiFileCompose!.hashCode) +
    (importable.hashCode) +
    (notImportableReason == null ? 0 : notImportableReason!.hashCode) +
    (containers.hashCode) +
    (containerIds.hashCode);

  @override
  String toString() => 'ExternalCandidate[project=$project, composePath=$composePath, multiFileCompose=$multiFileCompose, importable=$importable, notImportableReason=$notImportableReason, containers=$containers, containerIds=$containerIds]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'project'] = this.project;
    if (this.composePath != null) {
      json[r'composePath'] = this.composePath;
    } else {
      json[r'composePath'] = null;
    }
    if (this.multiFileCompose != null) {
      json[r'multiFileCompose'] = this.multiFileCompose;
    } else {
      json[r'multiFileCompose'] = null;
    }
      json[r'importable'] = this.importable;
    if (this.notImportableReason != null) {
      json[r'notImportableReason'] = this.notImportableReason;
    } else {
      json[r'notImportableReason'] = null;
    }
      json[r'containers'] = this.containers;
      json[r'containerIds'] = this.containerIds;
    return json;
  }

  /// Returns a new [ExternalCandidate] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ExternalCandidate? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'project'), 'Required key "ExternalCandidate[project]" is missing from JSON.');
        assert(json[r'project'] != null, 'Required key "ExternalCandidate[project]" has a null value in JSON.');
        assert(json.containsKey(r'importable'), 'Required key "ExternalCandidate[importable]" is missing from JSON.');
        assert(json[r'importable'] != null, 'Required key "ExternalCandidate[importable]" has a null value in JSON.');
        assert(json.containsKey(r'containers'), 'Required key "ExternalCandidate[containers]" is missing from JSON.');
        assert(json[r'containers'] != null, 'Required key "ExternalCandidate[containers]" has a null value in JSON.');
        assert(json.containsKey(r'containerIds'), 'Required key "ExternalCandidate[containerIds]" is missing from JSON.');
        assert(json[r'containerIds'] != null, 'Required key "ExternalCandidate[containerIds]" has a null value in JSON.');
        return true;
      }());

      return ExternalCandidate(
        project: mapValueOfType<String>(json, r'project')!,
        composePath: mapValueOfType<String>(json, r'composePath'),
        multiFileCompose: mapValueOfType<bool>(json, r'multiFileCompose'),
        importable: mapValueOfType<bool>(json, r'importable')!,
        notImportableReason: mapValueOfType<String>(json, r'notImportableReason'),
        containers: ExternalCandidateContainer.listFromJson(json[r'containers']),
        containerIds: json[r'containerIds'] is Iterable
            ? (json[r'containerIds'] as Iterable).cast<String>().toList(growable: false)
            : const [],
      );
    }
    return null;
  }

  static List<ExternalCandidate> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ExternalCandidate>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ExternalCandidate.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ExternalCandidate> mapFromJson(dynamic json) {
    final map = <String, ExternalCandidate>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ExternalCandidate.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ExternalCandidate-objects as value to a dart map
  static Map<String, List<ExternalCandidate>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ExternalCandidate>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ExternalCandidate.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'project',
    'importable',
    'containers',
    'containerIds',
  };
}
