//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class RootGrantView {
  /// Returns a new [RootGrantView] instance.
  RootGrantView({
    required this.uid,
    required this.subject,
    required this.createdAt,
    required this.updatedAt,
  });

  /// 目录资源 uid
  String uid;

  /// 被授权主体(裸 UID 或 \"group:<组UID>\")
  String subject;

  String createdAt;

  String updatedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is RootGrantView &&
    other.uid == uid &&
    other.subject == subject &&
    other.createdAt == createdAt &&
    other.updatedAt == updatedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (subject.hashCode) +
    (createdAt.hashCode) +
    (updatedAt.hashCode);

  @override
  String toString() => 'RootGrantView[uid=$uid, subject=$subject, createdAt=$createdAt, updatedAt=$updatedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'subject'] = this.subject;
      json[r'createdAt'] = this.createdAt;
      json[r'updatedAt'] = this.updatedAt;
    return json;
  }

  /// Returns a new [RootGrantView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static RootGrantView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "RootGrantView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "RootGrantView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'subject'), 'Required key "RootGrantView[subject]" is missing from JSON.');
        assert(json[r'subject'] != null, 'Required key "RootGrantView[subject]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "RootGrantView[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "RootGrantView[createdAt]" has a null value in JSON.');
        assert(json.containsKey(r'updatedAt'), 'Required key "RootGrantView[updatedAt]" is missing from JSON.');
        assert(json[r'updatedAt'] != null, 'Required key "RootGrantView[updatedAt]" has a null value in JSON.');
        return true;
      }());

      return RootGrantView(
        uid: mapValueOfType<String>(json, r'uid')!,
        subject: mapValueOfType<String>(json, r'subject')!,
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
        updatedAt: mapValueOfType<String>(json, r'updatedAt')!,
      );
    }
    return null;
  }

  static List<RootGrantView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <RootGrantView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = RootGrantView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, RootGrantView> mapFromJson(dynamic json) {
    final map = <String, RootGrantView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = RootGrantView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of RootGrantView-objects as value to a dart map
  static Map<String, List<RootGrantView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<RootGrantView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = RootGrantView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'subject',
    'createdAt',
    'updatedAt',
  };
}
