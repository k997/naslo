//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class PasskeyEnableRequest {
  /// Returns a new [PasskeyEnableRequest] instance.
  PasskeyEnableRequest({
    required this.label,
    required this.credential,
  });

  String label;

  /// 浏览器 credentials.create() 的逐字 JSON
  Object credential;

  @override
  bool operator ==(Object other) => identical(this, other) || other is PasskeyEnableRequest &&
    other.label == label &&
    other.credential == credential;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (label.hashCode) +
    (credential.hashCode);

  @override
  String toString() => 'PasskeyEnableRequest[label=$label, credential=$credential]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'label'] = this.label;
      json[r'credential'] = this.credential;
    return json;
  }

  /// Returns a new [PasskeyEnableRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static PasskeyEnableRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'label'), 'Required key "PasskeyEnableRequest[label]" is missing from JSON.');
        assert(json[r'label'] != null, 'Required key "PasskeyEnableRequest[label]" has a null value in JSON.');
        assert(json.containsKey(r'credential'), 'Required key "PasskeyEnableRequest[credential]" is missing from JSON.');
        assert(json[r'credential'] != null, 'Required key "PasskeyEnableRequest[credential]" has a null value in JSON.');
        return true;
      }());

      return PasskeyEnableRequest(
        label: mapValueOfType<String>(json, r'label')!,
        credential: mapValueOfType<Object>(json, r'credential')!,
      );
    }
    return null;
  }

  static List<PasskeyEnableRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <PasskeyEnableRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = PasskeyEnableRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, PasskeyEnableRequest> mapFromJson(dynamic json) {
    final map = <String, PasskeyEnableRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = PasskeyEnableRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of PasskeyEnableRequest-objects as value to a dart map
  static Map<String, List<PasskeyEnableRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<PasskeyEnableRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = PasskeyEnableRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'label',
    'credential',
  };
}
