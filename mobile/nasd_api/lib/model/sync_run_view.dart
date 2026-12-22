//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SyncRunView {
  /// Returns a new [SyncRunView] instance.
  SyncRunView({
    required this.uid,
    required this.jobUid,
    required this.state,
    required this.complete,
    this.sourceItems,
    this.destinationItems,
    this.created,
    this.updated,
    this.kept,
    this.keptRemote,
    this.conflicts,
    this.failures,
    this.deletionsPlanned,
    this.deletionsExecuted,
    this.baselineHead,
    this.readmissionCause,
    this.recoveryCause,
    required this.createdAt,
    required this.updatedAt,
  });

  String uid;

  String jobUid;

  /// §8.2 状态机词汇:IDLE/SCANNING/PLANNED/APPLYING/VERIFYING/COMPLETED/PARTIAL/CONFLICTED/BLOCKED/HISTORY_UNKNOWN
  String state;

  bool complete;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? sourceItems;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? destinationItems;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? created;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? updated;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? kept;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? keptRemote;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? conflicts;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? failures;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? deletionsPlanned;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? deletionsExecuted;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? baselineHead;

  /// HISTORY_UNKNOWN 的重新准入原因词
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? readmissionCause;

  /// 租约/取消的恢复记账词
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? recoveryCause;

  String createdAt;

  String updatedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SyncRunView &&
    other.uid == uid &&
    other.jobUid == jobUid &&
    other.state == state &&
    other.complete == complete &&
    other.sourceItems == sourceItems &&
    other.destinationItems == destinationItems &&
    other.created == created &&
    other.updated == updated &&
    other.kept == kept &&
    other.keptRemote == keptRemote &&
    other.conflicts == conflicts &&
    other.failures == failures &&
    other.deletionsPlanned == deletionsPlanned &&
    other.deletionsExecuted == deletionsExecuted &&
    other.baselineHead == baselineHead &&
    other.readmissionCause == readmissionCause &&
    other.recoveryCause == recoveryCause &&
    other.createdAt == createdAt &&
    other.updatedAt == updatedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (jobUid.hashCode) +
    (state.hashCode) +
    (complete.hashCode) +
    (sourceItems == null ? 0 : sourceItems!.hashCode) +
    (destinationItems == null ? 0 : destinationItems!.hashCode) +
    (created == null ? 0 : created!.hashCode) +
    (updated == null ? 0 : updated!.hashCode) +
    (kept == null ? 0 : kept!.hashCode) +
    (keptRemote == null ? 0 : keptRemote!.hashCode) +
    (conflicts == null ? 0 : conflicts!.hashCode) +
    (failures == null ? 0 : failures!.hashCode) +
    (deletionsPlanned == null ? 0 : deletionsPlanned!.hashCode) +
    (deletionsExecuted == null ? 0 : deletionsExecuted!.hashCode) +
    (baselineHead == null ? 0 : baselineHead!.hashCode) +
    (readmissionCause == null ? 0 : readmissionCause!.hashCode) +
    (recoveryCause == null ? 0 : recoveryCause!.hashCode) +
    (createdAt.hashCode) +
    (updatedAt.hashCode);

  @override
  String toString() => 'SyncRunView[uid=$uid, jobUid=$jobUid, state=$state, complete=$complete, sourceItems=$sourceItems, destinationItems=$destinationItems, created=$created, updated=$updated, kept=$kept, keptRemote=$keptRemote, conflicts=$conflicts, failures=$failures, deletionsPlanned=$deletionsPlanned, deletionsExecuted=$deletionsExecuted, baselineHead=$baselineHead, readmissionCause=$readmissionCause, recoveryCause=$recoveryCause, createdAt=$createdAt, updatedAt=$updatedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'jobUid'] = this.jobUid;
      json[r'state'] = this.state;
      json[r'complete'] = this.complete;
    if (this.sourceItems != null) {
      json[r'sourceItems'] = this.sourceItems;
    } else {
      json[r'sourceItems'] = null;
    }
    if (this.destinationItems != null) {
      json[r'destinationItems'] = this.destinationItems;
    } else {
      json[r'destinationItems'] = null;
    }
    if (this.created != null) {
      json[r'created'] = this.created;
    } else {
      json[r'created'] = null;
    }
    if (this.updated != null) {
      json[r'updated'] = this.updated;
    } else {
      json[r'updated'] = null;
    }
    if (this.kept != null) {
      json[r'kept'] = this.kept;
    } else {
      json[r'kept'] = null;
    }
    if (this.keptRemote != null) {
      json[r'keptRemote'] = this.keptRemote;
    } else {
      json[r'keptRemote'] = null;
    }
    if (this.conflicts != null) {
      json[r'conflicts'] = this.conflicts;
    } else {
      json[r'conflicts'] = null;
    }
    if (this.failures != null) {
      json[r'failures'] = this.failures;
    } else {
      json[r'failures'] = null;
    }
    if (this.deletionsPlanned != null) {
      json[r'deletionsPlanned'] = this.deletionsPlanned;
    } else {
      json[r'deletionsPlanned'] = null;
    }
    if (this.deletionsExecuted != null) {
      json[r'deletionsExecuted'] = this.deletionsExecuted;
    } else {
      json[r'deletionsExecuted'] = null;
    }
    if (this.baselineHead != null) {
      json[r'baselineHead'] = this.baselineHead;
    } else {
      json[r'baselineHead'] = null;
    }
    if (this.readmissionCause != null) {
      json[r'readmissionCause'] = this.readmissionCause;
    } else {
      json[r'readmissionCause'] = null;
    }
    if (this.recoveryCause != null) {
      json[r'recoveryCause'] = this.recoveryCause;
    } else {
      json[r'recoveryCause'] = null;
    }
      json[r'createdAt'] = this.createdAt;
      json[r'updatedAt'] = this.updatedAt;
    return json;
  }

  /// Returns a new [SyncRunView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SyncRunView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "SyncRunView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "SyncRunView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'jobUid'), 'Required key "SyncRunView[jobUid]" is missing from JSON.');
        assert(json[r'jobUid'] != null, 'Required key "SyncRunView[jobUid]" has a null value in JSON.');
        assert(json.containsKey(r'state'), 'Required key "SyncRunView[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "SyncRunView[state]" has a null value in JSON.');
        assert(json.containsKey(r'complete'), 'Required key "SyncRunView[complete]" is missing from JSON.');
        assert(json[r'complete'] != null, 'Required key "SyncRunView[complete]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "SyncRunView[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "SyncRunView[createdAt]" has a null value in JSON.');
        assert(json.containsKey(r'updatedAt'), 'Required key "SyncRunView[updatedAt]" is missing from JSON.');
        assert(json[r'updatedAt'] != null, 'Required key "SyncRunView[updatedAt]" has a null value in JSON.');
        return true;
      }());

      return SyncRunView(
        uid: mapValueOfType<String>(json, r'uid')!,
        jobUid: mapValueOfType<String>(json, r'jobUid')!,
        state: mapValueOfType<String>(json, r'state')!,
        complete: mapValueOfType<bool>(json, r'complete')!,
        sourceItems: mapValueOfType<int>(json, r'sourceItems'),
        destinationItems: mapValueOfType<int>(json, r'destinationItems'),
        created: mapValueOfType<int>(json, r'created'),
        updated: mapValueOfType<int>(json, r'updated'),
        kept: mapValueOfType<int>(json, r'kept'),
        keptRemote: mapValueOfType<int>(json, r'keptRemote'),
        conflicts: mapValueOfType<int>(json, r'conflicts'),
        failures: mapValueOfType<int>(json, r'failures'),
        deletionsPlanned: mapValueOfType<int>(json, r'deletionsPlanned'),
        deletionsExecuted: mapValueOfType<int>(json, r'deletionsExecuted'),
        baselineHead: mapValueOfType<String>(json, r'baselineHead'),
        readmissionCause: mapValueOfType<String>(json, r'readmissionCause'),
        recoveryCause: mapValueOfType<String>(json, r'recoveryCause'),
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
        updatedAt: mapValueOfType<String>(json, r'updatedAt')!,
      );
    }
    return null;
  }

  static List<SyncRunView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncRunView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncRunView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SyncRunView> mapFromJson(dynamic json) {
    final map = <String, SyncRunView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SyncRunView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SyncRunView-objects as value to a dart map
  static Map<String, List<SyncRunView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SyncRunView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SyncRunView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'jobUid',
    'state',
    'complete',
    'createdAt',
    'updatedAt',
  };
}
