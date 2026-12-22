//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NotificationRuleSelector {
  /// Returns a new [NotificationRuleSelector] instance.
  NotificationRuleSelector({
    this.severities = const [],
    this.kinds = const [],
    this.subjectPrefix,
  });

  List<String> severities;

  List<String> kinds;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? subjectPrefix;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NotificationRuleSelector &&
    _deepEquality.equals(other.severities, severities) &&
    _deepEquality.equals(other.kinds, kinds) &&
    other.subjectPrefix == subjectPrefix;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (severities.hashCode) +
    (kinds.hashCode) +
    (subjectPrefix == null ? 0 : subjectPrefix!.hashCode);

  @override
  String toString() => 'NotificationRuleSelector[severities=$severities, kinds=$kinds, subjectPrefix=$subjectPrefix]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'severities'] = this.severities;
      json[r'kinds'] = this.kinds;
    if (this.subjectPrefix != null) {
      json[r'subjectPrefix'] = this.subjectPrefix;
    } else {
      json[r'subjectPrefix'] = null;
    }
    return json;
  }

  /// Returns a new [NotificationRuleSelector] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NotificationRuleSelector? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        return true;
      }());

      return NotificationRuleSelector(
        severities: json[r'severities'] is Iterable
            ? (json[r'severities'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        kinds: json[r'kinds'] is Iterable
            ? (json[r'kinds'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        subjectPrefix: mapValueOfType<String>(json, r'subjectPrefix'),
      );
    }
    return null;
  }

  static List<NotificationRuleSelector> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NotificationRuleSelector>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NotificationRuleSelector.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NotificationRuleSelector> mapFromJson(dynamic json) {
    final map = <String, NotificationRuleSelector>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NotificationRuleSelector.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NotificationRuleSelector-objects as value to a dart map
  static Map<String, List<NotificationRuleSelector>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NotificationRuleSelector>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NotificationRuleSelector.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
  };
}
