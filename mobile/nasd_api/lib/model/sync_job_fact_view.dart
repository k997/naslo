//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SyncJobFactView {
  /// Returns a new [SyncJobFactView] instance.
  SyncJobFactView({
    required this.uid,
    required this.direction,
    this.mode,
    required this.sourceSpaceUid,
    this.sourceScope,
    required this.destSpaceUid,
    this.destScope,
    this.activeRunState,
    required this.openConflicts,
    required this.deleteAuthorized,
  });

  String uid;

  String direction;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? mode;

  String sourceSpaceUid;

  /// 空串 = 空间根(覆盖一切);省略即空
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? sourceScope;

  String destSpaceUid;

  /// 同 sourceScope
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? destScope;

  /// 在途 run 状态词(§9 词汇);无在途 run 时省略
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? activeRunState;

  /// OPEN 冲突行数
  int openConflicts;

  /// 镜像删除传播的作业级授权事实(false 恒在场)
  bool deleteAuthorized;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SyncJobFactView &&
    other.uid == uid &&
    other.direction == direction &&
    other.mode == mode &&
    other.sourceSpaceUid == sourceSpaceUid &&
    other.sourceScope == sourceScope &&
    other.destSpaceUid == destSpaceUid &&
    other.destScope == destScope &&
    other.activeRunState == activeRunState &&
    other.openConflicts == openConflicts &&
    other.deleteAuthorized == deleteAuthorized;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (direction.hashCode) +
    (mode == null ? 0 : mode!.hashCode) +
    (sourceSpaceUid.hashCode) +
    (sourceScope == null ? 0 : sourceScope!.hashCode) +
    (destSpaceUid.hashCode) +
    (destScope == null ? 0 : destScope!.hashCode) +
    (activeRunState == null ? 0 : activeRunState!.hashCode) +
    (openConflicts.hashCode) +
    (deleteAuthorized.hashCode);

  @override
  String toString() => 'SyncJobFactView[uid=$uid, direction=$direction, mode=$mode, sourceSpaceUid=$sourceSpaceUid, sourceScope=$sourceScope, destSpaceUid=$destSpaceUid, destScope=$destScope, activeRunState=$activeRunState, openConflicts=$openConflicts, deleteAuthorized=$deleteAuthorized]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'direction'] = this.direction;
    if (this.mode != null) {
      json[r'mode'] = this.mode;
    } else {
      json[r'mode'] = null;
    }
      json[r'sourceSpaceUid'] = this.sourceSpaceUid;
    if (this.sourceScope != null) {
      json[r'sourceScope'] = this.sourceScope;
    } else {
      json[r'sourceScope'] = null;
    }
      json[r'destSpaceUid'] = this.destSpaceUid;
    if (this.destScope != null) {
      json[r'destScope'] = this.destScope;
    } else {
      json[r'destScope'] = null;
    }
    if (this.activeRunState != null) {
      json[r'activeRunState'] = this.activeRunState;
    } else {
      json[r'activeRunState'] = null;
    }
      json[r'openConflicts'] = this.openConflicts;
      json[r'deleteAuthorized'] = this.deleteAuthorized;
    return json;
  }

  /// Returns a new [SyncJobFactView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SyncJobFactView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "SyncJobFactView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "SyncJobFactView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'direction'), 'Required key "SyncJobFactView[direction]" is missing from JSON.');
        assert(json[r'direction'] != null, 'Required key "SyncJobFactView[direction]" has a null value in JSON.');
        assert(json.containsKey(r'sourceSpaceUid'), 'Required key "SyncJobFactView[sourceSpaceUid]" is missing from JSON.');
        assert(json[r'sourceSpaceUid'] != null, 'Required key "SyncJobFactView[sourceSpaceUid]" has a null value in JSON.');
        assert(json.containsKey(r'destSpaceUid'), 'Required key "SyncJobFactView[destSpaceUid]" is missing from JSON.');
        assert(json[r'destSpaceUid'] != null, 'Required key "SyncJobFactView[destSpaceUid]" has a null value in JSON.');
        assert(json.containsKey(r'openConflicts'), 'Required key "SyncJobFactView[openConflicts]" is missing from JSON.');
        assert(json[r'openConflicts'] != null, 'Required key "SyncJobFactView[openConflicts]" has a null value in JSON.');
        assert(json.containsKey(r'deleteAuthorized'), 'Required key "SyncJobFactView[deleteAuthorized]" is missing from JSON.');
        assert(json[r'deleteAuthorized'] != null, 'Required key "SyncJobFactView[deleteAuthorized]" has a null value in JSON.');
        return true;
      }());

      return SyncJobFactView(
        uid: mapValueOfType<String>(json, r'uid')!,
        direction: mapValueOfType<String>(json, r'direction')!,
        mode: mapValueOfType<String>(json, r'mode'),
        sourceSpaceUid: mapValueOfType<String>(json, r'sourceSpaceUid')!,
        sourceScope: mapValueOfType<String>(json, r'sourceScope'),
        destSpaceUid: mapValueOfType<String>(json, r'destSpaceUid')!,
        destScope: mapValueOfType<String>(json, r'destScope'),
        activeRunState: mapValueOfType<String>(json, r'activeRunState'),
        openConflicts: mapValueOfType<int>(json, r'openConflicts')!,
        deleteAuthorized: mapValueOfType<bool>(json, r'deleteAuthorized')!,
      );
    }
    return null;
  }

  static List<SyncJobFactView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncJobFactView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncJobFactView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SyncJobFactView> mapFromJson(dynamic json) {
    final map = <String, SyncJobFactView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SyncJobFactView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SyncJobFactView-objects as value to a dart map
  static Map<String, List<SyncJobFactView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SyncJobFactView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SyncJobFactView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'direction',
    'sourceSpaceUid',
    'destSpaceUid',
    'openConflicts',
    'deleteAuthorized',
  };
}
