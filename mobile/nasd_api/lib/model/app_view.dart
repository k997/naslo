//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class AppView {
  /// Returns a new [AppView] instance.
  AppView({
    required this.uid,
    required this.name,
    required this.kind,
    required this.status,
    required this.entityVersion,
    required this.dataDestroyed,
    this.composeProject,
    this.management,
    required this.createdAt,
    required this.updatedAt,
  });

  String uid;

  String name;

  /// Generic/Official/ExternalCompose(来源标注)
  String kind;

  /// Active/Uninstalled(卸载默认保留数据)
  String status;

  /// If-Match 卸载/删除数据前置
  int entityVersion;

  /// 自有数据目录已销毁(删除数据单独确认的记录事实)
  bool dataDestroyed;

  /// 原 compose 项目名(ExternalCompose 导入/接管的事实;Generic 为空)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? composeProject;

  /// ''(未接管,默认)|TakenOver(已显式接管,生命周期按原项目名驱动)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? management;

  String createdAt;

  String updatedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is AppView &&
    other.uid == uid &&
    other.name == name &&
    other.kind == kind &&
    other.status == status &&
    other.entityVersion == entityVersion &&
    other.dataDestroyed == dataDestroyed &&
    other.composeProject == composeProject &&
    other.management == management &&
    other.createdAt == createdAt &&
    other.updatedAt == updatedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (name.hashCode) +
    (kind.hashCode) +
    (status.hashCode) +
    (entityVersion.hashCode) +
    (dataDestroyed.hashCode) +
    (composeProject == null ? 0 : composeProject!.hashCode) +
    (management == null ? 0 : management!.hashCode) +
    (createdAt.hashCode) +
    (updatedAt.hashCode);

  @override
  String toString() => 'AppView[uid=$uid, name=$name, kind=$kind, status=$status, entityVersion=$entityVersion, dataDestroyed=$dataDestroyed, composeProject=$composeProject, management=$management, createdAt=$createdAt, updatedAt=$updatedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'name'] = this.name;
      json[r'kind'] = this.kind;
      json[r'status'] = this.status;
      json[r'entityVersion'] = this.entityVersion;
      json[r'dataDestroyed'] = this.dataDestroyed;
    if (this.composeProject != null) {
      json[r'composeProject'] = this.composeProject;
    } else {
      json[r'composeProject'] = null;
    }
    if (this.management != null) {
      json[r'management'] = this.management;
    } else {
      json[r'management'] = null;
    }
      json[r'createdAt'] = this.createdAt;
      json[r'updatedAt'] = this.updatedAt;
    return json;
  }

  /// Returns a new [AppView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static AppView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "AppView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "AppView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "AppView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "AppView[name]" has a null value in JSON.');
        assert(json.containsKey(r'kind'), 'Required key "AppView[kind]" is missing from JSON.');
        assert(json[r'kind'] != null, 'Required key "AppView[kind]" has a null value in JSON.');
        assert(json.containsKey(r'status'), 'Required key "AppView[status]" is missing from JSON.');
        assert(json[r'status'] != null, 'Required key "AppView[status]" has a null value in JSON.');
        assert(json.containsKey(r'entityVersion'), 'Required key "AppView[entityVersion]" is missing from JSON.');
        assert(json[r'entityVersion'] != null, 'Required key "AppView[entityVersion]" has a null value in JSON.');
        assert(json.containsKey(r'dataDestroyed'), 'Required key "AppView[dataDestroyed]" is missing from JSON.');
        assert(json[r'dataDestroyed'] != null, 'Required key "AppView[dataDestroyed]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "AppView[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "AppView[createdAt]" has a null value in JSON.');
        assert(json.containsKey(r'updatedAt'), 'Required key "AppView[updatedAt]" is missing from JSON.');
        assert(json[r'updatedAt'] != null, 'Required key "AppView[updatedAt]" has a null value in JSON.');
        return true;
      }());

      return AppView(
        uid: mapValueOfType<String>(json, r'uid')!,
        name: mapValueOfType<String>(json, r'name')!,
        kind: mapValueOfType<String>(json, r'kind')!,
        status: mapValueOfType<String>(json, r'status')!,
        entityVersion: mapValueOfType<int>(json, r'entityVersion')!,
        dataDestroyed: mapValueOfType<bool>(json, r'dataDestroyed')!,
        composeProject: mapValueOfType<String>(json, r'composeProject'),
        management: mapValueOfType<String>(json, r'management'),
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
        updatedAt: mapValueOfType<String>(json, r'updatedAt')!,
      );
    }
    return null;
  }

  static List<AppView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <AppView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = AppView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, AppView> mapFromJson(dynamic json) {
    final map = <String, AppView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = AppView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of AppView-objects as value to a dart map
  static Map<String, List<AppView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<AppView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = AppView.listFromJson(entry.value, growable: growable,);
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
    'entityVersion',
    'dataDestroyed',
    'createdAt',
    'updatedAt',
  };
}
