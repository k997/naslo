//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class NativeServiceRegister {
  /// Returns a new [NativeServiceRegister] instance.
  NativeServiceRegister({
    required this.unit,
    this.binary,
  });

  /// service 型 unit 名(词形门:字母数字与 :_.@-、.service 结尾)
  String unit;

  /// 二进制绝对路径(可省)
  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? binary;

  @override
  bool operator ==(Object other) => identical(this, other) || other is NativeServiceRegister &&
    other.unit == unit &&
    other.binary == binary;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (unit.hashCode) +
    (binary == null ? 0 : binary!.hashCode);

  @override
  String toString() => 'NativeServiceRegister[unit=$unit, binary=$binary]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'unit'] = this.unit;
    if (this.binary != null) {
      json[r'binary'] = this.binary;
    } else {
      json[r'binary'] = null;
    }
    return json;
  }

  /// Returns a new [NativeServiceRegister] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static NativeServiceRegister? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'unit'), 'Required key "NativeServiceRegister[unit]" is missing from JSON.');
        assert(json[r'unit'] != null, 'Required key "NativeServiceRegister[unit]" has a null value in JSON.');
        return true;
      }());

      return NativeServiceRegister(
        unit: mapValueOfType<String>(json, r'unit')!,
        binary: mapValueOfType<String>(json, r'binary'),
      );
    }
    return null;
  }

  static List<NativeServiceRegister> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <NativeServiceRegister>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = NativeServiceRegister.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, NativeServiceRegister> mapFromJson(dynamic json) {
    final map = <String, NativeServiceRegister>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = NativeServiceRegister.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of NativeServiceRegister-objects as value to a dart map
  static Map<String, List<NativeServiceRegister>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<NativeServiceRegister>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = NativeServiceRegister.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'unit',
  };
}
