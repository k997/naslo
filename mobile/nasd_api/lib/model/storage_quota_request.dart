//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StorageQuotaRequest {
  /// Returns a new [StorageQuotaRequest] instance.
  StorageQuotaRequest({
    required this.layer,
    required this.subjectUid,
    this.scopeUid,
    required this.limitBytes,
    required this.expectedVersion,
  });

  String layer;

  String subjectUid;

  /// Shared Folder 层留空(域从目录行派生);User 层必填
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? scopeUid;

  int limitBytes;

  /// CAS;0 创建
  int expectedVersion;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StorageQuotaRequest &&
    other.layer == layer &&
    other.subjectUid == subjectUid &&
    other.scopeUid == scopeUid &&
    other.limitBytes == limitBytes &&
    other.expectedVersion == expectedVersion;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (layer.hashCode) +
    (subjectUid.hashCode) +
    (scopeUid == null ? 0 : scopeUid!.hashCode) +
    (limitBytes.hashCode) +
    (expectedVersion.hashCode);

  @override
  String toString() => 'StorageQuotaRequest[layer=$layer, subjectUid=$subjectUid, scopeUid=$scopeUid, limitBytes=$limitBytes, expectedVersion=$expectedVersion]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'layer'] = this.layer;
      json[r'subjectUid'] = this.subjectUid;
    if (this.scopeUid != null) {
      json[r'scopeUid'] = this.scopeUid;
    } else {
      json[r'scopeUid'] = null;
    }
      json[r'limitBytes'] = this.limitBytes;
      json[r'expectedVersion'] = this.expectedVersion;
    return json;
  }

  /// Returns a new [StorageQuotaRequest] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StorageQuotaRequest? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'layer'), 'Required key "StorageQuotaRequest[layer]" is missing from JSON.');
        assert(json[r'layer'] != null, 'Required key "StorageQuotaRequest[layer]" has a null value in JSON.');
        assert(json.containsKey(r'subjectUid'), 'Required key "StorageQuotaRequest[subjectUid]" is missing from JSON.');
        assert(json[r'subjectUid'] != null, 'Required key "StorageQuotaRequest[subjectUid]" has a null value in JSON.');
        assert(json.containsKey(r'limitBytes'), 'Required key "StorageQuotaRequest[limitBytes]" is missing from JSON.');
        assert(json[r'limitBytes'] != null, 'Required key "StorageQuotaRequest[limitBytes]" has a null value in JSON.');
        assert(json.containsKey(r'expectedVersion'), 'Required key "StorageQuotaRequest[expectedVersion]" is missing from JSON.');
        assert(json[r'expectedVersion'] != null, 'Required key "StorageQuotaRequest[expectedVersion]" has a null value in JSON.');
        return true;
      }());

      return StorageQuotaRequest(
        layer: mapValueOfType<String>(json, r'layer')!,
        subjectUid: mapValueOfType<String>(json, r'subjectUid')!,
        scopeUid: mapValueOfType<String>(json, r'scopeUid'),
        limitBytes: mapValueOfType<int>(json, r'limitBytes')!,
        expectedVersion: mapValueOfType<int>(json, r'expectedVersion')!,
      );
    }
    return null;
  }

  static List<StorageQuotaRequest> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StorageQuotaRequest>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StorageQuotaRequest.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StorageQuotaRequest> mapFromJson(dynamic json) {
    final map = <String, StorageQuotaRequest>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StorageQuotaRequest.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StorageQuotaRequest-objects as value to a dart map
  static Map<String, List<StorageQuotaRequest>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StorageQuotaRequest>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StorageQuotaRequest.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'layer',
    'subjectUid',
    'limitBytes',
    'expectedVersion',
  };
}
