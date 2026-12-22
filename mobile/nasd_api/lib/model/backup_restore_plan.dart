//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class BackupRestorePlan {
  /// Returns a new [BackupRestorePlan] instance.
  BackupRestorePlan({
    required this.target,
    this.include = const [],
  });

  /// 隔离目标(校验单点在域)
  String target;

  /// 选集;空 = 全覆盖
  List<String> include;

  @override
  bool operator ==(Object other) => identical(this, other) || other is BackupRestorePlan &&
    other.target == target &&
    _deepEquality.equals(other.include, include);

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (target.hashCode) +
    (include.hashCode);

  @override
  String toString() => 'BackupRestorePlan[target=$target, include=$include]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'target'] = this.target;
      json[r'include'] = this.include;
    return json;
  }

  /// Returns a new [BackupRestorePlan] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static BackupRestorePlan? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'target'), 'Required key "BackupRestorePlan[target]" is missing from JSON.');
        assert(json[r'target'] != null, 'Required key "BackupRestorePlan[target]" has a null value in JSON.');
        return true;
      }());

      return BackupRestorePlan(
        target: mapValueOfType<String>(json, r'target')!,
        include: json[r'include'] is Iterable
            ? (json[r'include'] as Iterable).cast<String>().toList(growable: false)
            : const [],
      );
    }
    return null;
  }

  static List<BackupRestorePlan> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <BackupRestorePlan>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = BackupRestorePlan.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, BackupRestorePlan> mapFromJson(dynamic json) {
    final map = <String, BackupRestorePlan>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = BackupRestorePlan.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of BackupRestorePlan-objects as value to a dart map
  static Map<String, List<BackupRestorePlan>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<BackupRestorePlan>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = BackupRestorePlan.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'target',
  };
}
