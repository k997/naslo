//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SnapshotRestorePreviewView {
  /// Returns a new [SnapshotRestorePreviewView] instance.
  SnapshotRestorePreviewView({
    required this.spaceUid,
    required this.snapshotName,
    this.snapshotCreatedAt,
    required this.target,
    required this.overwrite,
    this.coverage = const [],
    required this.coverageDigest,
    this.occupied = const [],
    required this.scopeDigest,
    required this.planKey,
  });

  String spaceUid;

  String snapshotName;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? snapshotCreatedAt;

  String target;

  bool overwrite;

  List<SnapshotNodeView> coverage;

  String coverageDigest;

  List<SnapshotScopeItem> occupied;

  String scopeDigest;

  String planKey;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SnapshotRestorePreviewView &&
    other.spaceUid == spaceUid &&
    other.snapshotName == snapshotName &&
    other.snapshotCreatedAt == snapshotCreatedAt &&
    other.target == target &&
    other.overwrite == overwrite &&
    _deepEquality.equals(other.coverage, coverage) &&
    other.coverageDigest == coverageDigest &&
    _deepEquality.equals(other.occupied, occupied) &&
    other.scopeDigest == scopeDigest &&
    other.planKey == planKey;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (spaceUid.hashCode) +
    (snapshotName.hashCode) +
    (snapshotCreatedAt == null ? 0 : snapshotCreatedAt!.hashCode) +
    (target.hashCode) +
    (overwrite.hashCode) +
    (coverage.hashCode) +
    (coverageDigest.hashCode) +
    (occupied.hashCode) +
    (scopeDigest.hashCode) +
    (planKey.hashCode);

  @override
  String toString() => 'SnapshotRestorePreviewView[spaceUid=$spaceUid, snapshotName=$snapshotName, snapshotCreatedAt=$snapshotCreatedAt, target=$target, overwrite=$overwrite, coverage=$coverage, coverageDigest=$coverageDigest, occupied=$occupied, scopeDigest=$scopeDigest, planKey=$planKey]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'spaceUid'] = this.spaceUid;
      json[r'snapshotName'] = this.snapshotName;
    if (this.snapshotCreatedAt != null) {
      json[r'snapshotCreatedAt'] = this.snapshotCreatedAt;
    } else {
      json[r'snapshotCreatedAt'] = null;
    }
      json[r'target'] = this.target;
      json[r'overwrite'] = this.overwrite;
      json[r'coverage'] = this.coverage;
      json[r'coverageDigest'] = this.coverageDigest;
      json[r'occupied'] = this.occupied;
      json[r'scopeDigest'] = this.scopeDigest;
      json[r'planKey'] = this.planKey;
    return json;
  }

  /// Returns a new [SnapshotRestorePreviewView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SnapshotRestorePreviewView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'spaceUid'), 'Required key "SnapshotRestorePreviewView[spaceUid]" is missing from JSON.');
        assert(json[r'spaceUid'] != null, 'Required key "SnapshotRestorePreviewView[spaceUid]" has a null value in JSON.');
        assert(json.containsKey(r'snapshotName'), 'Required key "SnapshotRestorePreviewView[snapshotName]" is missing from JSON.');
        assert(json[r'snapshotName'] != null, 'Required key "SnapshotRestorePreviewView[snapshotName]" has a null value in JSON.');
        assert(json.containsKey(r'target'), 'Required key "SnapshotRestorePreviewView[target]" is missing from JSON.');
        assert(json[r'target'] != null, 'Required key "SnapshotRestorePreviewView[target]" has a null value in JSON.');
        assert(json.containsKey(r'overwrite'), 'Required key "SnapshotRestorePreviewView[overwrite]" is missing from JSON.');
        assert(json[r'overwrite'] != null, 'Required key "SnapshotRestorePreviewView[overwrite]" has a null value in JSON.');
        assert(json.containsKey(r'coverage'), 'Required key "SnapshotRestorePreviewView[coverage]" is missing from JSON.');
        assert(json[r'coverage'] != null, 'Required key "SnapshotRestorePreviewView[coverage]" has a null value in JSON.');
        assert(json.containsKey(r'coverageDigest'), 'Required key "SnapshotRestorePreviewView[coverageDigest]" is missing from JSON.');
        assert(json[r'coverageDigest'] != null, 'Required key "SnapshotRestorePreviewView[coverageDigest]" has a null value in JSON.');
        assert(json.containsKey(r'occupied'), 'Required key "SnapshotRestorePreviewView[occupied]" is missing from JSON.');
        assert(json[r'occupied'] != null, 'Required key "SnapshotRestorePreviewView[occupied]" has a null value in JSON.');
        assert(json.containsKey(r'scopeDigest'), 'Required key "SnapshotRestorePreviewView[scopeDigest]" is missing from JSON.');
        assert(json[r'scopeDigest'] != null, 'Required key "SnapshotRestorePreviewView[scopeDigest]" has a null value in JSON.');
        assert(json.containsKey(r'planKey'), 'Required key "SnapshotRestorePreviewView[planKey]" is missing from JSON.');
        assert(json[r'planKey'] != null, 'Required key "SnapshotRestorePreviewView[planKey]" has a null value in JSON.');
        return true;
      }());

      return SnapshotRestorePreviewView(
        spaceUid: mapValueOfType<String>(json, r'spaceUid')!,
        snapshotName: mapValueOfType<String>(json, r'snapshotName')!,
        snapshotCreatedAt: mapValueOfType<String>(json, r'snapshotCreatedAt'),
        target: mapValueOfType<String>(json, r'target')!,
        overwrite: mapValueOfType<bool>(json, r'overwrite')!,
        coverage: SnapshotNodeView.listFromJson(json[r'coverage']),
        coverageDigest: mapValueOfType<String>(json, r'coverageDigest')!,
        occupied: SnapshotScopeItem.listFromJson(json[r'occupied']),
        scopeDigest: mapValueOfType<String>(json, r'scopeDigest')!,
        planKey: mapValueOfType<String>(json, r'planKey')!,
      );
    }
    return null;
  }

  static List<SnapshotRestorePreviewView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SnapshotRestorePreviewView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SnapshotRestorePreviewView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SnapshotRestorePreviewView> mapFromJson(dynamic json) {
    final map = <String, SnapshotRestorePreviewView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SnapshotRestorePreviewView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SnapshotRestorePreviewView-objects as value to a dart map
  static Map<String, List<SnapshotRestorePreviewView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SnapshotRestorePreviewView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SnapshotRestorePreviewView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'spaceUid',
    'snapshotName',
    'target',
    'overwrite',
    'coverage',
    'coverageDigest',
    'occupied',
    'scopeDigest',
    'planKey',
  };
}
