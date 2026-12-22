//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SharingS3GatewayTLS {
  /// Returns a new [SharingS3GatewayTLS] instance.
  SharingS3GatewayTLS({
    this.certPath,
    this.keyPath,
  });

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? certPath;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? keyPath;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SharingS3GatewayTLS &&
    other.certPath == certPath &&
    other.keyPath == keyPath;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (certPath == null ? 0 : certPath!.hashCode) +
    (keyPath == null ? 0 : keyPath!.hashCode);

  @override
  String toString() => 'SharingS3GatewayTLS[certPath=$certPath, keyPath=$keyPath]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
    if (this.certPath != null) {
      json[r'certPath'] = this.certPath;
    } else {
      json[r'certPath'] = null;
    }
    if (this.keyPath != null) {
      json[r'keyPath'] = this.keyPath;
    } else {
      json[r'keyPath'] = null;
    }
    return json;
  }

  /// Returns a new [SharingS3GatewayTLS] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SharingS3GatewayTLS? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        return true;
      }());

      return SharingS3GatewayTLS(
        certPath: mapValueOfType<String>(json, r'certPath'),
        keyPath: mapValueOfType<String>(json, r'keyPath'),
      );
    }
    return null;
  }

  static List<SharingS3GatewayTLS> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SharingS3GatewayTLS>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SharingS3GatewayTLS.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SharingS3GatewayTLS> mapFromJson(dynamic json) {
    final map = <String, SharingS3GatewayTLS>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SharingS3GatewayTLS.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SharingS3GatewayTLS-objects as value to a dart map
  static Map<String, List<SharingS3GatewayTLS>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SharingS3GatewayTLS>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SharingS3GatewayTLS.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
  };
}
