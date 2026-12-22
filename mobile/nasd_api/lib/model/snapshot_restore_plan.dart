//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SnapshotRestorePlan {
  /// Returns a new [SnapshotRestorePlan] instance.
  SnapshotRestorePlan({
    required this.target,
    this.overwrite,
  });

  String target;

  /// true = DANGEROUS,停 queued 等确认
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? overwrite;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SnapshotRestorePlan &&
    other.target == target &&
    other.overwrite == overwrite;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (target.hashCode) +
    (overwrite == null ? 0 : overwrite!.hashCode);

  @override
  String toString() => 'SnapshotRestorePlan[target=$target, overwrite=$overwrite]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'target'] = this.target;
    if (this.overwrite != null) {
      json[r'overwrite'] = this.overwrite;
    } else {
      json[r'overwrite'] = null;
    }
    return json;
  }

  /// Returns a new [SnapshotRestorePlan] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SnapshotRestorePlan? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'target'), 'Required key "SnapshotRestorePlan[target]" is missing from JSON.');
        assert(json[r'target'] != null, 'Required key "SnapshotRestorePlan[target]" has a null value in JSON.');
        return true;
      }());

      return SnapshotRestorePlan(
        target: mapValueOfType<String>(json, r'target')!,
        overwrite: mapValueOfType<bool>(json, r'overwrite'),
      );
    }
    return null;
  }

  static List<SnapshotRestorePlan> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SnapshotRestorePlan>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SnapshotRestorePlan.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SnapshotRestorePlan> mapFromJson(dynamic json) {
    final map = <String, SnapshotRestorePlan>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SnapshotRestorePlan.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SnapshotRestorePlan-objects as value to a dart map
  static Map<String, List<SnapshotRestorePlan>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SnapshotRestorePlan>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SnapshotRestorePlan.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'target',
  };
}
