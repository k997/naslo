//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SyncAuthorizeDeletionResult {
  /// Returns a new [SyncAuthorizeDeletionResult] instance.
  SyncAuthorizeDeletionResult({
    required this.jobUid,
    required this.authorizedAt,
    required this.alreadyAuthorized,
  });

  String jobUid;

  String authorizedAt;

  /// true = 幂等重放原授权戳
  bool alreadyAuthorized;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SyncAuthorizeDeletionResult &&
    other.jobUid == jobUid &&
    other.authorizedAt == authorizedAt &&
    other.alreadyAuthorized == alreadyAuthorized;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (jobUid.hashCode) +
    (authorizedAt.hashCode) +
    (alreadyAuthorized.hashCode);

  @override
  String toString() => 'SyncAuthorizeDeletionResult[jobUid=$jobUid, authorizedAt=$authorizedAt, alreadyAuthorized=$alreadyAuthorized]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'jobUid'] = this.jobUid;
      json[r'authorizedAt'] = this.authorizedAt;
      json[r'alreadyAuthorized'] = this.alreadyAuthorized;
    return json;
  }

  /// Returns a new [SyncAuthorizeDeletionResult] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SyncAuthorizeDeletionResult? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'jobUid'), 'Required key "SyncAuthorizeDeletionResult[jobUid]" is missing from JSON.');
        assert(json[r'jobUid'] != null, 'Required key "SyncAuthorizeDeletionResult[jobUid]" has a null value in JSON.');
        assert(json.containsKey(r'authorizedAt'), 'Required key "SyncAuthorizeDeletionResult[authorizedAt]" is missing from JSON.');
        assert(json[r'authorizedAt'] != null, 'Required key "SyncAuthorizeDeletionResult[authorizedAt]" has a null value in JSON.');
        assert(json.containsKey(r'alreadyAuthorized'), 'Required key "SyncAuthorizeDeletionResult[alreadyAuthorized]" is missing from JSON.');
        assert(json[r'alreadyAuthorized'] != null, 'Required key "SyncAuthorizeDeletionResult[alreadyAuthorized]" has a null value in JSON.');
        return true;
      }());

      return SyncAuthorizeDeletionResult(
        jobUid: mapValueOfType<String>(json, r'jobUid')!,
        authorizedAt: mapValueOfType<String>(json, r'authorizedAt')!,
        alreadyAuthorized: mapValueOfType<bool>(json, r'alreadyAuthorized')!,
      );
    }
    return null;
  }

  static List<SyncAuthorizeDeletionResult> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncAuthorizeDeletionResult>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncAuthorizeDeletionResult.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SyncAuthorizeDeletionResult> mapFromJson(dynamic json) {
    final map = <String, SyncAuthorizeDeletionResult>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SyncAuthorizeDeletionResult.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SyncAuthorizeDeletionResult-objects as value to a dart map
  static Map<String, List<SyncAuthorizeDeletionResult>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SyncAuthorizeDeletionResult>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SyncAuthorizeDeletionResult.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'jobUid',
    'authorizedAt',
    'alreadyAuthorized',
  };
}
