//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class UserDeletionHoldingsView {
  /// Returns a new [UserDeletionHoldingsView] instance.
  UserDeletionHoldingsView({
    required this.uid,
    this.blockers = const [],
    required this.requiresResolution,
    this.lifecycle,
  });

  String uid;

  /// 「表.列: 证据」逐条归属/引用清单(数据归属面 + 非协商面;删除流程的处置对象)
  List<String> blockers;

  /// true = 数据归属面在场
  bool requiresResolution;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  UserDeletionHoldingsViewLifecycle? lifecycle;

  @override
  bool operator ==(Object other) => identical(this, other) || other is UserDeletionHoldingsView &&
    other.uid == uid &&
    _deepEquality.equals(other.blockers, blockers) &&
    other.requiresResolution == requiresResolution &&
    other.lifecycle == lifecycle;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (blockers.hashCode) +
    (requiresResolution.hashCode) +
    (lifecycle == null ? 0 : lifecycle!.hashCode);

  @override
  String toString() => 'UserDeletionHoldingsView[uid=$uid, blockers=$blockers, requiresResolution=$requiresResolution, lifecycle=$lifecycle]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'blockers'] = this.blockers;
      json[r'requiresResolution'] = this.requiresResolution;
    if (this.lifecycle != null) {
      json[r'lifecycle'] = this.lifecycle;
    } else {
      json[r'lifecycle'] = null;
    }
    return json;
  }

  /// Returns a new [UserDeletionHoldingsView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static UserDeletionHoldingsView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "UserDeletionHoldingsView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "UserDeletionHoldingsView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'blockers'), 'Required key "UserDeletionHoldingsView[blockers]" is missing from JSON.');
        assert(json[r'blockers'] != null, 'Required key "UserDeletionHoldingsView[blockers]" has a null value in JSON.');
        assert(json.containsKey(r'requiresResolution'), 'Required key "UserDeletionHoldingsView[requiresResolution]" is missing from JSON.');
        assert(json[r'requiresResolution'] != null, 'Required key "UserDeletionHoldingsView[requiresResolution]" has a null value in JSON.');
        return true;
      }());

      return UserDeletionHoldingsView(
        uid: mapValueOfType<String>(json, r'uid')!,
        blockers: json[r'blockers'] is Iterable
            ? (json[r'blockers'] as Iterable).cast<String>().toList(growable: false)
            : const [],
        requiresResolution: mapValueOfType<bool>(json, r'requiresResolution')!,
        lifecycle: UserDeletionHoldingsViewLifecycle.fromJson(json[r'lifecycle']),
      );
    }
    return null;
  }

  static List<UserDeletionHoldingsView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <UserDeletionHoldingsView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = UserDeletionHoldingsView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, UserDeletionHoldingsView> mapFromJson(dynamic json) {
    final map = <String, UserDeletionHoldingsView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = UserDeletionHoldingsView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of UserDeletionHoldingsView-objects as value to a dart map
  static Map<String, List<UserDeletionHoldingsView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<UserDeletionHoldingsView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = UserDeletionHoldingsView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'blockers',
    'requiresResolution',
  };
}
