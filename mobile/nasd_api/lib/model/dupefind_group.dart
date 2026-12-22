//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class DupefindGroup {
  /// Returns a new [DupefindGroup] instance.
  DupefindGroup({
    required this.seq,
    required this.digest,
    required this.size,
    required this.count,
    required this.wastedBytes,
    required this.keepSeq,
  });

  int seq;

  String digest;

  int size;

  int count;

  /// size×(count−1)
  int wastedBytes;

  int keepSeq;

  @override
  bool operator ==(Object other) => identical(this, other) || other is DupefindGroup &&
    other.seq == seq &&
    other.digest == digest &&
    other.size == size &&
    other.count == count &&
    other.wastedBytes == wastedBytes &&
    other.keepSeq == keepSeq;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (seq.hashCode) +
    (digest.hashCode) +
    (size.hashCode) +
    (count.hashCode) +
    (wastedBytes.hashCode) +
    (keepSeq.hashCode);

  @override
  String toString() => 'DupefindGroup[seq=$seq, digest=$digest, size=$size, count=$count, wastedBytes=$wastedBytes, keepSeq=$keepSeq]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'seq'] = this.seq;
      json[r'digest'] = this.digest;
      json[r'size'] = this.size;
      json[r'count'] = this.count;
      json[r'wastedBytes'] = this.wastedBytes;
      json[r'keepSeq'] = this.keepSeq;
    return json;
  }

  /// Returns a new [DupefindGroup] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static DupefindGroup? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'seq'), 'Required key "DupefindGroup[seq]" is missing from JSON.');
        assert(json[r'seq'] != null, 'Required key "DupefindGroup[seq]" has a null value in JSON.');
        assert(json.containsKey(r'digest'), 'Required key "DupefindGroup[digest]" is missing from JSON.');
        assert(json[r'digest'] != null, 'Required key "DupefindGroup[digest]" has a null value in JSON.');
        assert(json.containsKey(r'size'), 'Required key "DupefindGroup[size]" is missing from JSON.');
        assert(json[r'size'] != null, 'Required key "DupefindGroup[size]" has a null value in JSON.');
        assert(json.containsKey(r'count'), 'Required key "DupefindGroup[count]" is missing from JSON.');
        assert(json[r'count'] != null, 'Required key "DupefindGroup[count]" has a null value in JSON.');
        assert(json.containsKey(r'wastedBytes'), 'Required key "DupefindGroup[wastedBytes]" is missing from JSON.');
        assert(json[r'wastedBytes'] != null, 'Required key "DupefindGroup[wastedBytes]" has a null value in JSON.');
        assert(json.containsKey(r'keepSeq'), 'Required key "DupefindGroup[keepSeq]" is missing from JSON.');
        assert(json[r'keepSeq'] != null, 'Required key "DupefindGroup[keepSeq]" has a null value in JSON.');
        return true;
      }());

      return DupefindGroup(
        seq: mapValueOfType<int>(json, r'seq')!,
        digest: mapValueOfType<String>(json, r'digest')!,
        size: mapValueOfType<int>(json, r'size')!,
        count: mapValueOfType<int>(json, r'count')!,
        wastedBytes: mapValueOfType<int>(json, r'wastedBytes')!,
        keepSeq: mapValueOfType<int>(json, r'keepSeq')!,
      );
    }
    return null;
  }

  static List<DupefindGroup> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <DupefindGroup>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = DupefindGroup.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, DupefindGroup> mapFromJson(dynamic json) {
    final map = <String, DupefindGroup>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = DupefindGroup.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of DupefindGroup-objects as value to a dart map
  static Map<String, List<DupefindGroup>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<DupefindGroup>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = DupefindGroup.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'seq',
    'digest',
    'size',
    'count',
    'wastedBytes',
    'keepSeq',
  };
}
