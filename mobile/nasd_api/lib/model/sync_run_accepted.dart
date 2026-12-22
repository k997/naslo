//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class SyncRunAccepted {
  /// Returns a new [SyncRunAccepted] instance.
  SyncRunAccepted({
    required this.uid,
    required this.kind,
    required this.target,
    required this.state,
    this.subject,
    this.errorMessage,
    this.result,
    required this.createdAt,
  });

  /// Operation 行 uid(受理把手)
  String uid;

  /// sync.run
  String kind;

  String target;

  /// §9 六态词汇;queued = 已接纳未完成
  String state;

  /// 提交主体(手动运行 = 会话主体)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? subject;

  /// 终态失败行的逐字错误(uty.6 不折叠)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? errorMessage;

  /// 终态行的 result_json 逐字(run 状态/覆盖/基线头)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? result;

  String createdAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is SyncRunAccepted &&
    other.uid == uid &&
    other.kind == kind &&
    other.target == target &&
    other.state == state &&
    other.subject == subject &&
    other.errorMessage == errorMessage &&
    other.result == result &&
    other.createdAt == createdAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (kind.hashCode) +
    (target.hashCode) +
    (state.hashCode) +
    (subject == null ? 0 : subject!.hashCode) +
    (errorMessage == null ? 0 : errorMessage!.hashCode) +
    (result == null ? 0 : result!.hashCode) +
    (createdAt.hashCode);

  @override
  String toString() => 'SyncRunAccepted[uid=$uid, kind=$kind, target=$target, state=$state, subject=$subject, errorMessage=$errorMessage, result=$result, createdAt=$createdAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'kind'] = this.kind;
      json[r'target'] = this.target;
      json[r'state'] = this.state;
    if (this.subject != null) {
      json[r'subject'] = this.subject;
    } else {
      json[r'subject'] = null;
    }
    if (this.errorMessage != null) {
      json[r'errorMessage'] = this.errorMessage;
    } else {
      json[r'errorMessage'] = null;
    }
    if (this.result != null) {
      json[r'result'] = this.result;
    } else {
      json[r'result'] = null;
    }
      json[r'createdAt'] = this.createdAt;
    return json;
  }

  /// Returns a new [SyncRunAccepted] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static SyncRunAccepted? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "SyncRunAccepted[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "SyncRunAccepted[uid]" has a null value in JSON.');
        assert(json.containsKey(r'kind'), 'Required key "SyncRunAccepted[kind]" is missing from JSON.');
        assert(json[r'kind'] != null, 'Required key "SyncRunAccepted[kind]" has a null value in JSON.');
        assert(json.containsKey(r'target'), 'Required key "SyncRunAccepted[target]" is missing from JSON.');
        assert(json[r'target'] != null, 'Required key "SyncRunAccepted[target]" has a null value in JSON.');
        assert(json.containsKey(r'state'), 'Required key "SyncRunAccepted[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "SyncRunAccepted[state]" has a null value in JSON.');
        assert(json.containsKey(r'createdAt'), 'Required key "SyncRunAccepted[createdAt]" is missing from JSON.');
        assert(json[r'createdAt'] != null, 'Required key "SyncRunAccepted[createdAt]" has a null value in JSON.');
        return true;
      }());

      return SyncRunAccepted(
        uid: mapValueOfType<String>(json, r'uid')!,
        kind: mapValueOfType<String>(json, r'kind')!,
        target: mapValueOfType<String>(json, r'target')!,
        state: mapValueOfType<String>(json, r'state')!,
        subject: mapValueOfType<String>(json, r'subject'),
        errorMessage: mapValueOfType<String>(json, r'errorMessage'),
        result: mapValueOfType<String>(json, r'result'),
        createdAt: mapValueOfType<String>(json, r'createdAt')!,
      );
    }
    return null;
  }

  static List<SyncRunAccepted> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <SyncRunAccepted>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = SyncRunAccepted.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, SyncRunAccepted> mapFromJson(dynamic json) {
    final map = <String, SyncRunAccepted>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = SyncRunAccepted.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of SyncRunAccepted-objects as value to a dart map
  static Map<String, List<SyncRunAccepted>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<SyncRunAccepted>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = SyncRunAccepted.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'kind',
    'target',
    'state',
    'createdAt',
  };
}
