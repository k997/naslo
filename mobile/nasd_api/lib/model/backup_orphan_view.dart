//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class BackupOrphanView {
  /// Returns a new [BackupOrphanView] instance.
  BackupOrphanView({
    required this.uid,
    required this.snapshotId,
    this.slot,
    required this.runKey,
    required this.discoveredAt,
    required this.state,
    this.note,
  });

  String uid;

  String snapshotId;

  /// \"\" = 手动运行,省略
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? slot;

  /// 诊断把手(引擎侧运行的幂等名)
  String runKey;

  String discoveredAt;

  String state;

  /// 结算注记(结算行才有
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? note;

  @override
  bool operator ==(Object other) => identical(this, other) || other is BackupOrphanView &&
    other.uid == uid &&
    other.snapshotId == snapshotId &&
    other.slot == slot &&
    other.runKey == runKey &&
    other.discoveredAt == discoveredAt &&
    other.state == state &&
    other.note == note;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (snapshotId.hashCode) +
    (slot == null ? 0 : slot!.hashCode) +
    (runKey.hashCode) +
    (discoveredAt.hashCode) +
    (state.hashCode) +
    (note == null ? 0 : note!.hashCode);

  @override
  String toString() => 'BackupOrphanView[uid=$uid, snapshotId=$snapshotId, slot=$slot, runKey=$runKey, discoveredAt=$discoveredAt, state=$state, note=$note]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'snapshotId'] = this.snapshotId;
    if (this.slot != null) {
      json[r'slot'] = this.slot;
    } else {
      json[r'slot'] = null;
    }
      json[r'runKey'] = this.runKey;
      json[r'discoveredAt'] = this.discoveredAt;
      json[r'state'] = this.state;
    if (this.note != null) {
      json[r'note'] = this.note;
    } else {
      json[r'note'] = null;
    }
    return json;
  }

  /// Returns a new [BackupOrphanView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static BackupOrphanView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "BackupOrphanView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "BackupOrphanView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'snapshotId'), 'Required key "BackupOrphanView[snapshotId]" is missing from JSON.');
        assert(json[r'snapshotId'] != null, 'Required key "BackupOrphanView[snapshotId]" has a null value in JSON.');
        assert(json.containsKey(r'runKey'), 'Required key "BackupOrphanView[runKey]" is missing from JSON.');
        assert(json[r'runKey'] != null, 'Required key "BackupOrphanView[runKey]" has a null value in JSON.');
        assert(json.containsKey(r'discoveredAt'), 'Required key "BackupOrphanView[discoveredAt]" is missing from JSON.');
        assert(json[r'discoveredAt'] != null, 'Required key "BackupOrphanView[discoveredAt]" has a null value in JSON.');
        assert(json.containsKey(r'state'), 'Required key "BackupOrphanView[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "BackupOrphanView[state]" has a null value in JSON.');
        return true;
      }());

      return BackupOrphanView(
        uid: mapValueOfType<String>(json, r'uid')!,
        snapshotId: mapValueOfType<String>(json, r'snapshotId')!,
        slot: mapValueOfType<String>(json, r'slot'),
        runKey: mapValueOfType<String>(json, r'runKey')!,
        discoveredAt: mapValueOfType<String>(json, r'discoveredAt')!,
        state: mapValueOfType<String>(json, r'state')!,
        note: mapValueOfType<String>(json, r'note'),
      );
    }
    return null;
  }

  static List<BackupOrphanView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <BackupOrphanView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = BackupOrphanView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, BackupOrphanView> mapFromJson(dynamic json) {
    final map = <String, BackupOrphanView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = BackupOrphanView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of BackupOrphanView-objects as value to a dart map
  static Map<String, List<BackupOrphanView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<BackupOrphanView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = BackupOrphanView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'snapshotId',
    'runKey',
    'discoveredAt',
    'state',
  };
}
