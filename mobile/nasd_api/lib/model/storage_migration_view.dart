//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageMigrationView {
  /// Returns a new [StorageMigrationView] instance.
  StorageMigrationView({
    required this.uid,
    required this.spaceUid,
    required this.phase,
    required this.outcome,
    required this.targetDeviceRef,
    required this.targetMajorMinor,
    required this.targetFsType,
    required this.targetStagingMount,
    this.targetFsUuid,
    this.sourceFsUuid,
    this.sourceDeviceRef,
    this.sourceDigest,
    this.targetDigest,
    this.failPhase,
    this.failCode,
    this.failReason,
    this.note,
    required this.entityVersion,
    required this.createdAt,
    required this.updatedAt,
  });

  String uid;

  String spaceUid;

  String phase;

  String outcome;

  String targetDeviceRef;

  String targetMajorMinor;

  String targetFsType;

  String targetStagingMount;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? targetFsUuid;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? sourceFsUuid;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? sourceDeviceRef;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? sourceDigest;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? targetDigest;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? failPhase;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? failCode;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? failReason;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? note;

  int entityVersion;

  String createdAt;

  String updatedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageMigrationView &&
    other.uid == uid &&
    other.spaceUid == spaceUid &&
    other.phase == phase &&
    other.outcome == outcome &&
    other.targetDeviceRef == targetDeviceRef &&
    other.targetMajorMinor == targetMajorMinor &&
    other.targetFsType == targetFsType &&
    other.targetStagingMount == targetStagingMount &&
    other.targetFsUuid == targetFsUuid &&
    other.sourceFsUuid == sourceFsUuid &&
    other.sourceDeviceRef == sourceDeviceRef &&
    other.sourceDigest == sourceDigest &&
    other.targetDigest == targetDigest &&
    other.failPhase == failPhase &&
    other.failCode == failCode &&
    other.failReason == failReason &&
    other.note == note &&
    other.entityVersion == entityVersion &&
    other.createdAt == createdAt &&
    other.updatedAt == updatedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (spaceUid.hashCode) +
    (phase.hashCode) +
    (outcome.hashCode) +
    (targetDeviceRef.hashCode) +
    (targetMajorMinor.hashCode) +
    (targetFsType.hashCode) +
    (targetStagingMount.hashCode) +
    (targetFsUuid == null ? 0 : targetFsUuid!.hashCode) +
    (sourceFsUuid == null ? 0 : sourceFsUuid!.hashCode) +
    (sourceDeviceRef == null ? 0 : sourceDeviceRef!.hashCode) +
    (sourceDigest == null ? 0 : sourceDigest!.hashCode) +
    (targetDigest == null ? 0 : targetDigest!.hashCode) +
    (failPhase == null ? 0 : failPhase!.hashCode) +
    (failCode == null ? 0 : failCode!.hashCode) +
    (failReason == null ? 0 : failReason!.hashCode) +
    (note == null ? 0 : note!.hashCode) +
    (entityVersion.hashCode) +
    (createdAt.hashCode) +
    (updatedAt.hashCode);

  @override
  String toString() => 'StorageMigrationView[uid=$uid, spaceUid=$spaceUid, phase=$phase, outcome=$outcome, targetDeviceRef=$targetDeviceRef, targetMajorMinor=$targetMajorMinor, targetFsType=$targetFsType, targetStagingMount=$targetStagingMount, targetFsUuid=$targetFsUuid, sourceFsUuid=$sourceFsUuid, sourceDeviceRef=$sourceDeviceRef, sourceDigest=$sourceDigest, targetDigest=$targetDigest, failPhase=$failPhase, failCode=$failCode, failReason=$failReason, note=$note, entityVersion=$entityVersion, createdAt=$createdAt, updatedAt=$updatedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'spaceUid'] = this.spaceUid;
      json[r'phase'] = this.phase;
      json[r'outcome'] = this.outcome;
      json[r'targetDeviceRef'] = this.targetDeviceRef;
      json[r'targetMajorMinor'] = this.targetMajorMinor;
      json[r'targetFsType'] = this.targetFsType;
      json[r'targetStagingMount'] = this.targetStagingMount;
    if (this.targetFsUuid != null) {
      json[r'targetFsUuid'] = this.targetFsUuid;
    } else {
      json[r'targetFsUuid'] = null;
    }
    if (this.sourceFsUuid != null) {
      json[r'sourceFsUuid'] = this.sourceFsUuid;
    } else {
      json[r'sourceFsUuid'] = null;
    }
    if (this.sourceDeviceRef != null) {
      json[r'sourceDeviceRef'] = this.sourceDeviceRef;
    } else {
      json[r'sourceDeviceRef'] = null;
    }
    if (this.sourceDigest != null) {
      json[r'sourceDigest'] = this.sourceDigest;
    } else {
      json[r'sourceDigest'] = null;
    }
    if (this.targetDigest != null) {
      json[r'targetDigest'] = this.targetDigest;
    } else {
      json[r'targetDigest'] = null;
    }
    if (this.failPhase != null) {
      json[r'failPhase'] = this.failPhase;
    } else {
      json[r'failPhase'] = null;
    }
    if (this.failCode != null) {
      json[r'failCode'] = this.failCode;
    } else {
      json[r'failCode'] = null;
    }
    if (this.failReason != null) {
      json[r'failReason'] = this.failReason;
    } else {
      json[r'failReason'] = null;
    }
    if (this.note != null) {
      json[r'note'] = this.note;
    } else {
      json[r'note'] = null;
    }
      json[r'entityVersion'] = this.entityVersion;
      json[r'createdAt'] = this.createdAt;
      json[r'updatedAt'] = this.updatedAt;
    return json;
  }

  /// Returns a new [StorageMigrationView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageMigrationView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "StorageMigrationView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "StorageMigrationView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'spaceUid'), 'Required key "StorageMigrationView[spaceUid]" is missing from JSON.');
        assert(json[r'spaceUid'] != null, 'Required key "StorageMigrationView[spaceUid]" has a null value in JSON.');
        assert(json.containsKey(r'phase'), 'Required key "StorageMigrationView[phase]" is missing from JSON.');
        assert(json[r'phase'] != null, 'Required key "StorageMigrationView[phase]" has a null value in JSON.');
        assert(json.containsKey(r'outcome'), 'Required key "StorageMigrationView[outcome]" is missing from JSON.');
        assert(json[r'outcome'] != null, 'Required key "StorageMigrationView[outcome]" has a null value in JSON.');
        assert(json.containsKey(r'targetDeviceRef'), 'Required key "StorageMigrationView[targetDeviceRef]" is missing from JSON.');
        assert(json[r'targetDeviceRef'] != null, 'Required key "StorageMigrationView[targetDeviceRef]" has a null value in JSON.');
        assert(json.containsKey(r'targetMajorMinor'), 'Required key "StorageMigrationView[targetMajorMinor]" is missing from JSON.');
        assert(json[r'targetMajorMinor'] != null, 'Required key "StorageMigrationView[targetMajorMinor]" has a null value in JSON.');
        assert(json.containsKey(r'targetFsType'), 'Required key "StorageMigrationView[targetFsType]" is missing from JSON.');
        assert(json[r'targetFsType'] != null, 'Required key "StorageMigrationView[targetFsType]" has a null value in JSON.');
        assert(json.containsKey(r'targetStagingMount'), 'Required key "StorageMigrationView[targetStagingMount]" is missing from JSON.');
        assert(json[r'targetStagingMount'] != null, 'Required key "StorageMigrationView[targetStagingMount]" has a null value in JSON.');
        assert(json.containsKey(r'entityVersion'), 'Required key "StorageMigrationView[entityVersion]" is missing from JSON.');
        assert(json[r'entityVersion'] != null, 'Required key "StorageMigrationView[entityVersion]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "StorageMigrationView[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "StorageMigrationView[createdAt]" has a null value in JSON.');
        assert(json.containsKey(r'updatedAt'), 'Required key "StorageMigrationView[updatedAt]" is missing from JSON.');
        assert(json[r'updatedAt'] != null, 'Required key "StorageMigrationView[updatedAt]" has a null value in JSON.');
        return true;
      }());

      return StorageMigrationView(
        uid: mapValueOfType<String>(json, r'uid')!,
        spaceUid: mapValueOfType<String>(json, r'spaceUid')!,
        phase: mapValueOfType<String>(json, r'phase')!,
        outcome: mapValueOfType<String>(json, r'outcome')!,
        targetDeviceRef: mapValueOfType<String>(json, r'targetDeviceRef')!,
        targetMajorMinor: mapValueOfType<String>(json, r'targetMajorMinor')!,
        targetFsType: mapValueOfType<String>(json, r'targetFsType')!,
        targetStagingMount: mapValueOfType<String>(json, r'targetStagingMount')!,
        targetFsUuid: mapValueOfType<String>(json, r'targetFsUuid'),
        sourceFsUuid: mapValueOfType<String>(json, r'sourceFsUuid'),
        sourceDeviceRef: mapValueOfType<String>(json, r'sourceDeviceRef'),
        sourceDigest: mapValueOfType<String>(json, r'sourceDigest'),
        targetDigest: mapValueOfType<String>(json, r'targetDigest'),
        failPhase: mapValueOfType<String>(json, r'failPhase'),
        failCode: mapValueOfType<String>(json, r'failCode'),
        failReason: mapValueOfType<String>(json, r'failReason'),
        note: mapValueOfType<String>(json, r'note'),
        entityVersion: mapValueOfType<int>(json, r'entityVersion')!,
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
        updatedAt: mapValueOfType<String>(json, r'updatedAt')!,
      );
    }
    return null;
  }

  static List<StorageMigrationView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageMigrationView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageMigrationView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageMigrationView> mapFromJson(dynamic json) {
    final map = <String, StorageMigrationView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageMigrationView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageMigrationView-objects as value to a dart map
  static Map<String, List<StorageMigrationView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageMigrationView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageMigrationView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'spaceUid',
    'phase',
    'outcome',
    'targetDeviceRef',
    'targetMajorMinor',
    'targetFsType',
    'targetStagingMount',
    'entityVersion',
    'createdAt',
    'updatedAt',
  };
}
