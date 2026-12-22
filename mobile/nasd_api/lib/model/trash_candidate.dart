//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class TrashCandidate {
  /// Returns a new [TrashCandidate] instance.
  TrashCandidate({
    required this.uid,
    required this.folderUid,
    required this.originRel,
    required this.deletedAt,
    required this.retentionUntil,
  });

  String uid;

  String folderUid;

  String originRel;

  String deletedAt;

  String retentionUntil;

  @override
  bool operator ==(Object other) => identical(this, other) || other is TrashCandidate &&
    other.uid == uid &&
    other.folderUid == folderUid &&
    other.originRel == originRel &&
    other.deletedAt == deletedAt &&
    other.retentionUntil == retentionUntil;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (folderUid.hashCode) +
    (originRel.hashCode) +
    (deletedAt.hashCode) +
    (retentionUntil.hashCode);

  @override
  String toString() => 'TrashCandidate[uid=$uid, folderUid=$folderUid, originRel=$originRel, deletedAt=$deletedAt, retentionUntil=$retentionUntil]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
      json[r'folderUid'] = this.folderUid;
      json[r'originRel'] = this.originRel;
      json[r'deletedAt'] = this.deletedAt;
      json[r'retentionUntil'] = this.retentionUntil;
    return json;
  }

  /// Returns a new [TrashCandidate] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static TrashCandidate? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "TrashCandidate[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "TrashCandidate[uid]" has a null value in JSON.');
        assert(json.containsKey(r'folderUid'), 'Required key "TrashCandidate[folderUid]" is missing from JSON.');
        assert(json[r'folderUid'] != null, 'Required key "TrashCandidate[folderUid]" has a null value in JSON.');
        assert(json.containsKey(r'originRel'), 'Required key "TrashCandidate[originRel]" is missing from JSON.');
        assert(json[r'originRel'] != null, 'Required key "TrashCandidate[originRel]" has a null value in JSON.');
        assert(json.containsKey(r'deletedAt'), 'Required key "TrashCandidate[deletedAt]" is missing from JSON.');
        assert(json[r'deletedAt'] != null, 'Required key "TrashCandidate[deletedAt]" has a null value in JSON.');
        assert(json.containsKey(r'retentionUntil'), 'Required key "TrashCandidate[retentionUntil]" is missing from JSON.');
        assert(json[r'retentionUntil'] != null, 'Required key "TrashCandidate[retentionUntil]" has a null value in JSON.');
        return true;
      }());

      return TrashCandidate(
        uid: mapValueOfType<String>(json, r'uid')!,
        folderUid: mapValueOfType<String>(json, r'folderUid')!,
        originRel: mapValueOfType<String>(json, r'originRel')!,
        deletedAt: mapValueOfType<String>(json, r'deletedAt')!,
        retentionUntil: mapValueOfType<String>(json, r'retentionUntil')!,
      );
    }
    return null;
  }

  static List<TrashCandidate> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <TrashCandidate>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = TrashCandidate.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, TrashCandidate> mapFromJson(dynamic json) {
    final map = <String, TrashCandidate>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = TrashCandidate.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of TrashCandidate-objects as value to a dart map
  static Map<String, List<TrashCandidate>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<TrashCandidate>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = TrashCandidate.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'folderUid',
    'originRel',
    'deletedAt',
    'retentionUntil',
  };
}
