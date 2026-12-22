//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class TempView {
  /// Returns a new [TempView] instance.
  TempView({
    required this.name,
    this.type,
    required this.celsius,
  });

  String name;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? type;

  /// 可为负
  double celsius;

  @override
  bool operator ==(Object other) => identical(this, other) || other is TempView &&
    other.name == name &&
    other.type == type &&
    other.celsius == celsius;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (name.hashCode) +
    (type == null ? 0 : type!.hashCode) +
    (celsius.hashCode);

  @override
  String toString() => 'TempView[name=$name, type=$type, celsius=$celsius]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'name'] = this.name;
    if (this.type != null) {
      json[r'type'] = this.type;
    } else {
      json[r'type'] = null;
    }
      json[r'celsius'] = this.celsius;
    return json;
  }

  /// Returns a new [TempView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static TempView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'name'), 'Required key "TempView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "TempView[name]" has a null value in JSON.');
        assert(json.containsKey(r'celsius'), 'Required key "TempView[celsius]" is missing from JSON.');
        assert(json[r'celsius'] != null, 'Required key "TempView[celsius]" has a null value in JSON.');
        return true;
      }());

      return TempView(
        name: mapValueOfType<String>(json, r'name')!,
        type: mapValueOfType<String>(json, r'type'),
        celsius: mapValueOfType<double>(json, r'celsius')!,
      );
    }
    return null;
  }

  static List<TempView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <TempView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = TempView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, TempView> mapFromJson(dynamic json) {
    final map = <String, TempView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = TempView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of TempView-objects as value to a dart map
  static Map<String, List<TempView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<TempView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = TempView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'name',
    'celsius',
  };
}
