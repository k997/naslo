//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class BackupAppCredentialRef {
  /// Returns a new [BackupAppCredentialRef] instance.
  BackupAppCredentialRef({
    required this.purpose,
    required this.ref,
  });

  String purpose;

  String ref;

  @override
  bool operator ==(Object other) => identical(this, other) || other is BackupAppCredentialRef &&
    other.purpose == purpose &&
    other.ref == ref;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (purpose.hashCode) +
    (ref.hashCode);

  @override
  String toString() => 'BackupAppCredentialRef[purpose=$purpose, ref=$ref]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'purpose'] = this.purpose;
      json[r'ref'] = this.ref;
    return json;
  }

  /// Returns a new [BackupAppCredentialRef] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static BackupAppCredentialRef? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'purpose'), 'Required key "BackupAppCredentialRef[purpose]" is missing from JSON.');
        assert(json[r'purpose'] != null, 'Required key "BackupAppCredentialRef[purpose]" has a null value in JSON.');
        assert(json.containsKey(r'ref'), 'Required key "BackupAppCredentialRef[ref]" is missing from JSON.');
        assert(json[r'ref'] != null, 'Required key "BackupAppCredentialRef[ref]" has a null value in JSON.');
        return true;
      }());

      return BackupAppCredentialRef(
        purpose: mapValueOfType<String>(json, r'purpose')!,
        ref: mapValueOfType<String>(json, r'ref')!,
      );
    }
    return null;
  }

  static List<BackupAppCredentialRef> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <BackupAppCredentialRef>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = BackupAppCredentialRef.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, BackupAppCredentialRef> mapFromJson(dynamic json) {
    final map = <String, BackupAppCredentialRef>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = BackupAppCredentialRef.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of BackupAppCredentialRef-objects as value to a dart map
  static Map<String, List<BackupAppCredentialRef>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<BackupAppCredentialRef>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = BackupAppCredentialRef.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'purpose',
    'ref',
  };
}
