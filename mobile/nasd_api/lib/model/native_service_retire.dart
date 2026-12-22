//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NativeServiceRetire {
  /// Returns a new [NativeServiceRetire] instance.
  NativeServiceRetire({
    required this.uid,
    this.unit,
    required this.rowExisted,
    required this.recordRemoved,
  });

  String uid;

  /// 记录里的 unit 名(记录本就缺席时为空——回执不猜)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? unit;

  /// 登记行是否在本次被退场
  bool rowExisted;

  /// 受控记录是否在本次被删
  bool recordRemoved;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NativeServiceRetire &&
    other.uid == uid &&
    other.unit == unit &&
    other.rowExisted == rowExisted &&
    other.recordRemoved == recordRemoved;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (uid.hashCode) +
    (unit == null ? 0 : unit!.hashCode) +
    (rowExisted.hashCode) +
    (recordRemoved.hashCode);

  @override
  String toString() => 'NativeServiceRetire[uid=$uid, unit=$unit, rowExisted=$rowExisted, recordRemoved=$recordRemoved]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'uid'] = this.uid;
    if (this.unit != null) {
      json[r'unit'] = this.unit;
    } else {
      json[r'unit'] = null;
    }
      json[r'rowExisted'] = this.rowExisted;
      json[r'recordRemoved'] = this.recordRemoved;
    return json;
  }

  /// Returns a new [NativeServiceRetire] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NativeServiceRetire? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'uid'), 'Required key "NativeServiceRetire[uid]" is missing from JSON.');
        assert(json[r'uid'] != null, 'Required key "NativeServiceRetire[uid]" has a null value in JSON.');
        assert(json.containsKey(r'rowExisted'), 'Required key "NativeServiceRetire[rowExisted]" is missing from JSON.');
        assert(json[r'rowExisted'] != null, 'Required key "NativeServiceRetire[rowExisted]" has a null value in JSON.');
        assert(json.containsKey(r'recordRemoved'), 'Required key "NativeServiceRetire[recordRemoved]" is missing from JSON.');
        assert(json[r'recordRemoved'] != null, 'Required key "NativeServiceRetire[recordRemoved]" has a null value in JSON.');
        return true;
      }());

      return NativeServiceRetire(
        uid: mapValueOfType<String>(json, r'uid')!,
        unit: mapValueOfType<String>(json, r'unit'),
        rowExisted: mapValueOfType<bool>(json, r'rowExisted')!,
        recordRemoved: mapValueOfType<bool>(json, r'recordRemoved')!,
      );
    }
    return null;
  }

  static List<NativeServiceRetire> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NativeServiceRetire>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NativeServiceRetire.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NativeServiceRetire> mapFromJson(dynamic json) {
    final map = <String, NativeServiceRetire>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NativeServiceRetire.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NativeServiceRetire-objects as value to a dart map
  static Map<String, List<NativeServiceRetire>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NativeServiceRetire>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NativeServiceRetire.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'uid',
    'rowExisted',
    'recordRemoved',
  };
}
