//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class DupefindMember {
  /// Returns a new [DupefindMember] instance.
  DupefindMember({
    required this.seq,
    required this.rootId,
    required this.relPath,
    required this.size,
    required this.mtimeNs,
    required this.ino,
  });

  int seq;

  String rootId;

  String relPath;

  int size;

  int mtimeNs;

  int ino;

  @override
  bool operator ==(Object other) => identical(this, other) || other is DupefindMember &&
    other.seq == seq &&
    other.rootId == rootId &&
    other.relPath == relPath &&
    other.size == size &&
    other.mtimeNs == mtimeNs &&
    other.ino == ino;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (seq.hashCode) +
    (rootId.hashCode) +
    (relPath.hashCode) +
    (size.hashCode) +
    (mtimeNs.hashCode) +
    (ino.hashCode);

  @override
  String toString() => 'DupefindMember[seq=$seq, rootId=$rootId, relPath=$relPath, size=$size, mtimeNs=$mtimeNs, ino=$ino]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'seq'] = this.seq;
      json[r'rootId'] = this.rootId;
      json[r'relPath'] = this.relPath;
      json[r'size'] = this.size;
      json[r'mtimeNs'] = this.mtimeNs;
      json[r'ino'] = this.ino;
    return json;
  }

  /// Returns a new [DupefindMember] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static DupefindMember? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'seq'), 'Required key "DupefindMember[seq]" is missing from JSON.');
        assert(json[r'seq'] != null, 'Required key "DupefindMember[seq]" has a null value in JSON.');
        assert(json.containsKey(r'rootId'), 'Required key "DupefindMember[rootId]" is missing from JSON.');
        assert(json[r'rootId'] != null, 'Required key "DupefindMember[rootId]" has a null value in JSON.');
        assert(json.containsKey(r'relPath'), 'Required key "DupefindMember[relPath]" is missing from JSON.');
        assert(json[r'relPath'] != null, 'Required key "DupefindMember[relPath]" has a null value in JSON.');
        assert(json.containsKey(r'size'), 'Required key "DupefindMember[size]" is missing from JSON.');
        assert(json[r'size'] != null, 'Required key "DupefindMember[size]" has a null value in JSON.');
        assert(json.containsKey(r'mtimeNs'), 'Required key "DupefindMember[mtimeNs]" is missing from JSON.');
        assert(json[r'mtimeNs'] != null, 'Required key "DupefindMember[mtimeNs]" has a null value in JSON.');
        assert(json.containsKey(r'ino'), 'Required key "DupefindMember[ino]" is missing from JSON.');
        assert(json[r'ino'] != null, 'Required key "DupefindMember[ino]" has a null value in JSON.');
        return true;
      }());

      return DupefindMember(
        seq: mapValueOfType<int>(json, r'seq')!,
        rootId: mapValueOfType<String>(json, r'rootId')!,
        relPath: mapValueOfType<String>(json, r'relPath')!,
        size: mapValueOfType<int>(json, r'size')!,
        mtimeNs: mapValueOfType<int>(json, r'mtimeNs')!,
        ino: mapValueOfType<int>(json, r'ino')!,
      );
    }
    return null;
  }

  static List<DupefindMember> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <DupefindMember>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = DupefindMember.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, DupefindMember> mapFromJson(dynamic json) {
    final map = <String, DupefindMember>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = DupefindMember.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of DupefindMember-objects as value to a dart map
  static Map<String, List<DupefindMember>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<DupefindMember>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = DupefindMember.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'seq',
    'rootId',
    'relPath',
    'size',
    'mtimeNs',
    'ino',
  };
}
