//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageRedundantMemberSpec {
  /// Returns a new [StorageRedundantMemberSpec] instance.
  StorageRedundantMemberSpec({
    required this.deviceMajorMinor,
    required this.deviceRef,
    this.expectedWwn,
    this.expectedSerial,
    this.expectedSizeBytes,
  });

  /// 方案时刻的 boot 期内核身份(执行面逐成员重核)
  String deviceMajorMinor;

  /// 稳定设备引用(/dev/disk/by-id/...;效应按它执行)
  String deviceRef;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? expectedWwn;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? expectedSerial;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? expectedSizeBytes;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageRedundantMemberSpec &&
    other.deviceMajorMinor == deviceMajorMinor &&
    other.deviceRef == deviceRef &&
    other.expectedWwn == expectedWwn &&
    other.expectedSerial == expectedSerial &&
    other.expectedSizeBytes == expectedSizeBytes;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (deviceMajorMinor.hashCode) +
    (deviceRef.hashCode) +
    (expectedWwn == null ? 0 : expectedWwn!.hashCode) +
    (expectedSerial == null ? 0 : expectedSerial!.hashCode) +
    (expectedSizeBytes == null ? 0 : expectedSizeBytes!.hashCode);

  @override
  String toString() => 'StorageRedundantMemberSpec[deviceMajorMinor=$deviceMajorMinor, deviceRef=$deviceRef, expectedWwn=$expectedWwn, expectedSerial=$expectedSerial, expectedSizeBytes=$expectedSizeBytes]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'deviceMajorMinor'] = this.deviceMajorMinor;
      json[r'deviceRef'] = this.deviceRef;
    if (this.expectedWwn != null) {
      json[r'expectedWwn'] = this.expectedWwn;
    } else {
      json[r'expectedWwn'] = null;
    }
    if (this.expectedSerial != null) {
      json[r'expectedSerial'] = this.expectedSerial;
    } else {
      json[r'expectedSerial'] = null;
    }
    if (this.expectedSizeBytes != null) {
      json[r'expectedSizeBytes'] = this.expectedSizeBytes;
    } else {
      json[r'expectedSizeBytes'] = null;
    }
    return json;
  }

  /// Returns a new [StorageRedundantMemberSpec] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageRedundantMemberSpec? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'deviceMajorMinor'), 'Required key "StorageRedundantMemberSpec[deviceMajorMinor]" is missing from JSON.');
        assert(json[r'deviceMajorMinor'] != null, 'Required key "StorageRedundantMemberSpec[deviceMajorMinor]" has a null value in JSON.');
        assert(json.containsKey(r'deviceRef'), 'Required key "StorageRedundantMemberSpec[deviceRef]" is missing from JSON.');
        assert(json[r'deviceRef'] != null, 'Required key "StorageRedundantMemberSpec[deviceRef]" has a null value in JSON.');
        return true;
      }());

      return StorageRedundantMemberSpec(
        deviceMajorMinor: mapValueOfType<String>(json, r'deviceMajorMinor')!,
        deviceRef: mapValueOfType<String>(json, r'deviceRef')!,
        expectedWwn: mapValueOfType<String>(json, r'expectedWwn'),
        expectedSerial: mapValueOfType<String>(json, r'expectedSerial'),
        expectedSizeBytes: mapValueOfType<int>(json, r'expectedSizeBytes'),
      );
    }
    return null;
  }

  static List<StorageRedundantMemberSpec> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageRedundantMemberSpec>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageRedundantMemberSpec.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageRedundantMemberSpec> mapFromJson(dynamic json) {
    final map = <String, StorageRedundantMemberSpec>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageRedundantMemberSpec.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageRedundantMemberSpec-objects as value to a dart map
  static Map<String, List<StorageRedundantMemberSpec>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageRedundantMemberSpec>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageRedundantMemberSpec.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'deviceMajorMinor',
    'deviceRef',
  };
}
