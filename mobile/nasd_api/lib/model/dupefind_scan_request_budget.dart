//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class DupefindScanRequestBudget {
  /// Returns a new [DupefindScanRequestBudget] instance.
  DupefindScanRequestBudget({
    this.maxFiles,
    this.maxHashBytes,
    this.deadlineMs,
  });

  /// 扫描文件数上限(缺省 500000
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? maxFiles;

  /// 哈希字节预算(缺省 64GiB
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? maxHashBytes;

  /// 扫描时限毫秒(缺省 900000
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  int? deadlineMs;

  @override
  bool operator ==(Object other) => identical(this, other) || other is DupefindScanRequestBudget &&
    other.maxFiles == maxFiles &&
    other.maxHashBytes == maxHashBytes &&
    other.deadlineMs == deadlineMs;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (maxFiles == null ? 0 : maxFiles!.hashCode) +
    (maxHashBytes == null ? 0 : maxHashBytes!.hashCode) +
    (deadlineMs == null ? 0 : deadlineMs!.hashCode);

  @override
  String toString() => 'DupefindScanRequestBudget[maxFiles=$maxFiles, maxHashBytes=$maxHashBytes, deadlineMs=$deadlineMs]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
    if (this.maxFiles != null) {
      json[r'maxFiles'] = this.maxFiles;
    } else {
      json[r'maxFiles'] = null;
    }
    if (this.maxHashBytes != null) {
      json[r'maxHashBytes'] = this.maxHashBytes;
    } else {
      json[r'maxHashBytes'] = null;
    }
    if (this.deadlineMs != null) {
      json[r'deadlineMs'] = this.deadlineMs;
    } else {
      json[r'deadlineMs'] = null;
    }
    return json;
  }

  /// Returns a new [DupefindScanRequestBudget] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static DupefindScanRequestBudget? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        return true;
      }());

      return DupefindScanRequestBudget(
        maxFiles: mapValueOfType<int>(json, r'maxFiles'),
        maxHashBytes: mapValueOfType<int>(json, r'maxHashBytes'),
        deadlineMs: mapValueOfType<int>(json, r'deadlineMs'),
      );
    }
    return null;
  }

  static List<DupefindScanRequestBudget> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <DupefindScanRequestBudget>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = DupefindScanRequestBudget.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, DupefindScanRequestBudget> mapFromJson(dynamic json) {
    final map = <String, DupefindScanRequestBudget>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = DupefindScanRequestBudget.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of DupefindScanRequestBudget-objects as value to a dart map
  static Map<String, List<DupefindScanRequestBudget>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<DupefindScanRequestBudget>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = DupefindScanRequestBudget.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
  };
}
