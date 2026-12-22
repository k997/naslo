//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class OfficialRecoveryView {
  /// Returns a new [OfficialRecoveryView] instance.
  OfficialRecoveryView({
    required this.journalId,
    required this.phase,
    required this.settledOutcome,
    required this.recoveryEligibility,
    required this.fromGeneration,
    required this.toGeneration,
    required this.evidence,
    required this.updatedAt,
  });

  String journalId;

  /// 最后完成的升级相位(停机世界的事实)
  String phase;

  /// 结算词;回退成功后恒为 failed(被回退的升级整体失败)
  String settledOutcome;

  /// 恢复资格四态词;回退结算后恒为 none
  String recoveryEligibility;

  /// 被回退到的旧代际(升级的源版本)
  String fromGeneration;

  /// 被放弃的新代际(升级的目标版本)
  String toGeneration;

  /// journal 证据链(rollback observed + 备份目录指针;操作员离线核查的事实)
  String evidence;

  String updatedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is OfficialRecoveryView &&
    other.journalId == journalId &&
    other.phase == phase &&
    other.settledOutcome == settledOutcome &&
    other.recoveryEligibility == recoveryEligibility &&
    other.fromGeneration == fromGeneration &&
    other.toGeneration == toGeneration &&
    other.evidence == evidence &&
    other.updatedAt == updatedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (journalId.hashCode) +
    (phase.hashCode) +
    (settledOutcome.hashCode) +
    (recoveryEligibility.hashCode) +
    (fromGeneration.hashCode) +
    (toGeneration.hashCode) +
    (evidence.hashCode) +
    (updatedAt.hashCode);

  @override
  String toString() => 'OfficialRecoveryView[journalId=$journalId, phase=$phase, settledOutcome=$settledOutcome, recoveryEligibility=$recoveryEligibility, fromGeneration=$fromGeneration, toGeneration=$toGeneration, evidence=$evidence, updatedAt=$updatedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'journalId'] = this.journalId;
      json[r'phase'] = this.phase;
      json[r'settledOutcome'] = this.settledOutcome;
      json[r'recoveryEligibility'] = this.recoveryEligibility;
      json[r'fromGeneration'] = this.fromGeneration;
      json[r'toGeneration'] = this.toGeneration;
      json[r'evidence'] = this.evidence;
      json[r'updatedAt'] = this.updatedAt;
    return json;
  }

  /// Returns a new [OfficialRecoveryView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static OfficialRecoveryView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'journalId'), 'Required key "OfficialRecoveryView[journalId]" is missing from JSON.');
        assert(json[r'journalId'] != null, 'Required key "OfficialRecoveryView[journalId]" has a null value in JSON.');
        assert(json.containsKey(r'phase'), 'Required key "OfficialRecoveryView[phase]" is missing from JSON.');
        assert(json[r'phase'] != null, 'Required key "OfficialRecoveryView[phase]" has a null value in JSON.');
        assert(json.containsKey(r'settledOutcome'), 'Required key "OfficialRecoveryView[settledOutcome]" is missing from JSON.');
        assert(json[r'settledOutcome'] != null, 'Required key "OfficialRecoveryView[settledOutcome]" has a null value in JSON.');
        assert(json.containsKey(r'recoveryEligibility'), 'Required key "OfficialRecoveryView[recoveryEligibility]" is missing from JSON.');
        assert(json[r'recoveryEligibility'] != null, 'Required key "OfficialRecoveryView[recoveryEligibility]" has a null value in JSON.');
        assert(json.containsKey(r'fromGeneration'), 'Required key "OfficialRecoveryView[fromGeneration]" is missing from JSON.');
        assert(json[r'fromGeneration'] != null, 'Required key "OfficialRecoveryView[fromGeneration]" has a null value in JSON.');
        assert(json.containsKey(r'toGeneration'), 'Required key "OfficialRecoveryView[toGeneration]" is missing from JSON.');
        assert(json[r'toGeneration'] != null, 'Required key "OfficialRecoveryView[toGeneration]" has a null value in JSON.');
        assert(json.containsKey(r'evidence'), 'Required key "OfficialRecoveryView[evidence]" is missing from JSON.');
        assert(json[r'evidence'] != null, 'Required key "OfficialRecoveryView[evidence]" has a null value in JSON.');
        assert(json.containsKey(r'updatedAt'), 'Required key "OfficialRecoveryView[updatedAt]" is missing from JSON.');
        assert(json[r'updatedAt'] != null, 'Required key "OfficialRecoveryView[updatedAt]" has a null value in JSON.');
        return true;
      }());

      return OfficialRecoveryView(
        journalId: mapValueOfType<String>(json, r'journalId')!,
        phase: mapValueOfType<String>(json, r'phase')!,
        settledOutcome: mapValueOfType<String>(json, r'settledOutcome')!,
        recoveryEligibility: mapValueOfType<String>(json, r'recoveryEligibility')!,
        fromGeneration: mapValueOfType<String>(json, r'fromGeneration')!,
        toGeneration: mapValueOfType<String>(json, r'toGeneration')!,
        evidence: mapValueOfType<String>(json, r'evidence')!,
        updatedAt: mapValueOfType<String>(json, r'updatedAt')!,
      );
    }
    return null;
  }

  static List<OfficialRecoveryView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <OfficialRecoveryView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = OfficialRecoveryView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, OfficialRecoveryView> mapFromJson(dynamic json) {
    final map = <String, OfficialRecoveryView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = OfficialRecoveryView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of OfficialRecoveryView-objects as value to a dart map
  static Map<String, List<OfficialRecoveryView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<OfficialRecoveryView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = OfficialRecoveryView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'journalId',
    'phase',
    'settledOutcome',
    'recoveryEligibility',
    'fromGeneration',
    'toGeneration',
    'evidence',
    'updatedAt',
  };
}
