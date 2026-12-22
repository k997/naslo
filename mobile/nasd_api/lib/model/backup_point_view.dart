//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class BackupPointView {
  /// Returns a new [BackupPointView] instance.
  BackupPointView({
    required this.uid,
    required this.taskUid,
    this.slot,
    required this.snapshotId,
    required this.state,
    required this.accessibility,
    required this.integrity,
    required this.capturedAt,
    required this.updatedAt,
    this.app,
  });

  String uid;

  String taskUid;

  /// \"\" = 手动运行,省略
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? slot;

  String snapshotId;

  String state;

  String accessibility;

  String integrity;

  String capturedAt;

  String updatedAt;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  BackupAppComposition? app;

  @override
  bool operator ==(Object other) => identical(this, other) || other is BackupPointView &&
    other.uid == uid &&
    other.taskUid == taskUid &&
    other.slot == slot &&
    other.snapshotId == snapshotId &&
    other.state == state &&
    other.accessibility == accessibility &&
    other.integrity == integrity &&
    other.capturedAt == capturedAt &&
    other.updatedAt == updatedAt &&
    other.app == app;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (taskUid.hashCode) +
    (slot == null ? 0 : slot!.hashCode) +
    (snapshotId.hashCode) +
    (state.hashCode) +
    (accessibility.hashCode) +
    (integrity.hashCode) +
    (capturedAt.hashCode) +
    (updatedAt.hashCode) +
    (app == null ? 0 : app!.hashCode);

  @override
  String toString() => 'BackupPointView[uid=$uid, taskUid=$taskUid, slot=$slot, snapshotId=$snapshotId, state=$state, accessibility=$accessibility, integrity=$integrity, capturedAt=$capturedAt, updatedAt=$updatedAt, app=$app]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'taskUid'] = this.taskUid;
    if (this.slot != null) {
      json[r'slot'] = this.slot;
    } else {
      json[r'slot'] = null;
    }
      json[r'snapshotId'] = this.snapshotId;
      json[r'state'] = this.state;
      json[r'accessibility'] = this.accessibility;
      json[r'integrity'] = this.integrity;
      json[r'capturedAt'] = this.capturedAt;
      json[r'updatedAt'] = this.updatedAt;
    if (this.app != null) {
      json[r'app'] = this.app;
    } else {
      json[r'app'] = null;
    }
    return json;
  }

  /// Returns a new [BackupPointView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static BackupPointView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "BackupPointView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "BackupPointView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'taskUid'), 'Required key "BackupPointView[taskUid]" is missing from JSON.');
        assert(json[r'taskUid'] != null, 'Required key "BackupPointView[taskUid]" has a null value in JSON.');
        assert(json.containsKey(r'snapshotId'), 'Required key "BackupPointView[snapshotId]" is missing from JSON.');
        assert(json[r'snapshotId'] != null, 'Required key "BackupPointView[snapshotId]" has a null value in JSON.');
        assert(json.containsKey(r'state'), 'Required key "BackupPointView[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "BackupPointView[state]" has a null value in JSON.');
        assert(json.containsKey(r'accessibility'), 'Required key "BackupPointView[accessibility]" is missing from JSON.');
        assert(json[r'accessibility'] != null, 'Required key "BackupPointView[accessibility]" has a null value in JSON.');
        assert(json.containsKey(r'integrity'), 'Required key "BackupPointView[integrity]" is missing from JSON.');
        assert(json[r'integrity'] != null, 'Required key "BackupPointView[integrity]" has a null value in JSON.');
        assert(json.containsKey(r'capturedAt'), 'Required key "BackupPointView[capturedAt]" is missing from JSON.');
        assert(json[r'capturedAt'] != null, 'Required key "BackupPointView[capturedAt]" has a null value in JSON.');
        assert(json.containsKey(r'updatedAt'), 'Required key "BackupPointView[updatedAt]" is missing from JSON.');
        assert(json[r'updatedAt'] != null, 'Required key "BackupPointView[updatedAt]" has a null value in JSON.');
        return true;
      }());

      return BackupPointView(
        uid: mapValueOfType<String>(json, r'uid')!,
        taskUid: mapValueOfType<String>(json, r'taskUid')!,
        slot: mapValueOfType<String>(json, r'slot'),
        snapshotId: mapValueOfType<String>(json, r'snapshotId')!,
        state: mapValueOfType<String>(json, r'state')!,
        accessibility: mapValueOfType<String>(json, r'accessibility')!,
        integrity: mapValueOfType<String>(json, r'integrity')!,
        capturedAt: mapValueOfType<String>(json, r'capturedAt')!,
        updatedAt: mapValueOfType<String>(json, r'updatedAt')!,
        app: BackupAppComposition.fromJson(json[r'app']),
      );
    }
    return null;
  }

  static List<BackupPointView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <BackupPointView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = BackupPointView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, BackupPointView> mapFromJson(dynamic json) {
    final map = <String, BackupPointView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = BackupPointView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of BackupPointView-objects as value to a dart map
  static Map<String, List<BackupPointView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<BackupPointView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = BackupPointView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'taskUid',
    'snapshotId',
    'state',
    'accessibility',
    'integrity',
    'capturedAt',
    'updatedAt',
  };
}
