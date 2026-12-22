//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class RestorePreviewView {
  /// Returns a new [RestorePreviewView] instance.
  RestorePreviewView({
    required this.taskUid,
    required this.taskName,
    required this.pointUid,
    required this.snapshotId,
    required this.capturedAt,
    required this.source_,
    required this.repository,
    required this.target,
    this.coverage = const [],
    required this.coverageDigest,
    this.include = const [],
    required this.planKey,
    this.app,
    this.appRestore,
  });

  String taskUid;

  String taskName;

  String pointUid;

  String snapshotId;

  String capturedAt;

  String source_;

  String repository;

  String target;

  List<BackupManifestItem> coverage;

  String coverageDigest;

  List<String> include;

  String planKey;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  BackupAppComposition? app;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  BackupAppRestore? appRestore;

  @override
  bool operator ==(Object other) => identical(this, other) || other is RestorePreviewView &&
    other.taskUid == taskUid &&
    other.taskName == taskName &&
    other.pointUid == pointUid &&
    other.snapshotId == snapshotId &&
    other.capturedAt == capturedAt &&
    other.source_ == source_ &&
    other.repository == repository &&
    other.target == target &&
    _deepEquality.equals(other.coverage, coverage) &&
    other.coverageDigest == coverageDigest &&
    _deepEquality.equals(other.include, include) &&
    other.planKey == planKey &&
    other.app == app &&
    other.appRestore == appRestore;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (taskUid.hashCode) +
    (taskName.hashCode) +
    (pointUid.hashCode) +
    (snapshotId.hashCode) +
    (capturedAt.hashCode) +
    (source_.hashCode) +
    (repository.hashCode) +
    (target.hashCode) +
    (coverage.hashCode) +
    (coverageDigest.hashCode) +
    (include.hashCode) +
    (planKey.hashCode) +
    (app == null ? 0 : app!.hashCode) +
    (appRestore == null ? 0 : appRestore!.hashCode);

  @override
  String toString() => 'RestorePreviewView[taskUid=$taskUid, taskName=$taskName, pointUid=$pointUid, snapshotId=$snapshotId, capturedAt=$capturedAt, source_=$source_, repository=$repository, target=$target, coverage=$coverage, coverageDigest=$coverageDigest, include=$include, planKey=$planKey, app=$app, appRestore=$appRestore]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'taskUid'] = this.taskUid;
      json[r'taskName'] = this.taskName;
      json[r'pointUid'] = this.pointUid;
      json[r'snapshotId'] = this.snapshotId;
      json[r'capturedAt'] = this.capturedAt;
      json[r'source'] = this.source_;
      json[r'repository'] = this.repository;
      json[r'target'] = this.target;
      json[r'coverage'] = this.coverage;
      json[r'coverageDigest'] = this.coverageDigest;
      json[r'include'] = this.include;
      json[r'planKey'] = this.planKey;
    if (this.app != null) {
      json[r'app'] = this.app;
    } else {
      json[r'app'] = null;
    }
    if (this.appRestore != null) {
      json[r'appRestore'] = this.appRestore;
    } else {
      json[r'appRestore'] = null;
    }
    return json;
  }

  /// Returns a new [RestorePreviewView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static RestorePreviewView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'taskUid'), 'Required key "RestorePreviewView[taskUid]" is missing from JSON.');
        assert(json[r'taskUid'] != null, 'Required key "RestorePreviewView[taskUid]" has a null value in JSON.');
        assert(json.containsKey(r'taskName'), 'Required key "RestorePreviewView[taskName]" is missing from JSON.');
        assert(json[r'taskName'] != null, 'Required key "RestorePreviewView[taskName]" has a null value in JSON.');
        assert(json.containsKey(r'pointUid'), 'Required key "RestorePreviewView[pointUid]" is missing from JSON.');
        assert(json[r'pointUid'] != null, 'Required key "RestorePreviewView[pointUid]" has a null value in JSON.');
        assert(json.containsKey(r'snapshotId'), 'Required key "RestorePreviewView[snapshotId]" is missing from JSON.');
        assert(json[r'snapshotId'] != null, 'Required key "RestorePreviewView[snapshotId]" has a null value in JSON.');
        assert(json.containsKey(r'capturedAt'), 'Required key "RestorePreviewView[capturedAt]" is missing from JSON.');
        assert(json[r'capturedAt'] != null, 'Required key "RestorePreviewView[capturedAt]" has a null value in JSON.');
        assert(json.containsKey(r'source'), 'Required key "RestorePreviewView[source]" is missing from JSON.');
        assert(json[r'source'] != null, 'Required key "RestorePreviewView[source]" has a null value in JSON.');
        assert(json.containsKey(r'repository'), 'Required key "RestorePreviewView[repository]" is missing from JSON.');
        assert(json[r'repository'] != null, 'Required key "RestorePreviewView[repository]" has a null value in JSON.');
        assert(json.containsKey(r'target'), 'Required key "RestorePreviewView[target]" is missing from JSON.');
        assert(json[r'target'] != null, 'Required key "RestorePreviewView[target]" has a null value in JSON.');
        assert(json.containsKey(r'coverage'), 'Required key "RestorePreviewView[coverage]" is missing from JSON.');
        assert(json[r'coverage'] != null, 'Required key "RestorePreviewView[coverage]" has a null value in JSON.');
        assert(json.containsKey(r'coverageDigest'), 'Required key "RestorePreviewView[coverageDigest]" is missing from JSON.');
        assert(json[r'coverageDigest'] != null, 'Required key "RestorePreviewView[coverageDigest]" has a null value in JSON.');
        assert(json.containsKey(r'planKey'), 'Required key "RestorePreviewView[planKey]" is missing from JSON.');
        assert(json[r'planKey'] != null, 'Required key "RestorePreviewView[planKey]" has a null value in JSON.');
        return true;
      }());

      return RestorePreviewView(
        taskUid: mapValueOfType<String>(json, r'taskUid')!,
        taskName: mapValueOfType<String>(json, r'taskName')!,
        pointUid: mapValueOfType<String>(json, r'pointUid')!,
        snapshotId: mapValueOfType<String>(json, r'snapshotId')!,
        capturedAt: mapValueOfType<String>(json, r'capturedAt')!,
        source_: mapValueOfType<String>(json, r'source')!,
        repository: mapValueOfType<String>(json, r'repository')!,
        target: mapValueOfType<String>(json, r'target')!,
        coverage: BackupManifestItem.listFromJson(json[r'coverage']),
        coverageDigest: mapValueOfType<String>(json, r'coverageDigest')!,
        include: json[r'include'] is Iterable
            ? (json[r'include'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        planKey: mapValueOfType<String>(json, r'planKey')!,
        app: BackupAppComposition.fromJson(json[r'app']),
        appRestore: BackupAppRestore.fromJson(json[r'appRestore']),
      );
    }
    return null;
  }

  static List<RestorePreviewView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <RestorePreviewView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = RestorePreviewView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, RestorePreviewView> mapFromJson(dynamic json) {
    final map = <String, RestorePreviewView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = RestorePreviewView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of RestorePreviewView-objects as value to a dart map
  static Map<String, List<RestorePreviewView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<RestorePreviewView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = RestorePreviewView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'taskUid',
    'taskName',
    'pointUid',
    'snapshotId',
    'capturedAt',
    'source',
    'repository',
    'target',
    'coverage',
    'coverageDigest',
    'planKey',
  };
}
