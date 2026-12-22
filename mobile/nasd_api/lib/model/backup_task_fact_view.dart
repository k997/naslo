//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class BackupTaskFactView {
  /// Returns a new [BackupTaskFactView] instance.
  BackupTaskFactView({
    required this.uid,
    required this.name,
    required this.source_,
    required this.enabled,
    this.lastActivity,
  });

  String uid;

  String name;

  /// 捕获根(绝对路径)
  String source_;

  bool enabled;

  /// 该任务最新接受点的捕获时刻;从未运行时省略
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? lastActivity;

  @override
  bool operator ==(Object other) => identical(this, other) || other is BackupTaskFactView &&
    other.uid == uid &&
    other.name == name &&
    other.source_ == source_ &&
    other.enabled == enabled &&
    other.lastActivity == lastActivity;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (name.hashCode) +
    (source_.hashCode) +
    (enabled.hashCode) +
    (lastActivity == null ? 0 : lastActivity!.hashCode);

  @override
  String toString() => 'BackupTaskFactView[uid=$uid, name=$name, source_=$source_, enabled=$enabled, lastActivity=$lastActivity]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'name'] = this.name;
      json[r'source'] = this.source_;
      json[r'enabled'] = this.enabled;
    if (this.lastActivity != null) {
      json[r'lastActivity'] = this.lastActivity;
    } else {
      json[r'lastActivity'] = null;
    }
    return json;
  }

  /// Returns a new [BackupTaskFactView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static BackupTaskFactView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "BackupTaskFactView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "BackupTaskFactView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "BackupTaskFactView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "BackupTaskFactView[name]" has a null value in JSON.');
        assert(json.containsKey(r'source'), 'Required key "BackupTaskFactView[source]" is missing from JSON.');
        assert(json[r'source'] != null, 'Required key "BackupTaskFactView[source]" has a null value in JSON.');
        assert(json.containsKey(r'enabled'), 'Required key "BackupTaskFactView[enabled]" is missing from JSON.');
        assert(json[r'enabled'] != null, 'Required key "BackupTaskFactView[enabled]" has a null value in JSON.');
        return true;
      }());

      return BackupTaskFactView(
        uid: mapValueOfType<String>(json, r'uid')!,
        name: mapValueOfType<String>(json, r'name')!,
        source_: mapValueOfType<String>(json, r'source')!,
        enabled: mapValueOfType<bool>(json, r'enabled')!,
        lastActivity: mapValueOfType<String>(json, r'lastActivity'),
      );
    }
    return null;
  }

  static List<BackupTaskFactView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <BackupTaskFactView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = BackupTaskFactView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, BackupTaskFactView> mapFromJson(dynamic json) {
    final map = <String, BackupTaskFactView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = BackupTaskFactView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of BackupTaskFactView-objects as value to a dart map
  static Map<String, List<BackupTaskFactView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<BackupTaskFactView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = BackupTaskFactView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'name',
    'source',
    'enabled',
  };
}
