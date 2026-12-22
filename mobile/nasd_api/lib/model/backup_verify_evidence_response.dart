//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class BackupVerifyEvidenceResponse {
  /// Returns a new [BackupVerifyEvidenceResponse] instance.
  BackupVerifyEvidenceResponse({
    required this.pointUid,
    required this.level,
    this.evidence,
  });

  String pointUid;

  String level;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  BackupVerifyEvidenceView? evidence;

  @override
  bool operator ==(Object other) => identical(this, other) || other is BackupVerifyEvidenceResponse &&
    other.pointUid == pointUid &&
    other.level == level &&
    other.evidence == evidence;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (pointUid.hashCode) +
    (level.hashCode) +
    (evidence == null ? 0 : evidence!.hashCode);

  @override
  String toString() => 'BackupVerifyEvidenceResponse[pointUid=$pointUid, level=$level, evidence=$evidence]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'pointUid'] = this.pointUid;
      json[r'level'] = this.level;
    if (this.evidence != null) {
      json[r'evidence'] = this.evidence;
    } else {
      json[r'evidence'] = null;
    }
    return json;
  }

  /// Returns a new [BackupVerifyEvidenceResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static BackupVerifyEvidenceResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'pointUid'), 'Required key "BackupVerifyEvidenceResponse[pointUid]" is missing from JSON.');
        assert(json[r'pointUid'] != null, 'Required key "BackupVerifyEvidenceResponse[pointUid]" has a null value in JSON.');
        assert(json.containsKey(r'level'), 'Required key "BackupVerifyEvidenceResponse[level]" is missing from JSON.');
        assert(json[r'level'] != null, 'Required key "BackupVerifyEvidenceResponse[level]" has a null value in JSON.');
        return true;
      }());

      return BackupVerifyEvidenceResponse(
        pointUid: mapValueOfType<String>(json, r'pointUid')!,
        level: mapValueOfType<String>(json, r'level')!,
        evidence: BackupVerifyEvidenceView.fromJson(json[r'evidence']),
      );
    }
    return null;
  }

  static List<BackupVerifyEvidenceResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <BackupVerifyEvidenceResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = BackupVerifyEvidenceResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, BackupVerifyEvidenceResponse> mapFromJson(dynamic json) {
    final map = <String, BackupVerifyEvidenceResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = BackupVerifyEvidenceResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of BackupVerifyEvidenceResponse-objects as value to a dart map
  static Map<String, List<BackupVerifyEvidenceResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<BackupVerifyEvidenceResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = BackupVerifyEvidenceResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'pointUid',
    'level',
  };
}
