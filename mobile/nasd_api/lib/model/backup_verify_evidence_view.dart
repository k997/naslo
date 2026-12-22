//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class BackupVerifyEvidenceView {
  /// Returns a new [BackupVerifyEvidenceView] instance.
  BackupVerifyEvidenceView({
    required this.uid,
    required this.pointUid,
    required this.level,
    required this.outcome,
    required this.anchorDigest,
    required this.evidence,
    required this.createdAt,
  });

  String uid;

  String pointUid;

  String level;

  String outcome;

  String anchorDigest;

  /// 证据文档逐字(canonical 单行 JSON)
  String evidence;

  String createdAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is BackupVerifyEvidenceView &&
    other.uid == uid &&
    other.pointUid == pointUid &&
    other.level == level &&
    other.outcome == outcome &&
    other.anchorDigest == anchorDigest &&
    other.evidence == evidence &&
    other.createdAt == createdAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (pointUid.hashCode) +
    (level.hashCode) +
    (outcome.hashCode) +
    (anchorDigest.hashCode) +
    (evidence.hashCode) +
    (createdAt.hashCode);

  @override
  String toString() => 'BackupVerifyEvidenceView[uid=$uid, pointUid=$pointUid, level=$level, outcome=$outcome, anchorDigest=$anchorDigest, evidence=$evidence, createdAt=$createdAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'pointUid'] = this.pointUid;
      json[r'level'] = this.level;
      json[r'outcome'] = this.outcome;
      json[r'anchorDigest'] = this.anchorDigest;
      json[r'evidence'] = this.evidence;
      json[r'createdAt'] = this.createdAt;
    return json;
  }

  /// Returns a new [BackupVerifyEvidenceView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static BackupVerifyEvidenceView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "BackupVerifyEvidenceView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "BackupVerifyEvidenceView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'pointUid'), 'Required key "BackupVerifyEvidenceView[pointUid]" is missing from JSON.');
        assert(json[r'pointUid'] != null, 'Required key "BackupVerifyEvidenceView[pointUid]" has a null value in JSON.');
        assert(json.containsKey(r'level'), 'Required key "BackupVerifyEvidenceView[level]" is missing from JSON.');
        assert(json[r'level'] != null, 'Required key "BackupVerifyEvidenceView[level]" has a null value in JSON.');
        assert(json.containsKey(r'outcome'), 'Required key "BackupVerifyEvidenceView[outcome]" is missing from JSON.');
        assert(json[r'outcome'] != null, 'Required key "BackupVerifyEvidenceView[outcome]" has a null value in JSON.');
        assert(json.containsKey(r'anchorDigest'), 'Required key "BackupVerifyEvidenceView[anchorDigest]" is missing from JSON.');
        assert(json[r'anchorDigest'] != null, 'Required key "BackupVerifyEvidenceView[anchorDigest]" has a null value in JSON.');
        assert(json.containsKey(r'evidence'), 'Required key "BackupVerifyEvidenceView[evidence]" is missing from JSON.');
        assert(json[r'evidence'] != null, 'Required key "BackupVerifyEvidenceView[evidence]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "BackupVerifyEvidenceView[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "BackupVerifyEvidenceView[createdAt]" has a null value in JSON.');
        return true;
      }());

      return BackupVerifyEvidenceView(
        uid: mapValueOfType<String>(json, r'uid')!,
        pointUid: mapValueOfType<String>(json, r'pointUid')!,
        level: mapValueOfType<String>(json, r'level')!,
        outcome: mapValueOfType<String>(json, r'outcome')!,
        anchorDigest: mapValueOfType<String>(json, r'anchorDigest')!,
        evidence: mapValueOfType<String>(json, r'evidence')!,
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
      );
    }
    return null;
  }

  static List<BackupVerifyEvidenceView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <BackupVerifyEvidenceView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = BackupVerifyEvidenceView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, BackupVerifyEvidenceView> mapFromJson(dynamic json) {
    final map = <String, BackupVerifyEvidenceView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = BackupVerifyEvidenceView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of BackupVerifyEvidenceView-objects as value to a dart map
  static Map<String, List<BackupVerifyEvidenceView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<BackupVerifyEvidenceView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = BackupVerifyEvidenceView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'pointUid',
    'level',
    'outcome',
    'anchorDigest',
    'evidence',
    'createdAt',
  };
}
