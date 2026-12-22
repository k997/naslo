//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingBindingCreate {
  /// Returns a new [SharingBindingCreate] instance.
  SharingBindingCreate({
    required this.protocol,
    required this.shareName,
    required this.accessSemantics,
    this.config,
  });

  String protocol;

  String shareName;

  String accessSemantics;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? config;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingBindingCreate &&
    other.protocol == protocol &&
    other.shareName == shareName &&
    other.accessSemantics == accessSemantics &&
    other.config == config;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (protocol.hashCode) +
    (shareName.hashCode) +
    (accessSemantics.hashCode) +
    (config == null ? 0 : config!.hashCode);

  @override
  String toString() => 'SharingBindingCreate[protocol=$protocol, shareName=$shareName, accessSemantics=$accessSemantics, config=$config]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'protocol'] = this.protocol;
      json[r'shareName'] = this.shareName;
      json[r'accessSemantics'] = this.accessSemantics;
    if (this.config != null) {
      json[r'config'] = this.config;
    } else {
      json[r'config'] = null;
    }
    return json;
  }

  /// Returns a new [SharingBindingCreate] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingBindingCreate? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'protocol'), 'Required key "SharingBindingCreate[protocol]" is missing from JSON.');
        assert(json[r'protocol'] != null, 'Required key "SharingBindingCreate[protocol]" has a null value in JSON.');
        assert(json.containsKey(r'shareName'), 'Required key "SharingBindingCreate[shareName]" is missing from JSON.');
        assert(json[r'shareName'] != null, 'Required key "SharingBindingCreate[shareName]" has a null value in JSON.');
        assert(json.containsKey(r'accessSemantics'), 'Required key "SharingBindingCreate[accessSemantics]" is missing from JSON.');
        assert(json[r'accessSemantics'] != null, 'Required key "SharingBindingCreate[accessSemantics]" has a null value in JSON.');
        return true;
      }());

      return SharingBindingCreate(
        protocol: mapValueOfType<String>(json, r'protocol')!,
        shareName: mapValueOfType<String>(json, r'shareName')!,
        accessSemantics: mapValueOfType<String>(json, r'accessSemantics')!,
        config: mapValueOfType<String>(json, r'config'),
      );
    }
    return null;
  }

  static List<SharingBindingCreate> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingBindingCreate>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingBindingCreate.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingBindingCreate> mapFromJson(dynamic json) {
    final map = <String, SharingBindingCreate>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingBindingCreate.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingBindingCreate-objects as value to a dart map
  static Map<String, List<SharingBindingCreate>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingBindingCreate>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingBindingCreate.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'protocol',
    'shareName',
    'accessSemantics',
  };
}
