//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class TotpEnableResponse {
  /// Returns a new [TotpEnableResponse] instance.
  TotpEnableResponse({
    required this.enabled,
    required this.credentialEpoch,
  });

  bool enabled;

  int credentialEpoch;

  @override
  bool operator ==(Object other) => identical(this, other) || other is TotpEnableResponse &&
    other.enabled == enabled &&
    other.credentialEpoch == credentialEpoch;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (enabled.hashCode) +
    (credentialEpoch.hashCode);

  @override
  String toString() => 'TotpEnableResponse[enabled=$enabled, credentialEpoch=$credentialEpoch]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'enabled'] = this.enabled;
      json[r'credentialEpoch'] = this.credentialEpoch;
    return json;
  }

  /// Returns a new [TotpEnableResponse] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static TotpEnableResponse? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'enabled'), 'Required key "TotpEnableResponse[enabled]" is missing from JSON.');
        assert(json[r'enabled'] != null, 'Required key "TotpEnableResponse[enabled]" has a null value in JSON.');
        assert(json.containsKey(r'credentialEpoch'), 'Required key "TotpEnableResponse[credentialEpoch]" is missing from JSON.');
        assert(json[r'credentialEpoch'] != null, 'Required key "TotpEnableResponse[credentialEpoch]" has a null value in JSON.');
        return true;
      }());

      return TotpEnableResponse(
        enabled: mapValueOfType<bool>(json, r'enabled')!,
        credentialEpoch: mapValueOfType<int>(json, r'credentialEpoch')!,
      );
    }
    return null;
  }

  static List<TotpEnableResponse> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <TotpEnableResponse>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = TotpEnableResponse.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, TotpEnableResponse> mapFromJson(dynamic json) {
    final map = <String, TotpEnableResponse>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = TotpEnableResponse.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of TotpEnableResponse-objects as value to a dart map
  static Map<String, List<TotpEnableResponse>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<TotpEnableResponse>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = TotpEnableResponse.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'enabled',
    'credentialEpoch',
  };
}
