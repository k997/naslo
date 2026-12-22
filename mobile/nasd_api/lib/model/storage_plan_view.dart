//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class StoragePlanView {
  /// Returns a new [StoragePlanView] instance.
  StoragePlanView({
    required this.goal,
    required this.coverage,
    this.options = const [],
    this.unsupportedReason,
  });

  String goal;

  String coverage;

  List<StorageOptionView> options;

  /// 目标被本机拒绝时的签字原因
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? unsupportedReason;

  @override
  bool operator ==(Object other) => identical(this, other) || other is StoragePlanView &&
    other.goal == goal &&
    other.coverage == coverage &&
    _deepEquality.equals(other.options, options) &&
    other.unsupportedReason == unsupportedReason;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (goal.hashCode) +
    (coverage.hashCode) +
    (options.hashCode) +
    (unsupportedReason == null ? 0 : unsupportedReason!.hashCode);

  @override
  String toString() => 'StoragePlanView[goal=$goal, coverage=$coverage, options=$options, unsupportedReason=$unsupportedReason]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'goal'] = this.goal;
      json[r'coverage'] = this.coverage;
      json[r'options'] = this.options;
    if (this.unsupportedReason != null) {
      json[r'unsupportedReason'] = this.unsupportedReason;
    } else {
      json[r'unsupportedReason'] = null;
    }
    return json;
  }

  /// Returns a new [StoragePlanView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static StoragePlanView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'goal'), 'Required key "StoragePlanView[goal]" is missing from JSON.');
        assert(json[r'goal'] != null, 'Required key "StoragePlanView[goal]" has a null value in JSON.');
        assert(json.containsKey(r'coverage'), 'Required key "StoragePlanView[coverage]" is missing from JSON.');
        assert(json[r'coverage'] != null, 'Required key "StoragePlanView[coverage]" has a null value in JSON.');
        assert(json.containsKey(r'options'), 'Required key "StoragePlanView[options]" is missing from JSON.');
        assert(json[r'options'] != null, 'Required key "StoragePlanView[options]" has a null value in JSON.');
        return true;
      }());

      return StoragePlanView(
        goal: mapValueOfType<String>(json, r'goal')!,
        coverage: mapValueOfType<String>(json, r'coverage')!,
        options: StorageOptionView.listFromJson(json[r'options']),
        unsupportedReason: mapValueOfType<String>(json, r'unsupportedReason'),
      );
    }
    return null;
  }

  static List<StoragePlanView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <StoragePlanView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = StoragePlanView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, StoragePlanView> mapFromJson(dynamic json) {
    final map = <String, StoragePlanView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = StoragePlanView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of StoragePlanView-objects as value to a dart map
  static Map<String, List<StoragePlanView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<StoragePlanView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = StoragePlanView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'goal',
    'coverage',
    'options',
  };
}
