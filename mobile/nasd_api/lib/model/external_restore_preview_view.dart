//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class ExternalRestorePreviewView {
  /// Returns a new [ExternalRestorePreviewView] instance.
  ExternalRestorePreviewView({
    required this.repoUid,
    required this.snapshotId,
    this.snapshotTime,
    required this.target,
    required this.targetRootId,
    required this.targetRel,
    this.coverage = const [],
    required this.coverageDigest,
    this.occupied = const [],
    required this.scopeDigest,
    required this.planKey,
  });

  String repoUid;

  String snapshotId;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? snapshotTime;

  String target;

  String targetRootId;

  String targetRel;

  List<BackupManifestItem> coverage;

  String coverageDigest;

  List<SnapshotScopeItem> occupied;

  String scopeDigest;

  String planKey;

  @override
  bool operator ==(Object other) => identical(this, other) || other is ExternalRestorePreviewView &&
    other.repoUid == repoUid &&
    other.snapshotId == snapshotId &&
    other.snapshotTime == snapshotTime &&
    other.target == target &&
    other.targetRootId == targetRootId &&
    other.targetRel == targetRel &&
    _deepEquality.equals(other.coverage, coverage) &&
    other.coverageDigest == coverageDigest &&
    _deepEquality.equals(other.occupied, occupied) &&
    other.scopeDigest == scopeDigest &&
    other.planKey == planKey;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (repoUid.hashCode) +
    (snapshotId.hashCode) +
    (snapshotTime == null ? 0 : snapshotTime!.hashCode) +
    (target.hashCode) +
    (targetRootId.hashCode) +
    (targetRel.hashCode) +
    (coverage.hashCode) +
    (coverageDigest.hashCode) +
    (occupied.hashCode) +
    (scopeDigest.hashCode) +
    (planKey.hashCode);

  @override
  String toString() => 'ExternalRestorePreviewView[repoUid=$repoUid, snapshotId=$snapshotId, snapshotTime=$snapshotTime, target=$target, targetRootId=$targetRootId, targetRel=$targetRel, coverage=$coverage, coverageDigest=$coverageDigest, occupied=$occupied, scopeDigest=$scopeDigest, planKey=$planKey]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'repoUid'] = this.repoUid;
      json[r'snapshotId'] = this.snapshotId;
    if (this.snapshotTime != null) {
      json[r'snapshotTime'] = this.snapshotTime;
    } else {
      json[r'snapshotTime'] = null;
    }
      json[r'target'] = this.target;
      json[r'targetRootId'] = this.targetRootId;
      json[r'targetRel'] = this.targetRel;
      json[r'coverage'] = this.coverage;
      json[r'coverageDigest'] = this.coverageDigest;
      json[r'occupied'] = this.occupied;
      json[r'scopeDigest'] = this.scopeDigest;
      json[r'planKey'] = this.planKey;
    return json;
  }

  /// Returns a new [ExternalRestorePreviewView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static ExternalRestorePreviewView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'repoUid'), 'Required key "ExternalRestorePreviewView[repoUid]" is missing from JSON.');
        assert(json[r'repoUid'] != null, 'Required key "ExternalRestorePreviewView[repoUid]" has a null value in JSON.');
        assert(json.containsKey(r'snapshotId'), 'Required key "ExternalRestorePreviewView[snapshotId]" is missing from JSON.');
        assert(json[r'snapshotId'] != null, 'Required key "ExternalRestorePreviewView[snapshotId]" has a null value in JSON.');
        assert(json.containsKey(r'target'), 'Required key "ExternalRestorePreviewView[target]" is missing from JSON.');
        assert(json[r'target'] != null, 'Required key "ExternalRestorePreviewView[target]" has a null value in JSON.');
        assert(json.containsKey(r'targetRootId'), 'Required key "ExternalRestorePreviewView[targetRootId]" is missing from JSON.');
        assert(json[r'targetRootId'] != null, 'Required key "ExternalRestorePreviewView[targetRootId]" has a null value in JSON.');
        assert(json.containsKey(r'targetRel'), 'Required key "ExternalRestorePreviewView[targetRel]" is missing from JSON.');
        assert(json[r'targetRel'] != null, 'Required key "ExternalRestorePreviewView[targetRel]" has a null value in JSON.');
        assert(json.containsKey(r'coverage'), 'Required key "ExternalRestorePreviewView[coverage]" is missing from JSON.');
        assert(json[r'coverage'] != null, 'Required key "ExternalRestorePreviewView[coverage]" has a null value in JSON.');
        assert(json.containsKey(r'coverageDigest'), 'Required key "ExternalRestorePreviewView[coverageDigest]" is missing from JSON.');
        assert(json[r'coverageDigest'] != null, 'Required key "ExternalRestorePreviewView[coverageDigest]" has a null value in JSON.');
        assert(json.containsKey(r'occupied'), 'Required key "ExternalRestorePreviewView[occupied]" is missing from JSON.');
        assert(json[r'occupied'] != null, 'Required key "ExternalRestorePreviewView[occupied]" has a null value in JSON.');
        assert(json.containsKey(r'scopeDigest'), 'Required key "ExternalRestorePreviewView[scopeDigest]" is missing from JSON.');
        assert(json[r'scopeDigest'] != null, 'Required key "ExternalRestorePreviewView[scopeDigest]" has a null value in JSON.');
        assert(json.containsKey(r'planKey'), 'Required key "ExternalRestorePreviewView[planKey]" is missing from JSON.');
        assert(json[r'planKey'] != null, 'Required key "ExternalRestorePreviewView[planKey]" has a null value in JSON.');
        return true;
      }());

      return ExternalRestorePreviewView(
        repoUid: mapValueOfType<String>(json, r'repoUid')!,
        snapshotId: mapValueOfType<String>(json, r'snapshotId')!,
        snapshotTime: mapValueOfType<String>(json, r'snapshotTime'),
        target: mapValueOfType<String>(json, r'target')!,
        targetRootId: mapValueOfType<String>(json, r'targetRootId')!,
        targetRel: mapValueOfType<String>(json, r'targetRel')!,
        coverage: BackupManifestItem.listFromJson(json[r'coverage']),
        coverageDigest: mapValueOfType<String>(json, r'coverageDigest')!,
        occupied: SnapshotScopeItem.listFromJson(json[r'occupied']),
        scopeDigest: mapValueOfType<String>(json, r'scopeDigest')!,
        planKey: mapValueOfType<String>(json, r'planKey')!,
      );
    }
    return null;
  }

  static List<ExternalRestorePreviewView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <ExternalRestorePreviewView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = ExternalRestorePreviewView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, ExternalRestorePreviewView> mapFromJson(dynamic json) {
    final map = <String, ExternalRestorePreviewView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = ExternalRestorePreviewView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of ExternalRestorePreviewView-objects as value to a dart map
  static Map<String, List<ExternalRestorePreviewView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<ExternalRestorePreviewView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = ExternalRestorePreviewView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'repoUid',
    'snapshotId',
    'target',
    'targetRootId',
    'targetRel',
    'coverage',
    'coverageDigest',
    'occupied',
    'scopeDigest',
    'planKey',
  };
}
