//
// AUTO-GENERATED FILE, DO NOT MODIFY!
//
// @dart=2.18

// ignore_for_file: unused_element, unused_import
// ignore_for_file: always_put_required_named_parameters_first
// ignore_for_file: constant_identifier_names
// ignore_for_file: lines_longer_than_80_chars

part of nasd_api;

class CatalogEntryView {
  /// Returns a new [CatalogEntryView] instance.
  CatalogEntryView({
    required this.id,
    required this.name,
    this.description,
    this.icon,
    this.thumbnail,
    this.screenshots = const [],
    this.version,
    required this.compose,
    this.params = const [],
    this.entry,
  });

  String id;

  String name;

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
  String? icon;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? thumbnail;

  List<CatalogScreenshotView> screenshots;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  String? version;

  /// compose 原文(高级模式展示的真实声明)
  String compose;

  List<CatalogParamView> params;

  ///
  /// Please note: This property should have been non-nullable! Since the specification file
  /// does not include a default value (using the "default:" property), however, the generated
  /// source code must fall back to having a nullable type.
  /// Consider adding a "default:" property in the specification file to hide this note.
  ///
  CatalogEntryPointView? entry;

  @override
  bool operator ==(Object other) => identical(this, other) || other is CatalogEntryView &&
    other.id == id &&
    other.name == name &&
    other.description == description &&
    other.icon == icon &&
    other.thumbnail == thumbnail &&
    _deepEquality.equals(other.screenshots, screenshots) &&
    other.version == version &&
    other.compose == compose &&
    _deepEquality.equals(other.params, params) &&
    other.entry == entry;

  @override
  int get hashCode =>
    // ignore: unnecessary_parenthesis
    (id.hashCode) +
    (name.hashCode) +
    (description == null ? 0 : description!.hashCode) +
    (icon == null ? 0 : icon!.hashCode) +
    (thumbnail == null ? 0 : thumbnail!.hashCode) +
    (screenshots.hashCode) +
    (version == null ? 0 : version!.hashCode) +
    (compose.hashCode) +
    (params.hashCode) +
    (entry == null ? 0 : entry!.hashCode);

  @override
  String toString() => 'CatalogEntryView[id=$id, name=$name, description=$description, icon=$icon, thumbnail=$thumbnail, screenshots=$screenshots, version=$version, compose=$compose, params=$params, entry=$entry]';

  Map<String, dynamic> toJson() {
    final json = <String, dynamic>{};
      json[r'id'] = this.id;
      json[r'name'] = this.name;
    if (this.description != null) {
      json[r'description'] = this.description;
    } else {
      json[r'description'] = null;
    }
    if (this.icon != null) {
      json[r'icon'] = this.icon;
    } else {
      json[r'icon'] = null;
    }
    if (this.thumbnail != null) {
      json[r'thumbnail'] = this.thumbnail;
    } else {
      json[r'thumbnail'] = null;
    }
      json[r'screenshots'] = this.screenshots;
    if (this.version != null) {
      json[r'version'] = this.version;
    } else {
      json[r'version'] = null;
    }
      json[r'compose'] = this.compose;
      json[r'params'] = this.params;
    if (this.entry != null) {
      json[r'entry'] = this.entry;
    } else {
      json[r'entry'] = null;
    }
    return json;
  }

  /// Returns a new [CatalogEntryView] instance and imports its values from
  /// [value] if it's a [Map], null otherwise.
  // ignore: prefer_constructors_over_static_methods
  static CatalogEntryView? fromJson(dynamic value) {
    if (value is Map) {
      final json = value.cast<String, dynamic>();

      // Ensure that the map contains the required keys.
      // Note 1: the values aren't checked for validity beyond being non-null.
      // Note 2: this code is stripped in release mode!
      assert(() {
        assert(json.containsKey(r'id'), 'Required key "CatalogEntryView[id]" is missing from JSON.');
        assert(json[r'id'] != null, 'Required key "CatalogEntryView[id]" has a null value in JSON.');
        assert(json.containsKey(r'name'), 'Required key "CatalogEntryView[name]" is missing from JSON.');
        assert(json[r'name'] != null, 'Required key "CatalogEntryView[name]" has a null value in JSON.');
        assert(json.containsKey(r'compose'), 'Required key "CatalogEntryView[compose]" is missing from JSON.');
        assert(json[r'compose'] != null, 'Required key "CatalogEntryView[compose]" has a null value in JSON.');
        return true;
      }());

      return CatalogEntryView(
        id: mapValueOfType<String>(json, r'id')!,
        name: mapValueOfType<String>(json, r'name')!,
        description: mapValueOfType<String>(json, r'description'),
        icon: mapValueOfType<String>(json, r'icon'),
        thumbnail: mapValueOfType<String>(json, r'thumbnail'),
        screenshots: CatalogScreenshotView.listFromJson(json[r'screenshots']),
        version: mapValueOfType<String>(json, r'version'),
        compose: mapValueOfType<String>(json, r'compose')!,
        params: CatalogParamView.listFromJson(json[r'params']),
        entry: CatalogEntryPointView.fromJson(json[r'entry']),
      );
    }
    return null;
  }

  static List<CatalogEntryView> listFromJson(dynamic json, {bool growable = false,}) {
    final result = <CatalogEntryView>[];
    if (json is List && json.isNotEmpty) {
      for (final row in json) {
        final value = CatalogEntryView.fromJson(row);
        if (value != null) {
          result.add(value);
        }
      }
    }
    return result.toList(growable: growable);
  }

  static Map<String, CatalogEntryView> mapFromJson(dynamic json) {
    final map = <String, CatalogEntryView>{};
    if (json is Map && json.isNotEmpty) {
      json = json.cast<String, dynamic>(); // ignore: parameter_assignments
      for (final entry in json.entries) {
        final value = CatalogEntryView.fromJson(entry.value);
        if (value != null) {
          map[entry.key] = value;
        }
      }
    }
    return map;
  }

  // maps a json object with a list of CatalogEntryView-objects as value to a dart map
  static Map<String, List<CatalogEntryView>> mapListFromJson(dynamic json, {bool growable = false,}) {
    final map = <String, List<CatalogEntryView>>{};
    if (json is Map && json.isNotEmpty) {
      // ignore: parameter_assignments
      json = json.cast<String, dynamic>();
      for (final entry in json.entries) {
        map[entry.key] = CatalogEntryView.listFromJson(entry.value, growable: growable,);
      }
    }
    return map;
  }

  /// The list of required keys that must be present in a JSON.
  static const requiredKeys = <String>{
    'id',
    'name',
    'compose',
  };
}
