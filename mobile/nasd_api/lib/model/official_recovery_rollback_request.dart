//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class OfficialRecoveryRollbackRequest {
  /// Returns a new [OfficialRecoveryRollbackRequest] instance.
  OfficialRecoveryRollbackRequest({
    required this.confirmRollback,
  });

  /// 显式回退确认(放弃本次升级尝试并还原已证备份声明);false/缺席由域层 typed 428 逐字拒绝
  bool confirmRollback;

  @override
  bool operator ==(Object other) => identical(this, other) || other is OfficialRecoveryRollbackRequest &&
    other.confirmRollback == confirmRollback;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (confirmRollback.hashCode);

  @override
  String toString() => 'OfficialRecoveryRollbackRequest[confirmRollback=$confirmRollback]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'confirmRollback'] = this.confirmRollback;
    return json;
  }

  /// Returns a new [OfficialRecoveryRollbackRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static OfficialRecoveryRollbackRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'confirmRollback'), 'Required key "OfficialRecoveryRollbackRequest[confirmRollback]" is missing from JSON.');
        assert(json[r'confirmRollback'] != null, 'Required key "OfficialRecoveryRollbackRequest[confirmRollback]" has a null value in JSON.');
        return true;
      }());

      return OfficialRecoveryRollbackRequest(
        confirmRollback: mapValueOfType<bool>(json, r'confirmRollback')!,
      );
    }
    return null;
  }

  static List<OfficialRecoveryRollbackRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <OfficialRecoveryRollbackRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = OfficialRecoveryRollbackRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, OfficialRecoveryRollbackRequest> mapFromJson(dynamic json) {
    final map = <String, OfficialRecoveryRollbackRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = OfficialRecoveryRollbackRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of OfficialRecoveryRollbackRequest-objects as value to a dart map
  static Map<String, List<OfficialRecoveryRollbackRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<OfficialRecoveryRollbackRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = OfficialRecoveryRollbackRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'confirmRollback',
  };
}
