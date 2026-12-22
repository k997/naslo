//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class CatalogParamView {
  /// Returns a new [CatalogParamView] instance.
  CatalogParamView({
    required this.name,
    this.default_,
    this.description,
    this.required_,
  });

  String name;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? default_;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? description;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  bool? required_;

  @override
  bool operator ==(Object other) => identical(this, other) || other is CatalogParamView &&
    other.name == name &&
    other.default_ == default_ &&
    other.description == description &&
    other.required_ == required_;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (name.hashCode) +
    (default_ == null ? 0 : default_!.hashCode) +
    (description == null ? 0 : description!.hashCode) +
    (required_ == null ? 0 : required_!.hashCode);

  @override
  String toString() => 'CatalogParamView[name=$name, default_=$default_, description=$description, required_=$required_]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'name'] = this.name;
    if (this.default_ != null) {
      json[r'default'] = this.default_;
    } else {
      json[r'default'] = null;
    }
    if (this.description != null) {
      json[r'description'] = this.description;
    } else {
      json[r'description'] = null;
    }
    if (this.required_ != null) {
      json[r'required'] = this.required_;
    } else {
      json[r'required'] = null;
    }
    return json;
  }

  /// Returns a new [CatalogParamView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static CatalogParamView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'name'), 'Required key "CatalogParamView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "CatalogParamView[name]" has a null value in JSON.');
        return true;
      }());

      return CatalogParamView(
        name: mapValueOfType<String>(json, r'name')!,
        default_: mapValueOfType<String>(json, r'default'),
        description: mapValueOfType<String>(json, r'description'),
        required_: mapValueOfType<bool>(json, r'required'),
      );
    }
    return null;
  }

  static List<CatalogParamView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <CatalogParamView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = CatalogParamView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, CatalogParamView> mapFromJson(dynamic json) {
    final map = <String, CatalogParamView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = CatalogParamView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of CatalogParamView-objects as value to a dart map
  static Map<String, List<CatalogParamView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<CatalogParamView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = CatalogParamView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'name',
  };
}
