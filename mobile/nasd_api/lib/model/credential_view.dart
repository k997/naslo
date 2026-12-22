//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class CredentialView {
  /// Returns a new [CredentialView] instance.
  CredentialView({
    required this.uid,
    required this.credentialEpoch,
    required this.established,
  });

  String uid;

  /// 凭据世代(改密后旧会话按世代门拒绝)
  int credentialEpoch;

  /// true = 首次建立
  bool established;

  @override
  bool operator ==(Object other) => identical(this, other) || other is CredentialView &&
    other.uid == uid &&
    other.credentialEpoch == credentialEpoch &&
    other.established == established;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (credentialEpoch.hashCode) +
    (established.hashCode);

  @override
  String toString() => 'CredentialView[uid=$uid, credentialEpoch=$credentialEpoch, established=$established]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'credentialEpoch'] = this.credentialEpoch;
      json[r'established'] = this.established;
    return json;
  }

  /// Returns a new [CredentialView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static CredentialView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "CredentialView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "CredentialView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'credentialEpoch'), 'Required key "CredentialView[credentialEpoch]" is missing from JSON.');
        assert(json[r'credentialEpoch'] != null, 'Required key "CredentialView[credentialEpoch]" has a null value in JSON.');
        assert(json.containsKey(r'established'), 'Required key "CredentialView[established]" is missing from JSON.');
        assert(json[r'established'] != null, 'Required key "CredentialView[established]" has a null value in JSON.');
        return true;
      }());

      return CredentialView(
        uid: mapValueOfType<String>(json, r'uid')!,
        credentialEpoch: mapValueOfType<int>(json, r'credentialEpoch')!,
        established: mapValueOfType<bool>(json, r'established')!,
      );
    }
    return null;
  }

  static List<CredentialView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <CredentialView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = CredentialView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, CredentialView> mapFromJson(dynamic json) {
    final map = <String, CredentialView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = CredentialView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of CredentialView-objects as value to a dart map
  static Map<String, List<CredentialView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<CredentialView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = CredentialView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'credentialEpoch',
    'established',
  };
}
