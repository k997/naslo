//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SyncConflictView {
  /// Returns a new [SyncConflictView] instance.
  SyncConflictView({
    required this.uid,
    this.runUid,
    required this.pathKey,
    required this.state,
    this.reason,
    this.policy,
    this.source_ = const {},
    this.dest = const {},
    this.detail = const {},
    required this.createdAt,
  });

  String uid;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? runUid;

  String pathKey;

  String state;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? reason;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? policy;

  /// 决议钉扎的源侧事实;空 version 钉\"源缺失\"
  Map<String, String> source_;

  Map<String, String> dest;

  Map<String, String> detail;

  String createdAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SyncConflictView &&
    other.uid == uid &&
    other.runUid == runUid &&
    other.pathKey == pathKey &&
    other.state == state &&
    other.reason == reason &&
    other.policy == policy &&
    _deepEquality.equals(other.source_, source_) &&
    _deepEquality.equals(other.dest, dest) &&
    _deepEquality.equals(other.detail, detail) &&
    other.createdAt == createdAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (runUid == null ? 0 : runUid!.hashCode) +
    (pathKey.hashCode) +
    (state.hashCode) +
    (reason == null ? 0 : reason!.hashCode) +
    (policy == null ? 0 : policy!.hashCode) +
    (source_.hashCode) +
    (dest.hashCode) +
    (detail.hashCode) +
    (createdAt.hashCode);

  @override
  String toString() => 'SyncConflictView[uid=$uid, runUid=$runUid, pathKey=$pathKey, state=$state, reason=$reason, policy=$policy, source_=$source_, dest=$dest, detail=$detail, createdAt=$createdAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
    if (this.runUid != null) {
      json[r'runUid'] = this.runUid;
    } else {
      json[r'runUid'] = null;
    }
      json[r'pathKey'] = this.pathKey;
      json[r'state'] = this.state;
    if (this.reason != null) {
      json[r'reason'] = this.reason;
    } else {
      json[r'reason'] = null;
    }
    if (this.policy != null) {
      json[r'policy'] = this.policy;
    } else {
      json[r'policy'] = null;
    }
      json[r'source'] = this.source_;
      json[r'dest'] = this.dest;
      json[r'detail'] = this.detail;
      json[r'createdAt'] = this.createdAt;
    return json;
  }

  /// Returns a new [SyncConflictView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SyncConflictView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "SyncConflictView[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "SyncConflictView[uid]" has a null value in JSON.');
        assert(json.containsKey(r'pathKey'), 'Required key "SyncConflictView[pathKey]" is missing from JSON.');
        assert(json[r'pathKey'] != null, 'Required key "SyncConflictView[pathKey]" has a null value in JSON.');
        assert(json.containsKey(r'state'), 'Required key "SyncConflictView[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "SyncConflictView[state]" has a null value in JSON.');
        assert(json.containsKey(r'source'), 'Required key "SyncConflictView[source]" is missing from JSON.');
        assert(json[r'source'] != null, 'Required key "SyncConflictView[source]" has a null value in JSON.');
        assert(json.containsKey(r'dest'), 'Required key "SyncConflictView[dest]" is missing from JSON.');
        assert(json[r'dest'] != null, 'Required key "SyncConflictView[dest]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "SyncConflictView[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "SyncConflictView[createdAt]" has a null value in JSON.');
        return true;
      }());

      return SyncConflictView(
        uid: mapValueOfType<String>(json, r'uid')!,
        runUid: mapValueOfType<String>(json, r'runUid'),
        pathKey: mapValueOfType<String>(json, r'pathKey')!,
        state: mapValueOfType<String>(json, r'state')!,
        reason: mapValueOfType<String>(json, r'reason'),
        policy: mapValueOfType<String>(json, r'policy'),
        source_: mapCastOfType<String, String>(json, r'source')!,
        dest: mapCastOfType<String, String>(json, r'dest')!,
        detail: mapCastOfType<String, String>(json, r'detail') ?? const {},
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
      );
    }
    return null;
  }

  static List<SyncConflictView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncConflictView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncConflictView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SyncConflictView> mapFromJson(dynamic json) {
    final map = <String, SyncConflictView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SyncConflictView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SyncConflictView-objects as value to a dart map
  static Map<String, List<SyncConflictView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SyncConflictView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SyncConflictView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'pathKey',
    'state',
    'source',
    'dest',
    'createdAt',
  };
}
