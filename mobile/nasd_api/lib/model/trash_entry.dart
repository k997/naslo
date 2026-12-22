//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class TrashEntry {
  /// Returns a new [TrashEntry] instance.
  TrashEntry({
    required this.uid,
    required this.folderUid,
    required this.principal,
    required this.originRel,
    required this.state,
    this.deletedAt,
    this.retentionUntil,
    this.errorCode,
    this.errorReason,
    this.updatedAt,
  });

  String uid;

  String folderUid;

  String principal;

  String originRel;

  /// 六状态矩阵 PREPARED/ACTIVE/RETIRING/RESTORED/PURGED/ABANDONED
  String state;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? deletedAt;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? retentionUntil;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? errorCode;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? errorReason;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? updatedAt;

  @override
  bool operator ==(Object other) => identical(this, other) || other is TrashEntry &&
    other.uid == uid &&
    other.folderUid == folderUid &&
    other.principal == principal &&
    other.originRel == originRel &&
    other.state == state &&
    other.deletedAt == deletedAt &&
    other.retentionUntil == retentionUntil &&
    other.errorCode == errorCode &&
    other.errorReason == errorReason &&
    other.updatedAt == updatedAt;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (folderUid.hashCode) +
    (principal.hashCode) +
    (originRel.hashCode) +
    (state.hashCode) +
    (deletedAt == null ? 0 : deletedAt!.hashCode) +
    (retentionUntil == null ? 0 : retentionUntil!.hashCode) +
    (errorCode == null ? 0 : errorCode!.hashCode) +
    (errorReason == null ? 0 : errorReason!.hashCode) +
    (updatedAt == null ? 0 : updatedAt!.hashCode);

  @override
  String toString() => 'TrashEntry[uid=$uid, folderUid=$folderUid, principal=$principal, originRel=$originRel, state=$state, deletedAt=$deletedAt, retentionUntil=$retentionUntil, errorCode=$errorCode, errorReason=$errorReason, updatedAt=$updatedAt]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'folderUid'] = this.folderUid;
      json[r'principal'] = this.principal;
      json[r'originRel'] = this.originRel;
      json[r'state'] = this.state;
    if (this.deletedAt != null) {
      json[r'deletedAt'] = this.deletedAt;
    } else {
      json[r'deletedAt'] = null;
    }
    if (this.retentionUntil != null) {
      json[r'retentionUntil'] = this.retentionUntil;
    } else {
      json[r'retentionUntil'] = null;
    }
    if (this.errorCode != null) {
      json[r'errorCode'] = this.errorCode;
    } else {
      json[r'errorCode'] = null;
    }
    if (this.errorReason != null) {
      json[r'errorReason'] = this.errorReason;
    } else {
      json[r'errorReason'] = null;
    }
    if (this.updatedAt != null) {
      json[r'updatedAt'] = this.updatedAt;
    } else {
      json[r'updatedAt'] = null;
    }
    return json;
  }

  /// Returns a new [TrashEntry] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static TrashEntry? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "TrashEntry[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "TrashEntry[uid]" has a null value in JSON.');
        assert(json.containsKey(r'folderUid'), 'Required key "TrashEntry[folderUid]" is missing from JSON.');
        assert(json[r'folderUid'] != null, 'Required key "TrashEntry[folderUid]" has a null value in JSON.');
        assert(json.containsKey(r'principal'), 'Required key "TrashEntry[principal]" is missing from JSON.');
        assert(json[r'principal'] != null, 'Required key "TrashEntry[principal]" has a null value in JSON.');
        assert(json.containsKey(r'originRel'), 'Required key "TrashEntry[originRel]" is missing from JSON.');
        assert(json[r'originRel'] != null, 'Required key "TrashEntry[originRel]" has a null value in JSON.');
        assert(json.containsKey(r'state'), 'Required key "TrashEntry[state]" is missing from JSON.');
        assert(json[r'state'] != null, 'Required key "TrashEntry[state]" has a null value in JSON.');
        return true;
      }());

      return TrashEntry(
        uid: mapValueOfType<String>(json, r'uid')!,
        folderUid: mapValueOfType<String>(json, r'folderUid')!,
        principal: mapValueOfType<String>(json, r'principal')!,
        originRel: mapValueOfType<String>(json, r'originRel')!,
        state: mapValueOfType<String>(json, r'state')!,
        deletedAt: mapValueOfType<String>(json, r'deletedAt'),
        retentionUntil: mapValueOfType<String>(json, r'retentionUntil'),
        errorCode: mapValueOfType<String>(json, r'errorCode'),
        errorReason: mapValueOfType<String>(json, r'errorReason'),
        updatedAt: mapValueOfType<String>(json, r'updatedAt'),
      );
    }
    return null;
  }

  static List<TrashEntry> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <TrashEntry>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = TrashEntry.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, TrashEntry> mapFromJson(dynamic json) {
    final map = <String, TrashEntry>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = TrashEntry.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of TrashEntry-objects as value to a dart map
  static Map<String, List<TrashEntry>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<TrashEntry>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = TrashEntry.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'folderUid',
    'principal',
    'originRel',
    'state',
  };
}
